// Package sources looks up TV, movie and music details from online databases.
package sources

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// UserAgent is sent with every request; MusicBrainz requires a meaningful one.
var UserAgent = "ScrapeExpectations/1.0"

// SystemProxy, when set, returns the operating system's proxy (e.g. Windows' proxy
// setting), used when no HTTP(S)_PROXY environment variable is set.
var SystemProxy func() string

var httpClient = &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{
	Proxy: func(r *http.Request) (*url.URL, error) {
		if u, err := http.ProxyFromEnvironment(r); u != nil || err != nil {
			return u, err
		}
		if SystemProxy != nil {
			if p := strings.TrimSpace(SystemProxy()); p != "" {
				if !strings.Contains(p, "://") {
					p = "http://" + p
				}
				return url.Parse(p)
			}
		}
		return nil, nil
	},
	ForceAttemptHTTP2:   true,
	TLSHandshakeTimeout: 15 * time.Second,
	IdleConnTimeout:     60 * time.Second,
}}

// connErr explains a failed connection in plain words, without the request URL
// (which can contain an API key).
func connErr(rawURL string, err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	host := hostOf(rawURL)
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "no such host"), strings.Contains(msg, "dns"):
		return fmt.Errorf("couldn't find %s (check the internet connection)", host)
	case strings.Contains(msg, "certificate"), strings.Contains(msg, "x509"), strings.Contains(msg, "tls"):
		return fmt.Errorf("secure connection to %s failed: a firewall, antivirus or proxy may be inspecting HTTPS (%v)", host, err)
	case strings.Contains(msg, "timeout"), strings.Contains(msg, "deadline"):
		return fmt.Errorf("no reply from %s: a firewall, antivirus or proxy may be blocking this app", host)
	case strings.Contains(msg, "refused"), strings.Contains(msg, "forbidden"), strings.Contains(msg, "actively refused"):
		return fmt.Errorf("connection to %s was refused: a firewall, antivirus or proxy may be blocking this app (%v)", host, err)
	}
	return fmt.Errorf("couldn't connect to %s: %v", host, err)
}

// serverMessage pulls a readable error out of an API's JSON error body.
func serverMessage(b []byte) string {
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return ""
	}
	for _, k := range []string{"Error", "error", "status_message", "message"} {
		if v, ok := m[k].(string); ok && v != "" {
			return v
		}
	}
	return ""
}

// limiter keeps at least `gap` between requests to one service.
type limiter struct {
	mu   sync.Mutex
	gap  time.Duration
	last time.Time
}

func (l *limiter) wait(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if d := time.Until(l.last.Add(l.gap)); d > 0 {
		select {
		case <-time.After(d):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	l.last = time.Now()
	return nil
}

// ErrNeedKey is returned when a source needs an API key that has not been set.
type ErrNeedKey struct{ Source string }

func (e ErrNeedKey) Error() string {
	return e.Source + " needs an API key. Add it in Settings."
}

type request struct {
	method  string
	url     string
	headers map[string]string
	body    any
	lim     *limiter
}

// fetch performs a request, retrying briefly on rate limits and server errors,
// and returns the (decompressed) body.
func fetch(ctx context.Context, r request) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt < 4; attempt++ {
		if r.lim != nil {
			if err := r.lim.wait(ctx); err != nil {
				return nil, err
			}
		}
		var body io.Reader
		if r.body != nil {
			b, _ := json.Marshal(r.body)
			body = strings.NewReader(string(b))
		}
		method := r.method
		if method == "" {
			method = "GET"
		}
		req, err := http.NewRequestWithContext(ctx, method, r.url, body)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", UserAgent)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Accept-Encoding", "gzip")
		if r.body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		for k, v := range r.headers {
			req.Header.Set(k, v)
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			lastErr = connErr(r.url, err)
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			select { // a short pause before trying again, cut short by Stop
			case <-time.After(time.Duration(attempt+1) * time.Second):
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			continue
		}
		data, err := readBody(resp)
		resp.Body.Close()
		if err != nil {
			lastErr = err
			continue
		}
		switch {
		case resp.StatusCode == 429 || resp.StatusCode == 503 || resp.StatusCode == 502:
			wait := time.Duration(attempt+1) * 2 * time.Second
			if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s > 0 && s < 30 {
				wait = time.Duration(s) * time.Second
			}
			lastErr = fmt.Errorf("%s is busy (HTTP %d)", hostOf(r.url), resp.StatusCode)
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			continue
		case resp.StatusCode == 401 || resp.StatusCode == 403:
			if m := serverMessage(data); m != "" {
				if strings.Contains(strings.ToLower(m), "invalid api key") && strings.Contains(r.url, "omdbapi") {
					return nil, fmt.Errorf("OMDb says the key is invalid. New OMDb keys only work after you click the activation link OMDb emails you")
				}
				return nil, fmt.Errorf("%s says: %s", hostOf(r.url), m)
			}
			return nil, fmt.Errorf("%s refused the request (HTTP %d) - check the API key in Settings", hostOf(r.url), resp.StatusCode)
		case resp.StatusCode == 404:
			return nil, errNotFound
		case resp.StatusCode >= 400:
			if m := serverMessage(data); m != "" {
				return nil, fmt.Errorf("%s says: %s", hostOf(r.url), m)
			}
			msg := strings.TrimSpace(string(data))
			if len(msg) > 200 {
				msg = msg[:200]
			}
			return nil, fmt.Errorf("%s returned HTTP %d: %s", hostOf(r.url), resp.StatusCode, msg)
		}
		return data, nil
	}
	return nil, lastErr
}

var errNotFound = errors.New("not found")

func readBody(resp *http.Response) ([]byte, error) {
	var rd io.Reader = resp.Body
	if strings.EqualFold(resp.Header.Get("Content-Encoding"), "gzip") {
		gz, err := gzip.NewReader(resp.Body)
		if err != nil {
			return nil, err
		}
		defer gz.Close()
		rd = gz
	}
	b, err := io.ReadAll(io.LimitReader(rd, 64<<20))
	if err != nil {
		return nil, err
	}
	// some servers gzip without saying so
	if len(b) > 2 && b[0] == 0x1f && b[1] == 0x8b {
		if gz, err := gzip.NewReader(strings.NewReader(string(b))); err == nil {
			if u, err := io.ReadAll(gz); err == nil {
				return u, nil
			}
		}
	}
	return b, nil
}

func getJSON(ctx context.Context, r request, v any) error {
	b, err := fetch(ctx, r)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("unexpected reply from %s: %v", hostOf(r.url), err)
	}
	return nil
}

func hostOf(u string) string {
	if p, err := url.Parse(u); err == nil {
		return p.Host
	}
	return u
}

// yearOf takes the year from "2019-05-01" or "2005–2013".
func yearOf(s string) int {
	if len(s) >= 4 {
		if y, err := strconv.Atoi(s[:4]); err == nil {
			return y
		}
	}
	return 0
}

func shorten(s string, n int) string {
	s = strings.TrimSpace(stripHTML(s))
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func stripHTML(s string) string {
	var b strings.Builder
	in := false
	for _, r := range s {
		switch {
		case r == '<':
			in = true
		case r == '>':
			in = false
		case !in:
			b.WriteRune(r)
		}
	}
	return b.String()
}
