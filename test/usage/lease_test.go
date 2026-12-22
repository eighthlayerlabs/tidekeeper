//go:build usage

package usage

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/eighthlayerlabs/tidekeeper/internal/apply"
	"github.com/eighthlayerlabs/tidekeeper/internal/auth"
	tkconfig "github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/kube"
	"github.com/eighthlayerlabs/tidekeeper/internal/lock"
)

func kubeClient(t *testing.T, sa string) *kube.Client {
	t.Helper()
	cl := tkconfig.Cluster{
		Name: "kind", Endpoint: server(t), CAFile: kindFile(t, "ca.pem"),
		Auth: tkconfig.AuthRef{AuthType: "token", SecretRefs: map[string]tkconfig.SecretRef{"token": {File: kindFile(t, sa+".token")}}},
	}
	cfg, err := kube.ConfigFor(cl, kube.Env{Secrets: auth.NewResolver(os.LookupEnv, "")})
	if err != nil {
		t.Fatal(err)
	}
	return kube.NewClient(cfg, nil)
}

// TestLeaseAgainstAPIServer: the registry Lease (ADR 0015) against a real
// API server: exclusive, released for the next run, and refused (not
// "locked") for an identity without the lease Role.
func TestLeaseAgainstAPIServer(t *testing.T) {
	ctx := context.Background()
	endpoint := "lease-test.example.com/" + t.Name()
	l := func(holder string) lock.Lease {
		return lock.Lease{API: kubeClient(t, "collector"), Namespace: "tidekeeper-test", Holder: holder, ConfigHash: "sha256:c", Version: "test"}
	}
	_, release, err := l("pod-a/1").Acquire(ctx, "oci", endpoint)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := l("pod-b/2").Acquire(ctx, "oci", endpoint); !errors.Is(err, apply.ErrLocked) {
		t.Fatalf("second holder: %v", err)
	}
	release()
	_, again, err := l("pod-b/2").Acquire(ctx, "oci", endpoint)
	if err != nil {
		t.Fatalf("after release: %v", err)
	}
	again()
	denied := lock.Lease{API: kubeClient(t, "no-permissions"), Namespace: "tidekeeper-test", Holder: "x"}
	if _, _, err := denied.Acquire(ctx, "oci", endpoint); err == nil || errors.Is(err, apply.ErrLocked) || !strings.Contains(err.Error(), "403") {
		t.Fatalf("no lease permission must fail (not count as locked): %v", err)
	}
}
