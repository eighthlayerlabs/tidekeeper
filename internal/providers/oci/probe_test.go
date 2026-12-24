package oci

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"testing"
	"time"

	orasauth "oras.land/oras-go/v2/registry/remote/auth"

	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
)

// jwtGranting builds an unsigned JWT whose access claim grants actions on repo.
func jwtGranting(repo string, actions ...string) string {
	claims, _ := json.Marshal(map[string]any{"access": []any{map[string]any{"type": "repository", "name": repo, "actions": actions}}})
	enc := base64.RawURLEncoding.EncodeToString
	return enc([]byte(`{"alg":"none"}`)) + "." + enc(claims) + ".sig"
}

func TestContractPingAndRepositoryExists(t *testing.T) {
	f := newFakeRegistry()
	f.addImage("app", "", 1, "v1")
	a := adapter(t, f.start(t), orasauth.EmptyCredential)
	ctx := context.Background()
	date, err := a.Ping(ctx)
	if err != nil || time.Since(date) > time.Minute {
		t.Fatalf("ping: %v %v", date, err)
	}
	if ok, err := a.RepositoryExists(ctx, "app"); !ok || err != nil {
		t.Fatalf("exists: %v %v", ok, err)
	}
	if ok, err := a.RepositoryExists(ctx, "nope"); ok || err != nil {
		t.Fatalf("missing: %v %v", ok, err)
	}
	if _, err := a.RepositoryExists(ctx, "Bad Name"); err == nil {
		t.Fatal("invalid name must fail")
	}
	if ep := a.Endpoint(); ep.Host == "" || !ep.PlainHTTP {
		t.Fatalf("endpoint %+v", ep)
	}
}

func TestContractPingDenied(t *testing.T) {
	f := newFakeRegistry()
	f.user, f.pw = "ci", "pw"
	a := adapter(t, f.start(t), orasauth.Credential{Username: "ci", Password: "wrong"})
	if _, err := a.Ping(context.Background()); !errors.Is(err, providers.ErrDenied) {
		t.Fatalf("got %v", err)
	}
	if _, err := a.RepositoryExists(context.Background(), "app"); !errors.Is(err, providers.ErrDenied) {
		t.Fatalf("got %v", err)
	}
}

func TestContractDeletePermission(t *testing.T) {
	tests := []struct {
		name  string
		user  string // basic auth when set and token empty
		token string // bearer token flow when set
		want  providers.Permission
	}{
		{"anonymous", "", "", providers.PermissionUnverifiable},
		{"basic", "ci", "", providers.PermissionUnverifiable},
		{"opaque token", "ci", "opaque", providers.PermissionUnverifiable},
		{"jwt with delete", "ci", jwtGranting("app", "pull", "delete"), providers.PermissionGranted},
		{"jwt wildcard", "ci", jwtGranting("app", "*"), providers.PermissionGranted},
		{"jwt pull only", "ci", jwtGranting("app", "pull"), providers.PermissionDenied},
		{"jwt for another repository", "ci", jwtGranting("other", "delete"), providers.PermissionDenied},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFakeRegistry()
			f.user, f.pw, f.token = tt.user, "pw", tt.token
			f.addImage("app", "", 1, "v1")
			a := adapter(t, f.start(t), orasauth.Credential{Username: tt.user, Password: "pw"})
			got, detail, err := a.DeletePermission(context.Background(), "app")
			if err != nil || got != tt.want || detail == "" {
				t.Fatalf("got %s (%s) %v, want %s", got, detail, err, tt.want)
			}
			if len(f.deletedRequests()) != 0 {
				t.Fatal("the permission check must not send DELETE")
			}
		})
	}
}

func TestContractDeletePermissionDeniedRead(t *testing.T) {
	f := newFakeRegistry()
	f.user, f.pw = "ci", "pw"
	a := adapter(t, f.start(t), orasauth.Credential{Username: "ci", Password: "wrong"})
	if _, _, err := a.DeletePermission(context.Background(), "app"); !errors.Is(err, providers.ErrDenied) {
		t.Fatalf("got %v", err)
	}
}

func TestAccessActions(t *testing.T) {
	if _, ok := accessActions("a.b", "x"); ok {
		t.Fatal("not a JWT")
	}
	if _, ok := accessActions("a.!!.c", "x"); ok {
		t.Fatal("bad base64")
	}
	noAccess := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"x"}`))
	if _, ok := accessActions("a."+noAccess+".c", "x"); ok {
		t.Fatal("JWT without access claim is not inspectable")
	}
	upper := base64.RawURLEncoding.EncodeToString([]byte(`{"access":[{"Type":"Repository","Name":"x","Actions":["delete"]}]}`))
	if acts, ok := accessActions("a."+upper+".c", "x"); !ok || len(acts) != 1 {
		t.Fatalf("field names are matched case-insensitively: %v", acts)
	}
}

func TestContractResolveTag(t *testing.T) {
	f := newFakeRegistry()
	d := f.addImage("app", "", 1, "v1")
	a := adapter(t, f.start(t), orasauth.EmptyCredential)
	ctx := context.Background()
	if got, err := a.ResolveTag(ctx, "app", "v1"); err != nil || string(got) != d {
		t.Fatalf("%s %v", got, err)
	}
	if _, err := a.ResolveTag(ctx, "app", "missing"); !errors.Is(err, providers.ErrNotFound) {
		t.Fatalf("missing tag: want ErrNotFound (apply skips the action as changed), got %v", err)
	}
	if _, err := a.ResolveTag(ctx, "app", "../x"); err == nil {
		t.Fatal("invalid tag must fail")
	}
}

func TestContractFetchArtifact(t *testing.T) {
	const mt = "application/vnd.example.test+json"
	f := newFakeRegistry()
	ld, ls := f.addBlob([]byte(`{"hello":"world"}`))
	cd, cs := f.addBlob([]byte(`{}`))
	f.addManifest("usage", mtImage, map[string]any{
		"schemaVersion": 2, "mediaType": mtImage, "artifactType": mt,
		"config": map[string]any{"mediaType": "application/vnd.oci.empty.v1+json", "digest": cd, "size": cs},
		"layers": []any{map[string]any{"mediaType": mt, "digest": ld, "size": ls}},
	}, "prod")
	f.addImage("usage", "", 1, "image")
	a := adapter(t, f.start(t), orasauth.EmptyCredential)
	ctx := context.Background()
	data, d, err := a.FetchArtifact(ctx, "usage", "prod", mt, 1024)
	if err != nil || string(data) != `{"hello":"world"}` || d == "" {
		t.Fatalf("%s %s %v", data, d, err)
	}
	if _, _, err := a.FetchArtifact(ctx, "usage", "prod", mt, 4); err == nil {
		t.Fatal("size limit")
	}
	if _, _, err := a.FetchArtifact(ctx, "usage", "image", mt, 1024); err == nil {
		t.Fatal("an image is not the requested artifact type")
	}
	if _, _, err := a.FetchArtifact(ctx, "usage", "missing", mt, 1024); err == nil {
		t.Fatal("missing tag")
	}
	if _, err := a.PushArtifact(ctx, "usage", "../x", mt, nil); err == nil {
		t.Fatal("invalid tag")
	}
}
