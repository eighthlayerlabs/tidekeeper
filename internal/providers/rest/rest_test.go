package rest

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
)

func instant(time.Duration) <-chan time.Time {
	c := make(chan time.Time, 1)
	c <- time.Now()
	return c
}

func serve(t *testing.T, h http.HandlerFunc) (*Client, *url.URL) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL + "/x")
	return &Client{
		HTTP: NewHTTPClient(nil), Sleep: instant, Message: MessageField("message"), UserAgent: "tk-test",
		Header: http.Header{"Accept": {"application/json"}},
		Authorize: func(_ context.Context, r *http.Request) error {
			r.Header.Set("Authorization", "Bearer t")
			return nil
		},
	}, u
}

func TestDoClassifiesAndRetries(t *testing.T) {
	calls := 0
	c, u := serve(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Authorization") != "Bearer t" || r.Header.Get("User-Agent") != "tk-test" || r.Header.Get("Accept") != "application/json" {
			t.Errorf("headers: %v", r.Header)
		}
		switch r.URL.Query().Get("case") {
		case "limited":
			if calls < 3 {
				w.Header().Set("Retry-After", "2")
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "denied":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"nope"}`))
		case "missing":
			w.WriteHeader(http.StatusNotFound)
		case "broken":
			w.WriteHeader(http.StatusTeapot)
			_, _ = w.Write([]byte(`{"message":"short and stout"}`))
		case "forever":
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
		case "long":
			w.Header().Set("Retry-After", "3600")
			w.WriteHeader(http.StatusTooManyRequests)
		case "post":
			if r.Header.Get("Content-Type") != "application/json" {
				t.Error("JSON body without content type")
			}
			_, _ = w.Write([]byte(`{}`))
		}
	})
	with := func(k string) *url.URL {
		v := *u
		v.RawQuery = "case=" + k
		return &v
	}
	var out struct{ OK bool }
	if err := c.GetJSON(t.Context(), with("limited"), &out); err != nil || !out.OK || calls != 3 {
		t.Errorf("waits out 429: %v %v after %d calls", out, err, calls)
	}
	if err := c.GetJSON(t.Context(), with("denied"), &out); !errors.Is(err, providers.ErrDenied) || !strings.Contains(err.Error(), "nope") {
		t.Errorf("403: %v", err)
	}
	if err := c.GetJSON(t.Context(), with("missing"), &out); !errors.Is(err, ErrNotFound) {
		t.Errorf("404: %v", err)
	}
	var se *StatusError
	if err := c.GetJSON(t.Context(), with("broken"), &out); !errors.As(err, &se) || se.Code != http.StatusTeapot || se.Message != "short and stout" {
		t.Errorf("other status: %v", err)
	}
	for _, k := range []string{"forever", "long"} {
		if err := c.GetJSON(t.Context(), with(k), &out); !errors.Is(err, ErrRateLimited) {
			t.Errorf("%s: %v", k, err)
		}
	}
	resp, err := c.Do(t.Context(), http.MethodPost, with("post"), map[string]string{"a": "b"})
	if err != nil {
		t.Fatal(err)
	}
	Discard(resp)
}

func TestNoRedirectsAndBounds(t *testing.T) {
	c, u := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("big") != "" {
			_, _ = w.Write([]byte(`"` + strings.Repeat("x", MaxBodyBytes) + `"`))
			return
		}
		http.Redirect(w, r, "http://elsewhere.invalid/", http.StatusFound)
	})
	var out any
	if err := c.GetJSON(t.Context(), u, &out); err == nil || !strings.Contains(err.Error(), "302") {
		t.Errorf("redirects are not followed: %v", err)
	}
	big := *u
	big.RawQuery = "big=1"
	if err := c.GetJSON(t.Context(), &big, &out); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Errorf("bounded body: %v", err)
	}
}

func TestCancelWhileWaiting(t *testing.T) {
	c, u := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	})
	c.Sleep = func(time.Duration) <-chan time.Time { return nil }
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if resp, err := c.Do(ctx, http.MethodGet, u, nil); err == nil {
		Discard(resp)
		t.Error("a cancelled wait must fail")
	}
	if _, ok := RetryAfter(&http.Response{StatusCode: http.StatusTooManyRequests, Header: http.Header{}}, time.Now()); !ok {
		t.Error("429 without Retry-After still waits")
	}
	if MessageField("message")([]byte("not json")) != "" {
		t.Error("garbage has no message")
	}
}

// FuzzRetryAfter: a server's Retry-After never yields a negative wait
// (an overflow would retry at once, hammering a rate-limited API).
func FuzzRetryAfter(f *testing.F) {
	for _, s := range []string{"", "0", "30", "-1", "9223372036854775807", "99999999999", "Wed, 21 Oct 2026 07:28:00 GMT", "1e9"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, v string) {
		resp := &http.Response{StatusCode: http.StatusTooManyRequests, Header: http.Header{"Retry-After": {v}}}
		if d, limited := RetryAfter(resp, time.Now()); !limited || d < 0 {
			t.Fatalf("Retry-After %q: %v %v", v, d, limited)
		}
	})
}
