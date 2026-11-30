// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"bufio"
	"context"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/homelabza/skirl/internal/server"
)

// SEC3, AUTHZ4: "Streams end at once on revocation, not within 45
// seconds, including after skirl user delete and skirl token revoke on a
// running server." A real server runs on a data directory; the skirl
// commands change it from beside it, as they do on the owner's server
// (they open the database themselves, from a connection of their own).
// Each change ends the stream it takes the right from, within a second
// typically and five at most, and a message published right after it does
// not reach the stream.
func TestSEC1_AUTHZ4_SkirlCommandsEndStreamsOfARunningServer(t *testing.T) {
	var took []time.Duration
	for _, c := range []struct {
		name string
		// stream is "token" (ann's token), "password" (ann's password) or
		// "anon" (nobody, on the public topic).
		stream string
		args   []string
		stdin  string
		// quiet: nothing is published after the command, so only the
		// server's watch of the database can end the stream.
		quiet bool
	}{
		{"token revoke", "token", []string{"token", "revoke", "{TOKEN}"}, "", false},
		{"token revoke, nothing published after", "token", []string{"token", "revoke", "{TOKEN}"}, "", true},
		{"user delete", "token", []string{"user", "delete", "ann"}, "", false},
		{"user delete, nothing published after", "token", []string{"user", "delete", "ann"}, "", true},
		{"user disable", "token", []string{"user", "disable", "ann"}, "", false},
		{"user passwd", "password", []string{"user", "passwd", "ann", "--password-stdin"}, "ann-new-password\n", false},
		{"topic revoke", "token", []string{"topic", "revoke", "alerts", "ann"}, "", false},
		{"topic set --visibility private", "anon", []string{"topic", "set", "news", "--visibility", "private"}, "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			skirlCLI(t, dir, "ops-password\n", "user", "add", "--admin", "ops", "--password-stdin").ok(t)
			skirlCLI(t, dir, "ann-password\n", "user", "add", "ann", "--password-stdin").ok(t)
			secret := strings.TrimSpace(skirlCLI(t, dir, "", "token", "create", "ann", "--name", "phone", "--read").ok(t).stdout)
			base := startServer(t, dir)
			do := func(method, path, user, pass, body string) int {
				t.Helper()
				req, _ := http.NewRequest(method, base+path, strings.NewReader(body))
				if user != "" {
					req.SetBasicAuth(user, pass)
				}
				res, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				_ = res.Body.Close()
				return res.StatusCode
			}
			for _, topic := range []string{"alerts", "news"} {
				if code := do(http.MethodPost, "/"+topic, "ops", "ops-password", "made"); code != 200 {
					t.Fatalf("publish to %s: %d", topic, code)
				}
			}
			skirlCLI(t, dir, "", "topic", "grant", "alerts", "ann", "--read").ok(t)
			skirlCLI(t, dir, "", "topic", "set", "news", "--visibility", "public_read").ok(t)
			topic, auth := "alerts", ""
			switch c.stream {
			case "token":
				auth = "Bearer " + secret
			case "password":
				req, _ := http.NewRequest(http.MethodGet, "/", nil)
				req.SetBasicAuth("ann", "ann-password")
				auth = req.Header.Get("Authorization")
			case "anon":
				topic = "news"
			}
			lines, done := openLines(t, base+"/"+topic+"/json", auth)
			if code := do(http.MethodPost, "/"+topic, "ops", "ops-password", "before the change"); code != 200 {
				t.Fatalf("publish: %d", code)
			}
			if !sawLine(lines, done, "before the change", 5*time.Second) {
				t.Fatal("the stream did not deliver what was sent before the change")
			}
			args := slices.Clone(c.args)
			for i, a := range args {
				if a == "{TOKEN}" {
					args[i] = tokenID(t, dir)
				}
			}
			start := time.Now()
			skirlCLI(t, dir, c.stdin, args...).ok(t)
			if !c.quiet {
				if code := do(http.MethodPost, "/"+topic, "ops", "ops-password", "after the change"); code != 200 {
					t.Fatalf("publish: %d", code)
				}
				if sawLine(lines, done, "after the change", time.Second) {
					t.Errorf("skirl %s: the stream delivered a message sent after it", strings.Join(c.args, " "))
				}
			}
			select {
			case <-done:
				if c.quiet {
					took = append(took, time.Since(start))
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("skirl %s: the stream is still open 5 s later (keepalive 45 s)", strings.Join(c.args, " "))
			}
		})
	}
	t.Logf("with nothing published after the command, the streams ended %v after it", took)
}

// startServer runs a real server on dir, on a loopback port, as skirl
// serve does (its watch included).
func startServer(t *testing.T, dir string) string {
	t.Helper()
	web := fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>skirl</title>")}}
	s, err := server.New(server.Config{DataDir: dir, Mode: server.ModeSelfHosted, NoRateLimit: true}, web, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan struct{})
	go func() { _ = s.Serve(ctx, ln); close(served) }()
	t.Cleanup(func() { cancel(); <-served; _ = s.Close() })
	return "http://" + ln.Addr().String()
}

// tokenID is ann's token's id, as skirl token list shows it.
func tokenID(t *testing.T, dir string) string {
	t.Helper()
	st, ws := openData(t, dir)
	u, err := st.UserByName(context.Background(), ws, "ann")
	if err != nil {
		t.Fatal(err)
	}
	list, err := st.ListTokens(context.Background(), ws, u.ID)
	if err != nil || len(list) != 1 {
		t.Fatalf("ann's tokens: %v %v", list, err)
	}
	return strconv.FormatInt(list[0].ID, 10)
}

func openLines(t *testing.T, url, auth string) (<-chan string, <-chan struct{}) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = res.Body.Close() })
	if res.StatusCode != http.StatusOK {
		t.Fatalf("%s: %d", url, res.StatusCode)
	}
	lines, done := make(chan string, 256), make(chan struct{})
	go func() {
		r := bufio.NewReader(res.Body)
		for {
			l, err := r.ReadString('\n')
			if l != "" {
				lines <- l
			}
			if err != nil {
				close(done)
				return
			}
		}
	}()
	return lines, done
}

func sawLine(lines <-chan string, done <-chan struct{}, text string, d time.Duration) bool {
	timeout := time.After(d)
	for {
		select {
		case l := <-lines:
			if strings.Contains(l, text) {
				return true
			}
		case <-done:
			for {
				select {
				case l := <-lines:
					if strings.Contains(l, text) {
						return true
					}
				default:
					return false
				}
			}
		case <-timeout:
			return false
		}
	}
}
