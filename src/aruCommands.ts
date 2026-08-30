import * as vscode from "vscode";
import { resolveAruExecutable } from "./aru";
import catalog from "./aruCommandCatalog.json";
import type { AranduProject, AranduProjects } from "./projects";
import type { AranduTaskCoordinator } from "./taskCoordinator";

interface AruCommandPick extends vscode.QuickPickItem {
  readonly command: string;
  readonly risk: string;
  readonly conflictsWithDev: boolean;
}

interface FlagPick extends vscode.QuickPickItem {
  readonly flag: string;
}

export class AruCommandManager implements vscode.Disposable {
  private readonly command: vscode.Disposable;

  public constructor(
    private readonly projects: AranduProjects,
    private readonly isDevRunning: () => boolean,
    private readonly tasks: AranduTaskCoordinator,
  ) {
    this.command = vscode.commands.registerCommand("arandu.aru.runCommand", () => this.run());
  }

  public dispose(): void {
    this.command.dispose();
  }

  private async run(): Promise<void> {
    const projectKey = this.projects.active?.key;
    if (projectKey === undefined) {
      await vscode.window.showErrorMessage("Select an Arandu filesystem project before running an Aru command.");
      return;
    }
    if (!vscode.workspace.isTrusted) {
      await vscode.window.showErrorMessage("Trust this workspace before running an Aru command.");
      return;
    }
    const items: AruCommandPick[] = catalog.map((item) => ({
      label: item.label,
      description: item.command,
      detail: item.description,
      command: item.command,
      risk: item.risk,
      conflictsWithDev: item.conflictsWithDev,
    }));
    const selected = await vscode.window.showQuickPick(items, {
      title: "Run Aru Command",
      placeHolder: "Choose an explicit command for the selected project",
      matchOnDescription: true,
      matchOnDetail: true,
    });
    if (selected === undefined) {
      return;
    }
    const args = selected.risk === "generator"
      ? await this.generatorArgs(selected.command)
      : [selected.command];
    if (args === undefined) {
      return;
    }
    const project = this.projects.active;
    if (project?.key !== projectKey || !(await this.confirm(selected.risk, selected.command, project))) {
      return;
    }
    await this.execute(projectKey, args, selected.conflictsWithDev);
  }

  private async generatorArgs(command: string): Promise<string[] | undefined> {
    switch (command) {
      case "make:controller": {
        const name = await this.requiredInput("Controller name", "Name the controller to create.", "InvoiceController");
        if (name === undefined) {
          return undefined;
        }
        const kind = await vscode.window.showQuickPick<FlagPick>([
          { label: "Plain", description: "Write one empty controller.", flag: "" },
          { label: "Resource", description: "Write the seven resource actions.", flag: "--resource" },
          { label: "Invokable", description: "Write one Handle action.", flag: "--invokable" },
        ], { title: "Controller kind", placeHolder: "Choose one controller shape" });
        if (kind === undefined) {
          return undefined;
        }
        return [command, name, ...(kind.flag === "" ? [] : [kind.flag])];
      }
      case "make:migration": {
        const name = await this.requiredInput("Migration name", "Use lowercase snake_case.", "create_invoices_table");
        if (name === undefined) {
          return undefined;
        }
        const fields = await this.requiredInput("Migration fields", "Enter comma-separated name:type fields.", "reference:string!u,total:money");
        if (fields === undefined) {
          return undefined;
        }
        const target = await vscode.window.showQuickPick<FlagPick>([
          { label: "Create table", description: "Create a new table.", flag: "--create" },
          { label: "Alter table", description: "Add nullable columns to an existing table.", flag: "--table" },
        ], { title: "Migration target", placeHolder: "Choose whether the table is new or existing" });
        if (target === undefined) {
          return undefined;
        }
        const table = await this.requiredInput("Table name", "Name the migration's table.", "invoices");
        if (table === undefined) {
          return undefined;
        }
        const flags = await this.optionFlags("Migration options", [
          { label: "Tenant scoped", description: "Compose keys with tenant_id.", flag: "--tenant" },
          { label: "Preview only", description: "Print the generated file without writing it.", flag: "--dry-run" },
        ]);
        return flags === undefined ? undefined : [command, name, target.flag, table, "--fields", fields, ...flags];
      }
      case "make:seeder": {
        const name = await this.requiredInput("Seeder name", "Name the seeder to create.", "InvoiceSeeder");
        if (name === undefined) {
          return undefined;
        }
        const flags = await this.optionFlags("Seeder options", [
          { label: "Preview only", description: "Print the generated file without writing it.", flag: "--dry-run" },
        ]);
        return flags === undefined ? undefined : [command, name, ...flags];
      }
      case "make:model": {
        const name = await this.requiredInput("Model name", "Name the model to create.", "Invoice");
        if (name === undefined) {
          return undefined;
        }
        const fields = await this.requiredInput("Model fields", "Enter comma-separated name:type fields.", "reference:string!u,total:money");
        if (fields === undefined) {
          return undefined;
        }
        const selectedFlags = await this.optionFlags("Model options", [
          { label: "Tenant scoped", flag: "--tenant" },
          { label: "Migration", flag: "--migration" },
          { label: "Factory", flag: "--factory" },
          { label: "Seeder", flag: "--seed" },
          { label: "Policy", flag: "--policy" },
          { label: "Requests", flag: "--requests" },
          { label: "All data parts", description: "Migration, factory, seeder, policy and request.", flag: "--all" },
          { label: "Preview only", description: "Print generated files without writing them.", flag: "--dry-run" },
        ]);
        if (selectedFlags === undefined) {
          return undefined;
        }
        const flags = selectedFlags.includes("--all")
          ? selectedFlags.filter((flag) => !["--migration", "--factory", "--seed", "--policy", "--requests"].includes(flag))
          : selectedFlags;
        return [command, name, "--fields", fields, ...flags];
      }
      case "make:module": {
        const name = await this.requiredInput("Module name", "Use the entity name in snake_case.", "invoice");
        if (name === undefined) {
          return undefined;
        }
        const fields = await this.requiredInput("Module fields", "Enter comma-separated name:type fields.", "reference:string!u,total:money");
        if (fields === undefined) {
          return undefined;
        }
        const flags = await this.optionFlags("Module options", [
          { label: "Tenant scoped", description: "Scope every query by the tenant in the Grant.", flag: "--tenant" },
          { label: "Preview only", description: "Print generated files without writing them.", flag: "--dry-run" },
        ]);
        return flags === undefined ? undefined : [command, name, "--fields", fields, ...flags];
      }
      default:
        return undefined;
    }
  }

  private async requiredInput(title: string, prompt: string, placeHolder: string): Promise<string | undefined> {
    const value = await vscode.window.showInputBox({
      title,
      prompt,
      placeHolder,
      ignoreFocusOut: true,
      validateInput: (candidate) => candidate.trim() === "" ? "A value is required." : undefined,
    });
    return value?.trim();
  }

  private async optionFlags(title: string, options: readonly FlagPick[]): Promise<string[] | undefined> {
    const selected = await vscode.window.showQuickPick<FlagPick>(options, {
      title,
      placeHolder: "Choose zero or more options, then press Enter",
      canPickMany: true,
    });
    return selected?.map((item) => item.flag);
  }

  private async confirm(risk: string, command: string, project: AranduProject): Promise<boolean> {
    if (risk === "inspect" || risk === "generator") {
      return true;
    }
    if (risk === "confirm") {
      const action = await vscode.window.showWarningMessage(
        `Run aru ${command} in ${project.label}? This command writes to the database.`,
        { modal: true },
        "Run",
      );
      return action === "Run";
    }
    const projectIdentity = project.root.fsPath;
    const typed = await vscode.window.showInputBox({
      title: `Confirm aru ${command} in ${project.label}`,
      prompt: `Type the full project path ${projectIdentity} to confirm this destructive database command for ${project.label}.`,
      placeHolder: projectIdentity,
      ignoreFocusOut: true,
      validateInput: (value) => value === projectIdentity ? undefined : `Type ${projectIdentity} exactly to continue.`,
    });
    return typed === projectIdentity;
  }

  private async execute(projectKey: string, args: string[], conflictsWithDev: boolean): Promise<void> {
    const project = this.projects.active;
    if (project?.key !== projectKey) {
      await vscode.window.showWarningMessage("The selected Arandu project changed. Choose the Aru command again.");
      return;
    }
    if (!vscode.workspace.isTrusted || project.folder.uri.scheme !== "file") {
      await vscode.window.showErrorMessage("Aru commands require a trusted project on the local filesystem.");
      return;
    }
    if (conflictsWithDev && this.isDevRunning()) {
      await vscode.window.showWarningMessage("Stop aru dev before running this Aru command for the selected project.");
      return;
    }
    if (!this.tasks.reserve(project.key)) {
      await vscode.window.showInformationMessage("Another Aru task is already running for the selected project.");
      return;
    }
    let bound = false;
    try {
      const aru = await resolveAruExecutable(project.folder);
      const task = new vscode.Task(
        { type: "arandu", task: "command", command: args[0], args, project: project.key },
        project.folder,
        `Aru: ${args.join(" ")} (${project.root.fsPath})`,
        "Arandu",
        new vscode.ProcessExecution(aru.executable, args, { cwd: project.root.fsPath }),
      );
      task.presentationOptions = {
        clear: true,
        echo: true,
        focus: true,
        panel: vscode.TaskPanelKind.Dedicated,
        reveal: vscode.TaskRevealKind.Always,
        showReuseMessage: false,
      };
      const execution = await vscode.tasks.executeTask(task);
      this.tasks.bind(project.key, execution);
      bound = true;
    } catch (error: unknown) {
      await vscode.window.showErrorMessage(`Cannot run the Aru command: ${errorMessage(error)}`);
    } finally {
      if (!bound) {
        this.tasks.release(project.key);
      }
    }
  }
}

function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}
