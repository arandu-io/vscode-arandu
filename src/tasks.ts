import * as vscode from "vscode";
import { resolveAruExecutable } from "./aru";
import type { AranduProject, AranduProjects } from "./projects";
import type { AranduTaskCoordinator } from "./taskCoordinator";

export function aranduViewBuildTaskName(project: AranduProject): string {
  return `Arandu: Build Views (${project.root.fsPath})`;
}

export class AranduTaskProvider implements vscode.TaskProvider {
  public constructor(
    private readonly projects: AranduProjects,
    private readonly tasks: AranduTaskCoordinator,
    private readonly isDevRunning: () => boolean,
  ) {}

  public async provideTasks(): Promise<vscode.Task[]> {
    const project = this.projects.active;
    if (project === undefined || !vscode.workspace.isTrusted || project.folder.uri.scheme !== "file" ||
      this.isDevRunning() || this.tasks.isRunning(project.key)) {
      return [];
    }
    return [await this.viewBuildTask(project, {
      type: "arandu",
      task: "view-build",
      project: project.key,
    })];
  }

  public async resolveTask(task: vscode.Task): Promise<vscode.Task | undefined> {
    const project = this.projects.active;
    const definition = task.definition;
    if (definition.type !== "arandu" || definition.task !== "view-build" || project === undefined ||
      definition.project !== project.key || !vscode.workspace.isTrusted || project.folder.uri.scheme !== "file" ||
      this.isDevRunning() || this.tasks.isRunning(project.key)) {
      return undefined;
    }
    return this.viewBuildTask(project, definition);
  }

  private async viewBuildTask(
    project: AranduProject,
    definition: vscode.TaskDefinition,
  ): Promise<vscode.Task> {
    const aru = await resolveAruExecutable(project.folder);
    const task = new vscode.Task(
      definition,
      project.folder,
      aranduViewBuildTaskName(project),
      "Arandu",
      new vscode.ProcessExecution(aru.executable, ["view:build"], { cwd: project.root.fsPath }),
    );
    task.group = vscode.TaskGroup.Build;
    task.presentationOptions = {
      clear: true,
      echo: true,
      focus: false,
      panel: vscode.TaskPanelKind.Dedicated,
      reveal: vscode.TaskRevealKind.Always,
      showReuseMessage: false,
    };
    return task;
  }
}
