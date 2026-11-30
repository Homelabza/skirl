// SPDX-License-Identifier: AGPL-3.0-only

// Command load is Skirl's measured baseline (docs/specs/R1.md, section 7;
// the numbers are in docs/performance.md). It starts the real binary on a
// fresh data directory and measures:
//
//   - start-up: from exec to the first healthy answer, fresh and with the
//     200,000-message database;
//   - publishing: the rate sustained for -duration with -subs JSON streams
//     open (spread over ten topics), every message fanned out to them;
//   - memory: the server's resident size, freshly started, and then with
//     -idle idle subscriptions open;
//   - the inbox: time to first byte of GET /api/v1/messages (the inbox's
//     first page, as the web app loads it) with -messages stored.
//
// Rate limits are turned off (--no-rate-limit): this measures the server,
// not its limits. No dependency beyond the standard library and Skirl's
// store (to write the 200,000 messages directly, as publishing them one by
// one would take minutes).
//
//	go run ./test/load [-bin ./skirl] [-duration 60s] [-subs 1000] [-idle 10000] [-messages 200000]
package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/homelabza/skirl/internal/store"
)

var (
	binFlag    = flag.String("bin", "", "the skirl binary (default: built from ./cmd/skirl with the release flags)")
	duration   = flag.Duration("duration", 60*time.Second, "how long to publish")
	subs       = flag.Int("subs", 1000, "open subscriptions while publishing")
	publishers = flag.Int("publishers", 16, "concurrent publishing clients")
	idle       = flag.Int("idle", 10000, "idle subscriptions for the memory figure")
	messages   = flag.Int("messages", 200000, "stored messages for the inbox figure")
	jsonOut    = flag.String("json", "", "also write the results here as JSON")
)

type results struct {
	Machine           string  `json:"machine"`
	StartFreshMS      float64 `json:"start_fresh_ms"`
	StartFullMS       float64 `json:"start_full_ms"`
	Subscriptions     int     `json:"subscriptions"`
	PublishSeconds    float64 `json:"publish_seconds"`
	Published         int64   `json:"published"`
	PublishPerSecond  float64 `json:"publish_per_second"`
	PublishP50MS      float64 `json:"publish_p50_ms"`
	PublishP99MS      float64 `json:"publish_p99_ms"`
	Delivered         int64   `json:"delivered"`
	DeliveredExpected int64   `json:"delivered_expected"`
	PublishErrors     int64   `json:"publish_errors"`
	IdleSubscriptions int     `json:"idle_subscriptions"`
	RSSBaseMB         float64 `json:"rss_base_mb"`
	RSSIdleMB         float64 `json:"rss_idle_mb"`
	StoredMessages    int     `json:"stored_messages"`
	InboxColdMS       float64 `json:"inbox_cold_ttfb_ms"`
	InboxP50MS        float64 `json:"inbox_ttfb_p50_ms"`
	InboxP95MS        float64 `json:"inbox_ttfb_p95_ms"`
	UnreadP50MS       float64 `json:"unread_ttfb_p50_ms"`
	SearchP50MS       float64 `json:"search_ttfb_p50_ms"`
	InboxServerP50MS  float64 `json:"inbox_server_p50_ms"`
}

func main() {
	flag.Parse()
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "load:", err)
		os.Exit(1)
	}
}

func say(format string, a ...any) { fmt.Fprintf(os.Stderr, "load: "+format+"\n", a...) }

type server struct {
	bin, dir, addr string
	cmd            *exec.Cmd
	base           string
	// setupToken is SKIRL_SETUP_TOKEN, which the first admin needs.
	setupToken string
}

func (s *server) start() (time.Duration, error) {
	s.cmd = exec.Command(s.bin, "serve", "--listen", s.addr, "--data-dir", s.dir, "--no-rate-limit") //nolint:gosec // G204: the binary under test
	s.cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "SKIRL_SETUP_TOKEN=" + s.setupToken}
	logf, err := os.Create(filepath.Join(filepath.Dir(s.dir), "server.log"))
	if err != nil {
		return 0, err
	}
	s.cmd.Stdout, s.cmd.Stderr = logf, logf
	begin := time.Now()
	if err := s.cmd.Start(); err != nil {
		return 0, err
	}
	for time.Since(begin) < 60*time.Second {
		res, err := http.Get(s.base + "/v1/health")
		if err == nil {
			_ = res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return time.Since(begin), nil
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	return 0, fmt.Errorf("server did not become healthy")
}

func (s *server) stop() {
	_ = s.cmd.Process.Signal(syscall.SIGTERM)
	_ = s.cmd.Wait()
}

func (s *server) rssMB() float64 {
	out, err := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(s.cmd.Process.Pid)).Output() //nolint:gosec // G204: ps with a pid
	if err != nil {
		return -1
	}
	kb, _ := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	return kb / 1024
}

var client = &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 256, MaxConnsPerHost: 0}}

func request(method, url, auth, body string, h map[string]string) (int, string, error) {
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	for k, v := range h {
		req.Header.Set(k, v)
	}
	res, err := client.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b), nil
}

func percentile(ds []time.Duration, p float64) float64 {
	if len(ds) == 0 {
		return 0
	}
	slices.Sort(ds)
	return float64(ds[min(len(ds)-1, int(float64(len(ds))*p))].Microseconds()) / 1000
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

func run() error {
	root, err := os.MkdirTemp("", "skirl-load-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(root) }()
	bin := *binFlag
	if bin == "" {
		bin = filepath.Join(root, "skirl")
		say("building %s", bin)
		cmd := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-ldflags", "-s -w", "-o", bin, "./cmd/skirl") //nolint:gosec // G204: fixed arguments
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
		if err := cmd.Run(); err != nil {
			return err
		}
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	s := &server{bin: bin, dir: filepath.Join(root, "data"), addr: addr, base: "http://" + addr, setupToken: secret() + secret()}
	r := results{Machine: machine(), Subscriptions: *subs, IdleSubscriptions: *idle, StoredMessages: *messages}

	took, err := s.start()
	if err != nil {
		return err
	}
	r.StartFreshMS = ms(took)
	say("started fresh in %v", took)
	pass := secret()
	if code, body, err := request(http.MethodPost, s.base+"/api/v1/setup/admin", "", fmt.Sprintf(`{"username":"load","password":%q}`, pass), map[string]string{"Content-Type": "application/json", "X-Setup-Token": s.setupToken}); err != nil || code != 201 {
		return fmt.Errorf("admin: %d %s %w", code, body, err)
	}
	basic := "Basic " + basicAuth("load", pass)

	// Memory first, on a server that has done nothing else yet.
	if err := idleMemory(s, basic, &r); err != nil {
		return err
	}
	if err := publishUnderSubscriptions(s, basic, &r); err != nil {
		return err
	}
	if err := inbox(s, basic, pass, &r); err != nil {
		return err
	}
	report(r)
	if *jsonOut != "" {
		b, _ := json.MarshalIndent(r, "", "  ")
		return os.WriteFile(*jsonOut, append(b, '\n'), 0o644) //nolint:gosec // G306: results
	}
	return nil
}

// stream opens a JSON stream and returns its connection once "open" came.
func stream(addr, topic, auth string) (net.Conn, *bufio.Reader, error) {
	c, err := net.DialTimeout("tcp", addr, 10*time.Second)
	if err != nil {
		return nil, nil, err
	}
	_, err = fmt.Fprintf(c, "GET /%s/json HTTP/1.1\r\nHost: %s\r\nAuthorization: %s\r\n\r\n", topic, addr, auth)
	if err != nil {
		_ = c.Close()
		return nil, nil, err
	}
	_ = c.SetReadDeadline(time.Now().Add(30 * time.Second))
	br := bufio.NewReader(c)
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			_ = c.Close()
			return nil, nil, fmt.Errorf("stream %s: %w", topic, err)
		}
		if strings.Contains(line, `"event":"open"`) {
			_ = c.SetReadDeadline(time.Time{})
			return c, br, nil
		}
	}
}

func publishUnderSubscriptions(s *server, auth string, r *results) error {
	const topics = 10
	for i := range topics {
		if code, body, err := request(http.MethodPost, fmt.Sprintf("%s/load-%d", s.base, i), auth, "warm up", nil); err != nil || code != 200 {
			return fmt.Errorf("create topic: %d %s %w", code, body, err)
		}
	}
	say("opening %d subscriptions", *subs)
	var delivered atomic.Int64
	var conns []net.Conn
	var wg sync.WaitGroup
	for i := range *subs {
		c, br, err := stream(s.addr, fmt.Sprintf("load-%d", i%topics), auth)
		if err != nil {
			return err
		}
		conns = append(conns, c)
		wg.Go(func() {
			for {
				line, err := br.ReadString('\n')
				if err != nil {
					return
				}
				if strings.Contains(line, `"event":"message"`) {
					delivered.Add(1)
				}
			}
		})
	}
	say("publishing for %v with %d clients", *duration, *publishers)
	var published, failed atomic.Int64
	lat := make([][]time.Duration, *publishers)
	deadline := time.Now().Add(*duration)
	begin := time.Now()
	var pw sync.WaitGroup
	for p := range *publishers {
		pw.Go(func() {
			for n := 0; time.Now().Before(deadline); n++ {
				t0 := time.Now()
				code, _, err := request(http.MethodPost, fmt.Sprintf("%s/load-%d", s.base, (p+n)%topics), auth, "Disk 3 on nas01 at 91%: 412 GB free", map[string]string{"Title": "Load test"})
				if err != nil || code != 200 {
					failed.Add(1)
					continue
				}
				lat[p] = append(lat[p], time.Since(t0))
				published.Add(1)
			}
		})
	}
	pw.Wait()
	elapsed := time.Since(begin)
	time.Sleep(3 * time.Second) // let the last ones reach the streams
	for _, c := range conns {
		_ = c.Close()
	}
	wg.Wait()
	var all []time.Duration
	for _, l := range lat {
		all = append(all, l...)
	}
	r.PublishSeconds = elapsed.Seconds()
	r.Published = published.Load()
	r.PublishPerSecond = float64(r.Published) / elapsed.Seconds()
	r.PublishP50MS, r.PublishP99MS = percentile(all, 0.50), percentile(all, 0.99)
	r.Delivered = delivered.Load()
	r.DeliveredExpected = r.Published * int64(*subs/topics)
	r.PublishErrors = failed.Load()
	say("%d published (%.0f/s), %d of %d delivered", r.Published, r.PublishPerSecond, r.Delivered, r.DeliveredExpected)
	return nil
}

func idleMemory(s *server, auth string, r *results) error {
	time.Sleep(2 * time.Second)
	runtime.GC()
	r.RSSBaseMB = s.rssMB()
	say("opening %d idle subscriptions (server at %.1f MB)", *idle, r.RSSBaseMB)
	conns := make([]net.Conn, 0, *idle)
	defer func() {
		for _, c := range conns {
			_ = c.Close()
		}
	}()
	for i := range *idle {
		c, _, err := stream(s.addr, fmt.Sprintf("idle-%d", i%100), auth)
		if err != nil {
			return fmt.Errorf("idle subscription %d: %w", i, err)
		}
		conns = append(conns, c)
	}
	time.Sleep(5 * time.Second)
	r.RSSIdleMB = s.rssMB()
	say("%d idle subscriptions: %.1f MB", *idle, r.RSSIdleMB)
	return nil
}

func inbox(s *server, basic, pass string, r *results) error {
	// The admin subscribes to the topic, then the server stops and the
	// messages are written to its database directly.
	if code, body, err := request(http.MethodPost, s.base+"/inbox-load", basic, "first", nil); err != nil || code != 200 {
		return fmt.Errorf("inbox topic: %d %s %w", code, body, err)
	}
	cookie, err := login(s, pass)
	if err != nil {
		return err
	}
	if code, body, err := request(http.MethodPut, s.base+"/api/v1/topics/inbox-load/subscription", "", "", map[string]string{"Cookie": cookie}); err != nil || code != 200 {
		return fmt.Errorf("subscribe: %d %s %w", code, body, err)
	}
	s.stop()
	say("writing %d messages", *messages)
	if err := fill(filepath.Join(s.dir, "skirl.db"), "inbox-load", *messages); err != nil {
		return err
	}
	took, err := s.start()
	if err != nil {
		return err
	}
	r.StartFullMS = ms(took)
	say("started with %d messages in %v", *messages, took)
	defer s.stop()
	cookie, err = login(s, pass)
	if err != nil {
		return err
	}
	ttfb := func(path string) (time.Duration, error) {
		req, _ := http.NewRequest(http.MethodGet, s.base+path, nil)
		req.Header.Set("Cookie", cookie)
		var first time.Time
		t0 := time.Now()
		res, err := (&http.Client{Transport: &http.Transport{DisableKeepAlives: true}}).Do(req)
		if err != nil {
			return 0, err
		}
		first = time.Now()
		defer func() { _ = res.Body.Close() }()
		b, _ := io.ReadAll(res.Body)
		if res.StatusCode != http.StatusOK || !strings.Contains(string(b), `"messages"`) {
			return 0, fmt.Errorf("%s: %d %.200s", path, res.StatusCode, b)
		}
		return first.Sub(t0), nil
	}
	cold, err := ttfb("/api/v1/messages")
	if err != nil {
		return err
	}
	r.InboxColdMS = ms(cold)
	sample := func(path string) ([]time.Duration, error) {
		var ds []time.Duration
		for range 25 {
			d, err := ttfb(path)
			if err != nil {
				return nil, err
			}
			ds = append(ds, d)
		}
		return ds, nil
	}
	ds, err := sample("/api/v1/messages")
	if err != nil {
		return err
	}
	r.InboxP50MS, r.InboxP95MS = percentile(ds, 0.5), percentile(ds, 0.95)
	if ds, err = sample("/api/v1/messages?unread=1"); err != nil {
		return err
	}
	r.UnreadP50MS = percentile(ds, 0.5)
	if ds, err = sample("/api/v1/messages?q=volume"); err != nil {
		return err
	}
	r.SearchP50MS = percentile(ds, 0.5)
	r.InboxServerP50MS = serverTime(filepath.Join(filepath.Dir(s.dir), "server.log"), "/api/v1/messages")
	say("inbox: cold %.1f ms, p50 %.1f ms (the server's own: %.1f ms)", r.InboxColdMS, r.InboxP50MS, r.InboxServerP50MS)
	return nil
}

// serverTime is the median time the server's log gives for path.
func serverTime(log, path string) float64 {
	b, err := os.ReadFile(log) //nolint:gosec // G304: the run's own log
	if err != nil {
		return -1
	}
	var ds []time.Duration
	for line := range strings.SplitSeq(string(b), "\n") {
		if !strings.Contains(line, " path="+path+" ") {
			continue
		}
		_, after, ok := strings.Cut(line, " duration=")
		if !ok {
			continue
		}
		d, err := time.ParseDuration(strings.Fields(after)[0])
		if err == nil {
			ds = append(ds, d)
		}
	}
	return percentile(ds, 0.5)
}

func login(s *server, pass string) (string, error) {
	req, _ := http.NewRequest(http.MethodPost, s.base+"/api/v1/auth/login", strings.NewReader(fmt.Sprintf(`{"username":"load","password":%q}`, pass)))
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	_ = res.Body.Close()
	for _, c := range res.Cookies() {
		if c.Name == "skirl_session" {
			return c.Name + "=" + c.Value, nil
		}
	}
	return "", fmt.Errorf("login: %d, no session cookie", res.StatusCode)
}

// fill writes n messages to the topic, spread over the last 25 days.
func fill(db, topic string, n int) error {
	ctx := context.Background()
	st, err := store.OpenSQLite(ctx, db)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()
	ws, err := st.DefaultWorkspace(ctx)
	if err != nil {
		return err
	}
	t, err := st.TopicByName(ctx, ws.ID, topic)
	if err != nil {
		return err
	}
	now := time.Now().Unix()
	words := []string{"disk", "volume", "backup", "cpu", "memory", "certificate", "update", "camera", "door", "pipeline"}
	for i := range n {
		at := now - int64(25*86400) + int64(i)*int64(25*86400)/int64(n)
		m := &store.Message{ID: fmt.Sprintf("ld%010d", i), WorkspaceID: ws.ID, TopicID: t.ID, Topic: t.Name, Time: at, Expires: at + 30*86400,
			Title: fmt.Sprintf("%s alert %d", words[i%len(words)], i), Body: fmt.Sprintf("Check %d: %s on host-%d is at %d%%.", i, words[(i/7)%len(words)], i%50, i%100),
			Priority: 1 + i%5, Tags: []string{words[i%len(words)]}}
		if err := st.InsertMessage(ctx, m); err != nil {
			return err
		}
	}
	return nil
}

func secret() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func basicAuth(user, pass string) string {
	req, _ := http.NewRequest(http.MethodGet, "/", nil)
	req.SetBasicAuth(user, pass)
	return strings.TrimPrefix(req.Header.Get("Authorization"), "Basic ")
}

func machine() string {
	cpu := runtime.GOARCH
	mem := ""
	if b, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		for line := range strings.SplitSeq(string(b), "\n") {
			if strings.HasPrefix(line, "model name") {
				_, cpu, _ = strings.Cut(line, ": ")
				break
			}
		}
	} else if out, err := exec.Command("sysctl", "-n", "machdep.cpu.brand_string").Output(); err == nil {
		cpu = strings.TrimSpace(string(out))
	}
	if b, err := os.ReadFile("/proc/meminfo"); err == nil {
		line, _, _ := strings.Cut(string(b), "\n")
		f := strings.Fields(line)
		if len(f) >= 2 {
			kb, _ := strconv.ParseFloat(f[1], 64)
			mem = fmt.Sprintf(", %.1f GB memory", kb/1024/1024)
		}
	} else if out, err := exec.Command("sysctl", "-n", "hw.memsize").Output(); err == nil {
		b, _ := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
		mem = fmt.Sprintf(", %.1f GB memory", b/1024/1024/1024)
	}
	return fmt.Sprintf("%s/%s, %s, %d CPUs%s", runtime.GOOS, runtime.GOARCH, strings.TrimSpace(cpu), runtime.NumCPU(), mem)
}

func report(r results) {
	fmt.Printf("| Measure | Result |\n|---|---|\n")
	fmt.Printf("| Machine | %s |\n", r.Machine)
	fmt.Printf("| Start-up, fresh data directory | %.0f ms |\n", r.StartFreshMS)
	fmt.Printf("| Start-up, %d messages stored | %.0f ms |\n", r.StoredMessages, r.StartFullMS)
	fmt.Printf("| Publishing with %d open subscriptions, %.0f s | %.0f messages/s (%d published, %d errors) |\n", r.Subscriptions, r.PublishSeconds, r.PublishPerSecond, r.Published, r.PublishErrors)
	fmt.Printf("| Publish latency, median / 99th percentile | %.1f ms / %.1f ms |\n", r.PublishP50MS, r.PublishP99MS)
	fmt.Printf("| Messages delivered to the subscriptions | %d of %d |\n", r.Delivered, r.DeliveredExpected)
	fmt.Printf("| Memory, the started server with no subscriptions | %.0f MB |\n", r.RSSBaseMB)
	fmt.Printf("| Memory with %d idle subscriptions | %.0f MB |\n", r.IdleSubscriptions, r.RSSIdleMB)
	fmt.Printf("| Inbox first page, time to first byte: first request / median / 95th percentile | %.1f / %.1f / %.1f ms |\n", r.InboxColdMS, r.InboxP50MS, r.InboxP95MS)
	fmt.Printf("| Inbox, unread only / search, median | %.1f / %.1f ms |\n", r.UnreadP50MS, r.SearchP50MS)
	fmt.Printf("| Inbox, the server's own time (its log), median | %.1f ms |\n", r.InboxServerP50MS)
}
