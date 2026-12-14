import { createHash } from "node:crypto";
import { appendFileSync, existsSync, readFileSync, mkdirSync } from "node:fs";
import { dirname } from "node:path";
import type { AuditEntry } from "./types.ts";

/** Append-only, hash-chained audit log. Each entry commits to the previous
 *  entry's hash, so tampering with history breaks verify(). */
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
    this.entries.push(entry);
    if (this.filePath) {
      mkdirSync(dirname(this.filePath), { recursive: true });
      appendFileSync(this.filePath, JSON.stringify(entry) + "\n");
    }
    return entry;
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
    return { ok: true, entries: this.entries.length, brokenAt: null };
  }
  list(limit = 50): AuditEntry[] { return this.entries.slice(-Math.max(1, Math.min(limit, 500))); }
}
