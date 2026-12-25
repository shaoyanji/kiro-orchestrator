# Architecture

`kiro-orchestrator` is the queue/dispatch/verify loop around kiro-mcp:
1. `plan` reads queue.json, builds prompts (with bounded spec text) and, for real runs, checks the authorization window.
2. `dispatch` calls kiro_run (async; returns job_id immediately).
3. `poll` calls kiro_result with wait_seconds=30 until terminal.
4. `verify` checks repo readiness (README, docs/, site/index.html,
   .github/workflows/{ci,pages}.yml, LICENSE) locally when a checkout is given.
5. `ledger` appends one JSON line per transition to `state.jsonl`.

It is intentionally thin so an operator can run it from tmux or a timer.

Code layout (single `main` package, standard library only):
`queue.go` (queue, prompt, window), `client.go` (JSON-RPC gateway),
`orchestrator.go` (sequential dispatch/poll loop), `verify.go` (readiness
checks), `ledger.go` (JSONL), `bagua.go` (trigrams, fan-in, guards),
`report.go` (text/JSON/HTML), `main.go` (CLI).

A timeout, a poll that fails three times in a row, or a dispatch error is
recorded as `failed`. Ctrl-C cancels the running job and records `canceled`.
Guard rules from the spec are implemented in `CheckGuard` (bagua.go); the run
loop does not call it.
