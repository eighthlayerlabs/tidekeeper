module github.com/eighthlayerlabs/tidekeeper/providers/gar

go 1.27.0

toolchain go1.27.5

require (
	github.com/eighthlayerlabs/tidekeeper v0.0.0-00010101000000-000000000000
	github.com/opencontainers/go-digest v1.0.0
	golang.org/x/oauth2 v0.38.0
	oras.land/oras-go/v2 v2.7.1
)

require (
	cloud.google.com/go/compute/metadata v0.10.0 // indirect
	github.com/opencontainers/image-spec v1.1.1 // indirect
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3 // indirect
	go.yaml.in/yaml/v3 v3.0.6 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.46.0 // indirect
	golang.org/x/text v0.45.0 // indirect
)

// Built from the workspace (go.work) or this replace (ADR 0035).
replace github.com/eighthlayerlabs/tidekeeper => ../..
