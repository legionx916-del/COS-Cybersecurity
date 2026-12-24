import { randomUUID } from 'node:crypto';
import { canonicalJson, sha256Hex } from './canonical';
import type { PaymentRow, StateStore } from './state-store';

/**
 * Financial operations with explicit handling of an unknown outcome.
 *
 * A payment is identified by a caller-supplied idempotency key. If the provider times out or
 * reports `outcome_unknown`, the original transaction identifier is preserved and the state
 * becomes OUTCOME_UNKNOWN. A second submission with the same key returns the recorded state and
 * never submits again; reconciliation queries the provider by idempotency key instead. Without a
 * configured payment broker every submission is denied; no default provider exists.
 */

export interface PaymentRequest {
  idempotency_key: string;
  amount: number;
  currency: string;
  destination: string;
  approval_digest?: string;
}

export interface PaymentProvider {
  id: string;
  submit(request: PaymentRequest, transactionId: string): { status: 'CONFIRMED' | 'OUTCOME_UNKNOWN' | 'FAILED'; provider_ref?: string; detail?: string };
  query(idempotencyKey: string, transactionId: string): { status: 'CONFIRMED' | 'OUTCOME_UNKNOWN' | 'FAILED'; provider_ref?: string; detail?: string };
}

export interface PaymentOutcome {
  ok: boolean;
  code: string;
  reason: string;
  payment: PaymentRow | null;
  submitted: boolean;
}

export class FinancialLedger {
  private readonly store: StateStore;
  private provider: PaymentProvider | null = null;

  constructor(store: StateStore) {
    this.store = store;
  }

  /** Connects a payment provider. Credentials and provider clients are supplied by the deployment. */
  configureProvider(provider: PaymentProvider | null): void {
    this.provider = provider;
  }

  providerId(): string | null {
    return this.provider ? this.provider.id : null;
  }

  validate(request: PaymentRequest): { ok: boolean; code: string; reason: string } {
    if (!request.idempotency_key || request.idempotency_key.length < 8) {
      return { ok: false, code: 'PAYMENT_KEY_REQUIRED', reason: 'An idempotency key of at least 8 characters is required.' };
    }
    if (!Number.isFinite(request.amount) || request.amount <= 0) {
      return { ok: false, code: 'PAYMENT_AMOUNT_INVALID', reason: 'Amount must be a positive number.' };
    }
    if (!/^[A-Z]{3}$/.test(request.currency)) {
      return { ok: false, code: 'PAYMENT_CURRENCY_INVALID', reason: 'Currency must be a three-letter ISO code.' };
    }
    if (!request.destination || request.destination.length < 2) {
      return { ok: false, code: 'PAYMENT_DESTINATION_INVALID', reason: 'A destination is required.' };
    }
    if (!request.approval_digest || !/^[a-f0-9]{64}$/.test(request.approval_digest)) {
      return { ok: false, code: 'PAYMENT_APPROVAL_REQUIRED', reason: 'A payment needs a canonical payload digest that the human approval binds to.' };
    }
    return { ok: true, code: 'PAYMENT_VALID', reason: 'Payment request is well formed.' };
  }

  paymentPayloadDigest(request: Omit<PaymentRequest, 'approval_digest'>): string {
    return sha256Hex(
      canonicalJson({
        tool_name: 'execute_payment',
        amount: request.amount,
        currency: request.currency,
        destination: request.destination,
        idempotency_key: request.idempotency_key,
      }),
    );
  }

  prepare(request: PaymentRequest): { ok: boolean; code: string; reason: string; payment: PaymentRow | null } {
    const existing = this.store.getPayment(request.idempotency_key);
    if (existing) {
      return { ok: true, code: 'PAYMENT_EXISTS', reason: 'An operation with this idempotency key already exists; returning the recorded state.', payment: existing };
    }
    const valid = this.validate(request);
    if (!valid.ok) return { ok: false, code: valid.code, reason: valid.reason, payment: null };
    const digest = this.paymentPayloadDigest(request);
    if (digest !== request.approval_digest) {
      return { ok: false, code: 'PAYMENT_APPROVAL_MISMATCH', reason: 'The approval digest does not match this payment request.', payment: null };
    }
    const now = Date.now();
    const row: PaymentRow = {
      idempotency_key: request.idempotency_key,
      transaction_id: `txn_${randomUUID()}`,
      amount: request.amount,
      currency: request.currency,
      destination: request.destination,
      state: 'PREPARED',
      provider_ref: null,
      approval_digest: request.approval_digest,
      created_at: now,
      updated_at: now,
    };
    this.store.insertPayment(row);
    this.store.journalOperation(row.transaction_id, 'payment', 'PREPARED', `payment ${row.idempotency_key} prepared, not submitted`);
    return { ok: true, code: 'PAYMENT_PREPARED', reason: 'Payment prepared; not submitted.', payment: this.store.getPayment(row.idempotency_key) };
  }

  submit(idempotencyKey: string): PaymentOutcome {
    const existing = this.store.getPayment(idempotencyKey);
    if (!existing) {
      return { ok: false, code: 'PAYMENT_UNKNOWN_KEY', reason: 'No prepared payment exists for this idempotency key.', payment: null, submitted: false };
    }
    if (['OUTCOME_UNKNOWN', 'CONFIRMED', 'FAILED'].includes(existing.state)) {
      return {
        ok: existing.state !== 'FAILED',
        code: existing.state === 'OUTCOME_UNKNOWN' ? 'PAYMENT_OUTCOME_UNKNOWN' : `PAYMENT_${existing.state}`,
        reason:
          existing.state === 'OUTCOME_UNKNOWN'
            ? 'The earlier submission has an unknown outcome. It is not retried; reconcile with the provider using the original transaction id.'
            : `The payment already has state ${existing.state}.`,
        payment: existing,
        submitted: false,
      };
    }
    if (existing.state === 'IN_FLIGHT') {
      return this.markUnknown(existing, 'found IN_FLIGHT without a result; treated as outcome_unknown rather than retried');
    }
    if (!this.provider) {
      return { ok: false, code: 'PAYMENT_BROKER_UNAVAILABLE', reason: 'No payment broker is configured, so the payment is not submitted.', payment: existing, submitted: false };
    }
    const request: PaymentRequest = {
      idempotency_key: existing.idempotency_key,
      amount: existing.amount,
      currency: existing.currency,
      destination: existing.destination,
      approval_digest: existing.approval_digest ?? undefined,
    };
    this.store.updatePaymentState(idempotencyKey, 'IN_FLIGHT', existing.provider_ref);
    this.store.journalOperation(existing.transaction_id, 'payment', 'IN_FLIGHT', 'submission sent to the payment broker');
    let result: { status: 'CONFIRMED' | 'OUTCOME_UNKNOWN' | 'FAILED'; provider_ref?: string; detail?: string };
    try {
      result = this.provider.submit(request, existing.transaction_id);
    } catch (error) {
      const detail = error instanceof Error ? error.message : 'provider call threw';
      this.store.journalOperation(existing.transaction_id, 'payment', 'OUTCOME_UNKNOWN', `provider error: ${detail}`);
      return this.markUnknown({ ...existing, state: 'IN_FLIGHT' }, `provider call failed: ${detail}`);
    }
    if (result.status === 'CONFIRMED') {
      this.store.updatePaymentState(idempotencyKey, 'CONFIRMED', result.provider_ref ?? null);
      this.store.journalOperation(existing.transaction_id, 'payment', 'CONFIRMED', `confirmed by provider ${this.provider.id}`);
      return { ok: true, code: 'PAYMENT_CONFIRMED', reason: result.detail ?? 'The provider confirmed the payment.', payment: this.store.getPayment(idempotencyKey), submitted: true };
    }
    if (result.status === 'FAILED') {
      this.store.updatePaymentState(idempotencyKey, 'FAILED', result.provider_ref ?? null);
      this.store.journalOperation(existing.transaction_id, 'payment', 'FAILED', result.detail ?? 'provider reported failure');
      return { ok: false, code: 'PAYMENT_FAILED', reason: result.detail ?? 'The provider reported failure.', payment: this.store.getPayment(idempotencyKey), submitted: true };
    }
    this.store.journalOperation(existing.transaction_id, 'payment', 'OUTCOME_UNKNOWN', result.detail ?? 'provider reported outcome_unknown');
    return this.markUnknown({ ...existing, state: 'IN_FLIGHT' }, result.detail ?? 'provider reported outcome_unknown');
  }

  private markUnknown(payment: PaymentRow, detail: string): PaymentOutcome {
    this.store.updatePaymentState(payment.idempotency_key, 'OUTCOME_UNKNOWN', payment.provider_ref);
    return {
      ok: false,
      code: 'PAYMENT_OUTCOME_UNKNOWN',
      reason: `${detail}. The original transaction id ${payment.transaction_id} is preserved and no automatic retry occurs.`,
      payment: this.store.getPayment(payment.idempotency_key),
      submitted: false,
    };
  }

  /** Queries the provider using the original transaction id and idempotency key. */
  reconcile(idempotencyKey: string, humanReviewConfirmed = false): PaymentOutcome {
    const existing = this.store.getPayment(idempotencyKey);
    if (!existing) {
      return { ok: false, code: 'PAYMENT_UNKNOWN_KEY', reason: 'No payment exists for this idempotency key.', payment: null, submitted: false };
    }
    if (existing.state !== 'OUTCOME_UNKNOWN' && existing.state !== 'IN_FLIGHT') {
      return { ok: true, code: `PAYMENT_${existing.state}`, reason: `The payment is already ${existing.state}.`, payment: existing, submitted: false };
    }
    if (!this.provider) {
      return { ok: false, code: 'PAYMENT_BROKER_UNAVAILABLE', reason: 'No payment broker is configured, so the outcome cannot be queried.', payment: existing, submitted: false };
    }
    const result = this.provider.query(idempotencyKey, existing.transaction_id);
    if (result.status === 'CONFIRMED') {
      this.store.updatePaymentState(idempotencyKey, 'CONFIRMED', result.provider_ref ?? existing.provider_ref);
      this.store.journalOperation(existing.transaction_id, 'payment', 'RECONCILED', 'provider query confirmed the payment');
      return { ok: true, code: 'PAYMENT_RECONCILED', reason: 'The provider confirmed the original transaction.', payment: this.store.getPayment(idempotencyKey), submitted: false };
    }
    if (result.status === 'FAILED') {
      this.store.updatePaymentState(idempotencyKey, 'FAILED', result.provider_ref ?? existing.provider_ref);
      this.store.journalOperation(existing.transaction_id, 'payment', 'RECONCILED', 'provider query reported failure');
      return { ok: false, code: 'PAYMENT_RECONCILED_FAILED', reason: 'The provider reported that the transaction failed.', payment: this.store.getPayment(idempotencyKey), submitted: false };
    }
    return {
      ok: false,
      code: humanReviewConfirmed ? 'PAYMENT_AWAITING_PROVIDER' : 'PAYMENT_REQUIRES_HUMAN_REVIEW',
      reason: 'The provider still reports an unknown outcome; a human must review the original transaction.',
      payment: existing,
      submitted: false,
    };
  }

  list(limit = 20): PaymentRow[] {
    return this.store.listPayments(limit);
  }
}
