package kube

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"
)

// maxBody bounds API responses read by this client.
const maxBody = 8 << 20

// ErrUnauthorized is returned when the API server rejects the credentials (401).
var ErrUnauthorized = errors.New("credentials rejected by the API server")

// Client calls one API server.
type Client struct {
	cfg  Config
	http *http.Client
}

// NewClient builds a client. transport overrides the network (tests).
func NewClient(cfg Config, transport http.RoundTripper) *Client {
	if transport == nil {
		transport = &http.Transport{
			Proxy:               http.ProxyFromEnvironment,
			DialContext:         (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
			TLSClientConfig:     cfg.TLS,
			TLSHandshakeTimeout: 10 * time.Second,
			// The cluster's own address, never a redirect target.
			ResponseHeaderTimeout: 30 * time.Second,
		}
	}
	return &Client{cfg: cfg, http: &http.Client{
		Transport: transport,
		// Credentials must not follow redirects to other hosts.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Version is the API server version and its Date header.
type Version struct {
	GitVersion string
	Date       time.Time
}

// ServerVersion calls GET /version (authenticated, to check credentials).
func (c *Client) ServerVersion(ctx context.Context) (Version, error) {
	var body struct {
		GitVersion string `json:"gitVersion"`
	}
	hdr, err := c.do(ctx, http.MethodGet, "/version", nil, &body)
	if err != nil {
		return Version{}, err
	}
	date, _ := http.ParseTime(hdr.Get("Date"))
	return Version{GitVersion: body.GitVersion, Date: date}, nil
}

// Access is one resource attribute set for SelfSubjectAccessReview.
type Access struct {
	Verb     string `json:"verb"`
	Group    string `json:"group,omitempty"`
	Resource string `json:"resource"`
}

// CanI asks the API server whether the current identity may perform a,
// cluster-wide (POST selfsubjectaccessreviews). It returns the decision and
// the server's reason.
func (c *Client) CanI(ctx context.Context, a Access) (bool, string, error) {
	review := map[string]any{
		"apiVersion": "authorization.k8s.io/v1", "kind": "SelfSubjectAccessReview",
		"spec": map[string]any{"resourceAttributes": a},
	}
	var out struct {
		Status struct {
			Allowed bool   `json:"allowed"`
			Denied  bool   `json:"denied"`
			Reason  string `json:"reason"`
		} `json:"status"`
	}
	if _, err := c.do(ctx, http.MethodPost, "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews", review, &out); err != nil {
		return false, "", err
	}
	return out.Status.Allowed && !out.Status.Denied, out.Status.Reason, nil
}

// do sends one request and decodes a JSON response.
func (c *Client) do(ctx context.Context, method, path string, in, out any) (http.Header, error) {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(b)
	}
	u := *c.cfg.Server
	u.Path = path
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if err := c.authorize(req); err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	return resp.Header, decode(resp, method, path, out)
}

func (c *Client) authorize(req *http.Request) error {
	if c.cfg.Token == nil {
		return nil
	}
	tok, err := c.cfg.Token()
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	return nil
}

func decode(resp *http.Response, method, path string, out any) error {
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return fmt.Errorf("%s %s: %w", method, path, ErrUnauthorized)
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		return &StatusError{Method: method, Path: path, Code: resp.StatusCode, Message: apiMessage(b)}
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("%s %s: decode: %w", method, path, err)
	}
	return nil
}

// StatusError is a non-2xx answer of the API server.
type StatusError struct {
	Method, Path string
	Code         int
	Message      string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("%s %s: HTTP %d: %s", e.Method, e.Path, e.Code, e.Message)
}

// IsStatus reports whether err is a StatusError with the given code.
func IsStatus(err error, code int) bool {
	var se *StatusError
	return errors.As(err, &se) && se.Code == code
}

// Get reads one object (JSON) at path.
func (c *Client) Get(ctx context.Context, path string, out any) error {
	_, err := c.do(ctx, http.MethodGet, path, nil, out)
	return err
}

// Create POSTs obj to the collection path.
func (c *Client) Create(ctx context.Context, path string, obj, out any) error {
	_, err := c.do(ctx, http.MethodPost, path, obj, out)
	return err
}

// Update PUTs obj; with metadata.resourceVersion set, a concurrent change
// yields HTTP 409 (optimistic concurrency).
func (c *Client) Update(ctx context.Context, path string, obj, out any) error {
	_, err := c.do(ctx, http.MethodPut, path, obj, out)
	return err
}

// apiMessage extracts the message of a Kubernetes Status object.
func apiMessage(b []byte) string {
	var st struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(b, &st) == nil && st.Message != "" {
		return st.Message
	}
	return "(no message)"
}

// Endpoint returns the server host[:port] and TLS settings for network checks.
func (c *Client) Endpoint() (string, Config) { return c.cfg.Server.Host, c.cfg }
