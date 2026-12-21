package buildinfo

import (
	"runtime/debug"
	"strings"
	"testing"
)

func TestFillFromBuildInfo(t *testing.T) {
	tests := []struct {
		name string
		in   Info
		bi   debug.BuildInfo
		want Info
	}{
		{
			name: "fills version and vcs data when unset",
			in:   Info{Version: "dev"},
			bi: debug.BuildInfo{
				Main:     debug.Module{Version: "v1.2.3"},
				Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "abc"}, {Key: "vcs.time", Value: "2026-12-17T00:00:00Z"}},
			},
			want: Info{Version: "v1.2.3", Commit: "abc", Date: "2026-12-17T00:00:00Z"},
		},
		{
			name: "keeps ldflags values",
			in:   Info{Version: "v9.9.9", Commit: "fromldflags", Date: "d"},
			bi: debug.BuildInfo{
				Main:     debug.Module{Version: "v1.2.3"},
				Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "abc"}},
			},
			want: Info{Version: "v9.9.9", Commit: "fromldflags", Date: "d"},
		},
		{
			name: "ignores devel main version",
			in:   Info{Version: "dev"},
			bi:   debug.BuildInfo{Main: debug.Module{Version: "(devel)"}},
			want: Info{Version: "dev"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.in
			fillFromBuildInfo(&got, &tt.bi)
			if got != tt.want {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestGetReportsPlatform(t *testing.T) {
	info := Get()
	if info.GoVersion == "" || !strings.Contains(info.Platform, "/") {
		t.Fatalf("incomplete info: %+v", info)
	}
}

func TestString(t *testing.T) {
	s := Info{Version: "v1", GoVersion: "go1.27.5", Platform: "linux/amd64", Commit: "abc"}.String()
	if s != "v1 (go1.27.5, linux/amd64) commit abc" {
		t.Fatalf("unexpected: %q", s)
	}
}
