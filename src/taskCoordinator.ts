import * as vscode from "vscode";

export class AranduTaskCoordinator implements vscode.Disposable {
  private readonly active = new Map<string, Set<vscode.TaskExecution>>();
  private readonly reservations = new Set<string>();
  private readonly disposables: vscode.Disposable[];

  public constructor() {
    this.disposables = [
      vscode.tasks.onDidStartTask((event) => this.track(event.execution)),
      vscode.tasks.onDidEndTaskProcess((event) => this.finish(event.execution)),
      vscode.tasks.onDidEndTask((event) => this.finish(event.execution)),
    ];
  }

  public dispose(): void {
    for (const disposable of this.disposables.splice(0)) {
      disposable.dispose();
    }
    this.active.clear();
    this.reservations.clear();
  }

  public reserve(projectKey: string): boolean {
    if (this.isRunning(projectKey)) {
      return false;
    }
    this.reservations.add(projectKey);
    return true;
  }

  public bind(projectKey: string, execution: vscode.TaskExecution): void {
    this.reservations.delete(projectKey);
    this.track(execution);
  }

  public release(projectKey: string): void {
    this.reservations.delete(projectKey);
  }

  public isRunning(projectKey: string): boolean {
    return this.reservations.has(projectKey) || (this.active.get(projectKey)?.size ?? 0) > 0;
  }

  private track(execution: vscode.TaskExecution): void {
    const projectKey = aranduTaskProject(execution);
    if (projectKey === undefined) {
      return;
    }
    const executions = this.active.get(projectKey) ?? new Set<vscode.TaskExecution>();
    executions.add(execution);
    this.active.set(projectKey, executions);
  }

  private finish(execution: vscode.TaskExecution): void {
    const projectKey = aranduTaskProject(execution);
    if (projectKey === undefined) {
      return;
    }
    const executions = this.active.get(projectKey);
    executions?.delete(execution);
    if (executions?.size === 0) {
      this.active.delete(projectKey);
    }
  }
}

function aranduTaskProject(execution: vscode.TaskExecution): string | undefined {
  const definition = execution.task.definition;
  return definition.type === "arandu" && typeof definition.project === "string"
    ? definition.project
    : undefined;
}
