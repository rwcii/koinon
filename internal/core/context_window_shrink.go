package core

import (
	"math"
	"regexp"
	"sort"
)

// Claude effective context-window shrink detection (#911): when a session's occupied tokens
// divided by its reported used_percentage implies an effective window well below the reported
// context_window_size (for example Claude Code's ~400k auto-compact window on a 1M model),
// Koinon records the shrink per (family, model), surfaces it in status, context show, doctor
// and the dashboard, and clears it automatically if a later observation recovers.
//
// ChangedAfterUpdate is set only when fresh before/after observations for the same
// (family, model) carry distinct production CLI versions (from claude_statusline's "version"
// field) and the effective window dropped materially after that version change.

const (
	windowShrinkMinUsedPercent = 5.0  // floor to avoid rounding noise at tiny token counts
	windowShrinkRatio          = 0.80 // effective < 80% of reported limit_tokens
)

var cliVersionPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$`)

// WindowShrink is a detected gap between a session's reported context window and its
// effective window implied by occupied_tokens / used_percent (#911).
type WindowShrink struct {
	Family                  string  `json:"family"`
	Model                   string  `json:"model,omitempty"`
	ReportedTokens          int64   `json:"reported_tokens"`
	EffectiveTokens         int64   `json:"effective_tokens"`
	UsedPercent             float64 `json:"used_percent"`
	OccupiedTokens          int64   `json:"occupied_tokens"`
	CLIVersion              string  `json:"cli_version,omitempty"`
	PreviousCLIVersion      string  `json:"previous_cli_version,omitempty"`
	PreviousEffectiveTokens int64   `json:"previous_effective_tokens,omitempty"`
	ChangedAfterUpdate      bool    `json:"changed_after_update,omitempty"`
	ObservedAt              int64   `json:"observed_at"`
}

// EstimateEffectiveWindow computes round(100 * occupiedTokens / usedPercent) and reports
// whether it is materially below reportedLimitTokens (< 80%, with usedPercent >= 5%).
func EstimateEffectiveWindow(reportedLimitTokens, occupiedTokens int64, usedPercent float64) (int64, bool) {
	if reportedLimitTokens <= 0 || occupiedTokens <= 0 ||
		math.IsNaN(usedPercent) || math.IsInf(usedPercent, 0) ||
		usedPercent < windowShrinkMinUsedPercent || usedPercent > 100 {
		return 0, false
	}
	est := math.Round(100.0 * float64(occupiedTokens) / usedPercent)
	if est <= 0 || est > float64(1<<53-1) {
		return 0, false
	}
	effective := int64(est)
	shrunk := float64(effective) < float64(reportedLimitTokens)*windowShrinkRatio
	return effective, shrunk
}

type windowBaseline struct {
	CLIVersion      string
	EffectiveTokens int64
	ReportedTokens  int64
	Shrunk          bool
	ObservedAt      int64
}

type windowShrinkTracker struct {
	byKey    map[string]WindowShrink
	baseline map[string]windowBaseline
}

func shrinkKey(family, model string) string {
	return family + "\x00" + model
}

// recordWindowObservationLocked updates the shrink tracker for one fresh context observation.
// Caller must hold s.observed.mu.
func (s *Store) recordWindowObservationLocked(k Key, ctxVal ObservedValue, model string, now int64) {
	if k.Family != "claude" {
		return
	}
	if ctxVal.LimitTokens == nil || ctxVal.UsedPercent == nil {
		return
	}
	var occupied int64
	switch {
	case ctxVal.OccupiedTokens != nil && *ctxVal.OccupiedTokens > 0:
		occupied = *ctxVal.OccupiedTokens
	case ctxVal.UsedTokens != nil && *ctxVal.UsedTokens > 0:
		occupied = *ctxVal.UsedTokens
	default:
		return
	}
	effective, shrunk := EstimateEffectiveWindow(*ctxVal.LimitTokens, occupied, *ctxVal.UsedPercent)
	if effective == 0 {
		return
	}
	if s.shrinks.byKey == nil {
		s.shrinks.byKey = map[string]WindowShrink{}
	}
	if s.shrinks.baseline == nil {
		s.shrinks.baseline = map[string]windowBaseline{}
	}
	sk := shrinkKey(k.Family, model)
	prevBase, hasBase := s.shrinks.baseline[sk]
	cliVer := ctxVal.CLIVersion

	if !shrunk {
		delete(s.shrinks.byKey, sk)
		s.shrinks.baseline[sk] = windowBaseline{
			CLIVersion:      cliVer,
			EffectiveTokens: effective,
			ReportedTokens:  *ctxVal.LimitTokens,
			Shrunk:          false,
			ObservedAt:      now,
		}
		return
	}

	prevShrink, hadShrink := s.shrinks.byKey[sk]
	changedAfterUpdate := false
	prevCLIVersion := ""
	prevEffective := int64(0)

	switch {
	case hasBase && prevBase.CLIVersion != "" && cliVer != "" && cliVer != prevBase.CLIVersion &&
		(!prevBase.Shrunk || float64(effective) < float64(prevBase.EffectiveTokens)*windowShrinkRatio):
		// Real fresh post-update comparison: distinct production CLI versions and a drop
		// relative to the pre-update baseline.
		changedAfterUpdate = true
		prevCLIVersion = prevBase.CLIVersion
		prevEffective = prevBase.EffectiveTokens
	case hadShrink && prevShrink.ChangedAfterUpdate && cliVer != "" && cliVer == prevShrink.CLIVersion:
		// Subsequent tick on the same updated version keeps the post-update evidence until
		// recovery or another version arrives.
		changedAfterUpdate = true
		prevCLIVersion = prevShrink.PreviousCLIVersion
		prevEffective = prevShrink.PreviousEffectiveTokens
	default:
		// Same version or no version evidence: update baseline without claiming an update.
		s.shrinks.baseline[sk] = windowBaseline{
			CLIVersion:      cliVer,
			EffectiveTokens: effective,
			ReportedTokens:  *ctxVal.LimitTokens,
			Shrunk:          true,
			ObservedAt:      now,
		}
	}

	s.shrinks.byKey[sk] = WindowShrink{
		Family:                  k.Family,
		Model:                   model,
		ReportedTokens:          *ctxVal.LimitTokens,
		EffectiveTokens:         effective,
		UsedPercent:             *ctxVal.UsedPercent,
		OccupiedTokens:          occupied,
		CLIVersion:              cliVer,
		PreviousCLIVersion:      prevCLIVersion,
		PreviousEffectiveTokens: prevEffective,
		ChangedAfterUpdate:      changedAfterUpdate,
		ObservedAt:              now,
	}
}

// WindowShrinks returns all currently active effective-window shrink detections in sorted order.
func (s *Store) WindowShrinks() []WindowShrink {
	s.observed.mu.Lock()
	defer s.observed.mu.Unlock()
	if len(s.shrinks.byKey) == 0 {
		return nil
	}
	result := make([]WindowShrink, 0, len(s.shrinks.byKey))
	for _, w := range s.shrinks.byKey {
		result = append(result, w)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Family != result[j].Family {
			return result[i].Family < result[j].Family
		}
		return result[i].Model < result[j].Model
	})
	return result
}
