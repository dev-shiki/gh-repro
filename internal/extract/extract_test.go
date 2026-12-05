package extract

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/dev-shiki/gh-repro/internal/logclean"
	"github.com/dev-shiki/gh-repro/internal/workflow"
)

func mustReadSteps(t *testing.T, fixture string) logclean.StepLog {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", fixture))
	if err != nil {
		t.Fatal(err)
	}
	steps := logclean.ParseFailedLog(string(b))
	if len(steps) == 0 {
		t.Fatalf("no steps parsed from %s", fixture)
	}
	return steps[0]
}

func TestBuildReproAcrossRunners(t *testing.T) {
	tests := []struct {
		name     string
		fixture  string
		modPath  string
		stepCtx  workflow.StepContext
		wantBin  string
		wantArgs []string
	}{
		{
			name:     "pytest",
			fixture:  "pytest.log",
			stepCtx:  workflow.StepContext{WorkingDir: "backend", Run: "pytest -q"},
			wantBin:  "pytest",
			wantArgs: []string{"tests/test_auth.py::TestToken::test_refresh"},
		},
		{
			name:     "go test",
			fixture:  "go.log",
			modPath:  "github.com/datazip-inc/olake",
			stepCtx:  workflow.StepContext{Run: "go test ./..."},
			wantBin:  "go",
			wantArgs: []string{"test", "-v", "-run", "^(TestMissingConfigFlagPreRun)$", "./protocol"},
		},
		{
			name:     "vitest",
			fixture:  "vitest.log",
			stepCtx:  workflow.StepContext{WorkingDir: "web", Run: "npx vitest run"},
			wantBin:  "npx",
			wantArgs: []string{"vitest", "run", "src/auth/session.test.ts", "-t", "SessionStore > refreshes expired cookie"},
		},
		{
			name:     "cargo",
			fixture:  "cargo.log",
			stepCtx:  workflow.StepContext{Run: "cargo test --all-targets"},
			wantBin:  "cargo",
			wantArgs: []string{"test", "parser::tests::rejects_malformed_header"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			step := mustReadSteps(t, tc.fixture)
			got := BuildRepro(step, tc.stepCtx, tc.modPath)
			if got.Bin != tc.wantBin || !reflect.DeepEqual(got.Args, tc.wantArgs) {
				t.Fatalf("got (%s, %#v), want (%s, %#v)", got.Bin, got.Args, tc.wantBin, tc.wantArgs)
			}
			if got.Command == "" {
				t.Fatal("expected non-empty formatted Command")
			}
		})
	}
}

func TestBuildReproQuotesMaliciousTestNameSafely(t *testing.T) {
	step := logclean.StepLog{
		Job:  "test-web",
		Step: "Vitest",
		Lines: []string{
			"FAIL src/evil.test.ts > breaks $(whoami); rm -rf /",
		},
	}
	got := BuildRepro(step, workflow.StepContext{Run: "npx vitest run"}, "")
	if got.Bin != "npx" {
		t.Fatalf("expected npx, got %s", got.Bin)
	}
	if !strings.Contains(got.Command, "'breaks $(whoami); rm -rf /'") {
		t.Fatalf("expected single-quoted test name in Command, got %q", got.Command)
	}
}

func TestBuildReproNewExtractorsAndRunners(t *testing.T) {
	tests := []struct {
		name       string
		lines      []string
		stepCtx    workflow.StepContext
		wantRunner string
		wantBin    string
		wantArgs   []string
		wantCmd    string
	}{
		{
			name: "jest multi-line with pnpm prefix and timing suffix",
			lines: []string{
				"PASS src/utils/math.test.ts",
				"FAIL src/auth/session.test.ts (2.34 s)",
				"  ● Console",
				"    console.error src/auth/session.ts:12",
				"  ● SessionStore › Token refresh › rejects expired cookie",
				"    expect(received).toBe(expected)",
			},
			stepCtx:    workflow.StepContext{Run: "pnpm test"},
			wantRunner: "jest",
			wantBin:    "pnpm",
			wantArgs:   []string{"jest", "src/auth/session.test.ts", "-t", "SessionStore Token refresh rejects expired cookie"},
			wantCmd:    "pnpm jest src/auth/session.test.ts -t 'SessionStore Token refresh rejects expired cookie'",
		},
		{
			name: "jest multi-line default npx and yarn/bunx prefixes",
			lines: []string{
				"FAIL packages/api/user.spec.tsx",
				"● UserAPI › returns 401 on missing header",
			},
			stepCtx:    workflow.StepContext{Run: "yarn jest --ci"},
			wantRunner: "jest",
			wantBin:    "yarn",
			wantArgs:   []string{"jest", "packages/api/user.spec.tsx", "-t", "UserAPI returns 401 on missing header"},
			wantCmd:    "yarn jest packages/api/user.spec.tsx -t 'UserAPI returns 401 on missing header'",
		},
		{
			name: "vitest with bunx prefix",
			lines: []string{
				"FAIL src/ui/button.test.tsx > Button > renders disabled state",
			},
			stepCtx:    workflow.StepContext{Run: "bunx vitest run"},
			wantRunner: "vitest",
			wantBin:    "bunx",
			wantArgs:   []string{"vitest", "run", "src/ui/button.test.tsx", "-t", "Button > renders disabled state"},
			wantCmd:    "bunx vitest run src/ui/button.test.tsx -t 'Button > renders disabled state'",
		},
		{
			name: "bun test with file header and (fail) line",
			lines: []string{
				"bun test v1.2.4 (fd9a5ea6)",
				"src/auth/token.test.ts:",
				"(pass) Auth > accepts valid token [0.42ms]",
				"(fail) Auth > rejects expired token [1.23ms]",
			},
			stepCtx:    workflow.StepContext{Run: "bun test"},
			wantRunner: "bun",
			wantBin:    "bun",
			wantArgs:   []string{"test", "src/auth/token.test.ts", "-t", "Auth rejects expired token"},
			wantCmd:    "bun test src/auth/token.test.ts -t 'Auth rejects expired token'",
		},
		{
			name: "bun test with unicode cross mark without ctx.Run",
			lines: []string{
				"packages/core/parser.spec.ts:",
				"✗ Parser > handles empty payload [0.8ms]",
			},
			stepCtx:    workflow.StepContext{},
			wantRunner: "bun",
			wantBin:    "bun",
			wantArgs:   []string{"test", "packages/core/parser.spec.ts", "-t", "Parser handles empty payload"},
			wantCmd:    "bun test packages/core/parser.spec.ts -t 'Parser handles empty payload'",
		},
		{
			name: "golangci-lint deduplicates package dirs and normalizes root",
			lines: []string{
				"internal/mcp/server.go:42:10: Error return value of `out.Write` is not checked (errcheck)",
				"internal/mcp/handler.go:18:2: ineffectual assignment to err (ineffassign)",
				"main.go:15:6: exported func Run should have comment (revive)",
			},
			stepCtx:    workflow.StepContext{Run: "golangci-lint run ./..."},
			wantRunner: "golangci-lint",
			wantBin:    "golangci-lint",
			wantArgs:   []string{"run", "./internal/mcp", "./."},
			wantCmd:    "golangci-lint run ./internal/mcp ./.",
		},
		{
			name: "ruff >= 0.9 diagnostic arrow format",
			lines: []string{
				"F401 [*] `os` imported but unused",
				" --> backend/auth/service.py:12:8",
				"E501 Line too long (124 > 100)",
				"--> backend/auth/service.py:88:101",
				"--> backend/api/routes.py:5:1",
			},
			stepCtx:    workflow.StepContext{Run: "ruff check ."},
			wantRunner: "ruff",
			wantBin:    "ruff",
			wantArgs:   []string{"check", "backend/auth/service.py", "backend/api/routes.py"},
			wantCmd:    "ruff check backend/auth/service.py backend/api/routes.py",
		},
		{
			name: "ruff concise github format",
			lines: []string{
				"##[error]src/worker.py:14:5: UP035 Import from `collections.abc` instead",
				"src/utils.py:3:1: I001 [*] Import block is un-sorted or un-formatted",
			},
			stepCtx:    workflow.StepContext{},
			wantRunner: "ruff",
			wantBin:    "ruff",
			wantArgs:   []string{"check", "src/worker.py", "src/utils.py"},
			wantCmd:    "ruff check src/worker.py src/utils.py",
		},
		{
			name: "mypy with error code suffix and deduplication",
			lines: []string{
				`src/billing/invoice.py:45: error: Incompatible return value type (got "None", expected "str")  [return-value]`,
				`src/billing/invoice.py:60:12: error: Argument 1 to "charge" has incompatible type "str"; expected "int"  [arg-type]`,
				`src/billing/tax.py:19: error: Name "Decimal" is not defined  [name-defined]`,
			},
			stepCtx:    workflow.StepContext{},
			wantRunner: "mypy",
			wantBin:    "mypy",
			wantArgs:   []string{"src/billing/invoice.py", "src/billing/tax.py"},
			wantCmd:    "mypy src/billing/invoice.py src/billing/tax.py",
		},
		{
			name: "mypy without bracket code when ctx.Run specifies mypy",
			lines: []string{
				"app/models.py:22: error: Need type annotation for 'cache'",
			},
			stepCtx:    workflow.StepContext{Run: "poetry run mypy app"},
			wantRunner: "mypy",
			wantBin:    "mypy",
			wantArgs:   []string{"app/models.py"},
			wantCmd:    "mypy app/models.py",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			step := logclean.StepLog{
				Job:   "ci",
				Step:  tc.name,
				Lines: tc.lines,
			}
			got := BuildRepro(step, tc.stepCtx, "")
			if got.Runner != tc.wantRunner {
				t.Fatalf("Runner = %q, want %q", got.Runner, tc.wantRunner)
			}
			if got.Bin != tc.wantBin || !reflect.DeepEqual(got.Args, tc.wantArgs) {
				t.Fatalf("got (%s, %#v), want (%s, %#v)", got.Bin, got.Args, tc.wantBin, tc.wantArgs)
			}
			if got.Command != tc.wantCmd {
				t.Fatalf("Command = %q, want %q", got.Command, tc.wantCmd)
			}
		})
	}
}
