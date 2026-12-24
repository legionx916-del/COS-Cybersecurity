import fs from 'node:fs';
import path from 'node:path';

/**
 * Append-only audit ledger for cognition runs and capability decisions.
 *
 * Records are frozen before they are kept or written, so nothing downstream can
 * rewrite history. Writes are best-effort: a read-only filesystem degrades to
 * an in-memory ledger plus a warning rather than crashing a cognition run.
 */
export class AuditLog {
  constructor({ filePath = null, maxRecords = 5000 } = {}) {
    this.filePath = filePath;
    this.maxRecords = maxRecords;
    this.records = [];
    this.writeFailures = 0;
    if (this.filePath) {
      fs.mkdirSync(path.dirname(this.filePath), { recursive: true });
    }
  }

  append(record = {}) {
    const entry = Object.freeze({
      timestamp: Date.now(),
      traceId: record.traceId ?? null,
      ...record,
    });

    this.records.push(entry);
    if (this.records.length > this.maxRecords) {
      this.records.splice(0, this.records.length - this.maxRecords);
    }

    if (this.filePath) {
      try {
        fs.appendFileSync(this.filePath, `${JSON.stringify(entry)}\n`);
      } catch (err) {
        this.writeFailures += 1;
        console.warn(`[AUDIT] append failed: ${err.message}`);
      }
    }

    return entry;
  }

  recent(limit = 50) {
    return this.records.slice(-limit);
  }

  forTrace(traceId) {
    return this.records.filter((r) => r.traceId === traceId);
  }
}
