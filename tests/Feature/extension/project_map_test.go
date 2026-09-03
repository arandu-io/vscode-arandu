package extension_test

import (
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestTheProjectMapPinsSchemaV1AndTheNineCanonicalGroups(t *testing.T) {
	var contract struct {
		Request       string `json:"request"`
		SchemaVersion int    `json:"schemaVersion"`
		Groups        []struct {
			ID    string `json:"id"`
			Label string `json:"label"`
		} `json:"groups"`
	}
	readJSON(t, "src/projectGraphContract.json", &contract)

	if contract.Request != "arandu/projectGraph" || contract.SchemaVersion != 1 {
		t.Fatalf("project graph seam = %q schema %d", contract.Request, contract.SchemaVersion)
	}
	want := [][2]string{
		{"application-features", "Application Features"},
		{"http", "HTTP"},
		{"database", "Database"},
		{"views", "Views"},
		{"async", "Async"},
		{"console", "Console"},
		{"native-capabilities", "Native Capabilities"},
		{"community-modules", "Community Modules"},
		{"diagnostics", "Diagnostics"},
	}
	got := make([][2]string, len(contract.Groups))
	for index, group := range contract.Groups {
		got[index] = [2]string{group.ID, group.Label}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("project graph groups = %v, want %v", got, want)
	}
}

func TestTheEditorAdapterHasAReadOnlyTrustedWorkspaceContract(t *testing.T) {
	var contract struct {
		ServerArgs            []string `json:"serverArgs"`
		AruPathOrder          []string `json:"aruPathOrder"`
		TrustedWorkspaces     bool     `json:"trustedWorkspacesOnly"`
		FilesystemWorkspaces  bool     `json:"filesystemWorkspacesOnly"`
		DebounceMilliseconds  int      `json:"debounceMilliseconds"`
		RelevantPaths         []string `json:"relevantPaths"`
		DiagnosticsCollection string   `json:"diagnosticsCollection"`
		DevArgs               []string `json:"devArgs"`
		ManualDevOnly         bool     `json:"manualDevOnly"`
	}
	readJSON(t, "src/adapterContract.json", &contract)

	if !reflect.DeepEqual(contract.ServerArgs, []string{"lsp"}) {
		t.Fatalf("server args = %v, want only aru lsp", contract.ServerArgs)
	}
	wantDiscovery := []string{"configuration", "PATH", "/opt/homebrew/bin/aru", "/usr/local/bin/aru"}
	if !reflect.DeepEqual(contract.AruPathOrder, wantDiscovery) {
		t.Fatalf("aru discovery = %v, want %v", contract.AruPathOrder, wantDiscovery)
	}
	if !contract.TrustedWorkspaces || !contract.FilesystemWorkspaces {
		t.Fatalf("workspace boundary = trusted:%t filesystem:%t", contract.TrustedWorkspaces, contract.FilesystemWorkspaces)
	}
	if contract.DebounceMilliseconds < 100 || contract.DebounceMilliseconds > 1_000 {
		t.Fatalf("watch debounce = %dms", contract.DebounceMilliseconds)
	}
	if contract.DiagnosticsCollection != "Arandu Doctor" {
		t.Fatalf("Doctor diagnostic collection = %q", contract.DiagnosticsCollection)
	}
	if !reflect.DeepEqual(contract.DevArgs, []string{"dev"}) || !contract.ManualDevOnly {
		t.Fatalf("dev contract = args:%v manual:%t", contract.DevArgs, contract.ManualDevOnly)
	}
	for _, path := range []string{"arandu.toml", "go.mod", "main.go", "app/", "database/", "resources/views/", "routes/", "cmd/", "modules/", "framework/modules/"} {
		if !contains(contract.RelevantPaths, path) {
			t.Errorf("relevant project paths do not contain %q", path)
		}
	}
	for _, argument := range contract.ServerArgs {
		lower := strings.ToLower(argument)
		for _, forbidden := range []string{"migrate", "seed", "generate"} {
			if strings.Contains(lower, forbidden) {
				t.Errorf("editor adapter may not run %q automatically", argument)
			}
		}
	}
}

func TestDoctorAndDevStayInsideExplicitEditorActions(t *testing.T) {
	raw, err := os.ReadFile(rootPath(t, "src/extension.ts"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(raw)
	for _, seam := range []string{
		"createDiagnosticCollection(adapterContract.diagnosticsCollection)",
		"this.doctorDiagnostics.clear()",
		"shellPath: aru.executable",
		"shellArgs: adapterContract.devArgs",
	} {
		if !strings.Contains(source, seam) {
			t.Errorf("editor adapter does not contain %q", seam)
		}
	}
	if strings.Contains(source, "sendText(") {
		t.Fatal("dev execution must not concatenate shell text")
	}
}

func TestTheDevelopmentViewUsesTheSameDoctorRefreshWithoutStartingProcesses(t *testing.T) {
	raw, err := os.ReadFile(rootPath(t, "src/extension.ts"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(raw)
	for _, seam := range []string{
		`createTreeView("arandu.development"`,
		`registerCommand("arandu.projectMap.refresh", () => this.refresh())`,
		`registerCommand("arandu.doctor.run", () => this.refresh())`,
		`void this.refreshGraph();`,
	} {
		if !strings.Contains(source, seam) {
			t.Errorf("Development view adapter does not contain %q", seam)
		}
	}
	for _, forbidden := range []string{"sendText(", `shellArgs: ["migrate"`, `shellArgs: ["seed"`, `shellArgs: ["generate"`} {
		if strings.Contains(source, forbidden) {
			t.Errorf("Development view introduced forbidden process execution %q", forbidden)
		}
	}
}

func TestTheProjectGraphRefusesFileTargetsOutsideTheTrustedProjectRoot(t *testing.T) {
	probe := newProjectGraphProbe(t)

	for _, scenario := range []struct{ name, file string }{
		{"an absolute file outside the project", "file:///etc/passwd"},
		{"an https target", "https://example.invalid/payload"},
		{"a command target", "command:workbench.action.terminal.new"},
		{"a remote file host", "file://example.invalid/etc/passwd"},
		{"a sibling of the project root", fileURI(probe.outside)},
		{"an encoded traversal out of the project root", fileURI(probe.root) + "/%2e%2e/outside/secret.txt"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			verdict := probe.parse(t, scenario.file)
			if !strings.HasPrefix(verdict, "refused ") {
				t.Fatalf("project graph naming %s was %s", scenario.name, verdict)
			}
		})
	}
}

func TestTheProjectGraphKeepsFileTargetsInsideTheTrustedProjectRoot(t *testing.T) {
	probe := newProjectGraphProbe(t)
	inside := filepath.Join(probe.root, "app", "http", "handler.go")

	verdict := probe.parse(t, fileURI(inside))
	if verdict != "accepted "+strconv.Quote(inside) {
		t.Fatalf("project graph naming a workspace file was %s, want accepted %q", verdict, inside)
	}
}

func TestTheProjectMapAndDoctorBuildTheirURIsFromTheConfinedPath(t *testing.T) {
	for _, name := range []string{"src/projectMap.ts", "src/extension.ts"} {
		raw, err := os.ReadFile(rootPath(t, name))
		if err != nil {
			t.Fatal(err)
		}
		source := string(raw)
		if strings.Contains(source, "Uri.parse(") {
			t.Errorf("%s still builds a URI from an unconfined project graph string", name)
		}
		if !strings.Contains(source, "vscode.Uri.file(") {
			t.Errorf("%s does not build its project graph URI from a filesystem path", name)
		}
	}

	raw, err := os.ReadFile(rootPath(t, "src/extension.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "parseProjectGraph(response, project.root.fsPath)") {
		t.Fatal("the extension does not confine the project graph to the selected project root")
	}
}

type projectGraphProbe struct {
	harness string
	root    string
	outside string
}

// newProjectGraphProbe bundles the project graph contract and runs it under Node,
// because the trust boundary it enforces cannot be observed by reading the source.
func newProjectGraphProbe(t *testing.T) projectGraphProbe {
	t.Helper()
	workspace := t.TempDir()
	probe := projectGraphProbe{
		harness: filepath.Join(workspace, "harness.cjs"),
		root:    filepath.Join(workspace, "project"),
		outside: filepath.Join(workspace, "outside", "secret.txt"),
	}
	bundleTypeScript(t, "src/projectGraphSchema.ts", filepath.Join(workspace, "schema.cjs"))
	write(t, probe.harness, `"use strict";
const { readFileSync } = require("node:fs");
const { parseProjectGraph } = require("./schema.cjs");
const [, , fixture, root] = process.argv;
try {
  const graph = parseProjectGraph(JSON.parse(readFileSync(fixture, "utf8")), root);
  process.stdout.write("accepted " + JSON.stringify(graph.nodes.map((node) => node.file ?? "")));
} catch (error) {
  process.stdout.write("refused " + (error instanceof Error ? error.message : String(error)));
}
`)
	return probe
}

// parse answers what the contract did with a graph naming file, as
// "accepted <json>" or "refused <message>".
func (probe projectGraphProbe) parse(t *testing.T, file string) string {
	t.Helper()
	fixture := filepath.Join(t.TempDir(), "graph.json")
	write(t, fixture, projectGraphFixture(t, file))
	command := exec.Command("node", probe.harness, fixture, probe.root)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("run the project graph probe: %v\n%s", err, output)
	}
	verdict := strings.TrimSpace(string(output))
	if strings.HasPrefix(verdict, "accepted ") {
		var files []string
		if err := json.Unmarshal([]byte(strings.TrimPrefix(verdict, "accepted ")), &files); err != nil {
			t.Fatalf("decode the accepted project graph: %v\n%s", err, verdict)
		}
		if len(files) != 1 {
			t.Fatalf("project graph probe returned %d nodes", len(files))
		}
		return "accepted " + strconv.Quote(files[0])
	}
	return verdict
}

// projectGraphFixture builds the smallest contract-valid graph whose single
// node names file, so the probe measures the file boundary and nothing else.
func projectGraphFixture(t *testing.T, file string) string {
	t.Helper()
	var contract struct {
		SchemaVersion int `json:"schemaVersion"`
		Groups        []struct {
			ID    string `json:"id"`
			Label string `json:"label"`
		} `json:"groups"`
	}
	readJSON(t, "src/projectGraphContract.json", &contract)

	type group struct {
		ID      string   `json:"id"`
		Label   string   `json:"label"`
		NodeIDs []string `json:"nodeIds"`
	}
	groups := make([]group, 0, len(contract.Groups))
	for index, declared := range contract.Groups {
		nodeIDs := []string{}
		if index == 0 {
			nodeIDs = []string{"probe"}
		}
		groups = append(groups, group{ID: declared.ID, Label: declared.Label, NodeIDs: nodeIDs})
	}
	graph := map[string]any{
		"schemaVersion": contract.SchemaVersion,
		"groups":        groups,
		"nodes": []map[string]any{{
			"id":    "probe",
			"kind":  "handler",
			"label": "Probe",
			"file":  file,
			"line":  0,
		}},
		"edges": []map[string]any{},
	}
	encoded, err := json.Marshal(graph)
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

// bundleTypeScript compiles one extension module for Node so a probe can call it.
func bundleTypeScript(t *testing.T, entry string, outfile string, options ...string) {
	t.Helper()
	esbuild := rootPath(t, "node_modules", ".bin", "esbuild")
	if _, err := os.Stat(esbuild); err != nil {
		t.Fatalf("the extension probes need the pinned esbuild from npm ci: %v", err)
	}
	arguments := append([]string{
		entry,
		"--bundle",
		"--platform=node",
		"--format=cjs",
		"--target=node20",
		"--log-level=warning",
		"--outfile=" + outfile,
	}, options...)
	command := exec.Command(esbuild, arguments...)
	command.Dir = rootPath(t)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("bundle %s: %v\n%s", entry, err, output)
	}
}

func fileURI(name string) string {
	return (&url.URL{Scheme: "file", Path: name}).String()
}

func write(t *testing.T, name string, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
