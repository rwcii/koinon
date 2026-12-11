package core

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	sprintDocMaxBytes = 64 * 1024
	sprintGitTimeout  = 2 * time.Second
	sprintMaxRefs     = 100
	sprintMaxDirs     = 64
	sprintMaxDocs     = 128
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
	GitError       string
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
	Owner            string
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

	// Include repositories that have waiting decisions or work stores even if no active session is currently running.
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

	summaries := make([]teamSummary, 0, len(allRepos))
	for _, repo := range allRepos {
		openWork := 0
		for _, w := range workByRepo[repo] {
			if w.Lifecycle != "finished" {
				openWork++
			}
		}
		activeSprint := ""
		if gitDir, ok := resolveGitDirForTeam(repo); ok {
			if refs, err := gitLocalBranches(ctx, gitDir); err == nil {
				defaultRef := chooseDefaultTeamRef(refs)
				if commit, err := gitResolveCommit(ctx, gitDir, defaultRef); err == nil {
					if dirs, err := gitListSprintDirs(ctx, gitDir, commit); err == nil && len(dirs) > 0 {
						activeSprint = dirs[0]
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

	selectedRepo := strings.TrimSpace(q.Get("repo"))
	if selectedRepo == "" {
		return teamsData{Teams: summaries}, nil
	}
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
	return teamsData{Teams: summaries, Selected: &detail}, nil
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
		if ev.UsedPercent != nil {
			v := &ObservedValue{UsedPercent: ev.UsedPercent}
			ctxPct = formatTeamContextPct(v)
		}
		byRepo[sess.Repository] = append(byRepo[sess.Repository], teamMemberRow{
			Name:       sess.Name,
			Address:    sess.Address,
			Family:     sess.Family,
			Role:       sess.Role,
			State:      sess.State,
			ContextPct: ctxPct,
		})
	}
	if err := rows.Err(); err != nil {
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
	if v == nil || v.UsedPercent == nil {
		return "—"
	}
	val := int(*v.UsedPercent)
	if val < 0 {
		val = 0
	}
	return strings.TrimSpace(itoaInt(val)) + "%"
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
	for pageNum := 0; pageNum < 2; pageNum++ {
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
	byRepo := map[string][]teamWorkRow{}
	rows, err := s.db.QueryContext(ctx, `SELECT m.repository,w.work_id,w.title,w.lifecycle,COALESCE(w.outcome,''),COALESCE(w.last_writer,''),COALESCE(w.proposed_assignee,''),w.blocker,w.checkpoint
		FROM work_items w JOIN memory_stores m ON m.store_id=w.store
		WHERE m.repository!='' ORDER BY m.repository,w.work_id LIMIT 500`)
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
	var verificationText string
	var sprintDocText string

	if gitDir, ok := resolveGitDirForTeam(repo); ok {
		refs, err := gitLocalBranches(ctx, gitDir)
		if err != nil {
			detail.GitError = "Could not list local Git branches."
		} else {
			selectedRef := chooseDefaultTeamRef(refs)
			if reqRef != "" {
				if reqRef != "HEAD" && !slices.Contains(refs, reqRef) {
					return teamDetail{}, ErrInvalid
				}
				selectedRef = reqRef
			}
			detail.SelectedRef = selectedRef
			for _, ref := range refs {
				detail.Refs = append(detail.Refs, teamNavLink{
					Label:   ref,
					Value:   ref,
					Href:    teamHref(repo, ref, "", ""),
					Current: ref == selectedRef,
				})
			}

			// Pin the selected local ref to one immutable commit SHA for this render.
			commit, err := gitResolveCommit(ctx, gitDir, selectedRef)
			if err != nil {
				detail.GitError = "Selected Git ref has no readable commit."
			} else {
				detail.ResolvedCommit = commit
				if len(commit) > 12 {
					detail.ResolvedCommit = commit[:12]
				}
				sprintDirs, err := gitListSprintDirs(ctx, gitDir, commit)
				if err == nil && len(sprintDirs) > 0 {
					selectedSprint := sprintDirs[0]
					if reqSprint != "" {
						if !slices.Contains(sprintDirs, reqSprint) {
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

					blobs, err := gitListSprintMarkdownBlobs(ctx, gitDir, commit, selectedSprint)
					if err == nil {
						blobByPath := make(map[string]sprintBlob, len(blobs))
						for _, b := range blobs {
							blobByPath[b.Path] = b
						}
						if b, ok := blobByPath["sprint.md"]; ok {
							if txt, _, err := gitReadBlob(ctx, gitDir, b.OID); err == nil {
								sprintDocText = txt
								chunks = parseSprintChunkTable(txt, blobByPath)
							}
						}
						if b, ok := blobByPath["verification.md"]; ok {
							if txt, _, err := gitReadBlob(ctx, gitDir, b.OID); err == nil {
								verificationText = txt
							}
						}
						selectedDoc := reqDoc
						if selectedDoc == "" && len(blobs) > 0 {
							if _, ok := blobByPath["sprint.md"]; ok {
								selectedDoc = "sprint.md"
							} else {
								selectedDoc = blobs[0].Path
							}
						}
						if selectedDoc != "" {
							b, ok := blobByPath[selectedDoc]
							if !ok {
								return teamDetail{}, ErrInvalid
							}
							detail.SelectedDoc = selectedDoc
							if txt, trunc, err := gitReadBlob(ctx, gitDir, b.OID); err == nil {
								detail.DocContent = txt
								detail.DocTruncated = trunc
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
					}
				} else if reqSprint != "" {
					return teamDetail{}, ErrInvalid
				}
			}
		}
	} else if reqRef != "" || reqSprint != "" || reqDoc != "" {
		return teamDetail{}, ErrInvalid
	}

	buildKanbanAndSummary(&detail, chunks, sprintDocText, verificationText, waitingCards, workItems)
	return detail, nil
}

func buildKanbanAndSummary(detail *teamDetail, chunks []sprintChunkSpec, sprintDocText, verificationText string, waitingCards []DecisionSummary, workItems []teamWorkRow) {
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
			Href:      "/dashboard/decisions?card=" + url.QueryEscape(dc.Reference),
			LinkLabel: "Open card",
		})
	}

	// Exact sprint-qualified chunk correlation (<sprint>/<NN>). Ambiguous or bare work stays standalone.
	matchedByChunk := map[string][]teamWorkRow{}
	var standaloneWork []teamWorkRow
	for _, w := range workItems {
		if w.Lifecycle == "finished" && w.Outcome == "withdrawn" {
			continue // withdrawn is never mapped to Done or active Kanban columns
		}
		if detail.SelectedSprint != "" && len(chunks) > 0 {
			var matches []string
			for _, c := range chunks {
				if workMatchesSprintChunk(w, detail.SelectedSprint, c.ID) {
					matches = append(matches, c.ID)
				}
			}
			if len(matches) == 1 {
				matchedByChunk[matches[0]] = append(matchedByChunk[matches[0]], w)
				continue
			}
		}
		standaloneWork = append(standaloneWork, w)
	}

	doneChunks := 0
	for _, c := range chunks {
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
				card.Owner = w.ProposedAssignee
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
		} else if chunkHasTrackedCompletion(c, sprintDocText, verificationText) {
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
		owner := w.Owner
		if owner == "" {
			owner = w.ProposedAssignee
		}
		card := teamKanbanCard{
			Tag:       w.WorkID,
			Title:     w.Title,
			Note:      w.Checkpoint,
			Owner:     owner,
			Href:      "/dashboard/work?repo=" + url.QueryEscape(detail.Repository) + "&id=" + url.QueryEscape(w.WorkID),
			LinkLabel: "Work item",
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

func workMatchesSprintChunk(w teamWorkRow, sprint, chunkID string) bool {
	if sprint == "" || chunkID == "" {
		return false
	}
	key := strings.ToLower(sprint + "/" + chunkID)
	for _, field := range []string{strings.ToLower(w.WorkID), strings.ToLower(w.Title)} {
		idx := strings.Index(field, key)
		for idx >= 0 {
			beforeOK := idx == 0 || !isKeyWordChar(field[idx-1])
			end := idx + len(key)
			afterOK := end == len(field) || !isKeyWordChar(field[end])
			if beforeOK && afterOK {
				return true
			}
			next := strings.Index(field[idx+1:], key)
			if next < 0 {
				break
			}
			idx += 1 + next
		}
	}
	return false
}

func isKeyWordChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '_' || b == '-'
}

var (
	chunkLinkRe       = regexp.MustCompile(`^\[([^\]]+)\]\(([^)]+)\)$`)
	chunkLeadingNumRe = regexp.MustCompile(`^(\d{2,3})\b(?:\s*[:.-]?\s*(.*))?$`)
)

func parseSprintChunkTable(md string, blobs map[string]sprintBlob) []sprintChunkSpec {
	lines := strings.Split(md, "\n")
	var chunks []sprintChunkSpec
	for i := 0; i < len(lines)-2; i++ {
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
			switch strings.ToLower(strings.TrimSpace(h)) {
			case "chunk":
				chunkCol = idx
			case "complete outcome", "outcome", "summary", "goal":
				outcomeCol = idx
			case "issues", "issue":
				issuesCol = idx
			case "depends on", "dependencies", "after":
				depCol = idx
			case "status", "state":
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
	s = strings.TrimSuffix(s, "|")
	parts := strings.Split(s, "|")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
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

func chunkHasTrackedCompletion(c sprintChunkSpec, _, verificationText string) bool {
	if c.StatusCol != "" {
		lower := strings.ToLower(c.StatusCol)
		for _, kw := range []string{"done", "complete", "merged", "shipped"} {
			if strings.HasPrefix(lower, kw) {
				return true
			}
		}
	}
	if verificationText != "" && c.ID != "" {
		needle := "chunk " + strings.ToLower(c.ID)
		for _, line := range strings.Split(verificationText, "\n") {
			lower := strings.ToLower(strings.TrimSpace(line))
			if !strings.Contains(lower, needle) {
				continue
			}
			if strings.Contains(lower, "passed") || strings.Contains(lower, "verified") || strings.Contains(lower, "merged") || strings.Contains(lower, "done") {
				return true
			}
		}
	}
	return false
}

// --- Read-only Git helpers (committed regular blobs only; no symlinks or untracked files) ---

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

func runTeamGit(ctx context.Context, gitDir string, args ...string) ([]byte, error) {
	tctx, cancel := context.WithTimeout(ctx, sprintGitTimeout)
	defer cancel()
	full := append([]string{"--git-dir=" + gitDir}, args...)
	cmd := exec.CommandContext(tctx, "git", full...)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return stdout.Bytes(), nil
}

func gitLocalBranches(ctx context.Context, gitDir string) ([]string, error) {
	out, err := runTeamGit(ctx, gitDir, "for-each-ref", "--format=%(refname:short)", "refs/heads/")
	if err != nil {
		return nil, err
	}
	var refs []string
	for _, line := range strings.Split(string(out), "\n") {
		if ref := strings.TrimSpace(line); ref != "" {
			refs = append(refs, ref)
			if len(refs) >= sprintMaxRefs {
				break
			}
		}
	}
	sort.Strings(refs)
	return refs, nil
}

func chooseDefaultTeamRef(refs []string) string {
	if slices.Contains(refs, "develop") {
		return "develop"
	}
	if slices.Contains(refs, "main") {
		return "main"
	}
	return "HEAD"
}

func gitResolveCommit(ctx context.Context, gitDir, ref string) (string, error) {
	target := ref
	if ref != "HEAD" {
		target = "refs/heads/" + ref
	}
	out, err := runTeamGit(ctx, gitDir, "rev-parse", "--verify", "--quiet", target+"^{commit}")
	if err != nil {
		return "", err
	}
	commit := strings.TrimSpace(string(out))
	if len(commit) < 7 {
		return "", errors.New("invalid commit")
	}
	return commit, nil
}

func gitListSprintDirs(ctx context.Context, gitDir, commit string) ([]string, error) {
	out, err := runTeamGit(ctx, gitDir, "ls-tree", "-z", commit, "--", "docs/sprints/")
	if err != nil {
		return nil, err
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
		if len(dirs) >= sprintMaxDirs {
			break
		}
	}
	sort.Slice(dirs, func(i, j int) bool { return dirs[i] > dirs[j] })
	return dirs, nil
}

func gitListSprintMarkdownBlobs(ctx context.Context, gitDir, commit, sprint string) ([]sprintBlob, error) {
	prefix := "docs/sprints/" + sprint + "/"
	out, err := runTeamGit(ctx, gitDir, "ls-tree", "-r", "-z", commit, "--", prefix)
	if err != nil {
		return nil, err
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
		if rel == rawPath || rel == "" || strings.HasPrefix(rel, "/") || strings.Contains(rel, "..") || !strings.HasSuffix(strings.ToLower(rel), ".md") {
			continue
		}
		blobs = append(blobs, sprintBlob{Path: path.Clean(rel), OID: fields[2]})
		if len(blobs) >= sprintMaxDocs {
			break
		}
	}
	sort.Slice(blobs, func(i, j int) bool { return blobs[i].Path < blobs[j].Path })
	return blobs, nil
}

func gitReadBlob(ctx context.Context, gitDir, oid string) (string, bool, error) {
	tctx, cancel := context.WithTimeout(ctx, sprintGitTimeout)
	defer cancel()
	cmd := exec.CommandContext(tctx, "git", "--git-dir="+gitDir, "cat-file", "blob", oid)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", false, err
	}
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return "", false, err
	}
	raw, readErr := io.ReadAll(io.LimitReader(stdout, sprintDocMaxBytes+1))
	_ = stdout.Close()
	waitErr := cmd.Wait()
	truncated := len(raw) > sprintDocMaxBytes
	if truncated {
		raw = raw[:sprintDocMaxBytes]
		// Trim trailing incomplete UTF-8 sequence if cut mid-rune.
		for len(raw) > 0 && !utf8.Valid(raw) {
			raw = raw[:len(raw)-1]
		}
	} else if waitErr != nil {
		return "", false, waitErr
	}
	if readErr != nil {
		return "", false, readErr
	}
	if !utf8.Valid(raw) {
		return "", false, errors.New("non-utf8 blob")
	}
	return string(raw), truncated, nil
}
