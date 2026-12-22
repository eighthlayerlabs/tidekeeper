package output

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/eighthlayerlabs/tidekeeper/internal/explain"
	"github.com/eighthlayerlabs/tidekeeper/internal/validate"
)

// RenderValidation writes a validation report as JSON (default) or a table.
func RenderValidation(w io.Writer, r validate.Report, o Options) error {
	if o.Format == FormatTable {
		return validationTable(w, r, o.Verbose)
	}
	return writeJSON(w, r, o.Pretty)
}

// validationTable lists every phase, and its warn/fail checks (all checks when verbose).
func validationTable(w io.Writer, r validate.Report, verbose bool) error {
	var b strings.Builder
	fmt.Fprintf(&b, "validate %s: %s (exit %d)\n", r.Config, r.Status, r.ExitCode)
	for _, p := range r.Phases {
		fmt.Fprintf(&b, "\nphase %d %s  %s\n", p.Number, p.Name, p.Status)
		for _, c := range p.Checks {
			if verbose || c.Status != validate.StatusOK {
				fmt.Fprintf(&b, "  %s\t%s\t%s\n", c.Status, orRoot(c.Path), c.Message)
			}
		}
	}
	return flushTab(w, b.String())
}

// RenderExplain writes an explanation as JSON (default) or a table.
func RenderExplain(w io.Writer, e explain.Explanation, o Options) error {
	if o.Format == FormatTable {
		return explainTable(w, e)
	}
	return writeJSON(w, e, o.Pretty)
}

func explainTable(w io.Writer, e explain.Explanation) error {
	var b strings.Builder
	fmt.Fprintf(&b, "explain %s (provider %s)\n", e.Config, e.Provider)
	for _, r := range e.Registries {
		fmt.Fprintf(&b, "\nregistry %s (%s)\n", r.Name, r.Endpoint)
		for _, sc := range r.Scopes {
			writeScope(&b, sc)
		}
		if d := r.Decision; d != nil {
			fmt.Fprintf(&b, "\n  decision for %s in %s:\n", d.Item.Digest, d.Repository)
			for _, s := range d.Steps {
				fmt.Fprintf(&b, "    - %s\n", s)
			}
		}
	}
	return flushTab(w, b.String())
}

func writeScope(b *strings.Builder, sc explain.Scope) {
	fmt.Fprintf(b, "\n  scope %s\n", sc.Scope)
	if sc.Error != "" {
		fmt.Fprintf(b, "    error: %s\n", sc.Error)
	}
	keys := make([]string, 0, len(sc.Effective))
	for k := range sc.Effective {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := sc.Effective[k]
		if k == "rules" {
			continue
		}
		fmt.Fprintf(b, "    %s\t%v\t(%s)\n", k, v.Value, v.Origin)
	}
	for _, r := range sc.Rules {
		fmt.Fprintf(b, "    rule %s\t%s\n", r.ID, r.Rule)
	}
}

func orRoot(p string) string {
	if p == "" {
		return "-"
	}
	return p
}

func flushTab(w io.Writer, s string) error {
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	if _, err := io.WriteString(tw, s); err != nil {
		return err
	}
	return tw.Flush()
}
