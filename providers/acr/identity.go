package acr

import (
	"fmt"
	"strings"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/cloud"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"

	"github.com/eighthlayerlabs/tidekeeper/internal/auth"
	"github.com/eighthlayerlabs/tidekeeper/internal/config"
)

// entraAuthTypes authenticate with a Microsoft Entra identity; the other ACR
// authTypes (static-token, basic) use registry-native credentials.
var entraAuthTypes = map[string]bool{
	"workload-identity": true, "managed-identity": true, "client-secret": true, "client-cert": true,
}

// cloudFor picks the Entra authority from the login server suffix.
func cloudFor(endpoint string) cloud.Configuration {
	switch {
	case strings.HasSuffix(strings.ToLower(endpoint), ".azurecr.cn"):
		return cloud.AzureChina
	case strings.HasSuffix(strings.ToLower(endpoint), ".azurecr.us"):
		return cloud.AzureGovernment
	default:
		return cloud.AzurePublic
	}
}

// entraCredential builds the azidentity credential for an Entra authType.
// Optional params.clientId / params.tenantId override the environment
// injected by the workload identity webhook or the managed identity default.
func entraCredential(a config.AuthRef, s auth.Resolver, opts azcore.ClientOptions) (azcore.TokenCredential, error) {
	switch a.AuthType {
	case "workload-identity":
		return azidentity.NewWorkloadIdentityCredential(&azidentity.WorkloadIdentityCredentialOptions{
			ClientOptions: opts, ClientID: a.Params["clientId"], TenantID: a.Params["tenantId"],
		})
	case "managed-identity":
		o := &azidentity.ManagedIdentityCredentialOptions{ClientOptions: opts}
		if id := a.Params["clientId"]; id != "" {
			o.ID = azidentity.ClientID(id)
		}
		return azidentity.NewManagedIdentityCredential(o)
	case "client-secret":
		secret, err := s.Role(a, "clientSecret")
		if err != nil {
			return nil, err
		}
		return azidentity.NewClientSecretCredential(a.Params["tenantId"], a.Params["clientId"], secret,
			&azidentity.ClientSecretCredentialOptions{ClientOptions: opts})
	case "client-cert":
		return certificateCredential(a, s, opts)
	default:
		return nil, fmt.Errorf("authType %q is not a Microsoft Entra authType", a.AuthType)
	}
}

// certificateCredential uses a service principal certificate (PEM cert and key).
func certificateCredential(a config.AuthRef, s auth.Resolver, opts azcore.ClientOptions) (azcore.TokenCredential, error) {
	cert, err := s.Role(a, "cert")
	if err != nil {
		return nil, err
	}
	key, err := s.Role(a, "key")
	if err != nil {
		return nil, err
	}
	certs, pk, err := azidentity.ParseCertificates([]byte(cert+"\n"+key), nil)
	if err != nil {
		return nil, fmt.Errorf("service principal certificate: %w", err)
	}
	return azidentity.NewClientCertificateCredential(a.Params["tenantId"], a.Params["clientId"], certs, pk,
		&azidentity.ClientCertificateCredentialOptions{ClientOptions: opts})
}
