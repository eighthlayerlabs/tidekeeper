package ghcr

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/rest"
)

const maxPages = 10000 // fail instead of looping

// errNotFound and errRateLimited are the shared REST client's.
var (
	errNotFound    = rest.ErrNotFound
	errRateLimited = rest.ErrRateLimited
	maxRetries     = rest.MaxRetries
	maxWait        = rest.MaxWait
)

func (a *Adapter) newClient(t http.RoundTripper) *rest.Client {
	return &rest.Client{
		HTTP: rest.NewHTTPClient(t),
		Authorize: func(_ context.Context, r *http.Request) error {
			r.Header.Set("Authorization", "Bearer "+a.token)
			return nil
		},
		Header: http.Header{
			"Accept":               {"application/vnd.github+json"},
			"X-Github-Api-Version": {apiVersion},
		},
		UserAgent: a.userAgent, Logger: a.log, RateLimit: rateLimitWait,
		Message: rest.MessageField("message"), Sleep: a.sleep,
	}
}

// rateLimitWait reads GitHub's rate-limit answer (docs/providers/ghcr.md
// §5): retry-after, else the reset time when nothing remains, else one
// minute for a 429. A plain 403 is a permission error.
func rateLimitWait(resp *http.Response, now time.Time) (time.Duration, bool) {
	if resp.StatusCode != http.StatusTooManyRequests && resp.StatusCode != http.StatusForbidden {
		return 0, false
	}
	if n, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && n >= 0 {
		return time.Duration(n) * time.Second, true
	}
	if resp.Header.Get("X-Ratelimit-Remaining") == "0" {
		if reset, err := strconv.ParseInt(resp.Header.Get("X-Ratelimit-Reset"), 10, 64); err == nil {
			return max(time.Unix(reset, 0).Sub(now)+time.Second, time.Second), true
		}
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return time.Minute, true
	}
	return 0, false
}

// endpoint builds an API URL. Package names keep their "/" encoded as %2F.
func (a *Adapter) endpoint(path string, query url.Values) (*url.URL, error) {
	u, err := url.Parse(a.apiBase + path)
	if err != nil {
		return nil, err
	}
	if query != nil {
		u.RawQuery = query.Encode()
	}
	return u, nil
}

func (a *Adapter) call(ctx context.Context, method string, u *url.URL) (*http.Response, error) {
	return a.client.Do(ctx, method, u, nil)
}

func (a *Adapter) getJSON(ctx context.Context, path string, query url.Values, out any) error {
	u, err := a.endpoint(path, query)
	if err != nil {
		return err
	}
	return a.client.GetJSON(ctx, u, out)
}

// pages walks a listing, following Link rel="next" on the same origin.
func (a *Adapter) pages(ctx context.Context, path string, query url.Values, page func(json.RawMessage) error) error {
	if query == nil {
		query = url.Values{}
	}
	query.Set("per_page", strconv.Itoa(a.pageSize))
	u, err := a.endpoint(path, query)
	if err != nil {
		return err
	}
	for n := 0; u != nil; n++ {
		if n == maxPages {
			return fmt.Errorf("GET %s: more than %d pages", path, maxPages)
		}
		resp, err := a.call(ctx, http.MethodGet, u)
		if err != nil {
			return err
		}
		link := resp.Header.Get("Link")
		var raw json.RawMessage
		err = rest.Decode(resp, &raw)
		_ = resp.Body.Close()
		if err != nil {
			return fmt.Errorf("GET %s: %w", path, err)
		}
		if err := page(raw); err != nil {
			return fmt.Errorf("GET %s: %w", path, err)
		}
		if u, err = providers.NextPage(u, link); err != nil {
			return fmt.Errorf("GET %s: %w", path, err)
		}
	}
	return nil
}
