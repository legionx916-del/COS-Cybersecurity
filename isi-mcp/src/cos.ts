import type { Principal, Scope } from "./types.ts";
import { isSecretPath } from "./sandbox.ts";

/** COS governance gate. Every tool call passes through here BEFORE its
 *  handler runs. Fail-closed: unknown tool, missing scope, secret path,
 *  destructive command, or any internal error => deny. */
export interface CosDecision { allow: boolean; reason: string; }
export interface CosPolicy {
  /** Exact argv prefixes allowed for sandbox.run / tests.run. Empty = no exec. */
  execAllowlist: string[][];
  /** Tools that additionally require a human approval hook to return true. */
  approvalRequiredTools: string[];
}
export const DEFAULT_POLICY: CosPolicy = {
  execAllowlist: [["node", "--version"], ["node", "--test"], ["npm", "test"], ["npm", "run", "build"]],
  approvalRequiredTools: [],
};

const DESTRUCTIVE = /\b(rm\s+-rf|mkfs|dd\s+if=|shutdown|reboot|:\(\)\s*\{|chmod\s+-R\s+777|curl[^|]*\|\s*(sh|bash)|wget[^|]*\|\s*(sh|bash))\b/;

export function cosEvaluate(
  policy: CosPolicy,
  principal: Principal,
  toolName: string,
  requiredScope: Scope | null,
  args: Record<string, unknown>,
): CosDecision {
  try {
    if (!requiredScope) return { allow: false, reason: `unknown tool: ${toolName}` };
    if (!principal.scopes.includes(requiredScope) && !principal.scopes.includes("isi:admin")) {
      return { allow: false, reason: `missing scope ${requiredScope}` };
    }
    // cos.evaluate is a dry-run query: its args describe a hypothetical
    // action, so they are evaluated by its handler, not gated here.
    if (toolName === "cos.evaluate") return { allow: true, reason: "dry-run query" };
    for (const key of ["path", "file", "target"]) {
      const v = args[key];
      if (typeof v === "string" && isSecretPath(v)) {
        return { allow: false, reason: `COS: secret-bearing path denied (${key})` };
      }
    }
    const argv = args["argv"];
    if (Array.isArray(argv)) {
      const joined = argv.join(" ");
      if (DESTRUCTIVE.test(joined)) return { allow: false, reason: "COS: destructive command pattern denied" };
      const ok = policy.execAllowlist.some(
        (prefix) => prefix.length <= argv.length && prefix.every((p, i) => argv[i] === p),
      );
      if (!ok) return { allow: false, reason: `COS: command not on exec allowlist: ${joined}` };
    }
    return { allow: true, reason: "policy ok" };
  } catch (err) {
    return { allow: false, reason: `COS gate error (fail-closed): ${String(err)}` };
  }
}
