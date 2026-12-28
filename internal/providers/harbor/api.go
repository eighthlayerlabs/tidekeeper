package harbor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/eighthlayerlabs/tidekeeper/internal/providers/rest"
)

// errPrecondition is Harbor's 412: an immutable tag, or an artifact still
// referenced by an index (docs/providers/harbor.md §4).
var errPrecondition = errors.New("refused by Harbor: immutable tag or referenced by an index (412)")

// errNotFound is the shared REST client's 404.
var errNotFound = rest.ErrNotFound

// apiMessage reads Harbor's error body: {"errors": [{"code", "message"}]}.
func apiMessage(body []byte) string {
	var e struct {
		Errors []struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	if json.Unmarshal(body, &e) != nil || len(e.Errors) == 0 {
		return ""
	}
	return e.Errors[0].Code + ": " + e.Errors[0].Message
}

// repoPath builds an API path. Repository names are encoded twice (a/b ->
// a%252Fb), as the Harbor API requires.
func repoPath(project, name string, rest ...string) string {
	p := "/projects/" + url.PathEscape(project) + "/repositories/" + url.PathEscape(url.PathEscape(name))
	for _, r := range rest {
		p += "/" + url.PathEscape(r)
	}
	return p
}

// do sends one request to /api/v2.0 through the shared REST client (basic
// auth, no redirects, rate limits waited out) and returns the response
// (2xx) or a classified error; a 412 is errPrecondition.
func (a *Adapter) do(ctx context.Context, method, path string, query url.Values) (*http.Response, error) {
	u, err := url.Parse(a.base + path) // keeps the double encoding in RawPath
	if err != nil {
		return nil, err
	}
	if query != nil {
		u.RawQuery = query.Encode()
	}
	resp, err := a.api.Do(ctx, method, u, nil)
	var se *rest.StatusError
	if errors.As(err, &se) && se.Code == http.StatusPreconditionFailed {
		return nil, fmt.Errorf("%s %s: %s: %w", se.Method, se.Path, se.Message, errPrecondition)
	}
	return resp, err
}

// getJSON decodes one bounded response.
func (a *Adapter) getJSON(ctx context.Context, path string, query url.Values, out any) error {
	resp, err := a.do(ctx, http.MethodGet, path, query)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if err := rest.Decode(resp, out); err != nil {
		return fmt.Errorf("GET %s: decode: %w", path, err)
	}
	return nil
}

// pages walks a paginated listing (page/page_size), asking for the next
// page until one comes back short or the Link header has no rel="next".
// page receives each page's raw items.
func (a *Adapter) pages(ctx context.Context, path string, query url.Values, page func(json.RawMessage) (int, error)) error {
	if query == nil {
		query = url.Values{}
	}
	query.Set("page_size", strconv.Itoa(a.pageSize))
	for n := 1; n <= rest.MaxPages; n++ {
		query.Set("page", strconv.Itoa(n))
		resp, err := a.do(ctx, http.MethodGet, path, query)
		if err != nil {
			return err
		}
		var raw json.RawMessage
		err = rest.Decode(resp, &raw)
		link := resp.Header.Get("Link")
		_ = resp.Body.Close()
		if err != nil {
			return fmt.Errorf("GET %s: decode: %w", path, err)
		}
		count, err := page(raw)
		if err != nil {
			return fmt.Errorf("GET %s: %w", path, err)
		}
		if count < a.pageSize || (link != "" && !strings.Contains(link, `rel="next"`)) {
			return nil
		}
	}
	return fmt.Errorf("GET %s: more than %d pages", path, rest.MaxPages)
}
