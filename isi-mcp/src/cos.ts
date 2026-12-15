import type { Principal, Scope } from "./types.ts";
import { isSecretPath } from "./sandbox.ts";

/** COS governance gate. Every tool call passes through here BEFORE its
 *  handler runs. Fail-closed: unknown tool, missing scope, secret path,
 *  destructive command, approval-required without approval, or any
 *  internal error => deny.
 *  Exec allowlist entries are EXACT argv matches (Macroscope 2026-12-14):
 *  a prefix match would let `node --test --import=<attacker module>` run
 *  arbitrary startup code with the sidecar's privileges and read secrets. */
export interface CosDecision { allow: boolean; reason: string; pending?: boolean; }
export interface CosPolicy {
  /** Exact argv arrays allowed for sandbox.run / tests.run. Empty = no exec. */
  execAllowlist: string[][];
  /** Tools that additionally require a human approval hook to return true. */
  approvalRequiredTools: string[];
}
export const DEFAULT_POLICY: CosPolicy = {
  execAllowlist: [["node", "--version"], ["node", "--test"], ["npm", "test"], ["npm", "run", "build"]],
  approvalRequiredTools: [],
};
export interface CosEvaluateOptions {
  /** True when this is a cos.evaluate dry run (no execution will follow). */
  dryRun?: boolean;
  /** True when the host configured a human approval hook. */
  approvalHookConfigured?: boolean;
}

const DESTRUCTIVE = /\b(rm\s+-rf|mkfs|dd\s+if=|shutdown|reboot|:\(\)\s*\{|chmod\s+-R\s+777|curl[^|]*\|\s*(sh|bash)|wget[^|]*\|\s*(sh|bash))\b/;

export function cosEvaluate(
  policy: CosPolicy,
  principal: Principal,
  toolName: string,
  requiredScope: Scope | null,
  args: Record<string, unknown>,
  opts: CosEvaluateOptions = {},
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
    if (argv !== undefined) {
      if (!Array.isArray(argv) || argv.length === 0 || !argv.every((a) => typeof a === "string")) {
        return { allow: false, reason: "COS: argv must be a non-empty array of strings" };
      }
      const joined = argv.join(" ");
      if (DESTRUCTIVE.test(joined)) return { allow: false, reason: "COS: destructive command pattern denied" };
      const ok = policy.execAllowlist.some(
        (allowed) => allowed.length === argv.length && allowed.every((p, i) => argv[i] === p),
      );
      if (!ok) return { allow: false, reason: `COS: command not on exec allowlist (exact argv match required): ${joined}` };
    }
    if (policy.approvalRequiredTools.includes(toolName)) {
      if (opts.dryRun || !opts.approvalHookConfigured) {
        return {
          allow: false, pending: true,
          reason: opts.approvalHookConfigured
            ? "COS: human approval required (pending approval; dry run does not grant it)"
            : "COS: human approval required and no approval hook is configured",
        };
      }
      // Actual call with a hook configured: the server still runs the hook
      // and denies unless it returns true.
      return { allow: true, pending: true, reason: "policy ok; human approval still required" };
    }
    return { allow: true, reason: "policy ok" };
  } catch (err) {
    return { allow: false, reason: `COS gate error (fail-closed): ${String(err)}` };
  }
}
