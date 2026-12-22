module github.com/eighthlayerlabs/tidekeeper/allinone

go 1.27.0

toolchain go1.27.5

// Built from the workspace (go.work) or these replaces; see providers/acr/go.mod (ADR 0035).
replace (
	github.com/eighthlayerlabs/tidekeeper => ../
	github.com/eighthlayerlabs/tidekeeper/providers/acr => ../providers/acr
)

require (
	github.com/eighthlayerlabs/tidekeeper v0.0.0-00010101000000-000000000000
	github.com/eighthlayerlabs/tidekeeper/providers/acr v0.0.0-00010101000000-000000000000
)

require (
	github.com/Azure/azure-sdk-for-go/sdk/azcore v1.24.1 // indirect
	github.com/Azure/azure-sdk-for-go/sdk/azidentity v1.15.0 // indirect
	github.com/Azure/azure-sdk-for-go/sdk/containers/azcontainerregistry v0.2.3 // indirect
	github.com/Azure/azure-sdk-for-go/sdk/internal v1.13.1 // indirect
	github.com/AzureAD/microsoft-authentication-library-for-go v1.10.1 // indirect
	github.com/golang-jwt/jwt/v5 v5.4.0 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/kylelemons/godebug v1.1.0 // indirect
	github.com/opencontainers/go-digest v1.0.0 // indirect
	github.com/opencontainers/image-spec v1.1.1 // indirect
	github.com/pkg/browser v0.0.0-20240102092130-5ac0b6a4141c // indirect
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3 // indirect
	go.yaml.in/yaml/v3 v3.0.6 // indirect
	golang.org/x/crypto v0.60.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.45.0 // indirect
	oras.land/oras-go/v2 v2.7.1 // indirect
)
