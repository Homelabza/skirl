// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// bodyServer is a running server whose request bodies have the given
// deadline, with an admin (password admin-password) and their token.
type bodyServer struct {
	s     *Server
	addr  string
	token string
}

func newBodyServer(t *testing.T, grace time.Duration, rate int64) *bodyServer {
	t.Helper()
	og, or := bodyGrace, bodyMinRate
	bodyGrace, bodyMinRate = grace, rate
	t.Cleanup(func() { bodyGrace, bodyMinRate = og, or })
	s := newTestServer(t, t.TempDir())
	token := adminToken(t, s)
	ln := listen(t)
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- s.Serve(ctx, ln) }()
	t.Cleanup(func() {
		cancel()
		if err := <-served; err != nil {
			t.Errorf("serve: %v", err)
		}
	})
	return &bodyServer{s: s, addr: ln.Addr().String(), token: token}
}

// raw sends head (a request line and headers, without the blank line),
// then the body as send writes it, and returns the status line, the
// response and how long the answer took from the start.
func (b *bodyServer) raw(t *testing.T, head string, send func(net.Conn)) (status, body string, took time.Duration) {
	t.Helper()
	c, err := net.Dial("tcp", b.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	start := time.Now()
	if _, err := io.WriteString(c, head+"Host: x\r\nAuthorization: Bearer "+b.token+"\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { defer close(done); send(c) }()
	_ = c.SetReadDeadline(time.Now().Add(20 * time.Second))
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	took = time.Since(start)
	if err != nil {
		<-done
		return "", err.Error(), took
	}
	all, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	<-done
	return resp.Status, string(all), took
}

// messages polls the topic's stored messages.
func (b *bodyServer) messages(t *testing.T, topic string) []string {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, "http://"+b.addr+"/"+topic+"/json?poll=1", nil)
	req.Header.Set("Authorization", "Bearer "+b.token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out []string
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		out = append(out, sc.Text())
	}
	return out
}

// SEC1 INPUT4 (attackers 1 and 2): the HTTP server bounded only the header
// phase (ReadHeaderTimeout 10s), so a request whose body was withheld or
// trickled held a connection and a blocked handler goroutine open with no
// limit, and when the client finally gave up the publish went out empty.
// SEC1's test checked the configuration (a ReadTimeout); this one checks
// what happens. Passing means: a stalled body and a trickled one are cut
// at their deadline with 40086, a body the client abandons is not used
// (40087), and nothing is published from any of them; a large upload that
// keeps up finishes however long it takes (below: four times the grace).
func TestSEC1_INPUT4_NoReadTimeoutLetsBodiesStall(t *testing.T) {
	const grace = 400 * time.Millisecond
	const rate = 20 << 10 // bytes a second
	b := newBodyServer(t, grace, rate)

	// Stalled: two bytes of fifty, then nothing.
	status, body, took := b.raw(t, "POST /stalled HTTP/1.1\r\nContent-Length: 50\r\n", func(c net.Conn) {
		_, _ = io.WriteString(c, "ab")
	})
	if !strings.HasPrefix(status, "400") || !strings.Contains(body, "40086") || took < grace || took > grace+3*time.Second {
		t.Errorf("a stalled body: %q %q after %v; want 400 40086 after about %v", status, body, took, grace)
	}

	// Trickled: a byte every 50 ms, far below the rate; each byte adds only
	// 1/rate seconds, so it is cut a little after the grace.
	stop := make(chan struct{})
	status, body, took = b.raw(t, "POST /trickled HTTP/1.1\r\nContent-Length: 4000\r\n", func(c net.Conn) {
		tick := time.NewTicker(50 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tick.C:
				if _, err := c.Write([]byte("x")); err != nil {
					return
				}
			}
		}
	})
	close(stop)
	if !strings.HasPrefix(status, "400") || !strings.Contains(body, "40086") || took > grace+3*time.Second {
		t.Errorf("a trickled body: %q %q after %v; want 400 40086 soon after %v", status, body, took, grace)
	}

	// Chunked, a one-byte chunk every 50 ms padded with a chunk extension:
	// only the body's own bytes buy time, not what wraps them.
	stop = make(chan struct{})
	status, body, took = b.raw(t, "POST /chunked HTTP/1.1\r\nTransfer-Encoding: chunked\r\n", func(c net.Conn) {
		tick := time.NewTicker(50 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tick.C:
				if _, err := io.WriteString(c, "1;pad="+strings.Repeat("p", 200)+"\r\nx\r\n"); err != nil {
					return
				}
			}
		}
	})
	close(stop)
	if !strings.HasPrefix(status, "400") || !strings.Contains(body, "40086") || took > grace+3*time.Second {
		t.Errorf("a chunked trickle: %q %q after %v; want 400 40086 soon after %v", status, body, took, grace)
	}

	// Abandoned: ten bytes of a hundred, then the client closes its side.
	status, body, _ = b.raw(t, "POST /abandoned HTTP/1.1\r\nContent-Length: 100\r\n", func(c net.Conn) {
		_, _ = io.WriteString(c, "0123456789")
		_ = c.(*net.TCPConn).CloseWrite()
	})
	if !strings.HasPrefix(status, "400") || !strings.Contains(body, "40087") {
		t.Errorf("an abandoned body: %q %q; want 400 40087", status, body)
	}
	for _, topic := range []string{"stalled", "trickled", "chunked", "abandoned"} {
		for _, line := range b.messages(t, topic) {
			if strings.Contains(line, `"event":"message"`) {
				t.Errorf("a cut body was published to %s: %s", topic, line)
			}
		}
	}

	// Steady and slow: 5 × 128 KiB, one every 400 ms (320 KiB/s), a file,
	// over four times the grace. It finishes, whole.
	const chunk, chunks = 128 << 10, 5
	status, body, took = b.raw(t, fmt.Sprintf("PUT /steady HTTP/1.1\r\nFilename: big.bin\r\nContent-Length: %d\r\n", chunk*chunks), func(c net.Conn) {
		part := bytes.Repeat([]byte{0xff}, chunk)
		for i := range chunks {
			if i > 0 {
				time.Sleep(400 * time.Millisecond)
			}
			if _, err := c.Write(part); err != nil {
				return
			}
		}
	})
	var m struct {
		Attachment struct {
			Size int64 `json:"size"`
		} `json:"attachment"`
	}
	if !strings.HasPrefix(status, "200") || json.Unmarshal([]byte(body), &m) != nil || m.Attachment.Size != chunk*chunks || took < 4*grace {
		t.Errorf("a steady upload over %v: %q %.200s", took, status, body)
	}
}

// The deadline is the body's alone: every kind of stream stays open well
// past it and still delivers (the ntfy json, sse, raw and WebSocket
// subscriptions, the web app's /api/v1/events, the setup wizard's
// /api/v1/setup/sse and /setup/ws), and a request that waits on the server
// rather than on its body (a template render, a long poll) is not cut.
func TestBodyDeadlineLeavesStreamsOpen(t *testing.T) {
	const grace = 200 * time.Millisecond
	b := newBodyServer(t, grace, 1<<10)
	base := "http://" + b.addr
	jar, _ := cookiejar.New(nil)
	web := &http.Client{Jar: jar}
	login, err := web.Post(base+"/api/v1/auth/login", "application/json", strings.NewReader(`{"username":"admin","password":"admin-password"}`))
	if err != nil || login.StatusCode != http.StatusOK {
		t.Fatalf("login: %v %v", login, err)
	}
	_ = login.Body.Close()

	type stream struct {
		name string
		got  chan string
	}
	var streams []stream
	open := func(name string, client *http.Client, path string, auth bool) {
		req, _ := http.NewRequest(http.MethodGet, base+path, nil)
		if auth {
			req.Header.Set("Authorization", "Bearer "+b.token)
		}
		resp, err := client.Do(req)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: %v %v", name, resp, err)
		}
		t.Cleanup(func() { _ = resp.Body.Close() })
		got := make(chan string, 64)
		go func() {
			sc := bufio.NewScanner(resp.Body)
			for sc.Scan() {
				got <- sc.Text()
			}
			close(got)
		}()
		streams = append(streams, stream{name, got})
	}
	open("json", http.DefaultClient, "/held/json", true)
	open("sse", http.DefaultClient, "/held/sse", true)
	open("raw", http.DefaultClient, "/held/raw", true)
	open("events", web, "/api/v1/events", false)
	open("setup/sse", web, "/api/v1/setup/sse", false)

	ctx := context.Background()
	ws, wsResp, err := websocket.Dial(ctx, "ws://"+b.addr+"/held/ws", &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + b.token}}})
	if err != nil {
		t.Fatal(err)
	}
	if wsResp.Body != nil {
		_ = wsResp.Body.Close()
	}
	defer func() { _ = ws.CloseNow() }()
	echo, echoResp, err := websocket.Dial(ctx, "ws://"+b.addr+"/api/v1/setup/ws", &websocket.DialOptions{HTTPClient: web,
		HTTPHeader: http.Header{"Origin": {base}}})
	if err != nil {
		t.Fatal(err)
	}
	if echoResp.Body != nil {
		_ = echoResp.Body.Close()
	}
	defer func() { _ = echo.CloseNow() }()

	time.Sleep(5 * grace) // well past any body deadline

	req, _ := http.NewRequest(http.MethodPost, base+"/held", strings.NewReader("still here"))
	req.Header.Set("Authorization", "Bearer "+b.token)
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("publish: %v %v", resp, err)
	} else {
		_ = resp.Body.Close()
	}
	wait := func(name string, got chan string, want string) {
		deadline := time.After(5 * time.Second)
		for {
			select {
			case line, ok := <-got:
				if !ok {
					t.Errorf("%s ended before %q", name, want)
					return
				}
				if strings.Contains(line, want) {
					return
				}
			case <-deadline:
				t.Errorf("%s: no %q after the body deadline", name, want)
				return
			}
		}
	}
	for _, s := range streams {
		switch s.name {
		case "events":
			wait(s.name, s.got, "event:") // its stream delivers events: the message's
		case "setup/sse":
			wait(s.name, s.got, `"n":2`) // the second probe comes sseGap (2 s) after the first
		default:
			wait(s.name, s.got, "still here")
		}
	}
	rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if _, msg, err := ws.Read(rctx); err != nil || !strings.Contains(string(msg), "open") {
		t.Errorf("ws open event: %s %v", msg, err)
	}
	for {
		_, msg, err := ws.Read(rctx)
		if err != nil {
			t.Errorf("ws after the body deadline: %v", err)
			break
		}
		if strings.Contains(string(msg), "still here") {
			break
		}
	}
	if err := echo.Write(rctx, websocket.MessageText, []byte("ping")); err != nil {
		t.Fatalf("setup/ws write: %v", err)
	}
	if _, msg, err := echo.Read(rctx); err != nil || !strings.Contains(string(msg), "ping") {
		t.Errorf("setup/ws echo after the body deadline: %s %v", msg, err)
	}
}
