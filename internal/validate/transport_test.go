package validate

import (
	"testing"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/spec"
)

func TestTransportRejectedForManagedProviders(t *testing.T) {
	p, _ := spec.Lookup("acr")
	var c collector
	r := &config.Registry{Endpoint: "myregistry.azurecr.io", Transport: &config.Transport{CAFile: "ca.pem"}}
	checkTransport(r, p, "registries[0]", &c)
	if len(c.checks) != 1 || c.checks[0].Status != StatusFail || c.checks[0].Path != "registries[0].transport" {
		t.Fatalf("got %+v", c.checks)
	}
}

func TestPlainHTTPAllowedCases(t *testing.T) {
	p, _ := spec.Lookup("oci")
	ack := &config.Acknowledgement{Reason: "tests"}
	tests := []struct {
		endpoint, authType string
		want               Status
	}{
		{"registry.example.com", "anonymous", StatusWarn},
		{"localhost:5000", "basic", StatusWarn},
		{"127.0.0.1:5000", "basic", StatusWarn},
		{"[::1]:5000", "static-token", StatusWarn},
		{"registry.example.com:5000", "basic", StatusFail},
		{"10.0.0.1", "basic", StatusFail},
	}
	for _, tt := range tests {
		var c collector
		r := &config.Registry{Endpoint: tt.endpoint, AuthRef: config.AuthRef{AuthType: tt.authType}, Transport: &config.Transport{PlainHTTP: ack}}
		checkTransport(r, p, "r", &c)
		if len(c.checks) != 1 || c.checks[0].Status != tt.want {
			t.Errorf("%s %s: got %+v, want %s", tt.endpoint, tt.authType, c.checks, tt.want)
		}
	}
}
