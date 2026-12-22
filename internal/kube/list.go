package kube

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
)

const (
	// pageSize is the limit of each list page (ADR 0005).
	pageSize = 500
	// maxRestarts bounds list restarts after an expired continue token.
	maxRestarts = 3
	// maxListPages bounds one list (fail closed instead of looping).
	maxListPages = 10000
)

// errExpired: the continue token expired (410 Gone); the list must restart.
var errExpired = errors.New("list continue token expired")

// List reads every item of a cluster-wide list path (e.g. /api/v1/pods) in
// pages and calls item for each raw item. Reads are consistent ("most
// recent", resourceVersion unset); when a continue token expires the whole
// list restarts, so pages of two snapshots are never mixed. reset is called
// before a restart to discard partial results.
func (c *Client) List(ctx context.Context, path string, reset func(), item func(json.RawMessage) error) error {
	for attempt := 0; ; attempt++ {
		err := c.listOnce(ctx, path, item)
		if !errors.Is(err, errExpired) || attempt >= maxRestarts {
			return err
		}
		reset()
	}
}

func (c *Client) listOnce(ctx context.Context, path string, item func(json.RawMessage) error) error {
	cont := ""
	for page := 0; ; page++ {
		if page >= maxListPages {
			return fmt.Errorf("GET %s: more than %d pages", path, maxListPages)
		}
		var body struct {
			Metadata struct {
				Continue string `json:"continue"`
			} `json:"metadata"`
			Items []json.RawMessage `json:"items"`
		}
		if err := c.getPage(ctx, path, cont, &body); err != nil {
			return err
		}
		for _, it := range body.Items {
			if err := item(it); err != nil {
				return fmt.Errorf("GET %s: %w", path, err)
			}
		}
		if cont = body.Metadata.Continue; cont == "" {
			return nil
		}
	}
}

// getPage requests one page; path may carry its own query (labelSelector).
func (c *Client) getPage(ctx context.Context, path, cont string, out any) error {
	p, rawQuery, _ := strings.Cut(path, "?")
	q, err := url.ParseQuery(rawQuery)
	if err != nil {
		return fmt.Errorf("GET %s: %w", path, err)
	}
	q.Set("limit", strconv.Itoa(pageSize))
	if cont != "" {
		q.Set("continue", cont)
	}
	u := *c.cfg.Server
	u.Path, u.RawQuery = p, q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if err := c.authorize(req); err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("GET %s: %w", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusGone {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBody))
		return errExpired
	}
	return decodeList(resp, path, out)
}

// decodeList is decode with a larger bound: a page of 500 pods can be big.
func decodeList(resp *http.Response, path string, out any) error {
	const maxPage = 64 << 20
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxPage+1))
	if err != nil {
		return fmt.Errorf("GET %s: %w", path, err)
	}
	if len(b) > maxPage {
		return fmt.Errorf("GET %s: page larger than %d bytes", path, maxPage)
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return fmt.Errorf("GET %s: %w", path, ErrUnauthorized)
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("GET %s: HTTP %d: %s", path, resp.StatusCode, apiMessage(b))
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("GET %s: decode: %w", path, err)
	}
	return nil
}
