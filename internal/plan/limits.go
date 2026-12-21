package plan

import (
	"fmt"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/decision"
)

// applyRegistryLimit blocks a registry whose plan exceeds maxDeletePerRun:
// nothing in it is deleted (ADR 0023).
func applyRegistryLimit(limit int, reg *Registry) {
	if n := countDeletes(reg.Repositories); n > limit {
		block(reg, "maxDeletePerRun", fmt.Sprintf("plan deletes %d manifests in this registry (max %d); registry blocked", n, limit))
	}
}

// applyGlobalLimit blocks every registry when the whole file exceeds limits.maxDeletePerRun.
func applyGlobalLimit(f *config.File, p *Plan) {
	limit := config.DefaultGlobalMaxDeletePerRun
	if f.Limits.MaxDeletePerRun != nil {
		limit = *f.Limits.MaxDeletePerRun
	}
	total := 0
	for _, r := range p.Registries {
		total += countDeletes(r.Repositories)
	}
	if total <= limit {
		return
	}
	msg := fmt.Sprintf("plan deletes %d manifests across all registries (limits.maxDeletePerRun %d); every registry blocked", total, limit)
	for i := range p.Registries {
		if p.Registries[i].Status != StatusFailed {
			block(&p.Registries[i], "limits.maxDeletePerRun", msg)
		}
	}
}

func countDeletes(repos []Repository) int {
	n := 0
	for _, r := range repos {
		for _, it := range r.Items {
			if it.Decision == core.DecisionDelete {
				n++
			}
		}
	}
	return n
}

// block turns every deletion of the registry into skipped-safeguard.
func block(reg *Registry, ref, msg string) {
	reason := core.Reason{Kind: "safeguard", Ref: ref, Message: msg}
	reg.Status, reg.Reason = StatusBlocked, &reason
	for i := range reg.Repositories {
		repo := &reg.Repositories[i]
		for j := range repo.Items {
			if repo.Items[j].Decision == core.DecisionDelete {
				repo.Items[j].Decision, repo.Items[j].Reason = core.DecisionSkippedSafeguard, reason
			}
		}
		repo.Summary = recount(repo.Items)
	}
	reg.Summary = registrySummary(reg.Repositories)
}

func recount(items []decision.Item) decision.Summary {
	s := decision.Summary{Total: len(items), ByDecision: map[core.Decision]int{}, ReclaimIsBound: true}
	for _, it := range items {
		s.ByDecision[it.Decision]++
		if it.Decision == core.DecisionDelete {
			s.ReclaimBytes += it.SizeBytes
		}
	}
	return s
}

func registrySummary(repos []Repository) decision.Summary {
	s := decision.Summary{ByDecision: map[core.Decision]int{}, ReclaimIsBound: true}
	for _, r := range repos {
		s.Total += r.Summary.Total
		s.ReclaimBytes += r.Summary.ReclaimBytes
		for d, n := range r.Summary.ByDecision {
			s.ByDecision[d] += n
		}
	}
	return s
}

func totals(regs []Registry) GlobalTotals {
	t := GlobalTotals{Registries: len(regs), ByDecision: map[core.Decision]int{}}
	for _, r := range regs {
		switch r.Status {
		case StatusFailed:
			t.Failed++
		case StatusBlocked:
			t.Blocked++
		}
		t.ReclaimBytes += r.Summary.ReclaimBytes
		for d, n := range r.Summary.ByDecision {
			t.ByDecision[d] += n
		}
	}
	return t
}
