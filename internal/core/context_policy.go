package core

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Context policy (#196, chunk 01): the maintainer's family defaults for context mode and
// threshold, each session's own Enable switch, and the pure selection that says whether a
// session's fresh context observation reaches its threshold. Nothing here enters terminal
// input; the managed cycle is chunks 02 and 03.

// Context modes. At the threshold, handoff_cycle runs the managed handoff cycle and Codex's
// native_compaction enters Codex's own /compact (#509). No mode edits a native setting.
const (
	ContextObserve          = "observe"
	ContextNativeCompaction = "native_compaction"
	ContextHandoffCycle     = "handoff_cycle"
)

// contextModeValues are the fixed integers the settings rows store for each mode.
var contextModeValues = map[string]int64{ContextObserve: 0, ContextNativeCompaction: 1, ContextHandoffCycle: 2}

// ContextFamilyPolicy is one family's mode and threshold (percent of the context limit).
// Error names a stored value that could not be applied; the default applies instead.
type ContextFamilyPolicy struct {
	Family    string `json:"family"`
	Mode      string `json:"mode"`
	Threshold int64  `json:"threshold"`
	Error     string `json:"error,omitempty"`
}

// contextDefaultThreshold is the approved default threshold (Gate B, #196).
const contextDefaultThreshold = 75

// defaultContextPolicy is a family's approved default: Claude uses the handoff cycle,
// Codex its native compaction, the other families observe.
func defaultContextPolicy(family string) ContextFamilyPolicy {
	mode := ContextObserve
	switch family {
	case "claude":
		mode = ContextHandoffCycle
	case "codex":
		mode = ContextNativeCompaction
	}
	return ContextFamilyPolicy{Family: family, Mode: mode, Threshold: contextDefaultThreshold}
}

// validContextPolicy checks a mode and threshold for a family: native_compaction is
// Codex's only.
func validContextPolicy(family, mode string, threshold int64) bool {
	if _, known := contextModeValues[mode]; !known || threshold < 1 || threshold > 100 {
		return false
	}
	return mode != ContextNativeCompaction || family == "codex"
}

func contextFamily(family string) bool {
	for _, f := range SupportedFamilies() {
		if f == family {
			return true
		}
	}
	return false
}

// ContextModelPolicy is one model's handoff threshold override (#912).
type ContextModelPolicy struct {
	Model     string `json:"model"`
	Threshold int64  `json:"threshold"`
}

const contextModelThresholdPrefix = "context_model_threshold_"

// validContextModel checks a model ID for per-model threshold settings (#912).
func validContextModel(model string) bool {
	return strings.TrimSpace(model) != "" && modelID.MatchString(model)
}

type contextPolicyState struct {
	current atomic.Pointer[map[string]ContextFamilyPolicy]
	models  atomic.Pointer[map[string]int64]
}

// ContextModelPolicies returns each configured per-model threshold in model order (#912).
func (s *Store) ContextModelPolicies() []ContextModelPolicy {
	current := s.contextPolicy.models.Load()
	if current == nil || len(*current) == 0 {
		return []ContextModelPolicy{}
	}
	names := make([]string, 0, len(*current))
	for model := range *current {
		names = append(names, model)
	}
	sort.Strings(names)
	result := make([]ContextModelPolicy, 0, len(names))
	for _, model := range names {
		result = append(result, ContextModelPolicy{Model: model, Threshold: (*current)[model]})
	}
	return result
}

func (s *Store) modelContextThreshold(model string) int64 {
	if model == "" {
		return 0
	}
	current := s.contextPolicy.models.Load()
	if current == nil {
		return 0
	}
	return (*current)[model]
}

// ContextPolicy returns each supported family's policy in force, in family order.
func (s *Store) ContextPolicy() []ContextFamilyPolicy {
	current := s.contextPolicy.current.Load()
	result := []ContextFamilyPolicy{}
	for _, family := range SupportedFamilies() {
		p := defaultContextPolicy(family)
		if current != nil {
			if stored, found := (*current)[family]; found {
				p = stored
			}
		}
		result = append(result, p)
	}
	return result
}

func (s *Store) familyContextPolicy(family string) ContextFamilyPolicy {
	for _, p := range s.ContextPolicy() {
		if p.Family == family {
			return p
		}
	}
	return defaultContextPolicy(family)
}

// loadContextPolicy reads the stored family values. A stored pair that is not valid keeps
// the family's default and names the error.
func (s *Store) loadContextPolicy(ctx context.Context) error {
	stored, invalid := map[string]int64{}, map[string]bool{}
	rows, err := s.db.QueryContext(ctx, `SELECT name,value FROM settings WHERE name LIKE 'context_%'`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		// The column accepts any SQLite value; one that is not an integer is invalid, not a
		// failure to open the store.
		var name string
		var value any
		if err := rows.Scan(&name, &value); err != nil {
			return err
		}
		if n, ok := value.(int64); ok {
			stored[name] = n
		} else {
			invalid[name] = true
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	policy := map[string]ContextFamilyPolicy{}
	for _, family := range SupportedFamilies() {
		p := defaultContextPolicy(family)
		modeValue, hasMode := stored["context_mode_"+family]
		threshold, hasThreshold := stored["context_threshold_"+family]
		if invalid["context_mode_"+family] || invalid["context_threshold_"+family] {
			p.Error = "stored_value_invalid"
		} else if hasMode || hasThreshold {
			mode := ""
			for name, value := range contextModeValues {
				if value == modeValue {
					mode = name
				}
			}
			if hasMode && hasThreshold && validContextPolicy(family, mode, threshold) {
				p.Mode, p.Threshold = mode, threshold
			} else {
				p.Error = "stored_value_invalid"
			}
		}
		policy[family] = p
	}
	models := map[string]int64{}
	for name, threshold := range stored {
		if !strings.HasPrefix(name, contextModelThresholdPrefix) || invalid[name] {
			continue
		}
		model := strings.TrimPrefix(name, contextModelThresholdPrefix)
		if validContextModel(model) && threshold >= 1 && threshold <= 100 {
			models[model] = threshold
		}
	}
	s.contextPolicy.current.Store(&policy)
	s.contextPolicy.models.Store(&models)
	return nil
}

// SetContextModelThreshold stores or clears (threshold == 0) one model's handoff threshold
// override (#912). Precedence is session > model > family.
func (s *Store) SetContextModelThreshold(ctx context.Context, model string, threshold int64) (ContextModelPolicy, error) {
	if !validContextModel(model) || threshold < 0 || threshold > 100 {
		return ContextModelPolicy{}, ErrInvalid
	}
	s.settings.write.Lock()
	defer s.settings.write.Unlock()
	tx, err := s.begin(ctx, control)
	if err != nil {
		return ContextModelPolicy{}, err
	}
	defer tx.Rollback()
	tx.audited = true
	key := contextModelThresholdPrefix + model
	if threshold == 0 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM settings WHERE name=?`, key); err != nil {
			return ContextModelPolicy{}, tx.fail(err)
		}
		setAuditTarget(ctx, "context model "+model+" threshold family")
	} else {
		now := s.now().UnixMilli()
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings(name,value,updated_at) VALUES (?,?,?)
			ON CONFLICT(name) DO UPDATE SET value=excluded.value,updated_at=excluded.updated_at`, key, threshold, now); err != nil {
			return ContextModelPolicy{}, tx.fail(err)
		}
		setAuditTarget(ctx, "context model "+model+" threshold "+strconv.FormatInt(threshold, 10))
	}
	if err := tx.Commit(); err != nil {
		return ContextModelPolicy{}, err
	}
	if err := s.loadContextPolicy(context.WithoutCancel(ctx)); err != nil {
		return ContextModelPolicy{}, err
	}
	return ContextModelPolicy{Model: model, Threshold: threshold}, nil
}

// SetContextPolicy stores one family's mode and threshold in one transaction with the
// dashboard action's audit record. It enables no session; it applies after the commit.
func (s *Store) SetContextPolicy(ctx context.Context, family, mode string, threshold int64) error {
	if !contextFamily(family) || !validContextPolicy(family, mode, threshold) {
		return ErrInvalid
	}
	s.settings.write.Lock()
	defer s.settings.write.Unlock()
	// A mode change cancels the pending cycles of the other modes: it is a control and may
	// use the reserve, for its two bounded settings rows as well.
	tx, err := s.begin(ctx, control)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	tx.audited = true
	now := s.now().UnixMilli()
	for _, setting := range []struct {
		name  string
		value int64
	}{{"context_mode_" + family, contextModeValues[mode]}, {"context_threshold_" + family, threshold}} {
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings(name,value,updated_at) VALUES (?,?,?)
			ON CONFLICT(name) DO UPDATE SET value=excluded.value,updated_at=excluded.updated_at`, setting.name, setting.value, now); err != nil {
			return tx.fail(err)
		}
	}
	// The family's pending cycles of another mode end; a threshold change applies to the next
	// crossing only.
	if err := s.fenceCyclesTx(ctx, tx, "mode_changed", `family=? AND mode!=?`, family, mode); err != nil {
		return tx.fail(err)
	}
	setAuditTarget(ctx, "context "+family+" mode "+mode+" threshold "+strconv.FormatInt(threshold, 10))
	if err := tx.Commit(); err != nil {
		return err
	}
	return s.loadContextPolicy(context.WithoutCancel(ctx))
}

// ContextEnable is one session's Enable switch. The record pins the session's revision,
// participant address, host and tmux pane when it was set; those private fields never
// leave the store. Threshold is the session's own threshold (#391), or 0 when the family
// threshold applies; changing it leaves the Enable and its revision unchanged.
type ContextEnable struct {
	Enabled   bool  `json:"enabled"`
	Revision  int64 `json:"revision"`
	UpdatedAt int64 `json:"updated_at"`
	Threshold int64 `json:"threshold"`
}

// sessionContextPolicyWithSource returns the policy in force for one session, the source of
// its threshold ("session", "model", or "family"), and its fresh observed model ID (#912).
// Precedence is strictly: session > model > family.
func (s *Store) sessionContextPolicyWithSource(k Key, enable ContextEnable, now int64) (ContextFamilyPolicy, string, string) {
	p := s.familyContextPolicy(k.Family)
	source := "family"
	model := s.observedModelID(k, now)
	if mt := s.modelContextThreshold(model); mt > 0 {
		p.Threshold = mt
		source = "model"
	}
	if enable.Threshold > 0 {
		p.Threshold = enable.Threshold
		source = "session"
	}
	return p, source, model
}

// sessionContextPolicy is the policy in force for one session: its family's mode, and its
// effective threshold under session > model > family precedence (#912).
func (s *Store) sessionContextPolicy(k Key, enable ContextEnable, now int64) ContextFamilyPolicy {
	p, _, _ := s.sessionContextPolicyWithSource(k, enable, now)
	return p
}

// ErrContextCycleUnavailable refuses an Enable while no verified cycle adapter exists for
// the session's family and platform (#196: chunk 03 supplies the first one).
var ErrContextCycleUnavailable = Refusal{"context_cycle_unavailable", "no verified handoff cycle or compaction is available for this session yet"}

// ErrCycleCarryPending refuses creating a competing Enable on an active successor while an
// in-flight managed cycle is already carrying the predecessor's Enable to it (#926).
var ErrCycleCarryPending = Refusal{"cycle_carry_pending", "a managed cycle is already carrying Enable to this successor"}

// pendingCarryCycle returns the active managed cycle whose Enable will carry to caller upon
// pickup completion, or nil when none applies (#926).
func (s *Store) pendingCarryCycle(ctx context.Context, q querier, caller Key, now int64) (*cycleRow, error) {
	cycles, err := cyclesWhere(ctx, q, activeCycle+` AND family=? AND session_id!=?`, caller.Family, caller.ID)
	if err != nil {
		return nil, err
	}
	for i := range cycles {
		ok, err := s.successorOf(ctx, q, cycles[i], caller, now)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		enabled, err := cycleEnabled(ctx, q, cycles[i])
		if err != nil {
			return nil, err
		}
		if enabled {
			c := cycles[i]
			return &c, nil
		}
	}
	return nil, nil
}

// errSessionRevisionChanged refuses an Enable change for a session that changed since the
// dashboard showed it.
var errSessionRevisionChanged = Refusal{"revision_changed", "the session changed since the page was loaded"}

// sessionHostPin is the host and tmux pane stored on a session. With the participant
// address, it is the Enable fence (#907).
type sessionHostPin struct {
	pid, start   int64
	socket, pane string
	tmuxPath     string
}

// sessionFence is the identity a dashboard Enable is fenced on: participant address, host
// and tmux pane. A plain renewal changes renewed_at, expires_at and the session revision,
// and leaves this fence the same (#907).
func sessionFence(address string, pin sessionHostPin) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{
		address,
		strconv.FormatInt(pin.pid, 10),
		strconv.FormatInt(pin.start, 10),
		pin.socket,
		pin.pane,
	}, "\x00")))
	return hex.EncodeToString(sum[:])
}

// sessionHostPins reads the host fence of each agent session.
func (s *Store) sessionHostPins(ctx context.Context) (map[Key]sessionHostPin, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT s.family,s.id,s.host_pid,s.host_start,s.tmux_socket,s.tmux_pane,s.tmux_path
		FROM sessions s WHERE s.family!='maintainer'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	pins := map[Key]sessionHostPin{}
	for rows.Next() {
		var k Key
		var pin sessionHostPin
		if err := rows.Scan(&k.Family, &k.ID, &pin.pid, &pin.start, &pin.socket, &pin.pane, &pin.tmuxPath); err != nil {
			return nil, err
		}
		pins[k] = pin
	}
	return pins, rows.Err()
}

// contextCycleProbe asks the session's family adapter whether its cycle can run for the
// session's pinned host and pane (sessionProbe); tests replace it.
var contextCycleProbe = func(s *Store, ctx context.Context, k Key) CycleProbe { return s.sessionProbe(ctx, k) }

// SetContextEnable turns one session's Enable on or off. The session is named by its peer
// name and the revision the dashboard showed; ifRevision is the Enable record's revision
// (0 when there is none). Enabling needs an available cycle; disabling is always accepted.
// Family settings never create an Enable.
func (s *Store) SetContextEnable(ctx context.Context, peer string, sessionRevision, ifRevision int64, enabled bool) (ContextEnable, error) {
	if peer == "" {
		return ContextEnable{}, ErrInvalid
	}
	return s.setContextEnable(ctx, func(q querier) (Key, error) {
		var k Key
		err := q.QueryRowContext(ctx, `SELECT family,session_id FROM names WHERE kind='peer' AND name=? AND family!='maintainer'`, peer).Scan(&k.Family, &k.ID)
		if errors.Is(err, sql.ErrNoRows) {
			return k, ErrPeerNotFound
		}
		return k, err
	}, sessionRevision, ifRevision, enabled, "", nil)
}

// SetContextEnableShown is SetContextEnable for a dashboard form that also sends the
// session fence the page showed. A plain renewal leaves that fence the same, so Enable
// does not refuse revision_changed (#907).
func (s *Store) SetContextEnableShown(ctx context.Context, peer string, sessionRevision, ifRevision int64, enabled bool, shownFence string) (ContextEnable, error) {
	if peer == "" {
		return ContextEnable{}, ErrInvalid
	}
	return s.setContextEnable(ctx, func(q querier) (Key, error) {
		var k Key
		err := q.QueryRowContext(ctx, `SELECT family,session_id FROM names WHERE kind='peer' AND name=? AND family!='maintainer'`, peer).Scan(&k.Family, &k.ID)
		if errors.Is(err, sql.ErrNoRows) {
			return k, ErrPeerNotFound
		}
		return k, err
	}, sessionRevision, ifRevision, enabled, shownFence, nil)
}

// SetContextEnableOf turns the Enable of the session with key k on or off, as SetContextEnable
// does, for the Sessions page's bulk action (#718): the selected key is the session that
// changes, so no name lookup can point the change at another session.
func (s *Store) SetContextEnableOf(ctx context.Context, k Key, sessionRevision, ifRevision int64, enabled bool) (ContextEnable, error) {
	if !validKey(k.Family, k.ID) || k.Family == "maintainer" {
		return ContextEnable{}, ErrInvalid
	}
	return s.setContextEnable(ctx, func(querier) (Key, error) { return k, nil }, sessionRevision, ifRevision, enabled, "", nil)
}

// SetContextEnableOfShown is SetContextEnableOf with the session fence the page showed (#907).
func (s *Store) SetContextEnableOfShown(ctx context.Context, k Key, sessionRevision, ifRevision int64, enabled bool, shownFence string) (ContextEnable, error) {
	return s.setContextEnableOfShown(ctx, k, sessionRevision, ifRevision, enabled, shownFence, nil)
}

// A bulk result can be incomplete even when the underlying adapter would report availability.
type bulkContextProbe struct {
	result   CycleProbe
	complete bool
}

const contextProbeTimeout = "context_probe_timeout"

func (s *Store) setContextEnableOfShown(ctx context.Context, k Key, sessionRevision, ifRevision int64, enabled bool, shownFence string, bulkProbe *bulkContextProbe) (ContextEnable, error) {
	if !validKey(k.Family, k.ID) || k.Family == "maintainer" {
		return ContextEnable{}, ErrInvalid
	}
	return s.setContextEnable(ctx, func(querier) (Key, error) { return k, nil }, sessionRevision, ifRevision, enabled, shownFence, bulkProbe)
}

func (s *Store) setContextEnable(ctx context.Context, resolve func(querier) (Key, error), sessionRevision, ifRevision int64, enabled bool, shownFence string, bulkProbe *bulkContextProbe) (ContextEnable, error) {
	if sessionRevision < 1 || ifRevision < 0 {
		return ContextEnable{}, ErrInvalid
	}
	// The adapter's Probe reads the host, its pane and its files, so it runs before the
	// transaction; an Enable for a session that changed meanwhile is refused below by its
	// revision.
	var probe CycleProbe
	if enabled {
		if bulkProbe != nil {
			probe = bulkProbe.result
		} else if k, err := resolve(s.db); err == nil {
			probe = contextCycleProbe(s, ctx, k)
		}
	}
	// Disabling ends a funded cycle, so it may use the reserve, as every cycle control does.
	class := ordinary
	if !enabled {
		class = control
	}
	tx, err := s.begin(ctx, class)
	if err != nil {
		return ContextEnable{}, err
	}
	defer tx.Rollback()
	tx.audited = true
	now := s.now().UnixMilli()
	k, err := resolve(tx)
	if err != nil {
		return ContextEnable{}, err
	}
	session, err := scanSession(tx.QueryRowContext(ctx, sessionQuery+` WHERE s.family=? AND s.id=?`, k.Family, k.ID), now)
	if err != nil {
		return ContextEnable{}, err
	}
	// The audit names the session by its peer name, as the dashboard shows it.
	peer := session.Name
	if peer == "" {
		peer = k.Family + ":" + k.ID
	}
	var hostPID, hostStart int64
	var socket, pane string
	if err := tx.QueryRowContext(ctx, `SELECT host_pid,host_start,tmux_socket,tmux_pane FROM sessions WHERE family=? AND id=?`, k.Family, k.ID).
		Scan(&hostPID, &hostStart, &socket, &pane); err != nil {
		return ContextEnable{}, err
	}
	revision, address := session.Revision, session.Address
	// The page's session revision moves on a plain renewal. The fence is the address, host
	// and pane the page showed; when that fence still matches, the renewal is not a change (#907).
	if revision != sessionRevision && (shownFence == "" || shownFence != sessionFence(address, sessionHostPin{pid: hostPID, start: hostStart, socket: socket, pane: pane})) {
		return ContextEnable{}, errSessionRevisionChanged
	}
	current, err := contextEnableOf(ctx, tx.Tx, k)
	if err != nil {
		return ContextEnable{}, err
	}
	if current.Revision != ifRevision {
		return current, Refusal{"context_enable_changed", "the session's Enable changed since it was shown"}
	}
	if enabled {
		if session.Subagent {
			return current, ErrContextCycleUnavailable
		}
		if err := active(ctx, tx.Tx, now, k); err != nil {
			return current, err
		}
		if pending, err := s.pendingCarryCycle(ctx, tx.Tx, k, now); err != nil {
			return current, err
		} else if pending != nil {
			return current, ErrCycleCarryPending
		}
		if bulkProbe != nil && !bulkProbe.complete {
			return current, Refusal{contextProbeTimeout, "the availability check did not finish in time"}
		}
		if probe.Reason != "" || probe.Entry == "" {
			return current, ErrContextCycleUnavailable
		}
	}
	if current.Revision == 0 && !enabled {
		setAuditTarget(ctx, "context enable "+peer+" off unchanged")
		return current, tx.Commit()
	}
	if enabled && current.Enabled {
		// An Enable that is on for the same address, host and pane changes nothing: it gives
		// no new retry and arms no crossing (#584, READY-TIMEOUT-ENABLE-487 in PDR 006, Decision 2).
		// A plain renewal moves the session revision and leaves this pin the same (#907).
		var pin struct {
			hostPID, hostStart    int64
			address, socket, pane string
		}
		if err := tx.QueryRowContext(ctx, `SELECT address,host_pid,host_start,tmux_socket,tmux_pane FROM context_enables
			WHERE family=? AND session_id=?`, k.Family, k.ID).Scan(&pin.address, &pin.hostPID, &pin.hostStart, &pin.socket, &pin.pane); err != nil {
			return current, err
		}
		if pin.address == address && pin.hostPID == hostPID && pin.hostStart == hostStart &&
			pin.socket == socket && pin.pane == pane {
			setAuditTarget(ctx, "context enable "+peer+" on unchanged")
			return current, tx.Commit()
		}
	}
	next := ContextEnable{Enabled: enabled, Revision: current.Revision + 1, UpdatedAt: now, Threshold: current.Threshold}
	if !enabled {
		// Disable fences the session's cycle at once, also one that is already waiting.
		if err := s.fenceCyclesTx(ctx, tx, "disabled", `family=? AND session_id=?`, k.Family, k.ID); err != nil {
			return current, tx.fail(err)
		}
	} else if !current.Enabled {
		// A new Enable arms the crossing again, so a session above its threshold in the epoch
		// of a failed cycle gets its next cycle at its next fresh reading (#584).
		tx.onCommit(func() { s.rearm(k) })
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO context_enables(family,session_id,enabled,revision,session_revision,address,host_pid,host_start,tmux_socket,tmux_pane,updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(family,session_id) DO UPDATE SET enabled=excluded.enabled,revision=excluded.revision,
		session_revision=excluded.session_revision,address=excluded.address,host_pid=excluded.host_pid,host_start=excluded.host_start,
		tmux_socket=excluded.tmux_socket,tmux_pane=excluded.tmux_pane,updated_at=excluded.updated_at`,
		k.Family, k.ID, enabled, next.Revision, revision, address, hostPID, hostStart, socket, pane, now); err != nil {
		return current, tx.fail(err)
	}
	state := "off"
	if enabled {
		state = "on"
	}
	setAuditTarget(ctx, "context enable "+peer+" "+state+" revision "+strconv.FormatInt(next.Revision, 10))
	return next, tx.Commit()
}

func contextEnableOf(ctx context.Context, tx *sql.Tx, k Key) (ContextEnable, error) {
	var e ContextEnable
	err := tx.QueryRowContext(ctx, `SELECT enabled,revision,updated_at,threshold FROM context_enables WHERE family=? AND session_id=?`, k.Family, k.ID).
		Scan(&e.Enabled, &e.Revision, &e.UpdatedAt, &e.Threshold)
	if errors.Is(err, sql.ErrNoRows) {
		return ContextEnable{}, nil
	}
	return e, err
}

// SetContextEnableNow turns a session's Enable on or off at the session's and the Enable's
// current revisions, for the command line and MCP (#391), which show no page to compare.
func (s *Store) SetContextEnableNow(ctx context.Context, peer string, enabled bool) (ContextEnable, error) {
	k, err := s.contextPeer(ctx, peer)
	if err != nil {
		return ContextEnable{}, err
	}
	session, err := scanSession(s.db.QueryRowContext(ctx, sessionQuery+` WHERE s.family=? AND s.id=?`, k.Family, k.ID), s.now().UnixMilli())
	if err != nil {
		return ContextEnable{}, err
	}
	var current ContextEnable
	err = s.db.QueryRowContext(ctx, `SELECT revision FROM context_enables WHERE family=? AND session_id=?`, k.Family, k.ID).Scan(&current.Revision)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return ContextEnable{}, err
	}
	return s.SetContextEnable(ctx, peer, session.Revision, current.Revision, enabled)
}

// contextPeer finds the session that a context change names by its peer name.
func (s *Store) contextPeer(ctx context.Context, peer string) (Key, error) {
	var k Key
	if peer == "" {
		return k, ErrInvalid
	}
	err := s.db.QueryRowContext(ctx, `SELECT family,session_id FROM names WHERE kind='peer' AND name=? AND family!='maintainer'`, peer).Scan(&k.Family, &k.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return k, ErrPeerNotFound
	}
	return k, err
}

// SetContextThreshold sets a session's own threshold (1 to 100), or with 0 returns it to
// its family threshold (#391). It leaves the Enable and its revision unchanged, so a cycle
// that its Enable admitted continues; the threshold applies to the next selection. A
// session without an Enable record gets one that is off, pinned as an Enable would be.
func (s *Store) SetContextThreshold(ctx context.Context, peer string, threshold int64) (ContextEnable, error) {
	if peer == "" || threshold < 0 || threshold > 100 {
		return ContextEnable{}, ErrInvalid
	}
	tx, err := s.begin(ctx, ordinary)
	if err != nil {
		return ContextEnable{}, err
	}
	defer tx.Rollback()
	tx.audited = true
	now := s.now().UnixMilli()
	var k Key
	err = tx.QueryRowContext(ctx, `SELECT family,session_id FROM names WHERE kind='peer' AND name=? AND family!='maintainer'`, peer).Scan(&k.Family, &k.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return ContextEnable{}, ErrPeerNotFound
	}
	if err != nil {
		return ContextEnable{}, err
	}
	current, err := contextEnableOf(ctx, tx.Tx, k)
	if err != nil {
		return ContextEnable{}, err
	}
	target := "family"
	if threshold > 0 {
		target = strconv.FormatInt(threshold, 10)
	}
	if current.Threshold == threshold {
		setAuditTarget(ctx, "context threshold "+peer+" "+target+" unchanged")
		return current, tx.Commit()
	}
	if current.Revision == 0 {
		session, err := scanSession(tx.QueryRowContext(ctx, sessionQuery+` WHERE s.family=? AND s.id=?`, k.Family, k.ID), now)
		if err != nil {
			return ContextEnable{}, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO context_enables(family,session_id,enabled,revision,session_revision,address,host_pid,host_start,tmux_socket,tmux_pane,updated_at,threshold)
			SELECT family,id,0,1,?,?,host_pid,host_start,tmux_socket,tmux_pane,?,? FROM sessions WHERE family=? AND id=?`,
			session.Revision, session.Address, now, threshold, k.Family, k.ID); err != nil {
			return ContextEnable{}, tx.fail(err)
		}
		current = ContextEnable{Revision: 1, UpdatedAt: now}
	} else if _, err := tx.ExecContext(ctx, `UPDATE context_enables SET threshold=? WHERE family=? AND session_id=?`, threshold, k.Family, k.ID); err != nil {
		return ContextEnable{}, tx.fail(err)
	}
	current.Threshold = threshold
	setAuditTarget(ctx, "context threshold "+peer+" "+target)
	return current, tx.Commit()
}

// contextEnables reads the Enable records of the given sessions.
func (s *Store) contextEnables(ctx context.Context) (map[Key]ContextEnable, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT family,session_id,enabled,revision,updated_at,threshold FROM context_enables`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[Key]ContextEnable{}
	for rows.Next() {
		var k Key
		var e ContextEnable
		if err := rows.Scan(&k.Family, &k.ID, &e.Enabled, &e.Revision, &e.UpdatedAt, &e.Threshold); err != nil {
			return nil, err
		}
		result[k] = e
	}
	return result, rows.Err()
}

// Trigger clocks (#196 DoD, approved at Gate B): a trigger needs the context source at most
// two minutes old and the daemon's last confirmation of it at most 90 seconds old. In
// native_compaction an older source counts when its newest confirmation is caught up
// (IDLE-COMPACT-564 in PDR 006, Decision 1): an idle Codex rollout records no new reading. In
// handoff_cycle it also counts when that confirmation is caught up, or carries a daemon reader's
// proof that the OpenCode or DeepSeek reading is current (PULLED-IDLE-569 in PDR 006, Decision 1).
const (
	contextSourceMaxAge       = 2 * time.Minute
	contextConfirmationMaxAge = 90 * time.Second
)

// ContextEvidence is a session's context observation as the trigger reads it, with its
// private native epoch.
type ContextEvidence struct {
	Found          bool
	UsedTokens     *int64
	LimitTokens    *int64
	UsedPercent    *float64
	OccupiedTokens *int64
	Epoch          string
	SourceAt       int64 // when the source recorded the value (ms)
	ConfirmedAt    int64 // when the daemon last received confirmation (ms)
	// End is the caught-up mark of that confirmation, or nil (#564).
	End *RolloutEnd
	// Current is a daemon reader's proof that the reading is current (PULLED-IDLE-569 in PDR 006, Decision 1).
	Current bool
}

// ContextTriggerInput is everything the selection reads.
type ContextTriggerInput struct {
	Active         bool
	Enabled        bool
	Policy         ContextFamilyPolicy
	CycleAvailable bool
	// OverwatchConflict reports a retained name record named overwatch, the reserved
	// sender of the cycle request (#196): no handoff cycle is admitted until it is resolved. A
	// compaction sends no request.
	OverwatchConflict bool
	Evidence          ContextEvidence
	Now               int64  // ms
	LatchedEpoch      string // the epoch whose crossing was already selected, or ""
	// AwaitingRead reports a ready timeout that kept the Enable in this epoch, with no inbox
	// read by the session since (READY-TIMEOUT-ENABLE-487 in PDR 006, Decision 2).
	AwaitingRead bool
}

func (e ContextEvidence) hasValidPercent() bool {
	return e.UsedPercent != nil && !math.IsNaN(*e.UsedPercent) && !math.IsInf(*e.UsedPercent, 0) &&
		*e.UsedPercent >= 0 && *e.UsedPercent <= 100
}

func (e ContextEvidence) hasValidCounts() bool {
	return e.UsedTokens != nil && e.LimitTokens != nil && *e.LimitTokens > 0 && *e.UsedTokens >= 0
}

func (e ContextEvidence) hasUsage() bool {
	if e.UsedPercent != nil {
		return e.hasValidPercent()
	}
	return e.hasValidCounts()
}

// belowThreshold compares the session's reported percentage when present (#908), falling
// back to exact integer count ratios when only token counts are reported.
func (e ContextEvidence) belowThreshold(threshold int64) bool {
	if e.UsedPercent != nil {
		return *e.UsedPercent < float64(threshold)
	}
	return *e.UsedTokens*100 < threshold**e.LimitTokens
}

func (e ContextEvidence) cycleCounts() (int64, int64) {
	if e.hasValidCounts() {
		return *e.UsedTokens, *e.LimitTokens
	}
	if e.hasValidPercent() {
		return int64(math.Floor(*e.UsedPercent * 100)), 10000
	}
	return 0, 1
}

// SelectContextTrigger returns whether a session's context has reached its threshold for
// the managed cycle, or the fixed reason it has not. It writes nothing.
func SelectContextTrigger(in ContextTriggerInput) (bool, string) {
	e := in.Evidence
	switch {
	case !in.Active:
		return false, "session_inactive"
	case in.Policy.Mode != ContextHandoffCycle && in.Policy.Mode != ContextNativeCompaction:
		return false, "mode_" + in.Policy.Mode
	case !in.Enabled:
		return false, "not_enabled"
	case !in.CycleAvailable:
		return false, "context_cycle_unavailable"
	case in.OverwatchConflict && in.Policy.Mode == ContextHandoffCycle:
		return false, "overwatch_name_conflict"
	case !e.Found:
		return false, "context_unknown"
	case e.UsedPercent == nil && (e.UsedTokens == nil || e.LimitTokens == nil):
		return false, "context_counts_unavailable"
	case !e.hasUsage():
		return false, "context_counts_invalid"
	case e.Epoch == "":
		return false, "epoch_unverified"
	case e.SourceAt > in.Now || e.ConfirmedAt > in.Now:
		return false, "observation_future"
	case in.Now-e.SourceAt > contextSourceMaxAge.Milliseconds() && !currentReading(in.Policy.Mode, e):
		return false, "source_stale"
	case in.Now-e.ConfirmedAt > contextConfirmationMaxAge.Milliseconds():
		return false, "confirmation_stale"
	case e.belowThreshold(in.Policy.Threshold):
		return false, "below_threshold"
	case in.AwaitingRead:
		return false, "awaiting_inbox_read"
	case in.LatchedEpoch == e.Epoch:
		return false, "already_selected_for_epoch"
	}
	return true, ""
}

// currentReading reports a reading whose newest confirmation shows that no newer context
// exists, so its source age does not count: in native_compaction a Codex caught-up mark
// (IDLE-COMPACT-564 in PDR 006, Decision 1), and in handoff_cycle that mark or a daemon reader's proof
// (PULLED-IDLE-569 in PDR 006, Decision 1). The confirmation age, the epoch and the threshold still apply.
func currentReading(mode string, e ContextEvidence) bool {
	switch mode {
	case ContextNativeCompaction:
		return e.End != nil
	case ContextHandoffCycle:
		return e.End != nil || e.Current
	}
	return false
}

// contextLatches remembers, per session, the epoch whose crossing was selected, so that
// unchanged high samples are selected once. A new epoch or a compaction (usage falling
// below the threshold) clears it.
type contextLatches struct {
	epochs map[Key]string
}

// latched returns the epoch to pass to SelectContextTrigger for a session's evidence.
func (l *contextLatches) latched(k Key, e ContextEvidence, threshold int64) string {
	latched := l.epochs[k]
	if latched == "" {
		return ""
	}
	if e.Epoch != latched || (e.hasUsage() && e.belowThreshold(threshold)) {
		delete(l.epochs, k)
		return ""
	}
	return latched
}

// mark records a selected crossing for its epoch.
func (l *contextLatches) mark(k Key, epoch string) {
	if l.epochs == nil {
		l.epochs = map[Key]string{}
	}
	l.epochs[k] = epoch
}
