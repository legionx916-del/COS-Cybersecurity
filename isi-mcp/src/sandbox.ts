import {
  closeSync, constants, fstatSync, ftruncateSync, fsyncSync, lstatSync, mkdirSync, openSync,
  readdirSync, readSync, realpathSync, writeSync,
} from "node:fs";
import { dirname, join, relative, resolve, sep } from "node:path";

/** Files that must never be read or written through ISI tools, even inside
 *  the project root. COS governance starts at the filesystem.
 *  Matching is case-insensitive and separator-normalized so `.ENV` or
 *  `.SSH\config` cannot slip past on case-insensitive filesystems. */
const SECRET_PATTERNS: RegExp[] = [
  /(^|\/)\.env(\.|$)/, /(^|\/)\.ssh(\/|$)/, /(^|\/)\.aws(\/|$)/, /(^|\/)\.gnupg(\/|$)/,
  /\.pem$/, /\.key$/, /\.keystore$/, /\.jks$/, /keystore\.b64$/, /id_rsa/, /id_ed25519/,
  /credentials/, /(^|\/)local\.properties$/, /\.p12$/, /\.pfx$/, /\.netrc$/,
];
export function isSecretPath(rel: string): boolean {
  const norm = rel.split(/[\\/]+/).join("/").toLowerCase();
  return SECRET_PATTERNS.some((re) => re.test(norm));
}

function escapesRoot(rootReal: string, abs: string): boolean {
  const rel = relative(rootReal, abs);
  return rel.startsWith("..") || rel.startsWith(sep) || /^[a-zA-Z]:/.test(rel);
}

/** Resolve a user-supplied path inside root, rejecting escapes, secret
 *  paths, and symlinks that point outside or at a secret file.
 *  Every existing component is inspected with lstat (Macroscope
 *  2026-12-14): a dangling symlink is rejected instead of being skipped
 *  by existsSync, and a symlink alias to an in-root secret is rejected
 *  via the canonical destination. Returns the canonical path for an
 *  existing target, or canonical-ancestor + suffix for a new one.
 *  Throws on any violation (fail-closed). */
export function resolveInSandbox(root: string, userPath: string): string {
  if (typeof userPath !== "string" || userPath.includes("\0")) throw new Error("invalid path");
  const rootReal = realpathSync(resolve(root));
  const abs = resolve(rootReal, userPath);
  const rel = relative(rootReal, abs);
  if (escapesRoot(rootReal, abs)) {
    throw new Error(`path escapes project sandbox: ${userPath}`);
  }
  if (isSecretPath(rel)) throw new Error(`COS: secret-bearing path is off-limits: ${rel}`);
  if (rel === "") return rootReal;

  const parts = rel.split(sep);
  let cur = rootReal;
  for (let i = 0; i < parts.length; i++) {
    const next = join(cur, parts[i]);
    let st;
    try { st = lstatSync(next); } catch {
      // Remaining components do not exist yet; canonical ancestor is `cur`
      // (already validated). Rebuild the suffix under it.
      const rebuilt = join(cur, ...parts.slice(i));
      if (escapesRoot(rootReal, rebuilt)) throw new Error(`path escapes project sandbox: ${userPath}`);
      const rebuiltRel = relative(rootReal, rebuilt);
      if (isSecretPath(rebuiltRel)) throw new Error(`COS: secret-bearing path is off-limits: ${rebuiltRel}`);
      return rebuilt;
    }
    if (st.isSymbolicLink()) {
      let real: string;
      try { real = realpathSync(next); } catch {
        throw new Error(`dangling symlink in sandbox path: ${userPath}`);
      }
      if (escapesRoot(rootReal, real)) {
        throw new Error(`symlink escapes project sandbox: ${userPath}`);
      }
      const suffix = parts.slice(i + 1);
      const canonical = suffix.length ? join(real, ...suffix) : real;
      const canonicalRel = relative(rootReal, canonical);
      if (escapesRoot(rootReal, canonical)) {
        throw new Error(`symlink escapes project sandbox: ${userPath}`);
      }
      if (isSecretPath(canonicalRel) || isSecretPath(relative(rootReal, real))) {
        throw new Error(`COS: secret-bearing path is off-limits: ${canonicalRel}`);
      }
      // Continue validating any remaining components under the canonical dir.
      cur = real;
      if (i === parts.length - 1) return canonical;
      // Re-walk the suffix from the canonical location.
      const rest = suffix.join(sep);
      return resolveInSandbox(rootReal, join(relative(rootReal, real), rest));
    }
    cur = next;
  }
  return cur;
}

export function listFiles(root: string, userPath = ".", max = 200): string[] {
  const rootReal = realpathSync(resolve(root));
  const abs = resolveInSandbox(root, userPath);
  const out: string[] = [];
  const walk = (dir: string): void => {
    for (const name of readdirSync(dir).sort()) {
      if (out.length >= max) return;
      if (name === "node_modules" || name === ".git") continue;
      const p = join(dir, name);
      let lst;
      try { lst = lstatSync(p); } catch { continue; }
      // Validate the canonical destination, not just the lexical path, so
      // aliases like linked -> .ssh or linked -> /outside never list.
      let real: string;
      try { real = realpathSync(p); } catch { continue; } // dangling: skip
      if (escapesRoot(rootReal, real)) continue;
      const canonicalRel = relative(rootReal, real);
      if (isSecretPath(canonicalRel)) continue;
      const rel = relative(rootReal, p);
      if (isSecretPath(rel)) continue;
      if (lst.isSymbolicLink()) {
        // Never descend through a symlink; list in-root file aliases only.
        try {
          if (lstatSync(real).isFile()) out.push(rel.split(sep).join("/"));
        } catch { /* vanished */ }
        continue;
      }
      if (lst.isDirectory()) walk(p);
      else if (lst.isFile()) out.push(rel.split(sep).join("/"));
      // FIFOs/sockets/devices are not listed.
    }
  };
  const st = lstatSync(abs);
  if (st.isDirectory()) walk(abs);
  else if (st.isFile()) out.push(relative(rootReal, abs).split(sep).join("/"));
  else throw new Error(`not a file or directory: ${userPath}`);
  return out;
}

export function readFile(root: string, userPath: string, maxBytes = 262144): string {
  const abs = resolveInSandbox(root, userPath);
  // O_NONBLOCK + fstat: a FIFO/device can never block the event loop, and
  // O_NOFOLLOW closes the swap-to-symlink race after resolution.
  const fd = openSync(abs, constants.O_RDONLY | constants.O_NONBLOCK | (constants.O_NOFOLLOW ?? 0));
  try {
    const st = fstatSync(fd);
    if (!st.isFile()) throw new Error(`not a file: ${userPath}`);
    if (st.size > maxBytes) throw new Error(`file too large (${st.size} bytes, limit ${maxBytes})`);
    const buf = Buffer.alloc(st.size);
    let off = 0;
    while (off < st.size) {
      const n = readSync(fd, buf, off, st.size - off, off);
      if (n === 0) break;
      off += n;
    }
    return buf.subarray(0, off).toString("utf8");
  } finally { closeSync(fd); }
}

export function writeFile(
  root: string, userPath: string, content: string, maxBytes = 1_048_576,
): { path: string; bytes: number } {
  if (typeof content !== "string") throw new Error("content must be a string");
  const bytes = Buffer.byteLength(content);
  if (bytes > maxBytes) throw new Error(`content too large (${bytes} bytes, limit ${maxBytes})`);
  const abs = resolveInSandbox(root, userPath);
  mkdirSync(dirname(abs), { recursive: true });
  // Re-resolve after mkdir so a directory swapped for a symlink during
  // creation is re-validated before opening.
  const checked = resolveInSandbox(root, userPath);
  if (checked !== abs) throw new Error(`sandbox path changed during write: ${userPath}`);
  try {
    const existing = lstatSync(abs);
    if (!existing.isFile()) throw new Error(`not a file: ${userPath}`);
  } catch (err) {
    if ((err as NodeJS.ErrnoException).code !== "ENOENT") throw err;
  }
  let fd: number;
  try {
    // Existing file: no follow, no block; fstat before truncating so a
    // FIFO/device/directory target is rejected, never hung on.
    fd = openSync(abs, constants.O_WRONLY | constants.O_NONBLOCK | (constants.O_NOFOLLOW ?? 0));
    const st = fstatSync(fd);
    if (!st.isFile()) { closeSync(fd); throw new Error(`not a file: ${userPath}`); }
  } catch (err) {
    if ((err as NodeJS.ErrnoException).code !== "ENOENT") throw err;
    fd = openSync(
      abs,
      constants.O_WRONLY | constants.O_CREAT | constants.O_EXCL | (constants.O_NOFOLLOW ?? 0),
      0o644,
    );
  }
  try {
    const buf = Buffer.from(content, "utf8");
    let off = 0;
    // Truncate only after the regular-file check above.
    ftruncateSync(fd, 0);
    while (off < buf.length) off += writeSync(fd, buf, off, buf.length - off, off);
    fsyncSync(fd);
  } finally { closeSync(fd); }
  return { path: userPath, bytes };
}

