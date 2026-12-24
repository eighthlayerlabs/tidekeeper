package output

import (
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/decision"
	"github.com/eighthlayerlabs/tidekeeper/internal/plan"
)

// row is one rendered item.
type row struct {
	repo, digest, tags, decision, reason string
}

// rows lists the items to show: changes only unless verbose.
func rows(r plan.Registry, verbose bool) []row {
	var out []row
	for _, repo := range r.Repositories {
		for _, it := range repo.Items {
			if verbose || it.Decision != core.DecisionKeep {
				out = append(out, row{repo.Name, shortDigest(it.Digest), tagList(it), string(it.Decision), reasonText(it)})
			}
		}
	}
	return out
}

func shortDigest(d core.Digest) string {
	s := string(d)
	if i := strings.IndexByte(s, ':'); i >= 0 && len(s) > i+13 {
		return s[:i+13]
	}
	return s
}

func tagList(it decision.Item) string {
	if len(it.Tags) == 0 {
		return "<untagged>"
	}
	if it.Decision == core.DecisionUntag {
		return strings.Join(it.Tags, ",") + " (remove: " + strings.Join(it.UntagTags, ",") + ")"
	}
	return strings.Join(it.Tags, ",")
}

func reasonText(it decision.Item) string {
	s := it.Reason.Kind + ":" + it.Reason.Ref
	if len(it.Usage) > 0 {
		u := it.Usage[0]
		s += fmt.Sprintf(" (%s/%s/%s %s)", u.Cluster, u.Namespace, strings.ToLower(u.Kind), u.Name)
	}
	if it.Reason.Message != "" {
		s += " — " + longDigest.ReplaceAllStringFunc(it.Reason.Message, func(d string) string { return shortDigest(core.Digest(d)) })
	}
	return s
}

// longDigest matches full digests inside messages; tables abbreviate them
// like the DIGEST column (JSON keeps them whole).
var longDigest = regexp.MustCompile(`sha256:[0-9a-f]{64}`)

// counts renders decision counts in a stable order.
func counts(m map[core.Decision]int) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, string(k))
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%d", k, m[core.Decision(k)]))
	}
	return strings.Join(parts, " ")
}

// renderTable builds the table in memory, then aligns it with tabwriter, so
// the only write errors to handle are the final Write and Flush.
func renderTable(w io.Writer, p plan.Plan, verbose bool) error {
	var b strings.Builder
	fmt.Fprintf(&b, "plan %s  provider=%s  referenceTime=%s\n", p.PlanHash, p.Provider, p.ReferenceTime.Format("2006-01-02T15:04:05Z07:00"))
	for _, r := range p.Registries {
		fmt.Fprintf(&b, "\nregistry %s (%s)  status=%s  apply=%v  %s\n", r.Name, r.Endpoint, r.Status, r.Apply.Authorized, counts(r.Summary.ByDecision))
		if r.Reason != nil {
			fmt.Fprintf(&b, "  %s: %s\n", r.Reason.Ref, r.Reason.Message)
		}
		for _, bl := range r.Apply.BlockedBy {
			fmt.Fprintf(&b, "  apply blocked: %s\n", bl)
		}
		for _, wn := range r.Warnings {
			fmt.Fprintf(&b, "  warning %s: %s\n", wn.Code, wn.Message)
		}
		b.WriteString("  REPOSITORY\tDIGEST\tTAGS\tDECISION\tREASON\n")
		for _, x := range rows(r, verbose) {
			fmt.Fprintf(&b, "  %s\t%s\t%s\t%s\t%s\n", x.repo, x.digest, x.tags, x.decision, x.reason)
		}
	}
	fmt.Fprintf(&b, "\ntotal: %s  reclaim<=%d bytes\n", counts(p.Summary.ByDecision), p.Summary.ReclaimBytes)
	for _, wn := range p.Warnings {
		fmt.Fprintf(&b, "warning %s: %s\n", wn.Code, wn.Message)
	}
	return flushTab(w, b.String())
}

func renderMarkdown(w io.Writer, p plan.Plan, verbose bool) error {
	var b strings.Builder
	fmt.Fprintf(&b, "# tidekeeper plan\n\n- Plan: `%s`\n- Provider: `%s`\n- Reference time: `%s`\n- Totals: %s\n",
		p.PlanHash, p.Provider, p.ReferenceTime.Format("2006-01-02T15:04:05Z07:00"), counts(p.Summary.ByDecision))
	for _, r := range p.Registries {
		fmt.Fprintf(&b, "\n## Registry `%s`\n\n- Endpoint: `%s`\n- Status: **%s**\n- Apply authorized: %v\n", r.Name, r.Endpoint, r.Status, r.Apply.Authorized)
		if r.Reason != nil {
			fmt.Fprintf(&b, "- %s: %s\n", r.Reason.Ref, escapeCell(r.Reason.Message))
		}
		for _, k := range r.Apply.MissingKeys {
			fmt.Fprintf(&b, "  - missing key: %s\n", k)
		}
		for _, bl := range r.Apply.BlockedBy {
			fmt.Fprintf(&b, "  - blocked by: %s\n", escapeCell(bl))
		}
		for _, wn := range r.Warnings {
			fmt.Fprintf(&b, "- Warning `%s`: %s\n", wn.Code, escapeCell(wn.Message))
		}
		b.WriteString("\n| Repository | Digest | Tags | Decision | Reason |\n|---|---|---|---|---|\n")
		for _, x := range rows(r, verbose) {
			fmt.Fprintf(&b, "| `%s` | `%s` | %s | %s | %s |\n", x.repo, x.digest, escapeCell(x.tags), x.decision, escapeCell(x.reason))
		}
	}
	if len(p.Warnings) > 0 {
		b.WriteString("\n## Warnings\n\n")
		for _, wn := range p.Warnings {
			fmt.Fprintf(&b, "- `%s`: %s\n", wn.Code, wn.Message)
		}
	}
	fmt.Fprintf(&b, "\n> %s\n", p.Disclaimer)
	_, err := io.WriteString(w, b.String())
	return err
}

var cellEscaper = strings.NewReplacer("|", `\|`, "<", "&lt;", ">", "&gt;")

// escapeCell makes text safe inside a Markdown table cell: pipes would split
// the cell and angle brackets would be read as HTML (hiding "<untagged>").
func escapeCell(s string) string { return cellEscaper.Replace(s) }
