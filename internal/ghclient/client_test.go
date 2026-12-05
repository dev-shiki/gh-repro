package ghclient

import (
	"reflect"
	"testing"
)

func TestListFailedRunsBuildsCommandAndParsesJSON(t *testing.T) {
	origExec := execGH
	defer func() { execGH = origExec }()

	var gotArgs []string
	execGH = func(args ...string) ([]byte, error) {
		gotArgs = append([]string(nil), args...)
		return []byte(`[
			{
				"databaseId": 987654321,
				"workflowName": "CI",
				"displayTitle": "fix: handle nil token",
				"headBranch": "feat/auth",
				"event": "pull_request",
				"createdAt": "2026-04-18T10:00:00Z",
				"url": "https://github.com/dev-shiki/gh-repro/actions/runs/987654321"
			}
		]`), nil
	}

	runs, err := ListFailedRuns("dev-shiki/gh-repro", "feat/auth", 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	wantArgs := []string{
		"run", "list",
		"--status", "failure",
		"--json", "databaseId,workflowName,displayTitle,headBranch,event,createdAt,url",
		"-L", "10",
		"--repo", "dev-shiki/gh-repro",
		"--branch", "feat/auth",
	}
	if !reflect.DeepEqual(gotArgs, wantArgs) {
		t.Fatalf("got args %#v, want %#v", gotArgs, wantArgs)
	}

	if len(runs) != 1 {
		t.Fatalf("expected 1 run, got %d", len(runs))
	}
	wantRun := FailedRunSummary{
		RunID:        987654321,
		WorkflowName: "CI",
		Title:        "fix: handle nil token",
		Branch:       "feat/auth",
		Event:        "pull_request",
		CreatedAt:    "2026-04-18T10:00:00Z",
		URL:          "https://github.com/dev-shiki/gh-repro/actions/runs/987654321",
	}
	if !reflect.DeepEqual(runs[0], wantRun) {
		t.Fatalf("got %+v, want %+v", runs[0], wantRun)
	}
}

func TestListFailedRunsClampsMaxLimit(t *testing.T) {
	origExec := execGH
	defer func() { execGH = origExec }()

	var gotArgs []string
	execGH = func(args ...string) ([]byte, error) {
		gotArgs = append([]string(nil), args...)
		return []byte(`[]`), nil
	}

	_, err := ListFailedRuns("", "", 999)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	wantArgs := []string{
		"run", "list",
		"--status", "failure",
		"--json", "databaseId,workflowName,displayTitle,headBranch,event,createdAt,url",
		"-L", "50",
	}
	if !reflect.DeepEqual(gotArgs, wantArgs) {
		t.Fatalf("got args %#v, want %#v", gotArgs, wantArgs)
	}
}
