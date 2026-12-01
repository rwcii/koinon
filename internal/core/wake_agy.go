package core

import "context"

// wakeAgy uses the same pane and foreground proof as the managed cycle. A fresh
// busy observation defers, but the screen can prove an idle pane after it goes stale.
func (s *Store) wakeAgy(ctx context.Context, session Session, notice string) wakeResult {
	activity := s.sessionObservations(ctx, session)["activity"].Value
	if activity != nil && (activity.State == "busy" || activity.State == "waiting") {
		return waiting("receiver_busy")
	}
	var t CycleTarget
	var executable string
	if err := s.db.QueryRowContext(ctx, `SELECT host_pid,host_start,tmux_socket,tmux_pane,tmux_path FROM sessions WHERE family='agy' AND id=?`,
		session.ID).Scan(&t.HostPID, &t.HostStart, &t.Socket, &t.Pane, &executable); err != nil {
		return waiting("agy_target_unavailable")
	}
	t.tools = s.hostTools(executable)
	prove := func() error { return agyForeground(ctx, t.tools, t.HostPID, t.HostStart, t.Socket, t.Pane) }
	if err := prove(); err != nil {
		return waiting(tmuxReason(err, "agy_target_unavailable"))
	}
	before, err := readAgy(ctx, t)
	if err != nil {
		return waiting(tmuxReason(err, "agy_target_unavailable"))
	}
	if !agyIdle(before) || agyDialog(before).dialog.Digest != "" {
		return waiting("receiver_busy")
	}

	if _, err := t.tools.tmux(ctx, t.Socket, "send-keys", "-t", t.Pane, "-l", notice); err != nil {
		return uncertain("pane_enter_not_sent")
	}
	want := squeeze(notice)
	matches := func(screen codexScreen) bool {
		draft, ok := agyComposer(screen)
		return ok && len(draft.menu) == 0 && agyDialog(screen).dialog.Digest == "" && squeeze(draft.text) == want
	}
	if !awaitAgy(ctx, t, matches) || prove() != nil {
		return uncertain("pane_enter_not_sent")
	}
	typed, err := readAgy(ctx, t)
	if err != nil || !matches(typed) {
		return uncertain("pane_enter_not_sent")
	}
	if _, err := t.tools.tmux(ctx, t.Socket, "send-keys", "-t", t.Pane, "Enter"); err != nil {
		return uncertain("pane_submission_unconfirmed")
	}
	if awaitAgy(ctx, t, func(after codexScreen) bool { return agySubmitted(before, after, notice) }) {
		return accepted()
	}
	return uncertain("pane_submission_unconfirmed")
}
