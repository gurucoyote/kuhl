package kpm

// Talking to a registry: the abbreviated packument (Accept:
// application/vnd.npm.install-v1+json) has everything resolution needs -
// versions, dependencies, dist.tarball and dist.integrity.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
)

// Client is one registry connection.
type Client struct {
	Base string
	HTTP *http.Client
	// Idle fails a request when nothing arrives for this long. There is no
	// total deadline: a big tarball on a slow line that keeps moving must
	// finish.
	Idle time.Duration
}

// NewClient returns a client for a base URL.
func NewClient(base string) *Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	tr.TLSHandshakeTimeout = 10 * time.Second
	tr.ResponseHeaderTimeout = 60 * time.Second
	return &Client{Base: strings.TrimRight(base, "/"), HTTP: &http.Client{Transport: tr}, Idle: 60 * time.Second}
}

// do sends req with client and cancels it once nothing has arrived for
// c.Idle; every read that returns bytes restarts that clock.
func (c *Client) do(client *http.Client, req *http.Request) (*http.Response, error) {
	ctx, cancel := context.WithCancel(req.Context())
	b := &idleBody{idle: c.Idle, cancel: cancel}
	b.timer = time.AfterFunc(c.Idle, func() { b.stalled.Store(true); cancel() })
	resp, err := client.Do(req.WithContext(ctx))
	if err != nil {
		b.timer.Stop()
		cancel()
		return nil, err
	}
	b.ReadCloser = resp.Body
	resp.Body = b
	return resp, nil
}

// idleBody is a response body whose reads keep the idle timer of do from
// firing.
type idleBody struct {
	io.ReadCloser
	idle    time.Duration
	timer   *time.Timer
	stalled atomic.Bool
	cancel  context.CancelFunc
}

func (b *idleBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if n > 0 {
		b.timer.Reset(b.idle)
	}
	if err != nil && err != io.EOF && b.stalled.Load() {
		err = fmt.Errorf("no data for %v: %w", b.idle, err)
	}
	return n, err
}

func (b *idleBody) Close() error {
	b.timer.Stop()
	b.cancel()
	return b.ReadCloser.Close()
}

// Manifest is one published version, reduced to what kpm needs.
type Manifest struct {
	Name    string            `json:"name"`
	Version string            `json:"version"`
	Deps    map[string]string `json:"dependencies"`
	Dist    struct {
		Tarball   string `json:"tarball"`
		Integrity string `json:"integrity"`
		Shasum    string `json:"shasum"`
	} `json:"dist"`
}

// Packument is the answer to /<name>: the versions we may choose from.
type Packument struct {
	Name     string              `json:"name"`
	DistTags map[string]string   `json:"dist-tags"`
	Versions map[string]Manifest `json:"versions"`
}

// packumentURL builds /<name>, escaping the scope slash.
func (c *Client) packumentURL(name string) string {
	return c.Base + "/" + strings.ReplaceAll(name, "/", "%2f")
}

// Packument fetches the version list of one package.
func (c *Client) Packument(name string) (*Packument, error) {
	req, err := http.NewRequest(http.MethodGet, c.packumentURL(name), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.npm.install-v1+json")
	resp, err := c.do(c.HTTP, req)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("package %q does not exist in %s", name, c.Base)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: registry answered %s", name, resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	var p Packument
	if err := json.Unmarshal(body, &p); err != nil {
		return nil, fmt.Errorf("%s: reading packument: %w", name, err)
	}
	if len(p.Versions) == 0 {
		return nil, fmt.Errorf("package %q has no published version", name)
	}
	return &p, nil
}

// PickVersion resolves a range to the highest matching published version.
// Prereleases are only considered when the range names one.
func (p *Packument) PickVersion(spec string) (Manifest, error) {
	spec = strings.TrimSpace(spec)
	if spec == "latest" || spec == "" {
		if v, ok := p.DistTags["latest"]; ok {
			spec = v
		}
	}
	if v, ok := p.DistTags[spec]; ok && !strings.ContainsAny(spec, "^~<>=*x ") {
		// A dist tag such as "next" names a version directly.
		if m, ok := p.Versions[v]; ok {
			return m, nil
		}
	}
	wantPre := strings.Contains(spec, "-")
	var best Manifest
	var bestV Version
	var bestName string
	for version, m := range p.Versions {
		v, err := ParseVersion(version)
		if err != nil {
			continue
		}
		if v.Pre != "" && !wantPre {
			continue
		}
		if !MatchSpec(version, spec) {
			continue
		}
		if bestName == "" || v.Compare(bestV) > 0 {
			best = Manifest{Name: m.Name, Version: version, Deps: m.Deps, Dist: m.Dist}
			bestV = v
			bestName = version
		}
	}
	if bestName == "" {
		return Manifest{}, fmt.Errorf("no version of %q satisfies %q", p.Name, spec)
	}
	return best, nil
}

// FetchTarball downloads a tarball, refusing a host other than the registry's.
func (c *Client) FetchTarball(rawURL, allowHost string) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("refusing unsupported scheme %q", u.Scheme)
	}
	if allowHost != "" && u.Host != allowHost {
		return nil, fmt.Errorf("refusing to download from %q: only %q is allowed", u.Host, allowHost)
	}
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	// The client follows redirects by itself, and a registry could use one to
	// point the download at any host. The same check therefore runs on every
	// hop, and a copy of the client keeps this rule out of the shared one.
	client := *c.HTTP
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return fmt.Errorf("too many redirects")
		}
		if next.URL.Scheme != "http" && next.URL.Scheme != "https" {
			return fmt.Errorf("refusing redirect to unsupported scheme %q", next.URL.Scheme)
		}
		if allowHost != "" && next.URL.Host != allowHost {
			return fmt.Errorf("refusing redirect to %q: only %q is allowed", next.URL.Host, allowHost)
		}
		return nil
	}
	resp, err := c.do(&client, req)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", rawURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: registry answered %s", rawURL, resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	return body, nil
}

func hostOf(base string) string {
	u, err := url.Parse(base)
	if err != nil {
		return ""
	}
	return u.Host
}
