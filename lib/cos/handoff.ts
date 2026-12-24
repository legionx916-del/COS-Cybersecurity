import { randomUUID } from 'node:crypto';
import { digestJson } from './canonical';
import type { CapabilityAuthority, CapabilityClaims, SignedCapability } from './capabilities';
import type { StateStore } from './state-store';

/**
 * Inter-agent handoff validation.
 *
 * A handoff between agents (or frameworks) carries the task id, sender, receiver, role, requested
 * operation, schema version, payload digest, trace id, expiration and authorization context.
 * Validation confirms the payload matches the digest, both tokens verify for the same session,
 * the operation is inside the sender's authorization and inside the receiver's capabilities, and
 * the handoff has not expired or been replayed. A delegated task cannot gain new permissions.
 */

export interface HandoffEnvelope {
  handoff_id: string;
  task_id: string;
  from: string;
  to: string;
  role: string;
  operation: string;
  schema_version: string;
  payload_digest: string;
  trace_id: string;
  issued_at: number;
  expires_at: number;
  nonce: string;
  auth_context: {
    capability_jti: string;
    session_id: string;
    capabilities: string[];
  };
}

export interface HandoffInput {
  task_id: string;
  from: string;
  to: string;
  operation: string;
  payload: unknown;
  sender_token: SignedCapability;
  trace_id?: string;
  ttl_ms?: number;
  now?: number;
}

export type HandoffVerdict =
  | { ok: true; envelope: HandoffEnvelope }
  | { ok: false; code: string; message: string };

export function createHandoff(input: HandoffInput): HandoffEnvelope {
  const now = input.now ?? Date.now();
  if (!input.task_id || !input.from || !input.to || !input.operation) {
    throw new Error('task_id, from, to and operation are required.');
  }
  const ttl = Math.max(1000, Math.min(input.ttl_ms ?? 120_000, 600_000));
  const capabilities = [...input.sender_token.claims.capabilities];
  if (!capabilities.includes(input.operation)) {
    throw new Error(`Sender ${input.from} does not hold capability ${input.operation}; it cannot delegate it.`);
  }
  return {
    handoff_id: `hnd_${randomUUID()}`,
    task_id: input.task_id,
    from: input.from,
    to: input.to,
    role: input.sender_token.claims.role,
    operation: input.operation,
    schema_version: '1.0',
    payload_digest: digestJson(input.payload),
    trace_id: input.trace_id ?? `trc_${randomUUID()}`,
    issued_at: now,
    expires_at: now + ttl,
    nonce: randomUUID(),
    auth_context: {
      capability_jti: input.sender_token.claims.jti,
      session_id: input.sender_token.claims.session_id,
      capabilities: capabilities.slice(0, 64),
    },
  };
}

export function validateHandoff(
  envelope: HandoffEnvelope,
  input: {
    payload: unknown;
    sender_token: SignedCapability;
    receiver_token: SignedCapability;
    authority: CapabilityAuthority;
    store: StateStore;
    audience: string;
    now?: number;
  },
): HandoffVerdict {
  const nowMs = input.now ?? Date.now();
  const nowSeconds = Math.floor(nowMs / 1000);
  const required: (keyof HandoffEnvelope)[] = [
    'handoff_id',
    'task_id',
    'from',
    'to',
    'role',
    'operation',
    'schema_version',
    'payload_digest',
    'trace_id',
    'issued_at',
    'expires_at',
    'nonce',
  ];
  for (const field of required) {
    if (!envelope || envelope[field] === undefined || envelope[field] === null || envelope[field] === '') {
      return { ok: false, code: 'HANDOFF_INCOMPLETE', message: `The handoff is missing ${field}.` };
    }
  }
  if (!envelope.auth_context || !envelope.auth_context.capability_jti || !envelope.auth_context.session_id) {
    return { ok: false, code: 'HANDOFF_AUTH_CONTEXT_MISSING', message: 'The handoff carries no authorization context.' };
  }
  if (envelope.issued_at > nowMs + 5000) {
    return { ok: false, code: 'HANDOFF_NOT_YET_VALID', message: 'The handoff was issued in the future.' };
  }
  if (envelope.expires_at <= nowMs) {
    return { ok: false, code: 'HANDOFF_EXPIRED', message: 'The handoff has expired.' };
  }
  if (envelope.role !== input.sender_token.claims.role) {
    return { ok: false, code: 'HANDOFF_ROLE_SPOOFED', message: 'The handoff role does not match the sender token.' };
  }
  if (envelope.auth_context.capability_jti !== input.sender_token.claims.jti) {
    return { ok: false, code: 'HANDOFF_SENDER_TOKEN_MISMATCH', message: 'The handoff authorization context does not match the sender token.' };
  }
  if (envelope.auth_context.session_id !== input.receiver_token.claims.session_id) {
    return { ok: false, code: 'HANDOFF_SESSION_MISMATCH', message: 'Sender and receiver are not bound to the same session.' };
  }
  if (envelope.from !== input.sender_token.claims.sub) {
    return { ok: false, code: 'HANDOFF_SENDER_MISMATCH', message: 'The sender does not match the sender token subject.' };
  }
  if (envelope.to !== input.receiver_token.claims.sub) {
    return { ok: false, code: 'HANDOFF_RECEIVER_MISMATCH', message: 'The receiver does not match the receiver token subject.' };
  }

  const sender = input.authority.verify(input.sender_token, {
    audience: input.audience,
    role: input.sender_token.claims.role,
    operation: envelope.operation,
    session_id: input.sender_token.claims.session_id,
    agent_id: envelope.from,
    now: nowSeconds,
  });
  if (!sender.ok) return { ok: false, code: (sender as { code: string }).code, message: (sender as { message: string }).message };

  const receiver = input.authority.verify(input.receiver_token, {
    audience: input.audience,
    role: input.receiver_token.claims.role,
    operation: envelope.operation,
    session_id: input.sender_token.claims.session_id,
    agent_id: envelope.to,
    now: nowSeconds,
  });
  if (!receiver.ok) return { ok: false, code: (receiver as { code: string }).code, message: (receiver as { message: string }).message };

  for (const capability of envelope.auth_context.capabilities) {
    if (!sender.claims.capabilities.includes(capability)) {
      return { ok: false, code: 'HANDOFF_PRIVILEGE_ESCALATION', message: `The handoff claims capability ${capability}, which the sender does not hold.` };
    }
  }

  let actualDigest: string;
  try {
    actualDigest = digestJson(input.payload);
  } catch {
    return { ok: false, code: 'HANDOFF_PAYLOAD_UNREADABLE', message: 'The handoff payload cannot be canonicalised.' };
  }
  if (actualDigest !== envelope.payload_digest) {
    return { ok: false, code: 'HANDOFF_PAYLOAD_MISMATCH', message: 'The handoff payload does not match its recorded digest.' };
  }

  const replayKey = `handoff:${envelope.nonce}`;
  if (input.store.getKv(replayKey)) {
    return { ok: false, code: 'HANDOFF_REPLAY', message: 'This handoff has already been presented.' };
  }
  input.store.setKv(replayKey, `${nowMs}`);

  return { ok: true, envelope };
}

export type { CapabilityClaims };
