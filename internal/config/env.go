package config

import (
	"fmt"
	"strconv"

	"github.com/eighthlayerlabs/tidekeeper/internal/x/units"
)

// Environment variables that may tighten safeguards. They can only make the
// configuration more conservative: a value that would loosen a safeguard is
// ignored and reported, so the environment can never bypass a reviewed policy.
const (
	EnvMinKeep          = "TIDEKEEPER_SAFEGUARDS_MIN_KEEP"
	EnvMinAge           = "TIDEKEEPER_SAFEGUARDS_MIN_AGE"
	EnvMaxDeletePercent = "TIDEKEEPER_SAFEGUARDS_MAX_DELETE_PERCENT"
	EnvMaxDeletePerRun  = "TIDEKEEPER_SAFEGUARDS_MAX_DELETE_PER_RUN"
)

// EnvOverrides reads the safeguard variables through lookup (os.LookupEnv in
// production, a map in tests).
func EnvOverrides(lookup func(string) (string, bool)) (Settings, error) {
	g := SafeguardsSpec{}
	var err error
	if g.MinKeep, err = envInt(lookup, EnvMinKeep); err != nil {
		return Settings{}, err
	}
	if g.MaxDeletePerRun, err = envInt(lookup, EnvMaxDeletePerRun); err != nil {
		return Settings{}, err
	}
	if g.MaxDeletePercent, err = envFloat(lookup, EnvMaxDeletePercent); err != nil {
		return Settings{}, err
	}
	if v, ok := lookup(EnvMinAge); ok {
		if _, err := units.ParseDuration(v); err != nil {
			return Settings{}, fmt.Errorf("%s: %w", EnvMinAge, err)
		}
		g.MinAge = &v
	}
	if g == (SafeguardsSpec{}) {
		return Settings{}, nil
	}
	return Settings{Safeguards: &g}, nil
}

func envInt(lookup func(string) (string, bool), name string) (*int, error) {
	v, ok := lookup(name)
	if !ok {
		return nil, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return nil, fmt.Errorf("%s: want a whole number >= 0, got %q", name, v)
	}
	return &n, nil
}

func envFloat(lookup func(string) (string, bool), name string) (*float64, error) {
	v, ok := lookup(name)
	if !ok {
		return nil, nil
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || f < 0 || f > 100 {
		return nil, fmt.Errorf("%s: want a number between 0 and 100, got %q", name, v)
	}
	return &f, nil
}

// applyConservativeEnv applies each environment value only if it is stricter
// than the resolved one.
func applyConservativeEnv(eff *Effective, env Settings) {
	if env.Safeguards == nil {
		return
	}
	cur, e := eff.Settings.Safeguards, env.Safeguards
	tighten(&cur.MinKeep, e.MinKeep, func(n, c int) bool { return n > c }, eff, "safeguards.minKeep")
	tighten(&cur.MaxDeletePerRun, e.MaxDeletePerRun, func(n, c int) bool { return n < c }, eff, "safeguards.maxDeletePerRun")
	tighten(&cur.MaxDeletePercent, e.MaxDeletePercent, func(n, c float64) bool { return n < c }, eff, "safeguards.maxDeletePercent")
	if e.MinAge != nil && longer(*e.MinAge, *cur.MinAge) {
		cur.MinAge = e.MinAge
		eff.Origins["safeguards.minAge"] = OriginEnv
	}
}

func tighten[T any](cur **T, env *T, stricter func(n, c T) bool, eff *Effective, key string) {
	if env != nil && stricter(*env, **cur) {
		*cur = env
		eff.Origins[key] = OriginEnv
	}
}

func longer(a, b string) bool {
	da, errA := units.ParseDuration(a)
	db, errB := units.ParseDuration(b)
	return errA == nil && errB == nil && da > db
}
