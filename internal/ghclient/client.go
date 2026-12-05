package ghclient

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

var (
	runURLRE = regexp.MustCompile(`/actions/runs/(\d+)`)
	execGH   = runGH
)

// FailedRunSummary describes a failed GitHub Actions workflow run returned by list_failed_runs.
type FailedRunSummary struct {
	RunID        int64  `json:"run_id"`
	WorkflowName string `json:"workflow_name"`
	Title        string `json:"title"`
	Branch       string `json:"branch"`
	Event        string `json:"event"`
	CreatedAt    string `json:"created_at"`
	URL          string `json:"url"`
}

// ListFailedRuns lists recent failed GitHub Actions workflow runs for a repository.
func ListFailedRuns(repo string, branch string, limit int) ([]FailedRunSummary, error) {
	switch {
	case limit == 0:
		limit = 10
	case limit < 1:
		limit = 1
	case limit > 50:
		limit = 50
	}

	args := []string{
		"run", "list",
		"--status", "failure",
		"--json", "databaseId,workflowName,displayTitle,headBranch,event,createdAt,url",
		"-L", strconv.Itoa(limit),
	}
	if repo != "" {
		args = append(args, "--repo", repo)
	}
	if branch != "" {
		args = append(args, "--branch", branch)
	}

	out, err := execGH(args...)
	if err != nil {
		return nil, err
	}

	var raw []struct {
		DatabaseID   int64  `json:"databaseId"`
		WorkflowName string `json:"workflowName"`
		DisplayTitle string `json:"displayTitle"`
		HeadBranch   string `json:"headBranch"`
		Event        string `json:"event"`
		CreatedAt    string `json:"createdAt"`
		URL          string `json:"url"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, err
	}

	runs := make([]FailedRunSummary, 0, len(raw))
	for _, r := range raw {
		runs = append(runs, FailedRunSummary{
			RunID:        r.DatabaseID,
			WorkflowName: r.WorkflowName,
			Title:        r.DisplayTitle,
			Branch:       r.HeadBranch,
			Event:        r.Event,
			CreatedAt:    r.CreatedAt,
			URL:          r.URL,
		})
	}
	return runs, nil
}

// ResolveFailingRunID finds the latest failed workflow run ID from a PR or current HEAD commit.
func ResolveFailingRunID(repo string, pr int) (int64, error) {
	if pr > 0 {
		args := []string{"pr", "checks", strconv.Itoa(pr), "--json", "name,state,link"}
		if repo != "" {
			args = append(args, "-R", repo)
		}
		out, err := execGH(args...)
		if err != nil {
			return 0, err
		}
		var checks []struct {
			State string `json:"state"`
			Link  string `json:"link"`
		}
		if err := json.Unmarshal(out, &checks); err != nil {
			return 0, err
		}
		for _, c := range checks {
			if strings.EqualFold(c.State, "FAILURE") || strings.EqualFold(c.State, "ERROR") {
				if m := runURLRE.FindStringSubmatch(c.Link); len(m) == 2 {
					return strconv.ParseInt(m[1], 10, 64)
				}
			}
		}
		return 0, fmt.Errorf("no failing GitHub Actions run found on PR #%d", pr)
	}

	args := []string{"run", "list", "--status", "failure", "--limit", "1", "--json", "databaseId"}
	if repo != "" {
		args = append(args, "-R", repo)
	}
	out, err := execGH(args...)
	if err != nil {
		return 0, err
	}
	var runs []struct {
		DatabaseID int64 `json:"databaseId"`
	}
	if err := json.Unmarshal(out, &runs); err != nil {
		return 0, err
	}
	if len(runs) == 0 {
		return 0, fmt.Errorf("no recent failed workflow runs found")
	}
	return runs[0].DatabaseID, nil
}

// FetchFailedLog retrieves `gh run view <runID> --log-failed`.
func FetchFailedLog(repo string, runID int64) (string, error) {
	args := []string{"run", "view", strconv.FormatInt(runID, 10), "--log-failed"}
	if repo != "" {
		args = append(args, "-R", repo)
	}
	out, err := execGH(args...)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func runGH(args ...string) ([]byte, error) {
	cmd := exec.Command("gh", args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("gh %s failed: %w\n%s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return out, nil
}
