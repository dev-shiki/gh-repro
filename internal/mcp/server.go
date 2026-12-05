package mcp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

// ServerVersion is the semantic version reported by gh-repro.
const ServerVersion = "0.2.0"

const serverInstructions = "Use list_failed_runs to discover failing GitHub Actions run IDs, reproduce_ci_failure to synthesize minimal local reproduction commands and env/cwd context without executing code, and get_failed_run_log to inspect full cleaned failed-step logs."

// ToolHandler executes a named MCP tool with decoded JSON arguments.
type ToolHandler func(name string, args map[string]any) (any, error)

type rpcRequest struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      any            `json:"id"`
	Method  string         `json:"method"`
	Params  map[string]any `json:"params"`
}

func readOnlyAnnotations(title string) map[string]any {
	return map[string]any{
		"title":           title,
		"readOnlyHint":    true,
		"destructiveHint": false,
		"idempotentHint":  true,
		"openWorldHint":   true,
	}
}

var tools = []map[string]any{
	{
		"name":        "reproduce_ci_failure",
		"title":       "Reproduce GitHub Actions CI Failure Locally",
		"description": "Extract a deterministic 1-line local test or lint reproduction command, working directory, workflow env, and redacted 20-line error tail from a failing GitHub Actions run, pull request, or offline log file. Precedence: uses log_file when provided (offline, no GitHub auth needed); otherwise queries GitHub via gh CLI using run_id, pr, or the latest failed run in repo. Use list_failed_runs first to browse recent failures, or get_failed_run_log when you need full step logs beyond the 20-line tail.",
		"annotations": readOnlyAnnotations("Reproduce GitHub Actions CI Failure Locally"),
		"inputSchema": map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"properties": map[string]any{
				"run_id": map[string]any{
					"type":        "integer",
					"description": "Specific GitHub Actions workflow run ID to analyze. Takes precedence over pr when log_file is omitted.",
				},
				"pr": map[string]any{
					"type":        "integer",
					"description": "Pull request number whose failing Actions run should be analyzed when run_id and log_file are omitted.",
				},
				"repo": map[string]any{
					"type":        "string",
					"description": "Target GitHub repository in OWNER/REPO format. Defaults to the current git directory repository.",
				},
				"log_file": map[string]any{
					"type":        "string",
					"description": "Local path to a saved gh run view --log-failed output file for offline analysis without calling gh.",
				},
				"workflow_dir": map[string]any{
					"type":        "string",
					"default":     ".github/workflows",
					"description": "Local directory containing GitHub Actions workflow YAML files used to reconstruct working-directory and env.",
				},
			},
		},
	},
	{
		"name":        "list_failed_runs",
		"title":       "List Recent Failed GitHub Actions Runs",
		"description": "List recent failed GitHub Actions workflow runs (run_id, workflow_name, title, branch, event, created_at, url) for a repository so you can select a run_id for reproduce_ci_failure or get_failed_run_log. Requires authenticated gh CLI access to the target repository.",
		"annotations": readOnlyAnnotations("List Recent Failed GitHub Actions Runs"),
		"inputSchema": map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"properties": map[string]any{
				"repo": map[string]any{
					"type":        "string",
					"description": "Target GitHub repository in OWNER/REPO format. Defaults to the current git directory repository.",
				},
				"branch": map[string]any{
					"type":        "string",
					"description": "Optional git branch name to filter failed workflow runs.",
				},
				"limit": map[string]any{
					"type":        "integer",
					"default":     10,
					"description": "Maximum number of recent failed runs to return (1 to 50, defaults to 10).",
				},
			},
		},
	},
	{
		"name":        "get_failed_run_log",
		"title":       "Get Cleaned Failed GitHub Actions Step Logs",
		"description": "Fetch ANSI-stripped, secret-redacted failed step log lines grouped by job and step for a specific GitHub Actions run_id. Use this when reproduce_ci_failure's 20-line error_tail is not enough to diagnose the root cause. Requires authenticated gh CLI access.",
		"annotations": readOnlyAnnotations("Get Cleaned Failed GitHub Actions Step Logs"),
		"inputSchema": map[string]any{
			"type":                 "object",
			"required":             []string{"run_id"},
			"additionalProperties": false,
			"properties": map[string]any{
				"run_id": map[string]any{
					"type":        "integer",
					"description": "GitHub Actions workflow run ID whose failed step logs should be fetched.",
				},
				"repo": map[string]any{
					"type":        "string",
					"description": "Target GitHub repository in OWNER/REPO format. Defaults to the current git directory repository.",
				},
				"max_lines": map[string]any{
					"type":        "integer",
					"default":     200,
					"description": "Maximum cleaned lines to return per failed step (10 to 1000, defaults to 200).",
				},
			},
		},
	},
}

func negotiateProtocolVersion(params map[string]any) string {
	if params != nil {
		if v, ok := params["protocolVersion"].(string); ok {
			switch v {
			case "2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05":
				return v
			}
		}
	}
	return "2025-06-18"
}

func isKnownTool(name string) bool {
	for _, t := range tools {
		if t["name"] == name {
			return true
		}
	}
	return false
}

// HandleRequest processes a single JSON-RPC 2.0 MCP message.
func HandleRequest(raw []byte, runTool ToolHandler) ([]byte, bool) {
	cleaned := bytes.TrimSpace(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")))
	if len(cleaned) == 0 {
		return nil, false
	}
	var req rpcRequest
	if err := json.Unmarshal(cleaned, &req); err != nil {
		return marshal(rpcErr(nil, -32700, "Parse error")), true
	}

	switch req.Method {
	case "initialize":
		return marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"result": map[string]any{
				"protocolVersion": negotiateProtocolVersion(req.Params),
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo": map[string]any{
					"name":    "gh-repro",
					"title":   "gh-repro CI Failure Reproducer",
					"version": ServerVersion,
				},
				"instructions": serverInstructions,
			},
		}), true
	case "notifications/initialized":
		return nil, false
	case "ping":
		return marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"result":  map[string]any{},
		}), true
	case "tools/list":
		return marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"result":  map[string]any{"tools": tools},
		}), true
	case "tools/call":
		name, _ := req.Params["name"].(string)
		if !isKnownTool(name) {
			return marshal(rpcErr(req.ID, -32602, "Unknown tool: "+name)), true
		}
		if runTool == nil {
			return marshal(toolErrorResult(req.ID, errors.New("tool handler not configured"))), true
		}
		args, _ := req.Params["arguments"].(map[string]any)
		out, err := runTool(name, args)
		if err != nil {
			return marshal(toolErrorResult(req.ID, err)), true
		}
		text, _ := json.MarshalIndent(out, "", "  ")
		return marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"result": map[string]any{
				"content": []map[string]any{{"type": "text", "text": string(text)}},
			},
		}), true
	default:
		if req.ID == nil {
			return nil, false
		}
		return marshal(rpcErr(req.ID, -32601, "Method not found: "+req.Method)), true
	}
}

// ServeStdio runs the line-delimited JSON-RPC MCP loop.
func ServeStdio(in io.Reader, out io.Writer, runTool ToolHandler) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		if resp, ok := HandleRequest(line, runTool); ok {
			if _, err := out.Write(append(resp, '\n')); err != nil {
				return err
			}
		}
	}
	return scanner.Err()
}

func toolErrorResult(id any, err error) map[string]any {
	return map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"result": map[string]any{
			"content": []map[string]any{{"type": "text", "text": err.Error()}},
			"isError": true,
		},
	}
}

func rpcErr(id any, code int, msg string) map[string]any {
	return map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"error":   map[string]any{"code": code, "message": msg},
	}
}

func marshal(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
