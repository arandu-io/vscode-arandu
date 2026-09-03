package extension_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestTheExtensionChecksStableAruReleasesWithoutAutomaticUpdates(t *testing.T) {
	var contract struct {
		LatestReleaseURL           string   `json:"latestReleaseURL"`
		CacheMilliseconds          int      `json:"cacheMilliseconds"`
		RequestTimeoutMilliseconds int      `json:"requestTimeoutMilliseconds"`
		VersionTimeoutMilliseconds int      `json:"versionTimeoutMilliseconds"`
		CacheKey                   string   `json:"cacheKey"`
		DismissedVersionKey        string   `json:"dismissedVersionKey"`
		BrewPathOrder              []string `json:"brewPathOrder"`
		BrewUpgradeArgs            []string `json:"brewUpgradeArgs"`
		UpdateAction               string   `json:"updateAction"`
		ManualUpdateOnly           bool     `json:"manualUpdateOnly"`
	}
	readJSON(t, "src/updateContract.json", &contract)

	if contract.LatestReleaseURL != "https://api.github.com/repos/arandu-io/aru/releases/latest" {
		t.Fatalf("latest release URL = %q", contract.LatestReleaseURL)
	}
	if contract.CacheMilliseconds != 24*60*60*1000 {
		t.Fatalf("update cache = %dms, want 24 hours", contract.CacheMilliseconds)
	}
	if contract.RequestTimeoutMilliseconds <= 0 || contract.RequestTimeoutMilliseconds > 10_000 {
		t.Fatalf("release request timeout = %dms", contract.RequestTimeoutMilliseconds)
	}
	if contract.VersionTimeoutMilliseconds <= 0 || contract.VersionTimeoutMilliseconds > 10_000 {
		t.Fatalf("aru version timeout = %dms", contract.VersionTimeoutMilliseconds)
	}
	if contract.CacheKey == "" || contract.DismissedVersionKey == "" || contract.CacheKey == contract.DismissedVersionKey {
		t.Fatalf("global state keys = %q and %q", contract.CacheKey, contract.DismissedVersionKey)
	}
	wantBrewPaths := []string{"PATH", "/opt/homebrew/bin/brew", "/usr/local/bin/brew"}
	if !reflect.DeepEqual(contract.BrewPathOrder, wantBrewPaths) {
		t.Fatalf("Homebrew discovery = %v, want %v", contract.BrewPathOrder, wantBrewPaths)
	}
	if !reflect.DeepEqual(contract.BrewUpgradeArgs, []string{"upgrade", "arandu-io/tap/aru"}) {
		t.Fatalf("Homebrew update arguments = %v", contract.BrewUpgradeArgs)
	}
	if contract.UpdateAction != "Update with Homebrew" {
		t.Fatalf("update action = %q", contract.UpdateAction)
	}
	if !contract.ManualUpdateOnly {
		t.Fatal("Homebrew updates must remain explicit user actions")
	}
}

func TestTheExtensionOffersAVisibleHomebrewUpdateOnlyAfterUserAction(t *testing.T) {
	raw, err := os.ReadFile(rootPath(t, "src/aruUpdate.ts"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(raw)
	for _, seam := range []string{
		"context.globalState",
		"showWarningMessage",
		"updateContract.updateAction",
		"new vscode.ProcessExecution(brew.executable, updateContract.brewUpgradeArgs, { cwd: folder.uri.fsPath })",
		"vscode.TaskRevealKind.Always",
	} {
		if !strings.Contains(source, seam) {
			t.Errorf("Aru update adapter does not contain %q", seam)
		}
	}
	for _, forbidden := range []string{"sendText(", "exec(", "spawn(", "shell: true"} {
		if strings.Contains(source, forbidden) {
			t.Errorf("Aru update adapter contains unsafe execution seam %q", forbidden)
		}
	}

	aruRaw, err := os.ReadFile(rootPath(t, "src/aru.ts"))
	if err != nil {
		t.Fatal(err)
	}
	aru := string(aruRaw)
	if !strings.Contains(aru, `execFile(executable, ["version"]`) {
		t.Error("Aru discovery does not run the version handshake it verifies")
	}
	if !strings.Contains(aru, `import { execFile } from "node:child_process";`) ||
		strings.Count(aru, "node:child_process") != 1 {
		t.Error("Aru discovery must reach the process boundary only through execFile")
	}
	for _, forbidden := range []string{"sendText(", "spawn(", "shell: true"} {
		if strings.Contains(aru, forbidden) {
			t.Errorf("Aru discovery contains unsafe execution seam %q", forbidden)
		}
	}
}

func TestTheExtensionChecksForAruUpdatesAsSoonAsAruIsResolved(t *testing.T) {
	raw, err := os.ReadFile(rootPath(t, "src/extension.ts"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(raw)
	for _, seam := range []string{
		`import { AruUpdateManager } from "./aruUpdate"`,
		"new AruUpdateManager(context, this.output, async () => this.projects.active?.folder)",
		"void this.aruUpdates.check(aru)",
	} {
		if !strings.Contains(source, seam) {
			t.Errorf("extension activation does not contain %q", seam)
		}
	}
	checkAt := strings.Index(source, "void this.aruUpdates.check(aru)")
	serverAt := strings.Index(source, "await client.start()")
	if checkAt < 0 || serverAt < 0 || checkAt > serverAt {
		t.Fatal("Aru update discovery must not depend on the installed CLI supporting the language server")
	}
}

func TestTheHomebrewActionTargetsTheActiveAruBinary(t *testing.T) {
	aruRaw, err := os.ReadFile(rootPath(t, "src/aru.ts"))
	if err != nil {
		t.Fatal(err)
	}
	aru := string(aruRaw)
	for _, seam := range []string{
		"readonly managedByHomebrew: boolean",
		"managedByHomebrew: isHomebrewManagedAru(configured)",
		"managedByHomebrew: isHomebrewManagedAru(candidate.executable)",
		".slice(2)",
		"path.normalize(candidate) === normalized",
	} {
		if !strings.Contains(aru, seam) {
			t.Errorf("Aru resolution does not declare Homebrew ownership with %q", seam)
		}
	}

	extensionRaw, err := os.ReadFile(rootPath(t, "src/extension.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(extensionRaw), "this.aruUpdates.check(aru)") {
		t.Fatal("the updater must receive the complete active Aru resolution")
	}

	updateRaw, err := os.ReadFile(rootPath(t, "src/aruUpdate.ts"))
	if err != nil {
		t.Fatal(err)
	}
	update := string(updateRaw)
	for _, seam := range []string{
		`import { resolveAruExecutable, resolveHomebrewExecutable, type AruResolution } from "./aru"`,
		"public check(resolution: AruResolution)",
		"await resolveAruExecutable(folder)",
		"active.executable !== available.resolution.executable",
		"!active.managedByHomebrew",
	} {
		if !strings.Contains(update, seam) {
			t.Errorf("Homebrew execution is not bound to the active Aru resolution with %q", seam)
		}
	}
}

func TestAnUnmanagedAruReportsTheUpdateWithoutRunningHomebrew(t *testing.T) {
	raw, err := os.ReadFile(rootPath(t, "src/aruUpdate.ts"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(raw)
	for _, seam := range []string{
		`const configureAction = "Configure Aru Path"`,
		"const installed = resolution.version;",
		`resolution.managedByHomebrew ? "arandu.aru.updateWithHomebrew" : "arandu.aru.configure"`,
		"resolution.managedByHomebrew ? updateContract.updateAction : configureAction",
		`vscode.commands.executeCommand("arandu.aru.configure")`,
	} {
		if !strings.Contains(source, seam) {
			t.Errorf("unmanaged Aru update notice does not contain the safe seam %q", seam)
		}
	}

	guard := strings.Index(source, "if (!available.resolution.managedByHomebrew)")
	brew := strings.Index(source, "await resolveHomebrewExecutable()")
	if guard < 0 || brew < 0 || guard > brew {
		t.Fatal("an unmanaged active Aru can reach Homebrew execution")
	}
}

func TestAruIsExecutedOnlyFromATrustedWorkspaceAfterAnIdentityHandshake(t *testing.T) {
	probe := newAruTrustProbe(t)

	for _, scenario := range []struct {
		name     string
		trusted  bool
		reported string
		resolved bool
	}{
		{name: "an untrusted workspace", trusted: false, reported: "aru v0.37.1"},
		{name: "a binary that is not Aru", trusted: true, reported: "goravel v0.37.1"},
		{name: "a binary that reports nothing", trusted: true, reported: ""},
		{name: "an Aru older than the project graph contract", trusted: true, reported: "aru v0.35.2"},
		{name: "a trusted Aru of the supported version", trusted: true, reported: "aru v0.37.1", resolved: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			verdict := probe.resolve(t, probe.executable(t, scenario.reported), scenario.trusted)
			if scenario.resolved && !strings.HasPrefix(verdict, "resolved ") {
				t.Fatalf("%s was %s", scenario.name, verdict)
			}
			if !scenario.resolved && !strings.HasPrefix(verdict, "refused ") {
				t.Fatalf("%s was %s", scenario.name, verdict)
			}
		})
	}
}

func TestTheVerifiedAruVersionIsTheOnlyOneTheUpdaterTrusts(t *testing.T) {
	probe := newAruTrustProbe(t)
	verdict := probe.resolve(t, probe.executable(t, "aru v0.37.1"), true)

	var resolution struct {
		Executable        string `json:"executable"`
		ManagedByHomebrew bool   `json:"managedByHomebrew"`
		Version           string `json:"version"`
	}
	if err := json.Unmarshal([]byte(strings.TrimPrefix(verdict, "resolved ")), &resolution); err != nil {
		t.Fatalf("decode the Aru resolution: %v\n%s", err, verdict)
	}
	if resolution.Version != "v0.37.1" {
		t.Fatalf("verified Aru version = %q, want v0.37.1", resolution.Version)
	}
	if resolution.ManagedByHomebrew {
		t.Fatal("a configured Aru outside Homebrew must not be reported as Homebrew managed")
	}

	update, err := os.ReadFile(rootPath(t, "src/aruUpdate.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(update), `["version"]`) {
		t.Fatal("the updater must not run its own version handshake beside the resolution")
	}
}

type aruTrustProbe struct {
	harness string
	root    string
	emptied string
}

// newAruTrustProbe bundles Aru discovery against a stubbed editor so the trust,
// identity and version gates can be measured against real fake binaries.
func newAruTrustProbe(t *testing.T) aruTrustProbe {
	t.Helper()
	workspace := t.TempDir()
	stub := filepath.Join(workspace, "vscode.cjs")
	write(t, stub, `"use strict";
const configured = process.env.PROBE_ARU_PATH ?? "";
const trusted = process.env.PROBE_TRUSTED === "true";
module.exports = {
  workspace: {
    get isTrusted() { return trusted; },
    getConfiguration() {
      return { get(_name, fallback) { return configured === "" ? fallback : configured; } };
    },
  },
};
`)
	probe := aruTrustProbe{
		harness: filepath.Join(workspace, "harness.cjs"),
		root:    filepath.Join(workspace, "project"),
		emptied: filepath.Join(workspace, "empty"),
	}
	if err := os.MkdirAll(probe.emptied, 0o755); err != nil {
		t.Fatal(err)
	}
	bundleTypeScript(t, "src/aru.ts", filepath.Join(workspace, "aru.cjs"), "--alias:vscode="+stub)
	write(t, probe.harness, `"use strict";
const { resolveAruExecutable } = require("./aru.cjs");
const folder = { uri: { fsPath: process.argv[2], scheme: "file" }, name: "probe", index: 0 };
resolveAruExecutable(folder).then(
  (resolution) => process.stdout.write("resolved " + JSON.stringify(resolution)),
  (error) => process.stdout.write("refused " + (error instanceof Error ? error.message : String(error))),
);
`)
	return probe
}

// executable writes a fake Aru answering reported to "aru version"; an empty
// reported answer stands for a binary that cannot be identified at all.
func (probe aruTrustProbe) executable(t *testing.T, reported string) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "aru")
	body := "#!/bin/sh\nexit 1\n"
	if reported != "" {
		body = "#!/bin/sh\nprintf '%s\\n' " + strconv.Quote(reported) + "\n"
	}
	write(t, name, body)
	if err := os.Chmod(name, 0o755); err != nil {
		t.Fatal(err)
	}
	return name
}

// resolve answers what Aru discovery did, as "resolved <json>" or "refused <message>".
func (probe aruTrustProbe) resolve(t *testing.T, executable string, trusted bool) string {
	t.Helper()
	command := exec.Command("node", probe.harness, probe.root)
	command.Env = append(os.Environ(),
		"PATH="+probe.emptied,
		"PROBE_ARU_PATH="+executable,
		"PROBE_TRUSTED="+strconv.FormatBool(trusted),
	)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("run the Aru trust probe: %v\n%s", err, output)
	}
	return strings.TrimSpace(string(output))
}
