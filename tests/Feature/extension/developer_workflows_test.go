package extension_test

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestTheExtensionDocumentsNativeNavigationAndDeveloperWorkflows(t *testing.T) {
	var manifest struct {
		Description string `json:"description"`
	}
	readJSON(t, "package.json", &manifest)
	for _, phrase := range []string{"Go to Definition", "Run and Debug", "Project Map", "Doctor"} {
		if !strings.Contains(manifest.Description, phrase) {
			t.Errorf("package description does not mention %q: %q", phrase, manifest.Description)
		}
	}

	raw, err := os.ReadFile(rootPath(t, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	readme := string(raw)
	for _, phrase := range []string{
		"Go to Definition (F12)",
		"native Run and Debug",
		"`aru view:build` prelaunch task",
		"code --install-extension arandu-*.vsix",
		"Run and Debug, visible Aru and Homebrew tasks",
	} {
		if !strings.Contains(readme, phrase) {
			t.Errorf("README does not contain %q", phrase)
		}
	}
	if strings.Contains(readme, "arandu-0.1.0.vsix") {
		t.Fatal("README pins an obsolete VSIX filename")
	}
}

func TestTheExtensionRunsReadOnlyAruCommandsAsVisibleSelectedProjectTasks(t *testing.T) {
	var catalog []struct {
		Command          string `json:"command"`
		Risk             string `json:"risk"`
		ConflictsWithDev bool   `json:"conflictsWithDev"`
	}
	readJSON(t, "src/aruCommandCatalog.json", &catalog)
	var got []string
	for _, item := range catalog {
		if item.Risk == "inspect" {
			got = append(got, item.Command)
		}
	}
	want := []string{"migrate:status", "route:list", "doctor"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("read-only Aru commands = %v, want %v", got, want)
	}

	raw, err := os.ReadFile(rootPath(t, "src/aruCommands.ts"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(raw)
	for _, seam := range []string{
		`vscode.commands.registerCommand("arandu.aru.runCommand", () => this.run())`,
		"vscode.window.showQuickPick",
		"const projectKey = this.projects.active?.key",
		"const project = this.projects.active",
		"project?.key !== projectKey",
		"!vscode.workspace.isTrusted",
		"await resolveAruExecutable(project.folder)",
		"new vscode.ProcessExecution(aru.executable, args, { cwd: project.root.fsPath })",
		"await vscode.tasks.executeTask(task)",
	} {
		if !strings.Contains(source, seam) {
			t.Errorf("explicit Aru command task does not contain %q", seam)
		}
	}
	for _, forbidden := range []string{"ShellExecution", "sendText(", "shell: true", "exec(", "spawn("} {
		if strings.Contains(source, forbidden) {
			t.Errorf("explicit Aru command task contains unsafe execution seam %q", forbidden)
		}
	}

	var manifest struct {
		Contributes struct {
			Commands []struct {
				Command    string `json:"command"`
				Title      string `json:"title"`
				Category   string `json:"category"`
				Enablement string `json:"enablement"`
			} `json:"commands"`
			ViewsWelcome []struct {
				View     string `json:"view"`
				Contents string `json:"contents"`
			} `json:"viewsWelcome"`
		} `json:"contributes"`
	}
	readJSON(t, "package.json", &manifest)
	found := 0
	for _, item := range manifest.Contributes.Commands {
		if item.Command != "arandu.aru.runCommand" {
			continue
		}
		found++
		if item.Title != "Run Aru Command…" || item.Category != "Arandu" ||
			item.Enablement != "arandu.project.selected && isWorkspaceTrusted" {
			t.Errorf("Aru command entry = title %q category %q enablement %q", item.Title, item.Category, item.Enablement)
		}
	}
	if found != 1 {
		t.Fatalf("public Run Aru Command entries = %d, want one", found)
	}
	welcome := false
	for _, item := range manifest.Contributes.ViewsWelcome {
		welcome = welcome || item.View == "arandu.development" && strings.Contains(item.Contents, "command:arandu.aru.runCommand")
	}
	if !welcome {
		t.Fatal("Development does not expose the single Aru command picker")
	}
}

func TestTheExtensionConfirmsEveryDatabaseMutationAndBlocksItDuringAruDev(t *testing.T) {
	var catalog []struct {
		Command          string `json:"command"`
		Risk             string `json:"risk"`
		ConflictsWithDev bool   `json:"conflictsWithDev"`
	}
	readJSON(t, "src/aruCommandCatalog.json", &catalog)
	want := map[string]string{
		"migrate":          "confirm",
		"db:seed":          "confirm",
		"migrate:rollback": "destructive",
		"migrate:fresh":    "destructive",
	}
	for command, risk := range want {
		found := false
		for _, item := range catalog {
			found = found || item.Command == command && item.Risk == risk && item.ConflictsWithDev
		}
		if !found {
			t.Errorf("catalog does not classify %s as %s", command, risk)
		}
	}

	raw, err := os.ReadFile(rootPath(t, "src/aruCommands.ts"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(raw)
	for _, seam := range []string{
		"private readonly isDevRunning: () => boolean",
		"selected.conflictsWithDev",
		"if (conflictsWithDev && this.isDevRunning())",
		"private async confirm",
		"project.label",
		"const projectIdentity = project.root.fsPath",
		"vscode.window.showWarningMessage(",
		"{ modal: true }",
		"vscode.window.showInputBox({",
		"value === projectIdentity",
		"typed === projectIdentity",
	} {
		if !strings.Contains(source, seam) {
			t.Errorf("database mutation guard does not contain %q", seam)
		}
	}
	if strings.Contains(source, `"--force"`) {
		t.Fatal("the extension must not bypass Aru's own destructive confirmation with --force")
	}

	extensionRaw, err := os.ReadFile(rootPath(t, "src/extension.ts"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(extensionRaw)
	if !strings.Contains(text, "new AruCommandManager(") ||
		!strings.Contains(text, "() => this.devTerminal !== undefined,") ||
		!strings.Contains(text, "this.taskCoordinator,") {
		t.Fatal("database mutations are not bound to the active aru dev process")
	}
}

func TestTheExtensionRequiresTheFullRootWhenProjectLabelsCollide(t *testing.T) {
	projects := []struct {
		label string
		root  string
	}{
		{label: "shop", root: "/workspace/one/shop"},
		{label: "shop", root: "/workspace/two/shop"},
	}
	if projects[0].label != projects[1].label || projects[0].root == projects[1].root {
		t.Fatal("collision fixture must have one basename and two unique roots")
	}

	raw, err := os.ReadFile(rootPath(t, "src/aruCommands.ts"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(raw)
	for _, seam := range []string{
		"private async confirm(risk: string, command: string, project: AranduProject)",
		"const projectIdentity = project.root.fsPath",
		"Type the full project path ${projectIdentity}",
		"project.label",
		"placeHolder: projectIdentity",
		"value === projectIdentity",
		"typed === projectIdentity",
	} {
		if !strings.Contains(source, seam) {
			t.Errorf("unique destructive confirmation does not contain %q", seam)
		}
	}
	for _, ambiguous := range []string{"typed === projectLabel", "value === projectLabel"} {
		if strings.Contains(source, ambiguous) {
			t.Errorf("destructive confirmation still trusts duplicate basename through %q", ambiguous)
		}
	}
}

func TestTheExtensionCollectsGeneratorArgumentsThroughStructuredPrompts(t *testing.T) {
	var catalog []struct {
		Command string `json:"command"`
		Risk    string `json:"risk"`
	}
	readJSON(t, "src/aruCommandCatalog.json", &catalog)
	var got []string
	for _, item := range catalog {
		if item.Risk == "generator" {
			got = append(got, item.Command)
		}
	}
	want := []string{"make:controller", "make:migration", "make:seeder", "make:model", "make:module"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("structured generators = %v, want %v", got, want)
	}

	raw, err := os.ReadFile(rootPath(t, "src/aruCommands.ts"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(raw)
	for _, seam := range []string{
		"private async generatorArgs(command: string)",
		`case "make:controller"`,
		`case "make:migration"`,
		`case "make:seeder"`,
		`case "make:model"`,
		`case "make:module"`,
		"private async requiredInput",
		"vscode.window.showInputBox({",
		"canPickMany: true",
		`"--fields", fields`,
		`"--dry-run"`,
		"new vscode.ProcessExecution(aru.executable, args",
	} {
		if !strings.Contains(source, seam) {
			t.Errorf("structured generator workflow does not contain %q", seam)
		}
	}
	if strings.Contains(source, `"--force"`) {
		t.Fatal("generator prompts must not offer overwrite bypasses")
	}
	if got := strings.Count(source, "await this.execute("); got != 1 {
		t.Fatalf("Aru picker starts %d tasks, want one explicit task per invocation", got)
	}
}

func TestTheExtensionSerializesAruTasksPerProjectUntilVSCodeReportsCompletion(t *testing.T) {
	raw, err := os.ReadFile(rootPath(t, "src/taskCoordinator.ts"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(raw)
	for _, seam := range []string{
		"vscode.tasks.onDidStartTask",
		"vscode.tasks.onDidEndTaskProcess",
		"vscode.tasks.onDidEndTask",
		"private readonly reservations = new Set<string>()",
		"public reserve(projectKey: string): boolean",
		"public isRunning(projectKey: string): boolean",
		"this.active.get(projectKey)",
	} {
		if !strings.Contains(source, seam) {
			t.Errorf("per-project Aru task coordinator does not contain %q", seam)
		}
	}

	commandsRaw, err := os.ReadFile(rootPath(t, "src/aruCommands.ts"))
	if err != nil {
		t.Fatal(err)
	}
	commands := string(commandsRaw)
	reserve := strings.Index(commands, "this.tasks.reserve(project.key)")
	process := strings.Index(commands, "new vscode.ProcessExecution(")
	if reserve < 0 || process < 0 || reserve > process {
		t.Fatal("an Aru command can start without reserving the selected project")
	}
	for _, seam := range []string{
		"this.tasks.bind(project.key, execution)",
		"this.tasks.release(project.key)",
	} {
		if !strings.Contains(commands, seam) {
			t.Errorf("Aru command lifecycle does not contain %q", seam)
		}
	}
}

func TestTheExtensionModelsAruDevConflictSeparatelyFromCommandRisk(t *testing.T) {
	var catalog []struct {
		Command          string `json:"command"`
		Risk             string `json:"risk"`
		ConflictsWithDev *bool  `json:"conflictsWithDev"`
	}
	readJSON(t, "src/aruCommandCatalog.json", &catalog)
	want := map[string]bool{
		"migrate:status": true,
		"route:list":     true,
		"doctor":         false,
	}
	for command, conflict := range want {
		found := false
		for _, item := range catalog {
			if item.Command != command {
				continue
			}
			found = true
			if item.Risk != "inspect" || item.ConflictsWithDev == nil || *item.ConflictsWithDev != conflict {
				t.Errorf("%s = risk %q conflictsWithDev %v", command, item.Risk, item.ConflictsWithDev)
			}
		}
		if !found {
			t.Errorf("catalog does not contain %s", command)
		}
	}

	raw, err := os.ReadFile(rootPath(t, "src/aruCommands.ts"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(raw)
	for _, seam := range []string{
		"readonly conflictsWithDev: boolean",
		"conflictsWithDev: item.conflictsWithDev",
		"selected.conflictsWithDev",
		"if (conflictsWithDev && this.isDevRunning())",
	} {
		if !strings.Contains(source, seam) {
			t.Errorf("aru dev conflict model does not contain %q", seam)
		}
	}
}
