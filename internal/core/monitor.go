package core

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rwcii/koinon/internal/platform"
)

const (
	paneAlertMemberIdle   = "member_idle"
	paneAlertContextLimit = "context_limit"
	paneAlertPRState      = "pr_state"
	paneAlertPRChecks     = "pr_checks"
	paneAlertPRError      = "pr_error"

	monitorSubscriptionsSetting = "monitor.subscriptions.v1"
	monitorLifetimePrefix       = "monitor.lifetime:"

	githubMonitorInterval = 30 * time.Second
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

// MonitorRequest manages a session's push-monitor subscriptions (#892).
type MonitorRequest struct {
	Caller Key    `json:"caller"`
	Action string `json:"action"` // start, stop, list
	Kind   string `json:"kind,omitempty"`
	Repo   string `json:"repo,omitempty"`
	PR     int    `json:"pr,omitempty"`
}

// PRMonitorEntry describes one active PR/CI push subscription.
type PRMonitorEntry struct {
	Repo string `json:"repo"`
	PR   int    `json:"pr"`
}

// MonitorResult reports a session's active push-monitor subscriptions.
type MonitorResult struct {
	TeamRepositories []string         `json:"team_repositories"`
	PRs              []PRMonitorEntry `json:"prs"`
}

type prMonitorKey struct {
	subscriber Key
	repo       string
	pr         int
}

type prMonitorSub struct {
	lifetime           int64
	initialized        bool
	stateKey           string
	checksDigest       string
	fetchErrorNotified bool
}

type prSnapshot struct {
	State         string
	Merged        bool
	HeadSHA       string
	ChecksSummary string
	ChecksDigest  string
}

// teamMonitorKey identifies one session's team alert subscription in a repository.
type teamMonitorKey struct {
	subscriber Key
	repo       string
}

type persistedTeamMonitor struct {
	Subscriber Key    `json:"subscriber"`
	Repo       string `json:"repo"`
	Lifetime   int64  `json:"lifetime,omitempty"`
}

type persistedPRMonitor struct {
	Subscriber Key    `json:"subscriber"`
	Repo       string `json:"repo"`
	PR         int    `json:"pr"`
	Lifetime   int64  `json:"lifetime,omitempty"`
}

type persistedMonitorSubscriptions struct {
	Team []persistedTeamMonitor `json:"team,omitempty"`
	PR   []persistedPRMonitor   `json:"pr,omitempty"`
}

// monitorState holds team and PR/CI push subscriptions tied to active session lifetimes
// and mirrored in the daemon store so active subscriptions survive a daemon restart.
type monitorState struct {
	mu       sync.Mutex
	teamSubs map[teamMonitorKey]int64
	prSubs   map[prMonitorKey]*prMonitorSub
	fetchPR  func(ctx context.Context, repo string, pr int) (prSnapshot, error)
}

func monitorLifetimeKey(k Key) string {
	return monitorLifetimePrefix + k.Family + ":" + k.ID
}

func parseMonitorLifetimeKey(name string) (Key, bool) {
	rest, ok := strings.CutPrefix(name, monitorLifetimePrefix)
	if !ok {
		return Key{}, false
	}
	family, id, ok := strings.Cut(rest, ":")
	if !ok || family == "" || id == "" {
		return Key{}, false
	}
	return Key{Family: family, ID: id}, true
}

func normalizeMonitorLifetime(v int64) int64 {
	if v <= 0 {
		return 1
	}
	return v
}

func bumpMonitorLifetimeTx(ctx context.Context, tx *sql.Tx, k Key, nowMS int64) (int64, error) {
	var raw string
	cur := int64(1)
	err := tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorLifetimeKey(k)).Scan(&raw)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return 0, err
	default:
		if parsed, parseErr := strconv.ParseInt(raw, 10, 64); parseErr == nil {
			cur = normalizeMonitorLifetime(parsed)
		}
	}
	next := cur + 1
	if _, err := tx.ExecContext(ctx, `INSERT INTO settings(name,value,updated_at) VALUES(?,?,?)
		ON CONFLICT(name) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`,
		monitorLifetimeKey(k), strconv.FormatInt(next, 10), nowMS); err != nil {
		return 0, err
	}
	return next, nil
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
	if err := json.Unmarshal([]byte(raw), &saved); err != nil {
		return err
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
	data, err := json.Marshal(persistedMonitorSubscriptions{Team: team, PR: prs})
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO settings(name,value,updated_at) VALUES(?,?,?)
		ON CONFLICT(name) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`,
		monitorSubscriptionsSetting, string(data), nowMS)
	return err
}

func (s *Store) monitorLifetime(ctx context.Context, k Key) (int64, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorLifetimeKey(k)).Scan(&raw)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return 1, nil
	case err != nil:
		return 0, err
	default:
		parsed, parseErr := strconv.ParseInt(raw, 10, 64)
		if parseErr != nil {
			return 1, nil
		}
		return normalizeMonitorLifetime(parsed), nil
	}
}

func (s *Store) monitorLifetimes(ctx context.Context) (map[Key]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name, value FROM settings WHERE name LIKE ?`, monitorLifetimePrefix+"%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[Key]int64{}
	for rows.Next() {
		var name, raw string
		if err := rows.Scan(&name, &raw); err != nil {
			return nil, err
		}
		k, ok := parseMonitorLifetimeKey(name)
		if !ok {
			continue
		}
		if parsed, parseErr := strconv.ParseInt(raw, 10, 64); parseErr == nil {
			out[k] = normalizeMonitorLifetime(parsed)
		}
	}
	return out, rows.Err()
}

func (s *Store) pruneMonitorMemoryForSession(k Key, keepRepo string, minLifetime int64, dropAll bool) {
	s.monitor.mu.Lock()
	defer s.monitor.mu.Unlock()
	for tk, life := range s.monitor.teamSubs {
		if tk.subscriber != k {
			continue
		}
		if (dropAll && normalizeMonitorLifetime(life) < minLifetime) || (!dropAll && tk.repo != keepRepo) {
			delete(s.monitor.teamSubs, tk)
		}
	}
	if dropAll {
		for pk, sub := range s.monitor.prSubs {
			if pk.subscriber == k && normalizeMonitorLifetime(sub.lifetime) < minLifetime {
				delete(s.monitor.prSubs, pk)
			}
		}
	}
}

func buildMonitorSnapshot(team map[teamMonitorKey]int64, prs map[prMonitorKey]*prMonitorSub) persistedMonitorSubscriptions {
	var out persistedMonitorSubscriptions
	for k, life := range team {
		out.Team = append(out.Team, persistedTeamMonitor{
			Subscriber: k.subscriber,
			Repo:       k.repo,
			Lifetime:   normalizeMonitorLifetime(life),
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
			Subscriber: k.subscriber,
			Repo:       k.repo,
			PR:         k.pr,
			Lifetime:   normalizeMonitorLifetime(sub.lifetime),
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

func (s *Store) writeMonitorSubscriptionsLocked(ctx context.Context, payload persistedMonitorSubscriptions) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO settings(name,value,updated_at) VALUES(?,?,?)
		ON CONFLICT(name) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`,
		monitorSubscriptionsSetting, string(data), s.now().UnixMilli())
	return err
}

func (s *Store) restoreMonitorSubscriptions(ctx context.Context) error {
	s.monitor.mu.Lock()
	defer s.monitor.mu.Unlock()

	var data string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name=?`, monitorSubscriptionsSetting).Scan(&data)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil
	case err != nil:
		return err
	}
	var saved persistedMonitorSubscriptions
	if err := json.Unmarshal([]byte(data), &saved); err != nil {
		return err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT family,id,repository FROM sessions WHERE retired_at=0 AND expires_at>?`, s.now().UnixMilli())
	if err != nil {
		return err
	}
	defer rows.Close()
	activeRepos := map[Key]string{}
	for rows.Next() {
		var k Key
		var repo string
		if err := rows.Scan(&k.Family, &k.ID, &repo); err != nil {
			return err
		}
		activeRepos[k] = repo
	}
	if err := rows.Err(); err != nil {
		return err
	}
	lifetimes, err := s.monitorLifetimes(ctx)
	if err != nil {
		return err
	}

	teamSubs := map[teamMonitorKey]int64{}
	prSubs := map[prMonitorKey]*prMonitorSub{}
	watched := map[PRMonitorEntry]struct{}{}
	pruned := false

	for _, entry := range saved.Team {
		repo, ok := activeRepos[entry.Subscriber]
		curGen := normalizeMonitorLifetime(lifetimes[entry.Subscriber])
		if !ok || entry.Repo == "" || repo != entry.Repo || normalizeMonitorLifetime(entry.Lifetime) != curGen {
			pruned = true
			continue
		}
		teamSubs[teamMonitorKey{subscriber: entry.Subscriber, repo: entry.Repo}] = curGen
	}
	for _, entry := range saved.PR {
		curGen := normalizeMonitorLifetime(lifetimes[entry.Subscriber])
		if _, ok := activeRepos[entry.Subscriber]; !ok || !validGitHubRepo(entry.Repo) || entry.PR <= 0 || normalizeMonitorLifetime(entry.Lifetime) != curGen {
			pruned = true
			continue
		}
		k := prMonitorKey{subscriber: entry.Subscriber, repo: strings.ToLower(entry.Repo), pr: entry.PR}
		target := PRMonitorEntry{Repo: k.repo, PR: k.pr}
		if _, shared := watched[target]; !shared && len(watched) >= maxPRSubscriptions {
			pruned = true
			continue
		}
		watched[target] = struct{}{}
		prSubs[k] = &prMonitorSub{lifetime: curGen}
	}

	if pruned {
		if err := s.writeMonitorSubscriptionsLocked(ctx, buildMonitorSnapshot(teamSubs, prSubs)); err != nil {
			return err
		}
	}
	s.monitor.teamSubs = teamSubs
	s.monitor.prSubs = prSubs
	return nil
}

// MonitorManage starts, stops, or lists a session's team and PR/CI push subscriptions (#892).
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
	lifetime, err := s.monitorLifetime(ctx, req.Caller)
	if err != nil {
		return MonitorResult{}, err
	}
	switch req.Action {
	case "start", "stop":
		switch req.Kind {
		case "team":
			if session.Repository == "" {
				return MonitorResult{}, Refusal{Code: "no_repository", Message: "team monitoring requires a session registered in a repository"}
			}
			k := teamMonitorKey{subscriber: req.Caller, repo: session.Repository}
			if req.Action == "start" {
				if existing, ok := s.monitor.teamSubs[k]; !ok || normalizeMonitorLifetime(existing) != lifetime {
					nextTeam := make(map[teamMonitorKey]int64, len(s.monitor.teamSubs)+1)
					for tk, life := range s.monitor.teamSubs {
						if tk.subscriber == req.Caller && (normalizeMonitorLifetime(life) != lifetime || tk.repo != session.Repository) {
							continue
						}
						nextTeam[tk] = life
					}
					nextTeam[k] = lifetime
					if err := s.writeMonitorSubscriptionsLocked(ctx, buildMonitorSnapshot(nextTeam, s.monitor.prSubs)); err != nil {
						return MonitorResult{}, err
					}
					s.monitor.teamSubs = nextTeam
				}
			} else {
				if _, ok := s.monitor.teamSubs[k]; ok {
					nextTeam := make(map[teamMonitorKey]int64, len(s.monitor.teamSubs))
					for tk, life := range s.monitor.teamSubs {
						if tk == k {
							continue
						}
						nextTeam[tk] = life
					}
					if err := s.writeMonitorSubscriptionsLocked(ctx, buildMonitorSnapshot(nextTeam, s.monitor.prSubs)); err != nil {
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
				if existing, ok := s.monitor.prSubs[k]; !ok || normalizeMonitorLifetime(existing.lifetime) != lifetime {
					watched := make(map[PRMonitorEntry]struct{}, len(s.monitor.prSubs))
					for existingKey, existingSub := range s.monitor.prSubs {
						if existingKey.subscriber == req.Caller && normalizeMonitorLifetime(existingSub.lifetime) != lifetime {
							continue
						}
						watched[PRMonitorEntry{Repo: existingKey.repo, PR: existingKey.pr}] = struct{}{}
					}
					target := PRMonitorEntry{Repo: k.repo, PR: k.pr}
					if _, shared := watched[target]; !shared && len(watched) >= maxPRSubscriptions {
						return MonitorResult{}, Refusal{Code: "pr_monitor_limit", Message: "stop an existing PR monitor before starting another"}
					}
					nextPRs := make(map[prMonitorKey]*prMonitorSub, len(s.monitor.prSubs)+1)
					for pk, sub := range s.monitor.prSubs {
						if pk.subscriber == req.Caller && normalizeMonitorLifetime(sub.lifetime) != lifetime {
							continue
						}
						nextPRs[pk] = sub
					}
					nextPRs[k] = &prMonitorSub{lifetime: lifetime}
					if err := s.writeMonitorSubscriptionsLocked(ctx, buildMonitorSnapshot(s.monitor.teamSubs, nextPRs)); err != nil {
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
					if err := s.writeMonitorSubscriptionsLocked(ctx, buildMonitorSnapshot(s.monitor.teamSubs, nextPRs)); err != nil {
						return MonitorResult{}, err
					}
					s.monitor.prSubs = nextPRs
				}
			}
		default:
			return MonitorResult{}, ErrInvalid
		}
	case "list":
		if req.Kind != "" && req.Kind != "team" && req.Kind != "pr" {
			return MonitorResult{}, ErrInvalid
		}
	default:
		return MonitorResult{}, ErrInvalid
	}
	return s.monitorListLocked(req.Caller, session.Repository, lifetime), nil
}

func (s *Store) monitorListLocked(caller Key, repo string, lifetime int64) MonitorResult {
	result := MonitorResult{TeamRepositories: []string{}, PRs: []PRMonitorEntry{}}
	for k, life := range s.monitor.teamSubs {
		if k.subscriber == caller && (lifetime == 0 || normalizeMonitorLifetime(life) == lifetime) && (repo == "" || k.repo == repo) {
			result.TeamRepositories = append(result.TeamRepositories, k.repo)
		}
	}
	sort.Strings(result.TeamRepositories)
	for k, sub := range s.monitor.prSubs {
		if k.subscriber == caller && (lifetime == 0 || normalizeMonitorLifetime(sub.lifetime) == lifetime) {
			result.PRs = append(result.PRs, PRMonitorEntry{Repo: k.repo, PR: k.pr})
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
	return s.monitorListLocked(caller, "", 0)
}

func (s *Store) teamMonitorRecipients(ctx context.Context, repo string) []Key {
	type teamCandidate struct {
		sub      Key
		lifetime int64
	}
	s.monitor.mu.Lock()
	var subs []teamCandidate
	for k, life := range s.monitor.teamSubs {
		if k.repo == repo {
			subs = append(subs, teamCandidate{sub: k.subscriber, lifetime: normalizeMonitorLifetime(life)})
		}
	}
	s.monitor.mu.Unlock()
	if len(subs) == 0 {
		return nil
	}
	slices.SortFunc(subs, func(a, b teamCandidate) int {
		if a.sub.Family != b.sub.Family {
			return strings.Compare(a.sub.Family, b.sub.Family)
		}
		return strings.Compare(a.sub.ID, b.sub.ID)
	})
	nowMS := s.now().UnixMilli()
	var active []Key
	var stale []teamCandidate
	for _, cand := range subs {
		session, err := scanSession(s.db.QueryRowContext(ctx, sessionQuery+` WHERE s.family=? AND s.id=?`, cand.sub.Family, cand.sub.ID), nowMS)
		if err != nil || session.State != "active" || session.Repository != repo {
			stale = append(stale, cand)
			continue
		}
		curGen, err := s.monitorLifetime(ctx, cand.sub)
		if err != nil || curGen != cand.lifetime {
			stale = append(stale, cand)
			continue
		}
		active = append(active, cand.sub)
	}
	if len(stale) > 0 {
		s.monitor.mu.Lock()
		nextTeam := make(map[teamMonitorKey]int64, len(s.monitor.teamSubs))
		for k, life := range s.monitor.teamSubs {
			nextTeam[k] = life
		}
		removed := false
		for _, cand := range stale {
			k := teamMonitorKey{subscriber: cand.sub, repo: repo}
			if cur, exists := nextTeam[k]; exists && normalizeMonitorLifetime(cur) == cand.lifetime {
				delete(nextTeam, k)
				removed = true
			}
		}
		if removed {
			if err := s.writeMonitorSubscriptionsLocked(ctx, buildMonitorSnapshot(nextTeam, s.monitor.prSubs)); err == nil {
				s.monitor.teamSubs = nextTeam
			}
		}
		s.monitor.mu.Unlock()
	}
	return active
}

// onObservationMonitor emits event-driven member_idle and context_limit push alerts
// when a watched team member transitions busy->idle or crosses its context threshold (#892).
func (s *Store) onObservationMonitor(ctx context.Context, session Session, prevActivity string, o Observation) {
	if session.Repository == "" {
		return
	}
	recipients := s.paneAlertRecipients(ctx, session.Repository)
	if len(recipients) == 0 {
		return
	}
	member := watchedMember{
		key:        Key{Family: session.Family, ID: session.ID},
		peer:       session.Name,
		address:    session.Address,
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
		if o.Activity != nil {
			s.updateMemberIdleAlert(ctx, now, recipient, member, prevActivity, *o.Activity)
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
	active, err := s.activeKeys(ctx)
	if err != nil {
		return
	}
	lifetimes, err := s.monitorLifetimes(ctx)
	if err != nil {
		return
	}
	type fetchOutcome struct {
		snap prSnapshot
		err  error
	}
	type stalePR struct {
		key prMonitorKey
		sub *prMonitorSub
	}
	fetched := make(map[PRMonitorEntry]fetchOutcome)
	now := s.now()
	var stale []stalePR
	for k, sub := range subscriptions {
		curGen := normalizeMonitorLifetime(lifetimes[k.subscriber])
		if !active[k.subscriber] || normalizeMonitorLifetime(sub.lifetime) != curGen {
			stale = append(stale, stalePR{key: k, sub: sub})
			continue
		}
		target := PRMonitorEntry{Repo: k.repo, PR: k.pr}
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
		s.monitor.mu.Lock()
		nextPRs := make(map[prMonitorKey]*prMonitorSub, len(s.monitor.prSubs))
		for k, sub := range s.monitor.prSubs {
			nextPRs[k] = sub
		}
		removed := false
		for _, item := range stale {
			if nextPRs[item.key] == item.sub {
				delete(nextPRs, item.key)
				removed = true
			}
		}
		if removed {
			if err := s.writeMonitorSubscriptionsLocked(ctx, buildMonitorSnapshot(s.monitor.teamSubs, nextPRs)); err == nil {
				s.monitor.prSubs = nextPRs
			}
		}
		s.monitor.mu.Unlock()
	}
}

func (s *Store) deliverPRFetchError(ctx context.Context, now time.Time, k prMonitorKey, sub *prMonitorSub) {
	s.monitor.mu.Lock()
	defer s.monitor.mu.Unlock()

	if s.monitor.prSubs[k] != sub || sub.fetchErrorNotified {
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
	s.monitor.mu.Lock()
	defer s.monitor.mu.Unlock()

	if s.monitor.prSubs[k] != sub {
		return
	}
	sub.fetchErrorNotified = false
	stateKey := fmt.Sprintf("%s|%t|%s", snap.State, snap.Merged, snap.HeadSHA)
	terminal := snap.State == "closed" || snap.Merged
	target := fmt.Sprintf("%s#%d", k.repo, k.pr)
	if (sub.initialized && sub.stateKey != stateKey) || (!sub.initialized && terminal) {
		body := fmt.Sprintf("PR update [%s] for %s: state=%s merged=%t head=%s",
			paneAlertPRState, target, snap.State, snap.Merged, snap.HeadSHA)
		if err := s.emitMonitorAlert(ctx, now, k.subscriber, body); err != nil {
			return
		}
	}
	sub.stateKey = stateKey
	if terminal {
		nextPRs := make(map[prMonitorKey]*prMonitorSub, len(s.monitor.prSubs))
		for pk, ps := range s.monitor.prSubs {
			if pk == k {
				continue
			}
			nextPRs[pk] = ps
		}
		if err := s.writeMonitorSubscriptionsLocked(ctx, buildMonitorSnapshot(s.monitor.teamSubs, nextPRs)); err == nil {
			s.monitor.prSubs = nextPRs
		}
		return
	}
	if sub.initialized && snap.ChecksDigest != "" && snap.ChecksDigest != sub.checksDigest {
		body := fmt.Sprintf("PR update [%s] for %s: checks for %s: %s",
			paneAlertPRChecks, target, snap.HeadSHA, snap.ChecksSummary)
		if err := s.emitMonitorAlert(ctx, now, k.subscriber, body); err != nil {
			return
		}
	}
	if snap.ChecksDigest != "" {
		sub.checksDigest = snap.ChecksDigest
	}
	sub.initialized = true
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
		State  string `json:"state"`
		Merged bool   `json:"merged"`
		Head   struct {
			SHA string `json:"sha"`
		} `json:"head"`
	}
	if err := json.Unmarshal(out, &pull); err != nil {
		return prSnapshot{}, err
	}
	if (pull.State != "open" && pull.State != "closed") || !githubHeadPattern.MatchString(pull.Head.SHA) {
		return prSnapshot{}, ErrInvalid
	}
	snap := prSnapshot{State: pull.State, Merged: pull.Merged, HeadSHA: pull.Head.SHA}
	if snap.State == "closed" || snap.Merged {
		return snap, nil
	}
	out, err = gh("api", "--paginate", fmt.Sprintf("repos/%s/commits/%s/check-runs?per_page=100", repo, snap.HeadSHA))
	if err != nil {
		return snap, nil
	}
	dec := json.NewDecoder(bytes.NewReader(out))
	counts := map[string]int{}
	var parts []string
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
		}
	}
	if dec.InputOffset() == 0 {
		return snap, nil
	}
	sort.Strings(parts)
	snap.ChecksDigest = paneDigest(snap.HeadSHA + "\n" + strings.Join(parts, "\n"))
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
