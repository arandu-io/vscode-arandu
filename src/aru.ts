import { execFile } from "node:child_process";
import { constants } from "node:fs";
import { access, stat } from "node:fs/promises";
import * as path from "node:path";
import * as vscode from "vscode";
import adapterContract from "./adapterContract.json";
import { isNewerStableVersion, parseStableVersion } from "./semver";
import updateContract from "./updateContract.json";

export interface AruResolution {
  readonly executable: string;
  readonly source: string;
  readonly managedByHomebrew: boolean;
  readonly version: string;
}

/**
 * The oldest Aru that answers the project graph request this extension sends.
 * An older one starts, reports no graph, and leaves the editor blaming itself.
 */
const minimumAruVersion = "v0.36.0";

/** Aru identifies itself as "aru <version>"; nothing else may be executed as Aru. */
const identityPattern = /^aru\s+(\S+)$/;

/**
 * resolveAruExecutable answers the Aru this workspace may run. Every caller
 * executes what it returns, so the workspace has to be trusted and the
 * candidate has to prove it is a supported Aru before it is handed over.
 */
export async function resolveAruExecutable(folder: vscode.WorkspaceFolder): Promise<AruResolution> {
  if (adapterContract.trustedWorkspacesOnly && !vscode.workspace.isTrusted) {
    throw new Error("Trust this workspace before running Aru.");
  }
  const configured = vscode.workspace
    .getConfiguration("arandu", folder.uri)
    .get<string>("aru.path", "")
    .trim();
  if (configured !== "") {
    if (!path.isAbsolute(configured)) {
      throw new Error("arandu.aru.path must be an absolute path.");
    }
    if (!(await isExecutable(configured))) {
      throw new Error(`The configured Aru executable is not executable: ${configured}`);
    }
    return {
      executable: configured,
      source: adapterContract.aruPathOrder[0],
      managedByHomebrew: isHomebrewManagedAru(configured),
      version: await verifyAru(configured),
    };
  }

  const candidates: Array<{ executable: string; source: string }> = [];
  for (const directory of (process.env.PATH ?? "").split(path.delimiter)) {
    if (directory !== "") {
      candidates.push({ executable: path.join(directory, executableName()), source: adapterContract.aruPathOrder[1] });
    }
  }
  candidates.push(
    { executable: adapterContract.aruPathOrder[2], source: "Homebrew Apple Silicon" },
    { executable: adapterContract.aruPathOrder[3], source: "Homebrew Intel" },
  );

  const seen = new Set<string>();
  for (const candidate of candidates) {
    if (!seen.has(candidate.executable) && (await isExecutable(candidate.executable))) {
      return {
        ...candidate,
        managedByHomebrew: isHomebrewManagedAru(candidate.executable),
        version: await verifyAru(candidate.executable),
      };
    }
    seen.add(candidate.executable);
  }
  throw new Error(
    "Aru was not found in arandu.aru.path, PATH, /opt/homebrew/bin/aru, or /usr/local/bin/aru. Install it with Homebrew or configure its absolute path.",
  );
}

/**
 * verifyAru asks a candidate who it is and answers the version it proved.
 * Being executable and being named aru say nothing about what will be
 * spawned in the project directory, so the handshake happens first.
 */
async function verifyAru(executable: string): Promise<string> {
  const reported = await runAruVersion(executable);
  const identity = identityPattern.exec(reported);
  if (identity?.[1] === undefined) {
    throw new Error(`${executable} did not identify itself as Aru.`);
  }
  const version = parseStableVersion(identity[1]);
  if (version === undefined) {
    throw new Error(`${executable} reported the unreadable Aru version ${JSON.stringify(reported)}.`);
  }
  if (isNewerStableVersion(minimumAruVersion, version.text)) {
    throw new Error(
      `Aru ${version.text} at ${executable} is older than ${minimumAruVersion}, which this extension requires.`,
    );
  }
  return version.text;
}

function runAruVersion(executable: string): Promise<string> {
  return new Promise((resolve, reject) => {
    execFile(executable, ["version"], {
      encoding: "utf8",
      timeout: updateContract.versionTimeoutMilliseconds,
      windowsHide: true,
    }, (error, stdout) => {
      if (error !== null) {
        reject(new Error(`${executable} did not answer the Aru version handshake.`));
        return;
      }
      resolve(stdout.trim());
    });
  });
}

export async function resolveHomebrewExecutable(): Promise<{ readonly executable: string; readonly source: string }> {
  const candidates: Array<{ readonly executable: string; readonly source: string }> = [];
  for (const directory of (process.env.PATH ?? "").split(path.delimiter)) {
    if (directory !== "") {
      candidates.push({ executable: path.join(directory, "brew"), source: updateContract.brewPathOrder[0] });
    }
  }
  for (const executable of updateContract.brewPathOrder.slice(1)) {
    candidates.push({ executable, source: executable });
  }

  const seen = new Set<string>();
  for (const candidate of candidates) {
    if (!seen.has(candidate.executable) && (await isExecutable(candidate.executable))) {
      return candidate;
    }
    seen.add(candidate.executable);
  }
  throw new Error("Homebrew was not found in PATH, /opt/homebrew/bin/brew, or /usr/local/bin/brew.");
}

function isHomebrewManagedAru(executable: string): boolean {
  const normalized = path.normalize(executable);
  return adapterContract.aruPathOrder
    .slice(2)
    .some((candidate) => path.normalize(candidate) === normalized);
}

async function isExecutable(candidate: string): Promise<boolean> {
  try {
    await access(candidate, constants.X_OK);
    return (await stat(candidate)).isFile();
  } catch {
    return false;
  }
}

function executableName(): string {
  return process.platform === "win32" ? "aru.exe" : "aru";
}
