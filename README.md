# kiro-orchestrator

![banner](assets/banner.png)


**Queue specs, dispatch to Kiro, verify the repos come out ready.**

[![Go](https://img.shields.io/badge/Go-1.23+-00ADD8?logo=go)](https://go.dev/)
[![CI](https://github.com/shaoyanji/kiro-orchestrator/actions/workflows/ci.yml/badge.svg)](https://github.com/shaoyanji/kiro-orchestrator/actions/workflows/ci.yml)
[![Pages](https://github.com/shaoyanji/kiro-orchestrator/actions/workflows/pages.yml/badge.svg)](https://github.com/shaoyanji/kiro-orchestrator/actions/workflows/pages.yml)
[![demo](https://img.shields.io/badge/demo-GitHub%20Pages-58a6ff)](https://shaoyanji.github.io/kiro-orchestrator/)
[![spec](https://img.shields.io/badge/spec-SPEC.md-blue)](SPEC.md)

Spec queue that dispatches autonomous builds to kiro-mcp and verifies repo readiness

## Quick start

```bash
go build -o kiro-orchestrator .
export KIRO_MCP_TOKEN=...            # bearer token for your kiro-mcp gateway
./kiro-orchestrator run --queue queue.json --url https://your-gateway.example --dry-run
./kiro-orchestrator run --queue queue.json --url https://your-gateway.example \
    --local-root ~/checkouts --html report.html
./kiro-orchestrator verify --repo owner/name --local ~/checkouts/name
./kiro-orchestrator status --state state.jsonl
./kiro-orchestrator explain
go vet ./... && go test ./... -count=1
```

Queue file:

```json
{"projects":[{"repo":"owner/name","spec_file":"SPEC.md",
  "prompt":"Read SPEC.md and implement it. Commit and push to main.",
  "checks":["readme","docs","site","ci","pages","license"],
  "timeout_seconds":1800}]}
```

`run` flags: `--queue`, `--url` (default `https://mcp-kiro.bountystash.com`),
`--token-env` (default `KIRO_MCP_TOKEN`), `--state` (default `state.jsonl`),
`--dry-run`, `--until` (default `2027-01-31`), `--verify-only`, `--json`,
`--html PATH`, `--local-root DIR` (checkouts live at `DIR/<name>`),
`--check-dir owner/name=DIR` and `--spec owner/name=TEXT` (both repeatable).

Behavior:
- Projects run one at a time. Each gets `kiro_run`, then `kiro_result` with
  `wait_seconds=30` until `done`, `failed`, `canceled`, `blocked` or the
  project's `timeout_seconds` (a timeout is recorded as `failed` and the job is
  cancelled).
- After `done`, readiness is checked in the local checkout (`--check-dir`, else
  `--local-root`). With no checkout the readiness is `unchecked` (kan).
- The ledger is append-only JSONL. A repo already `done` in the ledger is
  skipped on the next run. A `failed` repo is retried.
- A real run on a UTC date after `--until` exits 3 without dispatching.
  `--dry-run` and `--verify-only` do not dispatch and are not blocked.
- Exit codes: 0 ok, 1 failure or unverified, 2 usage, 3 window closed.
- Inline specs (`spec` field or `--spec`) and `spec_file` text (read from the
  checkout or a local path) are appended to the prompt, cut at 20000 characters
  with a truncation note.

See [`docs/`](docs/) for endpoints and architecture, [`SPEC.md`](SPEC.md) for the
reviewed build spec, and the [live demo](https://shaoyanji.github.io/kiro-orchestrator/).

## Bagua epistemics

Every record/report this project emits can carry the canonical tag
`[bagua:<trigram>:<bits>:<code>:<meaning>:<act>]` and JSON `bagua` object.
The oracle byte follows nixconfig `flake/bagua.nix`:
`byte = code + evidence_rank*8 + pareto_parity*64 + holds*128`.
See [`docs/TAGS.md`](docs/TAGS.md) or `bagua-grep legend` in the fleet.

| Glyph | Name | Bits | Meaning | Act |
| --- | --- | --- | --- | --- |
| ☰ | qian | 111 | full-triad-oracle | synthesize |
| ☱ | dui | 110 | structural-policy | validate |
| ☲ | li | 101 | evidenced-policy | ground |
| ☳ | zhen | 100 | policy-boundary | act |
| ☴ | xun | 011 | typed-claim | tension |
| ☵ | kan | 010 | ontology-only | uncertainty |
| ☶ | gen | 001 | epistemic-only | halt |
| ☷ | kun | 000 | ungrounded-prose | eof |

Record mapping: queued kan, dispatched zhen, done+verified li, done+unverified
dui, done+unchecked kan, failed xun, blocked/canceled gen. The overall report
tag is the fan-in `gen > xun > kan > dui > zhen > li > qian > kun`.

## License

MIT
