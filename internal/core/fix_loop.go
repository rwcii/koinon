package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"unicode"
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
	fixLoopMaxFiles           = 128
	fixLoopMaxFileBytes       = 256
	fixLoopMaxOutcomesList    = 50
	fixLoopMaxOutcomesPerItem = 64
)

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

// cleanFixLoopToken restricts item_key and source to single-line identifier characters
// so they are safe in fixed-text daemon alerts and shell/terminal output.
func cleanFixLoopToken(raw string, maxBytes int) (string, error) {
	s, err := cleanFixLoopText(raw, maxBytes)
	if err != nil || s == "" {
		return "", ErrInvalid
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			c == '.' || c == '_' || c == '-' || c == '/' || c == ':' || c == ',' || c == '#' || c == '@' || c == '+'
		if !ok {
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
		if common, err := repository(ctx, s); err == nil && common != "" && len(common) <= fixLoopMaxRepoBytes && validRepository(common) {
			return common, nil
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

func normalizeFixLoopFiles(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	if len(raw) > fixLoopMaxFiles {
		return nil, ErrInvalid
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		f, err := cleanFixLoopText(item, fixLoopMaxFileBytes)
		if err != nil {
			return nil, err
		}
		if f == "" {
			continue
		}
		if _, dup := seen[f]; dup {
			continue
		}
		seen[f] = struct{}{}
		out = append(out, f)
	}
	sort.Strings(out)
	return out, nil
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
	case "", "high", "medium", "low":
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

// isReviewClearSource returns true for independent review or terminal PR sources whose pass
// clears an active fix-loop streak on an unblocked head. Author preflight passes do not clear
// review streaks so peer-review/refusal-review loops still reach round 2 and round 3.
func isReviewClearSource(source string) bool {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case "peer-review", "refusal-review", "review_passed", "pr_merged", "pr_closed":
		return true
	default:
		return false
	}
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
	summary, err := cleanFixLoopText(req.Summary, fixLoopMaxSummaryBytes)
	if err != nil {
		return FixLoopItem{}, ErrInvalid
	}
	files, err := normalizeFixLoopFiles(req.TouchedFiles)
	if err != nil {
		return FixLoopItem{}, ErrInvalid
	}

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
		resolvedBy         string
		resolvedReason     string
		resolvedAt         int64
	)
	err = tx.QueryRowContext(ctx, `SELECT
		streak, last_blocked_head, blocked_heads_json, last_source, last_summary,
		last_touched_json, repeated_files_json, first_review_at, state,
		warn_alerted_streak, pause_alerted_streak, resolved_by, resolved_reason, resolved_at
		FROM fix_loop_state WHERE repository=? AND item_key=?`, repo, itemKey).Scan(
		&streak, &lastBlockedHead, &blockedHeadsJSON, &lastSource, &lastSummary,
		&lastTouchedJSON, &repeatedFilesJSON, &firstReviewAt, &state,
		&warnAlertedStreak, &pauseAlertedStreak, &resolvedBy, &resolvedReason, &resolvedAt,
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
	if firstReviewAt == 0 {
		firstReviewAt = nowMs
	}

	isBlocking := verdict == "reject" && severity != "low"
	// Only an independent review pass on an unblocked head, or a terminal PR merge/close pass,
	// clears an active streak, and clearing requires a registered caller.
	shouldClear := verdict == "pass" && isReviewClearSource(source) && (isTerminalPRClearSource(source) || !slices.Contains(blockedHeads, head))

	if shouldClear {
		if streak > 0 || state != FixLoopStateOK {
			if req.Caller.Family == "" || req.Caller.ID == "" {
				return FixLoopItem{}, ErrInvalid
			}
			actor, ok := lookupFixLoopActorTx(ctx, tx, req.Caller)
			if !ok {
				return FixLoopItem{}, ErrMissing
			}
			resolvedBy = actor
			resolvedReason = "cleared on pass: " + source
			resolvedAt = nowMs
		}
		streak = 0
		lastBlockedHead = ""
		blockedHeads = nil
		lastSource = source
		lastSummary = summary
		prevTouched = files
		repeatedFiles = nil
		firstReviewAt = 0
		state = FixLoopStateOK
		warnAlertedStreak = 0
		pauseAlertedStreak = 0
	} else if isBlocking && !slices.Contains(blockedHeads, head) {
		blockedHeads = append(blockedHeads, head)
		streak = len(blockedHeads)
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
		resolved_by, resolved_reason, resolved_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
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
		resolved_by=excluded.resolved_by,
		resolved_reason=excluded.resolved_reason,
		resolved_at=excluded.resolved_at`,
		repo, itemKey, streak, lastBlockedHead, encodeStringSlice(blockedHeads),
		lastSource, lastSummary, encodeStringSlice(prevTouched), encodeStringSlice(repeatedFiles),
		firstReviewAt, nowMs, state, warnAlertedStreak, pauseAlertedStreak,
		resolvedBy, resolvedReason, resolvedAt,
	); err != nil {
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
	if itemKey != "" && repo == "" {
		var err error
		repo, err = s.resolveFixLoopRepo(ctx, "", req.Caller)
		if err != nil {
			return FixLoopStatusResult{}, err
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

// ReleaseFixLoop clears a fix-loop streak after maintainer decision or recorded coordinator resolution.
// Requires a registered calling session so every release records a verified actor.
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
	if err != nil || reason == "" {
		return FixLoopItem{}, ErrInvalid
	}
	if req.Caller.Family == "" || req.Caller.ID == "" {
		return FixLoopItem{}, ErrInvalid
	}

	nowMs := s.now().UnixMilli()
	tx, err := s.begin(ctx, ordinary)
	if err != nil {
		return FixLoopItem{}, err
	}
	defer tx.Rollback()

	actor, ok := lookupFixLoopActorTx(ctx, tx, req.Caller)
	if !ok {
		return FixLoopItem{}, ErrMissing
	}

	res, err := tx.ExecContext(ctx, `UPDATE fix_loop_state SET
		streak=0,
		last_blocked_head='',
		blocked_heads_json='[]',
		repeated_files_json='[]',
		first_review_at=0,
		updated_at=?,
		state='ok',
		warn_alerted_streak=0,
		pause_alerted_streak=0,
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
	if err := tx.Commit(); err != nil {
		return FixLoopItem{}, err
	}
	return FixLoopItem{
		Repository:     repo,
		ItemKey:        itemKey,
		State:          FixLoopStateOK,
		UpdatedAt:      nowMs,
		ResolvedBy:     actor,
		ResolvedReason: reason,
		ResolvedAt:     nowMs,
	}, nil
}

// clearFixLoopsForPRTerminal records pr_merged or pr_closed for active fix-loop rows
// matching a watched PR that just merged or closed (#1043).
func (s *Store) clearFixLoopsForPRTerminal(ctx context.Context, caller Key, githubRepo string, pr int, headRef, headSHA string, merged bool) {
	if !validFixLoopHead(strings.ToLower(strings.TrimSpace(headSHA))) {
		return
	}
	repo, err := s.resolveFixLoopRepo(ctx, "", caller)
	if err != nil || repo == "" {
		return
	}
	candidates := make([]string, 0, 3)
	if tok, err := cleanFixLoopToken(headRef, fixLoopMaxItemBytes); err == nil {
		candidates = append(candidates, tok)
	}
	if tok, err := cleanFixLoopToken(fmt.Sprintf("pr:%s#%d", githubRepo, pr), fixLoopMaxItemBytes); err == nil {
		candidates = append(candidates, tok)
	}
	if tok, err := cleanFixLoopToken(fmt.Sprintf("#%d", pr), fixLoopMaxItemBytes); err == nil {
		candidates = append(candidates, tok)
	}
	if len(candidates) == 0 {
		return
	}
	source := "pr_closed"
	if merged {
		source = "pr_merged"
	}
	for _, itemKey := range candidates {
		var streak int
		var state string
		err := s.db.QueryRowContext(ctx, `SELECT streak, state FROM fix_loop_state WHERE repository=? AND item_key=?`,
			repo, itemKey).Scan(&streak, &state)
		if err != nil || (streak == 0 && state == FixLoopStateOK) {
			continue
		}
		_, _ = s.RecordReviewOutcome(ctx, FixLoopRecordRequest{
			Caller:     caller,
			Repository: repo,
			ItemKey:    itemKey,
			HeadSHA:    headSHA,
			Source:     source,
			Verdict:    "pass",
			Summary:    fmt.Sprintf("%s %s#%d", source, githubRepo, pr),
		})
	}
}

func loadFixLoopItemTx(ctx context.Context, tx *sql.Tx, nowMs int64, repo, itemKey string) (FixLoopItem, bool, error) {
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
