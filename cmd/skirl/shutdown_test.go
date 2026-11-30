// SPDX-License-Identifier: AGPL-3.0-only

//go:build !windows

package main

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// The child process: skirl serve, with real signal handling.
func TestMain(m *testing.M) {
	if args := os.Getenv("SKIRL_TEST_SERVE"); args != "" {
		os.Exit(run(strings.Fields(args), os.Stdin, os.Stdout, os.Stderr, os.Getenv))
	}
	os.Exit(m.Run())
}

// childLog keeps what a child skirl serve logs and sends, once, the address
// its "skirl started" line names.
type childLog struct {
	mu   sync.Mutex
	b    strings.Builder
	addr chan string
	sent bool
}

var startedLine = regexp.MustCompile(`msg="skirl started" listen=(\S+)`)

func (l *childLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.b.Write(p)
	if m := startedLine.FindStringSubmatch(l.b.String()); m != nil && !l.sent {
		l.sent = true
		l.addr <- m[1]
	}
	return len(p), nil
}

func (l *childLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// On SIGTERM the server stops accepting, ends open streams cleanly, lets a
// publish already under way finish, and exits 0 (docs/specs/R1.md,
// section 3). Queued pushes get the rest of the drain: internal/push's
// TestDrainWaitsForQueuedPushes and the server's shutdown sequence.
func TestGracefulShutdownOnSIGTERM(t *testing.T) {
	child := exec.Command(os.Args[0], "-test.run=^$")
	const setupToken = "shutdown-test-setup-token-0123456789"
	// Port 0: the child takes a free port itself and says which (RC1, 1.3:
	// a port found free here and closed could be taken before it listened).
	child.Env = append(os.Environ(), "SKIRL_TEST_SERVE=serve --listen 127.0.0.1:0 --data-dir "+t.TempDir()+" --no-rate-limit", "SKIRL_SETUP_TOKEN="+setupToken)
	logs := &childLog{addr: make(chan string, 1)}
	child.Stdout, child.Stderr = logs, logs
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- child.Wait() }()
	defer func() { _ = child.Process.Kill() }()
	var addr string
	select {
	case addr = <-logs.addr:
	case <-time.After(15 * time.Second):
		t.Fatalf("server did not say where it listens: %s", logs)
	}
	base := "http://" + addr
	deadline := time.Now().Add(15 * time.Second)
	for {
		if res, err := http.Get(base + "/v1/health"); err == nil {
			_ = res.Body.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("server did not start: %s", logs.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	pass := hex.EncodeToString(b)
	setup, _ := http.NewRequest(http.MethodPost, base+"/api/v1/setup/admin", strings.NewReader(fmt.Sprintf(`{"username":"ann","password":%q}`, pass)))
	setup.Header.Set("Content-Type", "application/json")
	setup.Header.Set("X-Setup-Token", setupToken)
	res, err := http.DefaultClient.Do(setup)
	if err != nil || res.StatusCode != http.StatusCreated {
		t.Fatalf("admin: %v %v", res, err)
	}
	_ = res.Body.Close()
	send := func(req *http.Request) (*http.Response, error) {
		req.SetBasicAuth("ann", pass)
		return http.DefaultClient.Do(req)
	}
	req, _ := http.NewRequest(http.MethodPost, base+"/alerts", strings.NewReader("first"))
	res, err = send(req)
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("publish: %v %v", res, err)
	}
	_ = res.Body.Close()

	// An open stream.
	req, _ = http.NewRequest(http.MethodGet, base+"/alerts/json", nil)
	stream, err := send(req)
	if err != nil || stream.StatusCode != http.StatusOK {
		t.Fatalf("stream: %v %v", stream, err)
	}
	defer func() { _ = stream.Body.Close() }()
	lines := bufio.NewReader(stream.Body)
	if open, _ := lines.ReadString('\n'); !strings.Contains(open, `"event":"open"`) {
		t.Fatalf("stream opened with %q", open)
	}

	// A publish whose body is still arriving when the signal comes.
	pr, pw := io.Pipe()
	req, _ = http.NewRequest(http.MethodPost, base+"/alerts", pr)
	req.ContentLength = int64(len("published during the shutdown"))
	published := make(chan error, 1)
	go func() {
		res, err := send(req)
		if err == nil {
			body, _ := io.ReadAll(res.Body)
			_ = res.Body.Close()
			if res.StatusCode != http.StatusOK || !strings.Contains(string(body), "published during the shutdown") {
				err = fmt.Errorf("publish during shutdown: %d %s", res.StatusCode, body)
			}
		}
		published <- err
	}()
	_, _ = pw.Write([]byte("published during"))
	time.Sleep(200 * time.Millisecond) // the request is in, its body half there

	signalled := time.Now()
	if err := child.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}

	// The stream ends, cleanly: a chunked body's proper end, not a cut.
	streamDone := make(chan error, 1)
	go func() {
		_, err := io.Copy(io.Discard, lines)
		streamDone <- err
	}()
	select {
	case err := <-streamDone:
		if err != nil {
			t.Errorf("the stream was cut, not ended: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("the stream did not end")
	}

	// No new connections.
	time.Sleep(200 * time.Millisecond)
	if conn, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
		_ = conn.Close()
		t.Error("a new connection was accepted after SIGTERM")
	}

	// The publish under way finishes.
	_, _ = pw.Write([]byte(" the shutdown"))
	_ = pw.Close()
	if err := <-published; err != nil {
		t.Error(err)
	}

	select {
	case err := <-exited:
		var exit *exec.ExitError
		if errors.As(err, &exit) || err != nil {
			t.Errorf("exit: %v\n%s", err, logs.String())
		}
		if took := time.Since(signalled); took > 11*time.Second {
			t.Errorf("took %v to exit", took)
		}
	case <-time.After(15 * time.Second):
		t.Fatalf("did not exit\n%s", logs.String())
	}
	if !strings.Contains(logs.String(), "shutting down") || !strings.Contains(logs.String(), "stopped") {
		t.Errorf("log: %s", logs.String())
	}
}
