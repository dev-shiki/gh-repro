package extract

import (
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/dev-shiki/gh-repro/internal/logclean"
	"github.com/dev-shiki/gh-repro/internal/workflow"
)

// Repro describes a deterministic local reproduction command for a failed CI step.
type Repro struct {
	Runner     string            `json:"runner"`
	Job        string            `json:"job"`
	Step       string            `json:"step"`
	Bin        string            `json:"bin"`
	Args       []string          `json:"args"`
	Command    string            `json:"command"`
	Tests      []string          `json:"tests,omitempty"`
	WorkingDir string            `json:"working_dir,omitempty"`
	Env        map[string]string `json:"env,omitempty"`
	ErrorTail  []string          `json:"error_tail,omitempty"`
}

var (
	pytestFailRE     = regexp.MustCompile(`^FAILED\s+([^\s]+)`)
	goFailTestRE     = regexp.MustCompile(`^---\s+FAIL:\s+([A-Za-z0-9_/.]+)`)
	goFailPkgRE      = regexp.MustCompile(`^FAIL\s+([^\s]+)\s+`)
	vitestFailRE     = regexp.MustCompile(`^FAIL\s+([^\s>]+)\s*>\s*(.+)$`)
	jestHeaderRE     = regexp.MustCompile(`^FAIL\s+([^\s>()]+)(?:\s+\([^)]+\))?$`)
	jestBulletRE     = regexp.MustCompile(`^●\s+(.+)$`)
	bunFileHeaderRE  = regexp.MustCompile(`^([^\s:]+\.(?:test|spec)\.[cm]?[jt]sx?):$`)
	bunFailWordRE    = regexp.MustCompile(`^\(fail\)\s+(.+?)(?:\s+\[[\d.]+(?:m?s|µs|us)\])?$`)
	bunFailCrossRE   = regexp.MustCompile(`^(?:✗|✕)\s+(.+?)(?:\s+\[[\d.]+(?:m?s|µs|us)\])?$`)
	cargoFailRE      = regexp.MustCompile(`^test\s+([^\s]+)\s+\.\.\.\s+FAILED$`)
	golangciLintRE   = regexp.MustCompile(`^(?:##\[error\]|Error:\s+)?([^\s:]+\.go):\d+(?::\d+)?:\s+.+\([a-zA-Z0-9_-]+\)$`)
	ruffArrowRE      = regexp.MustCompile(`^-->\s+([^\s:]+\.py):\d+:\d+$`)
	ruffConciseRE    = regexp.MustCompile(`^(?:##\[error\])?([^\s:]+\.py):\d+:\d+:\s+[A-Z]{1,6}\d+\b`)
	mypyLineRE       = regexp.MustCompile(`^(?:##\[error\])?([^\s:]+\.py):\d+(?::\d+)?:\s+error:\s+.+$`)
	mypyCodeSuffixRE = regexp.MustCompile(`\[[a-z0-9-]+\]$`)
)

// BuildRepro inspects cleaned step logs and workflow context to emit a minimal
// local test command (without shell interpolation on untrusted test names).
func BuildRepro(step logclean.StepLog, ctx workflow.StepContext, goModule string) Repro {
	tail := tailLines(step.Lines, 20)
	base := Repro{
		Job:        step.Job,
		Step:       step.Step,
		WorkingDir: ctx.WorkingDir,
		Env:        ctx.Env,
		ErrorTail:  tail,
	}
	lowerRun := strings.ToLower(ctx.Run)

	if tests := matchAll(step.Lines, pytestFailRE); len(tests) > 0 {
		base.Runner = "pytest"
		base.Bin = "pytest"
		base.Args = tests
		base.Tests = tests
		base.Command = formatCommand(base.Bin, base.Args)
		return base
	}

	if tests := matchAll(step.Lines, goFailTestRE); len(tests) > 0 {
		pkg := "./..."
		if pkgs := matchAll(step.Lines, goFailPkgRE); len(pkgs) > 0 {
			pkg = toLocalGoPkg(pkgs[0], goModule)
		}
		escaped := make([]string, 0, len(tests))
		for _, t := range tests {
			escaped = append(escaped, regexp.QuoteMeta(t))
		}
		pattern := "^(" + strings.Join(escaped, "|") + ")$"
		base.Runner = "go"
		base.Bin = "go"
		base.Args = []string{"test", "-v", "-run", pattern, pkg}
		base.Tests = tests
		base.Command = formatCommand(base.Bin, base.Args)
		return base
	}

	if file, title := matchVitest(step.Lines); file != "" {
		runner := "vitest"
		bin := jsRunnerPrefix(lowerRun)
		args := []string{"vitest", "run", file, "-t", title}
		if strings.Contains(lowerRun, "jest") {
			runner = "jest"
			args = []string{"jest", file, "-t", title}
		}
		base.Runner = runner
		base.Bin = bin
		base.Args = args
		base.Tests = []string{file + " > " + title}
		base.Command = formatCommand(base.Bin, base.Args)
		return base
	}

	if file, rawTitle, pattern := matchJestMultiLine(step.Lines); file != "" {
		base.Runner = "jest"
		base.Bin = jsRunnerPrefix(lowerRun)
		base.Args = []string{"jest", file, "-t", pattern}
		base.Tests = []string{file + " > " + rawTitle}
		base.Command = formatCommand(base.Bin, base.Args)
		return base
	}

	if file, rawTitle, pattern := matchBunTest(step.Lines, lowerRun); pattern != "" {
		base.Runner = "bun"
		base.Bin = "bun"
		if file != "" {
			base.Args = []string{"test", file, "-t", pattern}
			base.Tests = []string{file + " > " + rawTitle}
		} else {
			base.Args = []string{"test", "-t", pattern}
			base.Tests = []string{rawTitle}
		}
		base.Command = formatCommand(base.Bin, base.Args)
		return base
	}

	if tests := matchAll(step.Lines, cargoFailRE); len(tests) > 0 {
		base.Runner = "cargo"
		base.Bin = "cargo"
		base.Args = append([]string{"test"}, tests...)
		base.Tests = tests
		base.Command = formatCommand(base.Bin, base.Args)
		return base
	}

	if dirs := matchGolangCILint(step.Lines, lowerRun); len(dirs) > 0 {
		base.Runner = "golangci-lint"
		base.Bin = "golangci-lint"
		base.Args = append([]string{"run"}, dirs...)
		base.Tests = dirs
		base.Command = formatCommand(base.Bin, base.Args)
		return base
	}

	if files := matchRuff(step.Lines); len(files) > 0 {
		base.Runner = "ruff"
		base.Bin = "ruff"
		base.Args = append([]string{"check"}, files...)
		base.Tests = files
		base.Command = formatCommand(base.Bin, base.Args)
		return base
	}

	if files := matchMypy(step.Lines, lowerRun); len(files) > 0 {
		base.Runner = "mypy"
		base.Bin = "mypy"
		base.Args = files
		base.Tests = files
		base.Command = formatCommand(base.Bin, base.Args)
		return base
	}

	base.Runner = "generic"
	if ctx.Run != "" {
		firstLine := strings.SplitN(strings.TrimSpace(ctx.Run), "\n", 2)[0]
		fields := strings.Fields(firstLine)
		if len(fields) > 0 {
			base.Bin = fields[0]
			base.Args = fields[1:]
			base.Command = formatCommand(base.Bin, base.Args)
		}
	}
	return base
}

func jsRunnerPrefix(lowerRun string) string {
	switch {
	case strings.Contains(lowerRun, "pnpm"):
		return "pnpm"
	case strings.Contains(lowerRun, "yarn"):
		return "yarn"
	case strings.Contains(lowerRun, "bunx"):
		return "bunx"
	default:
		return "npx"
	}
}

func matchJestMultiLine(lines []string) (file, rawTitle, pattern string) {
	var currentFile string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if m := jestHeaderRE.FindStringSubmatch(trimmed); len(m) == 2 {
			currentFile = strings.TrimSpace(m[1])
			continue
		}
		if currentFile != "" {
			if m := jestBulletRE.FindStringSubmatch(trimmed); len(m) == 2 {
				t := strings.TrimSpace(m[1])
				if t == "Console" {
					continue
				}
				return currentFile, t, strings.ReplaceAll(t, " › ", " ")
			}
		}
	}
	return "", "", ""
}

func matchBunTest(lines []string, lowerRun string) (file, rawTitle, pattern string) {
	var currentFile string
	inBunRun := strings.Contains(lowerRun, "bun test")
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if m := bunFileHeaderRE.FindStringSubmatch(trimmed); len(m) == 2 {
			currentFile = strings.TrimSpace(m[1])
			continue
		}
		if currentFile == "" && !inBunRun {
			continue
		}
		if m := bunFailWordRE.FindStringSubmatch(trimmed); len(m) == 2 {
			t := strings.TrimSpace(m[1])
			return currentFile, t, strings.ReplaceAll(t, " > ", " ")
		}
		if m := bunFailCrossRE.FindStringSubmatch(trimmed); len(m) == 2 {
			t := strings.TrimSpace(m[1])
			return currentFile, t, strings.ReplaceAll(t, " > ", " ")
		}
	}
	return "", "", ""
}

func matchGolangCILint(lines []string, lowerRun string) []string {
	if !strings.Contains(lowerRun, "golangci-lint") && strings.Contains(lowerRun, "go test") {
		return nil
	}
	seen := make(map[string]struct{})
	var dirs []string
	for _, line := range lines {
		m := golangciLintRE.FindStringSubmatch(strings.TrimSpace(line))
		if len(m) != 2 {
			continue
		}
		slash := strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(m[1]), "\\", "/"), "./")
		pkgDir := "./" + path.Dir(slash)
		if _, ok := seen[pkgDir]; ok {
			continue
		}
		seen[pkgDir] = struct{}{}
		dirs = append(dirs, pkgDir)
	}
	return dirs
}

func matchRuff(lines []string) []string {
	seen := make(map[string]struct{})
	var files []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		var f string
		if m := ruffArrowRE.FindStringSubmatch(trimmed); len(m) == 2 {
			f = strings.TrimSpace(m[1])
		} else if m := ruffConciseRE.FindStringSubmatch(trimmed); len(m) == 2 {
			f = strings.TrimSpace(m[1])
		}
		if f == "" {
			continue
		}
		if _, ok := seen[f]; ok {
			continue
		}
		seen[f] = struct{}{}
		files = append(files, f)
	}
	return files
}

func matchMypy(lines []string, lowerRun string) []string {
	inMypyRun := strings.Contains(lowerRun, "mypy")
	seen := make(map[string]struct{})
	var files []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		m := mypyLineRE.FindStringSubmatch(trimmed)
		if len(m) != 2 {
			continue
		}
		if !inMypyRun && !mypyCodeSuffixRE.MatchString(trimmed) {
			continue
		}
		f := strings.TrimSpace(m[1])
		if _, ok := seen[f]; ok {
			continue
		}
		seen[f] = struct{}{}
		files = append(files, f)
	}
	return files
}

func matchAll(lines []string, re *regexp.Regexp) []string {
	seen := make(map[string]struct{})
	var out []string
	for _, line := range lines {
		m := re.FindStringSubmatch(strings.TrimSpace(line))
		if len(m) < 2 {
			continue
		}
		val := strings.TrimSpace(m[1])
		if _, ok := seen[val]; ok {
			continue
		}
		seen[val] = struct{}{}
		out = append(out, val)
	}
	return out
}

func matchVitest(lines []string) (file, title string) {
	for _, line := range lines {
		m := vitestFailRE.FindStringSubmatch(strings.TrimSpace(line))
		if len(m) == 3 {
			return strings.TrimSpace(m[1]), strings.TrimSpace(m[2])
		}
	}
	return "", ""
}

func toLocalGoPkg(fullPkg, goModule string) string {
	if goModule != "" && strings.HasPrefix(fullPkg, goModule) {
		rel := strings.TrimPrefix(fullPkg, goModule)
		if rel == "" {
			return "."
		}
		return "." + rel
	}
	return fullPkg
}

func tailLines(lines []string, max int) []string {
	if len(lines) <= max {
		return lines
	}
	return lines[len(lines)-max:]
}

func formatCommand(bin string, args []string) string {
	parts := make([]string, 0, 1+len(args))
	parts = append(parts, shellQuote(bin))
	for _, a := range args {
		parts = append(parts, shellQuote(a))
	}
	return strings.Join(parts, " ")
}

func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	safe := true
	for _, r := range s {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || strings.ContainsRune("@%_+=:,./-^()", r)) {
			safe = false
			break
		}
	}
	if safe {
		return s
	}
	return fmt.Sprintf("'%s'", strings.ReplaceAll(s, "'", "'\"'\"'"))
}
