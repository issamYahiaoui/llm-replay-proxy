package cli

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/domain"
)

const lintSeededKey = "sk-proj-SEEDEDlintKEY0123456789abcdef"

func runLint(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = Main(append([]string{"lint"}, args...), &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestLintFixtures(t *testing.T) {
	cases := []struct {
		dir  string
		kind domain.FindingKind
		tape string
	}{
		{"seeded-key", domain.FindingSecret, "post-v1-chat-completions-ae0358ae"},
		{"invalid", domain.FindingInvalid, "broken"},
		{"duplicate", domain.FindingDuplicate, "post-v1-chat-completions-ae0358ae"},
	}
	for _, c := range cases {
		t.Run(c.dir, func(t *testing.T) {
			code, stdout, stderr := runLint(t, "--json", filepath.Join("testdata", "lint", c.dir))
			if code != 1 {
				t.Fatalf("exit %d, want 1; stderr: %s", code, stderr)
			}
			var rep domain.LintReport
			if err := json.Unmarshal([]byte(stdout), &rep); err != nil {
				t.Fatalf("decode %q: %v", stdout, err)
			}
			if len(rep.Findings) != 1 {
				t.Fatalf("findings: %+v, want exactly one", rep.Findings)
			}
			if f := rep.Findings[0]; f.Kind != c.kind || f.Tape != c.tape {
				t.Fatalf("finding %+v, want %s in %s", f, c.kind, c.tape)
			}
			if !strings.Contains(stderr, "1 finding(s)") {
				t.Fatalf("stderr: %q", stderr)
			}
		})
	}
}

func TestLintCleanDirectoryExitsZero(t *testing.T) {
	code, stdout, stderr := runLint(t, filepath.Join("testdata", "lint", "clean"))
	if code != 0 {
		t.Fatalf("exit %d; stdout %s stderr %s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "tapes=3 findings=0") {
		t.Fatalf("stdout: %q", stdout)
	}
}

func TestLintNeverPrintsTheSecret(t *testing.T) {
	for _, args := range [][]string{{}, {"--json"}} {
		_, stdout, stderr := runLint(t, append(args, "--tapes", filepath.Join("testdata", "lint", "seeded-key"))...)
		if strings.Contains(stdout+stderr, lintSeededKey) || strings.Contains(stdout+stderr, "SEEDED") {
			t.Fatalf("output leaks the key: %s%s", stdout, stderr)
		}
		if !strings.Contains(stdout, "response chunk 1") {
			t.Fatalf("output does not say where: %s", stdout)
		}
	}
}

func TestLintIgnoreFlagChangesDuplicates(t *testing.T) {
	// The hand-copied tape differs only in "user", which matching ignores by
	// default. When "user" is matched, the two tapes are different requests.
	code, stdout, _ := runLint(t, "--ignore", "metadata", filepath.Join("testdata", "lint", "duplicate"))
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stdout)
	}
}

func TestLintArguments(t *testing.T) {
	if code, _, stderr := runLint(t, filepath.Join("testdata", "lint", "missing")); code != 1 || !strings.Contains(stderr, "not found") {
		t.Fatalf("missing dir: exit %d, %q", code, stderr)
	}
	if code, _, stderr := runLint(t, "a", "b"); code != 1 || !strings.Contains(stderr, "one tape directory") {
		t.Fatalf("two dirs: exit %d, %q", code, stderr)
	}
	if code, _, _ := runLint(t, "-h"); code != 0 {
		t.Fatalf("-h: exit %d", code)
	}
}

func TestLintUsesTapesEnv(t *testing.T) {
	old := Getenv
	defer func() { Getenv = old }()
	Getenv = fakeEnv(map[string]string{"TAPE_TAPES": filepath.Join("testdata", "lint", "invalid")})
	if code, stdout, _ := runLint(t); code != 1 || !strings.Contains(stdout, "broken") {
		t.Fatalf("exit %d: %s", code, stdout)
	}
}

func TestLintRedactFlagFindsPrivateData(t *testing.T) {
	dir := filepath.Join("testdata", "lint", "clean")
	code, stdout, stderr := runLint(t, "--json", "--redact", "messages.*.content=Tape", dir)
	if code != 1 {
		t.Fatalf("exit %d; stderr %s", code, stderr)
	}
	var rep domain.LintReport
	if err := json.Unmarshal([]byte(stdout), &rep); err != nil {
		t.Fatal(err)
	}
	if len(rep.Findings) == 0 {
		t.Fatal("want a private finding")
	}
	for _, f := range rep.Findings {
		if f.Kind != domain.FindingPrivate || !strings.Contains(f.Detail, "messages.*.content=Tape") {
			t.Fatalf("finding %+v", f)
		}
	}
	if code, _, stderr := runLint(t, "--redact", "bad", dir); code != 1 || !strings.Contains(stderr, "PATH=REGEX") {
		t.Fatalf("bad rule: exit %d, %q", code, stderr)
	}
}
