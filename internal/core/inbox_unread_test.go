package core

import (
	"context"
	"testing"
)

// #909: a reader that gives no start reads each inbox after its acknowledged sequence, so a
// pickup gets the unacknowledged messages and not the retained history. A given start,
// including 0, keeps its meaning.
func TestReadUnreadStartsAtAcknowledged(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	repo := namedRepo(t, "koinon")
	a := joinAs(t, s, "codex", "synthetic-a", repo, "")
	join(t, s, "claude", "synthetic-sender", repo)
	from, reader := Key{"claude", "synthetic-sender"}, Key{"codex", "synthetic-a"}
	for _, body := range []string{"p1", "p2", "p3"} {
		if _, err := s.Send(ctx, from, "codex-koinon", body); err != nil {
			t.Fatal(err)
		}
	}
	for _, body := range []string{"s1", "s2"} {
		if _, err := s.Send(ctx, from, a.Name, body); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := s.AckParticipant(ctx, reader, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Ack(ctx, reader, 1); err != nil {
		t.Fatal(err)
	}
	bodies := func(in Inbox) string {
		out := ""
		for _, m := range in.Messages {
			out += m.Body + " "
		}
		return out
	}
	got, err := s.ReadUnread(ctx, reader, nil, nil, 10)
	if err != nil || bodies(got) != "s2 p3 " || got.AckedThrough != 1 || got.Participant == nil || got.Participant.AckedThrough != 2 {
		t.Fatalf("no start: %q %+v %v", bodies(got), got, err)
	}
	zero := int64(0)
	got, err = s.ReadUnread(ctx, reader, &zero, &zero, 10)
	if err != nil || bodies(got) != "s1 s2 p1 p2 p3 " {
		t.Fatalf("start 0: %q %v", bodies(got), err)
	}
	// Only the session start is given: the participant still starts at its acknowledgement.
	got, err = s.ReadUnread(ctx, reader, &zero, nil, 10)
	if err != nil || bodies(got) != "s1 s2 p3 " {
		t.Fatalf("session start only: %q %v", bodies(got), err)
	}
	// ReadInboxes keeps its meaning: no participant start is 0.
	got, err = s.ReadInboxes(ctx, reader, 0, nil, 10)
	if err != nil || bodies(got) != "s1 s2 p1 p2 p3 " {
		t.Fatalf("ReadInboxes: %q %v", bodies(got), err)
	}
}
