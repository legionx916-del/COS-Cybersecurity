'use client';

import { useCallback, useEffect, useState } from 'react';

interface Receipt {
  receipt_id: string;
  action: string;
  subject: string;
  epoch: number;
  decision_hash: string;
  prev_hash: string;
  quorum_mask: string;
  signers: string[];
  issued_at: number;
  signature: string;
}

interface Snapshot {
  epoch: number;
  policy_version: string;
  threshold: number;
  quorum_size: number;
  nodes: string[];
  state_hash: string;
  chain_head: string;
  authorized: number;
  rejected: number;
  equivocations: number;
  transitions: number;
  certificates: number;
  mmr_root: string;
  mmr_size: number;
  watchdog: { state: 'ARMED' | 'STATE_0'; age_ms: number; window_ms: number };
  token_check: { ok: boolean; code: string; message: string } | null;
  authority_matrix: { action: string; domains: string[] }[];
  receipts: Receipt[];
  constitution: { hash: string; laws: { n: number; text: string }[]; critical_actions: string[] };
  safe_mode: { engaged: boolean; reason: string; by: string; at: number };
  ledger: {
    decision_id: string;
    at: number;
    action: string;
    agent: string;
    actor: string;
    channel: string;
    outcome: string;
    code: string;
  }[];
  approvals: { approval_id: string; action: string; approved_by: string; reason: string }[];
}

interface Decision {
  ok: boolean;
  step?: string;
  level?: number;
  code?: string;
  message?: string;
  receipt?: Receipt & {
    explain?: { agent: string; rationale: string; identity: { actor: string; channel: string; origin: string }; laws: { law: number; verdict: string }[] };
  };
}

const SCENARIOS = [
  { id: 'authorized', label: 'Authorize a quote', tone: 'primary' },
  { id: 'unauthorized', label: 'Forbidden action', tone: '' },
  { id: 'stale_epoch', label: 'Replay a stale epoch', tone: '' },
  { id: 'no_quorum', label: 'Under-quorum signature', tone: '' },
  { id: 'unattested', label: 'Unattested node', tone: '' },
];

const OPERATIONS = [
  { id: 'advance_epoch', label: 'Advance epoch (root-signed bundle)' },
  { id: 'replay', label: 'Forensic replay from genesis' },
  { id: 'redteam', label: 'Run adversarial drill' },
];

function short(value: string, size = 16) {
  if (!value) return '—';
  return value.length > size ? `${value.slice(0, size)}…` : value;
}

export default function CosConsole() {
  const [state, setState] = useState<Snapshot | null>(null);
  const [decision, setDecision] = useState<Decision | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  const load = useCallback(async () => {
    try {
      const res = await fetch('/api/cos', { cache: 'no-store' });
      setState(await res.json());
    } catch {
      setError('Engine unreachable.');
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const [operation, setOperation] = useState<{
    label: string;
    detail: string;
    attacks?: { attack: string; blocked: boolean; code: string }[];
  } | null>(null);

  const runOperation = async (id: string, label: string) => {
    setBusy(true);
    setError('');
    try {
      const res = await fetch('/api/cos', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ operation: id, migration: 'policy-root:migrate-to-post-quantum' }),
      });
      const data = await res.json();
      if (data.error) {
        setError(data.error);
      } else {
        const result = data.result as Record<string, unknown>;
        const attacks = id === 'redteam' ? (result.attacks as { attack: string; blocked: boolean; code: string }[]) : undefined;
        setOperation({
          label,
          attacks,
          detail:
            id === 'advance_epoch'
              ? `epoch ${String(result.epoch)} · ${String(result.code)} · ${result.ok ? 'transition record written' : 'refused'}`
              : id === 'redteam'
                ? `${String(result.blocked)} of ${String(result.total)} attacks blocked · ${result.passed ? 'no path through' : 'a path survived'}`
                : result.ok
                  ? `chain verified · ${String(result.transitions)} transitions · ${String(result.certificates)} certificates · ${String(result.tokens)} tokens · no faults`
                  : `faults: ${(result.faults as string[]).join('; ')}`,
        });
        setDecision(null);
        setState(data.state);
      }
    } catch {
      setError('Engine unreachable.');
    } finally {
      setBusy(false);
    }
  };

  const toggleSafeMode = async (engage: boolean) => {
    setBusy(true);
    setError('');
    try {
      const res = await fetch('/api/cos', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          operation: engage ? 'safe_mode' : 'release_safe_mode',
          reason: 'operator engaged the interlock from the console',
        }),
      });
      const data = await res.json();
      setOperation({
        label: engage ? 'Safe mode engaged' : 'Safe mode released',
        detail: engage
          ? 'issuance severed · Trinity, external APIs and autonomous execution isolated · logs preserved'
          : 'issuance restored by a human operator',
      });
      setDecision(null);
      setState(data.state);
    } catch {
      setError('Engine unreachable.');
    } finally {
      setBusy(false);
    }
  };

  const run = async (scenario: string) => {
    setBusy(true);
    setError('');
    try {
      const res = await fetch('/api/cos', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ scenario, subject: 'Northgate Medical Group' }),
      });
      const data = await res.json();
      if (data.error) {
        setError(data.error);
      } else {
        setDecision(data.decision);
        setState(data.state);
      }
    } catch {
      setError('Engine unreachable.');
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="panel" style={{ marginBottom: 16 }}>
      <div className="panel-head">
        <h2 className="panel-title">live engine · running in this app</h2>
        <span className="tag">{state ? `epoch ${state.epoch}` : 'connecting'}</span>
      </div>

      {state?.safe_mode.engaged ? (
        <div className="decision fail" style={{ marginBottom: 12 }}>
          <div className="decision-head">
            <span>safe mode engaged</span>
            <span>human override</span>
          </div>
          <div>
            issuance severed by {state.safe_mode.by} — {state.safe_mode.reason}. Trinity, external APIs and
            autonomous execution are isolated; logs are preserved.
          </div>
          <button type="button" className="btn primary" style={{ marginTop: 10 }} onClick={() => void toggleSafeMode(false)} disabled={busy}>
            Release safe mode
          </button>
        </div>
      ) : (
        <button type="button" className="btn" style={{ marginBottom: 12 }} onClick={() => void toggleSafeMode(true)} disabled={busy}>
          Engage safe mode
        </button>
      )}

      <div className="cos-console">
        <div className="cos-stats">
          <div className="cos-stat">
            <span>policy root</span>
            <b>{state?.policy_version ?? '—'}</b>
          </div>
          <div className="cos-stat">
            <span>quorum</span>
            <b>{state ? `${state.threshold}-of-${state.quorum_size}` : '—'}</b>
          </div>
          <div className="cos-stat">
            <span>authorized / rejected</span>
            <b>
              {state ? `${state.authorized} / ${state.rejected}` : '—'}
            </b>
          </div>
          <div className="cos-stat">
            <span>dsec state hash</span>
            <b title={state?.state_hash}>{short(state?.state_hash ?? '')}</b>
          </div>
          <div className="cos-stat">
            <span>chain head</span>
            <b title={state?.chain_head}>{short(state?.chain_head ?? '')}</b>
          </div>
          <div className="cos-stat">
            <span>mmr root / leaves</span>
            <b title={state?.mmr_root}>
              {state ? `${short(state.mmr_root)} · ${state.mmr_size}` : '—'}
            </b>
          </div>
          <div className="cos-stat">
            <span>certificates / transitions</span>
            <b>{state ? `${state.certificates} / ${state.transitions}` : '—'}</b>
          </div>
          <div className="cos-stat">
            <span>interlock</span>
            <b>{state ? `${state.watchdog.state} · ${Math.round(state.watchdog.age_ms / 1000)}s` : '—'}</b>
          </div>
        </div>

        <div className="scenarios">
          {SCENARIOS.map((s) => (
            <button
              key={s.id}
              type="button"
              className={s.tone === 'primary' ? 'btn primary' : 'btn'}
              onClick={() => void run(s.id)}
              disabled={busy}
            >
              {s.label}
            </button>
          ))}
        </div>

        <div className="scenarios" style={{ marginTop: 10 }}>
          {OPERATIONS.map((op) => (
            <button
              key={op.id}
              type="button"
              className="btn"
              onClick={() => void runOperation(op.id, op.label)}
              disabled={busy}
            >
              {op.label}
            </button>
          ))}
        </div>

        {error ? <p className="empty" style={{ padding: 0 }}>{error}</p> : null}

        {operation ? (
          <div className="decision pass">
            <div className="decision-head">
              <span>{operation.label}</span>
              <span>kernel</span>
            </div>
            <div className="hash">{operation.detail}</div>
            {operation.attacks ? (
              <table className="receipts" style={{ marginTop: 10 }}>
                <thead>
                  <tr>
                    <th>attack</th>
                    <th>held at</th>
                    <th>verdict</th>
                  </tr>
                </thead>
                <tbody>
                  {operation.attacks.map((attack) => (
                    <tr key={attack.attack}>
                      <td>{attack.attack}</td>
                      <td className="hash">{attack.code}</td>
                      <td>{attack.blocked ? 'blocked' : 'survived'}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            ) : null}
          </div>
        ) : null}

        {state?.token_check ? (
          <div className="hash" style={{ marginTop: 10 }}>
            token vm · {state.token_check.ok ? 'ALLOW' : 'DENY'} · {state.token_check.code} —{' '}
            {state.token_check.message}
          </div>
        ) : null}

        {decision ? (
          <div className={decision.ok ? 'decision pass' : 'decision fail'}>
            <div className="decision-head">
              <span>{decision.ok ? 'authorized · verification receipt issued' : 'refused · typed verify error'}</span>
              <span>{decision.ok ? 'Φ satisfied' : `level ${decision.level}`}</span>
            </div>
            {decision.ok && decision.receipt ? (
              <>
                <div>
                  {decision.receipt.action} · {decision.receipt.subject} · epoch {decision.receipt.epoch} ·{' '}
                  quorum {decision.receipt.quorum_mask}
                </div>
                <div className="hash">decision {short(decision.receipt.decision_hash, 40)}</div>
                <div className="hash">prev&nbsp;&nbsp;&nbsp;&nbsp; {short(decision.receipt.prev_hash, 40)}</div>
                <div className="hash">signature {short(decision.receipt.signature, 40)}</div>
                {decision.receipt.explain ? (
                  <div className="hash">
                    explain · agent {decision.receipt.explain.agent} · {decision.receipt.explain.identity.channel}{' '}
                    {decision.receipt.explain.identity.actor} · laws passed{' '}
                    {decision.receipt.explain.laws.map((law) => law.law).join(', ')}
                  </div>
                ) : null}
              </>
            ) : (
              <>
                <div>
                  {decision.step} · <code>{decision.code}</code>
                </div>
                <div className="hash">{decision.message}</div>
              </>
            )}
          </div>
        ) : (
          <p className="empty" style={{ padding: 0 }}>
            Run a request against the live chain. Failures return the exact step and fault class — nothing
            is silently booleans.
          </p>
        )}

        {state && state.receipts.length > 0 ? (
          <table className="receipts" style={{ marginTop: 14 }}>
            <thead>
              <tr>
                <th>action</th>
                <th>subject</th>
                <th>epoch</th>
                <th>decision hash</th>
              </tr>
            </thead>
            <tbody>
              {state.receipts.slice(0, 4).map((r) => (
                <tr key={r.receipt_id}>
                  <td>{r.action}</td>
                  <td>{r.subject}</td>
                  <td>{r.epoch}</td>
                  <td className="hash">{short(r.decision_hash, 24)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        ) : null}
      </div>
    </section>
  );
}
