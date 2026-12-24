import fs from 'node:fs';
import path from 'node:path';

import { redactSecrets } from '../runtime/ingestion/filters.js';

/**
 * Memory Adapter: adaptive continuity layer.
 *
 * Writes are policy-driven. A mode that declares `store_raw_input: false` only
 * ever persists a compressed, redacted summary, so raw customer or repository
 * text never lands in memory by accident.
 */
export class MemoryAdapter {
  constructor({ filePath = null, maxEntries = 500 } = {}) {
    this.filePath = filePath;
    this.maxEntries = maxEntries;
    this.entries = [];

    if (this.filePath) {
      fs.mkdirSync(path.dirname(this.filePath), { recursive: true });
      this.load();
    }
  }

  load() {
    if (!this.filePath || !fs.existsSync(this.filePath)) return;
    try {
      const lines = fs.readFileSync(this.filePath, 'utf8').split('\n').filter(Boolean);
      this.entries = lines.slice(-this.maxEntries).map((line) => JSON.parse(line));
    } catch (err) {
      console.warn(`[MEMORY] could not load ${this.filePath}: ${err.message}`);
    }
  }

  compress(entry = {}, policy = {}) {
    const compression = policy.compression ?? 'summary';
    const summarySource =
      entry.summary ?? entry.summaryText ?? entry.text ?? JSON.stringify(entry).slice(0, 2000);

    const compressed = {
      mode: entry.mode ?? null,
      traceId: entry.traceId ?? null,
      timestamp: Date.now(),
      compression,
      summary: redactSecrets(String(summarySource)).slice(0, 1200),
      importance: Number(entry.importance ?? 0.5),
    };

    if (policy.store_raw_input === true && entry.rawInput !== undefined) {
      compressed.rawInput = entry.rawInput;
    }

    if (policy.compression === 'security_summary_only') {
      compressed.findings = (entry.findings ?? []).slice(0, 50).map((f) => ({
        type: f.type ?? null,
        file: f.file ?? null,
        line: f.line ?? null,
        verified: Boolean(f.verification?.verified),
      }));
      compressed.riskTier = entry.riskTier ?? null;
      compressed.riskScore = entry.riskScore ?? null;
    }

    return Object.freeze(compressed);
  }

  async write(entry = {}, policy = {}) {
    const record = this.compress(entry, policy);
    this.entries.push(record);

    if (this.entries.length > this.maxEntries) {
      this.entries.splice(0, this.entries.length - this.maxEntries);
    }

    if (this.filePath) {
      try {
        fs.appendFileSync(this.filePath, `${JSON.stringify(record)}\n`);
      } catch (err) {
        console.warn(`[MEMORY] append failed: ${err.message}`);
      }
    }

    return record;
  }

  query(keyword, limit = 5) {
    const needle = String(keyword ?? '').toLowerCase();
    if (!needle) return this.entries.slice(-limit);

    return this.entries
      .filter((entry) => JSON.stringify(entry).toLowerCase().includes(needle))
      .slice(-limit);
  }

  size() {
    return this.entries.length;
  }
}
