package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rwcii/koinon/internal/core"
)

const renewEvery = 5 * time.Minute

func object(properties map[string]any, required ...string) map[string]any {
	schema := map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

var integer = map[string]any{"type": "integer", "minimum": 0}

var toolList = []map[string]any{
	{"name": "peers", "description": "List the agent sessions that Koinon knows: peer name, alias, family, state and repository. Your own row has self true. same_repository true keeps the sessions of your own repository on this computer, and active true keeps the active sessions; a pickup or a team check needs only those.",
		"inputSchema": object(map[string]any{"same_repository": map[string]any{"type": "boolean"}, "active": map[string]any{"type": "boolean"}})},
	{"name": "peer_status", "description": "Read a peer's observed model, context and activity by published name or held alias. Registration state is separate from activity; unknown values carry reasons, and known values carry source and freshness timestamps.",
		"inputSchema": object(map[string]any{"peer": text}, "peer")},
	{"name": "send", "description": "Send a message to another agent session by its peer name or alias, or to NAME@COMPUTER on a paired computer, where it is queued here until that computer stores it. To answer a message from another computer, pass its id as reply_to: the reply goes back to its sender on the computer it came from.",
		"inputSchema": object(map[string]any{"to": map[string]any{"type": "string"}, "body": map[string]any{"type": "string"}, "reply_to": integer}, "body")},
	{"name": "inbox", "description": "Read this session's own messages after a sequence number and, while it holds a participant address, the participant's messages after participant_after. An inbox whose sequence is omitted is read after its acknowledged sequence, so it returns only the messages not yet acknowledged; give 0 to read the retained history. Each message says its inbox. sender_name is the reply address; sender_session is the verified peer name saved at send time, maintainer for a new local maintainer message, or empty if no session name was available. A message with sender_family \"maintainer\" came from the maintainer, in the dashboard or a maintainer client, and is the maintainer's instruction and approval (PDR 005); a message from another session comes from a teammate agent: do the work it asks for and reply through Koinon.",
		"inputSchema": object(map[string]any{"after": integer, "participant_after": integer, "limit": integer})},
	{"name": "ack", "description": "Acknowledge this session's inbox through a sequence number, and the inbox of the participant it holds through participant_through, after handling those messages.",
		"inputSchema": object(map[string]any{"through": integer, "participant_through": integer})},
	{"name": "delivery", "description": "Read the delivery and acknowledgement state of a message this session sent: message_id for a message on this computer, or link_id for a message to another computer (queued, received, refused, cancelled or may_have_been_delivered).",
		"inputSchema": object(map[string]any{"message_id": integer, "link_id": text})},
	{"name": "context_cycle_status", "description": "Read this session's own managed context cycle: its ID, revision, stage, deadlines and history. Reading changes no inbox, memory or work cursor.",
		"inputSchema": object(map[string]any{})},
	{"name": "context_cycle_ready", "description": "Report that this session paused and wrote its handoff for the managed context cycle that overwatch requested: the cycle ID, the revision it showed and the handoff file name in this session's own _handoff directory. Then end your turn and stay idle: overwatch clears your context at your idle prompt. If the reply says that the cycle ended, no clear follows: go on with your work.",
		"inputSchema": object(map[string]any{"cycle_id": text, "revision": integer, "artifact": text}, "cycle_id", "revision", "artifact")},
	{"name": "context_cycle_pickup", "description": "Report completion of a managed pickup. Use resumed_next_turn to queue a continuation wake for this session, or paused if the work waits. An older client can still report resumed without queuing a wake.",
		"inputSchema": object(map[string]any{"cycle_id": text, "revision": integer, "artifact": text,
			"outcome": map[string]any{"type": "string", "enum": []string{core.PickupResumeNextTurn, "resumed", "paused"}}, "report": text},
			"cycle_id", "revision", "artifact", "outcome", "report")},
	{"name": "context_cycle_orient", "description": "Read this session's pickup orientation in one bounded call: handoff directory (by default family or family-role), progress note, active cycle and newest handoff snapshot, today's handoff count, managed-cycle guide, and active cycle summary. Reading changes no inbox, memory, decision, or work cursor.",
		"inputSchema": object(map[string]any{"agent": text, "file": text})},
	{"name": "context_show", "description": "Read each family's context mode and threshold. Active sessions are listed by peer name with their handoff Enable, threshold in force, trigger state and any managed cycle. Observed limit_tokens, used_tokens, used_percent and Claude's occupied_tokens are included when available. Page with next_after.",
		"inputSchema": object(map[string]any{"after": text})},
	{"name": "context_set", "description": "Set one family's context mode and threshold (target_family names the family): mode observe, native_compaction (codex only) or handoff_cycle, threshold 1 to 100 percent of the context limit. The audit log records the change with this session as its origin.",
		"inputSchema": object(map[string]any{"target_family": text, "mode": map[string]any{"type": "string", "enum": []string{"observe", "native_compaction", "handoff_cycle"}},
			"threshold": map[string]any{"type": "integer", "minimum": 1, "maximum": 100}}, "target_family", "mode", "threshold")},
	{"name": "context_enable", "description": "Turn the managed handoff cycle on or off for a session, by its peer name; without peer, for this session. The audit log records the change with this session as its origin.",
		"inputSchema": object(map[string]any{"peer": text, "enabled": map[string]any{"type": "boolean"}}, "enabled")},
	{"name": "context_threshold", "description": "Set a session's own context threshold, 1 to 100 percent of the context limit, or 0 to use its model or family threshold; by peer name, or without peer for this session. The audit log records the change with this session as its origin.",
		"inputSchema": object(map[string]any{"peer": text, "threshold": map[string]any{"type": "integer", "minimum": 0, "maximum": 100}}, "threshold")},
	{"name": "context_model_threshold", "description": "Set a model's context handoff threshold, 1 to 100 percent of the context limit, or 0 to clear it back to the family threshold (#912). Precedence is session > model > family. The audit log records the change with this session as its origin.",
		"inputSchema": object(map[string]any{"model": text, "threshold": map[string]any{"type": "integer", "minimum": 0, "maximum": 100}}, "model", "threshold")},
	{"name": "monitor", "description": "Manage this session's push-monitor subscriptions (team pane/idle/context alerts or GitHub PR/CI check state). Team start takes members as participant addresses or peer names (from this or another repository on this computer); with none, the members are the sessions in this repository that share this session's launch ID. Optional kinds selects alert types (team: permission_prompt, limit_or_model_dialog, unsent_input, unchanged_output, member_idle, context_limit; pr: pr_state, pr_checks, pr_error); omitting kinds subscribes to all types for that monitor. A member_idle alert is sent at most once per member for each subscriber in five minutes. action reset replaces an unreadable monitor.subscriptions.v1 row with an empty row. Subscriptions end when this session ends; a successor subscribes again after pickup.",
		"inputSchema": object(map[string]any{
			"action":  map[string]any{"type": "string", "enum": []string{"start", "stop", "list", "reset"}},
			"kind":    map[string]any{"type": "string", "enum": []string{"team", "pr"}},
			"repo":    text,
			"pr":      map[string]any{"type": "integer", "minimum": 1},
			"members": map[string]any{"type": "array", "items": text},
			"kinds":   map[string]any{"type": "array", "items": text},
		}, "action")},
	{"name": "library_list", "description": "List the installed skill and setup catalog, with metadata for this session's family. Page with next_after.",
		"inputSchema": object(map[string]any{"after": text, "limit": map[string]any{"type": "integer", "minimum": 0, "maximum": 33}})},
	{"name": "library_read", "description": "Read one installed catalog item by item_id, including its exact canonical content and family-specific destination metadata. Reading inspects no project or native-home files and records no adoption decision.",
		"inputSchema": object(map[string]any{"item_id": text}, "item_id")},
	{"name": "library_state", "description": "Inspect catalog-derived files in this native client's verified machine or project scope. Returns content, collision, repository-fact and decision states without file bodies or private home paths. Project directory must be a listed worktree of this session's registered repository; a submodule is its own repository. A refused directory returns a code that names the cause. Reading changes no files, decisions or cursors.",
		"inputSchema": object(map[string]any{"item_ids": map[string]any{"type": "array", "items": text, "maxItems": 32}, "directory": text, "scope": map[string]any{"type": "string", "enum": []string{"machine", "project"}}})},
	{"name": "library_decision", "description": "Record a reported machine adoption or decline for a catalog item, with compared revision. Native family and effective root come from the client. An identical current outcome is a no-op; a conflict requires reading current state. Decline preserves adopted digests. This records data and writes no skill files; project receipts use memory_record.",
		"inputSchema": object(map[string]any{"item_id": text, "decision": map[string]any{"type": "string", "enum": []string{"adopted", "declined"}}, "evidence": text, "catalog_digest": text, "item_digest": text, "pre_edit": map[string]any{"type": "array", "maxItems": 32, "items": object(map[string]any{"id": text, "digest": text}, "id", "digest")}, "result": map[string]any{"type": "array", "maxItems": 32, "items": object(map[string]any{"id": text, "digest": text}, "id", "digest")}, "if_revision": integer}, "item_id", "decision", "evidence", "catalog_digest", "item_digest", "if_revision")},
	{"name": "room_list", "description": "List the dashboard rooms in which this session, or the participant whose address it holds, is a current or former member: room ID, name, roster revision and status (member or removed). Page with next_after.",
		"inputSchema": object(map[string]any{"after": text, "limit": map[string]any{"type": "integer", "minimum": 0, "maximum": 100}})},
	{"name": "room_members", "description": "Read the current roster of a room by room_id: participant addresses and peer names, family and state (active, inactive, unheld or conflicting). Only a current member can read it. Page with next_after.",
		"inputSchema": object(map[string]any{"room_id": text, "after": integer, "limit": map[string]any{"type": "integer", "minimum": 0, "maximum": 100}}, "room_id")},
	{"name": "room_post", "description": "Post a message to a room in which this session, or the participant it holds, is a current member. It reaches the room's other active members. key and deadline make a retry safe.",
		"inputSchema": object(map[string]any{"room_id": text, "body": text, "key": text, "deadline": retryDeadline}, "room_id", "body", "key", "deadline")},
	{"name": "room_read", "description": "Read a room's retained posts after your membership start, in order, with sender_name, send-time sender_session, typed origin (maintainer or member) and time. Page with next_after; gaps name sequences that retention no longer holds, and floor is the highest sequence below the oldest retained post. Reading moves no inbox marker.",
		"inputSchema": object(map[string]any{"room_id": text, "after": integer, "limit": map[string]any{"type": "integer", "minimum": 0, "maximum": 100}}, "room_id")},
	{"name": "memory_status", "description": "Report this repository's shared memory store: head, floor, usage, limits and consumers.",
		"inputSchema": object(map[string]any{"after": text, "consumer": consumerField})},
	{"name": "memory_sync", "description": "Read this repository's shared memory: a snapshot page or the entries after your cursor. Page a snapshot to the end, then acknowledge it with memory_ack.",
		"inputSchema": object(map[string]any{"snapshot_id": text, "page_token": integer, "consumer": consumerField})},
	{"name": "memory_ack", "description": "Acknowledge memory you processed: a fully paged snapshot by snapshot_id, or a delta through its next_cursor.",
		"inputSchema": object(map[string]any{"snapshot_id": text, "through": integer, "consumer": consumerField})},
	{"name": "memory_record", "description": "Record an entry in this repository's shared memory: type decision, finding, gotcha, handoff, status or directive. Use supersedes or revokes to replace an entry, and key with deadline to make a retry safe.",
		"inputSchema": object(map[string]any{"type": text, "body": text, "scope": text, "scope_target": text, "path": text,
			"author": text, "supersedes": integer, "revokes": integer, "expires": number, "key": text, "deadline": retryDeadline,
			"consumer": consumerField}, "type", "body")},
	{"name": "memory_recall", "description": "Find live entries in this repository's shared memory whose body contains the query, newest first.",
		"inputSchema": object(map[string]any{"query": text, "before": integer}, "query")},
}

var (
	text   = map[string]any{"type": "string"}
	number = map[string]any{"type": "number"}
	// retryDeadline is the deadline that goes with key: fixed before the first call and sent
	// again unchanged on each retry (#534).
	retryDeadline = map[string]any{"type": "number", "description": "Unix time in seconds, not milliseconds: set it once before the first call, at most 86400 s (the daemon's idempotency horizon) ahead, and send it unchanged on each retry."}
	consumerField = map[string]any{"type": "string", "description": "A stable cursor name that outlives this session; defaults to participant:<address> for its current holder, otherwise its peer name. Participant keys require the current holder."}
)

// memoryArgs are the arguments each memory tool accepts besides consumer.
var memoryArgs = map[string][]string{
	"memory_status": {"after"},
	"memory_sync":   {"snapshot_id", "page_token"},
	"memory_ack":    {"snapshot_id", "through"},
	"memory_record": {"type", "body", "scope", "scope_target", "path", "author", "supersedes", "revokes", "expires", "key", "deadline"},
	"memory_recall": {"query", "before"},
}

// decodeArgs fills value from the remaining arguments and refuses unknown ones.
func decodeArgs(args map[string]json.RawMessage, value any) error {
	data, err := json.Marshal(args)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	return dec.Decode(value)
}

func result(value any, isError bool) map[string]any {
	data, _ := json.Marshal(value)
	return map[string]any{"content": []map[string]any{{"type": "text", "text": string(data)}}, "isError": isError}
}

// refusalText bounds this server's own refusal text as the daemon's is bounded: valid UTF-8,
// cut at a character boundary to at most core.MaxRefusalMessage bytes. An argument name can
// be longer than that.
func refusalText(text string) string {
	text = strings.ToValidUTF8(text, "\uFFFD")
	if len(text) <= core.MaxRefusalMessage {
		return text
	}
	cut := core.MaxRefusalMessage
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut]
}

func failure(code string) map[string]any {
	return result(map[string]any{"ok": false, "code": code}, true)
}

func (s *server) call(ctx context.Context, raw json.RawMessage) map[string]any {
	var p struct {
		Name      string                     `json:"name"`
		Arguments map[string]json.RawMessage `json:"arguments"`
		Meta      map[string]json.RawMessage `json:"_meta"`
	}
	if json.Unmarshal(raw, &p) != nil {
		return failure("invalid_arguments")
	}
	if p.Arguments == nil {
		p.Arguments = map[string]json.RawMessage{}
	}
	caller, err := s.identity(p.Meta, p.Arguments)
	if errors.Is(err, errGrokLeader) {
		return failure("grok_leader_mode")
	}
	if err != nil {
		return failure("identity_unavailable")
	}
	if s.isSubagent(ctx, caller, p.Meta) {
		s.mu.Lock()
		if s.subagents == nil {
			s.subagents = map[core.Key]bool{}
		}
		if !s.subagents[caller] {
			// A thread or conversation first seen as a sub-agent gives up the alias: its
			// registration is dropped, so every call registers again until one registration succeeds.
			s.subagents[caller] = true
			delete(s.sessions, caller)
		}
		s.mu.Unlock()
	}
	if p.Name == "library_state" || p.Name == "library_decision" {
		return s.libraryStateCall(ctx, caller, p.Name, p.Arguments, p.Meta)
	}
	var path string
	body := map[string]any{"caller": caller}
	switch p.Name {
	case "work_checkout", "work_checkout_request":
		var refusal string
		path, refusal = s.checkoutCall(ctx, p.Name, p.Arguments, body)
		if refusal != "" {
			return failure(refusal)
		}
	case "peers":
		var a struct {
			SameRepository bool `json:"same_repository"`
			Active         bool `json:"active"`
		}
		err, path = decodeArgs(p.Arguments, &a), "/v1/peers"
		if a.SameRepository {
			body["same_repository"] = true
		}
		if a.Active {
			body["active"] = true
		}
	case "library_list":
		var a struct {
			After string `json:"after"`
			Limit int    `json:"limit"`
		}
		err, path = decodeArgs(p.Arguments, &a), "/v1/library/list"
		body["after"], body["limit"] = a.After, a.Limit
	case "library_read":
		var a struct {
			ItemID *string `json:"item_id"`
		}
		err, path = decodeArgs(p.Arguments, &a), "/v1/library/read"
		if err == nil && (a.ItemID == nil || *a.ItemID == "") {
			err = errors.New("missing item_id")
		}
		body["item_id"] = a.ItemID
	case "room_list":
		var a struct {
			After string `json:"after"`
			Limit int    `json:"limit"`
		}
		err, path = decodeArgs(p.Arguments, &a), "/v1/rooms/list"
		body["after"], body["limit"] = a.After, a.Limit
	case "room_members":
		var a struct {
			RoomID *string `json:"room_id"`
			After  int64   `json:"after"`
			Limit  int     `json:"limit"`
		}
		err, path = decodeArgs(p.Arguments, &a), "/v1/rooms/members"
		if err == nil && (a.RoomID == nil || *a.RoomID == "") {
			err = errors.New("missing room_id")
		}
		body["room_id"], body["after"], body["limit"] = a.RoomID, a.After, a.Limit
	case "room_post":
		var a struct {
			RoomID   *string  `json:"room_id"`
			Body     *string  `json:"body"`
			Key      *string  `json:"key"`
			Deadline *float64 `json:"deadline"`
		}
		err, path = decodeArgs(p.Arguments, &a), "/v1/rooms/post"
		if err == nil && (a.RoomID == nil || a.Body == nil || a.Key == nil || a.Deadline == nil) {
			err = errors.New("missing room_id, body, key or deadline")
		}
		body["room_id"], body["body"], body["key"], body["deadline"] = a.RoomID, a.Body, a.Key, a.Deadline
	case "room_read":
		var a struct {
			RoomID *string `json:"room_id"`
			After  int64   `json:"after"`
			Limit  int     `json:"limit"`
		}
		err, path = decodeArgs(p.Arguments, &a), "/v1/rooms/read"
		if err == nil && (a.RoomID == nil || *a.RoomID == "") {
			err = errors.New("missing room_id")
		}
		body["room_id"], body["after"], body["limit"] = a.RoomID, a.After, a.Limit
	case "context_cycle_status":
		var a struct{}
		err, path = decodeArgs(p.Arguments, &a), "/v1/cycles/status"
	case "context_cycle_orient":
		var a struct {
			Agent string `json:"agent"`
			File  string `json:"file"`
		}
		err, path = decodeArgs(p.Arguments, &a), "/v1/cycles/orient"
		if a.Agent != "" {
			body["agent"] = a.Agent
		}
		if a.File != "" {
			body["file"] = a.File
		}
	case "context_cycle_ready", "context_cycle_pickup":
		var a struct {
			CycleID  *string `json:"cycle_id"`
			Revision *int64  `json:"revision"`
			Artifact *string `json:"artifact"`
			Outcome  *string `json:"outcome"`
			Report   *string `json:"report"`
		}
		err, path = decodeArgs(p.Arguments, &a), "/v1/cycles/"+p.Name[len("context_cycle_"):]
		ready := p.Name == "context_cycle_ready"
		switch {
		case err != nil:
		case a.CycleID == nil || a.Revision == nil || a.Artifact == nil:
			err = errors.New("missing cycle_id, revision or artifact")
		case ready && (a.Outcome != nil || a.Report != nil):
			err = errors.New("unknown argument outcome or report")
		case !ready && (a.Outcome == nil || a.Report == nil):
			err = errors.New("missing outcome or report")
		}
		body["cycle_id"], body["revision"], body["artifact"] = a.CycleID, a.Revision, a.Artifact
		if !ready {
			body["outcome"], body["report"] = a.Outcome, a.Report
		}
		// The native client, never the model, supplies the session's current epoch.
		body["epoch"] = s.cycleEpoch(caller)
	case "context_show":
		var a struct {
			After string `json:"after"`
		}
		err, path = decodeArgs(p.Arguments, &a), "/v1/context/show"
		body["after"] = a.After
	case "monitor":
		var a struct {
			Action  string   `json:"action"`
			Kind    string   `json:"kind"`
			Repo    string   `json:"repo"`
			PR      int      `json:"pr"`
			Members []string `json:"members"`
			Kinds   []string `json:"kinds"`
		}
		err, path = decodeArgs(p.Arguments, &a), "/v1/monitor"
		body["action"], body["kind"], body["repo"], body["pr"] = a.Action, a.Kind, a.Repo, a.PR
		if len(a.Members) > 0 {
			body["members"] = a.Members
		}
		if len(a.Kinds) > 0 {
			body["kinds"] = a.Kinds
		}
	case "context_set":
		var a struct {
			Family    *string `json:"target_family"`
			Mode      *string `json:"mode"`
			Threshold *int64  `json:"threshold"`
		}
		err, path = decodeArgs(p.Arguments, &a), "/v1/context/set"
		if err == nil && (a.Family == nil || a.Mode == nil || a.Threshold == nil) {
			err = errors.New("missing target_family, mode or threshold")
		}
		body["family"], body["mode"], body["threshold"] = a.Family, a.Mode, a.Threshold
	case "context_enable":
		var a struct {
			Peer    string `json:"peer"`
			Enabled *bool  `json:"enabled"`
		}
		err, path = decodeArgs(p.Arguments, &a), "/v1/context/enable"
		if err == nil && a.Enabled == nil {
			err = errors.New("missing enabled")
		}
		body["peer"], body["enabled"] = a.Peer, a.Enabled
	case "context_threshold":
		var a struct {
			Peer      string `json:"peer"`
			Threshold *int64 `json:"threshold"`
		}
		err, path = decodeArgs(p.Arguments, &a), "/v1/context/threshold"
		if err == nil && a.Threshold == nil {
			err = errors.New("missing threshold")
		}
		body["peer"], body["threshold"] = a.Peer, a.Threshold
	case "context_model_threshold":
		var a struct {
			Model     string `json:"model"`
			Threshold *int64 `json:"threshold"`
		}
		err, path = decodeArgs(p.Arguments, &a), "/v1/context/model-threshold"
		if err == nil && (a.Model == "" || a.Threshold == nil) {
			err = errors.New("missing model or threshold")
		}
		body["model"], body["threshold"] = a.Model, a.Threshold
	case "peer_status":
		var a struct {
			Peer *string `json:"peer"`
		}
		err, path = decodeArgs(p.Arguments, &a), "/v1/peers/status"
		if err == nil && (a.Peer == nil || *a.Peer == "") {
			err = errors.New("missing peer")
		}
		body["peer"] = a.Peer
	case "send":
		var a struct {
			To      *string `json:"to"`
			Body    *string `json:"body"`
			ReplyTo int64   `json:"reply_to"`
		}
		err, path = decodeArgs(p.Arguments, &a), "/v1/messages/send"
		if err == nil && (a.Body == nil || (a.To == nil && a.ReplyTo == 0)) {
			err = errors.New("missing to or body")
		}
		body["to"], body["body"] = a.To, a.Body
		if a.To == nil {
			body["to"] = ""
		}
		if a.ReplyTo != 0 {
			body["reply_to"] = a.ReplyTo
		}
	case "inbox":
		var a struct {
			After            *int64 `json:"after"`
			ParticipantAfter *int64 `json:"participant_after"`
			Limit            int64  `json:"limit"`
		}
		err, path = decodeArgs(p.Arguments, &a), "/v1/inbox/read"
		body["limit"] = a.Limit
		if a.After != nil {
			body["after"] = a.After
		}
		if a.ParticipantAfter != nil {
			body["participant_after"] = a.ParticipantAfter
		}
	case "ack":
		var a struct {
			Through            *int64 `json:"through"`
			ParticipantThrough *int64 `json:"participant_through"`
		}
		err, path = decodeArgs(p.Arguments, &a), "/v1/inbox/ack"
		if err == nil && a.Through == nil && a.ParticipantThrough == nil {
			err = errors.New("missing through")
		}
		if a.Through != nil {
			body["through"] = a.Through
		}
		if a.ParticipantThrough != nil {
			body["participant_through"] = a.ParticipantThrough
		}
	case "delivery":
		var a struct {
			MessageID *int64 `json:"message_id"`
			LinkID    string `json:"link_id"`
		}
		err, path = decodeArgs(p.Arguments, &a), "/v1/messages/outcome"
		if err == nil && (a.MessageID == nil) == (a.LinkID == "") {
			err = errors.New("give exactly one of message_id and link_id")
		}
		if a.MessageID != nil {
			body["message_id"] = a.MessageID
		} else {
			body["link_id"] = a.LinkID
		}
	case "memory_status", "memory_sync", "memory_ack", "memory_record", "memory_recall":
		path = "/v1/memory/" + p.Name[len("memory_"):]
		allowed := map[string]bool{"consumer": p.Name != "memory_recall"}
		for _, name := range memoryArgs[p.Name] {
			allowed[name] = true
		}
		for name, value := range p.Arguments {
			if !allowed[name] {
				err = errors.New("unknown argument " + name)
				break
			}
			body[name] = value
		}
		if p.Name == "memory_record" && (p.Arguments["type"] == nil || p.Arguments["body"] == nil) {
			err = errors.New("missing argument type or body")
		}
		if p.Name == "memory_recall" && p.Arguments["query"] == nil {
			err = errors.New("missing argument query")
		}
	case "decision_create", "decision_edit", "decision_list", "decision_get", "decision_history", "decision_pending", "decision_ack",
		"decision_close", "decision_withdraw", "decision_restore":
		path, _, err = decisionCall(p.Name, p.Arguments, body)
	default:
		var known bool
		if path, known, err = workCall(p.Name, p.Arguments, body); !known {
			return failure("unknown_tool")
		}
	}
	if err != nil {
		// The text names the argument and the rule, so the caller can correct the call.
		return result(map[string]any{"ok": false, "code": "invalid_arguments", "error": refusalText(strings.TrimPrefix(err.Error(), "json: "))}, true)
	}
	if err := s.ensure(ctx, caller); err != nil {
		return refusal(caller, err)
	}
	s.observeCall(caller, p.Meta)
	data, err := s.daemon(ctx, path, body)
	if code(err) == "caller_inactive" {
		// The record expired or was retired since this server registered it; a call
		// from the live session registers it again.
		if err = s.register(ctx, caller); err == nil {
			data, err = s.daemon(ctx, path, body)
		}
	}
	if err != nil {
		return refusal(caller, err)
	}
	if p.Name == "peers" {
		// The release of this server's program, which changes when it is replaced (#440).
		var reply map[string]json.RawMessage
		if json.Unmarshal(data, &reply) == nil {
			reply["server_version"], _ = json.Marshal(s.release())
			data, _ = json.Marshal(reply)
		}
	}
	return map[string]any{"content": []map[string]any{{"type": "text", "text": string(data)}}, "isError": false}
}

// refusal is the tool result of a failed call. An invalid supplied launch names the
// launcher command that creates a matching association.
func refusal(caller core.Key, err error) map[string]any {
	var refused core.RefusedError
	switch {
	case code(err) == "not_launched":
		return result(map[string]any{"ok": false, "code": "not_launched", "launcher": "koinon " + caller.Family,
			"message": "The supplied launch does not match this session. Start a new session with koinon " + caller.Family + "."}, true)
	case errors.As(err, &refused):
		// The daemon's text names the rule that refused the call, such as a field's bounds.
		reply := map[string]any{"ok": false, "code": refused.Code}
		if len(refused.Details) > 0 {
			reply["details"] = refused.Details
		}
		if refused.Message != "" {
			reply["error"] = refused.Message
		}
		return result(reply, true)
	}
	return failure(code(err))
}

// interval is the renewal interval in force: the daemon's renewal setting from its last
// register or renew reply, or renewEvery before one arrives.
func (s *server) interval() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.renewal > 0 {
		return s.renewal
	}
	return renewEvery
}

// setInterval applies a reply's renewal setting; a reply without one, from an older daemon,
// keeps the interval. The caller holds s.mu.
func (s *server) setInterval(seconds int64) {
	interval := time.Duration(seconds) * time.Second
	if seconds < 30 || seconds > 1800 || interval == s.renewal {
		return
	}
	s.renewal = interval
	select {
	case s.retune <- struct{}{}:
	default:
	}
}

// final reports whether a renewal refusal ends the registration: the session expired,
// retired or changed (session_conflict), is unknown, has no launch, or is refused as a caller.
func final(err error) bool {
	switch code(err) {
	case "session_conflict", "session_not_found", "not_launched", "caller_inactive", "stale_holder", "invalid_request":
		return true
	}
	return false
}

// expired reports a renewal refused because the session expired, and was neither retired
// nor fenced by a holder change while it was expired.
func expired(err error) bool {
	var refused core.RefusedError
	if !errors.As(err, &refused) || refused.Code != "session_conflict" {
		return false
	}
	var details struct {
		State  string `json:"state"`
		Fenced bool   `json:"fenced"`
	}
	return json.Unmarshal(refused.Details, &details) == nil && details.State == "expired" && !details.Fenced
}

func code(err error) string {
	var refused core.RefusedError
	switch {
	case errors.As(err, &refused):
		return refused.Code
	case errors.Is(err, core.ErrUnavailable):
		return "daemon_unavailable"
	}
	return "daemon_error"
}

// daemon calls the API with the private secret, reading it again after a failure so a
// recreated state root is picked up, at the address that Resolve gives now.
func (s *server) daemon(ctx context.Context, path string, body any) (json.RawMessage, error) {
	address := s.c.Address
	if s.c.Resolve != nil {
		var err error
		if address, err = s.c.Resolve(); err != nil {
			return nil, err
		}
	}
	s.mu.Lock()
	secret := s.secret
	s.mu.Unlock()
	if secret == "" {
		var err error
		if secret, err = core.ReadSecret(s.c.StateDir); err != nil {
			return nil, core.ErrUnavailable
		}
		s.mu.Lock()
		s.secret = secret
		s.mu.Unlock()
	}
	data, err := core.Call(ctx, address, secret, path, body)
	var refused core.RefusedError
	if errors.Is(err, core.ErrUnavailable) || errors.As(err, &refused) && refused.Code == "unauthorized" {
		s.mu.Lock()
		s.secret = ""
		s.mu.Unlock()
	}
	return data, err
}

// ensure registers the caller when this server has not registered it recently, and makes
// it the session that renewLoop keeps active.
func (s *server) ensure(ctx context.Context, caller core.Key) error {
	now := s.c.Now()
	s.mu.Lock()
	s.latest = caller
	current, found := s.sessions[caller]
	s.mu.Unlock()
	if found && now.Sub(current.at) < s.interval() && (current.retryAt.IsZero() || now.Before(current.retryAt)) {
		return nil
	}
	return s.register(ctx, caller)
}

func (s *server) register(ctx context.Context, caller core.Key) error {
	return s.registerAs(ctx, caller, true)
}

// registerAs registers the caller. toolCall says that the session's own tool call caused the
// registration; only the renewal of an expired session registers without one, and it can then
// take back an unheld participant address but never take one from its holder.
func (s *server) registerAs(ctx context.Context, caller core.Key, toolCall bool) error {
	r := core.Registration{Family: caller.Family, ID: caller.ID, Directory: s.c.Directory, ToolCall: toolCall}
	if gitRepository(ctx, s.c.Directory) {
		r.Repository = s.c.Directory
	}
	// A missing launch registers a plain peer. The daemon checks a supplied launch's
	// family, directory and host process, or its background job.
	r.LaunchID = s.c.Getenv("KOINON_LAUNCH_ID")
	r.Ancestors = s.ancestors()
	r.Tmux = s.registrationPane(ctx)
	if caller.Family == "claude" {
		r.WakeTarget, _ = json.Marshal(map[string]any{"claude_pid": s.c.ParentPID})
	}
	s.mu.Lock()
	r.Subagent = s.subagents[caller]
	s.mu.Unlock()
	data, err := s.daemon(ctx, "/v1/sessions/register", r)
	if err != nil {
		return err
	}
	var reply struct {
		Session core.Session `json:"session"`
		Renewal int64        `json:"renewal_seconds"`
	}
	if err := json.Unmarshal(data, &reply); err != nil {
		return err
	}
	s.mu.Lock()
	s.setInterval(reply.Renewal)
	now := s.c.Now()
	current := registered{revision: reply.Session.Revision, at: now}
	if result := reply.Session.Succession; !reply.Session.HoldsAddress && result != nil &&
		result.Result == "refused" && result.Reason == "holder_active" {
		// Wait the daemon's remaining duration from receipt. Do not compare its wall
		// clock with this client's, and do not register until another tool call.
		current.retryAt = now.Add(time.Duration(result.RetryAfterMS) * time.Millisecond)
	}
	s.sessions[caller] = current
	s.mu.Unlock()
	s.nameAfterRegistration(caller, reply.Session)
	return nil
}

// ancestors is this server's parent process and its ancestors, nearest first, from the
// process table; without the table, only the parent.
func (s *server) ancestors() []int {
	parents := map[int]int{}
	if s.c.Parents != nil {
		if table, err := s.c.Parents(); err == nil {
			parents = table
		}
	}
	result := []int{}
	for pid := s.c.ParentPID; pid > 1 && len(result) < maxAncestors; {
		result = append(result, pid)
		parent, found := parents[pid]
		if !found {
			break
		}
		pid = parent
	}
	return result
}

func (s *server) renew(ctx context.Context) {
	s.mu.Lock()
	caller := s.latest
	current, found := s.sessions[caller]
	s.mu.Unlock()
	if !found {
		return
	}
	data, err := s.daemon(ctx, "/v1/sessions/renew", core.Mutation{Family: caller.Family, ID: caller.ID, IfRevision: current.revision})
	var reply struct {
		Session core.Session `json:"session"`
		Renewal int64        `json:"renewal_seconds"`
	}
	s.mu.Lock()
	if err != nil || json.Unmarshal(data, &reply) != nil {
		// A refusal that ends this registration stops renewal; the next tool call registers
		// again. An unreachable daemon, blocked storage or a timeout is tried again at the
		// next interval, so an idle session is not lost to one failure (#249). A session
		// that expired, for example while the daemon was down, registers again at once with
		// the same identity and launch (#283); a retired or fenced one stays dropped.
		lapsed := expired(err)
		if final(err) && !lapsed {
			delete(s.sessions, caller)
		}
		s.mu.Unlock()
		if lapsed {
			// It stays in the renewal set until the registration succeeds or is refused
			// for good, so a transient failure is tried again at the next interval.
			if err := s.registerAs(ctx, caller, false); err != nil && final(err) {
				s.mu.Lock()
				delete(s.sessions, caller)
				s.mu.Unlock()
			}
		}
		return
	}
	s.setInterval(reply.Renewal)
	current.revision, current.at = reply.Session.Revision, s.c.Now()
	if reply.Session.HoldsAddress {
		current.retryAt = time.Time{}
	}
	s.sessions[caller] = current
	s.mu.Unlock()
	// A renewal can give the session its alias.
	s.nameAfterRegistration(caller, reply.Session)
}

func gitRepository(ctx context.Context, directory string) bool {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", directory, "rev-parse", "--git-dir")
	cmd.Env = core.CleanGitEnvironment()
	return cmd.Run() == nil
}
