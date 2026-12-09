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
		"description": "decision, task, or fyi."},
	"commands": map[string]any{"type": "array", "maxItems": 8, "items": text,
		"description": "Commands, each 1 to 512 bytes of printable ASCII. An approved command runs with koinon verdict exec."},
	"recipients": map[string]any{"type": "array", "maxItems": 32, "items": text,
		"description": "Addresses or peer names that receive the verdict. Leave this out and a decision or task gets a form note. An empty list means no other agent acts on the card."},
	"changes": map[string]any{"type": "string", "description": "Earlier card references or record decisions this card changes, or none. Required on a decision or task. At most 1024 bytes."},
	"review": map[string]any{"type": "object", "description": "Independent read. by is this caller's peer name; the author does not review their own card. A later session of the author's participant is that author. revision is the current revision. result is the result. Empty means not reviewed.",
		"properties": map[string]any{"by": text, "revision": integer, "result": text}},
}

var decisionTools = []map[string]any{
	{"name": "decision_create", "description": "Create a decision, task or fyi. The field text is the card form. key and deadline make a retry return the first result. " + core.CardFormReply,
		"inputSchema": decisionSchema(map[string]any{"reference": decisionReferenceSchema, "key": text, "deadline": retryDeadline}, "reference", "title", "kind", "key", "deadline")},
	{"name": "decision_edit", "description": "Change a decision item at if_revision. stale_revision means read it again. An edit that sets only review keeps the verdict and the revision. " + core.CardFormReply,
		"inputSchema": decisionSchema(map[string]any{"reference": decisionReferenceSchema, "if_revision": integer}, "reference", "if_revision")},
	{"name": "decision_list", "description": "Page decision summaries. filter is waiting, active, returned, in_progress, archived or mine. Page with next_after. With computer or pair and filter mine, read the live cards that name you on that paired computer.",
		"inputSchema": object(map[string]any{"filter": map[string]any{"type": "string", "enum": []string{"waiting", "active", "returned", "in_progress", "archived", "mine"}},
			"repository": text, "after": integer, "limit": map[string]any{"type": "integer", "minimum": 0, "maximum": 100}, "computer": decisionComputerSchema, "pair": decisionPairSchema}, "filter")},
	{"name": "decision_get", "description": "Read one decision item by reference, with its verdict and deliveries. After a verdict other than an fyi acknowledgement, record gives the instruction that says how to record the decision. A moved item answers deep_archived. REFERENCE@COMPUTER, or computer or pair, reads the live card that names you on that paired computer.",
		"inputSchema": object(map[string]any{"reference": decisionRemoteReferenceSchema, "computer": decisionComputerSchema, "pair": decisionPairSchema}, "reference")},
	{"name": "decision_history", "description": "Page one item's verdicts. withdrawals true pages agent withdrawals instead. Page with next_after.",
		"inputSchema": object(map[string]any{"reference": decisionReferenceSchema, "after": integer,
			"limit": map[string]any{"type": "integer", "minimum": 0, "maximum": 16}, "withdrawals": map[string]any{"type": "boolean"}}, "reference")},
	{"name": "decision_pending", "description": "List unacknowledged verdicts for this session or the participant it holds. Feedback returns the item to its author. With summary true, entry is omitted. The page carries record, the instruction that says how to record the decision. Then acknowledge with decision_ack. With computer or pair, list the waiting verdicts on that paired computer.",
		"inputSchema": object(map[string]any{"after": integer, "limit": map[string]any{"type": "integer", "minimum": 0, "maximum": 100}, "summary": map[string]any{"type": "boolean"}, "computer": decisionComputerSchema, "pair": decisionPairSchema})},
	{"name": "decision_ack", "description": "Acknowledge handled verdicts by verdict ID, at most 32. With computer or pair, the IDs are that computer's. link_uncertain means the answer was lost; a retry is safe.",
		"inputSchema": object(map[string]any{"verdict_ids": map[string]any{"type": "array", "minItems": 1, "maxItems": 32, "items": integer}, "computer": decisionComputerSchema, "pair": decisionPairSchema}, "verdict_ids")},
	{"name": "decision_close", "description": "Close an approved in-progress item at if_revision, with an optional note. The item is archived. key and deadline make a retry return the first result.",
		"inputSchema": object(map[string]any{"reference": decisionReferenceSchema, "if_revision": integer, "note": text, "key": text, "deadline": retryDeadline},
			"reference", "if_revision", "key", "deadline")},
	{"name": "decision_withdraw", "description": "Withdraw a waiting decision or task, a returned item, or an open fyi. Give if_revision and a one-line reason. The author, a session of the author's participant or a named recipient can withdraw it. decision_restore reopens an agent withdrawal. key and deadline make a retry return the first result.",
		"inputSchema": object(map[string]any{"reference": decisionReferenceSchema, "if_revision": integer, "reason": text, "key": text, "deadline": retryDeadline},
			"reference", "if_revision", "reason", "key", "deadline")},
	{"name": "decision_restore", "description": "Bring a deep-archived item back into the archive. For an agent withdrawal, if_revision makes the item active again.",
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
