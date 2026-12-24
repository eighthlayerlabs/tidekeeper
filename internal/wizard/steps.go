package wizard

import (
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strings"

	"github.com/eighthlayerlabs/tidekeeper/docs"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/spec"
)

// blankLines collapses runs of blank lines (Markdown MD012).
var blankLines = regexp.MustCompile(`\n{3,}`)

// Disclaimer is shown before anything is generated (R3, ADR 0031).
const Disclaimer = "tidekeeper is provided \"AS IS\", without warranties or conditions of any kind\n" +
	"(Apache License 2.0, sections 7 and 8). Always review a plan before applying it."

// binaryName is the per-provider binary (digitalocean ships as -do).
func binaryName(provider string) string {
	if provider == "digitalocean" {
		return "tidekeeper-do"
	}
	return "tidekeeper-" + provider
}

// guide returns docs/auth/<provider>/<authType>.md from the binary.
func guide(provider, authType string) (string, error) {
	raw, err := fs.ReadFile(docs.Auth, "auth/"+provider+"/"+authType+".md")
	if err != nil {
		return "", fmt.Errorf("no guide for %s/%s", provider, authType)
	}
	return string(raw), nil
}

// Steps renders the setup steps: per registry, what to create and copy
// (the authType's guide, the same file as docs/auth), where each secret
// reference points, and how to verify it.
func Steps(a Answers, configPath string) (string, error) {
	p, ok := spec.Lookup(a.Provider)
	if !ok {
		return "", fmt.Errorf("unknown provider %q", a.Provider)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Setup steps for %s\n\n", configPath)
	b.WriteString("> " + strings.ReplaceAll(Disclaimer, "\n", "\n> ") + "\n\n")
	for _, r := range a.Registries {
		fmt.Fprintf(&b, "## Registry %s (%s, authType %s)\n\n", r.Name, r.Endpoint, r.Auth.Type)
		if len(r.Auth.Secrets) > 0 {
			b.WriteString("Secrets this configuration references (provide them before running):\n\n")
			roles := make([]string, 0, len(r.Auth.Secrets))
			for role := range r.Auth.Secrets {
				roles = append(roles, role)
			}
			sort.Strings(roles)
			for _, role := range roles {
				fmt.Fprintf(&b, "- `%s`: %s\n", role, describeRef(r.Auth.Secrets[role]))
			}
			b.WriteString("\n")
		}
		for _, n := range notes(p.Name, r) {
			fmt.Fprintf(&b, "- Note: %s\n", n)
		}
		g, err := guide(p.Name, r.Auth.Type)
		if err != nil {
			return "", err
		}
		b.WriteString("\n" + demote(g) + "\n")
	}
	fmt.Fprintf(&b, "## Verify\n\n```sh\n%[1]s validate --config %[2]s\n%[1]s preflight --config %[2]s\n%[1]s plan --config %[2]s --output-format table\n```\n",
		binaryName(p.Name), configPath)
	return blankLines.ReplaceAllString(b.String(), "\n\n"), nil
}

func describeRef(where string) string {
	kind, v, _ := strings.Cut(where, ":")
	if kind == "file" {
		return "a file at `" + v + "` (mode 0400 or 0600)"
	}
	return "the environment variable `" + v + "`"
}

func notes(provider string, r Registry) []string {
	var out []string
	if e := extensionFor(provider, ""); e != nil {
		out = append(out, e.Notes(&r)...)
	}
	if e := extensionFor(provider, r.Auth.Type); e != nil {
		out = append(out, e.Notes(&r)...)
	}
	return out
}

// demote shifts a guide's headings two levels down ("#" becomes "###"),
// under the "##" registry heading.
func demote(md string) string {
	lines := strings.Split(md, "\n")
	inCode := false
	for i, l := range lines {
		if strings.HasPrefix(l, "```") {
			inCode = !inCode
		}
		if !inCode && strings.HasPrefix(l, "#") {
			lines[i] = "##" + l
		}
	}
	return strings.Join(lines, "\n")
}
