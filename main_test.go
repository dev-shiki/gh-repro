package main

import (
	"path/filepath"
	"testing"

	"github.com/dev-shiki/gh-repro/internal/extract"
)

func TestDispatchMCPToolReproduceOffline(t *testing.T) {
	out, err := dispatchMCPTool("reproduce_ci_failure", map[string]any{
		"log_file":     filepath.Join("testdata", "pytest.log"),
		"workflow_dir": "testdata",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	repros, ok := out.([]extract.Repro)
	if !ok || len(repros) != 1 {
		t.Fatalf("unexpected output: %#v", out)
	}
	if repros[0].Command != "pytest tests/test_auth.py::TestToken::test_refresh" {
		t.Fatalf("unexpected command: %q", repros[0].Command)
	}

	if _, err := dispatchMCPTool("get_failed_run_log", map[string]any{}); err == nil {
		t.Fatal("expected error when run_id is missing in get_failed_run_log")
	}
}
