// Package rest is the small JSON-over-HTTP client shared by the adapters of
// provider REST APIs (Harbor, GHCR, Docker Hub, DigitalOcean, GAR): authorization
// per request, bounded bodies, error classification, and waiting out rate
// limits. Standard library only.
package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
)

const (
	// MaxBodyBytes bounds one JSON response.
	MaxBodyBytes = 32 << 20
	// MaxRetries bounds the waits for one rate-limited call.
	MaxRetries = 3
	// MaxWait is the longest single wait accepted; longer ones fail.
	MaxWait = 5 * time.Minute
	// MaxPages bounds every paginated listing: a provider that never ends
	// one fails the listing instead of looping.
	MaxPages = 10000
)

var (
	// ErrNotFound wraps 404 answers.
	ErrNotFound = errors.New("not found")
	// ErrRateLimited reports a call still limited after MaxRetries waits, or
	// asked to wait longer than MaxWait.
	ErrRateLimited = errors.New("rate limited by the provider API")
)

// Client calls one REST API.
type Client struct {
	HTTP *http.Client
	// Authorize sets credentials on each request (bearer token, basic…).
	Authorize func(context.Context, *http.Request) error
	Header    http.Header // extra headers on every request
	UserAgent string
	Logger    *slog.Logger
	// RateLimit reports how long to wait before retrying a response; nil
	// uses RetryAfter (429 with Retry-After, else one minute).
	RateLimit func(resp *http.Response, now time.Time) (time.Duration, bool)
	// Message extracts the provider's error message from a body.
	Message func(body []byte) string
	// Sleep waits (tests replace it); nil uses time.After.
	Sleep func(time.Duration) <-chan time.Time
}

// NewHTTPClient returns a client that never follows redirects, so
// credentials are not replayed to another host.
func NewHTTPClient(t http.RoundTripper) *http.Client {
	if t == nil {
		t = http.DefaultTransport
	}
	return &http.Client{
		Transport: t, Timeout: 2 * time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// Do sends a request (body may be nil; JSON-encoded otherwise), waiting
// and retrying while rate-limited, and returns a 2xx response or a
// classified error: providers.ErrDenied (401/403), ErrNotFound (404).
func (c *Client) Do(ctx context.Context, method string, u *url.URL, body any) (*http.Response, error) {
	raw, err := encode(body)
	if err != nil {
		return nil, err
	}
	for attempt := 0; ; attempt++ {
		resp, err := c.send(ctx, method, u, raw)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return resp, nil
		}
		wait, limited := c.limit(resp)
		if !limited {
			defer func() { _ = resp.Body.Close() }()
			return nil, c.statusError(method, u.Path, resp)
		}
		_ = resp.Body.Close()
		if attempt == MaxRetries || wait > MaxWait {
			return nil, fmt.Errorf("%s %s: %w (retry after %s)", method, u.Path, ErrRateLimited, wait)
		}
		if err := c.wait(ctx, wait, u.Path); err != nil {
			return nil, err
		}
	}
}

func encode(body any) ([]byte, error) {
	if body == nil {
		return nil, nil
	}
	return json.Marshal(body)
}

func (c *Client) limit(resp *http.Response) (time.Duration, bool) {
	if c.RateLimit != nil {
		return c.RateLimit(resp, time.Now())
	}
	return RetryAfter(resp, time.Now())
}

func (c *Client) wait(ctx context.Context, d time.Duration, path string) error {
	if c.Logger != nil {
		c.Logger.Warn("provider API rate limit, waiting", "wait", d.String(), "path", path)
	}
	sleep := c.Sleep
	if sleep == nil {
		sleep = time.After
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-sleep(d):
		return nil
	}
}

func (c *Client) send(ctx context.Context, method string, u *url.URL, raw []byte) (*http.Response, error) {
	var rd io.Reader
	if raw != nil {
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), rd)
	if err != nil {
		return nil, err
	}
	for k, v := range c.Header {
		req.Header[k] = v
	}
	if raw != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	if c.Authorize != nil {
		if err := c.Authorize(ctx, req); err != nil {
			return nil, err
		}
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", method, u.Path, err)
	}
	return resp, nil
}

// RetryAfter is the default rate-limit reading: 429, waiting Retry-After
// seconds, or one minute without it.
func RetryAfter(resp *http.Response, _ time.Time) (time.Duration, bool) {
	if resp.StatusCode != http.StatusTooManyRequests {
		return 0, false
	}
	if n, err := strconv.ParseInt(resp.Header.Get("Retry-After"), 10, 64); err == nil && n >= 0 {
		if n > int64(math.MaxInt64/time.Second) {
			return time.Duration(math.MaxInt64), true // more than MaxWait: give up
		}
		return time.Duration(n) * time.Second, true
	}
	return time.Minute, true
}

func (c *Client) statusError(method, path string, resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	msg := http.StatusText(resp.StatusCode)
	if c.Message != nil {
		if m := c.Message(body); m != "" {
			msg = m
		}
	}
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("%s %s: %s: %w", method, path, msg, providers.ErrDenied)
	case http.StatusNotFound:
		return fmt.Errorf("%s %s: %s: %w", method, path, msg, ErrNotFound)
	}
	return &StatusError{Method: method, Path: path, Code: resp.StatusCode, Message: msg}
}

// StatusError is any other non-2xx answer.
type StatusError struct {
	Method, Path string
	Code         int
	Message      string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("%s %s: HTTP %d: %s", e.Method, e.Path, e.Code, e.Message)
}

// Decode reads a bounded JSON body into out (the caller closes it).
func Decode(resp *http.Response, out any) error {
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxBodyBytes+1))
	if err != nil {
		return err
	}
	if len(body) > MaxBodyBytes {
		return fmt.Errorf("response larger than %d bytes", MaxBodyBytes)
	}
	return json.Unmarshal(body, out)
}

// GetJSON GETs u and decodes the answer into out.
func (c *Client) GetJSON(ctx context.Context, u *url.URL, out any) error {
	resp, err := c.Do(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if err := Decode(resp, out); err != nil {
		return fmt.Errorf("GET %s: %w", u.Path, err)
	}
	return nil
}

// Discard closes a response whose body is not needed.
func Discard(resp *http.Response) {
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	_ = resp.Body.Close()
}

// MessageField returns a Message func reading one top-level string field.
func MessageField(name string) func([]byte) string {
	return func(b []byte) string {
		var m map[string]any
		if json.Unmarshal(b, &m) != nil {
			return ""
		}
		s, _ := m[name].(string)
		return s
	}
}
