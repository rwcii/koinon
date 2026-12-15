package core

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"math"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	sprintDocMaxBytes      = 64 * 1024
	sprintGitMetaMaxBytes  = 1 << 20
	sprintDetailGitTimeout = 6 * time.Second
	sprintGitWaitDelay     = 500 * time.Millisecond
)

// teamsData is the /dashboard/teams view: either the repository-cohort index (Selected == nil)
// or one selected team's roster, sprint Kanban board, and read-only Git-tracked sprint explorer.
type teamsData struct {
	Teams        []teamSummary
	Selected     *teamDetail
	Status       string
	Search       string
	Counts       map[string]int
	ActiveHref   string
	InactiveHref string
	AllHref      string
	ClearHref    string
}

type teamSummary struct {
	Repository       string
	Label            string
	Href             string
	ActiveSessions   int
	WaitingDecisions int
	OpenWork         int
	FixLoopCount     int
	ActiveSprint     string
	Members          []teamMemberRow
}

type teamMemberRow struct {
	Name       string
	Address    string
	Family     string
	Role       string
	State      string
	ContextPct string
}

type teamDetail struct {
	Repository     string
	Label          string
	BackHref       string
	Members        []teamMemberRow
	Refs           []teamNavLink
	SelectedRef    string
	ResolvedCommit string
	Sprints        []teamNavLink
	SelectedSprint string
	GitHubRepo     string
	FixLoops       []FixLoopBadge
	Summary        []teamSummaryTile
	Steps          []teamStepItem
	Columns        []teamKanbanColumn
	Docs           []teamNavLink
	SelectedDoc    string
	DocContent     string
	DocTruncated   bool
}

type teamNavLink struct {
	Label   string
	Value   string
	Href    string
	Current bool
}

type teamSummaryTile struct {
	Label string
	Value string
	Note  string
}

type teamStepItem struct {
	No     string
	Name   string
	Status string
	Class  string // "done", "now", "you", ""
}

type teamKanbanColumn struct {
	ID    string // "you", "doing", "next", "later", "done"
	Title string
	Empty string
	Cards []teamKanbanCard
}

type teamKanbanLink struct {
	Label string
	Href  string
}

type teamKanbanCard struct {
	Col           string
	Tag           string
	Pill          string
	Title         string
	Note          string
	Owner         string
	Proposed      string
	DependsOn     string
	Href          string
	LinkLabel     string
	GitHubLinks   []teamKanbanLink
	DecisionLinks []teamKanbanLink
}

type sprintChunkSpec struct {
	ID        string
	Title     string
	Outcome   string
	Issues    string
	DependsOn string
	DocPath   string
	StatusCol string
}

type sprintBlob struct {
	Path string
	OID  string
}

type teamWorkRow struct {
	WorkID           string
	Title            string
	Lifecycle        string
	Outcome          string
	Owner            string // current active claim consumer, or ""
	ProposedAssignee string
	Blocker          string
	Checkpoint       string
	References       []string
}

func teamIndexHref(status, search string) string {
	q := url.Values{}
	if status != "" && status != "active" {
		q.Set("status", status)
	}
	if search != "" {
		q.Set("q", search)
	}
	if encoded := q.Encode(); encoded != "" {
		return "/dashboard/teams?" + encoded
	}
	return "/dashboard/teams"
}

func teamMatchesSearch(t teamSummary, query string) bool {
	if query == "" {
		return true
	}
	needle := strings.ToLower(query)
	if strings.Contains(strings.ToLower(t.Label), needle) ||
		strings.Contains(strings.ToLower(t.Repository), needle) ||
		strings.Contains(strings.ToLower(t.ActiveSprint), needle) {
		return true
	}
	for _, m := range t.Members {
		if strings.Contains(strings.ToLower(m.Name), needle) ||
			strings.Contains(strings.ToLower(m.Address), needle) ||
			strings.Contains(strings.ToLower(m.Role), needle) ||
			strings.Contains(strings.ToLower(m.Family), needle) {
			return true
		}
	}
	return false
}

func teamRepoLabel(repo string) string {
	clean := filepath.Clean(strings.TrimSpace(repo))
	if clean == "" || clean == "." || clean == "/" {
		return repo
	}
	if filepath.Base(clean) == ".git" {
		parent := filepath.Dir(clean)
		if base := filepath.Base(parent); base != "" && base != "." && base != "/" {
			return base
		}
	}
	return filepath.Base(clean)
}

func teamHref(repo, ref, sprint, doc string) string {
	q := url.Values{}
	if repo != "" {
		q.Set("repo", repo)
	}
	if ref != "" {
		q.Set("ref", ref)
	}
	if sprint != "" {
		q.Set("sprint", sprint)
	}
	if doc != "" {
		q.Set("doc", doc)
	}
	if encoded := q.Encode(); encoded != "" {
		return "/dashboard/teams?" + encoded
	}
	return "/dashboard/teams"
}

func (s *Store) dashboardTeams(ctx context.Context, q url.Values) (teamsData, error) {
	repos, membersByRepo, err := s.teamRepositoryCohorts(ctx)
	if err != nil {
		return teamsData{}, err
	}
	waitingByRepo, waitingCardsByRepo, err := s.teamWaitingDecisions(ctx)
	if err != nil {
		return teamsData{}, err
	}
	workByRepo, err := s.teamWorkItems(ctx)
	if err != nil {
		return teamsData{}, err
	}
	fixLoopsByRepo, err := s.teamFixLoops(ctx)
	if err != nil {
		return teamsData{}, err
	}

	repoSet := map[string]struct{}{}
	for _, r := range repos {
		repoSet[r] = struct{}{}
	}
	for r := range waitingByRepo {
		if r != "" {
			repoSet[r] = struct{}{}
		}
	}
	for r := range workByRepo {
		if r != "" {
			repoSet[r] = struct{}{}
		}
	}
	for r := range fixLoopsByRepo {
		if r != "" {
			repoSet[r] = struct{}{}
		}
	}

	selectedRepo := strings.TrimSpace(q.Get("repo"))
	if selectedRepo != "" {
		if !validRepository(selectedRepo) {
			return teamsData{}, ErrInvalid
		}
		if _, ok := repoSet[selectedRepo]; !ok {
			return teamsData{}, ErrInvalid
		}
		detail, err := s.buildTeamDetail(ctx, selectedRepo, q, membersByRepo[selectedRepo], waitingCardsByRepo[selectedRepo], workByRepo[selectedRepo])
		if err != nil {
			return teamsData{}, err
		}
		detail.FixLoops = fixLoopsByRepo[selectedRepo]
		return teamsData{Selected: &detail}, nil
	}

	status := strings.TrimSpace(q.Get("status"))
	switch status {
	case "", "active":
		status = "active"
	case "inactive", "all":
	default:
		return teamsData{}, ErrInvalid
	}
	search := strings.TrimSpace(q.Get("q"))
	if len(search) > 256 {
		return teamsData{}, ErrInvalid
	}

	allRepos := make([]string, 0, len(repoSet))
	for r := range repoSet {
		allRepos = append(allRepos, r)
	}
	sort.Slice(allRepos, func(i, j int) bool {
		li, lj := strings.ToLower(teamRepoLabel(allRepos[i])), strings.ToLower(teamRepoLabel(allRepos[j]))
		if li != lj {
			return li < lj
		}
		return allRepos[i] < allRepos[j]
	})

	counts := map[string]int{"active": 0, "inactive": 0, "all": len(allRepos)}
	statusRepos := make([]string, 0, len(allRepos))
	for _, repo := range allRepos {
		active := len(membersByRepo[repo]) > 0
		if active {
			counts["active"]++
		} else {
			counts["inactive"]++
		}
		if status == "all" || (status == "active" && active) || (status == "inactive" && !active) {
			statusRepos = append(statusRepos, repo)
		}
	}

	indexGitCtx, cancel := context.WithTimeout(ctx, sprintDetailGitTimeout)
	defer cancel()

	summaries := make([]teamSummary, 0, len(statusRepos))
	for _, repo := range statusRepos {
		openWork := 0
		for _, w := range workByRepo[repo] {
			if w.Lifecycle != "finished" {
				openWork++
			}
		}
		activeSprint := ""
		if indexGitCtx.Err() == nil {
			if gitDir, ok := resolveGitDirForTeam(repo); ok {
				if refs, err := gitLocalBranches(indexGitCtx, gitDir); err == nil {
					if _, commit, err := resolveDefaultTeamCommit(indexGitCtx, gitDir, refs); err == nil {
						if dirs, err := gitListSprintDirs(indexGitCtx, gitDir, commit); err == nil && len(dirs) > 0 {
							activeSprint = dirs[0]
						}
					}
				}
			}
		}
		summary := teamSummary{
			Repository:       repo,
			Label:            teamRepoLabel(repo),
			Href:             teamHref(repo, "", "", ""),
			ActiveSessions:   len(membersByRepo[repo]),
			WaitingDecisions: waitingByRepo[repo],
			OpenWork:         openWork,
			FixLoopCount:     len(fixLoopsByRepo[repo]),
			ActiveSprint:     activeSprint,
			Members:          membersByRepo[repo],
		}
		if teamMatchesSearch(summary, search) {
			summaries = append(summaries, summary)
		}
	}
	return teamsData{
		Teams:        summaries,
		Status:       status,
		Search:       search,
		Counts:       counts,
		ActiveHref:   teamIndexHref("active", search),
		InactiveHref: teamIndexHref("inactive", search),
		AllHref:      teamIndexHref("all", search),
		ClearHref:    teamIndexHref(status, ""),
	}, nil
}

func (s *Store) teamRepositoryCohorts(ctx context.Context) ([]string, map[string][]teamMemberRow, error) {
	now := s.now().UnixMilli()
	rows, err := s.db.QueryContext(ctx, sessionQuery+` WHERE s.family!='maintainer' AND `+notParticipantRow+` AND s.retired_at=0 AND s.expires_at>? AND s.repository!='' ORDER BY s.repository,s.family,s.role,s.id`, now)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	byRepo := map[string][]teamMemberRow{}
	repoSet := map[string]struct{}{}
	for rows.Next() {
		sess, err := scanSession(rows, now)
		if err != nil {
			return nil, nil, err
		}
		if sess.Repository == "" {
			continue
		}
		repoSet[sess.Repository] = struct{}{}
		ctxPct := "—"
		ev := s.contextEvidence(Key{sess.Family, sess.ID})
		if ev.Found && now-ev.ConfirmedAt <= observationFreshness["context"].Milliseconds() && (ev.UsedPercent != nil || (ev.UsedTokens != nil && ev.LimitTokens != nil)) {
			v := &ObservedValue{
				UsedPercent: ev.UsedPercent,
				UsedTokens:  ev.UsedTokens,
				LimitTokens: ev.LimitTokens,
			}
			ctxPct = formatTeamContextPct(v)
		}
		byRepo[sess.Repository] = append(byRepo[sess.Repository], teamMemberRow{
			Name:       sess.Name,
			Address:    sess.Alias,
			Family:     sess.Family,
			Role:       sess.Role,
			State:      sess.State,
			ContextPct: ctxPct,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	knownRows, err := s.db.QueryContext(ctx, `SELECT DISTINCT repository FROM sessions WHERE family!='maintainer' AND repository!='' UNION SELECT DISTINCT repository FROM memory_stores WHERE repository!=''`)
	if err != nil {
		return nil, nil, err
	}
	defer knownRows.Close()
	for knownRows.Next() {
		var r string
		if err := knownRows.Scan(&r); err != nil {
			return nil, nil, err
		}
		if r != "" {
			repoSet[r] = struct{}{}
		}
	}
	if err := knownRows.Err(); err != nil {
		return nil, nil, err
	}
	repos := make([]string, 0, len(repoSet))
	for r := range repoSet {
		repos = append(repos, r)
	}
	sort.Strings(repos)
	return repos, byRepo, nil
}

func formatTeamContextPct(v *ObservedValue) string {
	if v == nil {
		return "—"
	}
	var pct float64
	switch {
	case v.UsedPercent != nil:
		pct = *v.UsedPercent
	case v.UsedTokens != nil && v.LimitTokens != nil && *v.LimitTokens > 0:
		pct = 100 * float64(*v.UsedTokens) / float64(*v.LimitTokens)
	default:
		return "—"
	}
	if pct < 0 {
		pct = 0
	}
	// Truncate to tenths (trimming ".0") so 39.6% never rounds up to 40%.
	floored := math.Floor(pct*10) / 10
	return strings.TrimSuffix(strconv.FormatFloat(floored, 'f', 1, 64), ".0") + "%"
}

func itoaInt(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func (s *Store) teamWaitingDecisions(ctx context.Context) (map[string]int, map[string][]DecisionSummary, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	counts := map[string]int{}
	cards := map[string][]DecisionSummary{}
	var after int64
	for {
		page, err := decisionPage(ctx, tx, "waiting", nil, decisionRepositoryScope{}, after, 100)
		if err != nil {
			return nil, nil, err
		}
		for _, item := range page.Items {
			if item.AuthorRepository == "" {
				continue
			}
			counts[item.AuthorRepository]++
			cards[item.AuthorRepository] = append(cards[item.AuthorRepository], item)
		}
		if !page.More || page.NextAfter == nil {
			break
		}
		after = *page.NextAfter
	}
	return counts, cards, nil
}

func (s *Store) teamWorkItems(ctx context.Context) (map[string][]teamWorkRow, error) {
	nowSec := s.clock()
	byRepo := map[string][]teamWorkRow{}
	rows, err := s.db.QueryContext(ctx, `SELECT m.repository,w.work_id,w.title,w.lifecycle,COALESCE(w.outcome,''),
		COALESCE((SELECT b.consumer FROM claim_bundles b WHERE b.store=w.store AND b.work_id=w.work_id AND b.active=1 AND b.expires_at>? LIMIT 1),''),
		COALESCE(w.proposed_assignee,''),w.blocker,w.checkpoint,COALESCE(w.references_json,'')
		FROM work_items w JOIN memory_stores m ON m.store_id=w.store
		WHERE m.repository!='' AND (w.expires_at IS NULL OR w.expires_at>?)
		ORDER BY m.repository,w.work_id`, nowSec, nowSec)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var repo, refsJSON string
		var w teamWorkRow
		if err := rows.Scan(&repo, &w.WorkID, &w.Title, &w.Lifecycle, &w.Outcome, &w.Owner, &w.ProposedAssignee, &w.Blocker, &w.Checkpoint, &refsJSON); err != nil {
			return nil, err
		}
		if refsJSON != "" {
			_ = json.Unmarshal([]byte(refsJSON), &w.References)
		}
		byRepo[repo] = append(byRepo[repo], w)
	}
	return byRepo, rows.Err()
}

func validTeamRefParam(ref string) bool {
	if ref == "" || strings.HasPrefix(ref, "-") || strings.Contains(ref, "..") || strings.Contains(ref, "@{") {
		return false
	}
	return !strings.ContainsAny(ref, "\x00\r\n\t ~^:?*[\\")
}

func (s *Store) buildTeamDetail(ctx context.Context, repo string, q url.Values, members []teamMemberRow, waitingCards []DecisionSummary, workItems []teamWorkRow) (teamDetail, error) {
	detail := teamDetail{
		Repository: repo,
		Label:      teamRepoLabel(repo),
		BackHref:   "/dashboard/teams",
		Members:    members,
	}

	reqRef := strings.TrimSpace(q.Get("ref"))
	reqSprint := strings.TrimSpace(q.Get("sprint"))
	reqDoc := strings.TrimSpace(q.Get("doc"))

	var chunks []sprintChunkSpec
	var sprintDirs []string
	var sprintTruncated bool
	var sprintDocText string

	if gitDir, ok := resolveGitDirForTeam(repo); ok {
		// Share one overall Git deadline comfortably under the 10s HTTP WriteTimeout.
		gitCtx, cancel := context.WithTimeout(ctx, sprintDetailGitTimeout)
		defer cancel()

		detail.GitHubRepo = gitOriginGitHubRepo(gitCtx, gitDir)

		refs, err := gitLocalBranches(gitCtx, gitDir)
		if err != nil {
			return teamDetail{}, fmt.Errorf("teams git branches: %w", err)
		}
		refCommit := make(map[string]string, len(refs))
		for _, r := range refs {
			refCommit[r.Name] = r.Commit
		}

		var selectedRef, commit string
		if reqRef != "" {
			if !validTeamRefParam(reqRef) {
				return teamDetail{}, ErrInvalid
			}
			if c, ok := refCommit[reqRef]; ok {
				selectedRef, commit = reqRef, c
			} else if reqRef == "HEAD" {
				c, exists, err := gitResolveHeadChecked(gitCtx, gitDir)
				if err != nil {
					return teamDetail{}, fmt.Errorf("teams git resolve ref: %w", err)
				}
				if !exists {
					return teamDetail{}, ErrInvalid
				}
				selectedRef, commit = reqRef, c
			} else {
				return teamDetail{}, ErrInvalid
			}
		} else {
			r, c, err := resolveDefaultTeamCommit(gitCtx, gitDir, refs)
			if err != nil {
				// Empty repository with no commits yet is valid; render with no sprints.
				if !errors.Is(err, errGitNoCommit) {
					return teamDetail{}, fmt.Errorf("teams git default ref: %w", err)
				}
			} else {
				selectedRef, commit = r, c
			}
		}

		detail.SelectedRef = selectedRef
		for _, ref := range refs {
			detail.Refs = append(detail.Refs, teamNavLink{
				Label:   ref.Name,
				Value:   ref.Name,
				Href:    teamHref(repo, ref.Name, "", ""),
				Current: ref.Name == selectedRef,
			})
		}
		if commit != "" {
			if _, ok := refCommit["HEAD"]; !ok {
				headOK := selectedRef == "HEAD"
				if !headOK {
					_, headOK, _ = gitResolveHeadChecked(gitCtx, gitDir)
				}
				if headOK {
					detail.Refs = append(detail.Refs, teamNavLink{
						Label:   "HEAD",
						Value:   "HEAD",
						Href:    teamHref(repo, "HEAD", "", ""),
						Current: selectedRef == "HEAD",
					})
				}
			}
		}

		if commit != "" {
			detail.ResolvedCommit = commit
			if len(commit) > 12 {
				detail.ResolvedCommit = commit[:12]
			}
			var err error
			sprintDirs, err = gitListSprintDirs(gitCtx, gitDir, commit)
			if err != nil {
				return teamDetail{}, fmt.Errorf("teams git sprint dirs: %w", err)
			}
			if len(sprintDirs) > 0 {
				selectedSprint := sprintDirs[0]
				if reqSprint != "" {
					found := false
					for _, dir := range sprintDirs {
						if dir == reqSprint {
							found = true
							break
						}
					}
					if !found {
						return teamDetail{}, ErrInvalid
					}
					selectedSprint = reqSprint
				}
				detail.SelectedSprint = selectedSprint
				for _, dir := range sprintDirs {
					detail.Sprints = append(detail.Sprints, teamNavLink{
						Label:   dir,
						Value:   dir,
						Href:    teamHref(repo, selectedRef, dir, ""),
						Current: dir == selectedSprint,
					})
				}

				blobs, err := gitListSprintMarkdownBlobs(gitCtx, gitDir, commit, selectedSprint)
				if err != nil {
					return teamDetail{}, fmt.Errorf("teams git sprint docs: %w", err)
				}
				blobByPath := make(map[string]sprintBlob, len(blobs))
				for _, b := range blobs {
					blobByPath[b.Path] = b
				}
				var sprintLoaded bool
				if b, ok := blobByPath["sprint.md"]; ok {
					txt, trunc, err := gitReadBlob(gitCtx, gitDir, b.OID)
					if err != nil {
						if !errors.Is(err, errNonUTF8Blob) || reqDoc == "sprint.md" {
							return teamDetail{}, fmt.Errorf("teams git read sprint.md: %w", err)
						}
					} else {
						sprintLoaded = true
						sprintDocText = txt
						sprintTruncated = trunc
						chunks = parseSprintChunkTable(ctx, txt, blobByPath)
					}
				}
				if reqDoc != "" {
					b, ok := blobByPath[reqDoc]
					if !ok {
						return teamDetail{}, ErrInvalid
					}
					detail.SelectedDoc = reqDoc
					txt, trunc, err := gitReadBlob(gitCtx, gitDir, b.OID)
					if err != nil {
						return teamDetail{}, fmt.Errorf("teams git read %s: %w", reqDoc, err)
					}
					detail.DocContent = txt
					detail.DocTruncated = trunc
				} else if len(blobs) > 0 {
					candidates := make([]sprintBlob, 0, len(blobs))
					if b, ok := blobByPath["sprint.md"]; ok {
						candidates = append(candidates, b)
					}
					for _, b := range blobs {
						if b.Path != "sprint.md" {
							candidates = append(candidates, b)
						}
					}
					for _, b := range candidates {
						if b.Path == "sprint.md" && sprintLoaded {
							detail.SelectedDoc = b.Path
							detail.DocContent = sprintDocText
							detail.DocTruncated = sprintTruncated
							break
						}
						txt, trunc, err := gitReadBlob(gitCtx, gitDir, b.OID)
						if err != nil {
							if errors.Is(err, errNonUTF8Blob) {
								continue
							}
							return teamDetail{}, fmt.Errorf("teams git read %s: %w", b.Path, err)
						}
						detail.SelectedDoc = b.Path
						detail.DocContent = txt
						detail.DocTruncated = trunc
						break
					}
				}
				for _, b := range blobs {
					detail.Docs = append(detail.Docs, teamNavLink{
						Label:   b.Path,
						Value:   b.Path,
						Href:    teamHref(repo, selectedRef, selectedSprint, b.Path),
						Current: b.Path == detail.SelectedDoc,
					})
				}
			} else if reqSprint != "" || reqDoc != "" {
				return teamDetail{}, ErrInvalid
			}
		} else if reqSprint != "" || reqDoc != "" {
			return teamDetail{}, ErrInvalid
		}
	} else if reqRef != "" || reqSprint != "" || reqDoc != "" {
		return teamDetail{}, ErrInvalid
	}

	buildKanbanAndSummary(ctx, &detail, sprintDirs, chunks, sprintDocText, sprintTruncated, waitingCards, workItems)
	return detail, nil
}

func buildKanbanAndSummary(ctx context.Context, detail *teamDetail, sprintDirs []string, chunks []sprintChunkSpec, sprintDocText string, sprintTruncated bool, waitingCards []DecisionSummary, workItems []teamWorkRow) {
	colLater := teamKanbanColumn{ID: "later", Title: "Planned", Empty: "Nothing planned yet."}
	colNext := teamKanbanColumn{ID: "next", Title: "Ready", Empty: "Nothing ready to start."}
	colDoing := teamKanbanColumn{ID: "doing", Title: "In Progress", Empty: "Nothing in progress."}
	colYou := teamKanbanColumn{ID: "you", Title: "Blocked / Needs Decision", Empty: "Nothing blocked or waiting."}
	colDone := teamKanbanColumn{ID: "done", Title: "Done", Empty: "Nothing completed yet."}

	for _, dc := range waitingCards {
		colYou.Cards = append(colYou.Cards, teamKanbanCard{
			Col:         "you",
			Tag:         dc.Reference,
			Pill:        "needs decision",
			Title:       dc.Title,
			Href:        "/dashboard/decisions?ref=" + url.QueryEscape(dc.Reference),
			LinkLabel:   "Open card",
			GitHubLinks: extractGitHubLinks(detail.GitHubRepo, dc.Title),
		})
	}

	// Exact sprint-qualified chunk correlation (<sprint>/<NN>). Ambiguous or bare work stays standalone.
	chunkSet := make(map[string]struct{}, len(chunks))
	for _, c := range chunks {
		chunkSet[c.ID] = struct{}{}
	}
	matchedByChunk := map[string][]teamWorkRow{}
	var standaloneWork []teamWorkRow
	for _, w := range workItems {
		if w.Lifecycle == "finished" && w.Outcome == "withdrawn" {
			continue // withdrawn is never mapped to Done or active Kanban columns
		}
		if detail.SelectedSprint != "" && len(chunks) > 0 {
			if matchedSprint, matchedChunk, ok := workUniqueSprintKey(w.Title, sprintDirs); ok && strings.EqualFold(matchedSprint, detail.SelectedSprint) {
				if _, exists := chunkSet[matchedChunk]; exists {
					matchedByChunk[matchedChunk] = append(matchedByChunk[matchedChunk], w)
					continue
				}
			}
		}
		standaloneWork = append(standaloneWork, w)
	}

	doneChunks := 0
	for _, c := range chunks {
		if ctx.Err() != nil {
			break
		}
		card := teamKanbanCard{
			Tag:       "Chunk " + c.ID,
			Title:     c.Title,
			Note:      c.Outcome,
			DependsOn: c.DependsOn,
		}
		if c.DocPath != "" {
			card.Href = teamHref(detail.Repository, detail.SelectedRef, detail.SelectedSprint, c.DocPath)
			card.LinkLabel = c.DocPath
		}
		step := teamStepItem{No: c.ID, Name: c.Title}

		if ws := matchedByChunk[c.ID]; len(ws) > 0 {
			w := pickDominantWork(ws)
			card.Owner = w.Owner
			if card.Owner == "" {
				card.Proposed = w.ProposedAssignee
			}
			card.GitHubLinks = extractGitHubLinks(detail.GitHubRepo, append([]string{c.Title, c.Outcome, c.Issues, w.Title, w.Checkpoint, w.Blocker}, w.References...)...)
			switch w.Lifecycle {
			case "blocked":
				card.Col, card.Pill = "you", "blocked"
				if w.Blocker != "" {
					card.Note = w.Blocker
				}
				card.DecisionLinks = extractDecisionLinks(waitingCards, append([]string{w.Blocker, w.Checkpoint, w.Title}, w.References...)...)
				step.Status, step.Class = "Blocked", "you"
				colYou.Cards = append(colYou.Cards, card)
			case "active":
				card.Col, card.Pill = "doing", "in progress"
				step.Status, step.Class = "In Progress", "now"
				colDoing.Cards = append(colDoing.Cards, card)
			case "reported":
				card.Col, card.Pill = "next", "in review"
				step.Status, step.Class = "In Review", "now"
				colNext.Cards = append(colNext.Cards, card)
			case "open":
				card.Col, card.Pill = "next", "ready"
				step.Status, step.Class = "Ready", ""
				colNext.Cards = append(colNext.Cards, card)
			case "finished":
				if w.Outcome == "completed" {
					card.Col, card.Pill = "done", "done"
					step.Status, step.Class = "Done", "done"
					doneChunks++
					colDone.Cards = append(colDone.Cards, card)
				} else {
					card.Col, card.Pill = "later", "planned"
					step.Status = "Planned"
					colLater.Cards = append(colLater.Cards, card)
				}
			default:
				card.Col, card.Pill = "later", "planned"
				step.Status = "Planned"
				colLater.Cards = append(colLater.Cards, card)
			}
			// Render any additional live work items matching this chunk so none are dropped.
			for _, extra := range ws {
				if extra.WorkID == w.WorkID {
					continue
				}
				extraCard := teamKanbanCard{
					Tag:         "Chunk " + c.ID,
					Title:       extra.Title,
					Note:        extra.Checkpoint,
					Owner:       extra.Owner,
					Href:        "/dashboard/work?store=" + url.QueryEscape(detail.Repository) + "&item=" + url.QueryEscape(extra.WorkID),
					LinkLabel:   "Work item",
					GitHubLinks: extractGitHubLinks(detail.GitHubRepo, append([]string{extra.Title, extra.Checkpoint, extra.Blocker}, extra.References...)...),
				}
				if extraCard.Owner == "" {
					extraCard.Proposed = extra.ProposedAssignee
				}
				switch extra.Lifecycle {
				case "blocked":
					extraCard.Col, extraCard.Pill = "you", "blocked"
					if extra.Blocker != "" {
						extraCard.Note = extra.Blocker
					}
					extraCard.DecisionLinks = extractDecisionLinks(waitingCards, append([]string{extra.Blocker, extra.Checkpoint, extra.Title}, extra.References...)...)
					colYou.Cards = append(colYou.Cards, extraCard)
				case "active":
					extraCard.Col, extraCard.Pill = "doing", "in progress"
					colDoing.Cards = append(colDoing.Cards, extraCard)
				case "reported":
					extraCard.Col, extraCard.Pill = "next", "in review"
					colNext.Cards = append(colNext.Cards, extraCard)
				case "open":
					extraCard.Col, extraCard.Pill = "next", "ready"
					colNext.Cards = append(colNext.Cards, extraCard)
				case "finished":
					if extra.Outcome == "completed" {
						extraCard.Col, extraCard.Pill = "done", "done"
						colDone.Cards = append(colDone.Cards, extraCard)
					}
				}
			}
		} else if !sprintTruncated && chunkHasTrackedCompletion(c) {
			card.GitHubLinks = extractGitHubLinks(detail.GitHubRepo, c.Title, c.Outcome, c.Issues)
			card.Col, card.Pill = "done", "done (tracked)"
			step.Status, step.Class = "Done", "done"
			doneChunks++
			colDone.Cards = append(colDone.Cards, card)
		} else {
			card.GitHubLinks = extractGitHubLinks(detail.GitHubRepo, c.Title, c.Outcome, c.Issues)
			card.Col, card.Pill = "later", "planned"
			step.Status = "Planned"
			colLater.Cards = append(colLater.Cards, card)
		}
		detail.Steps = append(detail.Steps, step)
	}

	for _, w := range standaloneWork {
		card := teamKanbanCard{
			Tag:         w.WorkID,
			Title:       w.Title,
			Note:        w.Checkpoint,
			Owner:       w.Owner,
			Href:        "/dashboard/work?store=" + url.QueryEscape(detail.Repository) + "&item=" + url.QueryEscape(w.WorkID),
			LinkLabel:   "Work item",
			GitHubLinks: extractGitHubLinks(detail.GitHubRepo, append([]string{w.Title, w.Checkpoint, w.Blocker}, w.References...)...),
		}
		if card.Owner == "" {
			card.Proposed = w.ProposedAssignee
		}
		switch w.Lifecycle {
		case "blocked":
			card.Col, card.Pill = "you", "blocked"
			if w.Blocker != "" {
				card.Note = w.Blocker
			}
			card.DecisionLinks = extractDecisionLinks(waitingCards, append([]string{w.Blocker, w.Checkpoint, w.Title}, w.References...)...)
			colYou.Cards = append(colYou.Cards, card)
		case "active":
			card.Col, card.Pill = "doing", "in progress"
			colDoing.Cards = append(colDoing.Cards, card)
		case "reported":
			card.Col, card.Pill = "next", "in review"
			colNext.Cards = append(colNext.Cards, card)
		case "open":
			card.Col, card.Pill = "next", "ready"
			colNext.Cards = append(colNext.Cards, card)
		case "finished":
			if w.Outcome == "completed" {
				card.Col, card.Pill = "done", "done"
				colDone.Cards = append(colDone.Cards, card)
			}
		}
	}

	detail.Columns = []teamKanbanColumn{colLater, colNext, colDoing, colYou, colDone}

	chunkTileVal := "—"
	chunkTileNote := "no sprint selected"
	if detail.SelectedSprint != "" {
		chunkTileNote = "no chunks listed"
	}
	if len(chunks) > 0 {
		chunkTileVal = itoaInt(doneChunks) + " / " + itoaInt(len(chunks))
		chunkTileNote = "chunks done"
	}
	openCount := len(colLater.Cards) + len(colNext.Cards) + len(colDoing.Cards) + len(colYou.Cards)
	detail.Summary = []teamSummaryTile{
		{Label: "Chunks", Value: chunkTileVal, Note: chunkTileNote},
		{Label: "Blocked / Needs Decision", Value: itoaInt(len(colYou.Cards)), Note: "waiting cards & blocked"},
		{Label: "In Progress", Value: itoaInt(len(colDoing.Cards)), Note: "active items"},
		{Label: "Open items", Value: itoaInt(openCount), Note: "planned, ready, active, blocked"},
		{Label: "Team members", Value: itoaInt(len(detail.Members)), Note: "active sessions"},
	}
}

func pickDominantWork(items []teamWorkRow) teamWorkRow {
	rank := func(lc string) int {
		switch lc {
		case "blocked":
			return 5
		case "active":
			return 4
		case "reported":
			return 3
		case "open":
			return 2
		case "finished":
			return 1
		default:
			return 0
		}
	}
	best := items[0]
	for _, w := range items[1:] {
		if rank(w.Lifecycle) > rank(best.Lifecycle) {
			best = w
		}
	}
	return best
}

var datedSprintKeyRe = regexp.MustCompile(`(?i)\b(\d{4}-\d{2}-\d{2}-[a-z0-9._-]+)/(\d{2,3})\b`)

func workUniqueSprintKey(title string, sprintDirs []string) (string, string, bool) {
	lower := strings.ToLower(title)
	found := map[string][2]string{}
	// 1. Collect all dated sprint-qualified keys (<YYYY-MM-DD-name>/<NN>), including sprints on other branches.
	for _, loc := range datedSprintKeyRe.FindAllStringSubmatchIndex(lower, -1) {
		start, end := loc[0], loc[1]
		if (start > 0 && isKeyWordChar(lower[start-1])) || (end < len(lower) && isKeyWordChar(lower[end])) {
			continue
		}
		sprint := lower[loc[2]:loc[3]]
		chunkID := lower[loc[4]:loc[5]]
		found[sprint+"/"+chunkID] = [2]string{sprint, chunkID}
	}
	// 2. Collect keys matching any sprint directory on the current commit (including undated dirs).
	for _, dir := range sprintDirs {
		if dir == "" {
			continue
		}
		prefix := strings.ToLower(dir) + "/"
		pos := 0
		for {
			idx := strings.Index(lower[pos:], prefix)
			if idx < 0 {
				break
			}
			start := pos + idx
			beforeOK := start == 0 || !isKeyWordChar(lower[start-1])
			numStart := start + len(prefix)
			numEnd := numStart
			for numEnd < len(lower) && lower[numEnd] >= '0' && lower[numEnd] <= '9' {
				numEnd++
			}
			numLen := numEnd - numStart
			afterOK := numEnd == len(lower) || !isKeyWordChar(lower[numEnd])
			if beforeOK && afterOK && (numLen == 2 || numLen == 3) {
				sprint := strings.ToLower(dir)
				chunkID := lower[numStart:numEnd]
				found[sprint+"/"+chunkID] = [2]string{sprint, chunkID}
			}
			pos = start + 1
		}
	}
	if len(found) != 1 {
		return "", "", false
	}
	for _, pair := range found {
		return pair[0], pair[1], true
	}
	return "", "", false
}

func isKeyWordChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '_' || b == '-'
}

var (
	chunkLinkRe       = regexp.MustCompile(`^\[([^\]]+)\]\(([^)]+)\)$`)
	chunkLeadingNumRe = regexp.MustCompile(`^(\d{2,3})\b(?:\s*[:.-]?\s*(.*))?$`)
	verifyExactPassRe = regexp.MustCompile(`(?i)^(?:passed|pass|verified|merged|done|complete|completed|shipped)[.!]?$`)
)

func stripMarkdownHTMLComments(text string) (string, bool) {
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	inFence := ""
	inHTMLComment := false
	for _, raw := range lines {
		if inHTMLComment {
			end := strings.Index(raw, "-->")
			if end < 0 {
				out = append(out, "")
				continue
			}
			inHTMLComment = false
			raw = raw[end+3:]
		}
		trimmedLeft := strings.TrimLeft(raw, " ")
		if inFence != "" {
			if close := strings.TrimSpace(raw); strings.HasPrefix(close, inFence) && strings.Trim(close, inFence[:1]) == "" {
				inFence = ""
			}
			out = append(out, raw)
			continue
		}
		if fence := fenceOf(trimmedLeft); fence != "" && len(raw)-len(trimmedLeft) < 4 {
			inFence = fence
			out = append(out, raw)
			continue
		}
		var b strings.Builder
		codeTicks := 0
		for i := 0; i < len(raw); {
			if raw[i] == '`' {
				n := 0
				for i+n < len(raw) && raw[i+n] == '`' {
					n++
				}
				if codeTicks == 0 {
					codeTicks = n
				} else if codeTicks == n {
					codeTicks = 0
				}
				b.WriteString(raw[i : i+n])
				i += n
				continue
			}
			if codeTicks == 0 && strings.HasPrefix(raw[i:], "<!--") {
				if end := strings.Index(raw[i+4:], "-->"); end >= 0 {
					i += 4 + end + 3
					continue
				}
				inHTMLComment = true
				break
			}
			b.WriteByte(raw[i])
			i++
		}
		out = append(out, b.String())
	}
	return strings.Join(out, "\n"), inHTMLComment
}

func parseSprintChunkTable(ctx context.Context, md string, blobs map[string]sprintBlob) []sprintChunkSpec {
	cleaned, _ := stripMarkdownHTMLComments(md)
	lines := strings.Split(cleaned, "\n")
	var chunks []sprintChunkSpec
	inFence := ""
	for i := 0; i < len(lines)-2; i++ {
		if ctx.Err() != nil {
			return chunks
		}
		trimmedLeft := strings.TrimLeft(lines[i], " ")
		if inFence != "" {
			if close := strings.TrimSpace(lines[i]); strings.HasPrefix(close, inFence) && strings.Trim(close, inFence[:1]) == "" {
				inFence = ""
			}
			continue
		}
		if fence := fenceOf(trimmedLeft); fence != "" && len(lines[i])-len(trimmedLeft) < 4 {
			inFence = fence
			continue
		}
		if !strings.HasPrefix(strings.TrimSpace(lines[i]), "|") {
			continue
		}
		headers := splitMarkdownRow(lines[i])
		sep := splitMarkdownRow(lines[i+1])
		if len(headers) == 0 || len(sep) != len(headers) || !isMarkdownSepRow(sep) {
			continue
		}
		chunkCol, outcomeCol, issuesCol, depCol, statusCol := -1, -1, -1, -1, -1
		for idx, h := range headers {
			switch strings.ToLower(strings.TrimSpace(strings.Trim(strings.TrimSpace(h), "*_`"))) {
			case "chunk", "chunks":
				chunkCol = idx
			case "complete outcome", "outcome", "summary", "goal":
				outcomeCol = idx
			case "issues", "issue":
				issuesCol = idx
			case "depends on", "dependencies", "after":
				depCol = idx
			case "status", "statuses":
				statusCol = idx
			}
		}
		if chunkCol < 0 {
			continue
		}
		for j := i + 2; j < len(lines); j++ {
			if !strings.HasPrefix(strings.TrimSpace(lines[j]), "|") {
				break
			}
			cells := splitMarkdownRow(lines[j])
			if len(cells) <= chunkCol {
				break
			}
			rawChunk := strings.TrimSpace(cells[chunkCol])
			label, docPath := rawChunk, ""
			if m := chunkLinkRe.FindStringSubmatch(rawChunk); m != nil {
				label = strings.TrimSpace(m[1])
				cand := path.Clean(strings.TrimSpace(m[2]))
				if _, exists := blobs[cand]; exists {
					docPath = cand
				}
			}
			id, title := label, label
			if m := chunkLeadingNumRe.FindStringSubmatch(label); m != nil {
				id = m[1]
				if rest := strings.TrimSpace(m[2]); rest != "" {
					title = rest
				}
			}
			spec := sprintChunkSpec{ID: id, Title: title, DocPath: docPath}
			if outcomeCol >= 0 && outcomeCol < len(cells) {
				spec.Outcome = strings.TrimSpace(cells[outcomeCol])
			}
			if issuesCol >= 0 && issuesCol < len(cells) {
				spec.Issues = strings.TrimSpace(cells[issuesCol])
			}
			if depCol >= 0 && depCol < len(cells) {
				dep := strings.TrimSpace(cells[depCol])
				if !strings.EqualFold(dep, "none") && dep != "—" && dep != "-" {
					spec.DependsOn = dep
				}
			}
			if statusCol >= 0 && statusCol < len(cells) {
				spec.StatusCol = strings.TrimSpace(cells[statusCol])
			}
			chunks = append(chunks, spec)
		}
		if len(chunks) > 0 {
			break
		}
	}
	return chunks
}

func splitMarkdownRow(line string) []string {
	s := strings.TrimSpace(line)
	s = strings.TrimPrefix(s, "|")
	if strings.HasSuffix(s, "|") && !strings.HasSuffix(s, `\|`) {
		s = strings.TrimSuffix(s, "|")
	}
	var parts []string
	var cur strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && s[i+1] == '|' {
			cur.WriteByte('|')
			i++
			continue
		}
		if s[i] == '|' {
			parts = append(parts, strings.TrimSpace(cur.String()))
			cur.Reset()
			continue
		}
		cur.WriteByte(s[i])
	}
	parts = append(parts, strings.TrimSpace(cur.String()))
	return parts
}

func isMarkdownSepRow(cells []string) bool {
	for _, c := range cells {
		trimmed := strings.Trim(c, ":- ")
		if trimmed != "" || !strings.Contains(c, "-") {
			return false
		}
	}
	return len(cells) > 0
}

func classifyExplicitStatus(s string) (pass, block bool) {
	trimmed := strings.TrimSpace(strings.Trim(strings.TrimSpace(s), "*_`"))
	if trimmed == "" || trimmed == "-" || trimmed == "—" {
		return false, false
	}
	if verifyExactPassRe.MatchString(trimmed) {
		return true, false
	}
	return false, true
}

func chunkHasTrackedCompletion(c sprintChunkSpec) bool {
	p, b := classifyExplicitStatus(c.StatusCol)
	return p && !b
}

// renderSprintMarkdown renders committed sprint Markdown with headings and pipe tables
// in addition to the escaped decision-card Markdown subset. Every byte of input is escaped;
// raw HTML, anchors, and images stay literal text.
func renderSprintMarkdown(text string) template.HTML {
	lines := strings.Split(text, "\n")
	var b strings.Builder
	var buf []string
	flushBuf := func() {
		if len(buf) > 0 {
			b.WriteString(string(renderMarkdown(strings.Join(buf, "\n"))))
			buf = nil
		}
	}
	inFence := ""
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimLeft(line, " ")
		if inFence != "" {
			buf = append(buf, line)
			if close := strings.TrimSpace(line); strings.HasPrefix(close, inFence) && strings.Trim(close, inFence[:1]) == "" {
				inFence = ""
			}
			continue
		}
		if fence := fenceOf(trimmed); fence != "" && len(line)-len(trimmed) < 4 {
			inFence = fence
			buf = append(buf, line)
			continue
		}
		// ATX headings (# .. ######).
		if strings.HasPrefix(trimmed, "#") && len(line)-len(trimmed) < 4 {
			level := 0
			for level < len(trimmed) && level < 6 && trimmed[level] == '#' {
				level++
			}
			if level > 0 && level < len(trimmed) && trimmed[level] == ' ' {
				flushBuf()
				tagLevel := level + 2 // map #..#### -> h3..h6 inside the document card
				if tagLevel > 6 {
					tagLevel = 6
				}
				tag := "h" + itoaInt(tagLevel)
				b.WriteString("<" + tag + ">")
				writeInline(&b, strings.TrimSpace(trimmed[level+1:]))
				b.WriteString("</" + tag + ">")
				continue
			}
		}
		// Pipe tables (header row + separator row).
		if i+1 < len(lines) && strings.HasPrefix(strings.TrimSpace(line), "|") {
			headers := splitMarkdownRow(line)
			sep := splitMarkdownRow(lines[i+1])
			if len(headers) > 0 && len(sep) == len(headers) && isMarkdownSepRow(sep) {
				flushBuf()
				b.WriteString("<table><thead><tr>")
				for _, h := range headers {
					b.WriteString("<th>")
					writeInline(&b, h)
					b.WriteString("</th>")
				}
				b.WriteString("</tr></thead><tbody>")
				i += 2
				for ; i < len(lines); i++ {
					if !strings.HasPrefix(strings.TrimSpace(lines[i]), "|") {
						i--
						break
					}
					cells := splitMarkdownRow(lines[i])
					b.WriteString("<tr>")
					limit := len(cells)
					if limit > len(headers) {
						limit = len(headers)
					}
					for cIdx := 0; cIdx < limit; cIdx++ {
						b.WriteString("<td>")
						writeInline(&b, cells[cIdx])
						b.WriteString("</td>")
					}
					b.WriteString("</tr>")
				}
				b.WriteString("</tbody></table>")
				continue
			}
		}
		buf = append(buf, line)
	}
	flushBuf()
	return template.HTML(b.String())
}

var (
	errGitNoCommit = errors.New("no commit")
	errNonUTF8Blob = errors.New("non-utf8 blob")
)

type gitLocalBranch struct {
	Name   string
	Commit string
}

func resolveGitDirForTeam(repo string) (string, bool) {
	if repo == "" || !validRepository(repo) {
		return "", false
	}
	if info, err := os.Stat(filepath.Join(repo, "HEAD")); err == nil && !info.IsDir() {
		return repo, true
	}
	dotGit := filepath.Join(repo, ".git")
	if info, err := os.Stat(filepath.Join(dotGit, "HEAD")); err == nil && !info.IsDir() {
		return dotGit, true
	}
	return "", false
}

func runTeamGitBounded(ctx context.Context, gitDir string, maxBytes int64, args ...string) ([]byte, bool, error) {
	full := append([]string{"-c", "protocol.allow=never", "--git-dir=" + gitDir}, args...)
	cmd := gitCommand(ctx, full...)
	cmd.Env = append(cmd.Env, "GIT_NO_LAZY_FETCH=1")
	cmd.WaitDelay = sprintGitWaitDelay
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, false, err
	}
	if err := cmd.Start(); err != nil {
		return nil, false, err
	}
	raw, readErr := io.ReadAll(io.LimitReader(stdout, maxBytes+1))
	_ = stdout.Close()
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return nil, false, ctx.Err()
	}
	truncated := int64(len(raw)) > maxBytes
	if truncated {
		raw = raw[:maxBytes]
	} else if waitErr != nil {
		return nil, false, waitErr
	}
	if readErr != nil {
		return nil, false, readErr
	}
	return raw, truncated, nil
}

func gitLocalBranches(ctx context.Context, gitDir string) ([]gitLocalBranch, error) {
	return gitLocalBranchesBounded(ctx, gitDir, sprintGitMetaMaxBytes)
}

func gitLocalBranchesBounded(ctx context.Context, gitDir string, maxBytes int64) ([]gitLocalBranch, error) {
	out, truncated, err := runTeamGitBounded(ctx, gitDir, maxBytes, "for-each-ref", "--format=%(refname:lstrip=2)\t%(objectname)", "refs/heads/")
	if err != nil {
		return nil, err
	}
	if truncated {
		return nil, fmt.Errorf("git for-each-ref output exceeded %d bytes", maxBytes)
	}
	var refs []gitLocalBranch
	for _, line := range strings.Split(string(out), "\n") {
		name, commit, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if !ok || name == "" || len(commit) < 7 {
			continue
		}
		refs = append(refs, gitLocalBranch{Name: name, Commit: commit})
	}
	sort.Slice(refs, func(i, j int) bool { return refs[i].Name < refs[j].Name })
	return refs, nil
}

func gitResolveHeadChecked(ctx context.Context, gitDir string) (string, bool, error) {
	out, _, err := runTeamGitBounded(ctx, gitDir, 256, "rev-parse", "--verify", "--quiet", "HEAD^{commit}")
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return "", false, err
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
			return "", false, nil
		}
		return "", false, err
	}
	commit := strings.TrimSpace(string(out))
	if len(commit) < 7 {
		return "", false, nil
	}
	return commit, true, nil
}

func resolveDefaultTeamCommit(ctx context.Context, gitDir string, refs []gitLocalBranch) (string, string, error) {
	byName := make(map[string]string, len(refs))
	for _, r := range refs {
		byName[r.Name] = r.Commit
	}
	for _, candidate := range []string{"develop", "main"} {
		if commit, ok := byName[candidate]; ok {
			return candidate, commit, nil
		}
	}
	commit, ok, err := gitResolveHeadChecked(ctx, gitDir)
	if err != nil {
		return "", "", err
	}
	if ok {
		return "HEAD", commit, nil
	}
	return "", "", errGitNoCommit
}

func gitListSprintDirs(ctx context.Context, gitDir, commit string) ([]string, error) {
	return gitListSprintDirsBounded(ctx, gitDir, commit, sprintGitMetaMaxBytes)
}

func gitListSprintDirsBounded(ctx context.Context, gitDir, commit string, maxBytes int64) ([]string, error) {
	out, truncated, err := runTeamGitBounded(ctx, gitDir, maxBytes, "ls-tree", "-z", commit, "--", "docs/sprints/")
	if err != nil {
		return nil, err
	}
	if truncated {
		return nil, fmt.Errorf("git ls-tree sprint dirs output exceeded %d bytes", maxBytes)
	}
	var dirs []string
	for _, entry := range bytes.Split(out, []byte{0}) {
		if len(entry) == 0 {
			continue
		}
		meta, rawPath, ok := strings.Cut(string(entry), "\t")
		if !ok {
			continue
		}
		fields := strings.Fields(meta)
		if len(fields) < 3 || fields[0] != "040000" || fields[1] != "tree" {
			continue
		}
		name := strings.TrimPrefix(rawPath, "docs/sprints/")
		if name == "" || strings.Contains(name, "/") || name == "." || name == ".." {
			continue
		}
		dirs = append(dirs, name)
	}
	sort.Slice(dirs, func(i, j int) bool {
		di, dj := hasSprintDatePrefix(dirs[i]), hasSprintDatePrefix(dirs[j])
		if di != dj {
			return di
		}
		return dirs[i] > dirs[j]
	})
	return dirs, nil
}

func hasSprintDatePrefix(name string) bool {
	if len(name) < 11 || name[4] != '-' || name[7] != '-' || name[10] != '-' {
		return false
	}
	for _, idx := range []int{0, 1, 2, 3, 5, 6, 8, 9} {
		if name[idx] < '0' || name[idx] > '9' {
			return false
		}
	}
	return true
}

func gitListSprintMarkdownBlobs(ctx context.Context, gitDir, commit, sprint string) ([]sprintBlob, error) {
	return gitListSprintMarkdownBlobsBounded(ctx, gitDir, commit, sprint, sprintGitMetaMaxBytes)
}

func gitListSprintMarkdownBlobsBounded(ctx context.Context, gitDir, commit, sprint string, maxBytes int64) ([]sprintBlob, error) {
	prefix := "docs/sprints/" + sprint + "/"
	out, truncated, err := runTeamGitBounded(ctx, gitDir, maxBytes, "ls-tree", "-r", "-z", commit, "--", prefix)
	if err != nil {
		return nil, err
	}
	if truncated {
		return nil, fmt.Errorf("git ls-tree sprint docs output exceeded %d bytes", maxBytes)
	}
	var blobs []sprintBlob
	for _, entry := range bytes.Split(out, []byte{0}) {
		if len(entry) == 0 {
			continue
		}
		meta, rawPath, ok := strings.Cut(string(entry), "\t")
		if !ok {
			continue
		}
		fields := strings.Fields(meta)
		if len(fields) < 3 {
			continue
		}
		// Only committed regular file blobs; skip symlinks (120000) and submodules (160000).
		if (fields[0] != "100644" && fields[0] != "100755") || fields[1] != "blob" {
			continue
		}
		rel := strings.TrimPrefix(rawPath, prefix)
		if rel == rawPath || rel == "" || strings.HasPrefix(rel, "/") || !strings.HasSuffix(strings.ToLower(rel), ".md") {
			continue
		}
		cleaned := path.Clean(rel)
		if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
			continue
		}
		blobs = append(blobs, sprintBlob{Path: cleaned, OID: fields[2]})
	}
	sort.Slice(blobs, func(i, j int) bool { return blobs[i].Path < blobs[j].Path })
	return blobs, nil
}

func gitReadBlob(ctx context.Context, gitDir, oid string) (string, bool, error) {
	raw, truncated, err := runTeamGitBounded(ctx, gitDir, sprintDocMaxBytes, "cat-file", "blob", oid)
	if err != nil {
		return "", false, err
	}
	if truncated {
		// Trim at most one incomplete trailing UTF-8 sequence (UTFMax-1 bytes).
		for trimmed := 0; trimmed < utf8.UTFMax-1 && len(raw) > 0 && !utf8.Valid(raw); trimmed++ {
			raw = raw[:len(raw)-1]
		}
	}
	if !utf8.Valid(raw) {
		return "", false, errNonUTF8Blob
	}
	return string(raw), truncated, nil
}

var (
	githubSegmentRe = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	githubURLRefRe  = regexp.MustCompile(`https://github\.com/([A-Za-z0-9._-]+/[A-Za-z0-9._-]+)/(pull|issues)/([1-9][0-9]*)\b`)
	githubHashRefRe = regexp.MustCompile(`(?:^|[^A-Za-z0-9_/])(?:(?i)(pr|pull)\s+)?#([1-9][0-9]*)\b`)
)

func gitOriginGitHubRepo(ctx context.Context, gitDir string) string {
	out, truncated, err := runTeamGitBounded(ctx, gitDir, 1024, "config", "--local", "--get", "remote.origin.url")
	if err != nil || truncated {
		return ""
	}
	return parseGitHubOwnerRepo(string(out))
}

func parseGitHubOwnerRepo(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	var repoPath string
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil || !strings.EqualFold(u.Hostname(), "github.com") || u.RawQuery != "" || u.Fragment != "" {
			return ""
		}
		repoPath = u.Path
	} else if host, rest, ok := strings.Cut(s, ":"); ok {
		if idx := strings.LastIndex(host, "@"); idx >= 0 {
			host = host[idx+1:]
		}
		if !strings.EqualFold(host, "github.com") {
			return ""
		}
		repoPath = rest
	} else {
		return ""
	}
	repoPath = strings.Trim(repoPath, "/")
	repoPath = strings.TrimSuffix(repoPath, ".git")
	parts := strings.Split(repoPath, "/")
	if len(parts) != 2 {
		return ""
	}
	for _, p := range parts {
		if p == "" || p == "." || p == ".." || !githubSegmentRe.MatchString(p) {
			return ""
		}
	}
	return parts[0] + "/" + parts[1]
}

func extractGitHubLinks(githubRepo string, texts ...string) []teamKanbanLink {
	type linkKey struct {
		repo string
		num  string
	}
	var links []teamKanbanLink
	indexByKey := map[linkKey]int{}
	add := func(repo, kind, num string) {
		normRepo := parseGitHubOwnerRepo("https://github.com/" + repo)
		if normRepo == "" {
			return
		}
		k := linkKey{repo: strings.ToLower(normRepo), num: num}
		label := "#" + num
		if kind == "pull" {
			label = "PR #" + num
		}
		if githubRepo == "" || !strings.EqualFold(normRepo, githubRepo) {
			label = normRepo + " " + label
		}
		href := "https://github.com/" + normRepo + "/" + kind + "/" + num
		if idx, exists := indexByKey[k]; exists {
			if kind == "pull" && strings.Contains(links[idx].Href, "/issues/") {
				links[idx] = teamKanbanLink{Label: label, Href: href}
			}
			return
		}
		indexByKey[k] = len(links)
		links = append(links, teamKanbanLink{Label: label, Href: href})
	}
	for _, text := range texts {
		if text == "" {
			continue
		}
		for _, m := range githubURLRefRe.FindAllStringSubmatch(text, -1) {
			add(m[1], m[2], m[3])
		}
		if githubRepo != "" {
			for _, m := range githubHashRefRe.FindAllStringSubmatch(text, -1) {
				kind := "issues"
				if m[1] != "" {
					kind = "pull"
				}
				add(githubRepo, kind, m[2])
			}
		}
	}
	return links
}

func isDecisionRefChar(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '-'
}

func containsDecisionRef(text, ref string) bool {
	if text == "" || ref == "" {
		return false
	}
	for off := 0; off < len(text); {
		idx := strings.Index(text[off:], ref)
		if idx < 0 {
			return false
		}
		start := off + idx
		end := start + len(ref)
		leftOK := start == 0 || !isDecisionRefChar(text[start-1])
		rightOK := end == len(text) || !isDecisionRefChar(text[end])
		if leftOK && rightOK {
			return true
		}
		off = start + 1
	}
	return false
}

func extractDecisionLinks(waitingCards []DecisionSummary, texts ...string) []teamKanbanLink {
	if len(waitingCards) == 0 {
		return nil
	}
	var links []teamKanbanLink
	seen := map[string]struct{}{}
	for _, dc := range waitingCards {
		if dc.Reference == "" {
			continue
		}
		if _, dup := seen[dc.Reference]; dup {
			continue
		}
		matched := false
		for _, text := range texts {
			if containsDecisionRef(text, dc.Reference) {
				matched = true
				break
			}
		}
		if matched {
			seen[dc.Reference] = struct{}{}
			links = append(links, teamKanbanLink{
				Label: dc.Reference,
				Href:  "/dashboard/decisions?ref=" + url.QueryEscape(dc.Reference),
			})
		}
	}
	return links
}
