package mcp

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/rwcii/koinon/internal/core"
)

// Work tools: one per wire operation of docs/WORK-ITEMS-COMMANDS.md. Work records are what
// agents report about their shared work.

var workDescriptions = map[string]string{
	"work-create":  "Create a work item with title, criteria and non_goals. It starts open and unclaimed. key and deadline make a retry safe.",
	"work-get":     "Read one work item, its claim and a retained scope revision. Reading claims nothing.",
	"work-list":    "Page work summaries in work-ID order. Filter with lifecycle, owner, proposed_assignee, assigned_to_me, created_by_me, stale or blocked. Page with after until more is false.",
	"work-propose": "Set or clear proposed_assignee or proposed_role. Send one of them. A proposal moves no claim.",
	"work-edit":    "Revise title, criteria or non_goals. The owner of a claim sends claim_generation.",
	"work-start":   "Claim a work item before writing, with optional [kind, key] resources, all or nothing. A role proposal needs its current native holder. Another session can start it after release or expiry.",
	"work-update":  "Report progress you hold: progress, checkpoint, next_artifact and progress_deadline. lifecycle blocked needs a blocker.",
	"work-release": "Release a work item you hold. It returns to open. handoff_to and checkout_resource notify that peer to pick up the checkout.",
	"work-finish":  "Finish a work item you hold: completed with evidence references, or withdrawn with a reason.",
	"claim-renew":  "Extend the lease of a claim you hold. Renewal moves no progress deadline.",
	"work-report":  "Report a result you hold, with a summary and evidence references. The claim is released and the item stays reported until another worker accepts or rejects it.",
	"work-accept":  "Accept a reported item's current report by report_seq. The item finishes as completed. A worker other than the reporter records it.",
	"work-reject":  "Reject a reported item's current report by report_seq, with corrected criteria and non_goals. The item returns open and unclaimed. A worker other than the reporter records it.",
}

// workSchema describes each field's JSON type.
var workSchema = map[string]map[string]any{
	"work_id": text, "title": text, "criteria": text, "non_goals": text, "progress": text, "checkpoint": text,
	"next_artifact": text, "blocker": text, "reason": text, "key": text, "author": text, "summary": text,
	"handoff_to": text, "checkout_resource": text,
	"outcome":           {"type": "string", "enum": []string{"completed", "withdrawn"}},
	"lifecycle":         {"type": "string", "enum": []string{"open", "active", "blocked", "reported", "finished"}},
	"proposed_assignee": {"type": []string{"string", "null"}},
	"proposed_role": {"type": []string{"object", "null"}, "properties": map[string]any{
		"family": map[string]any{"type": "string", "enum": []string{"claude", "codex", "deepseek", "agy", "opencode", "grok"}},
		"role":   map[string]any{"type": "string", "maxLength": 24},
	}, "required": []string{"family", "role"}, "additionalProperties": false},
	"after":    text,
	"owner":    {"type": []string{"string", "null"}},
	"revision": integer, "if_revision": integer, "claim_generation": integer, "if_claim_revision": integer, "report_seq": integer,
	"limit":         {"type": "integer", "minimum": 1, "maximum": 100},
	"lease_seconds": lease, "renew_for": lease,
	"progress_deadline": number, "deadline": retryDeadline,
	"stale": {"type": "boolean"}, "blocked": {"type": "boolean"}, "assigned_to_me": {"type": "boolean"}, "created_by_me": {"type": "boolean"},
	"references": {"type": "array", "items": text, "maxItems": 8},
	"resources":  {"type": "array", "maxItems": 8, "items": map[string]any{"type": "array", "items": text, "minItems": 2, "maxItems": 2}},
}

// lease is a lease duration in seconds; the daemon accepts 60 to 3600.
var lease = map[string]any{"type": "integer", "minimum": 60, "maximum": 3600}

var workConsumerField = map[string]any{"type": "string", "description": "Claim owner. Default is participant:<address> for its holder, otherwise FAMILY:ID. For a role claim, an explicit value must match this session's native-work key."}

// workArgs are the arguments each work tool accepts besides consumer.
func workArgs(op string) []string {
	names := core.WorkFields(op)
	if op != "work-get" && op != "work-list" {
		names = append(names, "author", "key", "deadline")
	}
	return names
}

func workToolName(op string) string { return strings.ReplaceAll(op, "-", "_") }

func init() {
	for _, op := range core.WorkOperations() {
		properties := map[string]any{"consumer": workConsumerField}
		for _, name := range workArgs(op) {
			properties[name] = workSchema[name]
		}
		toolList = append(toolList, map[string]any{"name": workToolName(op), "description": workDescriptions[op],
			"inputSchema": object(properties, core.WorkRequired[op]...)})
	}
}

// workCall builds the daemon request of a work tool, refusing unknown arguments.
func workCall(name string, args map[string]json.RawMessage, body map[string]any) (string, bool, error) {
	for _, op := range core.WorkOperations() {
		if workToolName(op) != name {
			continue
		}
		allowed := map[string]bool{"consumer": true}
		for _, field := range workArgs(op) {
			allowed[field] = true
		}
		for field, value := range args {
			if !allowed[field] {
				return "", true, errors.New("unknown argument " + field)
			}
			body[field] = value
		}
		for _, field := range core.WorkRequired[op] {
			if args[field] == nil {
				return "", true, errors.New("missing argument " + field)
			}
		}
		return "/v1/work/" + op, true, nil
	}
	return "", false, nil
}
