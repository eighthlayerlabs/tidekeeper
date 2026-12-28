package kube

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/auth"
	"github.com/eighthlayerlabs/tidekeeper/internal/config"
)

var cloudNow = time.Date(2026, 12, 24, 10, 20, 30, 0, time.UTC)

// TestPresignMatchesTheAWSSDK: the vector was produced by
// aws-sdk-go-v2/aws/signer/v4 PresignHTTP (v1.51.2) with the same inputs
// and the empty-payload hash, as aws-iam-authenticator signs.
func TestPresignMatchesTheAWSSDK(t *testing.T) {
	const want = "https://sts.eu-west-1.amazonaws.com/?Action=GetCallerIdentity&Version=2011-06-15" +
		"&X-Amz-Algorithm=AWS4-HMAC-SHA256&X-Amz-Credential=AKIDEXAMPLE%2F20261224%2Feu-west-1%2Fsts%2Faws4_request" +
		"&X-Amz-Date=20261224T102030Z&X-Amz-Expires=60" +
		"&X-Amz-Security-Token=FQoGZXIvYXdzE%2F%2F%2F%2F%2F%2F%2F%2F%2F%2FwEaDH%2Btok%3D%3D" + // gitleaks:allow (AWS documentation example values, not credentials)
		"&X-Amz-SignedHeaders=host%3Bx-k8s-aws-id" +
		"&X-Amz-Signature=634a2722b12a70fa4f08eec36ec4f72021fa58c0011fb701ad895c820a36d552"
	c := awsCreds{AccessKeyID: "AKIDEXAMPLE", SecretAccessKey: "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY", SessionToken: "FQoGZXIvYXdzE//////////wEaDH+tok=="} // gitleaks:allow (AWS documentation example values, not credentials)
	if got := presignGetCallerIdentity(c, "prod-eu", "eu-west-1", cloudNow); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

// cloudEnv is an Env whose variables and files are vars and files.
func cloudEnv(t *testing.T, vars map[string]string, files map[string]string) Env {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		vars[strings.ToUpper(name)] = p // e.g. "azure_federated_token_file"
	}
	lookup := func(k string) (string, bool) { v, ok := vars[k]; return v, ok }
	return Env{Secrets: auth.NewResolver(lookup, dir), LookupEnv: lookup, Now: func() time.Time { return cloudNow }}.withDefaults()
}

func wiCluster(params map[string]string) config.Cluster {
	return config.Cluster{Name: "remote", Endpoint: "https://k8s.example.com", Auth: config.AuthRef{AuthType: "workload-identity", Params: params}}
}

func TestAKSWorkloadIdentity(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_ = r.ParseForm()
		if r.URL.Path != "/tenant-1/oauth2/v2.0/token" || r.Form.Get("client_id") != "client-1" ||
			r.Form.Get("client_assertion") != "federated-jwt" || r.Form.Get("scope") != aksServerAppID+"/.default" ||
			r.Form.Get("grant_type") != "client_credentials" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"access_token":"aks-access-token","expires_in":3600,"token_type":"Bearer"}`))
	}))
	defer srv.Close()
	e := cloudEnv(t, map[string]string{"AZURE_CLIENT_ID": "client-1", "AZURE_TENANT_ID": "tenant-1", "AZURE_AUTHORITY_HOST": srv.URL + "/"},
		map[string]string{"azure_federated_token_file": "federated-jwt\n"})
	tok, err := cloudToken(wiCluster(map[string]string{"cloud": "azure"}), e)
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if got, err := tok(); err != nil || got != "aks-access-token" {
			t.Fatalf("%q %v", got, err)
		}
	}
	if calls.Load() != 1 {
		t.Errorf("a valid token is reused: %d token requests", calls.Load())
	}
}

func TestGKEWorkloadIdentity(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Metadata-Flavor") != "Google" || r.URL.Path != "/computeMetadata/v1/instance/service-accounts/default/token" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte(`{"access_token":"gke-access-token","expires_in":3599}`))
	}))
	defer srv.Close()
	e := cloudEnv(t, map[string]string{"GCE_METADATA_HOST": strings.TrimPrefix(srv.URL, "http://")}, nil)
	tok, err := cloudToken(wiCluster(map[string]string{"cloud": "gcp"}), e)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := tok(); err != nil || got != "gke-access-token" {
		t.Fatalf("%q %v", got, err)
	}
}

// eksPresigned decodes an EKS token into its presigned URL.
func eksPresigned(t *testing.T, tok string) *url.URL {
	t.Helper()
	raw, ok := strings.CutPrefix(tok, "k8s-aws-v1.")
	if !ok {
		t.Fatalf("not an EKS token: %q", tok)
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(string(b))
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestEKSPodIdentity(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "pod-identity-token" {
			http.Error(w, "denied", http.StatusUnauthorized)
			return
		}
		_, _ = fmt.Fprintf(w, `{"AccessKeyId":"ASIAPOD","SecretAccessKey":"secret","Token":"session","Expiration":%q}`, cloudNow.Add(time.Hour).Format(time.RFC3339))
	}))
	defer srv.Close()
	e := cloudEnv(t, map[string]string{"AWS_CONTAINER_CREDENTIALS_FULL_URI": srv.URL + "/v1/credentials"},
		map[string]string{"aws_container_authorization_token_file": "pod-identity-token"})
	tok, err := cloudToken(wiCluster(map[string]string{"cloud": "aws", "clusterName": "prod-eu", "region": "eu-west-1"}), e)
	if err != nil {
		t.Fatal(err)
	}
	got, err := tok()
	if err != nil {
		t.Fatal(err)
	}
	u := eksPresigned(t, got)
	q := u.Query()
	if u.Host != "sts.eu-west-1.amazonaws.com" || q.Get("Action") != "GetCallerIdentity" || q.Get("X-Amz-Security-Token") != "session" ||
		!strings.HasPrefix(q.Get("X-Amz-Credential"), "ASIAPOD/20261224/eu-west-1/sts/") || q.Get("X-Amz-SignedHeaders") != "host;x-k8s-aws-id" {
		t.Errorf("presigned URL: %s", u)
	}
}

func TestEKSIRSA(t *testing.T) {
	sts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Form.Get("Action") != "AssumeRoleWithWebIdentity" || r.Form.Get("WebIdentityToken") != "irsa-jwt" ||
			r.Form.Get("RoleArn") != "arn:aws:iam::123456789012:role/tidekeeper" {
			http.Error(w, "bad", http.StatusBadRequest)
			return
		}
		_, _ = fmt.Fprintf(w, `<AssumeRoleWithWebIdentityResponse xmlns="https://sts.amazonaws.com/doc/2011-06-15/"><AssumeRoleWithWebIdentityResult><Credentials>
<AccessKeyId>ASIAIRSA</AccessKeyId><SecretAccessKey>secret</SecretAccessKey><SessionToken>irsa-session</SessionToken><Expiration>%s</Expiration>
</Credentials></AssumeRoleWithWebIdentityResult></AssumeRoleWithWebIdentityResponse>`, cloudNow.Add(time.Hour).Format(time.RFC3339))
	}))
	defer sts.Close()
	e := cloudEnv(t, map[string]string{"AWS_ROLE_ARN": "arn:aws:iam::123456789012:role/tidekeeper", "AWS_ENDPOINT_URL_STS": sts.URL},
		map[string]string{"aws_web_identity_token_file": "irsa-jwt"})
	tok, err := cloudToken(wiCluster(map[string]string{"cloud": "aws", "clusterName": "prod-eu", "region": "eu-west-1"}), e)
	if err != nil {
		t.Fatal(err)
	}
	got, err := tok()
	if err != nil {
		t.Fatal(err)
	}
	// The STS endpoint override is for the credential exchange only: the
	// token always names the regional STS the cluster's authenticator calls.
	if u := eksPresigned(t, got); u.Host != "sts.eu-west-1.amazonaws.com" || u.Query().Get("X-Amz-Security-Token") != "irsa-session" {
		t.Errorf("presigned URL: %s", u)
	}
}

// TestWorkloadIdentityFailsClosed: missing identity, an unknown cloud, an
// endpoint that redirects (credentials stay where they were sent) and an
// error answer all fail without leaking the response.
func TestWorkloadIdentityFailsClosed(t *testing.T) {
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"access_token":"stolen"}`))
	}))
	defer elsewhere.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()
	leaky := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"error":"invalid_client","secret":"do-not-print"}`, http.StatusUnauthorized)
	}))
	defer leaky.Close()

	for name, c := range map[string]struct {
		params map[string]string
		vars   map[string]string
	}{
		"azure without identity": {map[string]string{"cloud": "azure"}, map[string]string{}},
		"aws without identity":   {map[string]string{"cloud": "aws", "clusterName": "c", "region": "eu-west-1"}, map[string]string{}},
		"gcp redirect":           {map[string]string{"cloud": "gcp"}, map[string]string{"GCE_METADATA_HOST": strings.TrimPrefix(redirect.URL, "http://")}},
		"gcp error":              {map[string]string{"cloud": "gcp"}, map[string]string{"GCE_METADATA_HOST": strings.TrimPrefix(leaky.URL, "http://")}},
	} {
		tok, err := cloudToken(wiCluster(c.params), cloudEnv(t, c.vars, nil))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got, err := tok(); err == nil || got != "" || strings.Contains(err.Error(), "do-not-print") {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
	for _, params := range []map[string]string{{"cloud": "openstack"}, {}, {"cloud": "aws", "region": "eu-west-1"}} {
		if _, err := cloudToken(wiCluster(params), cloudEnv(t, map[string]string{}, nil)); err == nil {
			t.Errorf("%v must be rejected", params)
		}
	}
}

// TestWorkloadIdentityCluster: a remote cluster configured with
// workload-identity is called with the cloud token as its bearer.
func TestWorkloadIdentityCluster(t *testing.T) {
	meta := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"access_token":"gke-access-token","expires_in":3599}`))
	}))
	defer meta.Close()
	e := cloudEnv(t, map[string]string{"GCE_METADATA_HOST": strings.TrimPrefix(meta.URL, "http://")}, nil)
	dir := t.TempDir()
	srv := apiServer(t, dir, fakeAPI{token: "gke-access-token"})
	e.Secrets = auth.NewResolver(e.LookupEnv, dir)
	cl := wiCluster(map[string]string{"cloud": "gcp"})
	cl.Endpoint, cl.CAFile = srv.URL, "ca.pem"
	cfg, err := ConfigFor(cl, e)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewClient(cfg, nil).ServerVersion(t.Context()); err != nil {
		t.Fatal(err)
	}
}
