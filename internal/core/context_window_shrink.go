package core

import (
	"math"
	"sort"
	"strings"
)

// Claude effective context-window shrink detection (#911): when a session's occupied tokens
// divided by its reported used_percentage implies an effective window well below the reported
// context_window_size (for example Claude Code's ~400k auto-compact window on a 1M model),
// Koinon records the shrink per (family, model), surfaces it in status, context show, doctor
// and the dashboard, and clears it automatically if a later observation recovers.

const (
	windowShrinkMinUsedPercent = 5.0  // floor to avoid rounding noise at tiny token counts
	windowShrinkRatio          = 0.80 // effective < 80% of reported limit_tokens
)

// WindowShrink is a detected gap between a session's reported context window and its
// effective window implied by occupied_tokens / used_percent (#911).
type WindowShrink struct {
	Family             string  `json:"family"`
	Model              string  `json:"model,omitempty"`
	ReportedTokens     int64   `json:"reported_tokens"`
	EffectiveTokens    int64   `json:"effective_tokens"`
	UsedPercent        float64 `json:"used_percent"`
	OccupiedTokens     int64   `json:"occupied_tokens"`
	CLIVersion         string  `json:"cli_version,omitempty"`
	ChangedAfterUpdate bool    `json:"changed_after_update,omitempty"`
	ObservedAt         int64   `json:"observed_at"`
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

type windowShrinkTracker struct {
	byKey           map[string]WindowShrink
	lastEffective   map[string]int64
	lastCLIVersion  string
	versionObserved bool
}

func shrinkKey(family, model string) string {
	return family + "\x00" + model
}

// SetClaudeCLIVersion records the installed Claude Code CLI version so subsequent shrink
// observations can flag a post-update effective-window change (#911).
func (s *Store) SetClaudeCLIVersion(version string) {
	version = strings.TrimSpace(version)
	if version == "" {
		return
	}
	s.observed.mu.Lock()
	defer s.observed.mu.Unlock()
	if s.shrinks.versionObserved && s.shrinks.lastCLIVersion != "" && s.shrinks.lastCLIVersion != version {
		for k, w := range s.shrinks.byKey {
			if w.Family == "claude" {
				w.CLIVersion = version
				w.ChangedAfterUpdate = true
				s.shrinks.byKey[k] = w
			}
		}
	}
	s.shrinks.lastCLIVersion = version
	s.shrinks.versionObserved = true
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
	if s.shrinks.lastEffective == nil {
		s.shrinks.lastEffective = map[string]int64{}
	}
	sk := shrinkKey(k.Family, model)
	prevEffective := s.shrinks.lastEffective[sk]
	s.shrinks.lastEffective[sk] = effective
	if !shrunk {
		delete(s.shrinks.byKey, sk)
		return
	}
	prev, had := s.shrinks.byKey[sk]
	changedAfterUpdate := (had && prev.ChangedAfterUpdate) ||
		(prevEffective > 0 && float64(effective) < float64(prevEffective)*windowShrinkRatio)
	s.shrinks.byKey[sk] = WindowShrink{
		Family:             k.Family,
		Model:              model,
		ReportedTokens:     *ctxVal.LimitTokens,
		EffectiveTokens:    effective,
		UsedPercent:        *ctxVal.UsedPercent,
		OccupiedTokens:     occupied,
		CLIVersion:         s.shrinks.lastCLIVersion,
		ChangedAfterUpdate: changedAfterUpdate,
		ObservedAt:         now,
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
