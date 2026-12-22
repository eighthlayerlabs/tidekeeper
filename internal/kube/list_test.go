package kube

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

// pager serves /api/v1/pods in pages of 2 out of 5 items; when expireOnce is
// set, the first continued page answers 410 Gone.
type pager struct {
	expireOnce bool
	expired    atomic.Bool
	status     int
}

func (p *pager) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if p.status != 0 {
		w.WriteHeader(p.status)
		_, _ = w.Write([]byte(`{"message":"forbidden"}`))
		return
	}
	if r.URL.Query().Get("limit") != "500" || r.URL.Query().Has("resourceVersion") {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	start := 0
	if c := r.URL.Query().Get("continue"); c != "" {
		if p.expireOnce && !p.expired.Swap(true) {
			w.WriteHeader(http.StatusGone)
			return
		}
		_, _ = fmt.Sscan(c, &start)
	}
	var items []string
	for i := start; i < start+2 && i < 5; i++ {
		items = append(items, fmt.Sprintf(`{"n":%d}`, i))
	}
	cont := ""
	if start+2 < 5 {
		cont = fmt.Sprint(start + 2)
	}
	_, _ = fmt.Fprintf(w, `{"metadata":{"continue":%q},"items":[%s]}`, cont, strings.Join(items, ","))
}

func listAll(t *testing.T, p *pager) ([]int, int, error) {
	t.Helper()
	srv := httptest.NewServer(p)
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	c := NewClient(Config{Server: u}, nil)
	var got []int
	resets := 0
	err := c.List(context.Background(), "/api/v1/pods", func() { got, resets = nil, resets+1 }, func(raw json.RawMessage) error {
		var it struct{ N int }
		if err := json.Unmarshal(raw, &it); err != nil {
			return err
		}
		got = append(got, it.N)
		return nil
	})
	return got, resets, err
}

func TestListPaginates(t *testing.T) {
	got, resets, err := listAll(t, &pager{})
	if err != nil || fmt.Sprint(got) != "[0 1 2 3 4]" || resets != 0 {
		t.Fatalf("%v %d %v", got, resets, err)
	}
}

func TestListRestartsOnExpiredContinue(t *testing.T) {
	got, resets, err := listAll(t, &pager{expireOnce: true})
	if err != nil || fmt.Sprint(got) != "[0 1 2 3 4]" || resets != 1 {
		t.Fatalf("a restart must discard the first page: %v %d %v", got, resets, err)
	}
}

func TestListErrors(t *testing.T) {
	if _, _, err := listAll(t, &pager{status: http.StatusUnauthorized}); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("401: %v", err)
	}
	if _, _, err := listAll(t, &pager{status: http.StatusForbidden}); err == nil || !strings.Contains(err.Error(), "forbidden") {
		t.Fatalf("403: %v", err)
	}
}
