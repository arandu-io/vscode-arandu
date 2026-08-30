import * as path from "node:path";
import * as vscode from "vscode";
import type { AranduProjects } from "./projects";
import type { AranduProject } from "./projects";
import { aranduViewBuildTaskName } from "./tasks";
import type { AranduTaskCoordinator } from "./taskCoordinator";

export function aranduDebugConfiguration(project: AranduProject): vscode.DebugConfiguration {
  return {
    name: `Arandu: Debug ${project.label}`,
    type: "go",
    request: "launch",
    mode: "debug",
    program: project.root.fsPath,
    cwd: project.root.fsPath,
    preLaunchTask: aranduViewBuildTaskName(project),
  };
}

export class AranduDebugProvider implements vscode.DebugConfigurationProvider {
  public constructor(
    private readonly projects: AranduProjects,
    private readonly isDevRunning: () => boolean,
    private readonly tasks: AranduTaskCoordinator,
  ) {}

  public provideDebugConfigurations(): vscode.DebugConfiguration[] {
    const project = this.projects.active;
    if (project === undefined || !vscode.workspace.isTrusted || project.folder.uri.scheme !== "file" ||
      this.isDevRunning() || this.tasks.isRunning(project.key)) {
      return [];
    }
    return [aranduDebugConfiguration(project)];
  }
}

export class AranduDebugSessions implements vscode.Disposable {
  private readonly sessions = new Map<string, string>();
  private readonly disposables: vscode.Disposable[];

  public constructor(private readonly changed: () => void) {
    this.disposables = [
      vscode.debug.onDidStartDebugSession((session) => this.started(session)),
      vscode.debug.onDidTerminateDebugSession((session) => this.terminated(session)),
    ];
    const active = vscode.debug.activeDebugSession;
    const root = active === undefined ? undefined : debugSessionRoot(active);
    if (active !== undefined && root !== undefined) {
      this.sessions.set(active.id, root);
    }
  }

  public isRunning(project: AranduProject): boolean {
    const root = normalizeRoot(project.root.fsPath);
    return [...this.sessions.values()].some((candidate) => candidate === root);
  }

  public dispose(): void {
    for (const disposable of this.disposables.splice(0)) {
      disposable.dispose();
    }
    this.sessions.clear();
    this.changed();
  }

  private started(session: vscode.DebugSession): void {
    const root = debugSessionRoot(session);
    if (root === undefined) {
      return;
    }
    this.sessions.set(session.id, root);
    this.changed();
  }

  private terminated(session: vscode.DebugSession): void {
    if (this.sessions.delete(session.id)) {
      this.changed();
    }
  }
}

function debugSessionRoot(session: vscode.DebugSession): string | undefined {
  if (session.type !== "go") {
    return undefined;
  }
  const cwd = session.configuration.cwd;
  if (typeof cwd === "string" && path.isAbsolute(cwd)) {
    return normalizeRoot(cwd);
  }
  const folder = session.workspaceFolder;
  if (folder?.uri.scheme !== "file") {
    return undefined;
  }
  if (typeof cwd === "string" && cwd !== "") {
    return normalizeRoot(path.resolve(folder.uri.fsPath, cwd));
  }
  return normalizeRoot(folder.uri.fsPath);
}

function normalizeRoot(root: string): string {
  const normalized = path.normalize(path.resolve(root));
  return process.platform === "win32" ? normalized.toLowerCase() : normalized;
}
