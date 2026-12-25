# kiro-mcp endpoints used

- `POST /` JSON-RPC: `tools/call kiro_run {prompt,repo,trust_all_tools,
  timeout_seconds,wait_seconds}` -> job `{job_id,status,session_id,engine,repo}`.
- `tools/call kiro_result {job_id,wait_seconds,max_bytes}` -> job + `output`.
- `tools/call kiro_status {job_id}` / `kiro_list` / `kiro_cancel`.
- `GET /healthz` preflight (service kiro-mcp, status ok).
Auth: `Authorization: Bearer $KIRO_MCP_TOKEN` (also X-Kiro-Token / ?token=).
