import { execFile } from "node:child_process";
import { existsSync, readFileSync } from "node:fs";
import { basename, join } from "node:path";
import type { AuditLog } from "./audit.ts";
import { listFiles, readFile, writeFile } from "./sandbox.ts";
import type { ToolDef } from "./types.ts";

/** ISI tool registry. Every handler does real work against the local project
 *  directory (sandboxed, secret paths off-limits). No stubs: if a capability
 *  is not configured (e.g. no test command), the tool says so explicitly. */
export interface ToolsConfig {
  projectRoot: string;
  projectName: string;
  audit: AuditLog;
  testArgv?: string[];   // e.g. ["npm","test"]; must also be on COS allowlist
  buildArgv?: string[];  // e.g. ["npm","run","build"]
  /** Injected by the server so cos.evaluate runs the real gate. */
  cosEvaluate?: (tool: string, args: Record<string, unknown>, principal: import("./types.ts").Principal) => { allow: boolean; reason: string };
}
const obj = (props: Record<string, unknown>, required: string[] = []): Record<string, unknown> =>
  ({ type: "object", properties: props, required, additionalProperties: false });
const str = { type: "string" };

function runArgv(argv: string[], cwd: string, timeoutMs = 120_000): Promise<{ code: number; stdout: string; stderr: string }> {
  return new Promise((resolvePromise) => {
    execFile(argv[0], argv.slice(1), { cwd, timeout: timeoutMs, shell: false, maxBuffer: 1_048_576 },
      (err, stdout, stderr) => {
        const code = err && typeof (err as { code?: unknown }).code === "number" ? (err as { code: number }).code : err ? 1 : 0;
        resolvePromise({ code, stdout: String(stdout).slice(-8000), stderr: String(stderr).slice(-8000) });
      });
  });
}

interface Task { id: string; title: string; status: "open" | "done"; createdBy: string; createdAt: string; }
function loadTasks(root: string): Task[] {
  const p = join(root, ".isi", "tasks.json");
  if (!existsSync(p)) return [];
  const parsed = JSON.parse(readFileSync(p, "utf8")) as unknown;
  if (!Array.isArray(parsed)) throw new Error(".isi/tasks.json is corrupt (not an array)");
  return parsed as Task[];
}
function saveTasks(root: string, tasks: Task[]): void {
  writeFile(root, ".isi/tasks.json", JSON.stringify(tasks, null, 2) + "\n");
}

export function buildTools(cfg: ToolsConfig): ToolDef[] {
  const root = cfg.projectRoot;
  return [
    {
      name: "project.info", scope: "isi:read",
      description: "Project name, top-level files, package scripts if present.",
      inputSchema: obj({}),
      handler: async () => {
        let scripts: Record<string, string> = {};
        const pkgPath = join(root, "package.json");
        if (existsSync(pkgPath)) {
          const pkg = JSON.parse(readFileSync(pkgPath, "utf8")) as { scripts?: Record<string, string> };
          scripts = pkg.scripts ?? {};
        }
        return { name: cfg.projectName, root: basename(root), files: listFiles(root, ".", 100), scripts };
      },
    },
    {
      name: "files.list", scope: "isi:read",
      description: "List files under a project-relative path (secret files excluded).",
      inputSchema: obj({ path: str }),
      handler: async (a) => ({ files: listFiles(root, typeof a["path"] === "string" ? a["path"] : ".") }),
    },
    {
      name: "files.read", scope: "isi:read",
      description: "Read a UTF-8 file inside the project sandbox.",
      inputSchema: obj({ path: str }, ["path"]),
      handler: async (a) => ({ path: a["path"], content: readFile(root, String(a["path"])) }),
    },
    {
      name: "files.write", scope: "isi:write",
      description: "Write a UTF-8 file inside the project sandbox (additive; secret paths denied by COS).",
      inputSchema: obj({ path: str, content: str }, ["path", "content"]),
      handler: async (a) => writeFile(root, String(a["path"]), String(a["content"])),
    },
    {
      name: "tasks.list", scope: "isi:read",
      description: "List ISI tasks stored in .isi/tasks.json.",
      inputSchema: obj({}),
      handler: async () => ({ tasks: loadTasks(root) }),
    },
    {
      name: "tasks.add", scope: "isi:write",
      description: "Add a task to .isi/tasks.json.",
      inputSchema: obj({ title: str }, ["title"]),
      handler: async (a, ctx) => {
        const tasks = loadTasks(root);
        const task: Task = {
          id: `task-${Date.now().toString(36)}-${tasks.length}`,
          title: String(a["title"]), status: "open",
          createdBy: ctx.principal.userId, createdAt: new Date().toISOString(),
        };
        tasks.push(task); saveTasks(root, tasks);
        return { task };
      },
    },
    {
      name: "tasks.complete", scope: "isi:write",
      description: "Mark a task done by id.",
      inputSchema: obj({ id: str }, ["id"]),
      handler: async (a) => {
        const tasks = loadTasks(root);
        const t = tasks.find((x) => x.id === a["id"]);
        if (!t) throw new Error(`no such task: ${String(a["id"])}`);
        t.status = "done"; saveTasks(root, tasks);
        return { task: t };
      },
    },
    {
      name: "sandbox.run", scope: "isi:exec",
      description: "Run an allowlisted command (argv array, no shell) inside the project directory.",
      inputSchema: obj({ argv: { type: "array", items: str, minItems: 1 } }, ["argv"]),
      handler: async (a) => runArgv(a["argv"] as string[], root),
    },
    {
      name: "tests.run", scope: "isi:exec",
      description: "Run the project's configured test command.",
      inputSchema: obj({}),
      handler: async () => {
        if (!cfg.testArgv) throw new Error("no test command configured for this project (set testArgv)");
        return runArgv(cfg.testArgv, root);
      },
    },
    {
      name: "agents.list", scope: "isi:read",
      description: "ISI agent roles available to this project (CrewAI planning, Swarm routing, AutoGen verification). Intelligence is supplied by the connected Claude/ChatGPT subscription; agents here are governed roles, not API-key calls.",
      inputSchema: obj({}),
      handler: async () => ({
        agents: [
          { id: "planner", framework: "CrewAI", role: "planning and collaboration" },
          { id: "router", framework: "Swarm", role: "routing and handoffs" },
          { id: "verifier", framework: "AutoGen", role: "discussion and verification" },
        ],
        note: "No cloud API keys are used; the connected model supplies intelligence under the user's own subscription.",
      }),
    },
    {
      name: "verification.run", scope: "isi:read",
      description: "Verify audit chain integrity and sandbox invariants.",
      inputSchema: obj({}),
      handler: async () => ({ audit: cfg.audit.verify(), project: cfg.projectName }),
    },
    {
      name: "cos.evaluate", scope: "isi:read",
      description: "Ask COS whether an action would be allowed, without executing it.",
      inputSchema: obj({ tool: str, argv: { type: "array", items: str }, path: str }, ["tool"]),
      handler: async (a, ctx) => {
        if (!cfg.cosEvaluate) throw new Error("COS evaluator not wired by host server");
        return cfg.cosEvaluate(String(a["tool"]), a, ctx.principal);
      },
    },
    {
      name: "audit.list", scope: "isi:admin",
      description: "Recent audit entries (admin scope).",
      inputSchema: obj({ limit: { type: "integer", minimum: 1, maximum: 500 } }),
      handler: async (a) => ({ entries: cfg.audit.list(typeof a["limit"] === "number" ? a["limit"] : 50) }),
    },
    {
      name: "audit.verify", scope: "isi:read",
      description: "Verify the hash-chained audit log end to end.",
      inputSchema: obj({}),
      handler: async () => cfg.audit.verify(),
    },
    {
      name: "build.status", scope: "isi:read",
      description: "Build configuration and last recorded build result (.isi/build-status.json if present).",
      inputSchema: obj({}),
      handler: async () => {
        const p = join(root, ".isi", "build-status.json");
        return {
          buildArgv: cfg.buildArgv ?? null,
          lastBuild: existsSync(p) ? JSON.parse(readFileSync(p, "utf8")) : null,
        };
      },
    },
  ];
}
