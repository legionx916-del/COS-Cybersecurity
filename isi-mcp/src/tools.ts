import { spawn } from "node:child_process";
import { basename } from "node:path";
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
  cosEvaluate?: (tool: string, args: Record<string, unknown>, principal: import("./types.ts").Principal) => { allow: boolean; reason: string; pending?: boolean };
}
const obj = (props: Record<string, unknown>, required: string[] = []): Record<string, unknown> =>
  ({ type: "object", properties: props, required, additionalProperties: false });
const str = { type: "string" };

/** Run an exact-allowlisted argv with no shell. A child that ignores
 *  SIGTERM at the timeout is SIGKILLed after a bounded grace period so
 *  the MCP request can never hang indefinitely (Macroscope 2026-12-14).
 *  Secret-looking environment variables are not inherited by children. */
export function runArgv(
  argv: string[], cwd: string, timeoutMs = 120_000, killGraceMs = 5_000,
): Promise<{ code: number; stdout: string; stderr: string }> {
  if (!Array.isArray(argv) || argv.length === 0 || !argv.every((a) => typeof a === "string" && a.length > 0)) {
    return Promise.reject(new Error("argv must be a non-empty array of strings"));
  }
  const env: Record<string, string> = {};
  for (const [k, v] of Object.entries(process.env)) {
    if (typeof v === "string" && !/(KEY|TOKEN|SECRET|PASSWORD|CREDENTIAL|AUTH)/i.test(k)) env[k] = v;
  }
  return new Promise((resolvePromise) => {
    const child = spawn(argv[0], argv.slice(1), { cwd, shell: false, env });
    let stdout = "", stderr = "", settled = false;
    const cap = (cur: string, chunk: Buffer): string => (cur + chunk.toString("utf8")).slice(-65_536);
    child.stdout?.on("data", (c: Buffer) => { stdout = cap(stdout, c); });
    child.stderr?.on("data", (c: Buffer) => { stderr = cap(stderr, c); });
    const termTimer = setTimeout(() => {
      child.kill("SIGTERM");
      setTimeout(() => { try { child.kill("SIGKILL"); } catch { /* already gone */ } }, killGraceMs).unref?.();
    }, timeoutMs);
    const done = (code: number): void => {
      if (settled) return;
      settled = true;
      clearTimeout(termTimer);
      resolvePromise({ code, stdout: stdout.slice(-8000), stderr: stderr.slice(-8000) });
    };
    child.on("error", (err) => { stderr = cap(stderr, Buffer.from(String(err))); done(1); });
    child.on("close", (code) => done(typeof code === "number" ? code : 1));
  });
}

function reqString(args: Record<string, unknown>, key: string): string {
  const v = args[key];
  if (typeof v !== "string") throw new Error(`${key} must be a string`);
  return v;
}
function optString(args: Record<string, unknown>, key: string, fallback: string): string {
  const v = args[key];
  if (v === undefined) return fallback;
  if (typeof v !== "string") throw new Error(`${key} must be a string`);
  return v;
}

interface Task { id: string; title: string; status: "open" | "done"; createdBy: string; createdAt: string; }
function loadTasks(root: string): Task[] {
  // Internal reads go through the sandbox resolver too: a .isi symlink
  // pointing outside the project must not leak external files.
  let text: string;
  try { text = readFile(root, ".isi/tasks.json"); } catch (err) {
    if ((err as NodeJS.ErrnoException).code === "ENOENT") return [];
    throw err;
  }
  const parsed = JSON.parse(text) as unknown;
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
        try {
          const pkg = JSON.parse(readFile(root, "package.json")) as { scripts?: Record<string, string> };
          scripts = pkg.scripts ?? {};
        } catch (err) {
          if ((err as NodeJS.ErrnoException).code !== "ENOENT") throw err;
        }
        return { name: cfg.projectName, root: basename(root), files: listFiles(root, ".", 100), scripts };
      },
    },
    {
      name: "files.list", scope: "isi:read",
      description: "List files under a project-relative path (secret files excluded).",
      inputSchema: obj({ path: str }),
      handler: async (a) => ({ files: listFiles(root, optString(a, "path", ".")) }),
    },
    {
      name: "files.read", scope: "isi:read",
      description: "Read a UTF-8 file inside the project sandbox.",
      inputSchema: obj({ path: str }, ["path"]),
      handler: async (a) => { const path = reqString(a, "path"); return { path, content: readFile(root, path) }; },
    },
    {
      name: "files.write", scope: "isi:write",
      description: "Write a UTF-8 file inside the project sandbox (additive; secret paths denied by COS).",
      inputSchema: obj({ path: str, content: str }, ["path", "content"]),
      handler: async (a) => writeFile(root, reqString(a, "path"), reqString(a, "content")),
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
          title: reqString(a, "title").slice(0, 500), status: "open",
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
        const id = reqString(a, "id");
        const tasks = loadTasks(root);
        const t = tasks.find((x) => x.id === id);
        if (!t) throw new Error(`no such task: ${id}`);
        t.status = "done"; saveTasks(root, tasks);
        return { task: t };
      },
    },
    {
      name: "sandbox.run", scope: "isi:exec",
      description: "Run an allowlisted command (argv array, no shell) inside the project directory.",
      inputSchema: obj({ argv: { type: "array", items: str, minItems: 1 } }, ["argv"]),
      handler: async (a) => {
          const argv = a["argv"];
          if (!Array.isArray(argv) || !argv.every((x) => typeof x === "string")) {
            throw new Error("argv must be an array of strings");
          }
          return runArgv(argv as string[], root);
        },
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
        return cfg.cosEvaluate(reqString(a, "tool"), a, ctx.principal);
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
        let lastBuild: unknown = null;
        try {
          lastBuild = JSON.parse(readFile(root, ".isi/build-status.json")) as unknown;
        } catch (err) {
          if ((err as NodeJS.ErrnoException).code !== "ENOENT") throw err;
        }
        return { buildArgv: cfg.buildArgv ?? null, lastBuild };
      },
    },
  ];
}
