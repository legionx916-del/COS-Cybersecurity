import fs from 'node:fs';
import path from 'node:path';
import { DatabaseSync } from 'node:sqlite';
import { resolveStateDir } from './keys';

/**
 * Durable control-plane state, backed by SQLite in the state directory.
 *
 * Approval consumption, revocation and the operation journal rely on real transactions and
 * uniqueness constraints so two concurrent consumers cannot both consume the same approval, and
 * an interrupted operation leaves a durable record that recovery can find after a restart.
 */

export interface PaymentRow {
  idempotency_key: string;
  transaction_id: string;
  amount: number;
  currency: string;
  destination: string;
  state: string;
  provider_ref: string | null;
  approval_digest: string | null;
  created_at: number;
  updated_at: number;
}

export interface OperationRow {
  operation_id: string;
  kind: string;
  state: string;
  detail: string;
  created_at: number;
  updated_at: number;
}

export interface StoredApprovalRow {
  jti: string;
  claims_json: string;
  state: string;
  created_at: number;
}

export class StateStore {
  readonly path: string;
  private readonly db: DatabaseSync;

  constructor(stateDir?: string, filename = 'control.db') {
    const dir = resolveStateDir(stateDir);
    this.path = path.join(dir, filename);
    fs.mkdirSync(dir, { recursive: true, mode: 0o700 });
    this.db = new DatabaseSync(this.path);
    this.db.exec('PRAGMA journal_mode = WAL; PRAGMA synchronous = FULL; PRAGMA foreign_keys = ON;');
    this.db.exec(`
      CREATE TABLE IF NOT EXISTS kv (
        key TEXT PRIMARY KEY,
        value TEXT NOT NULL
      );
      CREATE TABLE IF NOT EXISTS approval_consumed (
        jti TEXT PRIMARY KEY,
        request_id TEXT NOT NULL,
        consumed_at INTEGER NOT NULL
      );
      CREATE TABLE IF NOT EXISTS approval_issued (
        jti TEXT PRIMARY KEY,
        claims_json TEXT NOT NULL,
        state TEXT NOT NULL,
        created_at INTEGER NOT NULL
      );
      CREATE TABLE IF NOT EXISTS revocation (
        id TEXT PRIMARY KEY,
        kind TEXT NOT NULL,
        revoked_at INTEGER NOT NULL
      );
      CREATE TABLE IF NOT EXISTS payments (
        idempotency_key TEXT PRIMARY KEY,
        transaction_id TEXT NOT NULL,
        amount REAL NOT NULL,
        currency TEXT NOT NULL,
        destination TEXT NOT NULL,
        state TEXT NOT NULL,
        provider_ref TEXT,
        approval_digest TEXT,
        created_at INTEGER NOT NULL,
        updated_at INTEGER NOT NULL
      );
      CREATE TABLE IF NOT EXISTS operations (
        operation_id TEXT PRIMARY KEY,
        kind TEXT NOT NULL,
        state TEXT NOT NULL,
        detail TEXT NOT NULL,
        created_at INTEGER NOT NULL,
        updated_at INTEGER NOT NULL
      );
      CREATE TABLE IF NOT EXISTS uploads (
        upload_id TEXT PRIMARY KEY,
        filename TEXT NOT NULL,
        version TEXT NOT NULL,
        sha256 TEXT NOT NULL,
        state TEXT NOT NULL,
        approved_by TEXT,
        approved_at INTEGER,
        detail TEXT NOT NULL,
        created_at INTEGER NOT NULL,
        updated_at INTEGER NOT NULL
      );
    `);
  }

  close(): void {
    this.db.close();
  }

  getKv(key: string): string | null {
    const row = this.db.prepare('SELECT value FROM kv WHERE key = ?').get(key) as { value: string } | undefined;
    return row ? row.value : null;
  }

  setKv(key: string, value: string): void {
    this.db
      .prepare('INSERT INTO kv (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value')
      .run(key, value);
  }

  /** Atomically consumes one approval token. Returns false when the jti was already consumed. */
  consumeApproval(jti: string, requestId: string, now = Date.now()): boolean {
    const result = this.db
      .prepare('INSERT OR IGNORE INTO approval_consumed (jti, request_id, consumed_at) VALUES (?, ?, ?)')
      .run(jti, requestId, now);
    return Number(result.changes) > 0;
  }

  /**
   * Consumes every token of a quorum inside one immediate transaction. If any token was already
   * consumed the whole batch rolls back, so a partial quorum is never burned.
   */
  consumeApprovalsAtomically(jtis: string[], requestId: string, now = Date.now()): { ok: boolean; conflict: string | null } {
    this.db.exec('BEGIN IMMEDIATE');
    try {
      for (const jti of jtis) {
        const result = this.db
          .prepare('INSERT OR IGNORE INTO approval_consumed (jti, request_id, consumed_at) VALUES (?, ?, ?)')
          .run(jti, requestId, now);
        if (Number(result.changes) === 0) {
          this.db.exec('ROLLBACK');
          return { ok: false, conflict: jti };
        }
      }
      this.db.exec('COMMIT');
      return { ok: true, conflict: null };
    } catch (error) {
      this.db.exec('ROLLBACK');
      throw error;
    }
  }

  isConsumed(jti: string): boolean {
    const row = this.db.prepare('SELECT 1 AS present FROM approval_consumed WHERE jti = ?').get(jti) as { present: number } | undefined;
    return Boolean(row);
  }

  approvalState(jti: string): string | null {
    const row = this.db.prepare('SELECT state FROM approval_issued WHERE jti = ?').get(jti) as { state: string } | undefined;
    return row ? row.state : null;
  }

  recordIssuedApproval(jti: string, claimsJson: string, state: string, createdAt: number): void {
    this.db
      .prepare('INSERT OR REPLACE INTO approval_issued (jti, claims_json, state, created_at) VALUES (?, ?, ?, ?)')
      .run(jti, claimsJson, state, createdAt);
  }

  setApprovalState(jti: string, state: string): void {
    this.db.prepare('UPDATE approval_issued SET state = ? WHERE jti = ?').run(state, jti);
  }

  listApprovals(limit = 40): StoredApprovalRow[] {
    const rows = this.db
      .prepare('SELECT jti, claims_json, state, created_at FROM approval_issued ORDER BY created_at DESC LIMIT ?')
      .all(limit) as unknown as StoredApprovalRow[];
    return rows.map((row) => ({ ...row }));
  }

  revoke(id: string, kind: 'jti' | 'session' | 'approval', now = Date.now()): void {
    this.db.prepare('INSERT OR REPLACE INTO revocation (id, kind, revoked_at) VALUES (?, ?, ?)').run(id, kind, now);
  }

  isRevoked(id: string, kind: 'jti' | 'session' | 'approval'): boolean {
    const row = this.db
      .prepare('SELECT 1 AS present FROM revocation WHERE id = ? AND kind = ?')
      .get(id, kind) as { present: number } | undefined;
    return Boolean(row);
  }

  listRevocations(limit = 50): { id: string; kind: string; revoked_at: number }[] {
    const rows = this.db
      .prepare('SELECT id, kind, revoked_at FROM revocation ORDER BY revoked_at DESC LIMIT ?')
      .all(limit) as unknown as { id: string; kind: string; revoked_at: number }[];
    return rows.map((row) => ({ ...row }));
  }

  getPayment(key: string): PaymentRow | null {
    const row = this.db.prepare('SELECT * FROM payments WHERE idempotency_key = ?').get(key) as unknown as PaymentRow | undefined;
    return row ? { ...row } : null;
  }

  insertPayment(row: PaymentRow): void {
    this.db
      .prepare(
        `INSERT INTO payments (idempotency_key, transaction_id, amount, currency, destination, state, provider_ref, approval_digest, created_at, updated_at)
         VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
      )
      .run(
        row.idempotency_key,
        row.transaction_id,
        row.amount,
        row.currency,
        row.destination,
        row.state,
        row.provider_ref,
        row.approval_digest,
        row.created_at,
        row.updated_at,
      );
  }

  updatePaymentState(key: string, state: string, providerRef: string | null, now = Date.now()): void {
    this.db
      .prepare('UPDATE payments SET state = ?, provider_ref = COALESCE(?, provider_ref), updated_at = ? WHERE idempotency_key = ?')
      .run(state, providerRef, now, key);
  }

  listPayments(limit = 20): PaymentRow[] {
    const rows = this.db.prepare('SELECT * FROM payments ORDER BY created_at DESC LIMIT ?').all(limit) as unknown as PaymentRow[];
    return rows.map((row) => ({ ...row }));
  }

  journalOperation(operationId: string, kind: string, state: string, detail: string, now = Date.now()): void {
    this.db
      .prepare(
        `INSERT INTO operations (operation_id, kind, state, detail, created_at, updated_at)
         VALUES (?, ?, ?, ?, ?, ?)
         ON CONFLICT(operation_id) DO UPDATE SET state = excluded.state, detail = excluded.detail, updated_at = excluded.updated_at`,
      )
      .run(operationId, kind, state, detail, now, now);
  }

  getOperation(operationId: string): OperationRow | null {
    const row = this.db.prepare('SELECT * FROM operations WHERE operation_id = ?').get(operationId) as unknown as OperationRow | undefined;
    return row ? { ...row } : null;
  }

  listOperations(states: string[], limit = 50): OperationRow[] {
    if (states.length === 0) return [];
    const placeholders = states.map(() => '?').join(', ');
    const rows = this.db
      .prepare(`SELECT * FROM operations WHERE state IN (${placeholders}) ORDER BY updated_at DESC LIMIT ?`)
      .all(...states, limit) as unknown as OperationRow[];
    return rows.map((row) => ({ ...row }));
  }

  listUploads(limit = 20): Record<string, unknown>[] {
    const rows = this.db.prepare('SELECT * FROM uploads ORDER BY created_at DESC LIMIT ?').all(limit) as unknown as Record<string, unknown>[];
    return rows.map((row) => ({ ...row }));
  }

  getUpload(uploadId: string): Record<string, unknown> | null {
    const row = this.db.prepare('SELECT * FROM uploads WHERE upload_id = ?').get(uploadId) as Record<string, unknown> | undefined;
    return row ? { ...row } : null;
  }

  putUpload(row: {
    upload_id: string;
    filename: string;
    version: string;
    sha256: string;
    state: string;
    approved_by: string | null;
    approved_at: number | null;
    detail: string;
    created_at: number;
    updated_at: number;
  }): void {
    this.db
      .prepare(
        `INSERT INTO uploads (upload_id, filename, version, sha256, state, approved_by, approved_at, detail, created_at, updated_at)
         VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
         ON CONFLICT(upload_id) DO UPDATE SET state = excluded.state, approved_by = excluded.approved_by,
           approved_at = excluded.approved_at, detail = excluded.detail, updated_at = excluded.updated_at`,
      )
      .run(
        row.upload_id,
        row.filename,
        row.version,
        row.sha256,
        row.state,
        row.approved_by,
        row.approved_at,
        row.detail,
        row.created_at,
        row.updated_at,
      );
  }

  /** True when any earlier upload record already has this filename and version with a different digest. */
  hasVersionMismatch(filename: string, version: string, sha256: string): boolean {
    const row = this.db
      .prepare('SELECT 1 AS present FROM uploads WHERE filename = ? AND version = ? AND sha256 != ? LIMIT 1')
      .get(filename, version, sha256) as { present: number } | undefined;
    return Boolean(row);
  }

  kvKeys(prefix: string): string[] {
    const rows = this.db.prepare('SELECT key FROM kv WHERE key LIKE ? ORDER BY key').all(`${prefix}%`) as unknown as { key: string }[];
    return rows.map((row) => row.key);
  }
}
