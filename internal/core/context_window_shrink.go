package core

import (
	"context"
	"math"
	"regexp"
	"sort"
)

// Claude effective context-window shrink detection (#911): when a session's occupied tokens
// divided by its reported used_percentage implies an effective window well below the reported
// context_window_size (for example Claude Code's ~400k auto-compact window on a 1M model),
// Koinon tracks the baseline and shrink per (session, model), expires stale or retired
// session evidence, and aggregates active fresh warnings by (family, model) for status,
// context show, doctor and the dashboard.
//
// ChangedAfterUpdate is set only when fresh before/after observations for the SAME session
// and model carry distinct production CLI versions (from claude_statusline's "version" field)
// and the effective window dropped materially after that version change.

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

type sessionShrinkKey struct {
	k     Key
	model string
}

type windowBaseline struct {
	CLIVersion      string
	EffectiveTokens int64
	ReportedTokens  int64
	Shrunk          bool
	ObservedAt      int64
}

type windowShrinkTracker struct {
	bySession map[sessionShrinkKey]WindowShrink
	baseline  map[sessionShrinkKey]windowBaseline
}

// pruneShrinksLocked drops shrink and baseline state for sessions that are no longer active.
// Caller must hold s.observed.mu.
func (s *Store) pruneShrinksLocked(active map[Key]bool) {
	for sk := range s.shrinks.bySession {
		if !active[sk.k] {
			delete(s.shrinks.bySession, sk)
		}
	}
	for sk := range s.shrinks.baseline {
		if !active[sk.k] {
			delete(s.shrinks.baseline, sk)
		}
	}
}

// forgetOtherModelShrinksLocked drops shrink state for this session's other models.
// Caller must hold s.observed.mu. It does not record a context value under model.
func (s *Store) forgetOtherModelShrinksLocked(k Key, model string) {
	if model == "" {
		return
	}
	for old := range s.shrinks.bySession {
		if old.k == k && old.model != model {
			delete(s.shrinks.bySession, old)
		}
	}
	for old := range s.shrinks.baseline {
		if old.k == k && old.model != model {
			delete(s.shrinks.baseline, old)
		}
	}
}

// recordWindowObservationLocked updates the per-session shrink tracker for one fresh context
// observation. Caller must hold s.observed.mu.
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
	if s.shrinks.bySession == nil {
		s.shrinks.bySession = map[sessionShrinkKey]WindowShrink{}
	}
	if s.shrinks.baseline == nil {
		s.shrinks.baseline = map[sessionShrinkKey]windowBaseline{}
	}
	sk := sessionShrinkKey{k: k, model: model}
	// One session runs one model. A switch drops the previous model's warning
	// instead of leaving it until the freshness window ends.
	s.forgetOtherModelShrinksLocked(k, model)
	prevBase, hasBase := s.shrinks.baseline[sk]
	cliVer := ctxVal.CLIVersion

	if !shrunk {
		// Clearing applies only to this session; other sessions' active warnings remain intact.
		delete(s.shrinks.bySession, sk)
		s.shrinks.baseline[sk] = windowBaseline{
			CLIVersion:      cliVer,
			EffectiveTokens: effective,
			ReportedTokens:  *ctxVal.LimitTokens,
			Shrunk:          false,
			ObservedAt:      now,
		}
		return
	}

	prevShrink, hadShrink := s.shrinks.bySession[sk]
	changedAfterUpdate := false
	prevCLIVersion := ""
	prevEffective := int64(0)

	switch {
	case hasBase && prevBase.CLIVersion != "" && cliVer != "" && cliVer != prevBase.CLIVersion &&
		(!prevBase.Shrunk || float64(effective) < float64(prevBase.EffectiveTokens)*windowShrinkRatio):
		// Real fresh post-update comparison for this session: distinct production CLI versions
		// and a drop relative to this session's own pre-update baseline.
		changedAfterUpdate = true
		prevCLIVersion = prevBase.CLIVersion
		prevEffective = prevBase.EffectiveTokens
	case hadShrink && prevShrink.ChangedAfterUpdate && cliVer != "" && cliVer == prevShrink.CLIVersion:
		// Subsequent tick on the same session and updated version keeps the post-update
		// evidence until recovery or another version arrives.
		changedAfterUpdate = true
		prevCLIVersion = prevShrink.PreviousCLIVersion
		prevEffective = prevShrink.PreviousEffectiveTokens
	default:
		// No prior baseline for this session, same version, or no version evidence:
		// record baseline without claiming an update.
		s.shrinks.baseline[sk] = windowBaseline{
			CLIVersion:      cliVer,
			EffectiveTokens: effective,
			ReportedTokens:  *ctxVal.LimitTokens,
			Shrunk:          true,
			ObservedAt:      now,
		}
	}

	s.shrinks.bySession[sk] = WindowShrink{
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

// WindowShrinks aggregates fresh, active per-session effective-window shrink warnings by
// (family, model) in sorted order. Stale observations (older than observationFreshness["context"])
// and retired or expired sessions are excluded without deleting shared entries based on a
// point-in-time membership snapshot.
func (s *Store) WindowShrinks() []WindowShrink {
	s.observed.mu.Lock()
	empty := len(s.shrinks.bySession) == 0
	s.observed.mu.Unlock()
	if empty {
		return nil
	}
	var active map[Key]bool
	if s.db != nil {
		if keys, err := s.activeKeys(context.Background()); err == nil {
			active = keys
		}
	}
	return s.windowShrinksForActive(active)
}

func (s *Store) windowShrinksForActive(active map[Key]bool) []WindowShrink {
	now := s.now().UnixMilli()
	maxAge := observationFreshness["context"].Milliseconds()
	s.observed.mu.Lock()
	defer s.observed.mu.Unlock()
	if len(s.shrinks.bySession) == 0 {
		return nil
	}
	type aggKey struct {
		family string
		model  string
	}
	agg := map[aggKey]WindowShrink{}
	for sk, w := range s.shrinks.bySession {
		if now-w.ObservedAt > maxAge {
			delete(s.shrinks.bySession, sk)
			continue
		}
		// Ensure the session still has live observations (not forgotten).
		if _, live := s.observed.byKey[sk.k]; !live {
			delete(s.shrinks.bySession, sk)
			continue
		}
		// Filter this read by the membership snapshot without mutating shared state, so a
		// session that joins and reports concurrently with this read is never pruned.
		if active != nil && !active[sk.k] {
			continue
		}
		ak := aggKey{family: w.Family, model: w.Model}
		cur, exists := agg[ak]
		if !exists ||
			(w.ChangedAfterUpdate && !cur.ChangedAfterUpdate) ||
			(w.ChangedAfterUpdate == cur.ChangedAfterUpdate && w.ObservedAt > cur.ObservedAt) {
			agg[ak] = w
		}
	}
	if len(agg) == 0 {
		return nil
	}
	result := make([]WindowShrink, 0, len(agg))
	for _, w := range agg {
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
