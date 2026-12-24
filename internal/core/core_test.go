package core

import (
	"strings"
	"testing"
	"time"
)

func TestSortNewestFirstIsDeterministicOnTies(t *testing.T) {
	ts := time.Date(2022, 1, 1, 0, 0, 0, 0, time.UTC)
	a := []Manifest{{Digest: "sha256:b", Created: ts}, {Digest: "sha256:a", Created: ts}, {Digest: "sha256:c", Created: ts.Add(time.Second)}}
	b := []Manifest{a[2], a[0], a[1]}
	SortNewestFirst(a)
	SortNewestFirst(b)
	for i := range a {
		if a[i].Digest != b[i].Digest {
			t.Fatalf("order depends on input: %v vs %v", a, b)
		}
	}
	if a[0].Digest != "sha256:c" || a[1].Digest != "sha256:a" {
		t.Fatalf("unexpected order %v", a)
	}
}

func TestIsImage(t *testing.T) {
	tests := []struct {
		name string
		m    Manifest
		want bool
	}{
		{"empty media type", Manifest{}, true},
		{"oci image", Manifest{MediaType: "application/vnd.oci.image.manifest.v1+json"}, true},
		{"docker list", Manifest{MediaType: "application/vnd.docker.distribution.manifest.list.v2+json"}, true},
		{"helm chart", Manifest{MediaType: "application/vnd.oci.image.manifest.v1+json", ArtifactType: "application/vnd.cncf.helm.config.v1+json"}, false},
		{"signature referrer", Manifest{Subject: "sha256:x"}, false},
		{"unknown media", Manifest{MediaType: "application/x-other"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.m.IsImage(); got != tt.want {
				t.Fatalf("got %v want %v", got, tt.want)
			}
		})
	}
}

func TestTagNamesSorted(t *testing.T) {
	m := Manifest{Tags: []Tag{{Name: "b"}, {Name: "a"}}}
	if got := m.TagNames(); got[0] != "a" || got[1] != "b" {
		t.Fatalf("got %v", got)
	}
	if (Manifest{}).IsUntagged() != true || m.IsUntagged() {
		t.Fatal("IsUntagged wrong")
	}
	if (Manifest{Children: []Digest{"x"}}).IsIndex() != true {
		t.Fatal("IsIndex wrong")
	}
}

func TestDecisionRemoves(t *testing.T) {
	if !DecisionDelete.Removes() || !DecisionUntag.Removes() || DecisionKeep.Removes() || DecisionBlockedInUse.Removes() {
		t.Fatal("Removes wrong")
	}
}

func TestReferent(t *testing.T) {
	hex := strings.Repeat("a", 64)
	cases := []struct {
		m    Manifest
		want Digest
		ok   bool
	}{
		{Manifest{Subject: "sha256:" + Digest(hex)}, Digest("sha256:" + hex), true},
		{Manifest{Tags: []Tag{{Name: "sha256-" + hex + ".sig"}, {Name: "sha256-" + hex + ".att"}}}, Digest("sha256:" + hex), true},
		{Manifest{Tags: []Tag{{Name: "sha256-" + hex + ".sig"}, {Name: "latest"}}}, "", false},
		{Manifest{Tags: []Tag{{Name: "v1"}}}, "", false},
		{Manifest{}, "", false},
	}
	for _, c := range cases {
		if got, ok := c.m.Referent(); got != c.want || ok != c.ok {
			t.Errorf("%+v: %q %v", c.m, got, ok)
		}
	}
}
