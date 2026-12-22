package collector

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/usage"
)

// maxRelease bounds one decompressed Helm release (gzip bombs).
const maxRelease = 32 << 20

// HelmOptions select the Helm release history to read (ADR 0007).
type HelmOptions struct {
	Namespaces []string
	Revisions  int    // stored revisions per release, newest first; 0: all
	Driver     string // "secret" (default) or "configmap"
}

// CollectHelm reads the images rendered in the stored revisions of every
// Helm release of the namespaces, so a `helm rollback` target stays
// protected. Decoded releases are used in memory only: nothing but image
// references leaves this function. Any error makes the snapshot incomplete.
func CollectHelm(ctx context.Context, o Options, h HelmOptions) (usage.Snapshot, error) {
	c := &collection{opts: o, cache: map[string]resolved{}}
	snap := usage.Snapshot{Version: usage.SnapshotVersion, Source: o.Cluster + "/helm", CollectedAt: o.Now.UTC(), Complete: true}
	for _, ns := range h.Namespaces {
		revs, err := listRevisions(ctx, o.Client, ns, h.Driver)
		if err != nil {
			snap.Complete = false
			return finish(snap, c), fmt.Errorf("cluster %s: helm releases in %s: %w", o.Cluster, ns, err)
		}
		for _, r := range newest(revs, h.Revisions) {
			if err := c.addRelease(ctx, ns, r); err != nil {
				snap.Complete = false
				return finish(snap, c), fmt.Errorf("cluster %s: %w", o.Cluster, err)
			}
		}
	}
	return finish(snap, c), nil
}

// revision is one stored release revision, still encoded.
type revision struct {
	release string
	version int
	payload string // Helm encoding: base64(gzip(json))
}

// listRevisions lists the Helm storage objects (label owner=helm).
func listRevisions(ctx context.Context, l Lister, ns, driver string) ([]revision, error) {
	resource := "secrets"
	if driver == "configmap" {
		resource = "configmaps"
	}
	path := "/api/v1/namespaces/" + url.PathEscape(ns) + "/" + resource + "?labelSelector=" + url.QueryEscape("owner=helm")
	var out []revision
	err := l.List(ctx, path, func() { out = nil }, func(raw json.RawMessage) error {
		r, err := decodeStorage(raw, driver != "configmap")
		if err != nil {
			return err
		}
		out = append(out, r)
		return nil
	})
	return out, err
}

func decodeStorage(raw json.RawMessage, secret bool) (revision, error) {
	var obj struct {
		Metadata struct {
			Labels map[string]string `json:"labels"`
		} `json:"metadata"`
		Data map[string]string `json:"data"`
	}
	if err := json.Unmarshal(raw, &obj); err != nil {
		return revision{}, err
	}
	name := obj.Metadata.Labels["name"]
	version, err := strconv.Atoi(obj.Metadata.Labels["version"])
	if name == "" || err != nil {
		return revision{}, errors.New("helm storage object without name/version labels")
	}
	payload := obj.Data["release"]
	if secret { // Secret data is base64-encoded by Kubernetes on top of Helm's encoding.
		b, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			return revision{}, fmt.Errorf("release %s v%d: invalid secret data", name, version)
		}
		payload = string(b)
	}
	return revision{release: name, version: version, payload: payload}, nil
}

// newest keeps the n newest revisions of each release (all when n <= 0).
func newest(revs []revision, n int) []revision {
	sort.Slice(revs, func(i, j int) bool {
		if revs[i].release != revs[j].release {
			return revs[i].release < revs[j].release
		}
		return revs[i].version > revs[j].version
	})
	var out []revision
	count := map[string]int{}
	for _, r := range revs {
		if n > 0 && count[r.release] >= n {
			continue
		}
		count[r.release]++
		out = append(out, r)
	}
	return out
}

// addRelease decodes one revision and records the images of its manifest.
func (c *collection) addRelease(ctx context.Context, ns string, r revision) error {
	manifest, err := decodeRelease(r.payload)
	if err != nil {
		return fmt.Errorf("release %s v%d: %w", r.release, r.version, err)
	}
	specs, err := manifestPodSpecs(manifest)
	if err != nil {
		return fmt.Errorf("release %s v%d: %w", r.release, r.version, err)
	}
	w := core.UsageRef{Cluster: c.opts.Cluster, Namespace: ns, Kind: "HelmRelease", Name: fmt.Sprintf("%s (revision %d)", r.release, r.version)}
	for _, s := range specs {
		c.addObject(ctx, w, object{specs: []*podSpec{s}})
	}
	return nil
}

// decodeRelease turns Helm's base64(gzip(json)) into the rendered manifest.
func decodeRelease(payload string) (string, error) {
	b, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return "", errors.New("release is not base64")
	}
	if len(b) > 2 && b[0] == 0x1f && b[1] == 0x8b {
		zr, err := gzip.NewReader(bytes.NewReader(b))
		if err != nil {
			return "", err
		}
		if b, err = io.ReadAll(io.LimitReader(zr, maxRelease+1)); err != nil {
			return "", err
		}
		if len(b) > maxRelease {
			return "", fmt.Errorf("release larger than %d bytes", maxRelease)
		}
	}
	var rel struct {
		Manifest string `json:"manifest"`
	}
	if err := json.Unmarshal(b, &rel); err != nil {
		return "", errors.New("release is not valid JSON")
	}
	return rel.Manifest, nil
}

// podSpecPaths locates the pod spec of each built-in workload kind.
var podSpecPaths = map[string][]string{
	"Pod":         {"spec"},
	"Deployment":  {"spec", "template", "spec"},
	"ReplicaSet":  {"spec", "template", "spec"},
	"StatefulSet": {"spec", "template", "spec"},
	"DaemonSet":   {"spec", "template", "spec"},
	"Job":         {"spec", "template", "spec"},
	"CronJob":     {"spec", "jobTemplate", "spec", "template", "spec"},
}

// manifestPodSpecs extracts the pod specs of the workloads in a rendered
// multi-document manifest. Other kinds (including custom resources) are
// skipped.
func manifestPodSpecs(manifest string) ([]*podSpec, error) {
	dec := yaml.NewDecoder(strings.NewReader(manifest))
	var out []*podSpec
	for {
		var doc map[string]any
		err := dec.Decode(&doc)
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, fmt.Errorf("manifest: %w", err)
		}
		kind, _ := doc["kind"].(string)
		path, ok := podSpecPaths[kind]
		if !ok {
			continue
		}
		spec, err := specAt(doc, path)
		if err != nil {
			return nil, fmt.Errorf("manifest %s: %w", kind, err)
		}
		out = append(out, spec)
	}
}

func specAt(doc map[string]any, path []string) (*podSpec, error) {
	var cur any = doc
	for _, k := range path {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, errors.New("no pod template")
		}
		cur = m[k]
	}
	b, err := json.Marshal(cur)
	if err != nil {
		return nil, err
	}
	var spec podSpec
	if err := json.Unmarshal(b, &spec); err != nil {
		return nil, err
	}
	if len(spec.Containers) == 0 || slices.ContainsFunc(spec.all(), func(c container) bool { return c.Image == "" }) {
		return nil, errors.New("pod spec without containers or images")
	}
	return &spec, nil
}
