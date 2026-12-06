package core

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
)

// #957: a verdict notice names the next step and its tool for each verdict value.
func TestVerdictNoticeNamesNextStep(t *testing.T) {
	for verdict, want := range map[string][]string{
		"approved":     {"is approved", "decision_ack", "author does the work", "runs its command", "decision_close", "another recipient does only its own named part"},
		"declined":     {"is declined", "do not do the action", "decision_ack"},
		"completed":    {"completed the task", "continue the work that waited", "decision_ack"},
		"feedback":     {"decision_edit", "decision_withdraw"},
		"acknowledged": {"no decision to record", "decision_ack"},
		"dismissed":    {"decision_ack"},
	} {
		body := verdictNoticeBody("NEXT-1", verdict, 7)
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("%s notice %q lacks %q", verdict, body, w)
			}
		}
	}
	if !strings.HasPrefix(verdictNoticeBody("NEXT-1", "approved", 7), "Decision NEXT-1 has a verdict (7).") {
		t.Error("approved notice lost its documented first sentence")
	}
}

// #957: SessionRegistered is true only for an active, unretired, unexpired session.
func TestSessionRegistered(t *testing.T) {
	s, _ := testStore(t)
	session := join(t, s, "claude", "synthetic-ask-1", "")
	key := Key{Family: "claude", ID: session.ID}
	ctx := context.Background()
	if ok, err := s.SessionRegistered(ctx, key); err != nil || !ok {
		t.Fatalf("active session: %v %v", ok, err)
	}
	if ok, err := s.SessionRegistered(ctx, Key{Family: "claude", ID: "synthetic-unknown"}); err != nil || ok {
		t.Fatalf("unknown session: %v %v", ok, err)
	}
	if _, err := s.SessionRegistered(ctx, Key{Family: "maintainer", ID: "maintainer"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("maintainer: %v", err)
	}
	if _, err := fixtureExec(s, `UPDATE sessions SET expires_at=1 WHERE family='claude' AND id=?`, session.ID); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.SessionRegistered(ctx, key); err != nil || ok {
		t.Fatalf("expired session: %v %v", ok, err)
	}
	other := join(t, s, "codex", "synthetic-ask-2", "")
	if _, err := fixtureExec(s, `UPDATE sessions SET retired_at=1 WHERE family='codex' AND id=?`, other.ID); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.SessionRegistered(ctx, Key{Family: "codex", ID: other.ID}); err != nil || ok {
		t.Fatalf("retired session: %v %v", ok, err)
	}
}

// #957: the pickup orientation repeats the board rule and the no-idle rule.
func TestContextCycleOrientRepeatsRules(t *testing.T) {
	f := newCycleFixture(t)
	join(t, f.s, "grok", "synthetic-rules-1", f.repo)
	got, err := f.s.ContextCycleOrient(context.Background(), Key{"grok", "synthetic-rules-1"}, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"decision board with decision_create", "With no assigned work, do not wait"} {
		if !strings.Contains(got.Rules, want) {
			t.Errorf("orient rules lack %q: %q", want, got.Rules)
		}
	}
}

// #957: the registered route answers through HTTP, with the post-/clear Claude fallback only
// for a verified host.
func TestSessionsRegisteredRoute(t *testing.T) {
	d, root := startTestDaemon(t)
	s := d.store
	secret, err := ReadSecret(root)
	if err != nil {
		t.Fatal(err)
	}
	address := d.Addresses()[0]
	before := join(t, s, "claude", "synthetic-before-clear", "")
	if _, err := s.db.Exec(`UPDATE sessions SET host_pid=4000,host_start=66 WHERE family='claude' AND id=?`, before.ID); err != nil {
		t.Fatal(err)
	}
	retired := join(t, s, "codex", "synthetic-retired", "")
	if _, err := s.db.Exec(`UPDATE sessions SET retired_at=1 WHERE family='codex' AND id=?`, retired.ID); err != nil {
		t.Fatal(err)
	}
	s.processStart = func(pid int) (int64, error) {
		switch pid {
		case 999, 998:
			return 50, nil
		case 4000:
			return 66, nil
		}
		return 0, errors.New("unknown process")
	}
	s.processParent = parentIn(map[int]int{999: 4000, 998: 1})
	ask := func(body map[string]any) bool {
		t.Helper()
		status, reply := post(t, address, secret, "/v1/sessions/registered", body)
		if status != 200 || reply["ok"] != true {
			t.Fatalf("%v: %d %v", body, status, reply)
		}
		return reply["registered"] == true
	}
	reporter := func(pid int) map[string]any { return map[string]any{"pid": pid, "start": 50} }
	for name, c := range map[string]struct {
		body map[string]any
		want bool
	}{
		"active":                 {map[string]any{"family": "claude", "session_id": before.ID}, true},
		"post-clear on its host": {map[string]any{"family": "claude", "session_id": "synthetic-after-clear", "claude_reporter": reporter(999)}, true},
		"post-clear, other host": {map[string]any{"family": "claude", "session_id": "synthetic-after-clear", "claude_reporter": reporter(998)}, false},
		"unknown, no reporter":   {map[string]any{"family": "claude", "session_id": "synthetic-after-clear"}, false},
		"retired":                {map[string]any{"family": "codex", "session_id": retired.ID}, false},
	} {
		if got := ask(c.body); got != c.want {
			t.Errorf("%s: registered=%v, want %v", name, got, c.want)
		}
	}
}

// #957: the pickup answer repeats the board rule and the no-idle rule.
func TestPickupReplyRepeatsRules(t *testing.T) {
	w := httptest.NewRecorder()
	pickupReply(w, CycleView{ID: "synthetic-cycle", State: cycleComplete}, nil)
	var reply struct {
		OK    bool      `json:"ok"`
		Cycle CycleView `json:"cycle"`
		Rules string    `json:"rules"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil || !reply.OK || reply.Cycle.ID != "synthetic-cycle" {
		t.Fatalf("reply: %s %v", w.Body.Bytes(), err)
	}
	for _, want := range []string{"decision board with decision_create", "With no assigned work, do not wait"} {
		if !strings.Contains(reply.Rules, want) {
			t.Errorf("pickup rules lack %q: %q", want, reply.Rules)
		}
	}
}
