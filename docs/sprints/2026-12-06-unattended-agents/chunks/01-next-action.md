# Chunk 01 — Next action in view

Cites `../decision.md` (Earlier decision in scope; acceptance 1) and `../definition-of-done.md`
(Next action in view). Issue #957. Approved on the decision board on 2026-12-06 (revision 2).

## Outcome

At a decision point, at a verdict, with no assigned work and after a context cycle, the text
in view of the agent names the next action. A question for the maintainer goes on the board,
and the agent continues the work that does not wait.

## Work

1. Skills: at the decision point of `pair`, `sprint`, `check`, `preflight`, `release`,
   `sprint-closeout`, `peer-review` and `record`, one line: a question for the maintainer goes
   on the board as a card; continue the work that does not wait. Change `pickup` line 65,
   `sprint` line 13, `pair` line 19 and `coordinate` line 121 ("ask" or "report to the
   maintainer") to a card. Follow `agents/skills/AGENTS.md`; regenerate the OpenCode
   wrappers.
2. First-connect text (`internal/mcp/server.go`, instructions): add the no-idle rule that
   PDR 005, Decision 5 approved: with no assigned work, read `work_list`, `decision_pending`
   and the open issues, take the next item, or tell the lead.
3. `internal/core/context_cycle_orient.go`: the orient result and the pickup output repeat
   the board rule and the no-idle rule.
4. `internal/core/decision_verdicts.go`: each verdict notice names its next step. Approved: do
   the work and run the command, then `decision_close`. Declined: stop that action, then
   `decision_ack`. Task completed: continue the work that waited, then `decision_ack`. Feedback
   stays as it is. Acknowledged fyi and dismissed: `decision_ack`.
5. `internal/setup/ask_hook.go` (new) and `internal/setup/claude_hooks.go`: `koinon hook claude-ask`,
   a Claude Code PreToolUse hook with the matcher `AskUserQuestion`. When the session is
   registered with the daemon, it denies the call with: "Put this question on the decision
   board with decision_create, then continue the work that does not wait." In every other
   case it prints nothing and the call goes on. Setup and uninstall keep the person's own
   hooks. Add the `hook claude-ask` entry to `cmd/koinon/main.go` (shared dispatch). The hook reads
   the read-only daemon route `/v1/sessions/registered` (`internal/core/session_registered.go`,
   new; route entry in the shared `internal/core/routes.go`; PROTOCOL.md).
6. Other families: check each host for a question tool and a hook point, and record the result
   in PDR 005, Decision 5. Add the Codex hook here (`internal/setup/codex_hooks.go`; Codex CLI
   0.174.0 has `request_user_input`, `request_user_input_async` and a `PreToolUse` event) and the
   Grok hook (`~/.grok/hooks/koinon.json`; Grok 1.0.104 has `ask_user_question` and a
   `PreToolUse` event; its input `sessionId` must match `GROK_SESSION_ID`) and the agy hook
   (Koinon's entry of `~/.gemini/config/hooks.json`; agy 1.5.25 has `ask_question` and a
   `PreToolUse` event). The
   OpenCode hook is implemented and tested in chunk 05, which owns the plugin section. File
   one issue for each family with no hook point.
7. `internal/library/catalog.go`: the board rule (not the no-idle rule, which items 2 and 3
   place) in the catalog guidance block (`setup.guidance`), the item that a project adopts or
   declines for its agent instructions.
8. Records: PDR 005, Decision 5 gets the 2026-12-06 decision with the maintainer's words.
   Guide (shared): the Decisions section names the hook and the no-idle rule. CHANGELOG.

## Tests

As in the definition of done, Next action in view.
