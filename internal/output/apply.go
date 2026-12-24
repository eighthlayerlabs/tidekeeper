package output

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/eighthlayerlabs/tidekeeper/internal/apply"
	"github.com/eighthlayerlabs/tidekeeper/internal/core"
)

// RenderApply writes an apply report: JSON (default), or a summary with one
// section per registry and every non-trivial action (every action with
// Verbose), as aligned text (table) or Markdown (for a pull request or an
// issue).
func RenderApply(w io.Writer, r apply.Report, o Options) error {
	switch o.Format {
	case "", FormatJSON:
		return writeJSON(w, r, o.Pretty)
	case FormatTable:
		return applySummary(w, r, o.Verbose)
	case FormatMarkdown:
		return applyMarkdown(w, r, o.Verbose)
	default:
		return fmt.Errorf("unknown output format %q (json, table, markdown)", o.Format)
	}
}

func applySummary(w io.Writer, r apply.Report, verbose bool) error {
	var b strings.Builder
	fmt.Fprintf(&b, "apply  plan %s", shortDigest(core.Digest(r.PlanHash)))
	if r.ReviewedPlanHash != "" {
		fmt.Fprintf(&b, "  reviewed plan %s", shortDigest(core.Digest(r.ReviewedPlanHash)))
	}
	if r.Interrupted {
		b.WriteString("  INTERRUPTED")
	}
	b.WriteString("\n")
	for _, reg := range r.Registries {
		fmt.Fprintf(&b, "\n%s: %s%s\n", reg.Name, reg.Status, outcomeCounts(reg.Counts))
		if reg.Message != "" {
			fmt.Fprintf(&b, "  %s\n", reg.Message)
		}
		for _, res := range reg.Results {
			if !verbose && (res.Outcome == apply.OutcomeDeleted || res.Outcome == apply.OutcomeUntag) {
				continue
			}
			fmt.Fprintf(&b, "  %-20s %-7s %-12s %-20s %-20s %s\n", res.Outcome, res.Kind, res.Repository, tagsOf(res), shortDigest(res.Digest), res.Message)
		}
	}
	b.WriteString("\n" + strings.Replace(r.Disclaimer, ". ", ".\n", 1) + "\n")
	_, err := io.WriteString(w, b.String())
	return err
}

func applyMarkdown(w io.Writer, r apply.Report, verbose bool) error {
	var b strings.Builder
	fmt.Fprintf(&b, "# tidekeeper apply\n\n- Plan: `%s`\n", r.PlanHash)
	if r.ReviewedPlanHash != "" {
		fmt.Fprintf(&b, "- Reviewed plan: `%s`\n", r.ReviewedPlanHash)
	}
	if r.Interrupted {
		b.WriteString("- **Interrupted**: actions not started are `not-run`\n")
	}
	for _, reg := range r.Registries {
		fmt.Fprintf(&b, "\n## Registry `%s`\n\n- Status: **%s**%s\n", reg.Name, reg.Status, outcomeCounts(reg.Counts))
		if reg.Message != "" {
			fmt.Fprintf(&b, "- %s\n", escapeCell(reg.Message))
		}
		var rows strings.Builder
		for _, res := range reg.Results {
			if !verbose && (res.Outcome == apply.OutcomeDeleted || res.Outcome == apply.OutcomeUntag) {
				continue
			}
			fmt.Fprintf(&rows, "| %s | %s | `%s` | %s | `%s` | %s |\n", res.Outcome, res.Kind, res.Repository,
				escapeCell(tagsOf(res)), shortDigest(res.Digest), escapeCell(res.Message))
		}
		if rows.Len() > 0 {
			b.WriteString("\n| Outcome | Kind | Repository | Tags | Digest | Message |\n|---|---|---|---|---|---|\n" + rows.String())
		}
	}
	b.WriteString("\n> " + r.Disclaimer + "\n")
	_, err := io.WriteString(w, b.String())
	return err
}

// tagsOf names an action by its tags (what people recognise).
func tagsOf(r apply.Result) string {
	if len(r.Tags) == 0 {
		return "<untagged>"
	}
	return strings.Join(r.Tags, ",")
}

func outcomeCounts(c map[apply.Outcome]int) string {
	if len(c) == 0 {
		return ""
	}
	keys := make([]string, 0, len(c))
	for k, n := range c {
		keys = append(keys, fmt.Sprintf("%s=%d", k, n))
	}
	slices.Sort(keys)
	return " (" + strings.Join(keys, " ") + ")"
}
