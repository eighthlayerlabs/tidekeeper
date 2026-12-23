package harbor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
)

const (
	maxPages     = 10000    // fail instead of looping
	maxBodyBytes = 32 << 20 // one page of JSON
)

// errPrecondition is Harbor's 412: an immutable tag, or an artifact still
// referenced by an index (docs/providers/harbor.md §4).
var errPrecondition = errors.New("refused by Harbor: immutable tag or referenced by an index (412)")

// apiError is Harbor's error body.
type apiError struct {
	Errors []struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"errors"`
}

// path builds an API path. Repository names are encoded twice (a/b ->
// a%252Fb), as the Harbor API requires.
func repoPath(project, name string, rest ...string) string {
	p := "/projects/" + url.PathEscape(project) + "/repositories/" + url.PathEscape(url.PathEscape(name))
	for _, r := range rest {
		p += "/" + url.PathEscape(r)
	}
	return p
}

// do sends one request to /api/v2.0 with basic auth and returns the
// response (2xx) or a classified error.
func (a *Adapter) do(ctx context.Context, method, path string, query url.Values) (*http.Response, error) {
	u, err := url.Parse(a.base + path) // keeps the double encoding in RawPath
	if err != nil {
		return nil, err
	}
	if query != nil {
		u.RawQuery = query.Encode()
	}
	return a.doURL(ctx, method, u)
}

func (a *Adapter) doURL(ctx context.Context, method string, u *url.URL) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(a.user, a.pass)
	req.Header.Set("Accept", "application/json")
	if a.userAgent != "" {
		req.Header.Set("User-Agent", a.userAgent)
	}
	resp, err := a.api.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", method, u.Path, err)
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp, nil
	}
	defer func() { _ = resp.Body.Close() }()
	return nil, statusError(method, u.Path, resp)
}

func statusError(method, path string, resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var e apiError
	msg := http.StatusText(resp.StatusCode)
	if json.Unmarshal(body, &e) == nil && len(e.Errors) > 0 {
		msg = e.Errors[0].Code + ": " + e.Errors[0].Message
	}
	var kind error
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		kind = providers.ErrDenied
	case http.StatusNotFound:
		kind = errNotFound
	case http.StatusPreconditionFailed:
		kind = errPrecondition
	default:
		return fmt.Errorf("%s %s: HTTP %d: %s", method, path, resp.StatusCode, msg)
	}
	return fmt.Errorf("%s %s: %s: %w", method, path, msg, kind)
}

var errNotFound = errors.New("not found")

// getJSON decodes one bounded response.
func (a *Adapter) getJSON(ctx context.Context, path string, query url.Values, out any) error {
	resp, err := a.do(ctx, http.MethodGet, path, query)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	return decode(resp, path, out)
}

func decode(resp *http.Response, path string, out any) error {
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return fmt.Errorf("GET %s: %w", path, err)
	}
	if len(body) > maxBodyBytes {
		return fmt.Errorf("GET %s: response larger than %d bytes", path, maxBodyBytes)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("GET %s: decode: %w", path, err)
	}
	return nil
}

// pages walks a paginated listing (page/page_size), following the Link
// header when present and otherwise asking for the next page until one
// comes back short. page receives each page's raw items.
func (a *Adapter) pages(ctx context.Context, path string, query url.Values, page func(json.RawMessage) (int, error)) error {
	if query == nil {
		query = url.Values{}
	}
	query.Set("page_size", strconv.Itoa(a.pageSize))
	for n := 1; n <= maxPages; n++ {
		query.Set("page", strconv.Itoa(n))
		resp, err := a.do(ctx, http.MethodGet, path, query)
		if err != nil {
			return err
		}
		var raw json.RawMessage
		err = decode(resp, path, &raw)
		link := resp.Header.Get("Link")
		_ = resp.Body.Close()
		if err != nil {
			return err
		}
		count, err := page(raw)
		if err != nil {
			return fmt.Errorf("GET %s: %w", path, err)
		}
		if count < a.pageSize || (link != "" && !strings.Contains(link, `rel="next"`)) {
			return nil
		}
	}
	return fmt.Errorf("GET %s: more than %d pages", path, maxPages)
}
