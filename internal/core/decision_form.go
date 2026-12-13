package core

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// The card form reaches an author at each write (CARD-FORM-AT-WRITE-635 in PDR 007,
// Decision 1, #635): the tool field text and the command usage hold these rules, and the
// create and edit replies hold CardFormNotes. A session can lose the guide at a compaction;
// the tool text and the reply come with each write. The replies also hold
// CardRecipientsNote, from PDR 007, Decision 4 (#805).
const (
	cardContextRunes            = 2500
	cardContextSoftRunes        = 1200
	cardRecommendationRunes     = 3000
	cardRecommendationSoftRunes = 1500
	cardDenseBlockRunes         = 300

	// The card form rules are shared by the tool field text and the command usage.
	CardTitleForm = "The action, in one line."
	// CardKindForm explains decision/task/fyi selection at write time (PDR 007, Decision 1; #1062).
	CardKindForm  = "decision, task, or fyi. Use decision or task when action or an answer is needed."
	CardWhereForm = "For a GitHub merge-only card, use OWNER/REPO#PR->BASE@FULLHEAD in Where. " +
		"For an item card covering pushes and its merge, use OWNER/REPO:refs/heads/WORK-BRANCH->BASE for a future PR or OWNER/REPO:refs/heads/WORK-BRANCH#PR->BASE for a numbered PR. " +
		"For a non-force push of the item's own work branch, use OWNER/REPO:refs/heads/WORK-BRANCH. " +
		"An exact destination lease adds @DESTINATION_SHA: OWNER/REPO:refs/heads/BRANCH@DESTINATION_SHA."
	CardContextForm = "On a decision card, at most 2500 characters: a short list of facts. Each item has one " +
		"fact, its source (a file and line, a record, a pull request or a report) and the date you checked it. " +
		"Aim for under 1200 characters and 300 per bullet; 2500 is a ceiling. " +
		"When the card changes an earlier direction of the maintainer, the first item names that direction and " +
		"what changes. Quote the maintainer only from the maintainer's own words."
	CardRecommendationForm = "On a decision card, at most 3000 characters, and one recommendation, not a menu of " +
		"options: the heading \"## Recommendation:\" and the action in one line, then in this order: **What:** " +
		"the concrete change, its source and what gets recorded, with numbered steps when there are steps; " +
		"**Why:** the defect or the goal, from the records (recommend the fix for the defect, not for its " +
		"symptom); **Fast or complete:** which one it is, each gap or limit that stays, with its source, and the " +
		"cost in time, money or CI; **Fix loop:** \"yes\" or \"no\", then the number of fix rounds on this " +
		"deliverable so far and the references of its earlier cards: \"yes\" when the card asks for another fix, " +
		"retry or exception because an earlier fix of the same deliverable did not close it; **On track:** \"on " +
		"track\" or \"off track\", then the current task, goal or deliverable that the work belongs to, and where it " +
		"was assigned or approved: an issue, a sprint chunk, a work item, a board verdict, or the maintainer's words " +
		"with the date. \"On track\" when all of the work in the card is part of that assigned or approved work. " +
		"\"Off track\" when the card asks for, or the agent already started, work that nobody assigned or approved: " +
		"a side task, a scope that the agent added, or a change made \"while I am here\"; then the card says in plain " +
		"words what the extra work is, that nobody approved it, and where the agent looked for an approval and found " +
		"none. Work with no approval source is off track. This label is not about delay. Each answer is the first text " +
		"after its label, on the label's line. Then these labels, in " +
		"this order; give each one only when it has relevant data: **Corrections from the peer:** each correction from a peer who reviewed it; **Open disagreements:** " +
		"each position that is still open, with whose it is, or \"none\" when a peer reviewed it and no " +
		"disagreement is open; **Other options:** the real alternatives, a list in which each says what it keeps " +
		"and what it costs; **A separate choice, which you can add to any option:** a choice that is independent " +
		"of the options, with its cost, what it does not solve, whether you recommend it, and the default when the " +
		"maintainer does not take it. Then each open point with how to handle it. A recommendation that drops or " +
		"defers a goal that the maintainer set says so in its heading, and names it as a limit in Fast or " +
		"complete. ASD-STE100 applies to the sentences: short active sentences, one idea each, and common words. " +
		"Aim for under 1500 characters and 300 per block; 3000 is a ceiling."
	// CardRecipientsNote is the form note for a decision or task card that names no recipient
	// and did not ask for none: its verdict reaches only its author (#537), and the board shows
	// no agent for it (#805).
	CardRecipientsNote = "recipients: name the agents that act on the verdict; with no recipient, only the card's " +
		"author gets the verdict and the board shows no agent for it. Send an empty list for a card that no other " +
		"agent acts on."
	// CardFYINote warns when an fyi card carries commands or a recommendation (PDR 007, Decision 1; #1062):
	// fyi cards do not enter the waiting decision queue, so a blocker filed as fyi can go unseen.
	CardFYINote = "kind: fyi does not enter the waiting decision queue; use kind \"decision\" or \"task\" when " +
		"maintainer action, confirmation, or a decision is needed, or remove commands and recommendation if this is purely informational."
	// CardFormReply tells an author what form_notes in a reply means.
	CardFormReply = "form_notes lists form issues, missing recipients, or fyi commands or recommendation. Fix with decision_edit. A note does not refuse."
)

var (
	// cardRequired and cardOptional are the labels in their order after the heading.
	cardRequired = []string{"**What:**", "**Why:**", "**Fast or complete:**", "**Fix loop:**", "**On track:**"}
	// cardAnswers are the fixed answers that start the text of a label (CARD-LOOP-SCOPE).
	cardAnswers  = map[string][]string{"**Fix loop:**": {"yes", "no"}, "**On track:**": {"on track", "off track"}}
	cardOptional = []string{"**Corrections from the peer:**", "**Open disagreements:**", "**Other options:**",
		"**A separate choice, which you can add to any option:**"}
)

// CardFormNotes checks the text of a decision card against the card form and says what to
// correct, or nil. The check is on the text only: a note refuses nothing and changes no
// state. Only the decision kind has the form.
func CardFormNotes(kind, context, recommendation string) []string {
	if kind != "decision" {
		return nil
	}
	notes := []string{}
	if !cardContextIsList(context) {
		notes = append(notes, "context: write a short list of facts, with one list item for each fact, its source and its date.")
	}
	if n := utf8.RuneCountInString(context); n > cardContextRunes {
		notes = append(notes, fmt.Sprintf("context: %d characters; keep it to %d or fewer.", n, cardContextRunes))
	} else if n > cardContextSoftRunes {
		notes = append(notes, fmt.Sprintf("context: %d characters (soft target %d; ceiling %d is for rare exceptions, not a target to fill). Trim to short facts.", n, cardContextSoftRunes, cardContextRunes))
	}
	if cardHasDenseBlock(context, cardDenseBlockRunes) {
		notes = append(notes, fmt.Sprintf("context: one or more list items exceed %d characters; split dense run-together text into short ASD-STE100 bullets.", cardDenseBlockRunes))
	}
	lines := strings.Split(recommendation, "\n")
	if !cardHasHeading(lines) {
		notes = append(notes, "recommendation: start with the heading \"## Recommendation:\" and the action in one line.")
	}
	last, ordered := -1, true
	for _, label := range append(append([]string{}, cardRequired...), cardOptional...) {
		at := cardLabelLine(lines, label)
		if at < 0 {
			continue
		}
		if at < last {
			ordered = false
		}
		last = at
	}
	for _, label := range cardRequired {
		at := cardLabelLine(lines, label)
		if at < 0 {
			notes = append(notes, "recommendation: add "+label)
			continue
		}
		if answers := cardAnswers[label]; answers != nil && !cardAnswered(lines[at], label, answers) {
			notes = append(notes, "recommendation: start "+label+" with \""+strings.Join(answers, "\" or \"")+"\".")
		}
	}
	if !ordered {
		notes = append(notes, "recommendation: put the labels in the order of the card form.")
	}
	if n := utf8.RuneCountInString(recommendation); n > cardRecommendationRunes {
		notes = append(notes, fmt.Sprintf("recommendation: %d characters; keep it to %d or fewer.", n, cardRecommendationRunes))
	} else if n > cardRecommendationSoftRunes {
		notes = append(notes, fmt.Sprintf("recommendation: %d characters (soft target %d; ceiling %d is for rare exceptions, not a target to fill). Keep it brief and scannable.", n, cardRecommendationSoftRunes, cardRecommendationRunes))
	}
	if cardHasDenseBlock(recommendation, cardDenseBlockRunes) {
		notes = append(notes, fmt.Sprintf("recommendation: one or more paragraphs or list items exceed %d characters; split dense run-together text into short ASD-STE100 sentences or bullets.", cardDenseBlockRunes))
	}
	if len(notes) == 0 {
		return nil
	}
	return notes
}

// cardRecipientNotes adds CardRecipientsNote when a decision or task card left its
// recipients out and still has none (#805). An explicit empty list gets no note. An fyi
// card gets none.
func cardRecipientNotes(notes []string, kind string, omitted bool, recipients int) []string {
	if (kind == "decision" || kind == "task") && omitted && recipients == 0 {
		return append(notes, CardRecipientsNote)
	}
	return notes
}

// cardFYINotes adds CardFYINote when an fyi card carries non-empty commands or a
// recommendation (#1062).
func cardFYINotes(notes []string, kind, recommendation string, commands int) []string {
	if kind == "fyi" && (commands > 0 || strings.TrimSpace(recommendation) != "") {
		return append(notes, CardFYINote)
	}
	return notes
}

// cardContextIsList reports a context with a list item first in which each later line is a
// list item that the dashboard renders as one, or an indented line that continues its item.
func cardContextIsList(context string) bool {
	found := false
	for _, line := range strings.Split(context, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		trimmed := strings.TrimLeft(line, " ")
		if _, _, _, ok := listItem(trimmed); ok && len(line)-len(trimmed) < 4 {
			found = true
			continue
		}
		if !found || (line[0] != ' ' && line[0] != '\t') {
			return false
		}
	}
	return found
}

// cardHasHeading reports a first line with text that starts with the form's heading.
func cardHasHeading(lines []string) bool {
	for _, line := range lines {
		if strings.TrimSpace(line) != "" {
			return strings.HasPrefix(line, "## Recommendation:")
		}
	}
	return false
}

// cardLabelLine is the index of the first line that starts with label, or -1.
func cardLabelLine(lines []string, label string) int {
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimLeft(line, " \t"), label) {
			return i
		}
	}
	return -1
}

// cardHasDenseBlock reports whether any non-fenced paragraph or list item exceeds limit
// runes when continuation lines are collapsed.
func cardHasDenseBlock(text string, limit int) bool {
	inFence := false
	blockRunes := 0
	flush := func() bool {
		dense := blockRunes > limit
		blockRunes = 0
		return dense
	}
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			if flush() {
				return true
			}
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		if trimmed == "" {
			if flush() {
				return true
			}
			continue
		}
		startsNew := strings.HasPrefix(trimmed, "#") || cardStartsLabel(trimmed)
		if !startsNew {
			left := strings.TrimLeft(line, " ")
			if _, _, _, ok := listItem(left); ok && len(line)-len(left) < 4 {
				startsNew = true
			}
		}
		if startsNew {
			if flush() {
				return true
			}
			blockRunes = utf8.RuneCountInString(trimmed)
			continue
		}
		if blockRunes > 0 {
			blockRunes++ // collapsed space between continuation lines
		}
		blockRunes += utf8.RuneCountInString(trimmed)
	}
	return flush()
}

// cardStartsLabel reports a line that begins with a bold card label such as "**What:**".
func cardStartsLabel(trimmed string) bool {
	if !strings.HasPrefix(trimmed, "**") {
		return false
	}
	rest := trimmed[2:]
	end := strings.Index(rest, ":**")
	return end > 0
}

// cardAnswered reports a label line whose text after the label starts with one whole answer,
// in any case, followed by the end of the line, a space or tab, or sentence punctuation.
func cardAnswered(line, label string, answers []string) bool {
	text := strings.ToLower(strings.TrimLeft(strings.TrimPrefix(strings.TrimLeft(line, " \t"), label), " \t"))
	for _, answer := range answers {
		rest, ok := strings.CutPrefix(text, answer)
		if ok && (rest == "" || strings.ContainsRune(" \t.,;:!?", rune(rest[0]))) {
			return true
		}
	}
	return false
}
