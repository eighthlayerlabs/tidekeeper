package gar

import (
	"context"
	"encoding/json"
	"fmt"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
)

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

// tokenSource maps an authType to Google credentials, checking the
// credential type every time (the untyped CredentialsFromJSON is a
// documented risk, docs/providers/gar.md §1):
//
//   - workload-identity, oidc: a Workload Identity Federation credential
//     configuration (external_account) named by GOOGLE_APPLICATION_CREDENTIALS,
//     or, without it, the GKE/GCE metadata server. A service account key
//     there is refused: that is key-file.
//   - managed-identity: the metadata server only.
//   - key-file: a service account key (discouraged).
//   - static-token: a short-lived access token (about one hour).
func tokenSource(ctx context.Context, a config.AuthRef, env providers.Env) (oauth2.TokenSource, error) {
	switch a.AuthType {
	case "workload-identity", "oidc":
		return federated(ctx, env)
	case "managed-identity":
		return google.ComputeTokenSource("", scope), nil
	case "key-file":
		raw, err := env.Secrets.Role(a, "keyFile")
		if err != nil {
			return nil, err
		}
		creds, err := google.CredentialsFromJSONWithType(ctx, []byte(raw), google.ServiceAccount, scope)
		if err != nil {
			return nil, fmt.Errorf("keyFile must be a service account key: %w", err)
		}
		return creds.TokenSource, nil
	case "static-token":
		tok, err := env.Secrets.Role(a, "token")
		if err != nil {
			return nil, err
		}
		return oauth2.StaticTokenSource(&oauth2.Token{AccessToken: tok, TokenType: "Bearer"}), nil
	}
	return nil, fmt.Errorf("authType %q is not supported by the gar adapter", a.AuthType)
}

// federated reads the external_account configuration named by
// GOOGLE_APPLICATION_CREDENTIALS, or uses the metadata server without it.
func federated(ctx context.Context, env providers.Env) (oauth2.TokenSource, error) {
	var path string
	if env.Secrets.LookupEnv != nil {
		path, _ = env.Secrets.LookupEnv("GOOGLE_APPLICATION_CREDENTIALS")
	}
	if path == "" {
		return google.ComputeTokenSource("", scope), nil
	}
	raw, err := env.Secrets.File(path)
	if err != nil {
		return nil, fmt.Errorf("GOOGLE_APPLICATION_CREDENTIALS: %w", err)
	}
	creds, err := google.CredentialsFromJSONWithType(ctx, raw, google.ExternalAccount, scope)
	if err != nil {
		return nil, fmt.Errorf("GOOGLE_APPLICATION_CREDENTIALS must be a Workload Identity Federation configuration (external_account): %w", err)
	}
	return creds.TokenSource, nil
}
