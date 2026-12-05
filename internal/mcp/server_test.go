package mcp

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestMCPProtocolNegotiationAndMetadata(t *testing.T) {
	// Default protocolVersion when omitted or unknown
	resp, send := HandleRequest([]byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2099-01-01"}}`), nil)
	if !send {
		t.Fatal("expected response for initialize")
	}
	var parsed map[string]any
	if err := json.Unmarshal(resp, &parsed); err != nil {
		t.Fatal(err)
	}
	res := parsed["result"].(map[string]any)
	if res["protocolVersion"] != "2025-06-18" {
		t.Fatalf("expected default protocolVersion 2025-06-18, got %v", res["protocolVersion"])
	}
	info := res["serverInfo"].(map[string]any)
	if info["name"] != "gh-repro" || info["title"] != "gh-repro CI Failure Reproducer" || info["version"] != "0.2.0" {
		t.Fatalf("unexpected serverInfo: %#v", info)
	}
	if res["instructions"] == nil || res["instructions"] == "" {
		t.Fatalf("expected non-empty instructions in InitializeResult, got %#v", res["instructions"])
	}

	// Echo supported protocol versions (including UTF-8 BOM prefix on first line)
	for i, ver := range []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"} {
		raw, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      2,
			"method":  "initialize",
			"params":  map[string]any{"protocolVersion": ver},
		})
		if i == 0 {
			raw = append([]byte("\xef\xbb\xbf"), raw...)
		}
		r, ok := HandleRequest(raw, nil)
		if !ok {
			t.Fatalf("expected response for version %s", ver)
		}
		var p map[string]any
		_ = json.Unmarshal(r, &p)
		gotVer := p["result"].(map[string]any)["protocolVersion"]
		if gotVer != ver {
			t.Fatalf("version negotiation for %s got %v", ver, gotVer)
		}
	}
}

func TestMCPPingAndErrorCodes(t *testing.T) {
	// ping -> empty object result
	pingResp, send := HandleRequest([]byte(`{"jsonrpc":"2.0","id":10,"method":"ping"}`), nil)
	if !send {
		t.Fatal("expected response for ping")
	}
	var pingParsed map[string]any
	if err := json.Unmarshal(pingResp, &pingParsed); err != nil {
		t.Fatal(err)
	}
	if len(pingParsed["result"].(map[string]any)) != 0 {
		t.Fatalf("expected empty result object for ping, got %#v", pingParsed["result"])
	}

	// Malformed JSON -> -32700 Parse error with id: nil
	badResp, send := HandleRequest([]byte(`{not-valid-json`), nil)
	if !send {
		t.Fatal("expected parse error response for malformed JSON")
	}
	var badParsed map[string]any
	if err := json.Unmarshal(badResp, &badParsed); err != nil {
		t.Fatal(err)
	}
	if badParsed["id"] != nil {
		t.Fatalf("expected nil id on parse error, got %#v", badParsed["id"])
	}
	errObj := badParsed["error"].(map[string]any)
	if int(errObj["code"].(float64)) != -32700 {
		t.Fatalf("expected -32700, got %v", errObj["code"])
	}

	// Unknown method -> -32601
	unkMethodResp, send := HandleRequest([]byte(`{"jsonrpc":"2.0","id":11,"method":"resources/list"}`), nil)
	if !send {
		t.Fatal("expected response for unknown method")
	}
	var unkMethodParsed map[string]any
	_ = json.Unmarshal(unkMethodResp, &unkMethodParsed)
	if int(unkMethodParsed["error"].(map[string]any)["code"].(float64)) != -32601 {
		t.Fatalf("expected -32601, got %#v", unkMethodParsed["error"])
	}

	// Unknown tool -> -32602
	unkToolResp, send := HandleRequest([]byte(`{"jsonrpc":"2.0","id":12,"method":"tools/call","params":{"name":"delete_everything"}}`), nil)
	if !send {
		t.Fatal("expected response for unknown tool")
	}
	var unkToolParsed map[string]any
	_ = json.Unmarshal(unkToolResp, &unkToolParsed)
	if int(unkToolParsed["error"].(map[string]any)["code"].(float64)) != -32602 {
		t.Fatalf("expected -32602, got %#v", unkToolParsed["error"])
	}

	// Tool execution error -> result with isError: true (NOT JSON-RPC error)
	execErrResp, send := HandleRequest(
		[]byte(`{"jsonrpc":"2.0","id":13,"method":"tools/call","params":{"name":"list_failed_runs","arguments":{}}}`),
		func(name string, args map[string]any) (any, error) {
			return nil, errors.New("gh auth login required")
		},
	)
	if !send {
		t.Fatal("expected response for tool execution error")
	}
	var execErrParsed map[string]any
	_ = json.Unmarshal(execErrResp, &execErrParsed)
	if execErrParsed["error"] != nil {
		t.Fatalf("expected JSON-RPC result with isError:true, got JSON-RPC error: %#v", execErrParsed["error"])
	}
	toolRes := execErrParsed["result"].(map[string]any)
	if toolRes["isError"] != true {
		t.Fatalf("expected isError=true, got %#v", toolRes)
	}
	content := toolRes["content"].([]any)
	if len(content) != 1 || content[0].(map[string]any)["text"] != "gh auth login required" {
		t.Fatalf("unexpected error content: %#v", content)
	}
}

func TestMCPToolsListSchemasAndAnnotations(t *testing.T) {
	listResp, send := HandleRequest([]byte(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`), nil)
	if !send || !json.Valid(listResp) {
		t.Fatal("expected valid tools/list response")
	}
	var parsed map[string]any
	if err := json.Unmarshal(listResp, &parsed); err != nil {
		t.Fatal(err)
	}
	rawTools := parsed["result"].(map[string]any)["tools"].([]any)
	if len(rawTools) != 3 {
		t.Fatalf("expected 3 tools, got %d", len(rawTools))
	}

	wantNames := []string{"reproduce_ci_failure", "list_failed_runs", "get_failed_run_log"}
	for i, rt := range rawTools {
		tool := rt.(map[string]any)
		if tool["name"] != wantNames[i] {
			t.Fatalf("tool[%d] name = %v, want %s", i, tool["name"], wantNames[i])
		}
		title, _ := tool["title"].(string)
		if title == "" {
			t.Fatalf("tool %s missing title", wantNames[i])
		}
		desc, _ := tool["description"].(string)
		if desc == "" {
			t.Fatalf("tool %s missing description", wantNames[i])
		}
		ann, ok := tool["annotations"].(map[string]any)
		if !ok {
			t.Fatalf("tool %s missing annotations", wantNames[i])
		}
		if ann["title"] != title || ann["readOnlyHint"] != true || ann["destructiveHint"] != false || ann["idempotentHint"] != true || ann["openWorldHint"] != true {
			t.Fatalf("tool %s unexpected annotations: %#v", wantNames[i], ann)
		}
		schema := tool["inputSchema"].(map[string]any)
		if schema["type"] != "object" || schema["additionalProperties"] != false {
			t.Fatalf("tool %s schema must have type=object and additionalProperties=false: %#v", wantNames[i], schema)
		}
		props := schema["properties"].(map[string]any)
		for propName, pv := range props {
			pm := pv.(map[string]any)
			if d, _ := pm["description"].(string); d == "" {
				t.Fatalf("tool %s property %s missing description", wantNames[i], propName)
			}
		}
	}

	// Verify all 3 tools dispatch cleanly through HandleRequest
	for _, toolName := range wantNames {
		reqBytes, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      99,
			"method":  "tools/call",
			"params":  map[string]any{"name": toolName, "arguments": map[string]any{"run_id": 123}},
		})
		var called string
		callResp, send := HandleRequest(reqBytes, func(name string, args map[string]any) (any, error) {
			called = name
			return map[string]any{"ok": true}, nil
		})
		if !send || !json.Valid(callResp) || called != toolName {
			t.Fatalf("dispatch failed for %s (called=%q)", toolName, called)
		}
	}
}
