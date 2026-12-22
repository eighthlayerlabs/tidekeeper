package preflight

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/kube"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/validate"
)

// apiServer is a fake Kubernetes API: /version and SelfSubjectAccessReview
// allowing everything except denied ("verb resource") entries.
type apiServer struct {
	denied   map[string]bool
	secrets  bool
	versions atomic.Int32
}

func (a *apiServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Date", now.Format(http.TimeFormat))
	if r.Header.Get("Authorization") != "Bearer ok" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.URL.Path == "/version" {
		a.versions.Add(1)
		_, _ = w.Write([]byte(`{"gitVersion":"v1.35.0"}`))
		return
	}
	var rev struct {
		Spec struct {
			ResourceAttributes kube.Access `json:"resourceAttributes"`
		} `json:"spec"`
	}
	_ = json.NewDecoder(r.Body).Decode(&rev)
	at := rev.Spec.ResourceAttributes
	allowed := !a.denied[at.Verb+" "+at.Resource] && (at.Resource != "secrets" || a.secrets)
	_ = json.NewEncoder(w).Encode(map[string]any{"status": map[string]any{"allowed": allowed}})
}

// clusterRun runs preflight for a registry reading usage from cluster "prod".
func clusterRun(t *testing.T, api *apiServer, mutate func(*Options, *config.Registry)) Result {
	t.Helper()
	srv := httptest.NewTLSServer(api)
	t.Cleanup(srv.Close)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	u, _ := url.Parse(srv.URL)
	p := healthy(t)
	reg := config.Registry{
		Name: "main", Discovery: &config.Discovery{Repositories: []string{"team/web"}},
		UsageSources: []config.UsageSourceRef{{Kubernetes: &config.KubernetesSource{Clusters: []string{"prod"}}}},
	}
	o := Options{
		File: &config.File{Registries: []config.Registry{reg}}, Now: now,
		Open:     func(*config.Registry) (providers.Provider, error) { return p, nil },
		Clusters: []config.Cluster{{Name: "prod", Endpoint: srv.URL}, {Name: "unused", Endpoint: "https://unused.invalid"}},
		Kube: func(config.Cluster) (*kube.Client, error) {
			cfg := kube.Config{Server: u, TLS: srv.Client().Transport.(*http.Transport).TLSClientConfig.Clone(), Token: func() (string, error) { return "ok", nil }}
			cfg.TLS.RootCAs = roots
			return kube.NewClient(cfg, nil), nil
		},
	}
	if mutate != nil {
		mutate(&o, &o.File.Registries[0])
	}
	return Run(context.Background(), o)
}

func clusterCodes(r Result, s validate.Status) string {
	var out []string
	for _, cl := range r.Clusters {
		for _, c := range cl.Checks {
			if c.Status == s {
				out = append(out, c.Code)
			}
		}
	}
	return strings.Join(out, ",")
}

func TestHealthyCluster(t *testing.T) {
	res := clusterRun(t, &apiServer{}, nil)
	if len(res.Clusters) != 1 || res.Clusters[0].Name != "prod" {
		t.Fatalf("only clusters used by the registry are checked: %+v", res.Clusters)
	}
	if res.Clusters[0].Failed() || res.Registries[0].Failed() || clusterCodes(res, validate.StatusOK) != "dns,tcp,tls,credentials,clock,access-review" {
		t.Fatalf("%+v", res.Clusters[0].Checks)
	}
}

func TestClusterFailuresBlockApply(t *testing.T) {
	tests := []struct {
		name string
		api  *apiServer
		mut  func(*Options, *config.Registry)
		code string
	}{
		{"access review denied", &apiServer{denied: map[string]bool{"list pods": true}}, nil, "access-review"},
		{"unreachable", &apiServer{}, func(o *Options, _ *config.Registry) {
			k := o.Kube
			o.Kube = func(cl config.Cluster) (*kube.Client, error) {
				c, _ := k(cl)
				_, cfg := c.Endpoint()
				cfg.Server = &url.URL{Scheme: "https", Host: closedPort(t)}
				return kube.NewClient(cfg, nil), nil
			}
		}, "tcp"},
		{"credentials", &apiServer{}, func(o *Options, _ *config.Registry) {
			k := o.Kube
			o.Kube = func(cl config.Cluster) (*kube.Client, error) {
				c, _ := k(cl)
				_, cfg := c.Endpoint()
				cfg.Token = func() (string, error) { return "bad", nil }
				return kube.NewClient(cfg, nil), nil
			}
		}, "credentials"},
		{"config", &apiServer{}, func(o *Options, _ *config.Registry) {
			o.Kube = func(config.Cluster) (*kube.Client, error) { return nil, errors.New("no token") }
		}, "cluster-config"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := clusterRun(t, tt.api, tt.mut)
			if clusterCodes(res, validate.StatusFail) != tt.code {
				t.Fatalf("cluster fail codes %q: %+v", clusterCodes(res, validate.StatusFail), res.Clusters[0].Checks)
			}
			reg := res.Registries[0]
			if !reg.Failed() || codes(reg, validate.StatusFail) != "usage-cluster" || res.ExitCode() != 60 {
				t.Fatalf("registry must be blocked: %+v", reg.Checks)
			}
		})
	}
}

func TestAcknowledgedUnmonitoredClusterWarns(t *testing.T) {
	res := clusterRun(t, &apiServer{denied: map[string]bool{"get pods": true}}, func(_ *Options, r *config.Registry) {
		r.AcknowledgeUnmonitoredClusters = &config.Acknowledgement{Reason: "test"}
	})
	if !res.Clusters[0].Failed() || res.Registries[0].Failed() || codes(res.Registries[0], validate.StatusWarn) != "tls,usage-cluster" {
		t.Fatalf("%+v", res.Registries[0].Checks)
	}
}

func TestSecretsAccessWarns(t *testing.T) {
	res := clusterRun(t, &apiServer{secrets: true}, nil)
	if res.Clusters[0].Failed() || clusterCodes(res, validate.StatusWarn) != "least-privilege" {
		t.Fatalf("%+v", res.Clusters[0].Checks)
	}
}

func TestClusterCheckedOnce(t *testing.T) {
	api := &apiServer{}
	clusterRun(t, api, func(o *Options, r *config.Registry) {
		second := *r
		second.Name = "second"
		o.File.Registries = append(o.File.Registries, second)
	})
	if api.versions.Load() != 1 {
		t.Fatalf("a cluster shared by registries is checked once, got %d", api.versions.Load())
	}
}

type fakeSources map[int]string

func (f fakeSources) Check(src config.UsageSourceRef) string { return f[len(src.External)] }

func TestSnapshotSources(t *testing.T) {
	res := clusterRun(t, &apiServer{}, func(o *Options, r *config.Registry) {
		r.UsageSources = append(r.UsageSources, config.UsageSourceRef{External: "fresh"}, config.UsageSourceRef{External: "old"})
		o.Sources = fakeSources{3: "snapshot is older than maxAge 24h"} // "old" has length 3
	})
	reg := res.Registries[0]
	if !reg.Failed() || codes(reg, validate.StatusFail) != "usage-source" || !strings.Contains(reg.Blockers()[0], "usageSources[2]") {
		t.Fatalf("%+v", reg.Checks)
	}
}

func TestReusableLastSnapshotTurnsClusterFailureIntoWarning(t *testing.T) {
	mut := func(reuse error) func(*Options, *config.Registry) {
		return func(o *Options, _ *config.Registry) {
			o.Clusters[0].LastSnapshot = &config.LastSnapshot{File: "last.json"}
			o.ReuseLast = func(config.Cluster) error { return reuse }
			k := o.Kube
			o.Kube = func(cl config.Cluster) (*kube.Client, error) {
				c, _ := k(cl)
				_, cfg := c.Endpoint()
				cfg.Server = &url.URL{Scheme: "https", Host: closedPort(t)}
				return kube.NewClient(cfg, nil), nil
			}
		}
	}
	res := clusterRun(t, &apiServer{}, mut(nil))
	if res.Registries[0].Failed() || !strings.Contains(codes(res.Registries[0], validate.StatusWarn), "usage-cluster") {
		t.Fatalf("fresh last snapshot: %+v", res.Registries[0].Checks)
	}
	res = clusterRun(t, &apiServer{}, mut(errors.New("too old")))
	if !res.Registries[0].Failed() {
		t.Fatalf("stale last snapshot must block: %+v", res.Registries[0].Checks)
	}
}

func TestExtraWorkloadKindsAreAccessReviewed(t *testing.T) {
	res := clusterRun(t, &apiServer{denied: map[string]bool{"list scaledjobs": true}}, func(o *Options, _ *config.Registry) {
		o.Clusters[0].ExtraWorkloadKinds = []config.WorkloadKind{{Group: "keda.sh", Version: "v1alpha1", Resource: "scaledjobs", Kind: "ScaledJob"}}
	})
	if clusterCodes(res, validate.StatusFail) != "access-review" || !strings.Contains(res.Clusters[0].Checks[len(res.Clusters[0].Checks)-1].Message, "scaledjobs.keda.sh") {
		t.Fatalf("%+v", res.Clusters[0].Checks)
	}
}
