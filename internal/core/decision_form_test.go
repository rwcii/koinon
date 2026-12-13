package core

import (
	"context"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

const goodCardContext = "- One fact. Source: a file, 2026-11-07.\n  It continues here.\n\n- Another fact. Source: #1, 2026-11-07.\n1. A numbered fact.\n"

const goodCardRecommendation = "## Recommendation: Do the thing\n\n**What:**\n1. A step.\n\n**Why:** The defect.\n\n" +
	"**Fast or complete:** Complete.\n\n**Fix loop:** No. The first round.\n\n**On track:** On track: #1.\n\n**Corrections from the peer:** One.\n\n**Open disagreements:** none\n\n" +
	"**Other options:**\n- Another.\n\n**A separate choice, which you can add to any option:** One.\n"

func notesHave(notes []string, part string) bool {
	for _, note := range notes {
		if strings.Contains(note, part) {
			return true
		}
	}
	return false
}

func TestCardFormNotes(t *testing.T) {
	parallelTest(t)
	if notes := CardFormNotes("decision", goodCardContext, goodCardRecommendation); notes != nil {
		t.Fatalf("a card in the form has notes: %q", notes)
	}
	minimal := "## Recommendation: x\n**What:** a\n**Why:** b\n**Fast or complete:** c\n**Fix loop:** no\n**On track:** on track"
	if notes := CardFormNotes("decision", "- a", minimal); notes != nil {
		t.Fatalf("the optional labels are optional: %q", notes)
	}
	// An indented list and an indented continuation are a list, as the dashboard renders them.
	for _, indent := range []string{" ", "  ", "   "} {
		context := indent + "- A fact.\n" + indent + "  It continues.\n\tSo does this.\n" + indent + "2. Another fact."
		if rendered := string(renderMarkdown(context)); !strings.Contains(rendered, "<li>") {
			t.Fatalf("not rendered as a list: %q", rendered)
		}
		if notes := CardFormNotes("decision", context, minimal); notes != nil {
			t.Fatalf("%d-space list: %q", len(indent), notes)
		}
	}
	for _, kind := range []string{"task", "fyi"} {
		if notes := CardFormNotes(kind, "prose", "prose"); notes != nil {
			t.Fatalf("%s has notes: %q", kind, notes)
		}
	}
	cases := []struct {
		name, context, recommendation, want string
	}{
		{"prose context", "A paragraph.\n", minimal, "list of facts"},
		{"prose after a list", "- a\nA paragraph.\n", minimal, "list of facts"},
		{"empty context", "", minimal, "list of facts"},
		{"blank context", " \n\n", minimal, "list of facts"},
		{"code block, not a list", "    - a\n", minimal, "list of facts"},
		{"indented text first", "  text\n- a\n", minimal, "list of facts"},
		{"no heading", "- a", "Recommendation: x\n**What:** a\n**Why:** b\n**Fast or complete:** c", "## Recommendation:"},
		{"heading not first", "- a", "Text.\n## Recommendation: x\n**What:** a\n**Why:** b\n**Fast or complete:** c", "## Recommendation:"},
		{"no What", "- a", "## Recommendation: x\n**Why:** b\n**Fast or complete:** c", "add **What:**"},
		{"no Why", "- a", "## Recommendation: x\n**What:** a\n**Fast or complete:** c", "add **Why:**"},
		{"no Fast", "- a", "## Recommendation: x\n**What:** a\n**Why:** b\n**Fix loop:** no\n**On track:** on track", "add **Fast or complete:**"},
		{"no Fix loop", "- a", "## Recommendation: x\n**What:** a\n**Why:** b\n**Fast or complete:** c\n**On track:** on track", "add **Fix loop:**"},
		{"no On track", "- a", "## Recommendation: x\n**What:** a\n**Why:** b\n**Fast or complete:** c\n**Fix loop:** no", "add **On track:**"},
		{"On track before Fix loop", "- a", "## Recommendation: x\n**What:** a\n**Why:** b\n**Fast or complete:** c\n**On track:** on track\n**Fix loop:** no", "order"},
		{"Fix loop before Fast", "- a", "## Recommendation: x\n**What:** a\n**Why:** b\n**Fix loop:** no\n**Fast or complete:** c\n**On track:** on track", "order"},
		{"a label inside a sentence", "- a", "## Recommendation: x\nSee **What:** a\n**Why:** b\n**Fast or complete:** c", "add **What:**"},
		{"required out of order", "- a", "## Recommendation: x\n**Why:** b\n**What:** a\n**Fast or complete:** c", "order"},
		{"optional before required", "- a", "## Recommendation: x\n**Other options:** o\n**What:** a\n**Why:** b\n**Fast or complete:** c", "order"},
		{"optional out of order", "- a", minimal + "\n**Other options:** o\n**Open disagreements:** d", "order"},
		{"long context", "- " + strings.Repeat("a", cardContextRunes), minimal, "2502 characters"},
		{"long recommendation", "- a", minimal + "\n" + strings.Repeat("a", cardRecommendationRunes), "characters; keep it to 3000"},
	}
	for _, c := range cases {
		if notes := CardFormNotes("decision", c.context, c.recommendation); !notesHave(notes, c.want) {
			t.Errorf("%s: notes %q, want %q", c.name, notes, c.want)
		}
	}
}

// Fix loop and On track start with one whole fixed answer, in any case, then the end of the
// line, a space or tab, or sentence punctuation (CARD-LOOP-SCOPE in PDR 007, Decision 1).
func TestCardFormAnswers(t *testing.T) {
	parallelTest(t)
	card := func(fix, track string) string {
		return "## Recommendation: x\n**What:** a\n**Why:** b\n**Fast or complete:** c\n**Fix loop:**" + fix + "\n**On track:**" + track
	}
	for _, fix := range []string{" no", " yes", " No.", " YES, the third round: A-1, A-2.", "\tno", " no; first", " yes!", " no?",
		" no:", "  no", "no"} {
		if notes := CardFormNotes("decision", "- a", card(fix, " on track")); notes != nil {
			t.Errorf("Fix loop %q: %q", fix, notes)
		}
	}
	for _, track := range []string{" on track", " off track", " On Track.", " OFF TRACK: a side task that nobody approved.",
		" on track, #1", "\ton track"} {
		if notes := CardFormNotes("decision", "- a", card(" no", track)); notes != nil {
			t.Errorf("On track %q: %q", track, notes)
		}
	}
	for _, fix := range []string{"", " ", " nope", " no1", " no_more", " none", " not yet", " maybe", " -no", " (no)", " no-op"} {
		notes := CardFormNotes("decision", "- a", card(fix, " on track"))
		if !reflect.DeepEqual(notes, []string{`recommendation: start **Fix loop:** with "yes" or "no".`}) {
			t.Errorf("Fix loop %q: %q", fix, notes)
		}
	}
	for _, track := range []string{"", " on trackless", " on track1", " on", " track", " ontrack", " on  track", " partly on track", " on track_"} {
		notes := CardFormNotes("decision", "- a", card(" no", track))
		if !reflect.DeepEqual(notes, []string{`recommendation: start **On track:** with "on track" or "off track".`}) {
			t.Errorf("On track %q: %q", track, notes)
		}
	}
	// The answer is on the label line: an answer on the next line is not one.
	if notes := CardFormNotes("decision", "- a", card("\nno", " on track")); !notesHave(notes, "start **Fix loop:**") {
		t.Errorf("answer on the next line: %q", notes)
	}
}

// The sizes count characters, not bytes: short-block soft targets pass without notes,
// over-target cards get advisory soft notes, over-ceiling cards get ceiling notes, and
// dense blocks (>300 runes) get density notes.
func TestCardFormNotesSizes(t *testing.T) {
	parallelTest(t)
	minimal := "## Recommendation: x\n**What:** a\n**Why:** b\n**Fast or complete:** c\n**Fix loop:** no\n**On track:** on track\n"
	repeatBullets := func(target int) string {
		// Each bullet "- é...é\n" is 100 runes (<= cardDenseBlockRunes), so density does not fire.
		const item = "- " + "ééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééé" + "\n" // 100 runes
		var b strings.Builder
		for utf8.RuneCountInString(b.String())+100 <= target {
			b.WriteString(item)
		}
		rem := target - utf8.RuneCountInString(b.String())
		if rem >= 2 {
			b.WriteString("- ")
			b.WriteString(strings.Repeat("é", rem-2))
		} else if rem == 1 {
			b.WriteString("é")
		}
		return b.String()
	}

	ctxSoft := repeatBullets(cardContextSoftRunes)
	if notes := CardFormNotes("decision", ctxSoft, minimal); notes != nil {
		t.Fatalf("context at soft target: %q", notes)
	}
	if notes := CardFormNotes("decision", ctxSoft+"é", minimal); !notesHave(notes, "soft target 1200") {
		t.Fatalf("context over soft target: %q", notes)
	}
	ctxMax := repeatBullets(cardContextRunes)
	if notes := CardFormNotes("decision", ctxMax, minimal); !notesHave(notes, "soft target 1200") || notesHave(notes, "keep it to 2500") {
		t.Fatalf("context at ceiling: %q", notes)
	}
	if notes := CardFormNotes("decision", ctxMax+"é", minimal); !notesHave(notes, "2501 characters; keep it to 2500") || notesHave(notes, "soft target 1200") {
		t.Fatalf("context over ceiling: %q", notes)
	}

	recSoft := minimal + repeatBullets(cardRecommendationSoftRunes-utf8.RuneCountInString(minimal))
	if notes := CardFormNotes("decision", "- a", recSoft); notes != nil {
		t.Fatalf("recommendation at soft target: %q", notes)
	}
	if notes := CardFormNotes("decision", "- a", recSoft+"é"); !notesHave(notes, "soft target 1500") {
		t.Fatalf("recommendation over soft target: %q", notes)
	}
	recMax := minimal + repeatBullets(cardRecommendationRunes-utf8.RuneCountInString(minimal))
	if notes := CardFormNotes("decision", "- a", recMax); !notesHave(notes, "soft target 1500") || notesHave(notes, "keep it to 3000") {
		t.Fatalf("recommendation at ceiling: %q", notes)
	}
	if notes := CardFormNotes("decision", "- a", recMax+"é"); !notesHave(notes, "3001 characters; keep it to 3000") || notesHave(notes, "soft target 1500") {
		t.Fatalf("recommendation over ceiling: %q", notes)
	}

	// Dense single-block checks: <=300 runes passes, 301 runes triggers density note, fenced code is ignored.
	denseCtx := "- " + strings.Repeat("a", cardDenseBlockRunes-2)
	if notes := CardFormNotes("decision", denseCtx, minimal); notes != nil {
		t.Fatalf("context block at dense limit: %q", notes)
	}
	if notes := CardFormNotes("decision", denseCtx+"a", minimal); !notesHave(notes, "exceed 300 characters") {
		t.Fatalf("context block over dense limit: %q", notes)
	}
	denseRec := minimal + "\n" + strings.Repeat("a", cardDenseBlockRunes)
	if notes := CardFormNotes("decision", "- a", denseRec); notes != nil {
		t.Fatalf("recommendation block at dense limit: %q", notes)
	}
	if notes := CardFormNotes("decision", "- a", denseRec+"a"); !notesHave(notes, "exceed 300 characters") {
		t.Fatalf("recommendation block over dense limit: %q", notes)
	}
	fencedRec := minimal + "```\n" + strings.Repeat("a", cardDenseBlockRunes+50) + "\n```"
	if notes := CardFormNotes("decision", "- a", fencedRec); notes != nil {
		t.Fatalf("fenced code block should not trigger density note: %q", notes)
	}
}

// The text that an author reads says the sizes that the daemon checks.
func TestCardFormTextNamesTheSizes(t *testing.T) {
	parallelTest(t)
	if !strings.Contains(CardContextForm, "at most "+strconv.Itoa(cardContextRunes)+" characters") {
		t.Fatalf("context form: %q", CardContextForm)
	}
	if !strings.Contains(CardRecommendationForm, "at most "+strconv.Itoa(cardRecommendationRunes)+" characters") {
		t.Fatalf("recommendation form: %q", CardRecommendationForm)
	}
	for _, label := range append(append([]string{}, cardRequired...), cardOptional...) {
		if !strings.Contains(strings.ReplaceAll(CardRecommendationForm, "\n", " "), label) {
			t.Fatalf("recommendation form has no %s", label)
		}
	}
}

// A create reply notes the created text, a replay repeats those notes after the card was
// repaired, and an edit notes the merged item. A note refuses nothing and changes no state.
func TestDecisionFormNotesInReplies(t *testing.T) {
	parallelTest(t)
	d, root := startTestDaemon(t)
	secret, err := ReadSecret(root)
	if err != nil {
		t.Fatal(err)
	}
	address := d.Addresses()[0]
	if _, err := d.store.Register(context.Background(), Registration{Family: "deepseek", ID: "synthetic-dsh-form", Directory: t.TempDir(), TTLSeconds: 60}); err != nil {
		t.Fatal(err)
	}
	caller := Key{"deepseek", "synthetic-dsh-form"}
	// The writes of this test send an explicit empty recipient list, so only the text form
	// gives notes; TestCardRecipientNotes checks the recipients note.
	body := map[string]any{"caller": caller, "reference": "FORM-1", "title": "Synthetic", "kind": "decision",
		"context": "A paragraph.", "recommendation": "Prose.", "changes": "none", "recipients": []string{}, "key": "form-key", "deadline": d.store.clock() + 600}
	notes := func(result map[string]any) []any {
		list, _ := result["result"].(map[string]any)["form_notes"].([]any)
		return list
	}
	status, created := post(t, address, secret, "/v1/decisions/create", body)
	first := notes(created)
	if status != 200 || len(first) != 7 || created["result"].(map[string]any)["state"] != "active" {
		t.Fatalf("create: %d %v", status, created)
	}
	status, edited := post(t, address, secret, "/v1/decisions/edit", map[string]any{"caller": caller, "reference": "FORM-1", "if_revision": 1,
		"context": goodCardContext, "recipients": []string{}})
	if status != 200 || len(notes(edited)) != 6 || edited["result"].(map[string]any)["revision"] != 2.0 {
		t.Fatalf("partial edit checks the merged item: %d %v", status, edited)
	}
	status, edited = post(t, address, secret, "/v1/decisions/edit", map[string]any{"caller": caller, "reference": "FORM-1", "if_revision": 2,
		"recommendation": goodCardRecommendation, "recipients": []string{}})
	if _, present := edited["result"].(map[string]any)["form_notes"]; status != 200 || present {
		t.Fatalf("a repaired card has no notes: %d %v", status, edited)
	}
	status, replayed := post(t, address, secret, "/v1/decisions/create", body)
	result := replayed["result"].(map[string]any)
	if status != 200 || result["duplicate"] != true || result["revision"] != 1.0 || !reflect.DeepEqual(notes(replayed), first) {
		t.Fatalf("replay: %d %v", status, replayed)
	}
	status, got := post(t, address, secret, "/v1/decisions/get", map[string]any{"caller": caller, "reference": "FORM-1"})
	item := got["result"].(map[string]any)
	if _, present := item["form_notes"]; status != 200 || present || item["revision"] != 3.0 || item["state"] != "active" {
		t.Fatalf("get after the replay: %d %v", status, got)
	}
	status, task := post(t, address, secret, "/v1/decisions/create", map[string]any{"caller": caller, "reference": "FORM-2", "title": "Synthetic",
		"kind": "task", "context": "A paragraph.", "changes": "none", "recipients": []string{}, "key": "form-task", "deadline": d.store.clock() + 600})
	if _, present := task["result"].(map[string]any)["form_notes"]; status != 200 || present {
		t.Fatalf("task: %d %v", status, task)
	}
}

// A decision or task card that leaves recipients out gets the recipients note and stores
// none (#805). An explicit empty list stores none and gets no note. An fyi card and a named
// recipient get none.
func TestCardRecipientNotes(t *testing.T) {
	parallelTest(t)
	d, root := startTestDaemon(t)
	secret, err := ReadSecret(root)
	if err != nil {
		t.Fatal(err)
	}
	address := d.Addresses()[0]
	if _, err := d.store.Register(context.Background(), Registration{Family: "deepseek", ID: "synthetic-dsh-recipients", Directory: t.TempDir(), TTLSeconds: 60}); err != nil {
		t.Fatal(err)
	}
	caller := Key{"deepseek", "synthetic-dsh-recipients"}
	hasNote := func(result map[string]any) bool {
		list, _ := result["result"].(map[string]any)["form_notes"].([]any)
		for _, note := range list {
			if note == CardRecipientsNote {
				return true
			}
		}
		return false
	}
	create := func(reference, kind string, recipients any) map[string]any {
		t.Helper()
		body := map[string]any{"caller": caller, "reference": reference, "title": "Synthetic", "kind": kind,
			"context": goodCardContext, "recommendation": goodCardRecommendation, "changes": "none", "key": "key-" + reference, "deadline": d.store.clock() + 600}
		if recipients != nil {
			body["recipients"] = recipients
		}
		status, created := post(t, address, secret, "/v1/decisions/create", body)
		if status != 200 {
			t.Fatalf("create %s: %d %v", reference, status, created)
		}
		return created
	}
	edit := func(reference string, fields map[string]any) map[string]any {
		t.Helper()
		body := map[string]any{"caller": caller, "reference": reference, "if_revision": 1}
		for k, v := range fields {
			body[k] = v
		}
		status, edited := post(t, address, secret, "/v1/decisions/edit", body)
		if status != 200 {
			t.Fatalf("edit %s: %d %v", reference, status, edited)
		}
		return edited
	}
	for _, c := range []struct {
		reference, kind string
		recipients      any
		want            bool
	}{
		{"R-decision", "decision", nil, true},
		{"R-task", "task", nil, true},
		{"R-fyi", "fyi", nil, false},
		{"R-empty", "decision", []string{}, false},
		{"R-named", "decision", []string{"synthetic-peer"}, false},
	} {
		created := create(c.reference, c.kind, c.recipients)
		if got := hasNote(created); got != c.want {
			t.Fatalf("create %s: recipients note %v, want %v", c.reference, got, c.want)
		}
		recipients, _ := created["result"].(map[string]any)["recipients"].([]any)
		wantCount := 0
		if c.reference == "R-named" {
			wantCount = 1
		}
		if len(recipients) != wantCount {
			t.Fatalf("create %s stored %d recipients, want %d", c.reference, len(recipients), wantCount)
		}
	}
	if !hasNote(edit("R-decision", map[string]any{"order": 2})) {
		t.Fatal("an edit that leaves recipients out of a decision card with none needs the recipients note")
	}
	if hasNote(edit("R-task", map[string]any{"recipients": []string{"synthetic-peer"}})) {
		t.Fatal("an edit that names a recipient has the recipients note")
	}
	if hasNote(edit("R-named", map[string]any{"order": 2})) {
		t.Fatal("an edit of a card with a recipient has the recipients note")
	}
	if hasNote(edit("R-empty", map[string]any{"recipients": []string{}})) {
		t.Fatal("an edit to an explicit empty list has the recipients note")
	}
}

func TestCardFYINote(t *testing.T) {
	parallelTest(t)
	d, root := startTestDaemon(t)
	secret, err := ReadSecret(root)
	if err != nil {
		t.Fatal(err)
	}
	address := d.Addresses()[0]
	if _, err := d.store.Register(context.Background(), Registration{Family: "deepseek", ID: "synthetic-dsh-fyi-note", Directory: t.TempDir(), TTLSeconds: 60}); err != nil {
		t.Fatal(err)
	}
	caller := Key{"deepseek", "synthetic-dsh-fyi-note"}
	hasFYINote := func(body map[string]any) bool {
		result, _ := body["result"].(map[string]any)
		notes, _ := result["form_notes"].([]any)
		for _, note := range notes {
			if note == CardFYINote {
				return true
			}
		}
		return false
	}
	create := func(reference, kind, recommendation string, commands []string) map[string]any {
		t.Helper()
		body := map[string]any{
			"caller": caller, "reference": reference, "title": "Synthetic", "kind": kind,
			"context": goodCardContext, "changes": "none", "key": "key-" + reference, "deadline": d.store.clock() + 600,
			"recipients": []string{},
		}
		if recommendation != "" {
			body["recommendation"] = recommendation
		}
		if commands != nil {
			body["commands"] = commands
		}
		status, created := post(t, address, secret, "/v1/decisions/create", body)
		if status != 200 {
			t.Fatalf("create %s: %d %v", reference, status, created)
		}
		return created
	}
	edit := func(reference string, rev int64, fields map[string]any) map[string]any {
		t.Helper()
		body := map[string]any{"caller": caller, "reference": reference, "if_revision": rev}
		for k, v := range fields {
			body[k] = v
		}
		status, edited := post(t, address, secret, "/v1/decisions/edit", body)
		if status != 200 {
			t.Fatalf("edit %s: %d %v", reference, status, edited)
		}
		return edited
	}
	for _, c := range []struct {
		reference, kind, rec string
		cmds                 []string
		want                 bool
	}{
		{"FYI-plain", "fyi", "", nil, false},
		{"FYI-rec", "fyi", "Please confirm", nil, true},
		{"FYI-cmd", "fyi", "", []string{"echo hi"}, true},
		{"FYI-both", "fyi", "Please confirm", []string{"echo hi"}, true},
		{"DEC-both", "decision", goodCardRecommendation, []string{"echo hi"}, false},
		{"TASK-both", "task", "Please do this", []string{"echo hi"}, false},
	} {
		created := create(c.reference, c.kind, c.rec, c.cmds)
		if got := hasFYINote(created); got != c.want {
			t.Fatalf("create %s: fyi note %v, want %v", c.reference, got, c.want)
		}
	}
	// Editing an fyi card to clear recommendation and commands removes the note.
	if hasFYINote(edit("FYI-both", 1, map[string]any{"recommendation": "", "commands": []string{}})) {
		t.Fatal("edit clearing recommendation and commands on fyi still has fyi note")
	}
	// Editing an fyi card to kind decision removes the fyi note.
	if hasFYINote(edit("FYI-rec", 1, map[string]any{"kind": "decision"})) {
		t.Fatal("edit changing fyi to decision still has fyi note")
	}
	// Editing a plain fyi card to add a command triggers the fyi note.
	if !hasFYINote(edit("FYI-plain", 1, map[string]any{"commands": []string{"echo hi"}})) {
		t.Fatal("edit adding commands to fyi missing fyi note")
	}
}
