package kube

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
)

// Cloud workload identity towards remote clusters (ADR 0050): the pod's own
// cloud identity is exchanged for a token the cluster's API server accepts.
// Standard library only, like the rest of this package; every endpoint can
// be redirected through the cloud SDKs' standard variables, which the tests
// use.
const (
	// aksServerAppID is the Microsoft Entra application of every AKS API
	// server with Microsoft Entra integration (azure-kubelogin's default).
	aksServerAppID = "6dae42f8-4368-4678-94ff-3960e28e3630"
	// refreshBefore renews a token this long before it expires.
	refreshBefore = 5 * time.Minute
	// eksTokenLifetime: EKS accepts a presigned GetCallerIdentity for 15
	// minutes from its signing time; it is renewed well before.
	eksTokenLifetime = 10 * time.Minute
	maxTokenResponse = 1 << 20
	fetchTimeout     = 30 * time.Second
)

// cloudToken returns the bearer token source of a workload-identity cluster.
func cloudToken(cl config.Cluster, e Env) (func() (string, error), error) {
	p := cl.Auth.Params
	var fetch func(context.Context) (string, time.Time, error)
	switch p["cloud"] {
	case "aws":
		if p["clusterName"] == "" || p["region"] == "" {
			return nil, errors.New("workload-identity on aws needs params.clusterName and params.region")
		}
		fetch = func(ctx context.Context) (string, time.Time, error) {
			return eksToken(ctx, e, p["clusterName"], p["region"])
		}
	case "gcp":
		fetch = func(ctx context.Context) (string, time.Time, error) { return gkeToken(ctx, e) }
	case "azure":
		app := p["serverAppId"]
		if app == "" {
			app = aksServerAppID
		}
		fetch = func(ctx context.Context) (string, time.Time, error) { return aksToken(ctx, e, app) }
	default:
		return nil, fmt.Errorf("%w: workload-identity params.cloud %q (want aws, gcp or azure)", ErrUnsupportedAuth, p["cloud"])
	}
	c := &tokenCache{fetch: fetch, now: e.Now, observe: e.Secrets.Observe}
	return c.get, nil
}

// tokenCache keeps a token until refreshBefore its expiry.
type tokenCache struct {
	mu      sync.Mutex
	fetch   func(context.Context) (string, time.Time, error)
	now     func() time.Time
	observe func(string) // the redactor: tokens never reach a log
	tok     string
	exp     time.Time
}

func (c *tokenCache) get() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.tok != "" && c.now().Before(c.exp.Add(-refreshBefore)) {
		return c.tok, nil
	}
	// The token source has no context of its own: each renewal is bounded.
	ctx, cancel := context.WithTimeout(context.Background(), fetchTimeout)
	defer cancel()
	tok, exp, err := c.fetch(ctx)
	if err != nil {
		return "", err
	}
	if c.observe != nil {
		c.observe(tok)
	}
	c.tok, c.exp = tok, exp
	return tok, nil
}

// --- Azure (AKS): Microsoft Entra Workload ID ------------------------------

func aksToken(ctx context.Context, e Env, serverApp string) (string, time.Time, error) {
	clientID, _ := e.LookupEnv("AZURE_CLIENT_ID")
	tenant, _ := e.LookupEnv("AZURE_TENANT_ID")
	file, _ := e.LookupEnv("AZURE_FEDERATED_TOKEN_FILE")
	if clientID == "" || tenant == "" || file == "" {
		return "", time.Time{}, errors.New("azure workload identity: AZURE_CLIENT_ID, AZURE_TENANT_ID and AZURE_FEDERATED_TOKEN_FILE must be set (the azure.workload.identity/use pod label sets them)")
	}
	assertion, err := e.ReadFile(file) // re-read: the projected token rotates
	if err != nil {
		return "", time.Time{}, fmt.Errorf("azure workload identity: federated token: %w", err)
	}
	authority, ok := e.LookupEnv("AZURE_AUTHORITY_HOST")
	if !ok || authority == "" {
		authority = "https://login.microsoftonline.com/"
	}
	u := strings.TrimSuffix(authority, "/") + "/" + url.PathEscape(tenant) + "/oauth2/v2.0/token"
	form := url.Values{
		"grant_type":            {"client_credentials"},
		"client_id":             {clientID},
		"scope":                 {serverApp + "/.default"},
		"client_assertion_type": {"urn:ietf:params:oauth:client-assertion-type:jwt-bearer"},
		"client_assertion":      {strings.TrimSpace(string(assertion))},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, strings.NewReader(form.Encode()))
	if err != nil {
		return "", time.Time{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := doJSON(e, req, &out, "azure token"); err != nil {
		return "", time.Time{}, err
	}
	if out.AccessToken == "" {
		return "", time.Time{}, errors.New("azure token: no access_token in the response")
	}
	return out.AccessToken, e.Now().Add(time.Duration(out.ExpiresIn) * time.Second), nil
}

// --- Google Cloud (GKE): metadata server -----------------------------------

func gkeToken(ctx context.Context, e Env) (string, time.Time, error) {
	host, ok := e.LookupEnv("GCE_METADATA_HOST")
	if !ok || host == "" {
		host = "metadata.google.internal"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+host+"/computeMetadata/v1/instance/service-accounts/default/token", nil)
	if err != nil {
		return "", time.Time{}, err
	}
	req.Header.Set("Metadata-Flavor", "Google")
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := doJSON(e, req, &out, "gcp metadata token"); err != nil {
		return "", time.Time{}, err
	}
	if out.AccessToken == "" {
		return "", time.Time{}, errors.New("gcp metadata token: no access_token in the response")
	}
	return out.AccessToken, e.Now().Add(time.Duration(out.ExpiresIn) * time.Second), nil
}

// --- AWS (EKS): presigned STS GetCallerIdentity ----------------------------

type awsCreds struct {
	AccessKeyID, SecretAccessKey, SessionToken string
	Expiration                                 time.Time
}

// eksToken is aws-iam-authenticator's token: "k8s-aws-v1." and the
// base64url of a presigned GetCallerIdentity URL that names the cluster in
// the signed x-k8s-aws-id header.
func eksToken(ctx context.Context, e Env, clusterName, region string) (string, time.Time, error) {
	creds, err := awsCredentials(ctx, e, region)
	if err != nil {
		return "", time.Time{}, err
	}
	now := e.Now().UTC()
	u := presignGetCallerIdentity(creds, clusterName, region, now)
	exp := now.Add(eksTokenLifetime)
	if !creds.Expiration.IsZero() && creds.Expiration.Before(exp) {
		exp = creds.Expiration
	}
	return "k8s-aws-v1." + base64.RawURLEncoding.EncodeToString([]byte(u)), exp, nil
}

// awsCredentials: EKS Pod Identity (the container credentials endpoint), or
// IRSA (a web identity token exchanged with STS).
func awsCredentials(ctx context.Context, e Env, region string) (awsCreds, error) {
	if uri, ok := e.LookupEnv("AWS_CONTAINER_CREDENTIALS_FULL_URI"); ok && uri != "" {
		return podIdentityCredentials(ctx, e, uri)
	}
	role, _ := e.LookupEnv("AWS_ROLE_ARN")
	file, _ := e.LookupEnv("AWS_WEB_IDENTITY_TOKEN_FILE")
	if role != "" && file != "" {
		return webIdentityCredentials(ctx, e, role, file, region)
	}
	return awsCreds{}, errors.New("aws workload identity: neither EKS Pod Identity (AWS_CONTAINER_CREDENTIALS_FULL_URI) nor IRSA (AWS_ROLE_ARN, AWS_WEB_IDENTITY_TOKEN_FILE) is configured for this pod")
}

func podIdentityCredentials(ctx context.Context, e Env, uri string) (awsCreds, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, uri, nil)
	if err != nil {
		return awsCreds{}, err
	}
	tok, _ := e.LookupEnv("AWS_CONTAINER_AUTHORIZATION_TOKEN")
	if file, ok := e.LookupEnv("AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE"); ok && file != "" {
		b, err := e.ReadFile(file)
		if err != nil {
			return awsCreds{}, fmt.Errorf("aws pod identity: authorization token: %w", err)
		}
		tok = strings.TrimSpace(string(b))
	}
	if tok != "" {
		req.Header.Set("Authorization", tok)
	}
	var out struct {
		AccessKeyID     string    `json:"AccessKeyId"`
		SecretAccessKey string    `json:"SecretAccessKey"`
		Token           string    `json:"Token"`
		Expiration      time.Time `json:"Expiration"`
	}
	if err := doJSON(e, req, &out, "aws pod identity"); err != nil {
		return awsCreds{}, err
	}
	if out.AccessKeyID == "" || out.SecretAccessKey == "" {
		return awsCreds{}, errors.New("aws pod identity: no credentials in the response")
	}
	return awsCreds{AccessKeyID: out.AccessKeyID, SecretAccessKey: out.SecretAccessKey, SessionToken: out.Token, Expiration: out.Expiration}, nil
}

func webIdentityCredentials(ctx context.Context, e Env, role, file, region string) (awsCreds, error) {
	tok, err := e.ReadFile(file) // re-read: the projected token rotates
	if err != nil {
		return awsCreds{}, fmt.Errorf("aws irsa: web identity token: %w", err)
	}
	endpoint, ok := e.LookupEnv("AWS_ENDPOINT_URL_STS")
	if !ok || endpoint == "" {
		endpoint = "https://sts." + region + ".amazonaws.com"
	}
	form := url.Values{
		"Action": {"AssumeRoleWithWebIdentity"}, "Version": {"2011-06-15"}, "RoleArn": {role},
		"RoleSessionName": {"tidekeeper"}, "WebIdentityToken": {strings.TrimSpace(string(tok))},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(endpoint, "/")+"/", strings.NewReader(form.Encode()))
	if err != nil {
		return awsCreds{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	body, err := do(e, req, "aws sts AssumeRoleWithWebIdentity")
	if err != nil {
		return awsCreds{}, err
	}
	var out struct {
		Credentials struct {
			AccessKeyID     string    `xml:"AccessKeyId"`
			SecretAccessKey string    `xml:"SecretAccessKey"`
			SessionToken    string    `xml:"SessionToken"`
			Expiration      time.Time `xml:"Expiration"`
		} `xml:"AssumeRoleWithWebIdentityResult>Credentials"`
	}
	if err := xml.Unmarshal(body, &out); err != nil || out.Credentials.AccessKeyID == "" {
		return awsCreds{}, errors.New("aws sts AssumeRoleWithWebIdentity: no credentials in the response")
	}
	c := out.Credentials
	return awsCreds{AccessKeyID: c.AccessKeyID, SecretAccessKey: c.SecretAccessKey, SessionToken: c.SessionToken, Expiration: c.Expiration}, nil
}

// presignGetCallerIdentity signs GET https://sts.<region>.amazonaws.com/
// ?Action=GetCallerIdentity with AWS Signature Version 4 in the query
// string, valid for 60 seconds, with the cluster name in the signed
// x-k8s-aws-id header. The host is always the regional STS endpoint: the
// cluster's authenticator calls this URL.
func presignGetCallerIdentity(c awsCreds, clusterName, region string, t time.Time) string {
	const service, algorithm = "sts", "AWS4-HMAC-SHA256"
	host := "sts." + region + ".amazonaws.com"
	amzDate, day := t.Format("20060102T150405Z"), t.Format("20060102")
	scope := day + "/" + region + "/" + service + "/aws4_request"
	query := map[string]string{
		"Action": "GetCallerIdentity", "Version": "2011-06-15",
		"X-Amz-Algorithm": algorithm, "X-Amz-Credential": c.AccessKeyID + "/" + scope,
		"X-Amz-Date": amzDate, "X-Amz-Expires": "60", "X-Amz-SignedHeaders": "host;x-k8s-aws-id",
	}
	if c.SessionToken != "" {
		query["X-Amz-Security-Token"] = c.SessionToken
	}
	keys := make([]string, 0, len(query))
	for k := range query {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = awsEscape(k) + "=" + awsEscape(query[k])
	}
	canonicalQuery := strings.Join(parts, "&")
	emptyHash := sha256.Sum256(nil)
	canonicalRequest := strings.Join([]string{
		http.MethodGet, "/", canonicalQuery,
		"host:" + host + "\nx-k8s-aws-id:" + clusterName + "\n",
		"host;x-k8s-aws-id", hex.EncodeToString(emptyHash[:]),
	}, "\n")
	crHash := sha256.Sum256([]byte(canonicalRequest))
	stringToSign := algorithm + "\n" + amzDate + "\n" + scope + "\n" + hex.EncodeToString(crHash[:])
	key := hmacSHA256([]byte("AWS4"+c.SecretAccessKey), day)
	for _, s := range []string{region, service, "aws4_request"} {
		key = hmacSHA256(key, s)
	}
	sig := hex.EncodeToString(hmacSHA256(key, stringToSign))
	return "https://" + host + "/?" + canonicalQuery + "&X-Amz-Signature=" + sig
}

func hmacSHA256(key []byte, data string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(data))
	return m.Sum(nil)
}

// awsEscape is SigV4's URI encoding: RFC 3986 unreserved characters as
// they are, everything else as uppercase %XX.
func awsEscape(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-', c == '_', c == '.', c == '~':
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// --- HTTP ------------------------------------------------------------------

// do sends a token request: no redirects (credentials stay with the
// endpoint asked), a bounded body, and errors without the response body
// (it could hold a credential).
func do(e Env, req *http.Request, what string) ([]byte, error) {
	resp, err := e.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxTokenResponse))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", what, resp.StatusCode)
	}
	return body, nil
}

func doJSON(e Env, req *http.Request, out any, what string) error {
	body, err := do(e, req, what)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("%s: invalid response", what)
	}
	return nil
}
