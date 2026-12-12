package core

import (
	"bytes"
	"context"
	"database/sql"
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
	Teams    []teamSummary
	Selected *teamDetail
}

type teamSummary struct {
	Repository       string
	Label            string
	Href             string
	ActiveSessions   int
	WaitingDecisions int
	OpenWork         int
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

type teamKanbanCard struct {
	Col       string
	Tag       string
	Pill      string
	Title     string
	Note      string
	Owner     string
	Proposed  string
	DependsOn string
	Href      string
	LinkLabel string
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
		return teamsData{Selected: &detail}, nil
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

	indexGitCtx, cancel := context.WithTimeout(ctx, sprintDetailGitTimeout)
	defer cancel()

	summaries := make([]teamSummary, 0, len(allRepos))
	for _, repo := range allRepos {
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
		summaries = append(summaries, teamSummary{
			Repository:       repo,
			Label:            teamRepoLabel(repo),
			Href:             teamHref(repo, "", "", ""),
			ActiveSessions:   len(membersByRepo[repo]),
			WaitingDecisions: waitingByRepo[repo],
			OpenWork:         openWork,
			ActiveSprint:     activeSprint,
			Members:          membersByRepo[repo],
		})
	}
	return teamsData{Teams: summaries}, nil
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
		COALESCE(w.proposed_assignee,''),w.blocker,w.checkpoint
		FROM work_items w JOIN memory_stores m ON m.store_id=w.store
		WHERE m.repository!='' AND (w.expires_at IS NULL OR w.expires_at>?)
		ORDER BY m.repository,w.work_id`, nowSec, nowSec)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var repo string
		var w teamWorkRow
		if err := rows.Scan(&repo, &w.WorkID, &w.Title, &w.Lifecycle, &w.Outcome, &w.Owner, &w.ProposedAssignee, &w.Blocker, &w.Checkpoint); err != nil {
			return nil, err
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
	var verificationText string
	var verificationUnreadable bool
	var sprintDocText string

	if gitDir, ok := resolveGitDirForTeam(repo); ok {
		// Share one overall Git deadline comfortably under the 10s HTTP WriteTimeout.
		gitCtx, cancel := context.WithTimeout(ctx, sprintDetailGitTimeout)
		defer cancel()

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
				var sprintLoaded, verificationLoaded bool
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
				if b, ok := blobByPath["verification.md"]; ok {
					txt, trunc, err := gitReadBlob(gitCtx, gitDir, b.OID)
					if err != nil {
						if !errors.Is(err, errNonUTF8Blob) || reqDoc == "verification.md" {
							return teamDetail{}, fmt.Errorf("teams git read verification.md: %w", err)
						}
						verificationUnreadable = true
					} else if trunc {
						verificationUnreadable = true
					} else {
						verificationLoaded = true
						verificationText = txt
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
						if b.Path == "verification.md" && verificationLoaded {
							detail.SelectedDoc = b.Path
							detail.DocContent = verificationText
							detail.DocTruncated = false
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

	buildKanbanAndSummary(ctx, &detail, sprintDirs, chunks, sprintDocText, sprintTruncated, verificationText, verificationUnreadable, waitingCards, workItems)
	return detail, nil
}

func buildKanbanAndSummary(ctx context.Context, detail *teamDetail, sprintDirs []string, chunks []sprintChunkSpec, sprintDocText string, sprintTruncated bool, verificationText string, verificationUnreadable bool, waitingCards []DecisionSummary, workItems []teamWorkRow) {
	colYou := teamKanbanColumn{ID: "you", Title: "Needs decision", Empty: "Nothing waits for a decision."}
	colDoing := teamKanbanColumn{ID: "doing", Title: "In progress", Empty: "Nothing is active."}
	colNext := teamKanbanColumn{ID: "next", Title: "Next", Empty: "Nothing is queued."}
	colLater := teamKanbanColumn{ID: "later", Title: "Later", Empty: "Nothing unmapped."}
	colDone := teamKanbanColumn{ID: "done", Title: "Done", Empty: "Nothing finished yet."}

	for _, dc := range waitingCards {
		colYou.Cards = append(colYou.Cards, teamKanbanCard{
			Col:       "you",
			Tag:       dc.Reference,
			Pill:      "waiting",
			Title:     dc.Title,
			Href:      "/dashboard/decisions?ref=" + url.QueryEscape(dc.Reference),
			LinkLabel: "Open card",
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

	verifiedPass, verifiedBlock := parseVerifiedChunks(ctx, verificationText, detail.SelectedSprint)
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
			switch w.Lifecycle {
			case "blocked":
				card.Col, card.Pill = "you", "blocked"
				if w.Blocker != "" {
					card.Note = w.Blocker
				}
				step.Status, step.Class = "Blocked", "you"
				colYou.Cards = append(colYou.Cards, card)
			case "active":
				card.Col, card.Pill = "doing", "active"
				step.Status, step.Class = "In progress", "now"
				colDoing.Cards = append(colDoing.Cards, card)
			case "reported":
				card.Col, card.Pill = "next", "in review"
				step.Status, step.Class = "In review", "now"
				colNext.Cards = append(colNext.Cards, card)
			case "open":
				card.Col, card.Pill = "next", "open"
				step.Status, step.Class = "Next", ""
				colNext.Cards = append(colNext.Cards, card)
			case "finished":
				if w.Outcome == "completed" {
					card.Col, card.Pill = "done", "done"
					step.Status, step.Class = "Done", "done"
					doneChunks++
					colDone.Cards = append(colDone.Cards, card)
				} else {
					card.Col, card.Pill = "later", "unmapped"
					step.Status = "Unmapped"
					colLater.Cards = append(colLater.Cards, card)
				}
			default:
				card.Col, card.Pill = "later", "unmapped"
				step.Status = "Unmapped"
				colLater.Cards = append(colLater.Cards, card)
			}
			// Render any additional live work items matching this chunk so none are dropped.
			for _, extra := range ws {
				if extra.WorkID == w.WorkID {
					continue
				}
				extraCard := teamKanbanCard{
					Tag:       "Chunk " + c.ID,
					Title:     extra.Title,
					Note:      extra.Checkpoint,
					Owner:     extra.Owner,
					Href:      "/dashboard/work?store=" + url.QueryEscape(detail.Repository) + "&item=" + url.QueryEscape(extra.WorkID),
					LinkLabel: "Work item",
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
					colYou.Cards = append(colYou.Cards, extraCard)
				case "active":
					extraCard.Col, extraCard.Pill = "doing", "active"
					colDoing.Cards = append(colDoing.Cards, extraCard)
				case "reported":
					extraCard.Col, extraCard.Pill = "next", "in review"
					colNext.Cards = append(colNext.Cards, extraCard)
				case "open":
					extraCard.Col, extraCard.Pill = "next", "open"
					colNext.Cards = append(colNext.Cards, extraCard)
				case "finished":
					if extra.Outcome == "completed" {
						extraCard.Col, extraCard.Pill = "done", "done"
						colDone.Cards = append(colDone.Cards, extraCard)
					}
				}
			}
		} else if !sprintTruncated && !verificationUnreadable && chunkHasTrackedCompletion(c, verifiedPass, verifiedBlock) {
			card.Col, card.Pill = "done", "done (tracked)"
			step.Status, step.Class = "Done", "done"
			doneChunks++
			colDone.Cards = append(colDone.Cards, card)
		} else {
			card.Col, card.Pill = "later", "unmapped"
			step.Status = "Unmapped"
			colLater.Cards = append(colLater.Cards, card)
		}
		detail.Steps = append(detail.Steps, step)
	}

	for _, w := range standaloneWork {
		card := teamKanbanCard{
			Tag:       w.WorkID,
			Title:     w.Title,
			Note:      w.Checkpoint,
			Owner:     w.Owner,
			Href:      "/dashboard/work?store=" + url.QueryEscape(detail.Repository) + "&item=" + url.QueryEscape(w.WorkID),
			LinkLabel: "Work item",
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
			colYou.Cards = append(colYou.Cards, card)
		case "active":
			card.Col, card.Pill = "doing", "active"
			colDoing.Cards = append(colDoing.Cards, card)
		case "reported":
			card.Col, card.Pill = "next", "in review"
			colNext.Cards = append(colNext.Cards, card)
		case "open":
			card.Col, card.Pill = "next", "open"
			colNext.Cards = append(colNext.Cards, card)
		case "finished":
			if w.Outcome == "completed" {
				card.Col, card.Pill = "done", "done"
				colDone.Cards = append(colDone.Cards, card)
			}
		}
	}

	detail.Columns = []teamKanbanColumn{colYou, colDoing, colNext, colLater, colDone}

	chunkTileVal := "—"
	chunkTileNote := "no sprint selected"
	if detail.SelectedSprint != "" {
		chunkTileNote = "no chunks listed"
	}
	if len(chunks) > 0 {
		chunkTileVal = itoaInt(doneChunks) + " / " + itoaInt(len(chunks))
		chunkTileNote = "chunks done"
	}
	openCount := len(colYou.Cards) + len(colDoing.Cards) + len(colNext.Cards) + len(colLater.Cards)
	detail.Summary = []teamSummaryTile{
		{Label: "Chunks", Value: chunkTileVal, Note: chunkTileNote},
		{Label: "Needs decision", Value: itoaInt(len(colYou.Cards)), Note: "waiting cards & blocked"},
		{Label: "In progress", Value: itoaInt(len(colDoing.Cards)), Note: "active items"},
		{Label: "Open items", Value: itoaInt(openCount), Note: "across active columns"},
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
	chunkLinkRe                   = regexp.MustCompile(`^\[([^\]]+)\]\(([^)]+)\)$`)
	chunkLeadingNumRe             = regexp.MustCompile(`^(\d{2,3})\b(?:\s*[:.-]?\s*(.*))?$`)
	verifyListPrefixRe            = regexp.MustCompile(`(?i)^(?:>\s*)*(?:[-*+]\s+|\d+[.)]\s+)?(?:\[[ xX]\]\s+)?`)
	verifyInlineChunkColonRe      = regexp.MustCompile(`(?i)^[*_\x60]*chunks?\s+(.+?)[*_\x60]*\s*[:—][*_\x60]*\s*(.+)$`)
	verifyInlineChunkSpacedDashRe = regexp.MustCompile(`(?i)^[*_\x60]*chunks?\s+(.+?)[*_\x60]*\s+[-–]\s+[*_\x60]*(.+)$`)
	verifyInlineChunkTightDashRe  = regexp.MustCompile(`(?i)^[*_\x60]*chunks?\s+(\d{2,3})[*_\x60]*\s*[-–]\s*[*_\x60]*([^\d].*)$`)
	verifyHeadingChunkRe          = regexp.MustCompile(`(?i)^(#{1,6})[ \t]+[*_\x60]*chunks?\s+(.+)$`)
	verifyLeadingChunksPrefixRe   = regexp.MustCompile(`(?i)^chunks?\s+`)
	verifyChunkRangeRe            = regexp.MustCompile(`(?i)^(\d{2,3})\s*(?:[-–]|to|through)\s*(\d{2,3})$`)
	verifyChunkOnlyRe             = regexp.MustCompile(`^(\d{2,3})$`)
	verifyParenNoteRe             = regexp.MustCompile(`^\([^)]*\)$`)
	verifyAndSepRe                = regexp.MustCompile(`(?i)\band\b`)
	verifyLeadingChunkTokenRe     = regexp.MustCompile(`(?i)^(?:chunks?\s+)?(\d{2,3})(?:(?:[-–]|\s+(?:to|through)\s+)(\d{2,3}))?\b`)
	verifyHeadingConnRe           = regexp.MustCompile(`(?i)^(?:\s*[,;&/+]\s*|\s+and\s+)`)
	verifyStatusLineRe            = regexp.MustCompile(`(?i)^(?:>\s*)*(?:[-*+]\s+|\d+[.)]\s+)?(?:\[[ xX]\]\s+)?[*_\x60]*(?:[^:—–\n]{0,40}\b)?(?:status|verdict|result)(?:\s*\([^)\n]{1,40}\))?[*_\x60]*\s*[:—–-]\s*[*_\x60]*(.+)$`)
	verifyAnyChunkTokenRe         = regexp.MustCompile(`(?i)\bchunks?\s+(\d{2,3})(?:(?:[-–]|\s+(?:to|through)\s+)(\d{2,3}))?\b`)
	verifyFailureWordRe           = regexp.MustCompile(`(?i)\b(?:fail(?:ed|s|ures?|ing)?|blocked|pending|incomplete|rejected|in[- ]progress|not[- ]done|not\s+(?:passed|verified|done|complete|completed|merged)|did\s+not\s+pass|regressed|reverted|skipped|broken|reopened|unverified|flaky|crash(?:e[sd]|ing)?|timed?\s+out)\b`)
	verifyExactPassRe             = regexp.MustCompile(`(?i)^(?:passed|pass|verified|merged|done|complete|completed|shipped)[.!]?$`)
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

func canonicalChunkID(id string) string {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" || trimmed == "*" {
		return trimmed
	}
	n, err := strconv.Atoi(trimmed)
	if err != nil || n < 0 {
		return trimmed
	}
	if n < 100 {
		return fmt.Sprintf("%02d", n)
	}
	return strconv.Itoa(n)
}

func expandChunkRange(startStr, endStr string) []string {
	start, err1 := strconv.Atoi(startStr)
	end, err2 := strconv.Atoi(endStr)
	if err1 != nil || err2 != nil {
		return []string{canonicalChunkID(startStr), canonicalChunkID(endStr)}
	}
	if start > end {
		start, end = end, start
	}
	if end-start > 100 {
		return []string{canonicalChunkID(startStr), canonicalChunkID(endStr)}
	}
	out := make([]string, 0, end-start+1)
	for n := start; n <= end; n++ {
		out = append(out, canonicalChunkID(strconv.Itoa(n)))
	}
	return out
}

func parseChunkTokens(expr string) ([]string, bool) {
	item := strings.TrimSpace(strings.Trim(strings.TrimSpace(expr), "*_`"))
	item = verifyLeadingChunksPrefixRe.ReplaceAllString(item, "")
	item = strings.TrimSpace(item)
	if item == "" {
		return nil, false
	}
	if m := verifyChunkRangeRe.FindStringSubmatch(item); m != nil {
		return expandChunkRange(m[1], m[2]), false
	}
	if m := verifyChunkOnlyRe.FindStringSubmatch(item); m != nil {
		return []string{m[1]}, false
	}
	if m := verifyLeadingChunkTokenRe.FindStringSubmatchIndex(item); m != nil {
		var ids []string
		first := item[m[2]:m[3]]
		if m[4] >= 0 && m[5] >= 0 {
			ids = expandChunkRange(first, item[m[4]:m[5]])
		} else {
			ids = []string{first}
		}
		rest := strings.TrimSpace(item[m[1]:])
		if rest == "" || verifyParenNoteRe.MatchString(rest) {
			return ids, false
		}
		return ids, true
	}
	return nil, true
}

func parseVerificationHeadingChunks(rest string) ([]string, string) {
	s := strings.TrimSpace(rest)
	m := verifyLeadingChunkTokenRe.FindStringSubmatchIndex(s)
	if m == nil {
		return nil, ""
	}
	var ids []string
	appendMatch := func(src string, idx []int) {
		first := src[idx[2]:idx[3]]
		if idx[4] >= 0 && idx[5] >= 0 {
			ids = append(ids, expandChunkRange(first, src[idx[4]:idx[5]])...)
		} else {
			ids = append(ids, first)
		}
	}
	appendMatch(s, m)
	s = s[m[1]:]
	for {
		conn := verifyHeadingConnRe.FindStringIndex(s)
		if conn == nil {
			break
		}
		next := s[conn[1]:]
		nm := verifyLeadingChunkTokenRe.FindStringSubmatchIndex(next)
		if nm == nil {
			break
		}
		appendMatch(next, nm)
		s = next[nm[1]:]
	}
	return ids, strings.TrimLeft(s, "*_`")
}

func matchVerifyInlineChunk(line string) (chunkExpr, status string, ok bool) {
	stripped := strings.TrimSpace(verifyListPrefixRe.ReplaceAllString(line, ""))
	for _, re := range []*regexp.Regexp{verifyInlineChunkColonRe, verifyInlineChunkSpacedDashRe, verifyInlineChunkTightDashRe} {
		if m := re.FindStringSubmatch(stripped); m != nil {
			return m[1], m[2], true
		}
	}
	return "", "", false
}

func parseVerificationChunkCell(cell, selectedSprint string) ([]string, bool) {
	cleaned := strings.TrimSpace(strings.Trim(strings.TrimSpace(cell), "*_`"))
	if cleaned == "" || cleaned == "-" || cleaned == "—" {
		return nil, true
	}
	normalized := verifyAndSepRe.ReplaceAllString(cleaned, ",")
	var ids []string
	unparsed := false
	skippedOtherSprint := false
	for _, part := range strings.FieldsFunc(normalized, func(r rune) bool { return r == ',' || r == ';' || r == '&' || r == '+' }) {
		item := strings.TrimSpace(strings.Trim(strings.TrimSpace(part), "*_`"))
		if item == "" {
			continue
		}
		if strings.Contains(item, "/") {
			slashParts := strings.Split(item, "/")
			if len(slashParts) == 2 {
				prefix := strings.TrimSpace(slashParts[0])
				rest := strings.TrimSpace(slashParts[1])
				isSprintQualifier := !strings.ContainsAny(prefix, " \t()") && (hasSprintDatePrefix(prefix) || (selectedSprint != "" && strings.EqualFold(prefix, selectedSprint)))
				if isSprintQualifier {
					if selectedSprint != "" && strings.EqualFold(prefix, selectedSprint) {
						got, partial := parseChunkTokens(rest)
						if partial {
							unparsed = true
						}
						if len(got) == 0 {
							unparsed = true
						} else {
							ids = append(ids, got...)
						}
					} else if selectedSprint != "" {
						skippedOtherSprint = true
					} else {
						unparsed = true
					}
					continue
				}
			}
			allChunks := true
			var slashIDs []string
			for _, sp := range slashParts {
				got, partial := parseChunkTokens(sp)
				if len(got) == 0 || partial {
					allChunks = false
					break
				}
				slashIDs = append(slashIDs, got...)
			}
			if allChunks {
				ids = append(ids, slashIDs...)
			} else if got, partial := parseChunkTokens(item); len(got) > 0 {
				ids = append(ids, got...)
				if partial {
					unparsed = true
				}
			} else {
				unparsed = true
			}
			continue
		}
		got, partial := parseChunkTokens(item)
		if partial {
			unparsed = true
		}
		if len(got) == 0 {
			unparsed = true
		} else {
			ids = append(ids, got...)
		}
	}
	if len(ids) == 0 && !skippedOtherSprint {
		unparsed = true
	}
	return ids, unparsed
}

func parseVerifiedChunks(ctx context.Context, verificationText, selectedSprint string) (map[string]bool, map[string]bool) {
	passed := map[string]bool{}
	blocked := map[string]bool{}
	if verificationText == "" {
		return passed, blocked
	}
	recordStatus := func(id, status string) {
		cid := canonicalChunkID(id)
		p, b := classifyExplicitStatus(status)
		if b {
			blocked[cid] = true
		} else if p {
			passed[cid] = true
		}
	}
	blockIDs := func(ids []string) {
		for _, id := range ids {
			blocked[canonicalChunkID(id)] = true
		}
	}
	blockFailureTokens := func(text string) bool {
		if !verifyFailureWordRe.MatchString(text) && !strings.ContainsAny(text, "❌✗✘") {
			return false
		}
		matchedExplicit := false
		for _, m := range verifyAnyChunkTokenRe.FindAllStringSubmatch(text, -1) {
			matchedExplicit = true
			if m[2] != "" {
				blockIDs(expandChunkRange(m[1], m[2]))
			} else {
				blocked[canonicalChunkID(m[1])] = true
			}
		}
		if selectedSprint != "" {
			lower := strings.ToLower(text)
			prefix := strings.ToLower(selectedSprint) + "/"
			for idx := strings.Index(lower, prefix); idx >= 0; {
				rest := lower[idx+len(prefix):]
				if m := verifyLeadingChunkTokenRe.FindStringSubmatch(rest); m != nil {
					matchedExplicit = true
					if m[2] != "" {
						blockIDs(expandChunkRange(m[1], m[2]))
					} else {
						blocked[canonicalChunkID(m[1])] = true
					}
				}
				next := strings.Index(lower[idx+len(prefix):], prefix)
				if next < 0 {
					break
				}
				idx += len(prefix) + next
			}
		}
		return matchedExplicit
	}
	recordRow := func(ids []string, unparsed bool, status string) {
		for _, id := range ids {
			recordStatus(id, status)
		}
		if unparsed {
			if _, b := classifyExplicitStatus(status); b {
				blocked["*"] = true
			}
		}
	}
	cleanedVerification, unclosedComment := stripMarkdownHTMLComments(verificationText)
	if unclosedComment {
		blocked["*"] = true
	}
	lines := strings.Split(cleanedVerification, "\n")
	var currentChunks []string
	currentChunkLevel := 0
	inTable := false
	tableChunkCol := -1
	var tableStatusCols []int
	inFence := ""
	for i := 0; i < len(lines); i++ {
		if ctx.Err() != nil {
			return passed, blocked
		}
		raw := lines[i]
		trimmedLeft := strings.TrimLeft(raw, " ")
		if inFence != "" {
			if close := strings.TrimSpace(raw); strings.HasPrefix(close, inFence) && strings.Trim(close, inFence[:1]) == "" {
				inFence = ""
			} else if verifyFailureWordRe.MatchString(raw) || strings.ContainsAny(raw, "❌✗✘") {
				if !blockFailureTokens(raw) {
					if len(currentChunks) > 0 {
						blockIDs(currentChunks)
					} else {
						blocked["*"] = true
					}
				}
			}
			continue
		}
		if fence := fenceOf(trimmedLeft); fence != "" && len(raw)-len(trimmedLeft) < 4 {
			inFence = fence
			inTable, tableChunkCol, tableStatusCols = false, -1, nil
			continue
		}
		line := strings.TrimSpace(raw)
		if line == "" {
			inTable, tableChunkCol, tableStatusCols = false, -1, nil
			continue
		}
		if !strings.Contains(line, "|") {
			inTable, tableChunkCol, tableStatusCols = false, -1, nil
		}
		if strings.HasPrefix(line, "#") {
			level := 0
			for level < len(line) && line[level] == '#' {
				level++
			}
			if level <= 6 && (level == len(line) || line[level] == ' ' || line[level] == '\t') {
				if m := verifyHeadingChunkRe.FindStringSubmatch(line); m != nil {
					if ids, rest := parseVerificationHeadingChunks(m[2]); len(ids) > 0 {
						currentChunks = ids
						currentChunkLevel = len(m[1])
						if verifyFailureWordRe.MatchString(rest) || strings.ContainsAny(rest, "❌✗✘") {
							blockIDs(ids)
							blockFailureTokens(rest)
						}
					} else {
						if level <= currentChunkLevel {
							currentChunks = nil
							currentChunkLevel = 0
						}
						headingText := strings.TrimSpace(line[level:])
						if verifyFailureWordRe.MatchString(headingText) || strings.ContainsAny(headingText, "❌✗✘") {
							if !blockFailureTokens(headingText) {
								if len(currentChunks) > 0 {
									blockIDs(currentChunks)
								} else {
									blocked["*"] = true
								}
							}
						}
					}
				} else {
					if level <= currentChunkLevel {
						currentChunks = nil
						currentChunkLevel = 0
					}
					headingText := strings.TrimSpace(line[level:])
					if sm := verifyStatusLineRe.FindStringSubmatch(headingText); sm != nil {
						recordRow(nil, true, sm[1])
					}
					if verifyFailureWordRe.MatchString(headingText) || strings.ContainsAny(headingText, "❌✗✘") {
						if !blockFailureTokens(headingText) {
							if len(currentChunks) > 0 {
								blockIDs(currentChunks)
							} else {
								blocked["*"] = true
							}
						}
					}
				}
				continue
			}
		}
		if chunkExpr, status, ok := matchVerifyInlineChunk(line); ok {
			ids, unparsed := parseVerificationChunkCell(chunkExpr, selectedSprint)
			recordRow(ids, unparsed, status)
			if verifyFailureWordRe.MatchString(line) || strings.ContainsAny(line, "❌✗✘") {
				if len(ids) == 0 || unparsed {
					blocked["*"] = true
				}
				blockIDs(ids)
				blockFailureTokens(line)
			}
			continue
		}
		if strings.Contains(line, "|") {
			cells := splitMarkdownRow(line)
			if i+1 < len(lines) && strings.Contains(lines[i+1], "|") {
				sep := splitMarkdownRow(lines[i+1])
				if (len(cells) >= 2 || (len(cells) == 1 && strings.HasPrefix(line, "|"))) && len(sep) == len(cells) && isMarkdownSepRow(sep) {
					inTable, tableChunkCol, tableStatusCols = true, -1, nil
					for idx, h := range cells {
						switch strings.ToLower(strings.TrimSpace(strings.Trim(strings.TrimSpace(h), "*_`"))) {
						case "chunk", "chunks":
							tableChunkCol = idx
						case "result", "results", "status", "statuses", "verdict", "verdicts":
							tableStatusCols = append(tableStatusCols, idx)
						}
					}
					i++ // skip separator row
					continue
				}
			}
			if len(tableStatusCols) > 0 {
				var rowIDs []string
				rowUnparsed := false
				if tableChunkCol >= 0 && tableChunkCol < len(cells) {
					rowIDs, rowUnparsed = parseVerificationChunkCell(cells[tableChunkCol], selectedSprint)
				} else if tableChunkCol < 0 && len(currentChunks) > 0 {
					rowIDs = currentChunks
				} else {
					rowUnparsed = true
				}
				statusColSet := make(map[int]bool, len(tableStatusCols))
				for _, col := range tableStatusCols {
					statusColSet[col] = true
					if col < len(cells) {
						recordRow(rowIDs, rowUnparsed, cells[col])
						blockFailureTokens(cells[col])
					}
				}
				for idx, cell := range cells {
					if statusColSet[idx] {
						continue
					}
					if verifyFailureWordRe.MatchString(cell) || strings.ContainsAny(cell, "❌✗✘") {
						if len(rowIDs) == 0 || rowUnparsed {
							blocked["*"] = true
						}
						blockIDs(rowIDs)
						blockFailureTokens(cell)
					}
				}
				continue
			} else if tableChunkCol >= 0 {
				var rowIDs []string
				rowUnparsed := false
				if tableChunkCol < len(cells) {
					rowIDs, rowUnparsed = parseVerificationChunkCell(cells[tableChunkCol], selectedSprint)
				} else {
					rowUnparsed = true
				}
				for idx, cell := range cells {
					if idx == tableChunkCol {
						continue
					}
					if _, b := classifyExplicitStatus(cell); b {
						if len(rowIDs) == 0 || rowUnparsed {
							blocked["*"] = true
						} else {
							blockIDs(rowIDs)
						}
						blockFailureTokens(cell)
					}
				}
				continue
			} else if inTable {
				for idx, cell := range cells {
					nonPass := false
					if len(cells) >= 2 && idx == 0 {
						nonPass = verifyFailureWordRe.MatchString(cell) || strings.ContainsAny(cell, "❌✗✘")
					} else {
						_, nonPass = classifyExplicitStatus(cell)
					}
					if nonPass {
						if !blockFailureTokens(cell) {
							if len(currentChunks) > 0 {
								blockIDs(currentChunks)
							} else {
								blocked["*"] = true
							}
						}
					}
				}
				continue
			}
		}
		if m := verifyStatusLineRe.FindStringSubmatch(line); m != nil {
			if len(currentChunks) > 0 {
				for _, id := range currentChunks {
					recordStatus(id, m[1])
				}
			} else {
				recordRow(nil, true, m[1])
			}
			if verifyFailureWordRe.MatchString(line) || strings.ContainsAny(line, "❌✗✘") {
				matched := blockFailureTokens(line)
				if len(currentChunks) > 0 {
					blockIDs(currentChunks)
				} else if !matched {
					blocked["*"] = true
				}
			}
			continue
		}
		if verifyFailureWordRe.MatchString(line) || strings.ContainsAny(line, "❌✗✘") {
			if !blockFailureTokens(line) {
				if len(currentChunks) > 0 {
					blockIDs(currentChunks)
				} else {
					blocked["*"] = true
				}
			}
		}
	}
	return passed, blocked
}

func chunkHasTrackedCompletion(c sprintChunkSpec, verifiedPass, verifiedBlock map[string]bool) bool {
	cid := canonicalChunkID(c.ID)
	hasPass := cid != "" && verifiedPass[cid]
	hasBlock := cid != "" && (verifiedBlock[cid] || verifiedBlock["*"])
	if c.StatusCol != "" {
		p, b := classifyExplicitStatus(c.StatusCol)
		if b {
			hasBlock = true
		} else if p {
			hasPass = true
		}
	}
	return hasPass && !hasBlock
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
