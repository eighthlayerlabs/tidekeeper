package output

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/eighthlayerlabs/tidekeeper/internal/apply"
)

// RenderApply writes an apply report: JSON (default), or a short table or
// Markdown summary with one line per registry and every non-trivial action.
func RenderApply(w io.Writer, r apply.Report, o Options) error {
	switch o.Format {
	case "", FormatJSON:
		return writeJSON(w, r, o.Pretty)
	case FormatTable, FormatMarkdown:
		return applySummary(w, r, o.Verbose)
	default:
		return fmt.Errorf("unknown output format %q (json, table, markdown)", o.Format)
	}
}

func applySummary(w io.Writer, r apply.Report, verbose bool) error {
	var b strings.Builder
	fmt.Fprintf(&b, "apply  plan %s", r.PlanHash)
	if r.ReviewedPlanHash != "" {
		fmt.Fprintf(&b, "  reviewed %s", r.ReviewedPlanHash)
	}
	if r.Interrupted {
		b.WriteString("  INTERRUPTED")
	}
	b.WriteString("\n")
	for _, reg := range r.Registries {
		fmt.Fprintf(&b, "\n%s: %s %s\n", reg.Name, reg.Status, outcomeCounts(reg.Counts))
		if reg.Message != "" {
			fmt.Fprintf(&b, "  %s\n", reg.Message)
		}
		for _, res := range reg.Results {
			if !verbose && (res.Outcome == apply.OutcomeDeleted || res.Outcome == apply.OutcomeUntag) {
				continue
			}
			fmt.Fprintf(&b, "  %-20s %-7s %s@%s %s\n", res.Outcome, res.Kind, res.Repository, res.Digest, res.Message)
		}
	}
	b.WriteString("\n" + r.Disclaimer + "\n")
	_, err := io.WriteString(w, b.String())
	return err
}

func outcomeCounts(c map[apply.Outcome]int) string {
	keys := make([]string, 0, len(c))
	for k, n := range c {
		keys = append(keys, fmt.Sprintf("%s=%d", k, n))
	}
	slices.Sort(keys)
	return "(" + strings.Join(keys, " ") + ")"
}
