import { createHash } from "node:crypto";
import {
  appendFileSync, closeSync, existsSync, fstatSync, mkdirSync, openSync,
  readFileSync, readSync, truncateSync,
} from "node:fs";
import { dirname } from "node:path";
import type { AuditEntry } from "./types.ts";

/** Append-only, hash-chained audit log. Each entry commits to the previous
 *  entry's hash, so tampering with history breaks verify().
 *  Durability rules (Macroscope 2026-12-14):
 *  - an entry is persisted to disk BEFORE it is committed to memory, so a
 *    failed append never leaves a phantom entry that later entries chain to;
 *  - if the existing file does not end in "\n", a newline is written first
 *    so JSON lines never concatenate;
 *  - verify() re-reads the file and compares it with the in-memory chain,
 *    so truncation/deletion/editing after startup is detected. */
export class AuditLog {
  entries: AuditEntry[] = [];
  filePath: string | null;
  constructor(filePath: string | null = null) {
    this.filePath = filePath;
    if (filePath && existsSync(filePath)) {
      for (const line of readFileSync(filePath, "utf8").split("\n")) {
        if (line.trim()) this.entries.push(JSON.parse(line) as AuditEntry);
      }
    }
  }
  record(e: Omit<AuditEntry, "seq" | "ts" | "prevHash" | "hash">): AuditEntry {
    const prevHash = this.entries.length ? this.entries[this.entries.length - 1].hash : "GENESIS";
    const base = { ...e, seq: this.entries.length, ts: new Date().toISOString(), prevHash };
    const hash = createHash("sha256").update(JSON.stringify(base)).digest("hex");
    const entry: AuditEntry = { ...base, hash };
    if (this.filePath) this.persist(entry); // throws => nothing committed
    this.entries.push(entry);
    return entry;
  }
  private persist(entry: AuditEntry): void {
    const file = this.filePath as string;
    mkdirSync(dirname(file), { recursive: true });
    let prefix = "";
    let originalSize = 0;
    if (existsSync(file)) {
      const fd = openSync(file, "r");
      try {
        originalSize = fstatSync(fd).size;
        if (originalSize > 0) {
          const last = Buffer.alloc(1);
          readSync(fd, last, 0, 1, originalSize - 1);
          if (last[0] !== 0x0a) prefix = "\n";
        }
      } finally { closeSync(fd); }
    }
    try {
      appendFileSync(file, prefix + JSON.stringify(entry) + "\n");
    } catch (err) {
      // Roll back a possible partial append so the file stays parseable and
      // the next entry does not chain to a hash missing from disk.
      try { truncateSync(file, originalSize); } catch { /* surface original error */ }
      throw err;
    }
  }
  verify(): { ok: boolean; entries: number; brokenAt: number | null } {
    let prev = "GENESIS";
    for (const e of this.entries) {
      const { hash, ...base } = e;
      if (e.prevHash !== prev) return { ok: false, entries: this.entries.length, brokenAt: e.seq };
      const expect = createHash("sha256").update(JSON.stringify(base)).digest("hex");
      if (expect !== hash) return { ok: false, entries: this.entries.length, brokenAt: e.seq };
      prev = hash;
    }
    if (this.filePath) {
      let persisted: AuditEntry[];
      try {
        persisted = existsSync(this.filePath)
          ? readFileSync(this.filePath, "utf8").split("\n").filter((l) => l.trim())
              .map((l) => JSON.parse(l) as AuditEntry)
          : [];
      } catch {
        return { ok: false, entries: this.entries.length, brokenAt: 0 };
      }
      const mismatch = persisted.findIndex(
        (entry, i) => JSON.stringify(entry) !== JSON.stringify(this.entries[i]),
      );
      if (mismatch !== -1 || persisted.length !== this.entries.length) {
        return {
          ok: false, entries: this.entries.length,
          brokenAt: mismatch === -1 ? Math.min(persisted.length, this.entries.length) : mismatch,
        };
      }
    }
    return { ok: true, entries: this.entries.length, brokenAt: null };
  }
  list(limit = 50): AuditEntry[] { return this.entries.slice(-Math.max(1, Math.min(limit, 500))); }
}
