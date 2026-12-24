package wizard

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/eighthlayerlabs/tidekeeper/internal/providers/spec"
	"github.com/eighthlayerlabs/tidekeeper/internal/validate"
)

// errAborted: the input ended before the interview did.
var errAborted = errors.New("input ended before the interview finished")

// prompter asks on out and reads lines from in.
type prompter struct {
	in  *bufio.Scanner
	out io.Writer
}

func (p *prompter) say(format string, args ...any) { _, _ = fmt.Fprintf(p.out, format+"\n", args...) }

// ask prints the prompt with its default and returns the trimmed answer,
// the default when empty, re-asking while check fails.
func (p *prompter) ask(prompt, def string, check func(string) error) (string, error) {
	for {
		if def != "" {
			_, _ = fmt.Fprintf(p.out, "%s [%s]: ", prompt, def)
		} else {
			_, _ = fmt.Fprintf(p.out, "%s: ", prompt)
		}
		if !p.in.Scan() {
			return "", errAborted
		}
		v := strings.TrimSpace(p.in.Text())
		if v == "" {
			v = def
		}
		if check == nil {
			return v, nil
		}
		if err := check(v); err != nil {
			p.say("  %v", err)
			continue
		}
		return v, nil
	}
}

func (p *prompter) yes(prompt string, def bool) (bool, error) {
	d := "y/N"
	if def {
		d = "Y/n"
	}
	v, err := p.ask(prompt+" ("+d+")", "", func(s string) error {
		if s != "" && !slices.Contains([]string{"y", "yes", "n", "no"}, strings.ToLower(s)) {
			return errors.New("answer y or n")
		}
		return nil
	})
	if err != nil || v == "" {
		return def, err
	}
	return strings.HasPrefix(strings.ToLower(v), "y"), nil
}

func (p *prompter) number(prompt string, def int) (int, error) {
	v, err := p.ask(prompt, strconv.Itoa(def), func(s string) error {
		if n, err := strconv.Atoi(s); err != nil || n < 0 {
			return errors.New("a whole number, 0 or more")
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	n, _ := strconv.Atoi(v)
	return n, nil
}

// choose lists options and returns the chosen one (by number or name).
func (p *prompter) choose(prompt string, options, labels []string, def string) (string, error) {
	p.say("%s", prompt)
	for i := range options {
		p.say("  %d) %s", i+1, labels[i])
	}
	v, err := p.ask("Choice", def, func(s string) error {
		if n, err := strconv.Atoi(s); err == nil && n >= 1 && n <= len(options) {
			return nil
		}
		if slices.Contains(options, s) {
			return nil
		}
		return fmt.Errorf("pick 1-%d", len(options))
	})
	if err != nil {
		return "", err
	}
	if n, err := strconv.Atoi(v); err == nil {
		return options[n-1], nil
	}
	return v, nil
}

func list(s string) []string {
	var out []string
	for _, f := range strings.Split(s, ",") {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

// Interview asks every question on out, reading answers from in.
func Interview(in io.Reader, out io.Writer) (Answers, error) {
	p := &prompter{in: bufio.NewScanner(in), out: out}
	p.say("%s\n", Disclaimer)
	var a Answers
	provs := Providers()
	prov, err := p.choose("Which registry provider?", provs, provs, "")
	if err != nil {
		return a, err
	}
	a.Provider = prov
	for {
		r, err := interviewRegistry(p, prov, len(a.Registries)+1)
		if err != nil {
			return a, err
		}
		a.Registries = append(a.Registries, r)
		more, err := p.yes("Add another registry of the same provider?", false)
		if err != nil || !more {
			break
		}
	}
	if err := interviewUsage(p, &a); err != nil {
		return a, err
	}
	return a, interviewSafeguards(p, &a)
}

// askRepositories asks the repositories, required where there is no catalog.
func askRepositories(p *prompter, sp *spec.Provider, info provider) (string, error) {
	required := info.needsRepos || sp.Capabilities.NeedsDiscovery
	prompt := "Repositories to manage, comma-separated (" + info.repoHelp + "); empty for all"
	if required {
		prompt = "Repositories to manage, comma-separated (" + info.repoHelp + "); required: this provider has no catalog"
	}
	return p.ask(prompt, "", func(s string) error {
		names := list(s)
		if required && len(names) == 0 {
			return errors.New("at least one repository")
		}
		for _, x := range names {
			if err := sp.ValidateRepository(x); err != nil {
				return err
			}
		}
		return nil
	})
}

func interviewRegistry(p *prompter, prov string, n int) (Registry, error) {
	sp, _ := spec.Lookup(prov)
	info := infos[prov]
	r := Registry{}
	var err error
	p.say("\nRegistry %d", n)
	if r.Name, err = p.ask("Name (used in logs and --registry)", fmt.Sprintf("registry-%d", n), nonEmpty); err != nil {
		return r, err
	}
	if r.Endpoint, err = p.ask("Endpoint ("+info.endpointHelp+")", info.endpoint, sp.ValidateEndpoint); err != nil {
		return r, err
	}
	v, err := askRepositories(p, sp, info)
	if err != nil {
		return r, err
	}
	r.Repositories = list(v)
	if err := interviewAuth(p, sp, &r); err != nil {
		return r, err
	}
	if err := interviewRetention(p, sp, &r); err != nil {
		return r, err
	}
	if sp.Capabilities.SelfHosted {
		if r.Transport.CAFile, err = p.ask("CA bundle file for a private certificate authority (empty for public TLS)", "", nil); err != nil {
			return r, err
		}
	}
	return r, extra(p, prov, "", &r)
}

// interviewAuth explains the options (preferred first) and asks what the
// chosen authType needs; secrets are only referenced.
func interviewAuth(p *prompter, sp *spec.Provider, r *Registry) error {
	types := sp.AuthTypeNames()
	rank := map[spec.AuthStatus]int{spec.AuthPreferred: 0, spec.AuthSupported: 1, spec.AuthDiscouraged: 2}
	slices.SortStableFunc(types, func(x, y string) int { return rank[sp.AuthTypes[x]] - rank[sp.AuthTypes[y]] })
	labels := make([]string, len(types))
	for i, t := range types {
		labels[i] = fmt.Sprintf("%s (%s)", t, sp.AuthTypes[t])
	}
	t, err := p.choose("\nHow will tidekeeper authenticate? The guide for your choice is written with the configuration.", types, labels, "1")
	if err != nil {
		return err
	}
	r.Auth.Type = t
	if sp.AuthTypes[t] == spec.AuthDiscouraged {
		p.say("  %s is discouraged for %s: it is blocked unless you record why.", t, sp.Name)
		if r.Auth.DiscouragedReason, err = p.ask("Reason to accept it", "", nonEmpty); err != nil {
			return err
		}
	}
	if err := askAuthInputs(p, sp.Name, r); err != nil {
		return err
	}
	return extra(p, sp.Name, t, r)
}

// askAuthInputs asks the parameters, user name and secret references the
// authType needs (validate.AuthNeeds): secrets as env:NAME or file:/path.
func askAuthInputs(p *prompter, prov string, r *Registry) error {
	need := validate.AuthNeeds(prov, r.Auth.Type)
	names := need.Params
	if need.Username {
		names = append(slices.Clone(names), "username")
	}
	for _, name := range names {
		v, err := p.ask("Parameter "+name, "", nonEmpty)
		if err != nil {
			return err
		}
		setParam(r, name, v)
	}
	for _, role := range need.Secrets {
		def := "env:" + envName(r.Name, role)
		v, err := p.ask(fmt.Sprintf("Where tidekeeper reads the %s (env:NAME or file:/path; never the value)", role), def, secretWhere)
		if err != nil {
			return err
		}
		if r.Auth.Secrets == nil {
			r.Auth.Secrets = map[string]string{}
		}
		r.Auth.Secrets[role] = v
	}
	return nil
}

func secretWhere(s string) error {
	kind, v, ok := strings.Cut(s, ":")
	if !ok || v == "" || (kind != "env" && kind != "file") {
		return errors.New("write env:NAME or file:/path")
	}
	return nil
}

// envName suggests REGISTRY_<NAME>_<ROLE>.
func envName(registry, role string) string {
	up := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z':
			return r - 'a' + 'A'
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			return r
		}
		return '_'
	}, registry+"_"+role)
	return "TIDEKEEPER_" + up
}

func extra(p *prompter, prov, authType string, r *Registry) error {
	e := extensionFor(prov, authType)
	if e == nil {
		return nil
	}
	for _, q := range e.Questions() {
		if q.When != nil && !q.When(r) {
			continue
		}
		def := ""
		if q.Default != nil {
			def = q.Default(r)
		}
		v, err := p.ask(q.Prompt, def, q.Check)
		if err != nil {
			return err
		}
		q.Set(r, v)
	}
	return nil
}

func interviewRetention(p *prompter, sp *spec.Provider, r *Registry) error {
	p.say("\nWhat may be deleted? (images in use in your clusters are always kept)")
	var err error
	if r.Delete.OlderThanDays, err = p.number("Delete images older than how many days (0: no age rule)", 30); err != nil {
		return err
	}
	if sp.Capabilities.LastPulled {
		if r.Delete.NotPulledSinceDays, err = p.number("Delete images not pulled for how many days (0: no pull rule)", 0); err != nil {
			return err
		}
	}
	if r.Delete.Untagged, err = p.yes("Delete untagged images", true); err != nil {
		return err
	}
	p.say("\nWhat must be kept regardless?")
	if r.Keep.Newest, err = p.number("Keep the N most recent images of each repository (0: none)", 10); err != nil {
		return err
	}
	v, err := p.ask("Keep these exact tags, comma-separated", "latest", nil)
	if err != nil {
		return err
	}
	r.Keep.Tags = list(v)
	if v, err = p.ask("Keep tags starting with, comma-separated (e.g. release-)", "", nil); err != nil {
		return err
	}
	r.Keep.Prefixes = list(v)
	r.Keep.SemverPerMajor, err = p.number("Keep the N newest semantic versions of each major (0: none)", 0)
	return err
}

func interviewUsage(p *prompter, a *Answers) error {
	p.say("\nUsage: tidekeeper never deletes an image a workload uses.")
	in, err := p.yes("Will tidekeeper run inside the Kubernetes cluster that runs these images", true)
	if err != nil {
		return err
	}
	if in {
		name, err := p.ask("A name for that cluster", "this-cluster", nonEmpty)
		if err != nil {
			return err
		}
		a.Clusters = []Cluster{{Name: name, InCluster: true}}
		return nil
	}
	p.say("  Without a cluster, images in use elsewhere are not protected.")
	a.Unmonitored, err = p.ask("Reason to accept that (recorded in the file)", "", nonEmpty)
	return err
}

func interviewSafeguards(p *prompter, a *Answers) error {
	p.say("\nSafeguards for every run (empty answers keep tidekeeper's defaults).")
	var err error
	if a.Safeguards.MinAge, err = p.ask("Never delete images younger than (e.g. 7d, 48h)", "7d", nil); err != nil {
		return err
	}
	if a.Safeguards.MinKeep, err = p.number("Always keep at least N images per repository", 3); err != nil {
		return err
	}
	pct, err := p.number("Stop if a run would delete more than this percent of a repository", 50)
	a.Safeguards.MaxDeletePercent = float64(pct)
	return err
}
