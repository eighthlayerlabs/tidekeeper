// Package ecr is the Amazon ECR (private) adapter (tidekeeper-ecr).
// Identity, request signing and retries use aws-sdk-go-v2 (config and
// service/ecr only, ADR 0004). Listing, tag resolution and deletion use
// the ECR API; only the manifests of image indexes are read (to know
// their children), and usage snapshots go through the registry endpoint
// with an ECR authorization token. Facts and sources: docs/providers/ecr.md;
// decisions: ADR 0043.
package ecr

import (
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	orasauth "oras.land/oras-go/v2/registry/remote/auth"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/oci"
)

// endpointRe extracts the account and region from a private registry host.
var endpointRe = regexp.MustCompile(`^([0-9]{12})\.dkr\.ecr\.([a-z0-9-]+)\.amazonaws\.com(?:\.cn)?$`)

// API is the part of the ECR client the adapter uses.
type API interface {
	DescribeRepositories(context.Context, *ecr.DescribeRepositoriesInput, ...func(*ecr.Options)) (*ecr.DescribeRepositoriesOutput, error)
	DescribeImages(context.Context, *ecr.DescribeImagesInput, ...func(*ecr.Options)) (*ecr.DescribeImagesOutput, error)
	BatchGetImage(context.Context, *ecr.BatchGetImageInput, ...func(*ecr.Options)) (*ecr.BatchGetImageOutput, error)
	BatchDeleteImage(context.Context, *ecr.BatchDeleteImageInput, ...func(*ecr.Options)) (*ecr.BatchDeleteImageOutput, error)
	GetAuthorizationToken(context.Context, *ecr.GetAuthorizationTokenInput, ...func(*ecr.Options)) (*ecr.GetAuthorizationTokenOutput, error)
}

// Options configure an Adapter directly (tests); Factory builds them from
// the configuration.
type Options struct {
	Endpoint  string // <account>.dkr.ecr.<region>.amazonaws.com
	PlainHTTP bool   // tests only
	Account   string // overrides the account derived from Endpoint (tests)
	API       API
	Transport http.RoundTripper // registry endpoint (tests)
	UserAgent string
	Logger    *slog.Logger
}

// Adapter implements providers.Provider for one ECR registry.
type Adapter struct {
	api     API
	reg     *oci.Adapter
	account string

	mu       sync.Mutex
	regCred  orasauth.Credential
	regUntil time.Time
}

var (
	_ providers.Provider      = (*Adapter)(nil)
	_ providers.Prober        = (*Adapter)(nil)
	_ providers.TagResolver   = (*Adapter)(nil)
	_ providers.ArtifactStore = (*Adapter)(nil)
)

// New builds an adapter.
func New(o Options) (*Adapter, error) {
	account := o.Account
	if account == "" {
		m := endpointRe.FindStringSubmatch(o.Endpoint)
		if m == nil {
			return nil, fmt.Errorf("endpoint %q: want <account>.dkr.ecr.<region>.amazonaws.com", o.Endpoint)
		}
		account = m[1]
	}
	a := &Adapter{api: o.API, account: account}
	reg, err := oci.New(oci.Options{
		Endpoint: o.Endpoint, PlainHTTP: o.PlainHTTP, Transport: o.Transport, UserAgent: o.UserAgent, Logger: o.Logger,
		CredentialFunc: a.registryCredential,
	})
	if err != nil {
		return nil, err
	}
	a.reg = reg
	return a, nil
}

// registryCredential exchanges an ECR authorization token (12 hours) for
// the registry endpoint, used only for usage snapshots.
func (a *Adapter) registryCredential(ctx context.Context, _ string) (orasauth.Credential, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if time.Now().Before(a.regUntil) {
		return a.regCred, nil
	}
	out, err := a.api.GetAuthorizationToken(ctx, &ecr.GetAuthorizationTokenInput{})
	if err != nil {
		return orasauth.EmptyCredential, fmt.Errorf("ecr GetAuthorizationToken: %w", classify(err))
	}
	if len(out.AuthorizationData) == 0 || out.AuthorizationData[0].AuthorizationToken == nil {
		return orasauth.EmptyCredential, fmt.Errorf("ecr GetAuthorizationToken: no token")
	}
	raw, err := base64.StdEncoding.DecodeString(*out.AuthorizationData[0].AuthorizationToken)
	if err != nil {
		return orasauth.EmptyCredential, fmt.Errorf("ecr authorization token: %w", err)
	}
	user, pass, ok := strings.Cut(string(raw), ":")
	if !ok {
		return orasauth.EmptyCredential, fmt.Errorf("ecr authorization token: not user:password")
	}
	a.regCred = orasauth.Credential{Username: user, Password: pass}
	a.regUntil = reuseUntil(time.Now(), out.AuthorizationData[0].ExpiresAt)
	return a.regCred, nil
}

// reuseUntil is when a registry token stops being reused: an hour before it
// expires (tokens last 12 h), or halfway through a shorter remaining life,
// so a nearly expired token is not fetched again on every request.
func reuseUntil(now time.Time, expires *time.Time) time.Time {
	if expires == nil {
		return now.Add(time.Hour)
	}
	margin := min(time.Hour, expires.Sub(now)/2)
	return expires.Add(-margin)
}

// Factory builds the adapter for a configured registry (providers.Factory).
// workload-identity (EKS Pod Identity, IRSA) and oidc (web identity
// through AWS_ROLE_ARN and AWS_WEB_IDENTITY_TOKEN_FILE) use the SDK's
// default credential chain; static-token is a long-lived access key pair
// (discouraged).
func Factory(r *config.Registry, env providers.Env) (providers.Provider, error) {
	m := endpointRe.FindStringSubmatch(r.Endpoint)
	if m == nil {
		return nil, fmt.Errorf("registry %s: endpoint %q is not an ECR private registry", r.Name, r.Endpoint)
	}
	opts := []func(*awsconfig.LoadOptions) error{awsconfig.WithRegion(m[2])}
	switch r.AuthRef.AuthType {
	case "workload-identity", "oidc":
	case "static-token":
		id, err := env.Secrets.Role(r.AuthRef, "accessKeyId")
		if err != nil {
			return nil, fmt.Errorf("registry %s: %w", r.Name, err)
		}
		secret, err := env.Secrets.Role(r.AuthRef, "secretAccessKey")
		if err != nil {
			return nil, fmt.Errorf("registry %s: %w", r.Name, err)
		}
		opts = append(opts, awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(id, secret, "")))
	default:
		return nil, fmt.Errorf("registry %s: authType %q is not supported by the ecr adapter", r.Name, r.AuthRef.AuthType)
	}
	cfg, err := awsconfig.LoadDefaultConfig(context.Background(), opts...)
	if err != nil {
		return nil, fmt.Errorf("registry %s: aws config: %w", r.Name, err)
	}
	client := ecr.NewFromConfig(cfg, func(o *ecr.Options) {
		if env.UserAgent != "" {
			o.AppID = sanitizeAppID(env.UserAgent)
		}
	})
	return New(Options{Endpoint: r.Endpoint, API: client, UserAgent: env.UserAgent, Logger: env.Logger})
}

// sanitizeAppID keeps the AWS app ID within its allowed characters.
func sanitizeAppID(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == ' ' || r == '(' || r == ')' || r == ';' || r == ',' {
			return '-'
		}
		return r
	}, s)
	if len(s) > 50 {
		s = s[:50]
	}
	return s
}
