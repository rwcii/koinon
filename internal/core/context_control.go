package core

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
)

// Context settings outside the dashboard (#391): the command line and agents, through MCP,
// read and change the family mode and threshold, a session's Enable and a session's own
// threshold. Each change uses the dashboard's store path and writes the same audit record,
// which also names its origin: "cli", or "agent PEER" for a calling session.

// PickupBudgetTokens is the orientation budget for pickup in WDR 005, Decision 2.
const PickupBudgetTokens = 20_000

// ContextSessionView is one active session's context-cycle settings and trigger state, as
// koinon context show and context_show report them. It holds no epoch, host or pane.
type ContextSessionView struct {
	Peer                  string   `json:"peer"`
	Family                string   `json:"family"`
	Model                 string   `json:"model,omitempty"`
	Enabled               bool     `json:"enabled"`
	EnableRevision        int64    `json:"enable_revision"`
	Mode                  string   `json:"mode"`
	Threshold             int64    `json:"threshold"`
	LimitTokens           *int64   `json:"limit_tokens,omitempty"`
	UsedTokens            *int64   `json:"used_tokens,omitempty"`
	UsedPercent           *float64 `json:"used_percent,omitempty"`
	OccupiedTokens        *int64   `json:"occupied_tokens,omitempty"`
	EffectiveWindowTokens *int64   `json:"effective_window_tokens,omitempty"`
	WindowShrunk          bool     `json:"window_shrunk,omitempty"`
	ObservationStale      bool     `json:"observation_stale,omitempty"`
	// ThresholdSource is "session", "model", or "family" (#912).
	ThresholdSource string `json:"threshold_source"`
	Available       bool   `json:"available"`
	Unavailable     string `json:"unavailable,omitempty"`
	// UnavailableStep names the action that removes Unavailable, such as the command that
	// installs the pickup skill.
	UnavailableStep string `json:"unavailable_step,omitempty"`
	Eligible        bool   `json:"eligible"`
	Reason          string `json:"reason,omitempty"`
	CycleID         string `json:"cycle_id,omitempty"`
	CycleRevision   int64  `json:"cycle_revision,omitempty"`
	CycleState      string `json:"cycle_state,omitempty"`
	// CycleReason is the newest cycle's reason, such as ready_timeout.status_busy (#417).
	CycleReason string `json:"cycle_reason,omitempty"`
	// Dialog is the native dialog that the session's managed cycle waits on, as the Sessions
	// page shows it. The Sessions page or keys in the session's pane answer it.
	Dialog *CycleDialog `json:"dialog,omitempty"`
}

// contextShowPage bounds one page of koinon context show: each row runs its adapter's Probe.
const contextShowPage = 100

// ContextShow returns the family policies and one page of the active agent sessions' context
// state, by peer name after after. next is the last peer name of a full page whose
// continuation may hold more sessions, or "".
func (s *Store) ContextShow(ctx context.Context, after string) ([]ContextFamilyPolicy, []ContextSessionView, string, error) {
	now := s.now().UnixMilli()
	// Active sessions are selected before the page bound, so retained ended sessions never
	// take their place.
	rows, err := s.db.QueryContext(ctx, `SELECT n.family,n.session_id FROM names n JOIN sessions s ON s.family=n.family AND s.id=n.session_id
		WHERE n.kind='peer' AND n.family!='maintainer' AND `+notParticipantRow+` AND s.retired_at=0 AND s.expires_at>? AND n.name>?
		ORDER BY n.name LIMIT ?`, now, after, contextShowPage)
	if err != nil {
		return nil, nil, "", err
	}
	var keys []Key
	for rows.Next() {
		var k Key
		if err := rows.Scan(&k.Family, &k.ID); err != nil {
			rows.Close()
			return nil, nil, "", err
		}
		keys = append(keys, k)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, "", err
	}
	enables, err := s.contextEnables(ctx)
	if err != nil {
		return nil, nil, "", err
	}
	sessions, next := make([]Session, 0, len(keys)), ""
	for _, k := range keys {
		session, err := scanSession(s.db.QueryRowContext(ctx, sessionQuery+` WHERE s.family=? AND s.id=?`, k.Family, k.ID), now)
		if err != nil {
			return nil, nil, "", err
		}
		if len(keys) == contextShowPage {
			next = session.Name
		}
		if session.State == "active" {
			sessions = append(sessions, session)
		}
	}
	indices := make([]int, len(sessions))
	for i := range indices {
		indices[i] = i
	}
	probeCtx, cancelProbes := context.WithTimeout(ctx, dashboardProbeBudget)
	probe := contextCycleProbe
	probed := dashboardReads(probeCtx, s.dashboardProbeSlots, indices, func(ctx context.Context, i int) (contextRow, bool) {
		session := sessions[i]
		key := Key{session.Family, session.ID}
		return s.contextRowWithCycles(ctx, session, enables[key], now, nil, probe), true
	})
	cancelProbes()
	if err := ctx.Err(); err != nil {
		return nil, nil, "", err
	}
	views := make([]ContextSessionView, 0, len(sessions))
	var waiting []int
	for i, session := range sessions {
		k := Key{session.Family, session.ID}
		row, ok := probed[i]
		if !ok {
			row = s.contextRowWithCycles(ctx, session, enables[k], now, nil, nil)
		}
		evidence := s.contextEvidence(k)
		stale := false
		if evidence.Found {
			freshness := observationFreshness["context"].Milliseconds()
			stale = now-evidence.SourceAt > freshness || now-evidence.ConfirmedAt > freshness
		}
		v := ContextSessionView{Peer: session.Name, Family: session.Family, Model: row.Model, Enabled: row.Enable.Enabled, EnableRevision: row.Enable.Revision,
			Mode: row.Mode, Threshold: row.Threshold, LimitTokens: evidence.LimitTokens, UsedTokens: evidence.UsedTokens, UsedPercent: evidence.UsedPercent,
			OccupiedTokens: evidence.OccupiedTokens, ObservationStale: stale, ThresholdSource: row.ThresholdSource, Available: row.Available, Unavailable: row.Unavailable,
			UnavailableStep: row.UnavailableStep, Eligible: row.Eligible, Reason: row.Reason}
		if v.ThresholdSource == "" {
			v.ThresholdSource = "family"
		}
		if evidence.LimitTokens != nil && evidence.UsedPercent != nil {
			var occ int64
			if evidence.OccupiedTokens != nil && *evidence.OccupiedTokens > 0 {
				occ = *evidence.OccupiedTokens
			} else if evidence.UsedTokens != nil && *evidence.UsedTokens > 0 {
				occ = *evidence.UsedTokens
			}
			if eff, shrunk := EstimateEffectiveWindow(*evidence.LimitTokens, occ, *evidence.UsedPercent); eff > 0 {
				v.EffectiveWindowTokens = &eff
				v.WindowShrunk = shrunk
			}
		}
		if row.Managed != nil {
			v.CycleID, v.CycleRevision, v.CycleState, v.Dialog = row.Managed.ID, row.Managed.Revision, row.Managed.State, row.Dialog
			v.CycleReason = row.Managed.Reason
			if !ok && v.CycleState == cycleWaitingPrompt {
				waiting = append(waiting, i)
			}
		}
		views = append(views, v)
	}
	if len(waiting) > 0 {
		dialogCtx, cancelDialogs := context.WithTimeout(ctx, dashboardDialogBudget)
		defer cancelDialogs()
		dialogs := dashboardReads(dialogCtx, s.dashboardDialogSlots, waiting, func(ctx context.Context, i int) (CycleDialog, bool) {
			dialog, err := s.CycleDialogOf(ctx, views[i].CycleID)
			return dialog, err == nil && dialog.Digest != ""
		})
		for i, dialog := range dialogs {
			views[i].Dialog = &dialog
		}
	}
	return s.ContextPolicy(), views, next, nil
}

// validContextPeer bounds a peer name that a context change names, before it reaches the
// audit record.
func validContextPeer(peer string) bool {
	return len(peer) > 0 && len(peer) <= 256 && !strings.ContainsAny(peer, "\x00\r\n")
}

// callerPeer is a calling session's peer name.
func (s *Store) callerPeer(ctx context.Context, caller Key) (string, error) {
	var name string
	err := s.db.QueryRowContext(ctx, `SELECT name FROM names WHERE kind='peer' AND family=? AND session_id=? AND family!='maintainer'`,
		caller.Family, caller.ID).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrCallerInactive
	}
	return name, err
}

// contextRoutes adds the context settings API (#391). A request without a caller comes from
// the command line; one with a caller comes from that session through MCP, and without a
// peer it names the caller's own session.
func (d *Daemon) contextRoutes(mux *http.ServeMux) {
	// origin resolves the request's origin and the session it names.
	origin := func(ctx context.Context, caller *Key, peer string) (string, string, error) {
		if caller == nil {
			return "cli", peer, nil
		}
		d.store.ToolCall(*caller)
		name, err := d.store.callerPeer(ctx, *caller)
		if err != nil {
			return "", "", err
		}
		if peer == "" {
			peer = name
		}
		return "agent " + name, peer, nil
	}
	// change runs one audited change under its origin, as the dashboard's actions do.
	change := func(w http.ResponseWriter, r *http.Request, action, target, from string, apply func(ctx context.Context) (any, error)) {
		ctx, pending := withAudit(r.Context(), action, target)
		pending.origin = from
		result, err := apply(ctx)
		if err != nil {
			d.store.auditRefusal(ctx, pending, errorCode(err))
			failure(w, err)
			return
		}
		respond(w, 200, map[string]any{"ok": true, "result": result})
	}
	mux.HandleFunc("POST /v1/context/show", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Caller *Key   `json:"caller"`
			After  string `json:"after"`
		}
		if err := decode(w, r, &request); err != nil {
			failure(w, err)
			return
		}
		if _, _, err := origin(r.Context(), request.Caller, ""); err != nil {
			failure(w, err)
			return
		}
		families, sessions, next, err := d.store.ContextShow(r.Context(), request.After)
		if err != nil {
			failure(w, err)
			return
		}
		reply := map[string]any{"ok": true, "families": families, "models": d.store.ContextModelPolicies(), "sessions": sessions}
		if shrinks := d.store.WindowShrinks(); len(shrinks) > 0 {
			reply["window_shrinks"] = shrinks
		}
		if next != "" {
			reply["next_after"] = next
		}
		respond(w, 200, reply)
	})
	mux.HandleFunc("POST /v1/context/set", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Caller    *Key   `json:"caller"`
			Family    string `json:"family"`
			Mode      string `json:"mode"`
			Threshold int64  `json:"threshold"`
		}
		if err := decode(w, r, &request); err != nil {
			failure(w, err)
			return
		}
		from, _, err := origin(r.Context(), request.Caller, "")
		if err != nil {
			failure(w, err)
			return
		}
		target := "context invalid"
		if contextFamily(request.Family) {
			target = "context " + request.Family
		}
		change(w, r, "context-family-settings", target, from, func(ctx context.Context) (any, error) {
			if err := d.store.SetContextPolicy(ctx, request.Family, request.Mode, request.Threshold); err != nil {
				return nil, err
			}
			return d.store.familyContextPolicy(request.Family), nil
		})
	})
	mux.HandleFunc("POST /v1/context/enable", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Caller  *Key   `json:"caller"`
			Peer    string `json:"peer"`
			Enabled *bool  `json:"enabled"`
		}
		if err := decode(w, r, &request); err != nil {
			failure(w, err)
			return
		}
		from, peer, err := origin(r.Context(), request.Caller, request.Peer)
		if err == nil && (request.Enabled == nil || !validContextPeer(peer)) {
			err = ErrInvalid
		}
		if err != nil {
			failure(w, err)
			return
		}
		state := "off"
		if *request.Enabled {
			state = "on"
		}
		change(w, r, "context-enable", "context enable "+peer+" "+state, from, func(ctx context.Context) (any, error) {
			return d.store.SetContextEnableNow(ctx, peer, *request.Enabled)
		})
	})
	mux.HandleFunc("POST /v1/context/threshold", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Caller    *Key   `json:"caller"`
			Peer      string `json:"peer"`
			Threshold *int64 `json:"threshold"`
		}
		if err := decode(w, r, &request); err != nil {
			failure(w, err)
			return
		}
		from, peer, err := origin(r.Context(), request.Caller, request.Peer)
		if err == nil && (request.Threshold == nil || !validContextPeer(peer)) {
			err = ErrInvalid
		}
		if err != nil {
			failure(w, err)
			return
		}
		change(w, r, "context-threshold", "context threshold "+peer+" "+strconv.FormatInt(*request.Threshold, 10), from,
			func(ctx context.Context) (any, error) {
				return d.store.SetContextThreshold(ctx, peer, *request.Threshold)
			})
	})
	mux.HandleFunc("POST /v1/context/model-threshold", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Caller    *Key   `json:"caller"`
			Model     string `json:"model"`
			Threshold *int64 `json:"threshold"`
		}
		if err := decode(w, r, &request); err != nil {
			failure(w, err)
			return
		}
		from, _, err := origin(r.Context(), request.Caller, "")
		if err == nil && (request.Threshold == nil || !validContextModel(request.Model)) {
			err = ErrInvalid
		}
		if err != nil {
			failure(w, err)
			return
		}
		target := "context model " + request.Model + " threshold " + strconv.FormatInt(*request.Threshold, 10)
		if *request.Threshold == 0 {
			target = "context model " + request.Model + " threshold family"
		}
		change(w, r, "context-model-threshold", target, from, func(ctx context.Context) (any, error) {
			return d.store.SetContextModelThreshold(ctx, request.Model, *request.Threshold)
		})
	})
}
