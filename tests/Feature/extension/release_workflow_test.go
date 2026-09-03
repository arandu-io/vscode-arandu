package extension_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	releaseGuardBegin = "# release-guard: begin"
	releaseGuardEnd   = "# release-guard: end"
)

func TestTheReleaseGuardRefusesEveryTagItCannotProveIsIntegratedAndGreen(t *testing.T) {
	guard := releaseGuard(t)

	for _, scenario := range []struct {
		name     string
		ancestor bool
		checks   string
		allowed  bool
		says     string
	}{
		{name: "a green canonical run on the tag commit", ancestor: true, checks: "completed success", allowed: true},
		{name: "a failing canonical run", ancestor: true, checks: "completed failure", says: "completed failure"},
		{name: "a canonical run still going", ancestor: true, checks: "in_progress null", says: "in_progress null"},
		{name: "no canonical run at all", ancestor: true, checks: "", says: "no canonical ci run"},
		{name: "a tag outside main", ancestor: false, checks: "completed success", says: "not an ancestor of main"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			output, err := guard.run(t, scenario.ancestor, scenario.checks)
			if scenario.allowed {
				if err != nil {
					t.Fatalf("the release guard refused %s: %v\n%s", scenario.name, err, output)
				}
				return
			}
			if err == nil {
				t.Fatalf("the release guard published %s:\n%s", scenario.name, output)
			}
			if !strings.Contains(output, scenario.says) {
				t.Fatalf("the release guard did not name %q when refusing %s:\n%s", scenario.says, scenario.name, output)
			}
		})
	}
}

func TestTheReleaseSerializesItselfAndAuditsTheVSIXBeforePublishing(t *testing.T) {
	workflow := readWorkflow(t)

	concurrency := strings.Index(workflow, "\nconcurrency:")
	if concurrency < 0 || !strings.Contains(workflow[concurrency:], "cancel-in-progress: false") {
		t.Error("the release does not serialize concurrent tag pushes")
	}

	guard := strings.Index(workflow, releaseGuardBegin)
	audit := strings.Index(workflow, "make check")
	publish := strings.Index(workflow, "gh release create")
	if guard < 0 || audit < 0 || publish < 0 {
		t.Fatal("the release lost its guard, its VSIX audit, or its publication")
	}
	if guard > audit || audit > publish {
		t.Fatal("the release must prove the commit, then audit the VSIX, and only then publish")
	}
}

type releaseGuardHarness struct {
	script string
	stubs  string
}

// releaseGuard extracts the guard the release workflow runs, so the harness
// measures the shipped text instead of a copy that can drift from it.
func releaseGuard(t *testing.T) releaseGuardHarness {
	t.Helper()
	workflow := readWorkflow(t)
	begin := strings.Index(workflow, releaseGuardBegin)
	end := strings.Index(workflow, releaseGuardEnd)
	if begin < 0 || end < begin {
		t.Fatalf("the release workflow does not delimit its guard with %q and %q", releaseGuardBegin, releaseGuardEnd)
	}
	block := workflow[begin:end] + releaseGuardEnd

	harness := releaseGuardHarness{
		script: filepath.Join(t.TempDir(), "guard.sh"),
		stubs:  filepath.Join(t.TempDir(), "bin"),
	}
	write(t, harness.script, dedent(block)+"\n")
	write(t, filepath.Join(harness.stubs, "git"), `#!/bin/sh
case "$1" in
  rev-parse) printf '%s\n' "$PROBE_SHA" ;;
  fetch) exit 0 ;;
  merge-base) test "$PROBE_ANCESTOR" = "true" ;;
  *) exit 1 ;;
esac
`)
	write(t, filepath.Join(harness.stubs, "gh"), `#!/bin/sh
test -n "$PROBE_CHECKS" && printf '%s\n' "$PROBE_CHECKS"
exit 0
`)
	for _, stub := range []string{"git", "gh"} {
		if err := os.Chmod(filepath.Join(harness.stubs, stub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return harness
}

// run answers the guard's output and whether it allowed the release.
func (harness releaseGuardHarness) run(t *testing.T, ancestor bool, checks string) (string, error) {
	t.Helper()
	command := exec.Command("bash", harness.script)
	command.Env = append(os.Environ(),
		"PATH="+harness.stubs,
		"TAG=v9.9.9",
		"REPO=arandu-io/vscode-arandu",
		"PROBE_SHA=0f1e2d3c4b5a69788796a5b4c3d2e1f00f1e2d3c",
		"PROBE_ANCESTOR="+map[bool]string{true: "true", false: "false"}[ancestor],
		"PROBE_CHECKS="+checks,
	)
	output, err := command.CombinedOutput()
	return string(output), err
}

func readWorkflow(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(rootPath(t, ".github", "workflows", "release.yml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// dedent strips the YAML block indentation so the guard runs as written.
func dedent(block string) string {
	lines := strings.Split(block, "\n")
	margin := -1
	for _, line := range lines {
		trimmed := strings.TrimLeft(line, " ")
		if trimmed == "" {
			continue
		}
		indent := len(line) - len(trimmed)
		if margin < 0 || indent < margin {
			margin = indent
		}
	}
	for index, line := range lines {
		if len(line) >= margin {
			lines[index] = line[margin:]
		}
	}
	return strings.Join(lines, "\n")
}
