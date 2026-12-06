# Chunk 05 — Sub-agents keep off the address

Cites `../decision.md` (acceptance 5) and `../definition-of-done.md` (Addresses are not
stolen). Issues #934, #935.

## Outcome

A sub-agent of any family never takes its parent's participant address. The parent's own
successor after a reset still does (PDR 001, Decision 4).

## Work

1. For each family (Claude, Codex, Grok, agy, OpenCode, DeepSeek), check how the host starts a
   sub-agent and what Koinon sees from it; record the result in PDR 001.
2. The sub-agent marker (a shared section of `internal/mcp/tools.go`, around line 449, the
   Codex marker): mark agy and OpenCode sub-agent callers, and any other family that the check
   finds. For OpenCode, the plugin's child `sessionID` (plugin source in the shared
   `internal/setup/setup.go`).
3. `internal/core/succession.go`: a caller marked as a sub-agent is refused with `subagent`, as
   today. The guard of PDR 001, Decision 4 for `same_host` stays; this chunk changes only which
   callers are marked.
4. Records: PDR 001. CHANGELOG.

## Tests

As in the definition of done, Addresses are not stolen: a refusal and a positive control for
each family that can start a sub-agent.
