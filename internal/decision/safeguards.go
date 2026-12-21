package decision

import (
	"fmt"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
)

// applySafeguards stops deletions that break a safeguard. It returns a
// non-nil reason when the whole repository is blocked (maxDeletePercent).
func applySafeguards(in Input, ws []*work) *core.Reason {
	g := in.Settings.Safeguards
	applyMinAge(in, g, ws)
	applyProtectLastN(g, ws)
	applyMinKeep(g, ws)
	return applyMaxPercent(g, ws)
}

func skip(w *work, ref, msg string) {
	w.set(core.DecisionSkippedSafeguard, core.Reason{Kind: "safeguard", Ref: ref, Message: msg})
}

// applyMinAge never removes anything created within the grace period, nor
// anything whose creation time is unknown (fail-closed: it may be recent).
func applyMinAge(in Input, g Safeguards, ws []*work) {
	if g.MinAge <= 0 {
		return
	}
	limit := in.Now.Add(-g.MinAge)
	for _, w := range ws {
		switch {
		case !w.removes():
		case w.m.Created.IsZero():
			skip(w, "minAge", "creation time unknown; cannot prove it is older than "+humanDuration(g.MinAge))
		case w.m.Created.After(limit):
			skip(w, "minAge", "younger than "+humanDuration(g.MinAge))
		}
	}
}

// applyProtectLastN keeps the N manifests older than each in-use manifest, so
// a rollback to a recent previous version still finds its image.
func applyProtectLastN(g Safeguards, ws []*work) {
	if g.ProtectLastN <= 0 {
		return
	}
	for i, w := range ws {
		if len(w.item.Usage) == 0 {
			continue
		}
		for j := i + 1; j < len(ws) && j <= i+g.ProtectLastN; j++ {
			if ws[j].removes() {
				skip(ws[j], "protectLastNDigestsPerRepository", "previous version of in-use "+string(w.m.Digest))
			}
		}
	}
}

// applyMinKeep restores the newest deletions until at least MinKeep manifests remain.
func applyMinKeep(g Safeguards, ws []*work) {
	remaining := 0
	for _, w := range ws {
		if w.item.Decision != core.DecisionDelete {
			remaining++
		}
	}
	for _, w := range ws { // newest first
		if remaining >= g.MinKeep {
			return
		}
		if w.item.Decision == core.DecisionDelete {
			skip(w, "minKeep", fmt.Sprintf("keeps at least %d manifests", g.MinKeep))
			remaining++
		}
	}
}

// applyMaxPercent blocks the repository when deletions exceed the allowed
// share; nothing is deleted then (ADR 0023).
func applyMaxPercent(g Safeguards, ws []*work) *core.Reason {
	if len(ws) == 0 || g.MaxDeletePercent >= 100 {
		return nil
	}
	n := 0
	for _, w := range ws {
		if w.item.Decision == core.DecisionDelete {
			n++
		}
	}
	pct := float64(n) * 100 / float64(len(ws))
	if pct <= g.MaxDeletePercent {
		return nil
	}
	msg := fmt.Sprintf("plan deletes %.1f%% of the repository (max %.1f%%); repository blocked", pct, g.MaxDeletePercent)
	for _, w := range ws {
		if w.item.Decision == core.DecisionDelete {
			skip(w, "maxDeletePercent", msg)
		}
	}
	return &core.Reason{Kind: "safeguard", Ref: "maxDeletePercent", Message: msg}
}

// humanDuration prints whole days as "Nd" (the configuration notation).
func humanDuration(d time.Duration) string {
	if d%(24*time.Hour) == 0 {
		return fmt.Sprintf("%dd", d/(24*time.Hour))
	}
	return d.String()
}
