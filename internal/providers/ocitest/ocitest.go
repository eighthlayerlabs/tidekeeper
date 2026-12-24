// Package ocitest is an in-memory OCI Distribution registry for the unit
// and contract tests of adapters that read the manifest graph through the
// oci adapter (oci, GHCR, Docker Hub, DigitalOcean). It serves tags,
// manifests, blobs and, optionally, the referrers API, deletes manifests
// and checks optional basic auth;
// it is never linked into a binary.
package ocitest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Registry is the fake. The zero value is not usable: call New.
type Registry struct {
	mu        sync.Mutex
	manifests map[string]map[string]manifest // repo -> digest -> manifest
	tags      map[string]map[string]string   // repo -> tag -> digest
	blobs     map[string][]byte
	// User and Password, when set, are required as basic auth.
	User, Password string
	// RefuseReferenced answers 403 DENIED to deleting a tagged manifest
	// (Docker Hub). AsyncDelete deletes but answers 500 (Docker Hub's
	// background deletion).
	RefuseReferenced, AsyncDelete bool
	// Deleted lists the digests deleted, in order.
	Deleted []string
	// ManifestGets lists repo:ref of every manifest GET (a pull on Docker
	// Hub); HEADs are not recorded.
	ManifestGets []string
	// ReferrersAPI serves GET /v2/<repo>/referrers/<digest>; without it
	// that route is a 404, as on registries that only have the referrers
	// tag schema. ReferrersGets lists repo@digest of every referrers call.
	ReferrersAPI  bool
	ReferrersGets []string
}

type manifest struct {
	mediaType    string
	body         []byte
	artifactType string
	subject      string
	annotations  map[string]string
}

// Platform of an image or index entry.
type Platform struct{ OS, Arch string }

// New returns an empty registry.
func New() *Registry {
	return &Registry{manifests: map[string]map[string]manifest{}, tags: map[string]map[string]string{}, blobs: map[string][]byte{}}
}

// Digest returns the sha256 digest of b.
func Digest(b []byte) string {
	s := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(s[:])
}

func (r *Registry) blob(b []byte) (string, int) {
	d := Digest(b)
	r.blobs[d] = b
	return d, len(b)
}

// Manifest stores a manifest and tags it; it returns the digest and size.
func (r *Registry) Manifest(repo, mediaType string, body any, tags ...string) (string, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	b, err := json.Marshal(body)
	if err != nil {
		panic(err)
	}
	d := Digest(b)
	if r.manifests[repo] == nil {
		r.manifests[repo], r.tags[repo] = map[string]manifest{}, map[string]string{}
	}
	r.manifests[repo][d] = manifest{mediaType: mediaType, body: b}
	for _, t := range tags {
		r.tags[repo][t] = d
	}
	return d, len(b)
}

// Image stores a one-layer image; seed makes its content unique.
func (r *Registry) Image(repo, seed string, p Platform, tags ...string) (string, int) {
	r.mu.Lock()
	cd, cs := r.blob([]byte(fmt.Sprintf(`{"os":%q,"architecture":%q}`, p.OS, p.Arch)))
	ld, ls := r.blob([]byte(seed))
	r.mu.Unlock()
	return r.Manifest(repo, "application/vnd.oci.image.manifest.v1+json", map[string]any{
		"schemaVersion": 2, "mediaType": "application/vnd.oci.image.manifest.v1+json",
		"config": map[string]any{"mediaType": "application/vnd.oci.image.config.v1+json", "digest": cd, "size": cs},
		"layers": []any{map[string]any{"mediaType": "application/vnd.oci.image.layer.v1.tar+gzip", "digest": ld, "size": ls}},
	}, tags...)
}

// Referrer stores an artifact manifest whose subject is subject (a
// signature, an SBOM), with optional annotations; seed makes it unique.
func (r *Registry) Referrer(repo, subject, artifactType, seed string, annotations map[string]string, tags ...string) (string, int) {
	r.mu.Lock()
	ld, ls := r.blob([]byte(seed))
	sm, ok := r.manifests[repo][subject]
	r.mu.Unlock()
	if !ok {
		sm = manifest{mediaType: "application/vnd.oci.image.manifest.v1+json"}
	}
	body := map[string]any{
		"schemaVersion": 2, "mediaType": "application/vnd.oci.image.manifest.v1+json", "artifactType": artifactType,
		"config":  map[string]any{"mediaType": "application/vnd.oci.empty.v1+json", "digest": "sha256:44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a", "size": 2},
		"layers":  []any{map[string]any{"mediaType": "application/octet-stream", "digest": ld, "size": ls}},
		"subject": map[string]any{"mediaType": sm.mediaType, "digest": subject, "size": len(sm.body)},
	}
	if len(annotations) > 0 {
		body["annotations"] = annotations
	}
	d, n := r.Manifest(repo, "application/vnd.oci.image.manifest.v1+json", body, tags...)
	r.mu.Lock()
	m := r.manifests[repo][d]
	m.artifactType, m.subject, m.annotations = artifactType, subject, annotations
	r.manifests[repo][d] = m
	r.mu.Unlock()
	return d, n
}

// Child is an index entry.
type Child struct {
	Digest   string
	Size     int
	Platform Platform
}

// Index stores an image index over children.
func (r *Registry) Index(repo string, children []Child, tags ...string) (string, int) {
	var ms []any
	for _, c := range children {
		ms = append(ms, map[string]any{
			"mediaType": "application/vnd.oci.image.manifest.v1+json", "digest": c.Digest, "size": c.Size,
			"platform": map[string]string{"os": c.Platform.OS, "architecture": c.Platform.Arch},
		})
	}
	return r.Manifest(repo, "application/vnd.oci.image.index.v1+json", map[string]any{
		"schemaVersion": 2, "mediaType": "application/vnd.oci.image.index.v1+json", "manifests": ms,
	}, tags...)
}

// ServeHTTP implements the read side of the Distribution API.
func (r *Registry) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.User != "" {
		if u, p, ok := req.BasicAuth(); !ok || u != r.User || p != r.Password {
			w.Header().Set("WWW-Authenticate", `Basic realm="ocitest"`)
			writeErr(w, http.StatusUnauthorized, "UNAUTHORIZED")
			return
		}
	}
	path := strings.TrimPrefix(req.URL.Path, "/v2/")
	switch {
	case req.URL.Path == "/v2/":
		w.WriteHeader(http.StatusOK)
	case strings.HasSuffix(path, "/tags/list"):
		r.serveTags(w, strings.TrimSuffix(path, "/tags/list"))
	case strings.Contains(path, "/referrers/"):
		repo, d, _ := strings.Cut(path, "/referrers/")
		r.serveReferrers(w, repo, d)
	case strings.Contains(path, "/manifests/"):
		repo, ref, _ := strings.Cut(path, "/manifests/")
		r.manifestRoute(w, req, repo, ref)
	case strings.Contains(path, "/blobs/"):
		_, d, _ := strings.Cut(path, "/blobs/")
		r.serveBlob(w, req, d)
	default:
		writeErr(w, http.StatusNotFound, "UNSUPPORTED")
	}
}

func (r *Registry) manifestRoute(w http.ResponseWriter, req *http.Request, repo, ref string) {
	if req.Method == http.MethodDelete {
		r.deleteManifest(w, repo, ref)
		return
	}
	r.serveManifest(w, req, repo, ref)
}

// serveReferrers answers the referrers API: an index of the manifests whose
// subject is d (an empty index when there are none, as the spec requires),
// or a 404 without ReferrersAPI.
func (r *Registry) serveReferrers(w http.ResponseWriter, repo, d string) {
	r.ReferrersGets = append(r.ReferrersGets, repo+"@"+d)
	if !r.ReferrersAPI {
		writeErr(w, http.StatusNotFound, "UNSUPPORTED")
		return
	}
	ds := []map[string]any{}
	digests := make([]string, 0, len(r.manifests[repo]))
	for md := range r.manifests[repo] {
		digests = append(digests, md)
	}
	slices.Sort(digests)
	for _, md := range digests {
		m := r.manifests[repo][md]
		if m.subject != d {
			continue
		}
		e := map[string]any{"mediaType": m.mediaType, "digest": md, "size": len(m.body), "artifactType": m.artifactType}
		if len(m.annotations) > 0 {
			e["annotations"] = m.annotations
		}
		ds = append(ds, e)
	}
	w.Header().Set("Content-Type", "application/vnd.oci.image.index.v1+json")
	_ = json.NewEncoder(w).Encode(map[string]any{"schemaVersion": 2, "mediaType": "application/vnd.oci.image.index.v1+json", "manifests": ds})
}

func (r *Registry) serveTags(w http.ResponseWriter, repo string) {
	if _, ok := r.manifests[repo]; !ok {
		writeErr(w, http.StatusNotFound, "NAME_UNKNOWN") // as distribution answers
		return
	}
	var tags []string
	for t := range r.tags[repo] {
		tags = append(tags, t)
	}
	slices.Sort(tags)
	_ = json.NewEncoder(w).Encode(map[string]any{"name": repo, "tags": tags})
}

func (r *Registry) serveManifest(w http.ResponseWriter, req *http.Request, repo, ref string) {
	if d, ok := r.tags[repo][ref]; ok {
		ref = d
	}
	m, ok := r.manifests[repo][ref]
	if !ok {
		writeErr(w, http.StatusNotFound, "MANIFEST_UNKNOWN")
		return
	}
	w.Header().Set("Content-Type", m.mediaType)
	w.Header().Set("Docker-Content-Digest", ref)
	w.Header().Set("Content-Length", strconv.Itoa(len(m.body)))
	if req.Method != http.MethodHead {
		r.ManifestGets = append(r.ManifestGets, repo+":"+ref)
		_, _ = w.Write(m.body)
	}
}

func (r *Registry) deleteManifest(w http.ResponseWriter, repo, digest string) {
	if _, ok := r.manifests[repo][digest]; !ok {
		writeErr(w, http.StatusNotFound, "MANIFEST_UNKNOWN")
		return
	}
	if r.RefuseReferenced {
		for _, d := range r.tags[repo] {
			if d == digest {
				writeErr(w, http.StatusForbidden, "DENIED")
				return
			}
		}
	}
	delete(r.manifests[repo], digest)
	for t, d := range r.tags[repo] {
		if d == digest {
			delete(r.tags[repo], t)
		}
	}
	r.Deleted = append(r.Deleted, digest)
	if r.AsyncDelete {
		writeErr(w, http.StatusInternalServerError, "UNKNOWN")
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (r *Registry) serveBlob(w http.ResponseWriter, req *http.Request, d string) {
	b, ok := r.blobs[d]
	if !ok {
		writeErr(w, http.StatusNotFound, "BLOB_UNKNOWN")
		return
	}
	w.Header().Set("Docker-Content-Digest", d)
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	if req.Method != http.MethodHead {
		_, _ = w.Write(b)
	}
}

func writeErr(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"errors": []any{map[string]string{"code": code}}})
}
