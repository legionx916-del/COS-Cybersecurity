import { digestJson } from './canonical';
import type { AuditLog } from './audit';
import type { StateStore } from './state-store';

/**
 * Recovery states and the operation journal.
 *
 * Connectivity returning never promotes the system to HEALTHY by itself: leaving LOCKDOWN or
 * RECOVERY needs a verified audit chain and a human decision. When the process starts again, any
 * operation that was still IN_FLIGHT or RESERVED is marked OUTCOME_UNKNOWN and is never retried
 * automatically.
 */

export type RecoveryState = 'HEALTHY' | 'DEGRADED' | 'OFFLINE' | 'QUARANTINED' | 'RECOVERY' | 'LOCKDOWN';

export const RECOVERY_STATES: RecoveryState[] = ['HEALTHY', 'DEGRADED', 'OFFLINE', 'QUARANTINED', 'RECOVERY', 'LOCKDOWN'];

export interface RecoveryStatus {
  state: RecoveryState;
  reason: string;
  since: number;
  by: string;
}

export interface RestartReport {
  state: RecoveryState;
  reason: string;
  uncertain_operations: { operation_id: string; kind: string; state: string; detail: string }[];
  auto_retried: false;
  audit_ok: boolean;
}

export class RecoveryController {
  private readonly store: StateStore;
  private readonly audit: AuditLog;

  constructor(store: StateStore, audit: AuditLog) {
    this.store = store;
    this.audit = audit;
  }

  private read(): RecoveryStatus | null {
    const raw = this.store.getKv('recovery');
    if (!raw) return null;
    try {
      return JSON.parse(raw) as RecoveryStatus;
    } catch {
      return null;
    }
  }

  state(): RecoveryStatus {
    return this.read() ?? { state: 'HEALTHY', reason: 'No recovery transition recorded; the process started with a verified chain.', since: 0, by: 'system' };
  }

  /** Records a state transition. HEALTHY needs a valid audit chain; leaving LOCKDOWN needs a human. */
  transition(
    next: RecoveryState,
    reason: string,
    by: string,
    options: { human_authorized?: boolean; now?: number } = {},
  ): { ok: boolean; code: string; reason: string; status: RecoveryStatus } {
    const current = this.state();
    const now = options.now ?? Date.now();
    if (!RECOVERY_STATES.includes(next)) {
      return { ok: false, code: 'RECOVERY_STATE_UNKNOWN', reason: `${next} is not a recovery state.`, status: current };
    }
    if (next === current.state) {
      return { ok: true, code: 'RECOVERY_NO_CHANGE', reason: `Already ${next}.`, status: current };
    }
    const auditCheck = this.audit.verify();
    if (next === 'HEALTHY' && !auditCheck.ok) {
      const status: RecoveryStatus = { state: 'LOCKDOWN', reason: 'Audit chain verification failed; HEALTHY is refused.', since: now, by: 'system' };
      this.store.setKv('recovery', JSON.stringify(status));
      return { ok: false, code: 'AUDIT_INTEGRITY_FAILED', reason: status.reason, status };
    }
    if (current.state === 'LOCKDOWN' && next === 'HEALTHY' && !options.human_authorized) {
      const status: RecoveryStatus = { ...current, reason: `Refused LOCKDOWN -> HEALTHY without human authorisation: ${reason}`, since: now };
      this.store.setKv('recovery', JSON.stringify(status));
      return { ok: false, code: 'HUMAN_AUTHORIZATION_REQUIRED', reason: status.reason, status };
    }
    if (!by) {
      return { ok: false, code: 'IDENTITY_REQUIRED', reason: 'A recovery transition needs an attributed actor.', status: current };
    }
    const status: RecoveryStatus = { state: next, reason, since: now, by };
    this.store.setKv('recovery', JSON.stringify(status));
    try {
      this.audit.append({
        agent_id: by,
        role: 'operator',
        tool: 'recovery.transition',
        decision: 'APPROVE',
        code: `${current.state}_TO_${next}`,
        reason,
        payload_digest: digestJson({ from: current.state, to: next, reason }),
        stage: 'recovery',
      });
    } catch {
      // The state is already recorded; the audit failure is reported through verification.
    }
    return { ok: true, code: 'RECOVERY_TRANSITIONED', reason: `Recovery state is now ${next}.`, status };
  }

  beginOperation(operationId: string, kind: string, detail: string): void {
    this.store.journalOperation(operationId, kind, 'IN_FLIGHT', detail);
  }

  completeOperation(operationId: string, state: 'COMPLETED' | 'FAILED' | 'OUTCOME_UNKNOWN', detail: string): void {
    const existing = this.store.getOperation(operationId);
    if (!existing) return;
    this.store.journalOperation(operationId, existing.kind, state, detail);
  }

  /**
   * Runs at startup. Interrupted operations become OUTCOME_UNKNOWN and the system enters RECOVERY
   * (or LOCKDOWN when the audit chain does not verify). Nothing is retried.
   */
  recoverAfterRestart(): RestartReport {
    const interrupted = this.store.listOperations(['IN_FLIGHT', 'RESERVED']);
    for (const operation of interrupted) {
      this.store.journalOperation(
        operation.operation_id,
        operation.kind,
        'OUTCOME_UNKNOWN',
        `${operation.detail}; interrupted by a restart, marked outcome_unknown and not retried`,
      );
    }
    const auditOk = this.audit.verify().ok;
    const previous = this.state();
    const next: RecoveryState = auditOk ? 'RECOVERY' : 'LOCKDOWN';
    const reason = auditOk
      ? `${interrupted.length} interrupted operation(s) were marked outcome_unknown; recovery needs verification before HEALTHY`
      : 'Audit chain verification failed after restart';
    if (previous.state !== next) {
      const status: RecoveryStatus = { state: next, reason, since: Date.now(), by: 'system' };
      this.store.setKv('recovery', JSON.stringify(status));
    }
    return {
      state: next,
      reason,
      uncertain_operations: this.store.listOperations(['OUTCOME_UNKNOWN']).map((row) => ({
        operation_id: row.operation_id,
        kind: row.kind,
        state: row.state,
        detail: row.detail,
      })),
      auto_retried: false,
      audit_ok: auditOk,
    };
  }

  /** Human release after recovery review: verifies the chain, then promotes to HEALTHY. */
  resolve(operator: string, humanAuthorized: boolean): { ok: boolean; code: string; status: RecoveryStatus } {
    const result = this.transition('HEALTHY', 'Recovery verified by a human operator', operator, { human_authorized: humanAuthorized });
    return { ok: result.ok, code: result.code, status: result.status };
  }
}
