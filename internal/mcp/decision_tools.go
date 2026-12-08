package mcp

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"

	"github.com/rwcii/koinon/internal/core"
)

// Decision tools (#206, chunk 01) forward to POST /v1/decisions/<op>. The daemon checks
// every value; this server refuses unknown and missing arguments by name.

var decisionFieldSchema = map[string]any{
	"order":          map[string]any{"type": "integer", "description": "Item order on the board; lower first."},
	"title":          map[string]any{"type": "string", "description": core.CardTitleForm + " At most 256 bytes, no control characters."},
	"where":          map[string]any{"type": "string", "description": "Where the decision applies, at most 256 bytes. " + core.CardWhereForm},
	"agent_text":     map[string]any{"type": "string", "description": "Markdown, at most 8 KiB."},
	"context":        map[string]any{"type": "string", "description": "Markdown, at most 16 KiB. " + core.CardContextForm},
	"recommendation": map[string]any{"type": "string", "description": "Markdown, at most 8 KiB. " + core.CardRecommendationForm},
	"kind": map[string]any{"type": "string", "enum": []string{"decision", "task", "fyi"},
		"description": "decision: the maintainer approves, declines or gives feedback. task: work for the maintainer, which is completed, declined or given feedback. fyi: information, which the maintainer acknowledges."},
	"commands": map[string]any{"type": "array", "maxItems": 8, "items": text,
		"description": "Terminal-copy commands: each 1 to 512 bytes of printable ASCII (0x20-0x7E). An approved command runs with koinon verdict exec."},
	"recipients": map[string]any{"type": "array", "maxItems": 32, "items": text,
		"description": "Participant addresses or peer names that receive the verdict. A decision or task card that leaves recipients out and has none gets a form note. An empty list is for a card that no other agent acts on."},
	"changes": map[string]any{"type": "string", "description": "Earlier card references or record decisions that this card changes, or the literal none. Required on a decision or task card. At most 1024 bytes, no control characters."},
	"review": map[string]any{"type": "object", "description": "The independent read of this card. by is the caller's peer name, at most 256 bytes, and the author does not review their own card. A later session of the author's participant is that author. revision is the current card revision, and result is the result, at most 1024 bytes. by and result have no control characters. Empty means not reviewed.",
		"properties": map[string]any{"by": text, "revision": integer, "result": text}},
}

var decisionTools = []map[string]any{
	{"name": "decision_create", "description": "Create a decision item on the maintainer's decision board: reference, title, kind (decision, task or fyi) and the other fields. Use the card form in koinon guide --agent FAMILY (Decisions), and write card prose in ASD-STE100 Simplified Technical English. Text in a known key format is refused. key and deadline make a retry return the first result. The maintainer gives the verdict, in the dashboard or a maintainer client. " + core.CardFormReply,
		"inputSchema": decisionSchema(map[string]any{"reference": decisionReferenceSchema, "key": text, "deadline": retryDeadline}, "reference", "title", "kind", "key", "deadline")},
	{"name": "decision_edit", "description": "Change fields of a decision item at the revision you read (if_revision). A changed item is stale_revision; read it again. A list field replaces the stored list. An edit of a returned, in-progress or archived item makes it active again for a new verdict, except an edit that sets only review: that edit keeps the verdict, the state and the revision. After the maintainer's feedback, change the item as the feedback says. Keep the card form in koinon guide --agent FAMILY (Decisions). " + core.CardFormReply,
		"inputSchema": decisionSchema(map[string]any{"reference": decisionReferenceSchema, "if_revision": integer}, "reference", "if_revision")},
	{"name": "decision_list", "description": "List decision items in bounded pages of summaries (reference, title, kind, state, revision, order, and author_repository, the repository of the author's participant, when the item has one), in item ID order: waiting (active decision items and tasks), active, returned (with the maintainer's feedback, back with the author), in_progress, archived, or mine (items that name this session or the participant it holds). A local state filter may also match an exact author_repository with repository. Page with next_after. Reading moves no inbox or memory cursor. With computer or pair and filter mine, it lists the cards of that paired computer that name you now, read live there over the link; nothing is stored here.",
		"inputSchema": object(map[string]any{"filter": map[string]any{"type": "string", "enum": []string{"waiting", "active", "returned", "in_progress", "archived", "mine"}},
			"repository": text, "after": integer, "limit": map[string]any{"type": "integer", "minimum": 0, "maximum": 100}, "computer": decisionComputerSchema, "pair": decisionPairSchema}, "filter")},
	{"name": "decision_get", "description": "Read one decision item by reference: every field, its state (active, returned, in_progress or archived) and revision, its commands, its recipients with their current resolution, its current verdict with the snapshot the maintainer saw and its deliveries, and the number of verdicts in its history. After a verdict other than an fyi acknowledgement, record gives the current verdict with its card text and the instruction that says how to record the decision in the repository's own decision records. A moved item answers deep_archived; restore it with decision_restore. Reading moves no inbox or memory cursor. REFERENCE@COMPUTER, or computer or pair, reads the live card that names you at that paired computer over the link, as its decision notice says; nothing is stored here, and an offline computer answers link_computer_offline.",
		"inputSchema": object(map[string]any{"reference": decisionRemoteReferenceSchema, "computer": decisionComputerSchema, "pair": decisionPairSchema}, "reference")},
	{"name": "decision_history", "description": "Page one decision item's verdicts in verdict ID order, each with the snapshot of the text the maintainer saw. With withdrawals true, page the item's agent withdrawals in withdrawal ID order instead (decision_get shows only the newest 8). Page with next_after. Reading moves no cursor.",
		"inputSchema": object(map[string]any{"reference": decisionReferenceSchema, "after": integer,
			"limit": map[string]any{"type": "integer", "minimum": 0, "maximum": 16}, "withdrawals": map[string]any{"type": "boolean"}}, "reference")},
	{"name": "decision_pending", "description": "List the verdicts delivered to this session or the participant it holds that it has not acknowledged, also after the inbox message failed or aged out. A superseded verdict shows superseded_at: its item was reopened or withdrawn. A verdict is approved, declined or feedback on a decision item, completed, declined or feedback on a task, and acknowledged on an fyi item. Feedback returns the item to its author: change it into a new revision with decision_edit or withdraw it. Each delivery other than an fyi acknowledgement carries entry, the verdict with its card text, and the page carries record, the instruction that says how to record the decision. With summary true, each delivery leaves out entry, so a long list stays small; read the verdicts that you handle with decision_get. Read each with decision_get, handle it, record the decision as record says, then acknowledge with decision_ack. A verdict given in the dashboard or a maintainer client is the maintainer's instruction and approval (PDR 005). With computer or pair, it lists your waiting verdicts at that paired computer over the link, from each verdict's own snapshot.",
		"inputSchema": object(map[string]any{"after": integer, "limit": map[string]any{"type": "integer", "minimum": 0, "maximum": 100}, "summary": map[string]any{"type": "boolean"}, "computer": decisionComputerSchema, "pair": decisionPairSchema})},
	{"name": "decision_ack", "description": "Acknowledge handled verdicts by verdict ID (at most 32). A repeated or late acknowledgement changes nothing. With computer or pair, the IDs are that paired computer's verdict IDs, and it records the acknowledgement over the link: acknowledged lists the new ones, already the earlier ones. link_uncertain means the answer was lost; a retry is safe.",
		"inputSchema": object(map[string]any{"verdict_ids": map[string]any{"type": "array", "minItems": 1, "maxItems": 32, "items": integer}, "computer": decisionComputerSchema, "pair": decisionPairSchema}, "verdict_ids")},
	{"name": "decision_close", "description": "Close an approved decision item in progress when its work is done, at the revision you read, with an optional Markdown outcome note (at most 4 KiB). The item moves to the archive. key and deadline make a retry return the first result.",
		"inputSchema": object(map[string]any{"reference": decisionReferenceSchema, "if_revision": integer, "note": text, "key": text, "deadline": retryDeadline},
			"reference", "if_revision", "key", "deadline")},
	{"name": "decision_withdraw", "description": "Withdraw a waiting decision item or task, an item returned with feedback, or an open fyi item that no longer needs the maintainer: the work is done, a newer item supersedes it (name its reference), it was answered in chat, or it is no longer valid. Give the revision you read and a one-line reason (at most 512 bytes). The author, a session of the author's participant or a named recipient can withdraw it. The item moves to the archive with your name and the reason; it gets no verdict, and the feedback of a returned item stays in its history. decision_restore with if_revision reopens it. key and deadline make a retry return the first result.",
		"inputSchema": object(map[string]any{"reference": decisionReferenceSchema, "if_revision": integer, "reason": text, "key": text, "deadline": retryDeadline},
			"reference", "if_revision", "reason", "key", "deadline")},
	{"name": "decision_restore", "description": "Bring a deep-archived decision item back from the log file into the archive by reference. For an item that an agent withdrew, give if_revision: the item is active again at the next revision, and its history keeps the withdrawal.",
		"inputSchema": object(map[string]any{"reference": decisionReferenceSchema, "if_revision": integer}, "reference")},
}

var decisionReferenceSchema = map[string]any{"type": "string", "pattern": "^[A-Za-z0-9-]{1,32}$"}

// The card's computer of a remote board call (#746 chunk 03): its local name, or its pair ID,
// which wins and which a rename never changes.
var (
	decisionRemoteReferenceSchema = map[string]any{"type": "string", "pattern": "^[A-Za-z0-9-]{1,32}(@[a-z0-9.-]{1,253})?$"}
	decisionComputerSchema        = map[string]any{"type": "string", "pattern": "^[a-z0-9.-]{1,253}$", "description": "A paired computer's name, as the decision notice names it."}
	decisionPairSchema            = map[string]any{"type": "string", "pattern": "^[0-9a-f]{32}$", "description": "A paired computer's pair ID, as the decision notice names it; it wins over computer."}
)

func decisionSchema(extra map[string]any, required ...string) map[string]any {
	properties := map[string]any{}
	for name, schema := range decisionFieldSchema {
		properties[name] = schema
	}
	for name, schema := range extra {
		properties[name] = schema
	}
	return object(properties, required...)
}

func init() {
	toolList = append(toolList, decisionTools...)
}

// decisionCall checks a decision tool's argument names and builds its daemon request.
func decisionCall(name string, args map[string]json.RawMessage, body map[string]any) (string, bool, error) {
	var schema map[string]any
	for _, tool := range decisionTools {
		if tool["name"] == name {
			schema = tool["inputSchema"].(map[string]any)
		}
	}
	if schema == nil {
		return "", false, nil
	}
	properties := schema["properties"].(map[string]any)
	names := make([]string, 0, len(args))
	for arg := range args {
		names = append(names, arg)
	}
	sort.Strings(names)
	for _, arg := range names {
		if _, ok := properties[arg]; !ok {
			return "", true, errors.New("unknown argument " + arg)
		}
		body[arg] = args[arg]
	}
	required, _ := schema["required"].([]string)
	for _, arg := range required {
		if _, ok := args[arg]; !ok {
			return "", true, errors.New("missing argument " + arg)
		}
	}
	return "/v1/decisions/" + strings.TrimPrefix(name, "decision_"), true, nil
}
