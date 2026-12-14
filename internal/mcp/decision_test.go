package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/rwcii/koinon/internal/core"
)

// The decision tools take the caller from native identity in every family; unknown and
// missing arguments, including verdict and agent-row fields, are refused by name (#206).
func TestDecisionToolsEveryNativeFamily(t *testing.T) {
	for i, c := range callers {
		t.Run(c.family, func(t *testing.T) {
			h := c.harness(t)
			with := func(args map[string]any) map[string]any {
				for k, v := range c.args {
					args[k] = v
				}
				return args
			}
			reference := fmt.Sprintf("T-%d", i)
			deadline := float64(time.Now().Unix() + 600)
			r, failed := h.tool("decision_create", with(map[string]any{"reference": reference, "title": "Synthetic " + c.family,
				"kind": "decision", "context": "- synthetic fact", "changes": "none", "commands": []string{"go test ./..."}, "key": "k", "deadline": deadline}), c.meta)
			if failed || r["ok"] != true || r["result"].(map[string]any)["revision"] != 1.0 {
				t.Fatalf("create: %v", r)
			}
			r, failed = h.tool("decision_edit", with(map[string]any{"reference": reference, "if_revision": 1, "order": 2}), c.meta)
			if failed || r["result"].(map[string]any)["revision"] != 2.0 {
				t.Fatalf("edit: %v", r)
			}
			r, failed = h.tool("decision_get", with(map[string]any{"reference": reference}), c.meta)
			if failed || r["result"].(map[string]any)["family"] != nil || r["result"].(map[string]any)["author_family"] != c.family {
				t.Fatalf("get: %v", r)
			}
			r, failed = h.tool("decision_list", with(map[string]any{"filter": "waiting"}), c.meta)
			if failed || len(r["result"].(map[string]any)["items"].([]any)) != 1 {
				t.Fatalf("list: %v", r)
			}
			r, failed = h.tool("decision_list", with(map[string]any{"filter": "waiting", "repository": "/synthetic/unrelated.git", "limit": 1}), c.meta)
			if failed || len(r["result"].(map[string]any)["items"].([]any)) != 0 {
				t.Fatalf("repository-filtered list: %v", r)
			}
			for tool, args := range map[string]map[string]any{
				"decision_edit":   {"reference": reference, "if_revision": 2, "verdict": "approved"},
				"decision_create": {"reference": "X-1", "title": "t", "kind": "fyi", "key": "k2", "deadline": deadline, "caller": "other"},
				"decision_list":   {"filter": "waiting", "activity": "idle"},
				"decision_get":    {"reference": reference, "audit": true},
			} {
				// A caller argument is refused before the argument check, as identity_unavailable.
				if r, failed := h.tool(tool, with(args), c.meta); !failed || (r["code"] != "invalid_arguments" && args["caller"] == nil) {
					t.Fatalf("%s accepted %v: %v", tool, args, r)
				}
			}
			for tool, args := range map[string]map[string]any{
				"decision_create": {"reference": "X-1", "title": "t", "kind": "fyi", "key": "k2"},
				"decision_edit":   {"reference": reference, "title": "x"},
				"decision_list":   {},
				"decision_get":    {},
			} {
				if r, failed := h.tool(tool, with(args), c.meta); !failed || r["code"] != "invalid_arguments" {
					t.Fatalf("%s without a required argument: %v", tool, r)
				}
			}
		})
	}
}

// The chunk 02 decision tools reach the daemon in every native family, and no tool or
// argument can give a verdict.
func TestDecisionVerdictToolsEveryNativeFamily(t *testing.T) {
	for i, c := range callers {
		t.Run(c.family, func(t *testing.T) {
			h := c.harness(t)
			with := func(args map[string]any) map[string]any {
				for k, v := range c.args {
					args[k] = v
				}
				return args
			}
			reference := fmt.Sprintf("U-%d", i)
			deadline := float64(time.Now().Unix() + 600)
			if r, failed := h.tool("decision_create", with(map[string]any{"reference": reference, "title": "t", "kind": "decision", "context": "- synthetic fact", "changes": "none", "key": "k", "deadline": deadline}), c.meta); failed {
				t.Fatalf("create: %v", r)
			}
			if r, failed := h.tool("decision_history", with(map[string]any{"reference": reference}), c.meta); failed || len(r["result"].(map[string]any)["verdicts"].([]any)) != 0 {
				t.Fatalf("history: %v", r)
			}
			if r, failed := h.tool("decision_pending", with(map[string]any{}), c.meta); failed || len(r["result"].(map[string]any)["deliveries"].([]any)) != 0 {
				t.Fatalf("pending: %v", r)
			}
			if r, failed := h.tool("decision_pending", with(map[string]any{"summary": true, "limit": 5}), c.meta); failed || len(r["result"].(map[string]any)["deliveries"].([]any)) != 0 {
				t.Fatalf("pending summary (#909): %v", r)
			}
			if r, failed := h.tool("decision_ack", with(map[string]any{"verdict_ids": []int{1}}), c.meta); failed || len(r["result"].(map[string]any)["acknowledged"].([]any)) != 0 {
				t.Fatalf("ack: %v", r)
			}
			if r, failed := h.tool("decision_close", with(map[string]any{"reference": reference, "if_revision": 1, "key": "k", "deadline": deadline}), c.meta); !failed || r["code"] != "not_in_progress" {
				t.Fatalf("close: %v", r)
			}
			if r, failed := h.tool("decision_restore", with(map[string]any{"reference": reference}), c.meta); !failed || r["code"] != "not_found" {
				t.Fatalf("restore: %v", r)
			}
			// The author withdraws the item and reopens it (#504).
			if r, failed := h.tool("decision_withdraw", with(map[string]any{"reference": reference, "if_revision": 1, "key": "k", "deadline": deadline}), c.meta); !failed || r["code"] != "invalid_arguments" {
				t.Fatalf("withdraw without a reason: %v", r)
			}
			if r, failed := h.tool("decision_withdraw", with(map[string]any{"reference": reference, "if_revision": 1, "reason": "done", "key": "k", "deadline": deadline}), c.meta); failed ||
				r["result"].(map[string]any)["state"] != "archived" || r["result"].(map[string]any)["withdrawn"] != true {
				t.Fatalf("withdraw: %v", r)
			}
			if r, failed := h.tool("decision_restore", with(map[string]any{"reference": reference, "if_revision": 1}), c.meta); failed ||
				r["result"].(map[string]any)["state"] != "active" || r["result"].(map[string]any)["revision"] != float64(2) {
				t.Fatalf("reopen: %v", r)
			}
			if r, failed := h.tool("decision_history", with(map[string]any{"reference": reference, "withdrawals": true}), c.meta); failed ||
				len(r["result"].(map[string]any)["withdrawals"].([]any)) != 1 {
				t.Fatalf("withdrawal history: %v", r)
			}
			for tool, args := range map[string]map[string]any{
				"decision_withdraw": {"reference": reference, "if_revision": 2, "reason": "done", "key": "k2", "deadline": deadline, "verdict": "approved"},
				"decision_ack":      {"verdict_ids": []int{1}, "verdict": "approved"},
				"decision_close":    {"reference": reference, "if_revision": 1, "key": "k", "deadline": deadline, "verdict": "approved"},
				"decision_pending":  {"name": "other"},
			} {
				if r, failed := h.tool(tool, with(args), c.meta); !failed || r["code"] != "invalid_arguments" {
					t.Fatalf("%s accepted %v: %v", tool, args, r)
				}
			}
			for _, tool := range []string{"decision_verdict", "decision_approve", "decision_dismiss"} {
				if r, failed := h.tool(tool, with(map[string]any{"reference": reference}), c.meta); !failed || r["code"] != "unknown_tool" {
					t.Fatalf("%s: %v", tool, r)
				}
			}
		})
	}
}

// The form reaches an author in the tool text at each write (CARD-FORM-AT-WRITE-635).
func TestDecisionWriteToolsGiveTheCardForm(t *testing.T) {
	for _, tool := range decisionTools {
		name := tool["name"].(string)
		if name != "decision_create" && name != "decision_edit" {
			continue
		}
		if !strings.Contains(tool["description"].(string), "form_notes") {
			t.Errorf("%s description: %q", name, tool["description"])
		}
		properties := tool["inputSchema"].(map[string]any)["properties"].(map[string]any)
		for field, want := range map[string]string{"title": core.CardTitleForm, "kind": core.CardKindForm, "context": core.CardContextForm, "recommendation": core.CardRecommendationForm} {
			description, _ := properties[field].(map[string]any)["description"].(string)
			if !strings.Contains(description, want) {
				t.Errorf("%s %s: %q", name, field, description)
			}
		}
	}
}

// #920: decision_pending summary=true omits the card entry while retaining delivery
// identifiers and disposition; without summary, the card details appear in entry.
func TestDecisionPendingSummaryWithRealVerdict(t *testing.T) {
	c := callers[0]
	h := c.harness(t)
	with := func(args map[string]any) map[string]any {
		for k, v := range c.args {
			args[k] = v
		}
		return args
	}
	peersRes, failed := h.tool("peers", with(map[string]any{}), c.meta)
	if failed {
		t.Fatalf("peers: %v", peersRes)
	}
	var selfName string
	for _, row := range peersRes["peers"].([]any) {
		m := row.(map[string]any)
		if m["self"] == true {
			selfName = m["name"].(string)
			break
		}
	}
	if selfName == "" {
		t.Fatalf("self peer not found: %v", peersRes)
	}
	const ref = "SUM-920"
	const cardContext = "Synthetic context body for #920 summary coverage."
	const cardRec = "Synthetic recommendation for #920."
	deadline := float64(time.Now().Unix() + 600)
	if r, failed := h.tool("decision_create", with(map[string]any{
		"reference":      ref,
		"title":          "Synthetic summary test",
		"kind":           "decision",
		"context":        cardContext,
		"changes":        "none",
		"recommendation": cardRec,
		"recipients":     []string{selfName},
		"key":            "sum-920-create",
		"deadline":       deadline,
	}), c.meta); failed {
		t.Fatalf("create: %v", r)
	}
	bearer, err := core.ReadSecret(h.root)
	if err != nil {
		t.Fatal(err)
	}
	addr := h.d.Addresses()[0]
	ctx := context.Background()
	mSecret, err := core.GenerateMaintainerSecret()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.Call(ctx, addr, bearer, "/v1/maintainer/secret", map[string]any{"action": "set", "secret": mSecret}); err != nil {
		t.Fatalf("set maintainer secret: %v", err)
	}
	sessRaw, err := core.Call(ctx, addr, bearer, "/v1/maintainer/session", map[string]any{"secret": mSecret, "client": "synthetic-test"})
	if err != nil {
		t.Fatalf("maintainer session: %v", err)
	}
	var sessReply struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(sessRaw, &sessReply); err != nil || sessReply.Token == "" {
		t.Fatalf("decode maintainer session: %v %s", err, sessRaw)
	}
	verdictRaw, err := core.Call(ctx, addr, bearer, "/v1/maintainer/decision-verdict", map[string]any{
		"token":     sessReply.Token,
		"reference": ref,
		"revision":  1,
		"verdict":   "approved",
		"note":      "Synthetic approval note.",
	})
	if err != nil {
		t.Fatalf("verdict: %v", err)
	}
	var verdictReply struct {
		Result struct {
			ID int64 `json:"verdict_id"`
		} `json:"result"`
	}
	if err := json.Unmarshal(verdictRaw, &verdictReply); err != nil || verdictReply.Result.ID <= 0 {
		t.Fatalf("decode verdict: %v %s", err, verdictRaw)
	}
	verdictID := verdictReply.Result.ID

	fullRes, failed := h.tool("decision_pending", with(map[string]any{}), c.meta)
	if failed {
		t.Fatalf("pending full: %v", fullRes)
	}
	fullDeliveries := fullRes["result"].(map[string]any)["deliveries"].([]any)
	if len(fullDeliveries) != 1 {
		t.Fatalf("full deliveries: %v", fullDeliveries)
	}
	fullRow := fullDeliveries[0].(map[string]any)
	entry, _ := fullRow["entry"].(string)
	if !strings.Contains(entry, cardContext) || !strings.Contains(entry, cardRec) {
		t.Fatalf("full pending missing card entry: %v", fullRow)
	}

	sumRes, failed := h.tool("decision_pending", with(map[string]any{"summary": true, "limit": 5}), c.meta)
	if failed {
		t.Fatalf("pending summary: %v", sumRes)
	}
	sumDeliveries := sumRes["result"].(map[string]any)["deliveries"].([]any)
	if len(sumDeliveries) != 1 {
		t.Fatalf("summary deliveries: %v", sumDeliveries)
	}
	sumRow := sumDeliveries[0].(map[string]any)
	if _, hasEntry := sumRow["entry"]; hasEntry {
		t.Fatalf("summary delivery must omit entry: %v", sumRow)
	}
	if int64(sumRow["verdict_id"].(float64)) != verdictID ||
		sumRow["reference"] != ref ||
		sumRow["verdict"] != "approved" ||
		int64(sumRow["revision"].(float64)) != 1 ||
		sumRow["at"].(float64) <= 0 {
		t.Fatalf("summary delivery missing identifiers or disposition: %v", sumRow)
	}

	getSum, failed := h.tool("decision_get", with(map[string]any{"reference": ref, "summary": true}), c.meta)
	if failed {
		t.Fatalf("decision_get summary: %v", getSum)
	}
	getSumRes := getSum["result"].(map[string]any)
	if getSumRes["reference"] != ref || getSumRes["title"] != "Synthetic summary test" {
		t.Fatalf("decision_get summary fields: %v", getSumRes)
	}
	for _, omitted := range []string{"context", "recommendation", "agent_text", "prior", "commands"} {
		if _, present := getSumRes[omitted]; present {
			t.Fatalf("decision_get summary leaked %s: %v", omitted, getSumRes)
		}
	}
	if rec, _ := getSumRes["record"].(map[string]any); rec == nil || rec["instruction"] == "" {
		t.Fatalf("decision_get summary missing record instruction: %v", getSumRes)
	} else if _, hasEntry := rec["entry"]; hasEntry {
		t.Fatalf("decision_get summary record leaked entry: %v", rec)
	}
	if v, _ := getSumRes["verdict"].(map[string]any); v == nil || v["verdict"] != "approved" {
		t.Fatalf("decision_get summary verdict: %v", getSumRes)
	} else if _, hasSnap := v["snapshot"]; hasSnap {
		t.Fatalf("decision_get summary verdict leaked snapshot: %v", v)
	}

	// decision_close returns a slim summary reply without full card bodies or verdict snapshot.
	closeRes, failed := h.tool("decision_close", with(map[string]any{
		"reference": ref, "if_revision": 1, "note": "Shipped.", "key": "close-sum-1", "deadline": deadline,
	}), c.meta)
	if failed {
		t.Fatalf("decision_close: %v", closeRes)
	}
	closed := closeRes["result"].(map[string]any)
	if closed["reference"] != ref || closed["state"] != "archived" || closed["outcome_note"] != "Shipped." {
		t.Fatalf("decision_close fields: %v", closed)
	}
	for _, omitted := range []string{"context", "recommendation", "agent_text", "prior", "verdict", "record"} {
		if _, present := closed[omitted]; present {
			t.Fatalf("decision_close leaked %s: %v", omitted, closed)
		}
	}

	// decision_edit returns a slim summary reply without full card bodies.
	editRes, failed := h.tool("decision_edit", with(map[string]any{
		"reference": ref, "if_revision": 1, "title": "Edited summary test",
	}), c.meta)
	if failed {
		t.Fatalf("decision_edit: %v", editRes)
	}
	edited := editRes["result"].(map[string]any)
	if edited["reference"] != ref || edited["revision"] != float64(2) || edited["state"] != "active" {
		t.Fatalf("decision_edit fields: %v", edited)
	}
	for _, omitted := range []string{"context", "recommendation", "agent_text", "prior", "verdict", "record"} {
		if _, present := edited[omitted]; present {
			t.Fatalf("decision_edit leaked %s: %v", omitted, edited)
		}
	}
}
