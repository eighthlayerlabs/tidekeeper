package acr

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/Azure/azure-sdk-for-go/sdk/containers/azcontainerregistry"
	orasauth "oras.land/oras-go/v2/registry/remote/auth"
)

// entraScope is the Microsoft Entra scope for ACR tokens. azcontainerregistry
// uses this audience for every cloud since v0.2.3 (docs/providers/acr.md §1).
const entraScope = "https://containerregistry.azure.net/.default"

const (
	// renewBefore re-exchanges the ACR refresh token this long before it expires.
	renewBefore = 5 * time.Minute
	// unknownLifetime is assumed when the refresh token's expiry cannot be read.
	unknownLifetime = 30 * time.Minute
)

// exchanger is the ACR token exchange (azcontainerregistry.AuthenticationClient).
type exchanger interface {
	ExchangeAADAccessTokenForACRRefreshToken(ctx context.Context, grantType azcontainerregistry.PostContentSchemaGrantType, service string,
		options *azcontainerregistry.AuthenticationClientExchangeAADAccessTokenForACRRefreshTokenOptions,
	) (azcontainerregistry.AuthenticationClientExchangeAADAccessTokenForACRRefreshTokenResponse, error)
}

// entraSource turns a Microsoft Entra identity into ACR credentials: an Entra
// access token is exchanged (POST /oauth2/exchange) for an ACR refresh token,
// which oras-go then trades for per-scope access tokens at /oauth2/token
// (docs/providers/acr.md §8). The refresh token is cached and renewed before
// it expires, so long runs keep working.
type entraSource struct {
	cred     azcore.TokenCredential
	exchange exchanger
	host     string
	now      func() time.Time

	mu      sync.Mutex
	refresh string
	expires time.Time
}

// credential implements orasauth.CredentialFunc.
func (s *entraSource) credential(ctx context.Context, hostport string) (orasauth.Credential, error) {
	if !strings.EqualFold(hostport, s.host) {
		return orasauth.EmptyCredential, nil // never send ACR credentials elsewhere
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.refresh == "" || !s.now().Before(s.expires.Add(-renewBefore)) {
		if err := s.renew(ctx); err != nil {
			return orasauth.EmptyCredential, err
		}
	}
	return orasauth.Credential{RefreshToken: s.refresh}, nil
}

func (s *entraSource) renew(ctx context.Context) error {
	tok, err := s.cred.GetToken(ctx, policy.TokenRequestOptions{Scopes: []string{entraScope}})
	if err != nil {
		return fmt.Errorf("microsoft entra token: %w", err)
	}
	resp, err := s.exchange.ExchangeAADAccessTokenForACRRefreshToken(ctx, azcontainerregistry.PostContentSchemaGrantTypeAccessToken, s.host,
		&azcontainerregistry.AuthenticationClientExchangeAADAccessTokenForACRRefreshTokenOptions{AccessToken: &tok.Token})
	if err != nil {
		return fmt.Errorf("acr token exchange: %w", err)
	}
	if resp.RefreshToken == nil || *resp.RefreshToken == "" {
		return fmt.Errorf("acr token exchange: empty refresh token")
	}
	s.refresh = *resp.RefreshToken
	s.expires = tokenExpiry(s.refresh, s.now())
	return nil
}

// tokenExpiry reads the "exp" claim of a JWT without verifying it: it only
// decides when to renew. Unreadable tokens get a short assumed lifetime.
func tokenExpiry(token string, now time.Time) time.Time {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return now.Add(unknownLifetime)
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return now.Add(unknownLifetime)
	}
	var claims struct {
		Exp int64 `json:"exp"`
	}
	if json.Unmarshal(payload, &claims) != nil || claims.Exp <= 0 {
		return now.Add(unknownLifetime)
	}
	return time.Unix(claims.Exp, 0)
}
