# kiro-mcp endpoints used

- `POST /` JSON-RPC: `tools/call kiro_run {prompt,repo,trust_all_tools,
  timeout_seconds}` -> job `{job_id,status,session_id,engine,repo}`.
- `tools/call kiro_result {job_id,wait_seconds,max_bytes}` -> job + `output`.
- `tools/call kiro_cancel {job_id}` is sent when a job times out or the run is interrupted.
- Responses are read from the result itself, `structuredContent`, or JSON text in `content[0]`.
- Gateway side only, not called by the CLI: `kiro_status`, `kiro_list`, `GET /healthz`.
Auth: the CLI sends `Authorization: Bearer <token>` using the env var named by `--token-env`.
