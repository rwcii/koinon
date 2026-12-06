# Chunk 05 — Sub-agents keep off the address

Cites `../decision.md` (acceptance 5) and `../definition-of-done.md` (Addresses are not
stolen). Issues #934, #935.

## Outcome

A sub-agent of any family never takes its parent's participant address.

## Work

1. `internal/mcp/tools.go`: mark agy and OpenCode sub-agent callers as sub-agents, as the Codex
   marker does (line 395). Find each host's signal for a child session; for OpenCode the
   plugin's `sessionID` with a parent session (plugin source in `internal/setup/setup.go`,
   shared).
2. `internal/core/succession.go`: refuse `same_host` succession for a caller that the daemon
   cannot prove is the parent's own session, when another session of that host holds the
   address.
3. Records: PDR 001 (participant succession). CHANGELOG.

## Tests

As in the definition of done, Addresses are not stolen.
