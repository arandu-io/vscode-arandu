package extension_test

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestTheExtensionOffersTheSelectedProjectAsADynamicGoDebugConfiguration(t *testing.T) {
	raw, err := os.ReadFile(rootPath(t, "src/debug.ts"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(raw)
	for _, seam := range []string{
		"provideDebugConfigurations",
		"this.projects.active",
		`type: "go"`,
		`request: "launch"`,
		`mode: "debug"`,
		"program: project.root.fsPath",
		"cwd: project.root.fsPath",
	} {
		if !strings.Contains(source, seam) {
			t.Errorf("dynamic Go debug configuration does not contain %q", seam)
		}
	}
	for _, forbidden := range []string{"projects.resolve(", "projects.choose(", "showQuickPick("} {
		if strings.Contains(source, forbidden) {
			t.Errorf("debug configuration discovery must not select a project through %q", forbidden)
		}
	}

	extensionRaw, err := os.ReadFile(rootPath(t, "src/extension.ts"))
	if err != nil {
		t.Fatal(err)
	}
	extension := string(extensionRaw)
	for _, seam := range []string{
		"AranduDebugProvider",
		`from "./debug"`,
		`vscode.debug.registerDebugConfigurationProvider(`,
		`"go"`,
		"vscode.DebugConfigurationProviderTriggerKind.Dynamic",
	} {
		if !strings.Contains(extension, seam) {
			t.Errorf("extension does not register dynamic Go debugging through %q", seam)
		}
	}
	if strings.Contains(extension, "registerDebugAdapterDescriptorFactory") {
		t.Fatal("the Arandu extension must reuse the Go debugger instead of owning an adapter")
	}
}

func TestTheExtensionDoesNotOfferDebuggingWithoutTrustOrExplicitSelection(t *testing.T) {
	raw, err := os.ReadFile(rootPath(t, "src/debug.ts"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(raw)
	for _, seam := range []string{
		"const project = this.projects.active",
		"project === undefined",
		"!vscode.workspace.isTrusted",
		`project.folder.uri.scheme !== "file"`,
		"return [];",
	} {
		if !strings.Contains(source, seam) {
			t.Errorf("debug discovery does not fail closed through %q", seam)
		}
	}
	for _, forbidden := range []string{"this.projects.resolve(", "this.projects.choose(", "vscode.window.showQuickPick("} {
		if strings.Contains(source, forbidden) {
			t.Errorf("debug discovery prompts or changes project selection through %q", forbidden)
		}
	}
}

func TestTheExtensionStartsRunAndDebugOnlyByExplicitSafeCommands(t *testing.T) {
	raw, err := os.ReadFile(rootPath(t, "src/extension.ts"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(raw)
	for _, seam := range []string{
		`vscode.commands.registerCommand("arandu.debug.start", () => this.startSelectedProject(false))`,
		`vscode.commands.registerCommand("arandu.debug.run", () => this.startSelectedProject(true))`,
		"private async startSelectedProject(noDebug: boolean)",
		"!vscode.workspace.isTrusted",
		"this.devTerminal !== undefined",
		"const project = this.projects.active",
		`vscode.extensions.getExtension("golang.go")`,
		"vscode.debug.startDebugging(",
		"project.folder,",
		"{ noDebug }",
	} {
		if !strings.Contains(source, seam) {
			t.Errorf("explicit Run and Debug workflow does not contain %q", seam)
		}
	}
	start := strings.Index(source, "private async startSelectedProject(noDebug: boolean)")
	if start < 0 {
		t.Fatal("cannot locate the selected-project debug command handler")
	}
	end := strings.Index(source[start:], "\n  private ")
	if end < 0 {
		t.Fatal("cannot locate the end of the selected-project debug command handler")
	}
	handler := source[start : start+end]
	launch := strings.Index(handler, "vscode.debug.startDebugging(")
	for _, guard := range []string{"!vscode.workspace.isTrusted", "this.devTerminal !== undefined", "project === undefined", `getExtension("golang.go")`} {
		at := strings.Index(handler, guard)
		if at < 0 || at > launch {
			t.Errorf("debug guard %q does not precede process launch", guard)
		}
	}
	for _, forbidden := range []string{"this.startDev(", "this.restartDev(", "workbench.extensions.installExtension", "sendText("} {
		if strings.Contains(handler, forbidden) {
			t.Errorf("debug action contains forbidden side effect %q", forbidden)
		}
	}
}

func TestTheExtensionPublishesNativeRunAndDebugEntrypoints(t *testing.T) {
	var manifest struct {
		Activation  []string `json:"activationEvents"`
		Contributes struct {
			Commands []struct {
				Command    string `json:"command"`
				Title      string `json:"title"`
				Enablement string `json:"enablement"`
			} `json:"commands"`
			Menus map[string][]struct {
				Command string `json:"command"`
				When    string `json:"when"`
			} `json:"menus"`
			ViewsWelcome []struct {
				View     string `json:"view"`
				Contents string `json:"contents"`
				When     string `json:"when"`
			} `json:"viewsWelcome"`
			Debuggers []json.RawMessage `json:"debuggers"`
		} `json:"contributes"`
	}
	readJSON(t, "package.json", &manifest)

	wantEnablement := "arandu.project.selected && isWorkspaceTrusted && !arandu.dev.running"
	for command, title := range map[string]string{
		"arandu.debug.start": "Debug Selected Project",
		"arandu.debug.run":   "Run Selected Project Without Debugging",
	} {
		found := false
		for _, item := range manifest.Contributes.Commands {
			if item.Command == command {
				found = true
				if item.Title != title || item.Enablement != wantEnablement {
					t.Errorf("%s = title %q enablement %q", command, item.Title, item.Enablement)
				}
			}
		}
		if !found {
			t.Errorf("commands do not contain %q", command)
		}
	}
	for _, command := range []string{"arandu.debug.start", "arandu.debug.run"} {
		found := false
		for _, item := range manifest.Contributes.Menus["view/title"] {
			found = found || item.Command == command && strings.Contains(item.When, "view == arandu.development")
		}
		if !found {
			t.Errorf("Development toolbar does not contain %q", command)
		}
	}
	nativeWelcome := false
	developmentWelcome := false
	for _, item := range manifest.Contributes.ViewsWelcome {
		nativeWelcome = nativeWelcome || item.View == "debug" &&
			strings.Contains(item.Contents, "command:arandu.debug.start") &&
			strings.Contains(item.Contents, "command:arandu.debug.run")
		developmentWelcome = developmentWelcome || item.View == "arandu.development" &&
			strings.Contains(item.Contents, "command:arandu.debug.start")
	}
	if !nativeWelcome || !developmentWelcome {
		t.Fatalf("Run and Debug welcome surfaces = native:%t development:%t", nativeWelcome, developmentWelcome)
	}
	if len(manifest.Contributes.Debuggers) != 0 {
		t.Fatal("the Arandu extension must not publish a second Go debug adapter")
	}
	for _, event := range manifest.Activation {
		if strings.HasPrefix(event, "onDebugDynamicConfigurations:") {
			t.Errorf("debug activation escapes Arandu workspaces through %q", event)
		}
	}
}

func TestTheExtensionBuildsViewsWithTheSelectedAruBeforeDebugging(t *testing.T) {
	raw, err := os.ReadFile(rootPath(t, "src/tasks.ts"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(raw)
	for _, seam := range []string{
		"implements vscode.TaskProvider",
		"const project = this.projects.active",
		"!vscode.workspace.isTrusted",
		`project.folder.uri.scheme !== "file"`,
		"await resolveAruExecutable(project.folder)",
		`new vscode.ProcessExecution(aru.executable, ["view:build"], { cwd: project.root.fsPath })`,
		"aranduViewBuildTaskName(project)",
	} {
		if !strings.Contains(source, seam) {
			t.Errorf("view-build TaskProvider does not contain %q", seam)
		}
	}
	for _, forbidden := range []string{"ShellExecution", "sendText(", "shell: true", "projects.resolve(", "projects.choose("} {
		if strings.Contains(source, forbidden) {
			t.Errorf("view-build TaskProvider contains forbidden execution seam %q", forbidden)
		}
	}

	debugRaw, err := os.ReadFile(rootPath(t, "src/debug.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(debugRaw), "preLaunchTask: aranduViewBuildTaskName(project)") {
		t.Fatal("the selected-project Go configuration does not require the view-build task")
	}

	extensionRaw, err := os.ReadFile(rootPath(t, "src/extension.ts"))
	if err != nil {
		t.Fatal(err)
	}
	extension := string(extensionRaw)
	for _, seam := range []string{
		`import { AranduTaskProvider } from "./tasks"`,
		`vscode.tasks.registerTaskProvider("arandu", new AranduTaskProvider(`,
		"this.projects,",
		"this.taskCoordinator,",
		"() => this.devTerminal !== undefined,",
	} {
		if !strings.Contains(extension, seam) {
			t.Errorf("extension does not register the view-build task through %q", seam)
		}
	}

	var manifest struct {
		Contributes struct {
			TaskDefinitions []struct {
				Type     string   `json:"type"`
				Required []string `json:"required"`
			} `json:"taskDefinitions"`
		} `json:"contributes"`
	}
	readJSON(t, "package.json", &manifest)
	if len(manifest.Contributes.TaskDefinitions) != 1 {
		t.Fatalf("Arandu task definitions = %d, want one", len(manifest.Contributes.TaskDefinitions))
	}
	definition := manifest.Contributes.TaskDefinitions[0]
	if definition.Type != "arandu" || !contains(definition.Required, "task") || !contains(definition.Required, "project") {
		t.Fatalf("Arandu task definition = type %q required %v", definition.Type, definition.Required)
	}
}

func TestTheExtensionResolvesOnlyTheCanonicalSelectedProjectViewBuildTask(t *testing.T) {
	var manifest struct {
		Contributes struct {
			TaskDefinitions []struct {
				Properties map[string]struct {
					Type  string   `json:"type"`
					Enum  []string `json:"enum"`
					Items *struct {
						Type string `json:"type"`
					} `json:"items"`
				} `json:"properties"`
			} `json:"taskDefinitions"`
		} `json:"contributes"`
	}
	readJSON(t, "package.json", &manifest)
	if len(manifest.Contributes.TaskDefinitions) != 1 {
		t.Fatalf("Arandu task definitions = %d, want one", len(manifest.Contributes.TaskDefinitions))
	}
	properties := manifest.Contributes.TaskDefinitions[0].Properties
	if task := properties["task"]; task.Type != "string" || !reflect.DeepEqual(task.Enum, []string{"view-build", "command", "update-aru"}) {
		t.Errorf("task discriminator = type %q enum %v", task.Type, task.Enum)
	}
	for _, property := range []string{"project", "command"} {
		if properties[property].Type != "string" {
			t.Errorf("Arandu task property %q = type %q, want string", property, properties[property].Type)
		}
	}
	if args := properties["args"]; args.Type != "array" || args.Items == nil || args.Items.Type != "string" {
		t.Errorf("Arandu task args = type %q items %#v", args.Type, args.Items)
	}

	raw, err := os.ReadFile(rootPath(t, "src/tasks.ts"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(raw)
	for _, seam := range []string{
		"public async resolveTask(task: vscode.Task): Promise<vscode.Task | undefined>",
		"const definition = task.definition",
		`definition.type !== "arandu"`,
		`definition.task !== "view-build"`,
		"definition.project !== project.key",
		"!vscode.workspace.isTrusted",
		`project.folder.uri.scheme !== "file"`,
		"this.isDevRunning()",
		"this.tasks.isRunning(project.key)",
		"return this.viewBuildTask(project, definition)",
	} {
		if !strings.Contains(source, seam) {
			t.Errorf("fail-closed view-build task resolution does not contain %q", seam)
		}
	}
	if strings.Contains(source, "task.execution") {
		t.Fatal("configured tasks must not supply their own executable or arguments")
	}
}

func TestTheExtensionBlocksAruDevWhileSelectedProjectGoSessionsAreRunning(t *testing.T) {
	debugRaw, err := os.ReadFile(rootPath(t, "src/debug.ts"))
	if err != nil {
		t.Fatal(err)
	}
	debug := string(debugRaw)
	for _, seam := range []string{
		"export class AranduDebugSessions implements vscode.Disposable",
		"private readonly sessions = new Map<string, string>()",
		"vscode.debug.onDidStartDebugSession",
		"vscode.debug.onDidTerminateDebugSession",
		`session.type !== "go"`,
		"session.configuration.cwd",
		"path.normalize(path.resolve(root))",
		"this.sessions.set(session.id",
		"this.sessions.delete(session.id)",
		"public isRunning(project: AranduProject): boolean",
		"this.sessions.clear()",
	} {
		if !strings.Contains(debug, seam) {
			t.Errorf("per-project Go debug-session tracking does not contain %q", seam)
		}
	}

	extensionRaw, err := os.ReadFile(rootPath(t, "src/extension.ts"))
	if err != nil {
		t.Fatal(err)
	}
	extension := string(extensionRaw)
	for _, seam := range []string{
		`import { AranduDebugProvider, AranduDebugSessions, aranduDebugConfiguration } from "./debug"`,
		"private readonly debugSessions: AranduDebugSessions",
		"new AranduDebugSessions(() => this.syncDebugRunning())",
		`"setContext", "arandu.debug.running"`,
		"this.debugSessions,",
		"this.debugSessions.isRunning(project)",
		"vscode.debug.startDebugging(",
		"{ noDebug }",
	} {
		if !strings.Contains(extension, seam) {
			t.Errorf("bilateral aru dev/debug guard does not contain %q", seam)
		}
	}
	start := strings.Index(extension, "private async startDev(): Promise<void>")
	if start < 0 {
		t.Fatal("cannot locate the aru dev command handler")
	}
	end := strings.Index(extension[start:], "\n  private ")
	if end < 0 {
		t.Fatal("cannot isolate the aru dev command handler")
	}
	handler := extension[start : start+end]
	guard := strings.Index(handler, "this.debugSessions.isRunning(project)")
	launch := strings.Index(handler, "vscode.window.createTerminal({")
	if guard < 0 || launch < 0 || guard > launch {
		t.Fatal("aru dev can start without a runtime debug-session guard")
	}

	var manifest struct {
		Contributes struct {
			Commands []struct {
				Command    string `json:"command"`
				Enablement string `json:"enablement"`
			} `json:"commands"`
			Menus map[string][]struct {
				Command string `json:"command"`
				When    string `json:"when"`
			} `json:"menus"`
		} `json:"contributes"`
	}
	readJSON(t, "package.json", &manifest)
	enabled := false
	for _, command := range manifest.Contributes.Commands {
		enabled = enabled || command.Command == "arandu.dev.start" && strings.Contains(command.Enablement, "!arandu.debug.running")
	}
	visible := false
	for _, item := range manifest.Contributes.Menus["view/title"] {
		visible = visible || item.Command == "arandu.dev.start" && strings.Contains(item.When, "!arandu.debug.running")
	}
	if !enabled || !visible {
		t.Fatalf("aru dev UI conflict seam = enabled:%t visible:%t", enabled, visible)
	}
}

func TestTheExtensionKeepsAruTasksUniqueAndSerializedForTheSelectedProject(t *testing.T) {
	raw, err := os.ReadFile(rootPath(t, "src/tasks.ts"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(raw)
	for _, seam := range []string{
		"private readonly tasks: AranduTaskCoordinator",
		"this.tasks.isRunning(project.key)",
		"`Arandu: Build Views (${project.root.fsPath})`",
		`project: project.key`,
	} {
		if !strings.Contains(source, seam) {
			t.Errorf("runtime-bound view-build task does not contain %q", seam)
		}
	}

	extensionRaw, err := os.ReadFile(rootPath(t, "src/extension.ts"))
	if err != nil {
		t.Fatal(err)
	}
	extension := string(extensionRaw)
	if got := strings.Count(extension, "this.taskCoordinator.isRunning(project.key)"); got < 2 {
		t.Fatalf("Run/Debug and aru dev contain %d active-task guards, want at least two", got)
	}
}

func TestTheExtensionWithholdsDynamicDebugAndViewBuildDuringConflictingProcesses(t *testing.T) {
	debugRaw, err := os.ReadFile(rootPath(t, "src/debug.ts"))
	if err != nil {
		t.Fatal(err)
	}
	debug := string(debugRaw)
	for _, seam := range []string{
		"private readonly isDevRunning: () => boolean",
		"private readonly tasks: AranduTaskCoordinator",
		"this.isDevRunning()",
		"this.tasks.isRunning(project.key)",
	} {
		if !strings.Contains(debug, seam) {
			t.Errorf("dynamic debug conflict guard does not contain %q", seam)
		}
	}

	tasksRaw, err := os.ReadFile(rootPath(t, "src/tasks.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(tasksRaw), "this.isDevRunning()") {
		t.Fatal("the visible view-build task remains available while aru dev is running")
	}

	extensionRaw, err := os.ReadFile(rootPath(t, "src/extension.ts"))
	if err != nil {
		t.Fatal(err)
	}
	extension := string(extensionRaw)
	if got := strings.Count(extension, "() => this.devTerminal !== undefined"); got < 3 {
		t.Fatalf("aru dev state reaches %d workflow providers, want commands, debug and view-build", got)
	}
}
