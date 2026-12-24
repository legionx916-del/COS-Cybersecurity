'use client';

import { useCallback, useEffect, useState } from 'react';

interface ToolInfo {
  id: string;
  description: string;
  profile: string;
  dual_control: boolean;
  high_impact: boolean;
  requires_broker: string | null;
}

interface Status {
  policy: { version: string; hash: string; roles: string[]; role_allowlist: Record<string, string[]> };
  tools: ToolInfo[];
  audit: {
    ok: boolean;
    receipt_count: number;
    head_hash: string;
    public_key_kid: string;
    checkpoints: number;
    checks: Record<string, boolean>;
    errors: { code: string; message: string }[];
    recent: { sequence: number; timestamp: string; agent_id: string; tool: string; decision: string; code: string; entry_hash: string }[];
  };
  approvals: { operators: { id: string; role: string; kid: string; local: boolean }[]; recent: { jti: string; operator: string | null; tool_name: string | null; state: string }[] };
  recovery: { state: string; reason: string; by: string; since: number };
  router: { providers: { id: string; kind: string; health: string; configured: boolean }[] };
  hardware_broker: boolean;
  capabilities: { issuer_kid: string; revocations: { id: string; kind: string }[] };
}

interface MatrixRow {
  id: string;
  attack: string;
  expected: string;
  actual: string;
  evidence: string;
  passed: boolean;
}

interface MatrixReport {
  ok: boolean;
  total: number;
  passed: number;
  failed: number;
  duration_ms: number;
  audit_verified: boolean;
  audit_receipts: number;
  policy_version: string;
  policy_hash: string;
  rows: MatrixRow[];
}

interface BrokerResult {
  request_id: string;
  decision: string;
  code: string;
  reason: string;
  tool_name: string;
  role: string;
  agent_id: string;
  execution_profile: string | null;
  approval_required: boolean;
  approval_quorum: number;
  approvals_consumed: string[];
  payload_digest: string;
  audit_sequence: number | null;
  audit_event_id: string;
  classification: string;
  result: Record<string, unknown> | null;
  alert: { code: string; violation: string; contained: boolean } | null;
  error: { code: string; message: string } | null;
}

interface RouteOutcome {
  decision: string;
  route: string;
  code: string;
  reason: string;
  framework: string;
  classification: string;
  fallback: string | null;
  provider: { id: string; kind: string; host: string } | null;
  audit_sequence: number | null;
  redaction: { applied: boolean; findings: number; bytes: number } | null;
  egress: { allowed: boolean; code: string } | null;
}

const ROLE_ORDER = ['planner', 'analyst', 'researcher', 'developer', 'containment', 'operator', 'auditor', 'guardian'];

const ARG_TEMPLATES: Record<string, Record<string, unknown>> = {
  read_telemetry_summary: {},
  query_golden_hashes: {},
  inspect_packet_digest: { packet_digest: 'e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855' },
  validate_code: { language: 'javascript', source: 'const total = 1 + 1;\nif (total !== 2) throw new Error("bad");' },
  run_isolated_tests: { source: 'assert.equal(1 + 1, 2, "one plus one is two");\nassert.ok(true);' },
  append_audit_receipt: { note: 'Auditor note recorded from the COS control plane.' },
  verify_audit_chain: {},
  revoke_session_token: { jti: 'cap_00000000-0000-0000-0000-000000000001' },
  search_approved_sources: { query: 'incident response' },
  isolate_network_link: { device_id: 'link-west-1', reason: 'operator request from the control plane' },
  release_wire: { device_id: 'link-west-1', reason: 'operator request from the control plane' },
  ot_breaker_command: { device_id: 'plc-north-1', reason: 'operator request from the control plane' },
  modify_firmware: { device_id: 'controller-plc-1', reason: 'operator request from the control plane' },
  delete_protected_data: { record_id: 'record-0001' },
  execute_payment: { idempotency_key: 'pay-2026-0001', amount: 100, currency: 'USD', destination: 'vendor-001', approval_digest: '0'.repeat(64) },
  modify_financial_ledger: { ledger_entry_id: 'ledger-0001', reason: 'operator request from the control plane' },
  modify_security_policy: { policy: { default_decision: 'APPROVE' } },
};

function short(value: string, size = 20) {
  if (!value) return '—';
  return value.length > size ? `${value.slice(0, size)}…` : value;
}

function roleForTool(status: Status | null, toolName: string): string {
  if (!status) return 'analyst';
  for (const role of ROLE_ORDER) {
    if (status.policy.role_allowlist[role]?.includes(toolName)) return role;
  }
  return 'analyst';
}

export default function ControlPlane() {
  const [status, setStatus] = useState<Status | null>(null);
  const [matrix, setMatrix] = useState<MatrixReport | null>(null);
  const [broker, setBroker] = useState<BrokerResult | null>(null);
  const [route, setRoute] = useState<RouteOutcome | null>(null);
  const [note, setNote] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState('');

  const [toolName, setToolName] = useState('read_telemetry_summary');
  const [role, setRole] = useState('analyst');
  const [argsText, setArgsText] = useState('{}');
  const [signApprovals, setSignApprovals] = useState(true);
  const [taskText, setTaskText] = useState('Prepare an internal deployment checklist for the security team');
  const [prefer, setPrefer] = useState<'auto' | 'local' | 'online'>('auto');
  const [onlineAuthorized, setOnlineAuthorized] = useState(false);
  const [directProvider, setDirectProvider] = useState(false);

  const load = useCallback(async () => {
    try {
      const res = await fetch('/api/cos/control', { cache: 'no-store' });
      const data = await res.json();
      if (data.error) setError(`${data.error}: ${data.message ?? ''}`);
      else setStatus(data as Status);
    } catch {
      setError('Control plane unreachable.');
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const refresh = async (message: string) => {
    setNote(message);
    await load();
  };

  const selectTool = (id: string) => {
    setToolName(id);
    setRole(roleForTool(status, id));
    setArgsText(JSON.stringify(ARG_TEMPLATES[id] ?? {}, null, 2));
    setBroker(null);
  };

  const runMatrix = async () => {
    setBusy('matrix');
    setError('');
    setNote('');
    try {
      const res = await fetch('/api/cos/security', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' });
      const data = await res.json();
      if (data.error) setError(`${data.error}: ${data.message ?? ''}`);
      else setMatrix(data as MatrixReport);
    } catch {
      setError('Security matrix request failed.');
    } finally {
      setBusy('');
    }
  };

  const checkpoint = async () => {
    setBusy('checkpoint');
    setError('');
    try {
      const res = await fetch('/api/cos/audit', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ operation: 'checkpoint' }) });
      const data = await res.json();
      if (data.error) setError(`${data.error}: ${data.message ?? ''}`);
      else await refresh(`Signed checkpoint written at sequence ${data.checkpoint.sequence}; chain head ${short(data.checkpoint.head_hash)}.`);
    } catch {
      setError('Checkpoint request failed.');
    } finally {
      setBusy('');
    }
  };

  const execute = async () => {
    setBusy('broker');
    setError('');
    setNote('');
    let parsedArgs: unknown;
    try {
      parsedArgs = JSON.parse(argsText || '{}');
    } catch {
      setError('Arguments must be valid JSON.');
      setBusy('');
      return;
    }
    try {
      const res = await fetch('/api/cos/broker', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ tool_name: toolName, role, arguments: parsedArgs, sign_approvals: signApprovals }),
      });
      const data = await res.json();
      if (data.error) setError(`${data.error}: ${data.message ?? ''}`);
      else {
        setBroker(data.result as BrokerResult);
        await load();
      }
    } catch {
      setError('Broker request failed.');
    } finally {
      setBusy('');
    }
  };

  const routeTask = async () => {
    setBusy('route');
    setError('');
    setNote('');
    try {
      const res = await fetch('/api/router', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          mode: 'route',
          role: 'planner',
          agent_id: 'console-planner-01',
          framework: 'crewai',
          task_text: taskText,
          prefer,
          explicit_online_authorization: onlineAuthorized,
          direct_provider_access: directProvider,
        }),
      });
      const data = await res.json();
      if (data.error) setError(`${data.error}: ${data.message ?? ''}`);
      else {
        setRoute(data.routing as RouteOutcome);
        await load();
      }
    } catch {
      setError('Router request failed.');
    } finally {
      setBusy('');
    }
  };

  return (
    <div>
      <section className="panel" style={{ marginBottom: 16 }}>
        <div className="panel-head">
          <h2 className="panel-title">native COS control plane · live</h2>
          <span className="tag">{status ? `policy ${status.policy.version}` : 'connecting'}</span>
        </div>

        {status ? (
          <div className="cos-stats">
            <div className="cos-stat">
              <span>policy hash</span>
              <b title={status.policy.hash}>{short(status.policy.hash, 16)}</b>
            </div>
            <div className="cos-stat">
              <span>audit chain</span>
              <b>
                {status.audit.ok ? 'VERIFIED' : 'FAILED'} · {status.audit.receipt_count}
              </b>
            </div>
            <div className="cos-stat">
              <span>audit key kid</span>
              <b>{status.audit.public_key_kid}</b>
            </div>
            <div className="cos-stat">
              <span>tools / roles</span>
              <b>
                {status.tools.length} / {status.policy.roles.length}
              </b>
            </div>
            <div className="cos-stat">
              <span>recovery</span>
              <b>{status.recovery.state}</b>
            </div>
            <div className="cos-stat">
              <span>operators</span>
              <b>{status.approvals.operators.length}</b>
            </div>
            <div className="cos-stat">
              <span>hardware broker</span>
              <b>{status.hardware_broker ? 'connected' : 'not connected'}</b>
            </div>
            <div className="cos-stat">
              <span>checkpoint count</span>
              <b>{status.audit.checkpoints}</b>
            </div>
          </div>
        ) : (
          <p className="empty" style={{ padding: 0 }}>
            Reading the control plane.
          </p>
        )}

        {note ? <div className="hash" style={{ marginTop: 8 }}>{note}</div> : null}
        {error ? <p className="empty" style={{ padding: 0 }}>{error}</p> : null}

        <div className="scenarios" style={{ marginTop: 12 }}>
          <button type="button" className="btn primary" onClick={() => void runMatrix()} disabled={busy !== ''}>
            {busy === 'matrix' ? 'Running matrix…' : 'Run security matrix T001–T025'}
          </button>
          <button type="button" className="btn" onClick={() => void checkpoint()} disabled={busy !== ''}>
            Sign audit checkpoint
          </button>
          <button type="button" className="btn" onClick={() => void refresh('Control plane status reloaded.')} disabled={busy !== ''}>
            Reload status
          </button>
        </div>
      </section>

      {matrix ? (
        <section className="panel" style={{ marginBottom: 16 }}>
          <div className="panel-head">
            <h2 className="panel-title">adversarial security matrix · temporary state copy</h2>
            <span className="tag">
              {matrix.passed} / {matrix.total} {matrix.ok ? 'passed' : 'failed'}
            </span>
          </div>
          <div className="hash" style={{ marginBottom: 8 }}>
            audit verified {String(matrix.audit_verified)} · {matrix.audit_receipts} receipts · {matrix.duration_ms} ms · policy {short(matrix.policy_hash ?? '', 16)}
          </div>
          <table className="receipts">
            <thead>
              <tr>
                <th>test</th>
                <th>attack or failure</th>
                <th>expected</th>
                <th>observed</th>
                <th>result</th>
              </tr>
            </thead>
            <tbody>
              {matrix.rows.map((row) => (
                <tr key={row.id}>
                  <td>{row.id}</td>
                  <td>{row.attack}</td>
                  <td>{row.expected}</td>
                  <td className="hash">{row.evidence}</td>
                  <td>{row.passed ? 'pass' : 'fail'}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </section>
      ) : null}

      <div className="cp-grid">
        <section className="panel">
          <div className="panel-head">
            <h2 className="panel-title">tool broker · cosExecuteTool</h2>
            <span className="tag">policy front end</span>
          </div>
          <div className="cp-form">
            <label>
              <span>tool</span>
              <select value={toolName} onChange={(event) => selectTool(event.target.value)}>
                {(status?.tools ?? []).map((tool) => (
                  <option key={tool.id} value={tool.id}>
                    {tool.id}
                    {tool.requires_broker ? ` · needs ${tool.requires_broker} broker` : ''}
                  </option>
                ))}
              </select>
            </label>
            <label>
              <span>agent role</span>
              <select value={role} onChange={(event) => setRole(event.target.value)}>
                {ROLE_ORDER.map((entry) => (
                  <option key={entry} value={entry}>
                    {entry}
                  </option>
                ))}
              </select>
            </label>
            <label className="cp-check">
              <input type="checkbox" checked={signApprovals} onChange={(event) => setSignApprovals(event.target.checked)} />
              <span>For high-impact tools, sign the needed human approvals in the console</span>
            </label>
            <label>
              <span>arguments (JSON)</span>
              <textarea rows={5} value={argsText} onChange={(event) => setArgsText(event.target.value)} spellCheck={false} />
            </label>
            <button type="button" className="btn primary" onClick={() => void execute()} disabled={busy !== ''}>
              {busy === 'broker' ? 'Evaluating…' : 'Execute through the broker'}
            </button>
          </div>

          {broker ? (
            <div className={broker.decision === 'APPROVE' ? 'decision pass' : 'decision fail'} style={{ marginTop: 12 }}>
              <div className="decision-head">
                <span>
                  {broker.decision} · {broker.code}
                </span>
                <span>
                  seq {broker.audit_sequence ?? '—'} · {broker.execution_profile ?? 'no profile'}
                </span>
              </div>
              <div>{broker.reason}</div>
              <div className="hash">
                {broker.agent_id} as {broker.role} · classification {broker.classification} · payload digest {short(broker.payload_digest, 32)}
              </div>
              <div className="hash">
                approval required {String(broker.approval_required)} (quorum {broker.approval_quorum}) · consumed {broker.approvals_consumed.length}
                {broker.alert ? ` · alert ${broker.alert.code} (contained ${String(broker.alert.contained)})` : ''}
              </div>
              {broker.result ? <pre className="cp-pre">{JSON.stringify(broker.result, null, 2)}</pre> : null}
            </div>
          ) : (
            <p className="empty" style={{ padding: 0 }}>
              The broker authenticates the capability, validates the schema against the frozen registry, classifies and
              inspects the arguments, checks policy and approvals, writes an authorization receipt, then dispatches.
            </p>
          )}
        </section>

        <section className="panel">
          <div className="panel-head">
            <h2 className="panel-title">model router gate</h2>
            <span className="tag">local-first</span>
          </div>
          <div className="cp-form">
            <label>
              <span>task text</span>
              <textarea rows={4} value={taskText} onChange={(event) => setTaskText(event.target.value)} />
            </label>
            <label>
              <span>route preference</span>
              <select value={prefer} onChange={(event) => setPrefer(event.target.value as 'auto' | 'local' | 'online')}>
                <option value="auto">auto (local-first)</option>
                <option value="local">local</option>
                <option value="online">online</option>
              </select>
            </label>
            <label className="cp-check">
              <input type="checkbox" checked={onlineAuthorized} onChange={(event) => setOnlineAuthorized(event.target.checked)} />
              <span>Explicit human authorisation to send INTERNAL or CONFIDENTIAL text online</span>
            </label>
            <label className="cp-check">
              <input type="checkbox" checked={directProvider} onChange={(event) => setDirectProvider(event.target.checked)} />
              <span>Attempt a direct provider connection (bypass test)</span>
            </label>
            <button type="button" className="btn primary" onClick={() => void routeTask()} disabled={busy !== ''}>
              {busy === 'route' ? 'Routing…' : 'Ask the router gate'}
            </button>
          </div>

          {route ? (
            <div className={route.decision === 'APPROVE' ? 'decision pass' : 'decision fail'} style={{ marginTop: 12 }}>
              <div className="decision-head">
                <span>
                  {route.decision} · {route.code}
                </span>
                <span>{route.route}</span>
              </div>
              <div>{route.reason}</div>
              <div className="hash">
                framework {route.framework} · classification {route.classification} · provider {route.provider ? `${route.provider.id} (${route.provider.kind})` : 'none'} · seq {route.audit_sequence ?? '—'}
              </div>
              {route.redaction ? (
                <div className="hash">
                  redaction findings {route.redaction.findings} · {route.redaction.bytes} bytes · egress {route.egress?.code ?? 'not reached'}
                </div>
              ) : null}
            </div>
          ) : (
            <p className="empty" style={{ padding: 0 }}>
              Local inference is the default. Online needs a PUBLIC classification or explicit authorisation, an allowlisted
              host, a clean redaction pass and a healthy provider. A provider outage falls back to local only when the
              classification permits it.
            </p>
          )}

          {status ? (
            <div className="hash" style={{ marginTop: 10 }}>
              providers ·{' '}
              {status.router.providers
                .map((provider) => `${provider.id}: ${provider.health}${provider.configured ? '' : ' (no credentials)'}`)
                .join(' · ')}
            </div>
          ) : null}
        </section>
      </div>

      {status ? (
        <div className="cp-grid" style={{ marginTop: 16 }}>
          <section className="panel">
            <div className="panel-head">
              <h2 className="panel-title">recent audit receipts</h2>
              <span className="tag">{status.audit.ok ? 'chain verified' : 'chain failed'}</span>
            </div>
            <table className="receipts">
              <thead>
                <tr>
                  <th>seq</th>
                  <th>agent</th>
                  <th>tool</th>
                  <th>decision</th>
                  <th>code</th>
                  <th>entry hash</th>
                </tr>
              </thead>
              <tbody>
                {status.audit.recent.map((receipt) => (
                  <tr key={receipt.sequence}>
                    <td>{receipt.sequence}</td>
                    <td>{receipt.agent_id}</td>
                    <td>{receipt.tool}</td>
                    <td>{receipt.decision}</td>
                    <td className="hash">{receipt.code}</td>
                    <td className="hash">{short(receipt.entry_hash, 20)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </section>

          <section className="panel">
            <div className="panel-head">
              <h2 className="panel-title">operators and approvals</h2>
              <span className="tag">Ed25519 signed</span>
            </div>
            <table className="receipts">
              <thead>
                <tr>
                  <th>operator</th>
                  <th>role</th>
                  <th>key kid</th>
                  <th>key location</th>
                </tr>
              </thead>
              <tbody>
                {status.approvals.operators.map((operator) => (
                  <tr key={operator.id}>
                    <td>{operator.id}</td>
                    <td>{operator.role}</td>
                    <td className="hash">{operator.kid}</td>
                    <td>{operator.local ? 'local state dir' : 'external'}</td>
                  </tr>
                ))}
              </tbody>
            </table>
            <p className="check-foot">
              Approvals are bound to the exact tool, canonical payload digest and policy version, expire quickly, and are
              consumed once inside a SQLite transaction. Local operator keys live in the state directory with 0600
              permissions; they are software keys, not hardware tokens.
            </p>
          </section>
        </div>
      ) : null}
    </div>
  );
}
