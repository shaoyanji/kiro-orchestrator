package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Job is the gateway's job view.
type Job struct {
	JobID     string `json:"job_id"`
	Status    string `json:"status"`
	SessionID string `json:"session_id"`
	Output    string `json:"output"`
	Error     string `json:"error"`
}

// Gateway is the subset of kiro-mcp the orchestrator uses.
type Gateway interface {
	Run(ctx context.Context, repo, prompt string, timeoutSeconds int) (Job, error)
	Result(ctx context.Context, jobID string, waitSeconds, maxBytes int) (Job, error)
	Cancel(ctx context.Context, jobID string) error
}

type rpcRequest struct {
	JSONRPC string  `json:"jsonrpc"`
	ID      int     `json:"id"`
	Method  string  `json:"method"`
	Params  rpcCall `json:"params"`
}

type rpcCall struct {
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments"`
}

// RunArgs builds the kiro_run arguments.
func RunArgs(repo, prompt string, timeoutSeconds int) map[string]any {
	return map[string]any{
		"repo": repo, "prompt": prompt,
		"trust_all_tools": true, "timeout_seconds": timeoutSeconds,
	}
}

// ResultArgs builds the kiro_result arguments.
func ResultArgs(jobID string, waitSeconds, maxBytes int) map[string]any {
	return map[string]any{"job_id": jobID, "wait_seconds": waitSeconds, "max_bytes": maxBytes}
}

// ToolCall builds the JSON-RPC request for a tool call.
func ToolCall(id int, name string, args map[string]any) rpcRequest {
	return rpcRequest{JSONRPC: "2.0", ID: id, Method: "tools/call", Params: rpcCall{Name: name, Arguments: args}}
}

// HTTPGateway talks JSON-RPC to a kiro-mcp URL.
type HTTPGateway struct {
	URL    string
	Token  string
	Client *http.Client
	nextID int
}

func (g *HTTPGateway) call(ctx context.Context, name string, args map[string]any) (Job, error) {
	g.nextID++
	body, _ := json.Marshal(ToolCall(g.nextID, name, args))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.URL, bytes.NewReader(body))
	if err != nil {
		return Job{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if g.Token != "" {
		req.Header.Set("Authorization", "Bearer "+g.Token)
	}
	c := g.Client
	if c == nil {
		c = &http.Client{Timeout: 120 * time.Second}
	}
	resp, err := c.Do(req)
	if err != nil {
		return Job{}, fmt.Errorf("%s: %w", name, redact(err, g.Token))
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return Job{}, err
	}
	if resp.StatusCode/100 != 2 {
		return Job{}, fmt.Errorf("%s: http %d: %s", name, resp.StatusCode, snippet(string(data)))
	}
	return ParseToolResponse(data)
}

func redact(err error, token string) error {
	if token == "" {
		return err
	}
	return fmt.Errorf("%s", strings.ReplaceAll(err.Error(), token, "***"))
}

func snippet(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 200 {
		s = s[:200] + "..."
	}
	return s
}

// ParseToolResponse decodes a JSON-RPC tools/call response. The job may be
// the result itself, result.structuredContent, or JSON text in content[0].
func ParseToolResponse(data []byte) (Job, error) {
	var env struct {
		Error  *struct{ Message string } `json:"error"`
		Result json.RawMessage           `json:"result"`
	}
	if err := json.Unmarshal(data, &env); err != nil {
		return Job{}, fmt.Errorf("bad response: %w", err)
	}
	if env.Error != nil {
		return Job{}, fmt.Errorf("rpc error: %s", env.Error.Message)
	}
	if len(env.Result) == 0 {
		return Job{}, fmt.Errorf("empty result")
	}
	var res struct {
		IsError           bool            `json:"isError"`
		StructuredContent json.RawMessage `json:"structuredContent"`
		Content           []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	_ = json.Unmarshal(env.Result, &res)
	if res.IsError {
		msg := ""
		if len(res.Content) > 0 {
			msg = res.Content[0].Text
		}
		return Job{}, fmt.Errorf("tool error: %s", snippet(msg))
	}
	var j Job
	switch {
	case len(res.StructuredContent) > 0 && string(res.StructuredContent) != "null":
		if err := json.Unmarshal(res.StructuredContent, &j); err != nil {
			return Job{}, err
		}
	case len(res.Content) > 0:
		if err := json.Unmarshal([]byte(res.Content[0].Text), &j); err != nil {
			return Job{}, fmt.Errorf("content is not job JSON: %w", err)
		}
	default:
		if err := json.Unmarshal(env.Result, &j); err != nil {
			return Job{}, err
		}
	}
	j.Status = strings.ToLower(j.Status)
	if j.Status == "cancelled" {
		j.Status = StCanceled
	}
	return j, nil
}

func (g *HTTPGateway) Run(ctx context.Context, repo, prompt string, timeout int) (Job, error) {
	return g.call(ctx, "kiro_run", RunArgs(repo, prompt, timeout))
}

func (g *HTTPGateway) Result(ctx context.Context, id string, wait, max int) (Job, error) {
	return g.call(ctx, "kiro_result", ResultArgs(id, wait, max))
}

func (g *HTTPGateway) Cancel(ctx context.Context, id string) error {
	_, err := g.call(ctx, "kiro_cancel", map[string]any{"job_id": id})
	return err
}
