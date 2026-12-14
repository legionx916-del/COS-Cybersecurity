import { existsSync, readdirSync, readFileSync, realpathSync, statSync, writeFileSync, mkdirSync } from "node:fs";
import { dirname, join, relative, resolve, sep } from "node:path";

/** Files that must never be read or written through ISI tools, even inside
 *  the project root. COS governance starts at the filesystem. */
const SECRET_PATTERNS: RegExp[] = [
  /(^|\/)\.env(\.|$)/, /(^|\/)\.ssh(\/|$)/, /(^|\/)\.aws(\/|$)/, /(^|\/)\.gnupg(\/|$)/,
  /\.pem$/, /\.key$/, /\.keystore$/, /\.jks$/, /keystore\.b64$/, /id_rsa/, /id_ed25519/,
  /credentials/i, /(^|\/)local\.properties$/, /\.p12$/, /\.pfx$/,
];
export function isSecretPath(rel: string): boolean {
  const norm = rel.split(sep).join("/");
  return SECRET_PATTERNS.some((re) => re.test(norm));
}

/** Resolve a user-supplied path inside root, rejecting escapes and symlinks
 *  that point outside. Throws on any violation (fail-closed). */
export function resolveInSandbox(root: string, userPath: string): string {
  if (typeof userPath !== "string" || userPath.includes("\0")) throw new Error("invalid path");
  const rootReal = realpathSync(resolve(root));
  const abs = resolve(rootReal, userPath);
  const rel = relative(rootReal, abs);
  if (rel.startsWith("..") || rel.startsWith(sep) || /^[a-zA-Z]:/.test(rel)) {
    throw new Error(`path escapes project sandbox: ${userPath}`);
  }
  if (isSecretPath(rel)) throw new Error(`COS: secret-bearing path is off-limits: ${rel}`);
  // If the target (or its nearest existing ancestor) is a symlink out, reject.
  let probe = abs;
  while (!existsSync(probe) && probe !== rootReal) probe = dirname(probe);
  if (existsSync(probe)) {
    const probeReal = realpathSync(probe);
    const probeRel = relative(rootReal, probeReal);
    if (probeRel.startsWith("..")) throw new Error(`symlink escapes project sandbox: ${userPath}`);
  }
  return abs;
}

export function listFiles(root: string, userPath = ".", max = 200): string[] {
  const abs = resolveInSandbox(root, userPath);
  const out: string[] = [];
  const walk = (dir: string): void => {
    for (const name of readdirSync(dir).sort()) {
      if (out.length >= max) return;
      if (name === "node_modules" || name === ".git") continue;
      const p = join(dir, name);
      const rel = relative(realpathSync(resolve(root)), p);
      if (isSecretPath(rel)) continue;
      if (statSync(p).isDirectory()) walk(p); else out.push(rel.split(sep).join("/"));
    }
  };
  if (statSync(abs).isDirectory()) walk(abs);
  else out.push(relative(realpathSync(resolve(root)), abs));
  return out;
}

export function readFile(root: string, userPath: string, maxBytes = 262144): string {
  const abs = resolveInSandbox(root, userPath);
  const st = statSync(abs);
  if (!st.isFile()) throw new Error(`not a file: ${userPath}`);
  if (st.size > maxBytes) throw new Error(`file too large (${st.size} bytes, limit ${maxBytes})`);
  return readFileSync(abs, "utf8");
}

export function writeFile(root: string, userPath: string, content: string): { path: string; bytes: number } {
  const abs = resolveInSandbox(root, userPath);
  mkdirSync(dirname(abs), { recursive: true });
  writeFileSync(abs, content, "utf8");
  return { path: userPath, bytes: Buffer.byteLength(content) };
}
