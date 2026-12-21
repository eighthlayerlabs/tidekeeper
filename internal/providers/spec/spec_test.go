package spec

import "testing"

func TestLookupAndAliases(t *testing.T) {
	for name, want := range map[string]string{"acr": "acr", "ovh": "harbor", "do": "digitalocean", "harbor": "harbor"} {
		p, ok := Lookup(name)
		if !ok || p.Name != want {
			t.Errorf("%s: got %v %v", name, p, ok)
		}
	}
	if _, ok := Lookup("quay"); ok {
		t.Error("quay is not a v1 provider")
	}
	if len(Names()) != 8 {
		t.Errorf("names: %v", Names())
	}
}

func TestEndpoints(t *testing.T) {
	tests := []struct {
		provider, endpoint string
		ok                 bool
	}{
		{"acr", "myregistry.azurecr.io", true},
		{"acr", "https://myregistry.azurecr.io", false},
		{"acr", "ab.azurecr.io", false},
		{"ecr", "123456789012.dkr.ecr.eu-west-1.amazonaws.com", true},
		{"ecr", "12345.dkr.ecr.eu-west-1.amazonaws.com", false},
		{"gar", "europe-west1-docker.pkg.dev", true},
		{"gar", "eu.gcr.io", true},
		{"gar", "gcr.io", true},
		{"gar", "docker.pkg.dev", false},
		{"ghcr", "ghcr.io", true},
		{"ghcr", "github.com", false},
		{"dockerhub", "docker.io", true},
		{"digitalocean", "registry.digitalocean.com", true},
		{"harbor", "harbor.example.com", true},
		{"harbor", "xyz.c1.gra9.container-registry.ovh.net", true},
		{"oci", "localhost:5000", true},
		{"oci", "registry.example.com/path", false},
		{"oci", "Bad_Host", false},
	}
	for _, tt := range tests {
		p, _ := Lookup(tt.provider)
		if err := p.ValidateEndpoint(tt.endpoint); (err == nil) != tt.ok {
			t.Errorf("%s %s: err=%v want ok=%v", tt.provider, tt.endpoint, err, tt.ok)
		}
	}
}

func TestRepositories(t *testing.T) {
	tests := []struct {
		provider, repo string
		ok             bool
	}{
		{"oci", "app", true},
		{"oci", "team/app", true},
		{"oci", "Team/App", false},
		{"oci", "a//b", false},
		{"oci", "apps/*", false},
		{"dockerhub", "library/nginx", true},
		{"dockerhub", "nginx", false},
		{"gar", "my-project/repo/image", true},
		{"gar", "image", false},
		{"ghcr", "example-org/app", true},
	}
	for _, tt := range tests {
		p, _ := Lookup(tt.provider)
		if err := p.ValidateRepository(tt.repo); (err == nil) != tt.ok {
			t.Errorf("%s %s: err=%v want ok=%v", tt.provider, tt.repo, err, tt.ok)
		}
	}
}

func TestAuthAndCapabilities(t *testing.T) {
	acr, _ := Lookup("acr")
	if acr.AuthTypes["basic"] != AuthDiscouraged || acr.AuthTypes["workload-identity"] != AuthPreferred || len(acr.AuthTypeNames()) != 6 {
		t.Fatalf("acr auth: %v", acr.AuthTypes)
	}
	for name, want := range map[string]bool{"ecr": true, "dockerhub": true, "harbor": true, "acr": false, "gar": false, "ghcr": false, "oci": false} {
		p, _ := Lookup(name)
		if p.Capabilities.LastPulled != want {
			t.Errorf("%s lastPulled = %v", name, p.Capabilities.LastPulled)
		}
	}
	if g, _ := Lookup("ghcr"); g.Capabilities.Untag {
		t.Error("ghcr cannot untag")
	}
}
