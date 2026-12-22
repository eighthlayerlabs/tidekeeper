package acr

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/cloud"
	orasauth "oras.land/oras-go/v2/registry/remote/auth"

	"github.com/eighthlayerlabs/tidekeeper/internal/auth"
	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
)

func env(vars map[string]string, dir string) providers.Env {
	return providers.Env{Secrets: auth.NewResolver(func(k string) (string, bool) { v, ok := vars[k]; return v, ok }, dir)}
}

func TestTokenExpiry(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	if got := tokenExpiry(fakeJWT(2_000_000), now); !got.Equal(time.Unix(2_000_000, 0)) {
		t.Fatalf("exp claim: %v", got)
	}
	for _, bad := range []string{"", "opaque", "a.!!!.c", "a." + "eyJ4IjoxfQ" + ".c", fakeJWT(0)} {
		if got := tokenExpiry(bad, now); !got.Equal(now.Add(unknownLifetime)) {
			t.Errorf("%q: %v", bad, got)
		}
	}
}

func TestCloudFor(t *testing.T) {
	for ep, want := range map[string]cloud.Configuration{
		"myregistry.azurecr.io": cloud.AzurePublic, "myregistry.azurecr.cn": cloud.AzureChina, "MyRegistry.AzureCR.US": cloud.AzureGovernment,
	} {
		if got := cloudFor(ep); got.ActiveDirectoryAuthorityHost != want.ActiveDirectoryAuthorityHost {
			t.Errorf("%s: %s", ep, got.ActiveDirectoryAuthorityHost)
		}
	}
}

func TestNativeCredential(t *testing.T) {
	e := env(map[string]string{"TOK": "tok", "PW": "pw"}, "")
	got, err := nativeCredential(config.AuthRef{AuthType: "static-token", Params: map[string]string{"username": "tidekeeper-token"}, SecretRefs: map[string]config.SecretRef{"token": {Env: "TOK"}}}, e)
	if err != nil || got != (orasauth.Credential{Username: "tidekeeper-token", Password: "tok"}) {
		t.Fatalf("scope-map token: %+v %v", got, err)
	}
	got, err = nativeCredential(config.AuthRef{AuthType: "basic", Params: map[string]string{"username": "admin"}, SecretRefs: map[string]config.SecretRef{"password": {Env: "PW"}}}, e)
	if err != nil || got.Password != "pw" {
		t.Fatalf("admin user: %+v %v", got, err)
	}
	if _, err := nativeCredential(config.AuthRef{AuthType: "static-token"}, e); !errors.Is(err, auth.ErrMissing) {
		t.Fatalf("missing token: %v", err)
	}
	if _, err := nativeCredential(config.AuthRef{AuthType: "docker-config"}, e); err == nil {
		t.Fatal("unsupported authType must fail")
	}
}

// certPair writes a throwaway self-signed certificate and key. azidentity
// only accepts RSA keys for service principal certificates.
func certPair(t *testing.T, dir string) {
	t.Helper()
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "sp"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, _ := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	kb, _ := x509.MarshalPKCS8PrivateKey(key)
	_ = os.WriteFile(filepath.Join(dir, "sp.crt"), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "sp.key"), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kb}), 0o600)
}

// TestEntraCredentials builds every Entra credential type; none contacts the
// network at construction.
func TestEntraCredentials(t *testing.T) {
	dir := t.TempDir()
	certPair(t, dir)
	tokenFile := filepath.Join(dir, "token")
	_ = os.WriteFile(tokenFile, []byte("federated"), 0o600)
	t.Setenv("AZURE_FEDERATED_TOKEN_FILE", tokenFile)
	ids := map[string]string{"clientId": "00000000-0000-0000-0000-000000000001", "tenantId": "00000000-0000-0000-0000-000000000002"}
	e := env(map[string]string{"SECRET": "s"}, dir)
	refs := map[string]config.SecretRef{"clientSecret": {Env: "SECRET"}, "cert": {File: "sp.crt"}, "key": {File: "sp.key"}}
	for _, at := range []string{"workload-identity", "managed-identity", "client-secret", "client-cert"} {
		cred, err := entraCredential(config.AuthRef{AuthType: at, Params: ids, SecretRefs: refs}, e.Secrets, azcore.ClientOptions{})
		if err != nil || cred == nil {
			t.Errorf("%s: %v", at, err)
		}
	}
	refs["key"] = config.SecretRef{File: "sp.crt"}
	if _, err := entraCredential(config.AuthRef{AuthType: "client-cert", Params: ids, SecretRefs: refs}, e.Secrets, azcore.ClientOptions{}); err == nil {
		t.Fatal("a certificate without its key must fail")
	}
	if _, err := entraCredential(config.AuthRef{AuthType: "client-secret", Params: ids}, e.Secrets, azcore.ClientOptions{}); !errors.Is(err, auth.ErrMissing) {
		t.Fatalf("missing client secret: %v", err)
	}
	if _, err := entraCredential(config.AuthRef{AuthType: "basic"}, e.Secrets, azcore.ClientOptions{}); err == nil {
		t.Fatal("basic is not an Entra authType")
	}
}

func TestFactory(t *testing.T) {
	t.Setenv("AZURE_FEDERATED_TOKEN_FILE", filepath.Join(t.TempDir(), "token"))
	e := env(map[string]string{"TOK": "tok"}, "")
	for _, a := range []config.AuthRef{
		{AuthType: "workload-identity", Params: map[string]string{"clientId": "c", "tenantId": "t"}},
		{AuthType: "static-token", Params: map[string]string{"username": "u"}, SecretRefs: map[string]config.SecretRef{"token": {Env: "TOK"}}},
	} {
		if _, err := Factory(&config.Registry{Name: "main", Endpoint: "myregistry.azurecr.io", AuthRef: a}, e); err != nil {
			t.Errorf("%s: %v", a.AuthType, err)
		}
	}
	if _, err := Factory(&config.Registry{Name: "main", Endpoint: "myregistry.azurecr.io", AuthRef: config.AuthRef{AuthType: "static-token"}}, e); err == nil {
		t.Fatal("missing secrets must fail")
	}
}
