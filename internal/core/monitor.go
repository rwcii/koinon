package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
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
)

var validGitHubRepo = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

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
	Mergeable     string
	ChecksSummary string
	ChecksDigest  string
}

// monitorState holds in-memory team and PR/CI push subscriptions tied to active sessions.
type monitorState struct {
	mu       sync.Mutex
	teamSubs map[string]Key
	prSubs   map[prMonitorKey]*prMonitorSub
	fetchPR  func(ctx context.Context, repo string, pr int) (prSnapshot, error)
}

// familyHasPermissionHook reports whether family's native hook reports permission waits
// directly to the daemon (hooks-first path); other families use the pane-watcher fallback.
func familyHasPermissionHook(family string) bool {
	return family == "claude"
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
			s.monitor.mu.Lock()
			if s.monitor.teamSubs == nil {
				s.monitor.teamSubs = map[string]Key{}
			}
			if req.Action == "start" {
				s.monitor.teamSubs[session.Repository] = req.Caller
			} else if s.monitor.teamSubs[session.Repository] == req.Caller {
				delete(s.monitor.teamSubs, session.Repository)
			}
			s.monitor.mu.Unlock()
		case "pr":
			if !validGitHubRepo.MatchString(req.Repo) || req.PR <= 0 {
				return MonitorResult{}, ErrInvalid
			}
			k := prMonitorKey{subscriber: req.Caller, repo: req.Repo, pr: req.PR}
			s.monitor.mu.Lock()
			if s.monitor.prSubs == nil {
				s.monitor.prSubs = map[prMonitorKey]*prMonitorSub{}
			}
			if req.Action == "start" {
				if _, exists := s.monitor.prSubs[k]; !exists {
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
	for repo, sub := range s.monitor.teamSubs {
		if sub == caller {
			result.TeamRepositories = append(result.TeamRepositories, repo)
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

func (s *Store) teamMonitorRecipient(ctx context.Context, repo string) (Key, bool) {
	s.monitor.mu.Lock()
	sub, ok := s.monitor.teamSubs[repo]
	s.monitor.mu.Unlock()
	if !ok {
		return Key{}, false
	}
	nowMS := s.now().UnixMilli()
	session, err := scanSession(s.db.QueryRowContext(ctx, sessionQuery+` WHERE s.family=? AND s.id=?`, sub.Family, sub.ID), nowMS)
	if err != nil || session.State != "active" {
		s.monitor.mu.Lock()
		if s.monitor.teamSubs[repo] == sub {
			delete(s.monitor.teamSubs, repo)
		}
		s.monitor.mu.Unlock()
		return Key{}, false
	}
	return sub, true
}

// onObservationMonitor emits event-driven member_idle and context_limit push alerts
// when a watched team member transitions busy->idle or crosses its context threshold (#892).
func (s *Store) onObservationMonitor(ctx context.Context, session Session, prevActivity string, o Observation) {
	if session.Repository == "" {
		return
	}
	recipient, ok := s.paneAlertRecipient(ctx, session.Repository)
	if !ok {
		return
	}
	member := watchedMember{
		key:        Key{Family: session.Family, ID: session.ID},
		peer:       session.Name,
		address:    session.Address,
		holdsAddr:  session.HoldsAddress,
		repository: session.Repository,
	}
	if isPaneAlertRecipient(member, recipient) {
		return
	}
	now := s.now()
	if o.Activity != nil {
		if prevActivity == "busy" && o.Activity.State == "idle" {
			digest := paneDigest(fmt.Sprintf("%s:idle:%d", member.key.ID, o.Activity.At))
			if s.claimPaneAlert(member.key, paneAlertMemberIdle, digest) {
				_ = s.emitPaneAlert(ctx, now, recipient, member, paneAlertMemberIdle, digest, "member transitioned from busy to idle")
			}
		} else if o.Activity.State == "busy" {
			s.clearPaneAlert(member.key, paneAlertMemberIdle)
		}
	}
	if o.Context != nil && !s.activeCycleMembers(ctx)[member.key] {
		threshold := s.familyContextPolicy(session.Family).Threshold
		if enables, err := s.contextEnables(ctx); err == nil {
			if en, ok := enables[member.key]; ok && en.Threshold > 0 {
				threshold = en.Threshold
			}
		}
		reached := false
		summary := ""
		if o.Context.UsedPercent != nil && *o.Context.UsedPercent >= float64(threshold) {
			reached = true
			summary = fmt.Sprintf("context usage reached %.1f%% (threshold %d%%)", *o.Context.UsedPercent, threshold)
		} else if o.Context.UsedTokens != nil && o.Context.LimitTokens != nil && *o.Context.LimitTokens > 0 {
			pct := 100 * float64(*o.Context.UsedTokens) / float64(*o.Context.LimitTokens)
			if pct >= float64(threshold) {
				reached = true
				summary = fmt.Sprintf("context usage reached %.1f%% (%d/%d tokens, threshold %d%%)",
					pct, *o.Context.UsedTokens, *o.Context.LimitTokens, threshold)
			}
		}
		if reached {
			epoch := o.Context.Epoch
			if epoch == "" {
				epoch = strconv.FormatInt(threshold, 10)
			}
			digest := paneDigest("context_limit:" + epoch)
			if s.claimPaneAlert(member.key, paneAlertContextLimit, digest) {
				_ = s.emitPaneAlert(ctx, now, recipient, member, paneAlertContextLimit, digest, summary)
			}
		} else {
			s.clearPaneAlert(member.key, paneAlertContextLimit)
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
	keys := make([]prMonitorKey, 0, len(s.monitor.prSubs))
	for k := range s.monitor.prSubs {
		keys = append(keys, k)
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
	now := s.now()
	for _, k := range keys {
		if !active[k.subscriber] {
			s.monitor.mu.Lock()
			delete(s.monitor.prSubs, k)
			s.monitor.mu.Unlock()
			continue
		}
		snap, err := fetch(ctx, k.repo, k.pr)
		if err != nil {
			continue
		}
		stateKey := fmt.Sprintf("%s|merged=%t|head=%s|mergeable=%s", snap.State, snap.Merged, snap.HeadSHA, snap.Mergeable)
		terminal := snap.Merged || strings.EqualFold(snap.State, "closed")

		var emitState, emitChecks bool
		s.monitor.mu.Lock()
		sub, exists := s.monitor.prSubs[k]
		if exists {
			if !sub.initialized {
				sub.initialized = true
				sub.stateKey = stateKey
				sub.checksDigest = snap.ChecksDigest
				if terminal {
					emitState = true
				}
			} else {
				if sub.stateKey != stateKey {
					sub.stateKey = stateKey
					emitState = true
				}
				if snap.ChecksDigest != "" && sub.checksDigest != snap.ChecksDigest {
					sub.checksDigest = snap.ChecksDigest
					emitChecks = true
				}
			}
			if terminal {
				delete(s.monitor.prSubs, k)
			}
		}
		s.monitor.mu.Unlock()

		member := watchedMember{
			key:  Key{Family: "github", ID: fmt.Sprintf("%s#%d", k.repo, k.pr)},
			peer: fmt.Sprintf("%s#%d", k.repo, k.pr),
			pane: "pr",
		}
		if emitState {
			excerpt := fmt.Sprintf("PR %s#%d state=%s merged=%t head=%s mergeable=%s",
				k.repo, k.pr, snap.State, snap.Merged, snap.HeadSHA, snap.Mergeable)
			_ = s.emitPaneAlert(ctx, now, k.subscriber, member, paneAlertPRState, paneDigest(stateKey), excerpt)
		}
		if emitChecks {
			excerpt := fmt.Sprintf("PR %s#%d (%s) checks updated: %s", k.repo, k.pr, snap.HeadSHA, snap.ChecksSummary)
			_ = s.emitPaneAlert(ctx, now, k.subscriber, member, paneAlertPRChecks, snap.ChecksDigest, excerpt)
		}
	}
}

func fetchGitHubPR(ctx context.Context, repo string, pr int) (prSnapshot, error) {
	gh, err := platform.GitHubExecutable()
	if err != nil {
		return prSnapshot{}, err
	}
	callCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(callCtx, gh, "api", fmt.Sprintf("repos/%s/pulls/%d", repo, pr)).Output()
	if err != nil {
		return prSnapshot{}, err
	}
	var pull struct {
		State          string `json:"state"`
		Merged         bool   `json:"merged"`
		MergeableState string `json:"mergeable_state"`
		Head           struct {
			SHA string `json:"sha"`
		} `json:"head"`
	}
	if err := json.Unmarshal(out, &pull); err != nil {
		return prSnapshot{}, err
	}
	snap := prSnapshot{
		State:     pull.State,
		Merged:    pull.Merged,
		HeadSHA:   pull.Head.SHA,
		Mergeable: pull.MergeableState,
	}
	if pull.Head.SHA != "" {
		checksOut, err := exec.CommandContext(callCtx, gh, "api", fmt.Sprintf("repos/%s/commits/%s/check-runs", repo, pull.Head.SHA)).Output()
		if err == nil {
			var runs struct {
				CheckRuns []struct {
					Name       string `json:"name"`
					Status     string `json:"status"`
					Conclusion string `json:"conclusion"`
				} `json:"check_runs"`
			}
			if json.Unmarshal(checksOut, &runs) == nil && len(runs.CheckRuns) > 0 {
				var parts []string
				for _, run := range runs.CheckRuns {
					state := run.Conclusion
					if state == "" {
						state = run.Status
					}
					parts = append(parts, run.Name+"="+state)
				}
				sort.Strings(parts)
				snap.ChecksSummary = strings.Join(parts, ", ")
				sum := sha256.Sum256([]byte(pull.Head.SHA + "\n" + snap.ChecksSummary))
				snap.ChecksDigest = hex.EncodeToString(sum[:])
			}
		}
	}
	return snap, nil
}
