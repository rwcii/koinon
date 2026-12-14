package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	FixLoopStateOK     = "ok"
	FixLoopStateWarn   = "warn"
	FixLoopStatePaused = "paused"

	fixLoopWarnThreshold  = 2
	fixLoopPauseThreshold = 3

	fixLoopMaxRepoBytes       = 512
	fixLoopMaxItemBytes       = 256
	fixLoopMaxSourceBytes     = 128
	fixLoopMaxSummaryBytes    = 512
	fixLoopMaxReasonBytes     = 512
	fixLoopMaxFiles           = 32
	fixLoopMaxFileBytes       = 256
	fixLoopMaxTouchedBytes    = 4096
	fixLoopMaxOutcomesList    = 32
	fixLoopMaxOutcomesPerItem = 32
	fixLoopMaxBlockedHeads    = 64
	fixLoopMaxItems           = 256
)

// ErrFixLoopFull refuses a new fix-loop item when all fixLoopMaxItems slots are paused.
var ErrFixLoopFull = Refusal{"fix_loop_full", "all fix-loop slots are paused; release a paused item first"}

// FixLoopRecordRequest records one structured review outcome for a repository item (#1043).
type FixLoopRecordRequest struct {
	Caller       Key      `json:"caller,omitempty"`
	Repository   string   `json:"repository"`
	ItemKey      string   `json:"item_key"`
	HeadSHA      string   `json:"head_sha"`
	Source       string   `json:"source"`
	Verdict      string   `json:"verdict"` // pass, reject, pending, infra_error
	Severity     string   `json:"severity,omitempty"`
	Summary      string   `json:"summary,omitempty"`
	TouchedFiles []string `json:"touched_files,omitempty"`
}

// FixLoopStatusRequest queries one item (when Repository and ItemKey are set) or lists active fix-loop items.
type FixLoopStatusRequest struct {
	Caller     Key    `json:"caller,omitempty"`
	Repository string `json:"repository,omitempty"`
	ItemKey    string `json:"item_key,omitempty"`
}

// FixLoopReleaseRequest explicitly clears/releases a fix-loop streak after review or maintainer resolution.
type FixLoopReleaseRequest struct {
	Caller     Key    `json:"caller"`
	Repository string `json:"repository"`
	ItemKey    string `json:"item_key"`
	Reason     string `json:"reason"`
}

// FixLoopOutcome is one recorded review outcome row.
type FixLoopOutcome struct {
	ID           int64    `json:"id"`
	Repository   string   `json:"repository"`
	ItemKey      string   `json:"item_key"`
	HeadSHA      string   `json:"head_sha"`
	Source       string   `json:"source"`
	Verdict      string   `json:"verdict"`
	Severity     string   `json:"severity,omitempty"`
	Summary      string   `json:"summary,omitempty"`
	TouchedFiles []string `json:"touched_files,omitempty"`
	CreatedAt    int64    `json:"created_at"`
}

// FixLoopItem is the deterministic fix-loop state for one repository item.
type FixLoopItem struct {
	Repository     string           `json:"repository"`
	ItemKey        string           `json:"item_key"`
	State          string           `json:"state"` // ok, warn, paused
	Paused         bool             `json:"paused"`
	Streak         int              `json:"streak"`
	LastBlockedSHA string           `json:"last_blocked_head,omitempty"`
	BlockedHeads   []string         `json:"blocked_heads,omitempty"`
	LastSource     string           `json:"last_source,omitempty"`
	LastSummary    string           `json:"last_summary,omitempty"`
	LastTouched    []string         `json:"last_touched,omitempty"`
	RepeatedFiles  []string         `json:"repeated_files,omitempty"`
	FirstReviewAt  int64            `json:"first_review_at,omitempty"`
	UpdatedAt      int64            `json:"updated_at,omitempty"`
	AgeSeconds     int64            `json:"age_seconds,omitempty"`
	ResolvedBy     string           `json:"resolved_by,omitempty"`
	ResolvedReason string           `json:"resolved_reason,omitempty"`
	ResolvedAt     int64            `json:"resolved_at,omitempty"`
	Outcomes       []FixLoopOutcome `json:"outcomes,omitempty"`
}

// FixLoopStatusResult is returned by FixLoopStatus.
type FixLoopStatusResult struct {
	Item  *FixLoopItem  `json:"item,omitempty"`
	Items []FixLoopItem `json:"items,omitempty"`
}

// cleanFixLoopText rejects C0/C1 control characters, DEL, newlines, tabs, and format/bidi runes.
func cleanFixLoopText(raw string, maxBytes int) (string, error) {
	s := strings.TrimSpace(raw)
	if len(s) > maxBytes {
		return "", ErrInvalid
	}
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return "", ErrInvalid
		}
	}
	return s, nil
}

// truncateFixLoopText replaces control and format runes with spaces and truncates at a UTF-8 rune boundary.
func truncateFixLoopText(raw string, maxBytes int) string {
	s := strings.TrimSpace(strings.ToValidUTF8(raw, ""))
	var b strings.Builder
	b.Grow(min(len(s), maxBytes))
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			r = ' '
		}
		rl := utf8.RuneLen(r)
		if rl < 0 || b.Len()+rl > maxBytes {
			break
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

// cleanFixLoopToken validates item_key and source as non-empty single-line identifiers
// without whitespace or control characters.
func cleanFixLoopToken(raw string, maxBytes int) (string, error) {
	s, err := cleanFixLoopText(raw, maxBytes)
	if err != nil || s == "" {
		return "", ErrInvalid
	}
	for _, r := range s {
		if unicode.IsSpace(r) {
			return "", ErrInvalid
		}
	}
	return s, nil
}

func cleanFixLoopRepo(ctx context.Context, raw string) (string, error) {
	s, err := cleanFixLoopText(raw, fixLoopMaxRepoBytes)
	if err != nil || s == "" {
		return "", ErrInvalid
	}
	if !validRepository(s) {
		return "", ErrInvalid
	}
	s = filepath.Clean(s)
	if _, statErr := os.Stat(s); statErr == nil {
		common, err := repository(ctx, s)
		if err == nil && common != "" && len(common) <= fixLoopMaxRepoBytes && validRepository(common) {
			return common, nil
		}
		var timeout RepositoryGitTimeout
		if errors.As(err, &timeout) || errors.Is(err, ErrRepositoryGitUnavailable) {
			return "", err
		}
		if resolved, err := filepath.EvalSymlinks(s); err == nil && filepath.IsAbs(resolved) && len(resolved) <= fixLoopMaxRepoBytes && validRepository(resolved) {
			return resolved, nil
		}
	}
	return s, nil
}

func (s *Store) resolveFixLoopRepo(ctx context.Context, raw string, caller Key) (string, error) {
	if strings.TrimSpace(raw) != "" {
		return cleanFixLoopRepo(ctx, raw)
	}
	if caller.Family == "" || caller.ID == "" {
		return "", ErrInvalid
	}
	var sessionRepo string
	if err := s.db.QueryRowContext(ctx, `SELECT repository FROM sessions WHERE family=? AND id=?`,
		caller.Family, caller.ID).Scan(&sessionRepo); err != nil {
		if err == sql.ErrNoRows {
			return "", ErrMissing
		}
		return "", err
	}
	return cleanFixLoopRepo(ctx, sessionRepo)
}

// NormalizeFixLoopSummary replaces control and format runes with spaces and truncates at a UTF-8 rune boundary.
func NormalizeFixLoopSummary(raw string) string {
	return truncateFixLoopText(raw, fixLoopMaxSummaryBytes)
}

// NormalizeFixLoopFiles trims, validates, deduplicates, sorts, and bounds touched file paths.
func NormalizeFixLoopFiles(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, min(len(raw), fixLoopMaxFiles))
	out := make([]string, 0, min(len(raw), fixLoopMaxFiles))
	for _, item := range raw {
		f, err := cleanFixLoopText(item, fixLoopMaxFileBytes)
		if err != nil || f == "" {
			continue
		}
		if _, dup := seen[f]; dup {
			continue
		}
		seen[f] = struct{}{}
		out = append(out, f)
	}
	sort.Strings(out)
	if len(out) > fixLoopMaxFiles {
		out = out[:fixLoopMaxFiles]
	}
	for len(out) > 0 && len(encodeStringSlice(out)) > fixLoopMaxTouchedBytes {
		out = out[:len(out)-1]
	}
	return out
}

func validFixLoopHead(head string) bool {
	if len(head) != 40 {
		return false
	}
	for i := 0; i < len(head); i++ {
		c := head[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func validFixLoopVerdict(v string) bool {
	switch v {
	case "pass", "reject", "pending", "infra_error":
		return true
	default:
		return false
	}
}

func validFixLoopSeverity(s string) bool {
	switch s {
	case "", "high", "medium", "low", "unknown":
		return true
	default:
		return false
	}
}

func isTerminalPRClearSource(source string) bool {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case "pr_merged", "pr_closed":
		return true
	default:
		return false
	}
}

func fixLoopSourceMatchesClear(source, lastSource string) bool {
	if source == lastSource {
		return true
	}
	if strings.Contains(source, ":") {
		return false
	}
	if lastSource == "" || source == "review_passed" {
		return true
	}
	lastFamily, _, _ := strings.Cut(lastSource, ":")
	return source == lastFamily
}

func intersectSortedStrings(a, b []string) []string {
	if len(a) == 0 || len(b) == 0 {
		return nil
	}
	set := make(map[string]struct{}, len(a))
	for _, s := range a {
		set[s] = struct{}{}
	}
	var out []string
	for _, s := range b {
		if _, ok := set[s]; ok {
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

func encodeStringSlice(items []string) string {
	if len(items) == 0 {
		return "[]"
	}
	b, err := json.Marshal(items)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func decodeStringSlice(raw string) []string {
	if raw == "" || raw == "[]" {
		return nil
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}

func fixLoopStateForStreak(streak int) string {
	switch {
	case streak >= fixLoopPauseThreshold:
		return FixLoopStatePaused
	case streak >= fixLoopWarnThreshold:
		return FixLoopStateWarn
	default:
		return FixLoopStateOK
	}
}

func lookupFixLoopActorTx(ctx context.Context, tx interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, caller Key) (string, bool) {
	if caller.Family == "" || caller.ID == "" {
		return "", false
	}
	var peerName string
	if err := tx.QueryRowContext(ctx, `SELECT name FROM names WHERE kind='peer' AND family=? AND session_id=?`,
		caller.Family, caller.ID).Scan(&peerName); err == nil && peerName != "" {
		return peerName, true
	}
	return "", false
}

// RecordReviewOutcome records a review outcome and updates deterministic fix-loop state (#1043).
func (s *Store) RecordReviewOutcome(ctx context.Context, req FixLoopRecordRequest) (FixLoopItem, error) {
	repo, err := s.resolveFixLoopRepo(ctx, req.Repository, req.Caller)
	if err != nil {
		return FixLoopItem{}, err
	}
	itemKey, err := cleanFixLoopToken(req.ItemKey, fixLoopMaxItemBytes)
	if err != nil {
		return FixLoopItem{}, err
	}
	head := strings.ToLower(strings.TrimSpace(req.HeadSHA))
	if !validFixLoopHead(head) {
		return FixLoopItem{}, ErrInvalid
	}
	source, err := cleanFixLoopToken(req.Source, fixLoopMaxSourceBytes)
	if err != nil {
		return FixLoopItem{}, err
	}
	verdict := strings.ToLower(strings.TrimSpace(req.Verdict))
	if !validFixLoopVerdict(verdict) {
		return FixLoopItem{}, ErrInvalid
	}
	severity := strings.ToLower(strings.TrimSpace(req.Severity))
	if !validFixLoopSeverity(severity) {
		return FixLoopItem{}, ErrInvalid
	}
	summary := NormalizeFixLoopSummary(req.Summary)
	files := NormalizeFixLoopFiles(req.TouchedFiles)

	now := s.now()
	nowMs := now.UnixMilli()
	filesJSON := encodeStringSlice(files)

	tx, err := s.begin(ctx, ordinary)
	if err != nil {
		return FixLoopItem{}, err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `INSERT INTO review_outcomes(
		repository, item_key, head_sha, source, verdict, severity, summary, touched_files_json, created_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		repo, itemKey, head, source, verdict, severity, summary, filesJSON, nowMs); err != nil {
		return FixLoopItem{}, tx.fail(err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM review_outcomes
		WHERE repository=? AND item_key=? AND id NOT IN (
			SELECT id FROM review_outcomes WHERE repository=? AND item_key=? ORDER BY id DESC LIMIT ?
		)`, repo, itemKey, repo, itemKey, fixLoopMaxOutcomesPerItem); err != nil {
		return FixLoopItem{}, tx.fail(err)
	}

	var (
		streak             int
		lastBlockedHead    string
		blockedHeadsJSON   string
		lastSource         string
		lastSummary        string
		lastTouchedJSON    string
		repeatedFilesJSON  string
		firstReviewAt      int64
		state              string
		warnAlertedStreak  int
		pauseAlertedStreak int
		priorStreak        int
		clearedHead        string
		resolvedBy         string
		resolvedReason     string
		resolvedAt         int64
	)
	err = tx.QueryRowContext(ctx, `SELECT
		streak, last_blocked_head, blocked_heads_json, last_source, last_summary,
		last_touched_json, repeated_files_json, first_review_at, state,
		warn_alerted_streak, pause_alerted_streak, prior_streak, cleared_head,
		resolved_by, resolved_reason, resolved_at
		FROM fix_loop_state WHERE repository=? AND item_key=?`, repo, itemKey).Scan(
		&streak, &lastBlockedHead, &blockedHeadsJSON, &lastSource, &lastSummary,
		&lastTouchedJSON, &repeatedFilesJSON, &firstReviewAt, &state,
		&warnAlertedStreak, &pauseAlertedStreak, &priorStreak, &clearedHead,
		&resolvedBy, &resolvedReason, &resolvedAt,
	)
	if err != nil && err != sql.ErrNoRows {
		return FixLoopItem{}, tx.fail(err)
	}
	if err == sql.ErrNoRows {
		state = FixLoopStateOK
	}

	blockedHeads := decodeStringSlice(blockedHeadsJSON)
	prevTouched := decodeStringSlice(lastTouchedJSON)
	repeatedFiles := decodeStringSlice(repeatedFilesJSON)

	isBlocking := verdict == "reject" && severity != "low"
	shouldClear := verdict == "pass" && (isTerminalPRClearSource(source) || (state != FixLoopStatePaused && !slices.Contains(blockedHeads, head) && fixLoopSourceMatchesClear(source, lastSource)))

	if shouldClear {
		if streak > 0 || state != FixLoopStateOK {
			actor, _ := lookupFixLoopActorTx(ctx, tx, req.Caller)
			resolvedBy = actor
			resolvedReason = "cleared on pass: " + source
			resolvedAt = nowMs
			if isTerminalPRClearSource(source) {
				priorStreak = 0
				clearedHead = ""
				firstReviewAt = 0
			} else {
				priorStreak = streak
				clearedHead = head
			}
		} else if isTerminalPRClearSource(source) || (clearedHead != "" && head != clearedHead) {
			priorStreak = 0
			clearedHead = ""
			firstReviewAt = 0
		}
		streak = 0
		lastBlockedHead = ""
		lastSource = source
		lastSummary = summary
		if clearedHead == "" {
			prevTouched = files
		}
		repeatedFiles = nil
		state = FixLoopStateOK
		warnAlertedStreak = 0
		pauseAlertedStreak = 0
	} else if isBlocking && !slices.Contains(blockedHeads, head) {
		if streak == 0 && clearedHead == head && priorStreak > 0 {
			streak = priorStreak + 1
		} else {
			streak++
			if streak == 1 {
				firstReviewAt = nowMs
			}
		}
		if firstReviewAt == 0 {
			firstReviewAt = nowMs
		}
		blockedHeads = append(blockedHeads, head)
		if len(blockedHeads) > fixLoopMaxBlockedHeads {
			blockedHeads = blockedHeads[len(blockedHeads)-fixLoopMaxBlockedHeads:]
		}
		priorStreak = 0
		clearedHead = ""
		if streak >= 2 {
			repeatedFiles = intersectSortedStrings(prevTouched, files)
		} else {
			repeatedFiles = nil
		}
		lastBlockedHead = head
		lastSource = source
		lastSummary = summary
		prevTouched = files
		state = fixLoopStateForStreak(streak)
		resolvedBy = ""
		resolvedReason = ""
		resolvedAt = 0
	}

	if _, err := tx.ExecContext(ctx, `INSERT INTO fix_loop_state(
		repository, item_key, streak, last_blocked_head, blocked_heads_json,
		last_source, last_summary, last_touched_json, repeated_files_json,
		first_review_at, updated_at, state, warn_alerted_streak, pause_alerted_streak,
		prior_streak, cleared_head, resolved_by, resolved_reason, resolved_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(repository, item_key) DO UPDATE SET
		streak=excluded.streak,
		last_blocked_head=excluded.last_blocked_head,
		blocked_heads_json=excluded.blocked_heads_json,
		last_source=excluded.last_source,
		last_summary=excluded.last_summary,
		last_touched_json=excluded.last_touched_json,
		repeated_files_json=excluded.repeated_files_json,
		first_review_at=excluded.first_review_at,
		updated_at=excluded.updated_at,
		state=excluded.state,
		warn_alerted_streak=excluded.warn_alerted_streak,
		pause_alerted_streak=excluded.pause_alerted_streak,
		prior_streak=excluded.prior_streak,
		cleared_head=excluded.cleared_head,
		resolved_by=excluded.resolved_by,
		resolved_reason=excluded.resolved_reason,
		resolved_at=excluded.resolved_at`,
		repo, itemKey, streak, lastBlockedHead, encodeStringSlice(blockedHeads),
		lastSource, lastSummary, encodeStringSlice(prevTouched), encodeStringSlice(repeatedFiles),
		firstReviewAt, nowMs, state, warnAlertedStreak, pauseAlertedStreak,
		priorStreak, clearedHead, resolvedBy, resolvedReason, resolvedAt,
	); err != nil {
		return FixLoopItem{}, tx.fail(err)
	}

	if err := pruneFixLoopItemsTx(ctx, tx); err != nil {
		return FixLoopItem{}, tx.fail(err)
	}

	outcomes, err := loadFixLoopOutcomesTx(ctx, tx, repo, itemKey)
	if err != nil {
		return FixLoopItem{}, tx.fail(err)
	}
	if err := tx.Commit(); err != nil {
		return FixLoopItem{}, err
	}

	item := buildFixLoopItem(nowMs, repo, itemKey, state, streak, lastBlockedHead, blockedHeads,
		lastSource, lastSummary, prevTouched, repeatedFiles, firstReviewAt, nowMs,
		resolvedBy, resolvedReason, resolvedAt, outcomes)
	return item, nil
}

// FixLoopStatus returns one item's fix-loop state and outcome history, or lists active items.
func (s *Store) FixLoopStatus(ctx context.Context, req FixLoopStatusRequest) (FixLoopStatusResult, error) {
	var repo string
	if strings.TrimSpace(req.Repository) != "" {
		var err error
		repo, err = cleanFixLoopRepo(ctx, req.Repository)
		if err != nil {
			return FixLoopStatusResult{}, err
		}
	}
	var itemKey string
	if strings.TrimSpace(req.ItemKey) != "" {
		var err error
		itemKey, err = cleanFixLoopToken(req.ItemKey, fixLoopMaxItemBytes)
		if err != nil {
			return FixLoopStatusResult{}, err
		}
	}
	if repo == "" {
		if itemKey != "" {
			var err error
			repo, err = s.resolveFixLoopRepo(ctx, "", req.Caller)
			if err != nil {
				return FixLoopStatusResult{}, err
			}
		} else if req.Caller.Family != "" && req.Caller.ID != "" {
			if derived, err := s.resolveFixLoopRepo(ctx, "", req.Caller); err == nil {
				repo = derived
			}
		}
	}

	nowMs := s.now().UnixMilli()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return FixLoopStatusResult{}, err
	}
	defer tx.Rollback()

	if itemKey != "" {
		item, found, err := loadFixLoopItemTx(ctx, tx, nowMs, repo, itemKey)
		if err != nil {
			return FixLoopStatusResult{}, err
		}
		if !found {
			item = FixLoopItem{
				Repository: repo,
				ItemKey:    itemKey,
				State:      FixLoopStateOK,
			}
		} else {
			outcomes, err := loadFixLoopOutcomesTx(ctx, tx, repo, itemKey)
			if err != nil {
				return FixLoopStatusResult{}, err
			}
			item.Outcomes = outcomes
		}
		return FixLoopStatusResult{Item: &item}, nil
	}

	var rows *sql.Rows
	if repo != "" {
		rows, err = tx.QueryContext(ctx, `SELECT
			repository, item_key, streak, last_blocked_head, blocked_heads_json,
			last_source, last_summary, last_touched_json, repeated_files_json,
			first_review_at, updated_at, state, resolved_by, resolved_reason, resolved_at
			FROM fix_loop_state
			WHERE repository=? AND (streak>0 OR state!='ok')
			ORDER BY streak DESC, updated_at DESC LIMIT 50`, repo)
	} else {
		rows, err = tx.QueryContext(ctx, `SELECT
			repository, item_key, streak, last_blocked_head, blocked_heads_json,
			last_source, last_summary, last_touched_json, repeated_files_json,
			first_review_at, updated_at, state, resolved_by, resolved_reason, resolved_at
			FROM fix_loop_state
			WHERE streak>0 OR state!='ok'
			ORDER BY streak DESC, updated_at DESC LIMIT 50`)
	}
	if err != nil {
		return FixLoopStatusResult{}, err
	}
	defer rows.Close()

	var items []FixLoopItem
	for rows.Next() {
		item, err := scanFixLoopItem(rows, nowMs)
		if err != nil {
			return FixLoopStatusResult{}, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return FixLoopStatusResult{}, err
	}
	return FixLoopStatusResult{Items: items}, nil
}

// ReleaseFixLoop clears a fix-loop streak with a recorded reason.
func (s *Store) ReleaseFixLoop(ctx context.Context, req FixLoopReleaseRequest) (FixLoopItem, error) {
	repo, err := s.resolveFixLoopRepo(ctx, req.Repository, req.Caller)
	if err != nil {
		return FixLoopItem{}, err
	}
	itemKey, err := cleanFixLoopToken(req.ItemKey, fixLoopMaxItemBytes)
	if err != nil {
		return FixLoopItem{}, err
	}
	reason, err := cleanFixLoopText(req.Reason, fixLoopMaxReasonBytes)
	if err != nil {
		return FixLoopItem{}, ErrInvalid
	}
	if reason == "" {
		reason = "maintainer release"
	}

	nowMs := s.now().UnixMilli()
	tx, err := s.begin(ctx, control)
	if err != nil {
		return FixLoopItem{}, err
	}
	defer tx.Rollback()
	tx.audited = true

	actor := originOf(ctx)
	if actor == "" {
		actor, _ = lookupFixLoopActorTx(ctx, tx, req.Caller)
	}

	res, err := tx.ExecContext(ctx, `UPDATE fix_loop_state SET
		streak=0,
		last_blocked_head='',
		repeated_files_json='[]',
		first_review_at=0,
		updated_at=?,
		state='ok',
		warn_alerted_streak=0,
		pause_alerted_streak=0,
		prior_streak=0,
		cleared_head='',
		resolved_by=?,
		resolved_reason=?,
		resolved_at=?
		WHERE repository=? AND item_key=?`,
		nowMs, actor, reason, nowMs, repo, itemKey,
	)
	if err != nil {
		return FixLoopItem{}, tx.fail(err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return FixLoopItem{}, tx.fail(err)
	}
	if affected == 0 {
		return FixLoopItem{}, ErrMissing
	}
	item, found, err := loadFixLoopItemTx(ctx, tx, nowMs, repo, itemKey)
	if err != nil {
		return FixLoopItem{}, tx.fail(err)
	}
	if !found {
		return FixLoopItem{}, ErrMissing
	}
	outcomes, err := loadFixLoopOutcomesTx(ctx, tx, repo, itemKey)
	if err != nil {
		return FixLoopItem{}, tx.fail(err)
	}
	item.Outcomes = outcomes
	if err := tx.Commit(); err != nil {
		return FixLoopItem{}, err
	}
	return item, nil
}

// pruneFixLoopItemsTx bounds total fix_loop_state rows and cascades deletion to review_outcomes,
// evicting oldest cleared ("ok") items first, then oldest unpaused active items, and never
// evicting paused items (returning ErrFixLoopFull if all slots are paused).
func pruneFixLoopItemsTx(ctx context.Context, tx interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}) error {
	var total int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM fix_loop_state`).Scan(&total); err != nil {
		return err
	}
	excess := total - fixLoopMaxItems
	if excess <= 0 {
		return nil
	}
	var paused int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM fix_loop_state WHERE state=?`, FixLoopStatePaused).Scan(&paused); err != nil {
		return err
	}
	if paused >= fixLoopMaxItems {
		return ErrFixLoopFull
	}
	rows, err := tx.QueryContext(ctx, `SELECT repository, item_key FROM fix_loop_state
		WHERE state != ?
		ORDER BY CASE WHEN streak=0 AND state='ok' THEN 0 ELSE 1 END ASC, updated_at ASC, repository ASC, item_key ASC
		LIMIT ?`, FixLoopStatePaused, excess)
	if err != nil {
		return err
	}
	type pair struct{ repo, item string }
	var evict []pair
	for rows.Next() {
		var p pair
		if err := rows.Scan(&p.repo, &p.item); err != nil {
			rows.Close()
			return err
		}
		evict = append(evict, p)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	if len(evict) < excess {
		return ErrFixLoopFull
	}
	for _, p := range evict {
		if _, err := tx.ExecContext(ctx, `DELETE FROM review_outcomes WHERE repository=? AND item_key=?`, p.repo, p.item); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM fix_loop_state WHERE repository=? AND item_key=?`, p.repo, p.item); err != nil {
			return err
		}
	}
	return nil
}

func loadFixLoopItemTx(ctx context.Context, tx interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, nowMs int64, repo, itemKey string) (FixLoopItem, bool, error) {
	row := tx.QueryRowContext(ctx, `SELECT
		repository, item_key, streak, last_blocked_head, blocked_heads_json,
		last_source, last_summary, last_touched_json, repeated_files_json,
		first_review_at, updated_at, state, resolved_by, resolved_reason, resolved_at
		FROM fix_loop_state WHERE repository=? AND item_key=?`, repo, itemKey)
	item, err := scanFixLoopItem(row, nowMs)
	if err == sql.ErrNoRows {
		return FixLoopItem{}, false, nil
	}
	if err != nil {
		return FixLoopItem{}, false, err
	}
	return item, true, nil
}

type fixLoopRowScanner interface {
	Scan(dest ...any) error
}

func scanFixLoopItem(scanner fixLoopRowScanner, nowMs int64) (FixLoopItem, error) {
	var (
		repo, itemKey, lastBlockedHead, blockedHeadsJSON       string
		lastSource, lastSummary, lastTouchedJSON, repeatedJSON string
		state, resolvedBy, resolvedReason                      string
		streak                                                 int
		firstReviewAt, updatedAt, resolvedAt                   int64
	)
	if err := scanner.Scan(
		&repo, &itemKey, &streak, &lastBlockedHead, &blockedHeadsJSON,
		&lastSource, &lastSummary, &lastTouchedJSON, &repeatedJSON,
		&firstReviewAt, &updatedAt, &state, &resolvedBy, &resolvedReason, &resolvedAt,
	); err != nil {
		return FixLoopItem{}, err
	}
	return buildFixLoopItem(nowMs, repo, itemKey, state, streak, lastBlockedHead,
		decodeStringSlice(blockedHeadsJSON), lastSource, lastSummary,
		decodeStringSlice(lastTouchedJSON), decodeStringSlice(repeatedJSON),
		firstReviewAt, updatedAt, resolvedBy, resolvedReason, resolvedAt, nil), nil
}

func buildFixLoopItem(
	nowMs int64,
	repo, itemKey, state string,
	streak int,
	lastBlockedHead string,
	blockedHeads []string,
	lastSource, lastSummary string,
	lastTouched, repeatedFiles []string,
	firstReviewAt, updatedAt int64,
	resolvedBy, resolvedReason string,
	resolvedAt int64,
	outcomes []FixLoopOutcome,
) FixLoopItem {
	var ageSec int64
	if firstReviewAt > 0 && streak > 0 && nowMs > firstReviewAt {
		ageSec = (nowMs - firstReviewAt) / 1000
	}
	return FixLoopItem{
		Repository:     repo,
		ItemKey:        itemKey,
		State:          state,
		Paused:         state == FixLoopStatePaused,
		Streak:         streak,
		LastBlockedSHA: lastBlockedHead,
		BlockedHeads:   blockedHeads,
		LastSource:     lastSource,
		LastSummary:    lastSummary,
		LastTouched:    lastTouched,
		RepeatedFiles:  repeatedFiles,
		FirstReviewAt:  firstReviewAt,
		UpdatedAt:      updatedAt,
		AgeSeconds:     ageSec,
		ResolvedBy:     resolvedBy,
		ResolvedReason: resolvedReason,
		ResolvedAt:     resolvedAt,
		Outcomes:       outcomes,
	}
}

func loadFixLoopOutcomesTx(ctx context.Context, tx interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, repo, itemKey string) ([]FixLoopOutcome, error) {
	rows, err := tx.QueryContext(ctx, `SELECT
		id, repository, item_key, head_sha, source, verdict, severity, summary, touched_files_json, created_at
		FROM review_outcomes WHERE repository=? AND item_key=? ORDER BY id DESC LIMIT ?`,
		repo, itemKey, fixLoopMaxOutcomesList)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FixLoopOutcome
	for rows.Next() {
		var o FixLoopOutcome
		var filesJSON string
		if err := rows.Scan(&o.ID, &o.Repository, &o.ItemKey, &o.HeadSHA, &o.Source, &o.Verdict, &o.Severity, &o.Summary, &filesJSON, &o.CreatedAt); err != nil {
			return nil, err
		}
		o.TouchedFiles = decodeStringSlice(filesJSON)
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	slices.Reverse(out)
	return out, nil
}
