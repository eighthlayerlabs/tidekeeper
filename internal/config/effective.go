package config

import (
	"fmt"
	"path"
	"reflect"
	"slices"
	"strings"

	"github.com/eighthlayerlabs/tidekeeper/internal/policy"
)

// Origin levels, from lowest to highest precedence.
const (
	OriginBinary   = "binary"
	OriginDefaults = "defaults"
	OriginRegistry = "registry"
	OriginEnv      = "env"
)

// Effective is the fully resolved settings of one repository, with the origin
// of every key (e.g. "safeguards.minKeep" -> "repository:apps/*").
type Effective struct {
	Settings Settings
	Origins  map[string]string
}

func ptr[T any](v T) *T { return &v }

// BinaryDefaults are the built-in values (ADR 0023): safe by default.
func BinaryDefaults() Settings {
	return Settings{
		DryRun:               ptr(true),
		ProtectInUse:         ptr(true),
		Rules:                ptr([]policy.RuleSpec{}),
		ProtectedTags:        ptr([]string{}),
		UntagSurplusTags:     ptr(false),
		AllowDeleteAll:       ptr(false),
		AllowDeleteAllByTags: ptr(false),
		ArtifactTypes:        ptr([]string{}),
		Safeguards: &SafeguardsSpec{
			MinKeep: ptr(3), MinAge: ptr("7d"), MaxDeletePercent: ptr(50.0), MaxDeletePerRun: ptr(500), ProtectLastN: ptr(0),
		},
	}
}

// DefaultGlobalMaxDeletePerRun is the file-level limit when limits.maxDeletePerRun is unset.
const DefaultGlobalMaxDeletePerRun = 5000

// Resolve computes the effective settings of repository repo in registry r.
// env holds conservative overrides from the environment (see EnvOverrides).
func Resolve(f *File, r *Registry, repo string, env Settings) (Effective, error) {
	eff := Effective{Origins: map[string]string{}}
	overlay(&eff, BinaryDefaults(), OriginBinary)
	overlay(&eff, f.Defaults, OriginDefaults)
	overlay(&eff, r.Settings, OriginRegistry)
	matches, err := MatchRepository(r.Repositories, repo)
	if err != nil {
		return eff, err
	}
	for _, o := range matches {
		overlay(&eff, o.Settings, "repository:"+o.Match)
	}
	applyConservativeEnv(&eff, env)
	return eff, nil
}

// overlay copies every non-nil field of src over eff, recording origins.
// Nested structs (safeguards) merge field by field.
func overlay(eff *Effective, src Settings, origin string) {
	mergeStruct(reflect.ValueOf(&eff.Settings).Elem(), reflect.ValueOf(src), "", origin, eff.Origins)
}

func mergeStruct(dst, src reflect.Value, prefix, origin string, origins map[string]string) {
	t := src.Type()
	for i := 0; i < t.NumField(); i++ {
		sv := src.Field(i)
		if sv.IsNil() {
			continue
		}
		key := prefix + jsonName(t.Field(i))
		dv := dst.Field(i)
		if sv.Elem().Kind() == reflect.Struct && t.Field(i).Type != reflect.TypeFor[*Acknowledgement]() {
			if dv.IsNil() {
				dv.Set(reflect.New(sv.Elem().Type()))
			}
			mergeStruct(dv.Elem(), sv.Elem(), key+".", origin, origins)
			continue
		}
		dv.Set(sv)
		origins[key] = origin
	}
}

func jsonName(f reflect.StructField) string {
	name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
	return name
}

// MatchRepository returns the overrides matching repo, least specific first,
// so more specific overrides win field by field. Two different patterns with
// the same specificity are ambiguous and rejected.
func MatchRepository(overrides []RepositoryOverride, repo string) ([]RepositoryOverride, error) {
	var out []RepositoryOverride
	for _, o := range overrides {
		if ok, err := path.Match(o.Match, repo); err == nil && ok {
			out = append(out, o)
		}
	}
	slices.SortStableFunc(out, func(a, b RepositoryOverride) int { return compareSpecificity(a.Match, b.Match) })
	for i := 1; i < len(out); i++ {
		if out[i].Match != out[i-1].Match && compareSpecificity(out[i].Match, out[i-1].Match) == 0 {
			return nil, fmt.Errorf("repository %q matches overrides %q and %q with the same specificity", repo, out[i-1].Match, out[i].Match)
		}
	}
	return out, nil
}

// compareSpecificity orders patterns from least to most specific: an exact
// name beats any glob; then a longer literal prefix; then fewer wildcards.
func compareSpecificity(a, b string) int {
	sa, sb := specificity(a), specificity(b)
	for i := range sa {
		if sa[i] != sb[i] {
			return sa[i] - sb[i]
		}
	}
	return 0
}

func specificity(p string) [3]int {
	wild := strings.IndexAny(p, "*?[\\")
	if wild < 0 {
		return [3]int{1, len(p), 0}
	}
	return [3]int{0, wild, -strings.Count(p, "*") - strings.Count(p, "?") - strings.Count(p, "[")}
}

// SameSpecificity reports whether two different patterns rank equally.
func SameSpecificity(a, b string) bool { return compareSpecificity(a, b) == 0 }
