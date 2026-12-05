package app

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestAnalyzeEndToEndWithWorkflowContext(t *testing.T) {
	wfDir := filepath.Join("..", "..", "testdata")
	repros, err := Analyze(Options{
		LogFile:     filepath.Join(wfDir, "pytest.log"),
		WorkflowDir: wfDir,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(repros) != 1 {
		t.Fatalf("expected 1 repro, got %d", len(repros))
	}
	r := repros[0]
	if r.WorkingDir != "backend" {
		t.Fatalf("expected WorkingDir=backend, got %q", r.WorkingDir)
	}
	if r.Env["APP_ENV"] != "test" {
		t.Fatalf("expected APP_ENV=test, got %#v", r.Env)
	}
	if r.Command != "pytest tests/test_auth.py::TestToken::test_refresh" {
		t.Fatalf("unexpected command: %q", r.Command)
	}
}

func TestGetFailedRunLogCleansRedactsAndClampsLines(t *testing.T) {
	origFetch := fetchFailedLogFn
	defer func() { fetchFailedLogFn = origFetch }()

	var lines []string
	for i := 1; i <= 25; i++ {
		lines = append(lines, fmt.Sprintf("test-job\tRun suite\t2026-04-18T10:00:00Z \x1b[31mline %d token ghp_1234567890abcdefghijklmnop\x1b[0m", i))
	}
	fetchFailedLogFn = func(repo string, runID int64) (string, error) {
		if repo != "dev-shiki/gh-repro" || runID != 42 {
			t.Fatalf("unexpected repo=%q runID=%d", repo, runID)
		}
		return strings.Join(lines, "\n"), nil
	}

	if _, err := GetFailedRunLog("dev-shiki/gh-repro", 0, 200); err == nil {
		t.Fatal("expected error when run_id <= 0")
	}

	// Clamp minimum to 10 when maxLines is small positive (e.g. 3)
	steps, err := GetFailedRunLog("dev-shiki/gh-repro", 42, 3)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(steps) != 1 {
		t.Fatalf("expected 1 step, got %d", len(steps))
	}
	if len(steps[0].Lines) != 10 {
		t.Fatalf("expected clamped 10 lines, got %d", len(steps[0].Lines))
	}
	if !strings.HasPrefix(steps[0].Lines[0], "line 16 ") {
		t.Fatalf("expected tail starting at line 16, got %q", steps[0].Lines[0])
	}
	if strings.Contains(steps[0].Lines[0], "ghp_") || !strings.Contains(steps[0].Lines[0], "[REDACTED]") {
		t.Fatalf("expected secret redaction, got %q", steps[0].Lines[0])
	}
}
