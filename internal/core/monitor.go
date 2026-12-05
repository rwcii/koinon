package core

import (
	"bytes"
	"context"
	"encoding/json"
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
	initialized  bool
	stateKey     string
	checksDigest string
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

// monitorState holds in-memory team and PR/CI push subscriptions tied to active sessions.
type monitorState struct {
	mu       sync.Mutex
	teamSubs map[teamMonitorKey]struct{}
	prSubs   map[prMonitorKey]*prMonitorSub
	fetchPR  func(ctx context.Context, repo string, pr int) (prSnapshot, error)
}

// MonitorManage starts, stops, or lists a session's team and PR/CI push subscriptions (#892).
func (s *Store) MonitorManage(ctx context.Context, req MonitorRequest) (MonitorResult, error) {
	nowMS := s.now().UnixMilli()
	session, err := scanSession(s.db.QueryRowContext(ctx, sessionQuery+` WHERE s.family=? AND s.id=?`, req.Caller.Family, req.Caller.ID), nowMS)
	if err != nil {
		return MonitorResult{}, err
	}
	if session.State != "active" {
		return MonitorResult{}, ErrCallerInactive
	}
	switch req.Action {
	case "start", "stop":
		switch req.Kind {
		case "team":
			if session.Repository == "" {
				return MonitorResult{}, Refusal{Code: "no_repository", Message: "team monitoring requires a session registered in a repository"}
			}
			k := teamMonitorKey{subscriber: req.Caller, repo: session.Repository}
			s.monitor.mu.Lock()
			if s.monitor.teamSubs == nil {
				s.monitor.teamSubs = map[teamMonitorKey]struct{}{}
			}
			if req.Action == "start" {
				s.monitor.teamSubs[k] = struct{}{}
			} else {
				delete(s.monitor.teamSubs, k)
			}
			s.monitor.mu.Unlock()
		case "pr":
			if !validGitHubRepo(req.Repo) || req.PR <= 0 {
				return MonitorResult{}, ErrInvalid
			}
			k := prMonitorKey{subscriber: req.Caller, repo: strings.ToLower(req.Repo), pr: req.PR}
			s.monitor.mu.Lock()
			if s.monitor.prSubs == nil {
				s.monitor.prSubs = map[prMonitorKey]*prMonitorSub{}
			}
			if req.Action == "start" {
				if _, exists := s.monitor.prSubs[k]; !exists {
					watched := make(map[PRMonitorEntry]struct{}, len(s.monitor.prSubs))
					for existing := range s.monitor.prSubs {
						watched[PRMonitorEntry{Repo: existing.repo, PR: existing.pr}] = struct{}{}
					}
					target := PRMonitorEntry{Repo: k.repo, PR: k.pr}
					if _, shared := watched[target]; !shared && len(watched) >= maxPRSubscriptions {
						s.monitor.mu.Unlock()
						return MonitorResult{}, Refusal{Code: "pr_monitor_limit", Message: "stop an existing PR monitor before starting another"}
					}
					s.monitor.prSubs[k] = &prMonitorSub{}
				}
			} else {
				delete(s.monitor.prSubs, k)
			}
			s.monitor.mu.Unlock()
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
	return s.monitorListFor(req.Caller), nil
}

func (s *Store) monitorListFor(caller Key) MonitorResult {
	s.monitor.mu.Lock()
	defer s.monitor.mu.Unlock()
	result := MonitorResult{TeamRepositories: []string{}, PRs: []PRMonitorEntry{}}
	for k := range s.monitor.teamSubs {
		if k.subscriber == caller {
			result.TeamRepositories = append(result.TeamRepositories, k.repo)
		}
	}
	sort.Strings(result.TeamRepositories)
	for k := range s.monitor.prSubs {
		if k.subscriber == caller {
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

func (s *Store) teamMonitorRecipients(ctx context.Context, repo string) []Key {
	s.monitor.mu.Lock()
	var subs []Key
	for k := range s.monitor.teamSubs {
		if k.repo == repo {
			subs = append(subs, k.subscriber)
		}
	}
	s.monitor.mu.Unlock()
	if len(subs) == 0 {
		return nil
	}
	slices.SortFunc(subs, func(a, b Key) int {
		if a.Family != b.Family {
			return strings.Compare(a.Family, b.Family)
		}
		return strings.Compare(a.ID, b.ID)
	})
	nowMS := s.now().UnixMilli()
	var active []Key
	for _, sub := range subs {
		session, err := scanSession(s.db.QueryRowContext(ctx, sessionQuery+` WHERE s.family=? AND s.id=?`, sub.Family, sub.ID), nowMS)
		if err != nil || session.State != "active" {
			s.monitor.mu.Lock()
			delete(s.monitor.teamSubs, teamMonitorKey{subscriber: sub, repo: repo})
			s.monitor.mu.Unlock()
			continue
		}
		active = append(active, sub)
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
	type fetchOutcome struct {
		snap prSnapshot
		err  error
	}
	fetched := make(map[PRMonitorEntry]fetchOutcome)
	now := s.now()
	for k, sub := range subscriptions {
		if !active[k.subscriber] {
			s.monitor.mu.Lock()
			if s.monitor.prSubs[k] == sub {
				delete(s.monitor.prSubs, k)
			}
			s.monitor.mu.Unlock()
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
			continue
		}
		s.deliverPRUpdates(ctx, now, k, sub, outcome.snap)
	}
}

func (s *Store) deliverPRUpdates(ctx context.Context, now time.Time, k prMonitorKey, sub *prMonitorSub, snap prSnapshot) {
	s.monitor.mu.Lock()
	defer s.monitor.mu.Unlock()

	if s.monitor.prSubs[k] != sub {
		return
	}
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
		delete(s.monitor.prSubs, k)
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
