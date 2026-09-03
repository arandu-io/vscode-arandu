import * as path from "node:path";
import { fileURLToPath } from "node:url";
import contract from "./projectGraphContract.json";

export type DiagnosticLevel = "warning" | "error";

export interface ProjectGraphGroup {
  readonly id: string;
  readonly label: string;
  readonly nodeIds: readonly string[];
}

export interface ProjectGraphNode {
  readonly id: string;
  readonly kind: string;
  readonly label: string;
  readonly detail?: string;
  /**
   * Absolute filesystem path inside the trusted project root. The wire format
   * carries a URI, but every consumer receives a path so no caller can be
   * handed a scheme the language server chose.
   */
  readonly file?: string;
  readonly line?: number;
  readonly column?: number;
  readonly level?: DiagnosticLevel;
}

export interface ProjectGraphEdge {
  readonly from: string;
  readonly to: string;
  readonly kind: "contains";
}

export interface ProjectGraph {
  readonly schemaVersion: 1;
  readonly groups: readonly ProjectGraphGroup[];
  readonly nodes: readonly ProjectGraphNode[];
  readonly edges: readonly ProjectGraphEdge[];
}

export class ProjectGraphContractError extends Error {
  public constructor(message: string) {
    super(message);
    this.name = "ProjectGraphContractError";
  }
}

/**
 * parseProjectGraph validates a project graph answered by the language server.
 * trustedRoot is the absolute path of the selected project, and every file a
 * node names must resolve inside it: the answer is untrusted input that reaches
 * editor navigation, so a target outside the project is refused here rather
 * than opened.
 */
export function parseProjectGraph(value: unknown, trustedRoot: string): ProjectGraph {
  if (!path.isAbsolute(trustedRoot)) {
    throw new ProjectGraphContractError("The trusted project root must be an absolute path.");
  }
  const graph = expectRecord(value, "project graph");
  if (graph.schemaVersion !== contract.schemaVersion) {
    throw new ProjectGraphContractError(
      `Unsupported Arandu project graph schema ${String(graph.schemaVersion)}; expected ${contract.schemaVersion}.`,
    );
  }

  const groups = expectArray(graph.groups, "project graph groups").map((raw, index) => {
    const group = expectRecord(raw, `project graph group ${index}`);
    const expected = contract.groups[index];
    const id = expectString(group.id, `project graph group ${index} id`);
    const label = expectString(group.label, `project graph group ${index} label`);
    if (expected === undefined || id !== expected.id || label !== expected.label) {
      throw new ProjectGraphContractError(
        `Unexpected project graph group ${index}: ${id} (${label}).`,
      );
    }
    return {
      id,
      label,
      nodeIds: expectArray(group.nodeIds, `project graph group ${id} nodeIds`).map((nodeID) =>
        expectString(nodeID, `project graph group ${id} node id`),
      ),
    };
  });
  if (groups.length !== contract.groups.length) {
    throw new ProjectGraphContractError(
      `Project graph has ${groups.length} groups; expected ${contract.groups.length}.`,
    );
  }

  const nodes = expectArray(graph.nodes, "project graph nodes").map((raw, index) =>
    parseNode(raw, index, trustedRoot),
  );
  const nodeIDs = new Set<string>();
  for (const node of nodes) {
    if (nodeIDs.has(node.id)) {
      throw new ProjectGraphContractError(`Project graph repeats node ${node.id}.`);
    }
    nodeIDs.add(node.id);
  }
  for (const group of groups) {
    for (const nodeID of group.nodeIds) {
      expectNodeReference(nodeIDs, nodeID, `group ${group.id}`);
    }
  }

  const edges = expectArray(graph.edges, "project graph edges").map((raw, index) => {
    const edge = expectRecord(raw, `project graph edge ${index}`);
    const from = expectString(edge.from, `project graph edge ${index} from`);
    const to = expectString(edge.to, `project graph edge ${index} to`);
    if (edge.kind !== "contains") {
      throw new ProjectGraphContractError(
        `Unsupported project graph edge kind ${String(edge.kind)}; expected contains.`,
      );
    }
    expectNodeReference(nodeIDs, from, `edge ${index} source`);
    expectNodeReference(nodeIDs, to, `edge ${index} target`);
    return { from, to, kind: "contains" as const };
  });

  return { schemaVersion: 1, groups, nodes, edges };
}

function parseNode(raw: unknown, index: number, trustedRoot: string): ProjectGraphNode {
  const node = expectRecord(raw, `project graph node ${index}`);
  const parsed: {
    id: string;
    kind: string;
    label: string;
    detail?: string;
    file?: string;
    line?: number;
    column?: number;
    level?: DiagnosticLevel;
  } = {
    id: expectString(node.id, `project graph node ${index} id`),
    kind: expectString(node.kind, `project graph node ${index} kind`),
    label: expectString(node.label, `project graph node ${index} label`),
  };

  if (node.detail !== undefined && node.detail !== "") {
    parsed.detail = expectString(node.detail, `project graph node ${parsed.id} detail`);
  }
  if (node.file !== undefined && node.file !== "") {
    parsed.file = expectContainedFile(
      node.file,
      trustedRoot,
      `Project graph node ${parsed.id}`,
    );
  }
  if (node.line !== undefined) {
    parsed.line = expectPosition(node.line, `project graph node ${parsed.id} line`);
  }
  if (node.column !== undefined) {
    parsed.column = expectPosition(node.column, `project graph node ${parsed.id} column`);
  }
  if (node.level !== undefined && node.level !== "") {
    if (node.level !== "warning" && node.level !== "error") {
      throw new ProjectGraphContractError(
        `Project graph node ${parsed.id} has unsupported diagnostic level ${String(node.level)}.`,
      );
    }
    parsed.level = node.level;
  }
  return parsed;
}

function expectRecord(value: unknown, label: string): Record<string, unknown> {
  if (typeof value !== "object" || value === null || Array.isArray(value)) {
    throw new ProjectGraphContractError(`${label} must be an object.`);
  }
  return value as Record<string, unknown>;
}

function expectArray(value: unknown, label: string): readonly unknown[] {
  if (!Array.isArray(value)) {
    throw new ProjectGraphContractError(`${label} must be an array.`);
  }
  return value;
}

function expectString(value: unknown, label: string): string {
  if (typeof value !== "string" || value.length === 0) {
    throw new ProjectGraphContractError(`${label} must be a non-empty string.`);
  }
  return value;
}

/**
 * expectContainedFile turns a file URI answered by the language server into a
 * path under trustedRoot. It refuses every other scheme, a remote host, and any
 * traversal — percent-encoded or not — that leaves the project.
 */
function expectContainedFile(value: unknown, trustedRoot: string, label: string): string {
  const uri = expectString(value, `${label} file`);
  let target: string;
  try {
    target = path.resolve(fileURLToPath(uri));
  } catch {
    throw new ProjectGraphContractError(`${label} does not name a local file URI.`);
  }
  const relative = path.relative(path.resolve(trustedRoot), target);
  if (relative === "" || relative === ".." || relative.startsWith(`..${path.sep}`) || path.isAbsolute(relative)) {
    throw new ProjectGraphContractError(`${label} names a file outside the trusted project root.`);
  }
  return target;
}

function expectPosition(value: unknown, label: string): number {
  if (typeof value !== "number" || !Number.isSafeInteger(value) || value < 0) {
    throw new ProjectGraphContractError(`${label} must be a zero-based integer.`);
  }
  return value;
}

function expectNodeReference(nodeIDs: ReadonlySet<string>, nodeID: string, label: string): void {
  if (!nodeIDs.has(nodeID)) {
    throw new ProjectGraphContractError(`${label} references unknown node ${nodeID}.`);
  }
}
