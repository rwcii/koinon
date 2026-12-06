package core

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// #957: a verdict notice names the next step and its tool for each verdict value.
func TestVerdictNoticeNamesNextStep(t *testing.T) {
	for verdict, want := range map[string][]string{
		"approved":     {"is approved", "decision_ack", "run its command", "decision_close"},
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
