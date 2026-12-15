package core

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os/exec"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rwcii/koinon/internal/platform"
	"modernc.org/sqlite"
)

const (
	paneAlertMemberIdle      = "member_idle"
	paneAlertContextLimit    = "context_limit"
	paneAlertFixLoopWarn     = "fix_loop_warn"
	paneAlertPRFixLoop       = "pr_fix_loop"
	paneAlertPRState         = "pr_state"
	paneAlertPRChecks        = "pr_checks"
	paneAlertPRChecksSettled = "pr_checks_settled"
	paneAlertPRError         = "pr_error"

	monitorSubscriptionsSetting = "monitor.subscriptions.v1"
	fixLoopAlertedSetting       = "fix_loop.alerted.v1"

	githubMonitorInterval = 30 * time.Second
	memberIdleAlertWindow = 5 * time.Minute
	maxPRSubscriptions    = 10
)

var githubRepoPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

var githubHeadPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)

func validGitHubRepo(repo string) bool {
	if !githubRepoPattern.MatchString(repo) {
		return false
	}
	owner, name, _ := strings.Cut(repo, "/")
	return owner != "." && owner != ".." && name != "." && name != ".."
}

// MonitorRequest manages a session's push-monitor subscriptions.
type MonitorRequest struct {
	Caller      Key                 `json:"caller"`
	Action      string              `json:"action"` // start, stop, list, reset
	Kind        string              `json:"kind,omitempty"`
	Repo        string              `json:"repo,omitempty"`
	PR          int                 `json:"pr,omitempty"`
	Members     []string            `json:"members,omitempty"`
	Kinds       []string            `json:"kinds,omitempty"`
	MemberKinds map[string][]string `json:"member_kinds,omitempty"`
}

// PRMonitorEntry describes one active PR/CI push subscription.
type PRMonitorEntry struct {
	Repo  string   `json:"repo"`
	PR    int      `json:"pr"`
	Kinds []string `json:"kinds,omitempty"`
}

// MonitorResult reports a session's active push-monitor subscriptions.
type MonitorResult struct {
	TeamRepositories []string            `json:"team_repositories"`
	TeamMembers      []string            `json:"team_members"`
	TeamKinds        []string            `json:"team_kinds,omitempty"`
	TeamMemberKinds  map[string][]string `json:"team_member_kinds,omitempty"`
	PRs              []PRMonitorEntry    `json:"prs"`
}

type prTarget struct {
	repo string
	pr   int
}

type prMonitorKey struct {
	subscriber Key
	repo       string
	pr         int
}

type prMonitorSub struct {
	lifetimeToken         string
	kinds                 []string
	initialized           bool
	stateKey              string
	checksDigest          string
	checksHeadSHA         string
	checksSettledDigest   string
	checksFailureNotified bool
	checksSettledNotified bool
	fetchErrorNotified    bool
}

type prSnapshot struct {
	State                string
	Merged               bool
	MergedAt             int64
	HeadSHA              string
	HeadRef              string
	HeadRepo             string
	BaseRef              string
	BaseRepo             string
	DefaultBranch        string
	BaseProtected        bool
	BaseProtectedUnknown bool
	ChecksSummary        string
	ChecksDigest         string
	ChecksHasFailure     bool
	ChecksSettled        bool
}

// teamMonitorKey identifies one session's team alert subscription in a repository.
type teamMonitorKey struct {
	subscriber Key
	repo       string
}

type persistedTeamMonitor struct {
	Subscriber    Key    `json:"subscriber"`
	Repo          string `json:"repo"`
	LifetimeToken string `json:"lifetime_token,omitempty"`
	// Members is nil when an older row has no members field. An empty slice is
	// an explicit empty roster.
	Members     *[]string           `json:"members,omitempty"`
	MemberKeys  []string            `json:"member_keys,omitempty"`
	Kinds       []string            `json:"kinds,omitempty"`
	MemberKinds map[string][]string `json:"member_kinds,omitempty"`
}

// teamSub is one session's team subscription: its lifetime token, the stored
// member names, the session key for each name, and optional alert kind filter.
// A key is family/id. An empty key means that name is a participant address.
// Empty kinds means all team alert kinds are enabled; memberKinds overrides
// kinds for specific stored member names.
type teamSub struct {
	token       string
	members     []string
	keys        []string
	kinds       []string
	memberKinds map[string][]string
}

type persistedPRMonitor struct {
	Subscriber    Key      `json:"subscriber"`
	Repo          string   `json:"repo"`
	PR            int      `json:"pr"`
	LifetimeToken string   `json:"lifetime_token,omitempty"`
	Kinds         []string `json:"kinds,omitempty"`
}

type persistedIdleAlert struct {
	Recipient Key   `json:"recipient"`
	Member    Key   `json:"member"`
	At        int64 `json:"at"`
}

type persistedMonitorSubscriptions struct {
	Team []persistedTeamMonitor `json:"team,omitempty"`
	PR   []persistedPRMonitor   `json:"pr,omitempty"`
	Idle []persistedIdleAlert   `json:"idle,omitempty"`
}

type fixLoopAlertKey struct {
	subscriber Key
	repo       string
	itemKey    string
	kind       string
}

type fixLoopAlertEpisode struct {
	firstReviewAt int64
}

type persistedFixLoopAlert struct {
	Subscriber    Key    `json:"subscriber"`
	Repo          string `json:"repo"`
	ItemKey       string `json:"item_key"`
	Kind          string `json:"kind"`
	FirstReviewAt int64  `json:"first_review_at"`
}

type pendingPRTerminalClear struct {
	caller     Key
	githubRepo string
	pr         int
	snap       prSnapshot
	attempts   int
}

// monitorState holds team and PR/CI push subscriptions tied to active session lifetimes
// and mirrored in the daemon store so active subscriptions survive a daemon restart.
type monitorState struct {
	mu                   sync.Mutex
	idleSend             sync.Mutex
	teamSubs             map[teamMonitorKey]teamSub
	prSubs               map[prMonitorKey]*prMonitorSub
	idleAlertAt          map[paneAlertKey]time.Time
	fixLoopAlerted       map[fixLoopAlertKey]fixLoopAlertEpisode
	fixLoopAlertedLoaded bool
	pendingPRClears      []pendingPRTerminalClear
	fetchPR              func(ctx context.Context, repo string, pr int) (prSnapshot, error)
	sendFixLoopAlert     func(ctx context.Context, now time.Time, recipient Key, body string) error
	originGitHubRepo     func(ctx context.Context, gitDir string) string
	isGitAncestor        func(ctx context.Context, gitDir, ancestor, descendant string) bool
	// failIdleBound makes the next member_idle bound write fail after its inbox
	// insert is staged, so the one transaction rolls both back. Tests set it.
	failIdleBound bool
	// teamScanAfterPending runs once after the initial pending-cycle query in
	// teamMonitorRecipients so tests can interleave cycle admission and succession.
	teamScanAfterPending func()
	// subscriptionsLoaded is true once teamSubs and prSubs are the reconciled
	// settings row. A write before that would store the empty maps over monitors
	// that are still saved.
	subscriptionsLoaded bool
}

func newMonitorLifetimeToken() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}

func pruneMonitorSubscriptionsTx(ctx context.Context, tx *sql.Tx, k Key, keepRepo string, dropAll bool, nowMS int64) error {
	var raw string
	err := tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorSubscriptionsSetting).Scan(&raw)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil
	case err != nil:
		return err
	}
	var saved persistedMonitorSubscriptions
	// An unreadable row stays unchanged so this transaction can still commit.
	if err := json.Unmarshal([]byte(raw), &saved); err != nil {
		return nil
	}
	changed := false
	team := make([]persistedTeamMonitor, 0, len(saved.Team))
	for _, entry := range saved.Team {
		if entry.Subscriber == k && (dropAll || entry.Repo != keepRepo) {
			changed = true
			continue
		}
		team = append(team, entry)
	}
	prs := make([]persistedPRMonitor, 0, len(saved.PR))
	for _, entry := range saved.PR {
		if dropAll && entry.Subscriber == k {
			changed = true
			continue
		}
		prs = append(prs, entry)
	}
	if !changed {
		return nil
	}
	data, err := json.Marshal(persistedMonitorSubscriptions{Team: team, PR: prs, Idle: saved.Idle})
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO settings(name,value,updated_at) VALUES(?,?,?)
		ON CONFLICT(name) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`,
		monitorSubscriptionsSetting, string(data), nowMS)
	return err
}

type monitorCarryResult struct {
	from      Key
	to        Key
	fromToken string
	toToken   string
	toRepo    string
	carried   bool
}

func carryMonitorSubscriptionsTx(ctx context.Context, tx *sql.Tx, from, to Key, nowMS int64) (monitorCarryResult, error) {
	if from == to {
		return monitorCarryResult{}, nil
	}
	var fromToken string
	err := tx.QueryRowContext(ctx, `SELECT lifetime_token FROM sessions WHERE family=? AND id=?`, from.Family, from.ID).Scan(&fromToken)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return monitorCarryResult{}, nil
	case err != nil:
		return monitorCarryResult{}, err
	}
	if fromToken == "" {
		return monitorCarryResult{}, nil
	}
	var toToken, toRepo string
	if err := tx.QueryRowContext(ctx, `SELECT lifetime_token, repository FROM sessions WHERE family=? AND id=?`, to.Family, to.ID).Scan(&toToken, &toRepo); err != nil {
		return monitorCarryResult{}, err
	}
	if toToken == "" {
		minted, err := newMonitorLifetimeToken()
		if err != nil {
			return monitorCarryResult{}, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE sessions SET lifetime_token=? WHERE family=? AND id=? AND lifetime_token=''`, minted, to.Family, to.ID); err != nil {
			return monitorCarryResult{}, err
		}
		if err := tx.QueryRowContext(ctx, `SELECT lifetime_token FROM sessions WHERE family=? AND id=?`, to.Family, to.ID).Scan(&toToken); err != nil {
			return monitorCarryResult{}, err
		}
	}
	res := monitorCarryResult{
		from:      from,
		to:        to,
		fromToken: fromToken,
		toToken:   toToken,
		toRepo:    toRepo,
		carried:   true,
	}
	var raw string
	err = tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorSubscriptionsSetting).Scan(&raw)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return res, nil
	case err != nil:
		return monitorCarryResult{}, err
	}
	var saved persistedMonitorSubscriptions
	if err := json.Unmarshal([]byte(raw), &saved); err != nil {
		return monitorCarryResult{}, nil
	}

	existingTeam := make(map[string]struct{})
	for _, entry := range saved.Team {
		if entry.Subscriber == to {
			existingTeam[entry.Repo] = struct{}{}
		}
	}
	existingPR := make(map[prTarget]struct{})
	for _, entry := range saved.PR {
		if entry.Subscriber == to {
			existingPR[prTarget{repo: strings.ToLower(entry.Repo), pr: entry.PR}] = struct{}{}
		}
	}
	existingIdle := make(map[Key]int64)
	for _, entry := range saved.Idle {
		if entry.Recipient == to {
			if prev, ok := existingIdle[entry.Member]; !ok || entry.At > prev {
				existingIdle[entry.Member] = entry.At
			}
		}
	}

	changed := false
	team := make([]persistedTeamMonitor, 0, len(saved.Team))
	for _, entry := range saved.Team {
		if entry.Subscriber == from && entry.LifetimeToken == fromToken {
			changed = true
			if entry.Repo != "" && entry.Repo == toRepo {
				if _, exists := existingTeam[entry.Repo]; !exists {
					entry.Subscriber = to
					entry.LifetimeToken = toToken
					existingTeam[entry.Repo] = struct{}{}
					team = append(team, entry)
				}
			}
			continue
		}
		team = append(team, entry)
	}
	prs := make([]persistedPRMonitor, 0, len(saved.PR))
	for _, entry := range saved.PR {
		if entry.Subscriber == from && entry.LifetimeToken == fromToken {
			changed = true
			target := prTarget{repo: strings.ToLower(entry.Repo), pr: entry.PR}
			if _, exists := existingPR[target]; !exists {
				entry.Subscriber = to
				entry.LifetimeToken = toToken
				existingPR[target] = struct{}{}
				prs = append(prs, entry)
			}
			continue
		}
		prs = append(prs, entry)
	}
	idleMoved := false
	for _, entry := range saved.Idle {
		if entry.Recipient == from {
			idleMoved = true
			changed = true
			if prev, ok := existingIdle[entry.Member]; !ok || entry.At > prev {
				existingIdle[entry.Member] = entry.At
			}
		}
	}
	idle := saved.Idle
	if idleMoved {
		idle = make([]persistedIdleAlert, 0, len(saved.Idle))
		for _, entry := range saved.Idle {
			if entry.Recipient == from || entry.Recipient == to {
				continue
			}
			idle = append(idle, entry)
		}
		members := make([]Key, 0, len(existingIdle))
		for m := range existingIdle {
			members = append(members, m)
		}
		sort.Slice(members, func(i, j int) bool {
			if members[i].Family != members[j].Family {
				return members[i].Family < members[j].Family
			}
			return members[i].ID < members[j].ID
		})
		for _, m := range members {
			idle = append(idle, persistedIdleAlert{Recipient: to, Member: m, At: existingIdle[m]})
		}
	}
	if !changed {
		return res, nil
	}
	if err := writeMonitorSetting(ctx, tx, persistedMonitorSubscriptions{Team: team, PR: prs, Idle: idle}, nowMS); err != nil {
		return monitorCarryResult{}, err
	}
	return res, nil
}

// carryMonitorSubscriptionsLocked mirrors a committed cycle carry-over into the
// in-memory monitor maps. The caller holds s.monitor.mu.
func (s *Store) carryMonitorSubscriptionsLocked(c monitorCarryResult) {
	if !c.carried || !s.monitor.subscriptionsLoaded {
		return
	}
	var movedTeam []teamMonitorKey
	for k, sub := range s.monitor.teamSubs {
		if k.subscriber == c.from && sub.token == c.fromToken {
			movedTeam = append(movedTeam, k)
		}
	}
	for _, k := range movedTeam {
		sub := s.monitor.teamSubs[k]
		delete(s.monitor.teamSubs, k)
		if k.repo != "" && k.repo == c.toRepo {
			dst := teamMonitorKey{subscriber: c.to, repo: k.repo}
			if _, exists := s.monitor.teamSubs[dst]; !exists {
				sub.token = c.toToken
				s.monitor.teamSubs[dst] = sub
			}
		}
	}

	var movedPR []prMonitorKey
	for k, sub := range s.monitor.prSubs {
		if k.subscriber == c.from && sub.lifetimeToken == c.fromToken {
			movedPR = append(movedPR, k)
		}
	}
	for _, k := range movedPR {
		sub := s.monitor.prSubs[k]
		delete(s.monitor.prSubs, k)
		dst := prMonitorKey{subscriber: c.to, repo: k.repo, pr: k.pr}
		if _, exists := s.monitor.prSubs[dst]; !exists {
			copied := *sub
			copied.lifetimeToken = c.toToken
			s.monitor.prSubs[dst] = &copied
		}
	}

	var movedIdle []paneAlertKey
	for k := range s.monitor.idleAlertAt {
		if k.recipient == c.from {
			movedIdle = append(movedIdle, k)
		}
	}
	for _, k := range movedIdle {
		at := s.monitor.idleAlertAt[k]
		delete(s.monitor.idleAlertAt, k)
		dst := paneAlertKey{recipient: c.to, member: k.member, kind: k.kind}
		if prev, exists := s.monitor.idleAlertAt[dst]; !exists || at.After(prev) {
			s.monitor.idleAlertAt[dst] = at
		}
	}
}

func (s *Store) ensureSessionLifetimeToken(ctx context.Context, k Key) (string, error) {
	var token string
	if err := s.db.QueryRowContext(ctx, `SELECT lifetime_token FROM sessions WHERE family=? AND id=?`, k.Family, k.ID).Scan(&token); err != nil {
		return "", err
	}
	if token != "" {
		return token, nil
	}
	minted, err := newMonitorLifetimeToken()
	if err != nil {
		return "", err
	}
	tx, err := s.begin(ctx, ordinary)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE sessions SET lifetime_token=? WHERE family=? AND id=? AND lifetime_token=''`, minted, k.Family, k.ID); err != nil {
		return "", tx.fail(err)
	}
	if err := tx.QueryRowContext(ctx, `SELECT lifetime_token FROM sessions WHERE family=? AND id=?`, k.Family, k.ID).Scan(&token); err != nil {
		return "", tx.fail(err)
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return token, nil
}

func (s *Store) sessionLifetimeToken(ctx context.Context, k Key) (string, error) {
	var token string
	err := s.db.QueryRowContext(ctx, `SELECT lifetime_token FROM sessions WHERE family=? AND id=?`, k.Family, k.ID).Scan(&token)
	if err != nil {
		return "", err
	}
	return token, nil
}

type activeSessionLifetime struct {
	repo  string
	token string
}

func activeSessionLifetimesQuery(ctx context.Context, q querier, nowMS int64) (map[Key]activeSessionLifetime, error) {
	rows, err := q.QueryContext(ctx, `SELECT family,id,repository,lifetime_token FROM sessions WHERE retired_at=0 AND expires_at>?`, nowMS)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[Key]activeSessionLifetime{}
	for rows.Next() {
		var k Key
		var info activeSessionLifetime
		if err := rows.Scan(&k.Family, &k.ID, &info.repo, &info.token); err != nil {
			return nil, err
		}
		out[k] = info
	}
	return out, rows.Err()
}

func (s *Store) activeSessionLifetimes(ctx context.Context) (map[Key]activeSessionLifetime, error) {
	return activeSessionLifetimesQuery(ctx, s.db, s.now().UnixMilli())
}

func pendingCycleRequesterLifetimesQuery(ctx context.Context, q querier) (map[Key]activeSessionLifetime, error) {
	rows, err := q.QueryContext(ctx, `SELECT s.family,s.id,s.repository,s.lifetime_token
		FROM context_cycles c
		JOIN sessions s ON s.family=c.family AND s.id=c.session_id
		WHERE `+activeCycle)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[Key]activeSessionLifetime{}
	for rows.Next() {
		var k Key
		var info activeSessionLifetime
		if err := rows.Scan(&k.Family, &k.ID, &info.repo, &info.token); err != nil {
			return nil, err
		}
		out[k] = info
	}
	return out, rows.Err()
}

func (s *Store) pendingCycleRequesterLifetimes(ctx context.Context) (map[Key]activeSessionLifetime, error) {
	return pendingCycleRequesterLifetimesQuery(ctx, s.db)
}

func (s *Store) pruneMonitorMemoryForSession(k Key, keepRepo, keepToken string, dropAll bool) {
	s.monitor.mu.Lock()
	defer s.monitor.mu.Unlock()
	for tk, sub := range s.monitor.teamSubs {
		if tk.subscriber != k {
			continue
		}
		if (dropAll && (keepToken == "" || sub.token != keepToken)) || (!dropAll && tk.repo != keepRepo) {
			delete(s.monitor.teamSubs, tk)
		}
	}
	if dropAll {
		for pk, sub := range s.monitor.prSubs {
			if pk.subscriber == k && (keepToken == "" || sub.lifetimeToken != keepToken) {
				delete(s.monitor.prSubs, pk)
			}
		}
	}
}

func (s *Store) pruneMonitorMemoryForDeletedToken(k Key, deletedToken string) {
	s.monitor.mu.Lock()
	defer s.monitor.mu.Unlock()
	for tk, sub := range s.monitor.teamSubs {
		if tk.subscriber == k && (deletedToken == "" || sub.token == deletedToken || sub.token == "") {
			delete(s.monitor.teamSubs, tk)
		}
	}
	for pk, sub := range s.monitor.prSubs {
		if pk.subscriber == k && (deletedToken == "" || sub.lifetimeToken == deletedToken || sub.lifetimeToken == "") {
			delete(s.monitor.prSubs, pk)
		}
	}
}

func buildMonitorSnapshot(team map[teamMonitorKey]teamSub, prs map[prMonitorKey]*prMonitorSub) persistedMonitorSubscriptions {
	var out persistedMonitorSubscriptions
	for k, sub := range team {
		names, keys := sortMemberPairs(sub.members, sub.keys)
		out.Team = append(out.Team, persistedTeamMonitor{
			Subscriber:    k.subscriber,
			Repo:          k.repo,
			LifetimeToken: sub.token,
			Members:       &names,
			MemberKeys:    keys,
			Kinds:         slices.Clone(sub.kinds),
			MemberKinds:   cloneMemberKinds(sub.memberKinds),
		})
	}
	slices.SortFunc(out.Team, func(a, b persistedTeamMonitor) int {
		if a.Subscriber.Family != b.Subscriber.Family {
			return strings.Compare(a.Subscriber.Family, b.Subscriber.Family)
		}
		if a.Subscriber.ID != b.Subscriber.ID {
			return strings.Compare(a.Subscriber.ID, b.Subscriber.ID)
		}
		return strings.Compare(a.Repo, b.Repo)
	})
	for k, sub := range prs {
		out.PR = append(out.PR, persistedPRMonitor{
			Subscriber:    k.subscriber,
			Repo:          k.repo,
			PR:            k.pr,
			LifetimeToken: sub.lifetimeToken,
			Kinds:         slices.Clone(sub.kinds),
		})
	}
	slices.SortFunc(out.PR, func(a, b persistedPRMonitor) int {
		if a.Subscriber.Family != b.Subscriber.Family {
			return strings.Compare(a.Subscriber.Family, b.Subscriber.Family)
		}
		if a.Subscriber.ID != b.Subscriber.ID {
			return strings.Compare(a.Subscriber.ID, b.Subscriber.ID)
		}
		if a.Repo != b.Repo {
			return strings.Compare(a.Repo, b.Repo)
		}
		return a.PR - b.PR
	})
	return out
}

// persistedIdleAlerts keeps one timestamp per pair, and only while the five-minute
// window can still suppress a send.
func persistedIdleAlerts(idle map[paneAlertKey]time.Time, now time.Time) []persistedIdleAlert {
	if len(idle) == 0 {
		return nil
	}
	out := make([]persistedIdleAlert, 0, len(idle))
	for k, at := range idle {
		if k.kind != paneAlertMemberIdle || !now.Before(at.Add(memberIdleAlertWindow)) {
			continue
		}
		out = append(out, persistedIdleAlert{Recipient: k.recipient, Member: k.member, At: at.UnixMilli()})
	}
	slices.SortFunc(out, func(a, b persistedIdleAlert) int {
		if a.Recipient.Family != b.Recipient.Family {
			return strings.Compare(a.Recipient.Family, b.Recipient.Family)
		}
		if a.Recipient.ID != b.Recipient.ID {
			return strings.Compare(a.Recipient.ID, b.Recipient.ID)
		}
		if a.Member.Family != b.Member.Family {
			return strings.Compare(a.Member.Family, b.Member.Family)
		}
		if a.Member.ID != b.Member.ID {
			return strings.Compare(a.Member.ID, b.Member.ID)
		}
		if a.At < b.At {
			return -1
		}
		if a.At > b.At {
			return 1
		}
		return 0
	})
	return out
}

// snapshotLocked attaches the in-window idle bounds. The caller holds s.monitor.mu.
func (s *Store) snapshotLocked(team map[teamMonitorKey]teamSub, prs map[prMonitorKey]*prMonitorSub) persistedMonitorSubscriptions {
	out := buildMonitorSnapshot(team, prs)
	out.Idle = persistedIdleAlerts(s.monitor.idleAlertAt, s.now())
	return out
}

func (s *Store) writeMonitorSubscriptionsLocked(ctx context.Context, payload persistedMonitorSubscriptions) error {
	if !s.monitor.subscriptionsLoaded {
		return errors.New("push-monitor subscriptions are not reconciled")
	}
	tx, err := s.begin(ctx, ordinary)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = writeMonitorSetting(ctx, tx, payload, s.now().UnixMilli()); err != nil {
		return tx.fail(err)
	}
	return tx.Commit()
}

func writeMonitorSetting(ctx context.Context, tx interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, payload persistedMonitorSubscriptions, nowMS int64) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO settings(name,value,updated_at) VALUES(?,?,?)
		ON CONFLICT(name) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`,
		monitorSubscriptionsSetting, string(data), nowMS)
	return err
}

func (s *Store) restoreMonitorSubscriptions(ctx context.Context) error {
	s.monitor.mu.Lock()
	defer s.monitor.mu.Unlock()
	return s.loadMonitorSubscriptionsLocked(ctx)
}

func (s *Store) ensureMonitorSubscriptionsLocked(ctx context.Context) error {
	if s.monitor.subscriptionsLoaded {
		return nil
	}
	return s.loadMonitorSubscriptionsLocked(ctx)
}

func (s *Store) loadMonitorSubscriptionsLocked(ctx context.Context) error {
	var data string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorSubscriptionsSetting).Scan(&data)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		s.monitor.teamSubs = map[teamMonitorKey]teamSub{}
		s.monitor.prSubs = map[prMonitorKey]*prMonitorSub{}
		s.monitor.idleAlertAt = map[paneAlertKey]time.Time{}
		s.monitor.subscriptionsLoaded = true
		return nil
	case err != nil:
		return err
	}
	var saved persistedMonitorSubscriptions
	if err := json.Unmarshal([]byte(data), &saved); err != nil {
		return err
	}
	active, err := s.activeSessionLifetimes(ctx)
	if err != nil {
		return err
	}
	pending, err := s.pendingCycleRequesterLifetimes(ctx)
	if err != nil {
		return err
	}

	teamSubs := map[teamMonitorKey]teamSub{}
	prSubs := map[prMonitorKey]*prMonitorSub{}
	idleAt := map[paneAlertKey]time.Time{}
	watched := map[prTarget]struct{}{}
	pruned := false

	for _, entry := range saved.Team {
		info, ok := active[entry.Subscriber]
		if !ok {
			info, ok = pending[entry.Subscriber]
		}
		if !ok || entry.Repo == "" || info.repo != entry.Repo || info.token == "" || entry.LifetimeToken != info.token {
			pruned = true
			continue
		}
		names, keys, fill, err := s.rosterFromSavedLocked(ctx, entry)
		if transientStoreRead(err) {
			return err
		}
		if err != nil {
			pruned = true
			continue
		}
		if fill {
			pruned = true
		}
		kinds, kindsChanged, drop := restoreAlertKinds("team", entry.Kinds)
		if drop {
			pruned = true
			continue
		}
		if kindsChanged {
			pruned = true
		}
		memberKinds, names, keys, mkChanged := restoreMemberKinds(entry.MemberKinds, names, keys)
		if mkChanged {
			pruned = true
		}
		teamSubs[teamMonitorKey{subscriber: entry.Subscriber, repo: entry.Repo}] = teamSub{
			token:       info.token,
			members:     names,
			keys:        keys,
			kinds:       kinds,
			memberKinds: memberKinds,
		}
	}
	for _, entry := range saved.PR {
		info, ok := active[entry.Subscriber]
		if !ok {
			info, ok = pending[entry.Subscriber]
		}
		if !ok || !validGitHubRepo(entry.Repo) || entry.PR <= 0 || info.token == "" || entry.LifetimeToken != info.token {
			pruned = true
			continue
		}
		kinds, kindsChanged, drop := restoreAlertKinds("pr", entry.Kinds)
		if drop {
			pruned = true
			continue
		}
		if kindsChanged {
			pruned = true
		}
		k := prMonitorKey{subscriber: entry.Subscriber, repo: strings.ToLower(entry.Repo), pr: entry.PR}
		target := prTarget{repo: k.repo, pr: k.pr}
		if _, shared := watched[target]; !shared && len(watched) >= maxPRSubscriptions {
			pruned = true
			continue
		}
		watched[target] = struct{}{}
		prSubs[k] = &prMonitorSub{lifetimeToken: info.token, kinds: kinds}
	}
	now := s.now()
	for _, entry := range saved.Idle {
		at := time.UnixMilli(entry.At).UTC()
		if entry.Recipient.Family == "" || entry.Recipient.ID == "" || entry.Member.Family == "" || entry.Member.ID == "" || at.After(now) || !now.Before(at.Add(memberIdleAlertWindow)) {
			pruned = true
			continue
		}
		idleAt[paneAlertKey{recipient: entry.Recipient, member: entry.Member, kind: paneAlertMemberIdle}] = at
	}

	// Install the reconciled set before the prune write. A failed write leaves
	// this set in memory and the settings row unchanged, so a later write does
	// not persist the empty maps over subscriptions the row still holds.
	s.monitor.teamSubs = teamSubs
	s.monitor.prSubs = prSubs
	s.monitor.idleAlertAt = idleAt
	s.monitor.subscriptionsLoaded = true
	if pruned {
		if err := s.writeMonitorSubscriptionsLocked(ctx, s.snapshotLocked(teamSubs, prSubs)); err != nil {
			return err
		}
	}
	return nil
}

func restoreAlertKinds(monitorKind string, raw []string) (kinds []string, changed bool, drop bool) {
	if len(raw) == 0 {
		return nil, false, false
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		kind := strings.TrimSpace(item)
		valid := false
		switch monitorKind {
		case "team":
			switch kind {
			case paneAlertPermission, paneAlertLimitDialog, paneAlertUnsentInput,
				paneAlertUnchangedOutput, paneAlertMemberIdle, paneAlertContextLimit,
				paneAlertFixLoopWarn, paneAlertPRFixLoop:
				valid = true
			}
		case "pr":
			switch kind {
			case paneAlertPRState, paneAlertPRChecks, paneAlertPRChecksSettled, paneAlertPRError:
				valid = true
			}
		}
		if !valid {
			changed = true
			continue
		}
		if _, dup := seen[kind]; dup {
			changed = true
			continue
		}
		seen[kind] = struct{}{}
		out = append(out, kind)
	}
	if len(out) == 0 {
		return nil, true, true
	}
	sort.Strings(out)
	if !slices.Equal(out, raw) {
		changed = true
	}
	return out, changed, false
}

func normalizeAlertKinds(monitorKind string, raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		kind := strings.TrimSpace(item)
		valid := false
		switch monitorKind {
		case "team":
			switch kind {
			case paneAlertPermission, paneAlertLimitDialog, paneAlertUnsentInput,
				paneAlertUnchangedOutput, paneAlertMemberIdle, paneAlertContextLimit,
				paneAlertFixLoopWarn, paneAlertPRFixLoop:
				valid = true
			}
		case "pr":
			switch kind {
			case paneAlertPRState, paneAlertPRChecks, paneAlertPRChecksSettled, paneAlertPRError:
				valid = true
			}
		}
		if !valid {
			return nil, ErrInvalid
		}
		if _, dup := seen[kind]; dup {
			return nil, ErrInvalid
		}
		seen[kind] = struct{}{}
		out = append(out, kind)
	}
	sort.Strings(out)
	return out, nil
}

func kindAllowed(kinds []string, alertKind string) bool {
	return len(kinds) == 0 || slices.Contains(kinds, alertKind)
}

func cloneMemberKinds(m map[string][]string) map[string][]string {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string][]string, len(m))
	for k, v := range m {
		out[k] = slices.Clone(v)
	}
	return out
}

func memberKindsEqual(a, b map[string][]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		bv, ok := b[k]
		if !ok || !slices.Equal(v, bv) {
			return false
		}
	}
	return true
}

func restoreMemberKinds(raw map[string][]string, members, keys []string) (map[string][]string, []string, []string, bool) {
	if len(raw) == 0 {
		return nil, members, keys, false
	}
	memberSet := make(map[string]struct{}, len(members))
	for _, m := range members {
		memberSet[m] = struct{}{}
	}
	var out map[string][]string
	droppedMembers := map[string]struct{}{}
	changed := false
	for name, rawKinds := range raw {
		if _, ok := memberSet[name]; !ok || len(rawKinds) == 0 {
			changed = true
			continue
		}
		kinds, kChanged, drop := restoreAlertKinds("team", rawKinds)
		if drop {
			// Drop the member from the roster rather than silently re-enabling excluded alert kinds.
			droppedMembers[name] = struct{}{}
			changed = true
			continue
		}
		if kChanged {
			changed = true
		}
		if out == nil {
			out = make(map[string][]string, len(raw))
		}
		out[name] = kinds
	}
	if len(droppedMembers) > 0 {
		nextMembers := make([]string, 0, len(members))
		nextKeys := make([]string, 0, len(keys))
		for i, name := range members {
			if _, drop := droppedMembers[name]; drop {
				continue
			}
			nextMembers = append(nextMembers, name)
			if i < len(keys) {
				nextKeys = append(nextKeys, keys[i])
			}
		}
		members, keys = nextMembers, nextKeys
	}
	return out, members, keys, changed
}

func (s *Store) resolveTeamMemberKindsLocked(ctx context.Context, session Session, raw map[string][]string, members, keys []string) (map[string][]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	stored := make(map[string]string, len(members))
	for i, name := range members {
		k := ""
		if i < len(keys) {
			k = keys[i]
		}
		stored[name] = k
	}
	rawNames := make([]string, 0, len(raw))
	for name := range raw {
		rawNames = append(rawNames, name)
	}
	sort.Strings(rawNames)
	out := make(map[string][]string, len(raw))
	nowMS := s.now().UnixMilli()
	for _, rawName := range rawNames {
		rawKinds := raw[rawName]
		if len(rawKinds) == 0 {
			return nil, ErrInvalid
		}
		normKinds, err := normalizeAlertKinds("team", rawKinds)
		if err != nil {
			return nil, err
		}
		resolvedNames, resolvedKeys, err := s.resolveTeamMembersLocked(ctx, session, []string{rawName})
		if err != nil {
			return nil, err
		}
		if len(resolvedNames) != 1 {
			return nil, ErrInvalid
		}
		rName := resolvedNames[0]
		rKey := ""
		if len(resolvedKeys) > 0 {
			rKey = resolvedKeys[0]
		}
		storedKey, ok := stored[rName]
		if !ok || storedKey != rKey {
			// Accept symmetric peer-name <-> participant-address aliases for a rostered member.
			matched := false
			if rKey != "" {
				if fam, id, cut := strings.Cut(rKey, "/"); cut {
					if sess, err := scanSession(s.db.QueryRowContext(ctx, sessionQuery+` WHERE s.family=? AND s.id=?`, fam, id), nowMS); err == nil && sess.HoldsAddress && sess.Address != "" {
						if k, exists := stored[sess.Address]; exists && k == "" {
							rName = sess.Address
							matched = true
						}
					}
				}
			} else {
				if sess, err := scanSession(s.db.QueryRowContext(ctx, sessionQuery+` WHERE p.name=? AND p.holder_id=s.id AND s.retired_at=0 AND s.expires_at>?`, rName, nowMS), nowMS); err == nil {
					holderKey := sess.Family + "/" + sess.ID
					if k, exists := stored[sess.Name]; exists && k == holderKey {
						rName = sess.Name
						matched = true
					}
				}
			}
			if !matched {
				return nil, ErrInvalid
			}
		}
		if _, dup := out[rName]; dup {
			return nil, ErrInvalid
		}
		out[rName] = normKinds
	}
	return out, nil
}

// MonitorManage starts, stops, lists, or resets a session's team and PR/CI push subscriptions (#892, #946).
func (s *Store) MonitorManage(ctx context.Context, req MonitorRequest) (MonitorResult, error) {
	s.monitor.mu.Lock()
	defer s.monitor.mu.Unlock()

	nowMS := s.now().UnixMilli()
	session, err := scanSession(s.db.QueryRowContext(ctx, sessionQuery+` WHERE s.family=? AND s.id=?`, req.Caller.Family, req.Caller.ID), nowMS)
	if err != nil {
		return MonitorResult{}, err
	}
	if session.State != "active" {
		return MonitorResult{}, ErrCallerInactive
	}
	token, err := s.ensureSessionLifetimeToken(ctx, req.Caller)
	if err != nil {
		return MonitorResult{}, err
	}
	switch req.Action {
	case "reset":
		if req.Kind != "" || req.Repo != "" || req.PR != 0 || len(req.Members) != 0 || len(req.Kinds) != 0 || len(req.MemberKinds) != 0 {
			return MonitorResult{}, ErrInvalid
		}
		if err := s.resetMonitorSubscriptionsLocked(ctx); err != nil {
			return MonitorResult{}, err
		}
	case "start", "stop":
		if len(req.Members) != 0 && (req.Action != "start" || req.Kind != "team") {
			return MonitorResult{}, ErrInvalid
		}
		if len(req.MemberKinds) != 0 && (req.Action != "start" || req.Kind != "team") {
			return MonitorResult{}, ErrInvalid
		}
		if len(req.Kinds) != 0 && req.Action != "start" {
			return MonitorResult{}, ErrInvalid
		}
		if err := s.ensureMonitorSubscriptionsLocked(ctx); err != nil {
			return MonitorResult{}, err
		}
		switch req.Kind {
		case "team":
			if session.Repository == "" {
				return MonitorResult{}, Refusal{Code: "no_repository", Message: "team monitoring requires a session registered in a repository"}
			}
			k := teamMonitorKey{subscriber: req.Caller, repo: session.Repository}
			if req.Action == "start" {
				kinds, err := normalizeAlertKinds("team", req.Kinds)
				if err != nil {
					return MonitorResult{}, err
				}
				members, keys, err := s.resolveTeamMembersLocked(ctx, session, req.Members)
				if err != nil {
					return MonitorResult{}, err
				}
				memberKinds, err := s.resolveTeamMemberKindsLocked(ctx, session, req.MemberKinds, members, keys)
				if err != nil {
					return MonitorResult{}, err
				}
				existing, ok := s.monitor.teamSubs[k]
				if !ok || existing.token != token || !slices.Equal(existing.members, members) || !slices.Equal(existing.keys, keys) || !slices.Equal(existing.kinds, kinds) || !memberKindsEqual(existing.memberKinds, memberKinds) {
					nextTeam := make(map[teamMonitorKey]teamSub, len(s.monitor.teamSubs)+1)
					for tk, sub := range s.monitor.teamSubs {
						if tk.subscriber == req.Caller && (sub.token != token || tk.repo != session.Repository) {
							continue
						}
						nextTeam[tk] = sub
					}
					nextTeam[k] = teamSub{token: token, members: members, keys: keys, kinds: kinds, memberKinds: memberKinds}
					if err := s.writeMonitorSubscriptionsLocked(ctx, s.snapshotLocked(nextTeam, s.monitor.prSubs)); err != nil {
						return MonitorResult{}, err
					}
					s.monitor.teamSubs = nextTeam
				}
			} else {
				if _, ok := s.monitor.teamSubs[k]; ok {
					nextTeam := make(map[teamMonitorKey]teamSub, len(s.monitor.teamSubs))
					for tk, sub := range s.monitor.teamSubs {
						if tk == k {
							continue
						}
						nextTeam[tk] = sub
					}
					if err := s.writeMonitorSubscriptionsLocked(ctx, s.snapshotLocked(nextTeam, s.monitor.prSubs)); err != nil {
						return MonitorResult{}, err
					}
					s.monitor.teamSubs = nextTeam
				}
			}
		case "pr":
			if !validGitHubRepo(req.Repo) || req.PR <= 0 {
				return MonitorResult{}, ErrInvalid
			}
			k := prMonitorKey{subscriber: req.Caller, repo: strings.ToLower(req.Repo), pr: req.PR}
			if req.Action == "start" {
				kinds, err := normalizeAlertKinds("pr", req.Kinds)
				if err != nil {
					return MonitorResult{}, err
				}
				if existing, ok := s.monitor.prSubs[k]; !ok || existing.lifetimeToken != token || !slices.Equal(existing.kinds, kinds) {
					watched := make(map[prTarget]struct{}, len(s.monitor.prSubs))
					for existingKey, existingSub := range s.monitor.prSubs {
						if existingKey.subscriber == req.Caller && existingSub.lifetimeToken != token {
							continue
						}
						watched[prTarget{repo: existingKey.repo, pr: existingKey.pr}] = struct{}{}
					}
					target := prTarget{repo: k.repo, pr: k.pr}
					if _, shared := watched[target]; !shared && len(watched) >= maxPRSubscriptions {
						return MonitorResult{}, Refusal{Code: "pr_monitor_limit", Message: "stop an existing PR monitor before starting another"}
					}
					nextPRs := make(map[prMonitorKey]*prMonitorSub, len(s.monitor.prSubs)+1)
					for pk, sub := range s.monitor.prSubs {
						if pk.subscriber == req.Caller && sub.lifetimeToken != token {
							continue
						}
						nextPRs[pk] = sub
					}
					nextSub := &prMonitorSub{lifetimeToken: token, kinds: kinds}
					if existing, ok := s.monitor.prSubs[k]; ok && existing.lifetimeToken == token {
						nextSub.initialized = existing.initialized
						nextSub.stateKey = existing.stateKey
						nextSub.checksDigest = existing.checksDigest
						if slices.Contains(kinds, paneAlertPRChecksSettled) {
							nextSub.checksHeadSHA = existing.checksHeadSHA
							nextSub.checksSettledDigest = existing.checksSettledDigest
							nextSub.checksFailureNotified = existing.checksFailureNotified
							nextSub.checksSettledNotified = existing.checksSettledNotified
						}
						nextSub.fetchErrorNotified = existing.fetchErrorNotified
					}
					nextPRs[k] = nextSub
					if err := s.writeMonitorSubscriptionsLocked(ctx, s.snapshotLocked(s.monitor.teamSubs, nextPRs)); err != nil {
						return MonitorResult{}, err
					}
					s.monitor.prSubs = nextPRs
				}
			} else {
				if _, ok := s.monitor.prSubs[k]; ok {
					nextPRs := make(map[prMonitorKey]*prMonitorSub, len(s.monitor.prSubs))
					for pk, sub := range s.monitor.prSubs {
						if pk == k {
							continue
						}
						nextPRs[pk] = sub
					}
					if err := s.writeMonitorSubscriptionsLocked(ctx, s.snapshotLocked(s.monitor.teamSubs, nextPRs)); err != nil {
						return MonitorResult{}, err
					}
					s.monitor.prSubs = nextPRs
				}
			}
		default:
			return MonitorResult{}, ErrInvalid
		}
	case "list":
		if req.Kind != "" && req.Kind != "team" && req.Kind != "pr" || len(req.Members) != 0 || len(req.Kinds) != 0 || len(req.MemberKinds) != 0 {
			return MonitorResult{}, ErrInvalid
		}
	default:
		return MonitorResult{}, ErrInvalid
	}
	return s.monitorListLocked(req.Caller, session.Repository, token), nil
}

func (s *Store) monitorListLocked(caller Key, repo, token string) MonitorResult {
	result := MonitorResult{TeamRepositories: []string{}, TeamMembers: []string{}, PRs: []PRMonitorEntry{}}
	for k, sub := range s.monitor.teamSubs {
		if k.subscriber == caller && (token == "" || (sub.token != "" && sub.token == token)) && (repo == "" || k.repo == repo) {
			result.TeamRepositories = append(result.TeamRepositories, k.repo)
			result.TeamMembers = append(result.TeamMembers, sub.members...)
			if len(sub.kinds) > 0 {
				result.TeamKinds = slices.Clone(sub.kinds)
			}
			if len(sub.memberKinds) > 0 {
				result.TeamMemberKinds = cloneMemberKinds(sub.memberKinds)
			}
		}
	}
	sort.Strings(result.TeamRepositories)
	sort.Strings(result.TeamMembers)
	for k, sub := range s.monitor.prSubs {
		if k.subscriber == caller && (token == "" || (sub.lifetimeToken != "" && sub.lifetimeToken == token)) {
			result.PRs = append(result.PRs, PRMonitorEntry{Repo: k.repo, PR: k.pr, Kinds: slices.Clone(sub.kinds)})
		}
	}
	slices.SortFunc(result.PRs, func(a, b PRMonitorEntry) int {
		if a.Repo != b.Repo {
			return strings.Compare(a.Repo, b.Repo)
		}
		return a.PR - b.PR
	})
	return result
}

func (s *Store) monitorListFor(caller Key) MonitorResult {
	s.monitor.mu.Lock()
	defer s.monitor.mu.Unlock()
	return s.monitorListLocked(caller, "", "")
}

func (s *Store) teamMonitorRecipients(ctx context.Context, _ string) []Key {
	s.monitor.mu.Lock()
	var subs []teamMonitorCandidate
	for k, sub := range s.monitor.teamSubs {
		subs = append(subs, teamMonitorCandidate{key: k, token: sub.token})
	}
	s.monitor.mu.Unlock()
	if len(subs) == 0 {
		return nil
	}
	slices.SortFunc(subs, func(a, b teamMonitorCandidate) int {
		if a.key.subscriber.Family != b.key.subscriber.Family {
			return strings.Compare(a.key.subscriber.Family, b.key.subscriber.Family)
		}
		if a.key.subscriber.ID != b.key.subscriber.ID {
			return strings.Compare(a.key.subscriber.ID, b.key.subscriber.ID)
		}
		return strings.Compare(a.key.repo, b.key.repo)
	})
	nowMS := s.now().UnixMilli()
	pending, pendingErr := s.pendingCycleRequesterLifetimes(ctx)
	if hook := s.monitor.teamScanAfterPending; hook != nil {
		hook()
	}
	var active []Key
	var stale []teamMonitorCandidate
	seen := make(map[Key]struct{}, len(subs))
	for _, cand := range subs {
		session, err := scanSession(s.db.QueryRowContext(ctx, sessionQuery+` WHERE s.family=? AND s.id=?`, cand.key.subscriber.Family, cand.key.subscriber.ID), nowMS)
		if err != nil || session.State != "active" || session.Repository != cand.key.repo {
			if pendingErr == nil {
				if p, ok := pending[cand.key.subscriber]; ok && p.repo == cand.key.repo && p.token != "" && cand.token == p.token {
					continue
				}
				stale = append(stale, cand)
			}
			continue
		}
		curToken, err := s.sessionLifetimeToken(ctx, cand.key.subscriber)
		if err != nil || curToken == "" || cand.token == "" || curToken != cand.token {
			stale = append(stale, cand)
			continue
		}
		if _, dup := seen[cand.key.subscriber]; !dup {
			seen[cand.key.subscriber] = struct{}{}
			active = append(active, cand.key.subscriber)
		}
	}
	if len(stale) > 0 {
		s.pruneStaleTeamMonitors(ctx, stale)
	}
	return active
}

type teamMonitorCandidate struct {
	key   teamMonitorKey
	token string
}

func (s *Store) pruneStaleTeamMonitors(ctx context.Context, stale []teamMonitorCandidate) {
	s.monitor.mu.Lock()
	defer s.monitor.mu.Unlock()
	filter := func(activeNow, pendingNow map[Key]activeSessionLifetime) (map[teamMonitorKey]teamSub, bool) {
		nextTeam := make(map[teamMonitorKey]teamSub, len(s.monitor.teamSubs))
		for k, sub := range s.monitor.teamSubs {
			nextTeam[k] = sub
		}
		removed := false
		for _, cand := range stale {
			cur, exists := nextTeam[cand.key]
			if !exists || cur.token != cand.token {
				continue
			}
			if info, ok := activeNow[cand.key.subscriber]; ok && info.repo == cand.key.repo && info.token != "" && info.token == cand.token {
				continue
			}
			if info, ok := pendingNow[cand.key.subscriber]; ok && info.repo == cand.key.repo && info.token != "" && info.token == cand.token {
				continue
			}
			delete(nextTeam, cand.key)
			removed = true
		}
		return nextTeam, removed
	}
	if s.monitor.subscriptionsLoaded {
		tx, err := s.begin(noAudit(ctx), ordinary)
		if err != nil {
			return
		}
		defer tx.Rollback()
		nowMS := s.now().UnixMilli()
		activeNow, err := activeSessionLifetimesQuery(ctx, tx, nowMS)
		if err != nil {
			return
		}
		pendingNow, err := pendingCycleRequesterLifetimesQuery(ctx, tx)
		if err != nil {
			return
		}
		nextTeam, removed := filter(activeNow, pendingNow)
		if !removed {
			return
		}
		if err := writeMonitorSetting(ctx, tx, s.snapshotLocked(nextTeam, s.monitor.prSubs), nowMS); err != nil {
			_ = tx.fail(err)
			return
		}
		if err := tx.Commit(); err != nil {
			return
		}
		s.monitor.teamSubs = nextTeam
		return
	}
	activeNow, err := s.activeSessionLifetimes(ctx)
	if err != nil {
		return
	}
	pendingNow, err := s.pendingCycleRequesterLifetimes(ctx)
	if err != nil {
		return
	}
	if nextTeam, removed := filter(activeNow, pendingNow); removed {
		s.monitor.teamSubs = nextTeam
	}
}

// resetMonitorSubscriptionsLocked replaces an unreadable monitor.subscriptions.v1 row
// with an empty object and records monitor_subscriptions_reset (#946). A missing or
// readable row is refused and left unchanged. The caller holds s.monitor.mu.
func (s *Store) resetMonitorSubscriptionsLocked(ctx context.Context) error {
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorSubscriptionsSetting).Scan(&raw)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return Refusal{Code: "monitor_row_not_unreadable", Message: "reset replaces only an unreadable monitor.subscriptions.v1 row"}
	case err != nil:
		return err
	}
	var saved persistedMonitorSubscriptions
	if json.Unmarshal([]byte(raw), &saved) == nil {
		return Refusal{Code: "monitor_row_not_unreadable", Message: "reset replaces only an unreadable monitor.subscriptions.v1 row"}
	}
	data, err := json.Marshal(persistedMonitorSubscriptions{})
	if err != nil {
		return err
	}
	tx, err := s.begin(ctx, ordinary)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO settings(name,value,updated_at) VALUES(?,?,?)
		ON CONFLICT(name) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`,
		monitorSubscriptionsSetting, string(data), s.now().UnixMilli()); err != nil {
		return tx.fail(err)
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.monitor.teamSubs = map[teamMonitorKey]teamSub{}
	s.monitor.prSubs = map[prMonitorKey]*prMonitorSub{}
	s.monitor.idleAlertAt = nil
	s.monitor.subscriptionsLoaded = true
	if s.logEvent != nil {
		s.logEvent("monitor_subscriptions_reset", map[string]any{"setting": monitorSubscriptionsSetting})
	}
	return nil
}

func sessionLaunchID(session Session) string {
	var target struct {
		LaunchID string `json:"launch_id"`
	}
	if len(session.WakeTarget) == 0 || json.Unmarshal(session.WakeTarget, &target) != nil {
		return ""
	}
	return target.LaunchID
}

func validMemberName(name string) bool {
	if name == "" || len(name) > 256 {
		return false
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

type repoMember struct {
	peer    string
	address string
	launch  string
	family  string
	id      string
}

func memberKey(family, id string) string {
	return family + "/" + id
}

func sortMemberPairs(names, keys []string) ([]string, []string) {
	type pair struct{ name, key string }
	pairs := make([]pair, len(names))
	for i, name := range names {
		key := ""
		if i < len(keys) {
			key = keys[i]
		}
		pairs[i] = pair{name, key}
	}
	slices.SortFunc(pairs, func(a, b pair) int {
		if c := strings.Compare(a.name, b.name); c != 0 {
			return c
		}
		return strings.Compare(a.key, b.key)
	})
	outNames := make([]string, len(pairs))
	outKeys := make([]string, len(pairs))
	for i, p := range pairs {
		outNames[i] = p.name
		outKeys[i] = p.key
	}
	if len(keys) != len(names) {
		return outNames, nil
	}
	return outNames, outKeys
}

func (s *Store) repoMembersLocked(ctx context.Context, repo string, nowMS int64) ([]repoMember, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT n.name,
		`+heldAliasName+`,
		COALESCE(json_extract(s.wake_target,'$.launch_id'),''),
		s.family, s.id
		FROM sessions s
		JOIN names n ON n.kind='peer' AND n.family=s.family AND n.session_id=s.id
		WHERE s.repository=? AND s.retired_at=0 AND s.expires_at>? AND s.family!='maintainer'
		ORDER BY n.name`, repo, nowMS)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var members []repoMember
	for rows.Next() {
		var m repoMember
		if err := rows.Scan(&m.peer, &m.address, &m.launch, &m.family, &m.id); err != nil {
			return nil, err
		}
		members = append(members, m)
	}
	return members, rows.Err()
}

func (s *Store) allActiveMembersLocked(ctx context.Context, nowMS int64) ([]repoMember, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT n.name,
		`+heldAliasName+`,
		COALESCE(json_extract(s.wake_target,'$.launch_id'),''),
		s.family, s.id
		FROM sessions s
		JOIN names n ON n.kind='peer' AND n.family=s.family AND n.session_id=s.id
		WHERE s.retired_at=0 AND s.expires_at>? AND s.family!='maintainer'
		ORDER BY n.name`, nowMS)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var members []repoMember
	for rows.Next() {
		var m repoMember
		if err := rows.Scan(&m.peer, &m.address, &m.launch, &m.family, &m.id); err != nil {
			return nil, err
		}
		members = append(members, m)
	}
	return members, rows.Err()
}

// resolveTeamMembersLocked stores the names the caller gave (from any repository on
// this computer). An empty list stores the active sessions in this repository that
// share the subscriber's launch ID. A session that holds an address is stored as that
// address with an empty key. A session with no address keeps its peer name and session
// key. The caller holds s.monitor.mu.
func (s *Store) resolveTeamMembersLocked(ctx context.Context, session Session, asked []string) ([]string, []string, error) {
	nowMS := s.now().UnixMilli()
	if len(asked) == 0 {
		listed, err := s.repoMembersLocked(ctx, session.Repository, nowMS)
		if err != nil {
			return nil, nil, err
		}
		launch := sessionLaunchID(session)
		if launch == "" {
			return []string{}, []string{}, nil
		}
		var names, keys []string
		for _, m := range listed {
			if m.launch != launch || m.peer == "" {
				continue
			}
			if m.address != "" {
				names = append(names, m.address)
				keys = append(keys, "")
				continue
			}
			names = append(names, m.peer)
			keys = append(keys, memberKey(m.family, m.id))
		}
		names, keys = sortMemberPairs(names, keys)
		return names, keys, nil
	}
	listed, err := s.allActiveMembersLocked(ctx, nowMS)
	if err != nil {
		return nil, nil, err
	}
	seen := map[string]struct{}{}
	names := make([]string, 0, len(asked))
	keys := make([]string, 0, len(asked))
	for _, raw := range asked {
		name := strings.TrimSpace(raw)
		if !validMemberName(name) {
			return nil, nil, ErrInvalid
		}
		if _, ok := seen[name]; ok {
			return nil, nil, ErrInvalid
		}
		seen[name] = struct{}{}
		var matched *repoMember
		matches := 0
		for i := range listed {
			m := &listed[i]
			if m.peer == name || (m.address != "" && m.address == name) {
				matches++
				matched = m
			}
		}
		if matches == 0 {
			var aliasCount int
			if err := s.db.QueryRowContext(ctx, `
				SELECT COUNT(*) FROM names n
				WHERE n.kind='alias' AND n.name=?
				  AND NOT EXISTS (
					SELECT 1 FROM sessions s
					WHERE s.family=n.family AND s.id=n.holder_id
					  AND s.retired_at=0 AND s.expires_at > ?
				  )`, name, nowMS).Scan(&aliasCount); err != nil {
				return nil, nil, err
			}
			if aliasCount == 1 {
				names = append(names, name)
				keys = append(keys, "")
				continue
			}
			return nil, nil, Refusal{Code: "unknown_member", Message: "no active session or unheld participant address on this computer has that name"}
		}
		if matches > 1 {
			return nil, nil, Refusal{Code: "ambiguous_member", Message: "more than one active session has that peer name or participant address"}
		}
		// A participant address follows the session that holds it. A peer name
		// keeps the session key from start. An empty key marks an address.
		key := ""
		if matched.address == "" || matched.address != name {
			key = memberKey(matched.family, matched.id)
		}
		names = append(names, name)
		keys = append(keys, key)
	}
	names, keys = sortMemberPairs(names, keys)
	return names, keys, nil
}

// transientStoreRead is a cancelled call or a busy database. A roster fill
// that fails that way must not drop the saved subscription.
func transientStoreRead(err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var dbError *sqlite.Error
	if errors.As(err, &dbError) {
		switch dbError.Code() & 255 {
		case 5, 6:
			return true
		}
	}
	return false
}

// rosterFromSavedLocked reads a saved roster. A missing members field is an
// older row: fill it from the subscriber's launch cohort and report fill so
// the caller rewrites the row. A session that cannot be read returns that
// error so the caller can drop the entry. A cancelled call or a busy database
// returns that error without a drop. The caller holds s.monitor.mu.
func (s *Store) rosterFromSavedLocked(ctx context.Context, entry persistedTeamMonitor) ([]string, []string, bool, error) {
	if entry.Members != nil {
		names, keys := sortMemberPairs(*entry.Members, entry.MemberKeys)
		return names, keys, false, nil
	}
	nowMS := s.now().UnixMilli()
	session, err := scanSession(s.db.QueryRowContext(ctx, sessionQuery+` WHERE s.family=? AND s.id=?`, entry.Subscriber.Family, entry.Subscriber.ID), nowMS)
	if err != nil {
		return nil, nil, false, err
	}
	names, keys, err := s.resolveTeamMembersLocked(ctx, session, nil)
	if err != nil {
		return nil, nil, false, err
	}
	return names, keys, true, nil
}

// observationMonitorRecipients returns team subscribers that stored this session
// as a member. A test recipient override is returned unchanged.
func (s *Store) observationMonitorRecipients(ctx context.Context, session Session) []Key {
	s.paneWatch.mu.Lock()
	fn := s.paneWatch.recipientFn
	s.paneWatch.mu.Unlock()
	recipients := s.paneAlertRecipients(ctx, session.Repository)
	if fn != nil {
		return recipients
	}
	var watched []Key
	for _, recipient := range recipients {
		if s.subscriberWatches(recipient, session) {
			watched = append(watched, recipient)
		}
	}
	return watched
}

func (s *Store) subscriberWatches(subscriber Key, session Session) bool {
	return s.subscriberWatchesMember(subscriber, watchedMember{
		key:        Key{Family: session.Family, ID: session.ID},
		peer:       session.Name,
		address:    session.Address,
		holdsAddr:  session.HoldsAddress,
		repository: session.Repository,
	})
}

func teamSubMatchesMember(sub teamSub, member watchedMember) bool {
	for i, name := range sub.members {
		if i < len(sub.keys) && sub.keys[i] != "" {
			if sub.keys[i] == memberKey(member.key.Family, member.key.ID) {
				return true
			}
			continue
		}
		if name == member.peer || (member.holdsAddr && name == member.address) {
			return true
		}
	}
	return false
}

func (s *Store) subscriberWatchesMember(subscriber Key, member watchedMember) bool {
	s.monitor.mu.Lock()
	defer s.monitor.mu.Unlock()
	for tk, sub := range s.monitor.teamSubs {
		if tk.subscriber == subscriber && teamSubMatchesMember(sub, member) {
			return true
		}
	}
	return false
}

func teamSubAllowsAlert(sub teamSub, member watchedMember, alertKind string) bool {
	matchedAny := false
	matchedOverride := false
	overrideAllowed := false
	for i, name := range sub.members {
		matched := false
		if i < len(sub.keys) && sub.keys[i] != "" {
			matched = sub.keys[i] == memberKey(member.key.Family, member.key.ID)
		} else {
			matched = name == member.peer || (member.holdsAddr && name == member.address)
		}
		if !matched {
			continue
		}
		matchedAny = true
		if mk, ok := sub.memberKinds[name]; ok {
			matchedOverride = true
			if kindAllowed(mk, alertKind) {
				overrideAllowed = true
			}
		}
	}
	if !matchedAny {
		return false
	}
	if matchedOverride {
		return overrideAllowed
	}
	return kindAllowed(sub.kinds, alertKind)
}

func (s *Store) subscriberWantsAlert(subscriber Key, member watchedMember, alertKind string) bool {
	s.paneWatch.mu.Lock()
	override := s.paneWatch.recipientFn != nil
	s.paneWatch.mu.Unlock()
	if override {
		return true
	}
	s.monitor.mu.Lock()
	defer s.monitor.mu.Unlock()
	for tk, sub := range s.monitor.teamSubs {
		if tk.subscriber == subscriber && teamSubAllowsAlert(sub, member, alertKind) {
			return true
		}
	}
	return false
}

func (s *Store) forgetExpiredIdleLocked(now time.Time) {
	for k, at := range s.monitor.idleAlertAt {
		if !now.Before(at.Add(memberIdleAlertWindow)) {
			delete(s.monitor.idleAlertAt, k)
		}
	}
}

func (s *Store) memberIdleOpen(recipient, member Key, now time.Time) bool {
	s.monitor.mu.Lock()
	defer s.monitor.mu.Unlock()
	s.forgetExpiredIdleLocked(now)
	at, ok := s.monitor.idleAlertAt[paneAlertKey{recipient: recipient, member: member, kind: paneAlertMemberIdle}]
	if !ok {
		return true
	}
	return !now.Before(at.Add(memberIdleAlertWindow))
}

// idleBoundPayloadLocked is the subscription snapshot plus this pair's bound.
// The caller holds s.monitor.mu. It does not change the in-memory maps.
func (s *Store) idleBoundPayloadLocked(recipient, member Key, now time.Time) persistedMonitorSubscriptions {
	payload := s.snapshotLocked(s.monitor.teamSubs, s.monitor.prSubs)
	next := make(map[paneAlertKey]time.Time, len(s.monitor.idleAlertAt)+1)
	for k, at := range s.monitor.idleAlertAt {
		next[k] = at
	}
	next[paneAlertKey{recipient: recipient, member: member, kind: paneAlertMemberIdle}] = now
	payload.Idle = persistedIdleAlerts(next, now)
	return payload
}

// commitMemberIdleAlert stores the inbox row and the five-minute bound in one
// transaction. A failed bound write rolls both back and leaves memory unchanged.
func (s *Store) commitMemberIdleAlert(ctx context.Context, now time.Time, recipient, member Key, body string) error {
	s.monitor.mu.Lock()
	defer s.monitor.mu.Unlock()
	if !s.monitor.subscriptionsLoaded {
		if err := s.emitMonitorAlert(ctx, now, recipient, body); err != nil {
			return err
		}
		s.rememberIdleBoundLocked(recipient, member, now)
		return nil
	}
	payload := s.idleBoundPayloadLocked(recipient, member, now)
	tx, err := s.begin(noAudit(ctx), ordinary)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := s.insertMonitorAlert(ctx, tx, now, recipient, body); err != nil {
		return tx.fail(err)
	}
	if s.monitor.failIdleBound {
		s.monitor.failIdleBound = false
		return tx.fail(errors.New("idle bound write failed"))
	}
	if err := writeMonitorSetting(ctx, tx, payload, now.UnixMilli()); err != nil {
		return tx.fail(err)
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.rememberIdleBoundLocked(recipient, member, now)
	return nil
}

// rememberIdleBoundLocked stores the bound after its settings row committed.
// The caller holds s.monitor.mu.
func (s *Store) rememberIdleBoundLocked(recipient, member Key, now time.Time) {
	if s.monitor.idleAlertAt == nil {
		s.monitor.idleAlertAt = map[paneAlertKey]time.Time{}
	}
	s.forgetExpiredIdleLocked(now)
	s.monitor.idleAlertAt[paneAlertKey{recipient: recipient, member: member, kind: paneAlertMemberIdle}] = now
}

// deliverMemberIdleAlert sends at most one member_idle alert for a member in
// memberIdleAlertWindow. A busy report still clears the pending idle state.
// The inbox row and the five-minute bound commit in one transaction.
func (s *Store) deliverMemberIdleAlert(ctx context.Context, now time.Time, recipient Key, member watchedMember, prevActivity string, activity ObservedValue) {
	// One pair at a time: the open check, the send, and the stored timestamp.
	// A failed send leaves the window open so the next transition can retry.
	s.monitor.idleSend.Lock()
	defer s.monitor.idleSend.Unlock()
	now = s.now()
	newIdle := activity.State == "idle" && prevActivity == "busy"
	if newIdle && !s.memberIdleOpen(recipient, member.key, now) {
		return
	}
	if newIdle && s.paneWatch.alertGate != nil {
		s.paneWatch.alertGate()
	}
	s.updateMemberIdleAlert(ctx, now, recipient, member, prevActivity, activity)
}

// onObservationMonitor emits event-driven member_idle and context_limit push alerts
// when a watched team member transitions busy->idle or crosses its context threshold (#892).
// Alerts go only to subscribers that stored this session as a member (#952).
func (s *Store) onObservationMonitor(ctx context.Context, session Session, prevActivity string, o Observation) {
	if session.Repository == "" {
		return
	}
	recipients := s.observationMonitorRecipients(ctx, session)
	if len(recipients) == 0 {
		return
	}
	// Session.Address is the participant for this repository even when another
	// session holds it. The alert names an address only while this session holds it.
	address := ""
	if session.HoldsAddress {
		address = session.Address
	}
	member := watchedMember{
		key:        Key{Family: session.Family, ID: session.ID},
		peer:       session.Name,
		address:    address,
		holdsAddr:  session.HoldsAddress,
		repository: session.Repository,
	}
	now := s.now()
	var ctxActive bool
	var ctxReached bool
	var ctxDigest, ctxSummary string
	if o.Context != nil && !s.activeCycleMembers(ctx)[member.key] {
		enables, err := s.contextEnables(ctx)
		if err == nil {
			ctxActive = true
			threshold := s.sessionContextPolicy(member.key, enables[member.key], now.UnixMilli()).Threshold
			if o.Context.UsedPercent != nil {
				if *o.Context.UsedPercent >= float64(threshold) {
					ctxReached = true
					ctxSummary = fmt.Sprintf("context usage reached %.1f%% (threshold %d%%)", *o.Context.UsedPercent, threshold)
				}
			} else if o.Context.UsedTokens != nil && o.Context.LimitTokens != nil && *o.Context.LimitTokens > 0 {
				pct := 100 * float64(*o.Context.UsedTokens) / float64(*o.Context.LimitTokens)
				if pct >= float64(threshold) {
					ctxReached = true
					ctxSummary = fmt.Sprintf("context usage reached %.1f%% (%d/%d tokens, threshold %d%%)",
						pct, *o.Context.UsedTokens, *o.Context.LimitTokens, threshold)
				}
			}
			if ctxReached {
				epoch := o.Context.Epoch
				if epoch == "" {
					epoch = strconv.FormatInt(threshold, 10)
				}
				ctxDigest = paneDigest("context_limit:" + epoch)
			}
		}
	}
	if ctxActive && !ctxReached {
		s.clearPaneAlert(member.key, paneAlertContextLimit)
	}
	for _, recipient := range recipients {
		if isPaneAlertRecipient(member, recipient) {
			continue
		}
		if o.Activity != nil && s.subscriberWantsAlert(recipient, member, paneAlertMemberIdle) {
			s.deliverMemberIdleAlert(ctx, now, recipient, member, prevActivity, *o.Activity)
		}
		if ctxActive && ctxReached {
			_ = s.deliverPaneAlert(ctx, now, recipient, member, paneAlertContextLimit, ctxDigest, ctxSummary, false, "")
		}
	}
}

// maintainGitHubMonitors runs the host-side PR and CI check monitor loop until the daemon
// stops. It makes no GitHub calls when no PR subscriptions exist and never wakes a model
// unless PR state or check results change (#892).
func (d *Daemon) maintainGitHubMonitors() {
	defer d.wg.Done()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-d.stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	ticker := time.NewTicker(githubMonitorInterval)
	defer ticker.Stop()
	for {
		d.store.githubMonitorStep(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Store) githubMonitorStep(ctx context.Context) {
	s.dispatchFixLoopAlerts(ctx, s.now())
	s.retryPendingPRTerminalClears(ctx)
	s.monitor.mu.Lock()
	if len(s.monitor.prSubs) == 0 {
		s.monitor.mu.Unlock()
		return
	}
	subscriptions := make(map[prMonitorKey]*prMonitorSub, len(s.monitor.prSubs))
	for key, sub := range s.monitor.prSubs {
		subscriptions[key] = sub
	}
	fetch := s.monitor.fetchPR
	s.monitor.mu.Unlock()

	if fetch == nil {
		fetch = fetchGitHubPR
	}
	active, err := s.activeSessionLifetimes(ctx)
	if err != nil {
		return
	}
	pending, err := s.pendingCycleRequesterLifetimes(ctx)
	if err != nil {
		return
	}
	type fetchOutcome struct {
		snap prSnapshot
		err  error
	}
	fetched := make(map[prTarget]fetchOutcome)
	now := s.now()
	var stale []stalePRMonitor
	for k, sub := range subscriptions {
		info, ok := active[k.subscriber]
		if !ok || info.token == "" || sub.lifetimeToken == "" || sub.lifetimeToken != info.token {
			if p, isPending := pending[k.subscriber]; isPending && p.token != "" && sub.lifetimeToken == p.token {
				continue
			}
			stale = append(stale, stalePRMonitor{key: k, sub: sub})
			continue
		}
		target := prTarget{repo: k.repo, pr: k.pr}
		outcome, seen := fetched[target]
		if !seen {
			snap, err := fetch(ctx, k.repo, k.pr)
			outcome = fetchOutcome{snap: snap, err: err}
			fetched[target] = outcome
		}
		if outcome.err != nil {
			s.deliverPRFetchError(ctx, now, k, sub)
			continue
		}
		s.deliverPRUpdates(ctx, now, k, sub, outcome.snap)
	}
	if len(stale) > 0 {
		s.pruneStalePRMonitors(ctx, stale)
	}
}

type stalePRMonitor struct {
	key prMonitorKey
	sub *prMonitorSub
}

func (s *Store) pruneStalePRMonitors(ctx context.Context, stale []stalePRMonitor) {
	s.monitor.mu.Lock()
	defer s.monitor.mu.Unlock()
	filter := func(activeNow, pendingNow map[Key]activeSessionLifetime) (map[prMonitorKey]*prMonitorSub, bool) {
		nextPRs := make(map[prMonitorKey]*prMonitorSub, len(s.monitor.prSubs))
		for k, sub := range s.monitor.prSubs {
			nextPRs[k] = sub
		}
		removed := false
		for _, item := range stale {
			if nextPRs[item.key] != item.sub {
				continue
			}
			if info, ok := activeNow[item.key.subscriber]; ok && info.token != "" && info.token == item.sub.lifetimeToken {
				continue
			}
			if info, ok := pendingNow[item.key.subscriber]; ok && info.token != "" && info.token == item.sub.lifetimeToken {
				continue
			}
			delete(nextPRs, item.key)
			removed = true
		}
		return nextPRs, removed
	}
	if s.monitor.subscriptionsLoaded {
		tx, err := s.begin(noAudit(ctx), ordinary)
		if err != nil {
			return
		}
		defer tx.Rollback()
		nowMS := s.now().UnixMilli()
		activeNow, err := activeSessionLifetimesQuery(ctx, tx, nowMS)
		if err != nil {
			return
		}
		pendingNow, err := pendingCycleRequesterLifetimesQuery(ctx, tx)
		if err != nil {
			return
		}
		nextPRs, removed := filter(activeNow, pendingNow)
		if !removed {
			return
		}
		if err := writeMonitorSetting(ctx, tx, s.snapshotLocked(s.monitor.teamSubs, nextPRs), nowMS); err != nil {
			_ = tx.fail(err)
			return
		}
		if err := tx.Commit(); err != nil {
			return
		}
		s.monitor.prSubs = nextPRs
		return
	}
	activeNow, err := s.activeSessionLifetimes(ctx)
	if err != nil {
		return
	}
	pendingNow, err := s.pendingCycleRequesterLifetimes(ctx)
	if err != nil {
		return
	}
	if nextPRs, removed := filter(activeNow, pendingNow); removed {
		s.monitor.prSubs = nextPRs
	}
}

func isActiveMonitorSubscriberTx(ctx context.Context, q querier, k Key, token string, nowMS int64) bool {
	if token == "" {
		return false
	}
	var curToken string
	err := q.QueryRowContext(ctx, `SELECT lifetime_token FROM sessions WHERE family=? AND id=? AND retired_at=0 AND expires_at>?`,
		k.Family, k.ID, nowMS).Scan(&curToken)
	return err == nil && curToken == token
}

func (s *Store) isActiveMonitorSubscriber(ctx context.Context, k Key, token string) bool {
	return isActiveMonitorSubscriberTx(ctx, s.db, k, token, s.now().UnixMilli())
}

func (s *Store) deliverPRFetchError(ctx context.Context, now time.Time, k prMonitorKey, sub *prMonitorSub) {
	s.monitor.mu.Lock()
	defer s.monitor.mu.Unlock()

	if s.monitor.prSubs[k] != sub || sub.fetchErrorNotified {
		return
	}
	if !s.isActiveMonitorSubscriber(ctx, k.subscriber, sub.lifetimeToken) {
		return
	}
	if !kindAllowed(sub.kinds, paneAlertPRError) {
		sub.fetchErrorNotified = true
		return
	}
	body := fmt.Sprintf("PR update [%s] for %s#%d: GitHub fetch failed; check gh availability, authentication, and PR target",
		paneAlertPRError, k.repo, k.pr)
	if err := s.emitMonitorAlert(ctx, now, k.subscriber, body); err != nil {
		return
	}
	sub.fetchErrorNotified = true
}

func (s *Store) deliverPRUpdates(ctx context.Context, now time.Time, k prMonitorKey, sub *prMonitorSub, snap prSnapshot) {
	if s.deliverPRUpdatesLocked(ctx, now, k, sub, snap) {
		if !s.clearFixLoopsForPRTerminal(ctx, k.subscriber, k.repo, k.pr, snap) {
			s.enqueuePendingPRTerminalClear(pendingPRTerminalClear{
				caller:     k.subscriber,
				githubRepo: k.repo,
				pr:         k.pr,
				snap:       snap,
			})
		}
	}
}

func (s *Store) deliverPRUpdatesLocked(ctx context.Context, now time.Time, k prMonitorKey, sub *prMonitorSub, snap prSnapshot) bool {
	s.monitor.mu.Lock()
	defer s.monitor.mu.Unlock()

	if s.monitor.prSubs[k] != sub {
		return false
	}
	if !s.isActiveMonitorSubscriber(ctx, k.subscriber, sub.lifetimeToken) {
		return false
	}
	stateKey := fmt.Sprintf("%s|%t|%s", snap.State, snap.Merged, snap.HeadSHA)
	terminal := snap.State == "closed" || snap.Merged
	target := fmt.Sprintf("%s#%d", k.repo, k.pr)
	if ((sub.initialized && sub.stateKey != stateKey) || (!sub.initialized && terminal)) && kindAllowed(sub.kinds, paneAlertPRState) {
		body := fmt.Sprintf("PR update [%s] for %s: state=%s merged=%t head=%s",
			paneAlertPRState, target, snap.State, snap.Merged, snap.HeadSHA)
		if err := s.emitMonitorAlert(ctx, now, k.subscriber, body); err != nil {
			return false
		}
		sub.fetchErrorNotified = false
		sub.stateKey = stateKey
		sub.initialized = true
	}
	if terminal {
		nextPRs := make(map[prMonitorKey]*prMonitorSub, len(s.monitor.prSubs))
		for pk, ps := range s.monitor.prSubs {
			if pk == k {
				continue
			}
			nextPRs[pk] = ps
		}
		if s.monitor.subscriptionsLoaded {
			tx, err := s.begin(noAudit(ctx), ordinary)
			if err != nil {
				return false
			}
			defer tx.Rollback()
			if !isActiveMonitorSubscriberTx(ctx, tx, k.subscriber, sub.lifetimeToken, s.now().UnixMilli()) {
				return false
			}
			if err := writeMonitorSetting(ctx, tx, s.snapshotLocked(s.monitor.teamSubs, nextPRs), s.now().UnixMilli()); err != nil {
				_ = tx.fail(err)
				return false
			}
			if err := tx.Commit(); err != nil {
				return false
			}
		} else if !s.isActiveMonitorSubscriber(ctx, k.subscriber, sub.lifetimeToken) {
			return false
		}
		sub.fetchErrorNotified = false
		sub.stateKey = stateKey
		sub.initialized = true
		s.monitor.prSubs = nextPRs
		return true
	}
	if sub.initialized && snap.ChecksDigest != "" && snap.ChecksDigest != sub.checksDigest && kindAllowed(sub.kinds, paneAlertPRChecks) {
		body := fmt.Sprintf("PR update [%s] for %s: checks for %s: %s",
			paneAlertPRChecks, target, snap.HeadSHA, snap.ChecksSummary)
		if err := s.emitMonitorAlert(ctx, now, k.subscriber, body); err != nil {
			return false
		}
		sub.checksDigest = snap.ChecksDigest
	}
	if snap.ChecksDigest != "" {
		if slices.Contains(sub.kinds, paneAlertPRChecksSettled) {
			failureNotified := sub.checksFailureNotified
			settledNotified := sub.checksSettledNotified
			settledDigest := sub.checksSettledDigest
			if !sub.initialized || snap.HeadSHA != sub.checksHeadSHA {
				failureNotified = false
				settledNotified = false
				settledDigest = ""
			} else if !snap.ChecksSettled || snap.ChecksDigest != settledDigest {
				settledNotified = false
			}
			wantFailure := snap.ChecksHasFailure && !failureNotified
			wantSettled := snap.ChecksSettled && !settledNotified
			if wantFailure || wantSettled {
				reason := "checks settled"
				if wantFailure && !wantSettled {
					reason = "check failure"
				}
				body := fmt.Sprintf("PR update [%s] for %s: %s for %s: %s",
					paneAlertPRChecksSettled, target, reason, snap.HeadSHA, snap.ChecksSummary)
				if err := s.emitMonitorAlert(ctx, now, k.subscriber, body); err != nil {
					return false
				}
				if wantFailure {
					failureNotified = true
				}
				if wantSettled {
					settledNotified = true
					settledDigest = snap.ChecksDigest
				}
			}
			sub.checksHeadSHA = snap.HeadSHA
			sub.checksSettledDigest = settledDigest
			sub.checksFailureNotified = failureNotified
			sub.checksSettledNotified = settledNotified
		}
		sub.checksDigest = snap.ChecksDigest
	}
	sub.fetchErrorNotified = false
	sub.stateKey = stateKey
	sub.initialized = true
	return false
}

func fetchGitHubPR(ctx context.Context, repo string, pr int) (prSnapshot, error) {
	gh, err := platform.GitHubExecutable()
	if err != nil {
		return prSnapshot{}, err
	}
	callCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return readGitHubPR(repo, pr, func(args ...string) ([]byte, error) {
		return exec.CommandContext(callCtx, gh, args...).Output()
	})
}

func readGitHubPR(repo string, pr int, gh func(...string) ([]byte, error)) (prSnapshot, error) {
	if !validGitHubRepo(repo) || pr <= 0 {
		return prSnapshot{}, ErrInvalid
	}
	out, err := gh("api", fmt.Sprintf("repos/%s/pulls/%d", repo, pr))
	if err != nil {
		return prSnapshot{}, err
	}
	var pull struct {
		State    string `json:"state"`
		Merged   bool   `json:"merged"`
		MergedAt string `json:"merged_at"`
		Head     struct {
			SHA  string `json:"sha"`
			Ref  string `json:"ref"`
			Repo *struct {
				FullName string `json:"full_name"`
			} `json:"repo"`
		} `json:"head"`
		Base struct {
			Ref  string `json:"ref"`
			Repo *struct {
				FullName      string `json:"full_name"`
				DefaultBranch string `json:"default_branch"`
			} `json:"repo"`
		} `json:"base"`
	}
	if err := json.Unmarshal(out, &pull); err != nil {
		return prSnapshot{}, err
	}
	if (pull.State != "open" && pull.State != "closed") || !githubHeadPattern.MatchString(pull.Head.SHA) {
		return prSnapshot{}, ErrInvalid
	}
	headRepo := ""
	if pull.Head.Repo != nil {
		headRepo = strings.TrimSpace(pull.Head.Repo.FullName)
	}
	baseRepo := ""
	defaultBranch := ""
	if pull.Base.Repo != nil {
		baseRepo = strings.TrimSpace(pull.Base.Repo.FullName)
		defaultBranch = strings.TrimSpace(pull.Base.Repo.DefaultBranch)
	}
	var mergedAt int64
	if ts := strings.TrimSpace(pull.MergedAt); ts != "" {
		if parsed, parseErr := time.Parse(time.RFC3339, ts); parseErr == nil {
			mergedAt = parsed.UnixMilli()
		}
	}
	snap := prSnapshot{
		State:         pull.State,
		Merged:        pull.Merged,
		MergedAt:      mergedAt,
		HeadSHA:       pull.Head.SHA,
		HeadRef:       pull.Head.Ref,
		HeadRepo:      headRepo,
		BaseRef:       strings.TrimSpace(pull.Base.Ref),
		BaseRepo:      baseRepo,
		DefaultBranch: defaultBranch,
	}
	if snap.State == "closed" || snap.Merged {
		if snap.Merged && snap.BaseRef != "" && snap.BaseRef != snap.DefaultBranch {
			brOut, brErr := gh("api", fmt.Sprintf("repos/%s/branches/%s", repo, url.PathEscape(snap.BaseRef)))
			if brErr != nil {
				snap.BaseProtectedUnknown = true
			} else {
				var br struct {
					Protected bool `json:"protected"`
				}
				if json.Unmarshal(brOut, &br) != nil {
					snap.BaseProtectedUnknown = true
				} else {
					snap.BaseProtected = br.Protected
				}
			}
		}
		return snap, nil
	}
	out, err = gh("api", "--paginate", fmt.Sprintf("repos/%s/commits/%s/check-runs?per_page=100", repo, snap.HeadSHA))
	if err != nil {
		return snap, nil
	}
	dec := json.NewDecoder(bytes.NewReader(out))
	counts := map[string]int{}
	var parts []string
	var totalChecks, pendingChecks int
	var hasFailure bool
	for {
		var page struct {
			CheckRuns []struct {
				ID         int64  `json:"id"`
				Status     string `json:"status"`
				Conclusion string `json:"conclusion"`
			} `json:"check_runs"`
		}
		if err := dec.Decode(&page); err == io.EOF {
			break
		} else if err != nil || page.CheckRuns == nil {
			return snap, nil
		}
		for _, run := range page.CheckRuns {
			state := githubCheckState(run.Status, run.Conclusion)
			counts[state]++
			parts = append(parts, fmt.Sprintf("%d=%s", run.ID, state))
			totalChecks++
			if githubCheckFailure(state) {
				hasFailure = true
			}
			if githubCheckPending(state) {
				pendingChecks++
			}
		}
	}
	if dec.InputOffset() == 0 {
		return snap, nil
	}
	sort.Strings(parts)
	snap.ChecksDigest = paneDigest(snap.HeadSHA + "\n" + strings.Join(parts, "\n"))
	snap.ChecksHasFailure = hasFailure
	snap.ChecksSettled = totalChecks > 0 && pendingChecks == 0
	var summary []string
	for state, count := range counts {
		summary = append(summary, fmt.Sprintf("%s=%d", state, count))
	}
	sort.Strings(summary)
	snap.ChecksSummary = strings.Join(summary, ", ")
	if snap.ChecksSummary == "" {
		snap.ChecksSummary = "no checks"
	}
	return snap, nil
}

func githubCheckState(status, conclusion string) string {
	if conclusion != "" {
		switch conclusion {
		case "action_required", "cancelled", "failure", "neutral", "skipped", "stale", "success", "timed_out", "startup_failure":
			return conclusion
		default:
			return "unknown"
		}
	}
	switch status {
	case "completed", "in_progress", "pending", "queued", "requested", "waiting":
		return status
	default:
		return "unknown"
	}
}

func githubCheckFailure(state string) bool {
	switch state {
	case "action_required", "cancelled", "failure", "startup_failure", "timed_out":
		return true
	default:
		return false
	}
}

func githubCheckPending(state string) bool {
	switch state {
	case "in_progress", "pending", "queued", "requested", "waiting", "unknown":
		return true
	default:
		return false
	}
}
