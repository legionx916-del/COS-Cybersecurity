/** Wire types shared by the Legion socket, the tesseract and the runtime. */

export interface LegionEvent {
  event_id: string;
  epoch: number;
  source: string;
  target: string;
  kind: string;
  timestamp: number;
  payload_sha256: string;
  linked: boolean;
}

export interface JoinRecord {
  joined: string[];
  separate: string[];
  epoch: number;
  revision: number;
  decision_id: string;
  decided_by: string;
  decided_at: number;
  phase: 'fused' | 'partial' | 'split';
  fused: boolean;
  split: boolean;
  links: string[][];
}

export interface SandboxDescriptor {
  id: string;
  label: string;
  role: string;
}

export interface KernelInfo {
  key_fingerprint: string;
  constitution: { version: string; laws: Record<string, string> };
}

export interface DecisionRecord {
  decision_id: string;
  action: string;
  sandbox: string;
  allow: boolean;
  code: string;
  reason: string;
  epoch: number;
  decided_at: number;
  actor: string;
  channel: string;
  rationale: string;
  signature: string;
}

export interface RefusalRecord {
  code: string;
  message: string;
}

export interface DispatchOutcome {
  event: LegionEvent;
  source: string;
  target: string;
  result: Record<string, unknown>;
  actor: string;
  channel: string;
}

export type ServerMessage =
  | {
      type: 'snapshot';
      epoch: number;
      published: number;
      events: LegionEvent[];
      join: JoinRecord;
      sandboxes: SandboxDescriptor[];
      kernel: KernelInfo;
    }
  | { type: 'event'; event: LegionEvent }
  | { type: 'join'; join: JoinRecord; decision: DecisionRecord }
  | { type: 'join_result'; ok: boolean; join: JoinRecord; decision: DecisionRecord; error: RefusalRecord | null }
  | {
      type: 'join_all_result';
      ok: boolean;
      join: JoinRecord;
      results: { ok: boolean; decision: DecisionRecord; error: RefusalRecord | null }[];
    }
  | ({ type: 'dispatch_result' } & DispatchOutcome)
  | ({ type: 'refusal' } & RefusalRecord)
  | { type: 'dropped'; event_id: string; epoch: number; reason: string; last_epoch: number }
  | { type: 'pong'; epoch: number };

export type ServerMessageType = ServerMessage['type'];

export function isServerMessage(value: unknown): value is ServerMessage {
  if (typeof value !== 'object' || value === null) return false;
  const type = (value as { type?: unknown }).type;
  return typeof type === 'string';
}
