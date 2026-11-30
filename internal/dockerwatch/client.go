// SPDX-License-Identifier: AGPL-3.0-only

package dockerwatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// The Engine API versions the companion speaks: it asks the daemon for the
// newest it has (GET /_ping's API-Version), up to MaxAPI, and refuses one
// older than MinAPI. Every field it reads (events' Type, Action, Actor and
// timeNano; inspect's Image, State.Health, HostConfig.Memory) is in each of
// them. Tested against Docker 29.7 (1.55) and 29.10 (1.57) for real, and
// against events written at 1.41 (testdata/events).
const (
	MinAPI = "1.41" // Docker 20.10
	MaxAPI = "1.57" // Docker 29.10, the newest tested
)

// Client talks to the Docker Engine API over its Unix socket or plain TCP
// (a socket proxy), with GET requests only: get is the one place a request
// is made, and it can make no other kind.
type Client struct {
	short   *http.Client // ping, version, info, inspect, list
	stream  *http.Client // events: no timeout
	base    string
	version string
}

// NewClient for DOCKER_HOST (unix:///path or tcp://host:port).
func NewClient(dockerHost string) (*Client, error) {
	network, addr, err := dockerAddress(dockerHost)
	if err != nil {
		return nil, err
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, addr)
		},
		MaxIdleConns:          4,
		IdleConnTimeout:       90 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		DisableCompression:    true,
	}
	base := "http://docker"
	if network == "tcp" {
		base = "http://" + addr
	}
	return &Client{short: &http.Client{Transport: tr, Timeout: 15 * time.Second}, stream: &http.Client{Transport: tr}, base: base}, nil
}

// get is the companion's only request to Docker: a GET.
func (c *Client) get(ctx context.Context, hc *http.Client, path string, q url.Values) (*http.Response, error) {
	u := c.base + path
	if c.version != "" && path != "/_ping" {
		u = c.base + "/v" + c.version + path
	}
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	res, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		defer func() { _ = res.Body.Close() }()
		var e struct {
			Message string `json:"message"`
		}
		_ = json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&e)
		return nil, &APIError{Status: res.StatusCode, Path: path, Message: e.Message}
	}
	return res, nil
}

// APIError is an answer other than 200.
type APIError struct {
	Status        int
	Path, Message string
}

func (e *APIError) Error() string {
	if e.Status == http.StatusForbidden {
		return fmt.Sprintf("Docker (or the socket proxy in front of it) refused GET %s: 403 %s", e.Path, e.Message)
	}
	return fmt.Sprintf("GET %s: %d %s", e.Path, e.Status, e.Message)
}

func (c *Client) getJSON(ctx context.Context, path string, q url.Values, v any) error {
	res, err := c.get(ctx, c.short, path, q)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	return json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(v)
}

// Daemon is what the companion knows of the Docker it talks to.
type Daemon struct {
	Version, API, MinAPI, Asked string
}

// Negotiate picks the API version, from GET /_ping and GET /version.
func (c *Client) Negotiate(ctx context.Context) (Daemon, error) {
	c.version = ""
	res, err := c.get(ctx, c.short, "/_ping", nil)
	if err != nil {
		return Daemon{}, err
	}
	_ = res.Body.Close()
	var v struct {
		Version       string `json:"Version"`
		APIVersion    string `json:"ApiVersion"`
		MinAPIVersion string `json:"MinAPIVersion"`
	}
	if err := c.getJSON(ctx, "/version", nil, &v); err != nil {
		return Daemon{}, err
	}
	d := Daemon{Version: v.Version, API: v.APIVersion, MinAPI: v.MinAPIVersion}
	if d.API == "" {
		d.API = res.Header.Get("Api-Version")
	}
	asked, err := pickVersion(d.API, d.MinAPI)
	if err != nil {
		return d, fmt.Errorf("this daemon (Docker %s): %w", d.Version, err)
	}
	d.Asked, c.version = asked, asked
	return d, nil
}

// pickVersion is the newest of the daemon's and MaxAPI, if it is MinAPI or later.
func pickVersion(daemon, daemonMin string) (string, error) {
	if daemon == "" {
		return "", errors.New("it does not say its API version")
	}
	asked := daemon
	if apiLess(MaxAPI, daemon) {
		asked = MaxAPI
	}
	if apiLess(asked, MinAPI) {
		return "", fmt.Errorf("its API is %s; the companion needs %s (Docker 20.10) or later", daemon, MinAPI)
	}
	if daemonMin != "" && apiLess(asked, daemonMin) {
		return "", fmt.Errorf("it no longer accepts API %s (it needs %s or later): use a newer skirl-docker", asked, daemonMin)
	}
	return asked, nil
}

// apiLess compares API versions such as 1.41 and 1.9.
func apiLess(a, b string) bool {
	am, an := splitAPI(a)
	bm, bn := splitAPI(b)
	if am != bm {
		return am < bm
	}
	return an < bn
}

func splitAPI(v string) (int, int) {
	maj, min, _ := strings.Cut(v, ".")
	x, _ := strconv.Atoi(maj)
	y, _ := strconv.Atoi(min)
	return x, y
}

// HostName is the daemon's (GET /info's Name).
func (c *Client) HostName(ctx context.Context) (string, error) {
	var info struct {
		Name string `json:"Name"`
	}
	if err := c.getJSON(ctx, "/info", nil, &info); err != nil {
		return "", err
	}
	return info.Name, nil
}

// Summary is a running container from GET /containers/json.
type Summary struct {
	ID, Name, Image, ImageID string
	HasHealth                bool
	Notify                   string // the skirl.notify label
}

// Running lists the running containers.
func (c *Client) Running(ctx context.Context) ([]Summary, error) {
	var list []struct {
		ID      string            `json:"Id"`
		Names   []string          `json:"Names"`
		Image   string            `json:"Image"`
		ImageID string            `json:"ImageID"`
		Status  string            `json:"Status"`
		Labels  map[string]string `json:"Labels"`
	}
	if err := c.getJSON(ctx, "/containers/json", nil, &list); err != nil {
		return nil, err
	}
	out := make([]Summary, 0, len(list))
	for _, s := range list {
		name := ""
		if len(s.Names) > 0 {
			name = strings.TrimPrefix(s.Names[0], "/")
		}
		out = append(out, Summary{
			ID: s.ID, Name: name, Image: s.Image, ImageID: s.ImageID,
			HasHealth: strings.Contains(s.Status, "health"), Notify: s.Labels["skirl.notify"],
		})
	}
	return out, nil
}

// InspectInfo reads what the rules need of a container; false when it is gone.
func (c *Client) InspectInfo(ctx context.Context, id string) (Info, bool, error) {
	var v struct {
		Image string `json:"Image"`
		State struct {
			Health *struct {
				Log []struct {
					Output string `json:"Output"`
				} `json:"Log"`
			} `json:"Health"`
		} `json:"State"`
		Config struct {
			Healthcheck *struct {
				Test []string `json:"Test"`
			} `json:"Healthcheck"`
		} `json:"Config"`
		HostConfig struct {
			Memory int64 `json:"Memory"`
		} `json:"HostConfig"`
	}
	err := c.getJSON(ctx, "/containers/"+url.PathEscape(id)+"/json", nil, &v)
	var api *APIError
	if errors.As(err, &api) && api.Status == http.StatusNotFound {
		return Info{}, false, nil
	}
	if err != nil {
		return Info{}, false, err
	}
	info := Info{ImageID: v.Image, MemoryLimit: v.HostConfig.Memory}
	hc := v.Config.Healthcheck
	info.HasHealth = v.State.Health != nil || (hc != nil && len(hc.Test) > 0 && hc.Test[0] != "NONE")
	if h := v.State.Health; h != nil && len(h.Log) > 0 {
		info.HealthOutput = h.Log[len(h.Log)-1].Output
	}
	return info, true, nil
}

// Events opens the stream of container events since a time (zero: from
// now), filtered to Actions. The caller closes it.
func (c *Client) Events(ctx context.Context, since time.Time) (io.ReadCloser, error) {
	f, _ := json.Marshal(map[string][]string{"type": {"container"}, "event": Actions})
	q := url.Values{"filters": {string(f)}}
	if !since.IsZero() {
		q.Set("since", fmt.Sprintf("%d.%09d", since.Unix(), since.Nanosecond()))
	}
	res, err := c.get(ctx, c.stream, "/events", q)
	if err != nil {
		return nil, err
	}
	return res.Body, nil
}
