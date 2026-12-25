# Architecture

`kiro-orchestrator` is the queue/dispatch/verify loop around kiro-mcp:
1. `plan` reads queue.json, checks the authorization window, builds prompts.
2. `dispatch` calls kiro_run (async; returns job_id immediately).
3. `poll` calls kiro_result with wait_seconds=30 until terminal.
4. `verify` checks repo readiness (README, docs/, site/index.html,
   .github/workflows/{ci,pages}.yml, LICENSE) locally when a checkout is given.
5. `ledger` appends one JSON line per transition to `state.jsonl`.

It is intentionally thin so an operator can run it from tmux or a timer.
