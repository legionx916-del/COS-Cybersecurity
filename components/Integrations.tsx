'use client';

import { useCallback, useEffect, useState } from 'react';
import AppShell, { useShell } from '@/components/AppShell';
import { api, ApiError, formatDate } from '@/lib/client';

interface Connector {
  id: string;
  name: string;
  kind: string;
  base_url?: string;
  auth_type: string;
  auth_header?: string;
  scopes: string[];
  state: string;
  has_credential: boolean;
  last_checked_at?: string;
  last_error?: string;
}

interface ActionSpec {
  name: string;
  description: string;
  class: 'read' | 'prepare' | 'write' | 'destructive';
  scope: string;
  params: string[];
  sensitive: boolean;
}

interface Action {
  id: string;
  connector_id: string;
  action: string;
  class: string;
  params?: Record<string, string>;
  status: string;
  requested_by?: string;
  approved_by?: string;
  self_approved?: boolean;
  created_at: string;
  approved_at?: string;
  approval_expires_at?: string;
  executed_at?: string;
  receipt_id?: string;
  error?: string;
}

interface Receipt {
  id: string;
  connector_id: string;
  action: string;
  class: string;
  outcome: 'ok' | 'error' | 'blocked';
  http_status?: number;
  duration_ms: number;
  requested_by?: string;
  approved_by?: string;
  evidence?: string[];
  error?: string;
  at: string;
}

interface FabricData {
  workspace: string;
  connectors: Connector[];
  catalogs: Record<string, ActionSpec[]>;
  receipts: Receipt[];
  pending: Action[];
  policy: Record<string, string>;
}

const EMPTY_CONNECTOR = {
  id: 'github',
  name: 'GitHub',
  kind: 'github',
  base_url: '',
  auth_type: 'bearer',
  scopes: ['read', 'write'],
};

function outcomeTone(outcome: string) {
  if (outcome === 'ok') return 'text-emerald-300';
  if (outcome === 'blocked') return 'text-amber-300';
  return 'text-red-300';
}

function statusTone(status: string) {
  if (status === 'executed') return 'text-emerald-300';
  if (status === 'pending_approval' || status === 'approved') return 'text-amber-300';
  return 'text-zinc-400';
}

export default function IntegrationsPanel() {
  return (
    <AppShell>
      <IntegrationsBody />
    </AppShell>
  );
}

function IntegrationsBody() {
  const { workspace, session } = useShell();
  const [data, setData] = useState<FabricData | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [form, setForm] = useState(EMPTY_CONNECTOR);
  const [secrets, setSecrets] = useState<Record<string, string>>({});
  const [selectedConnector, setSelectedConnector] = useState('');
  const [selectedAction, setSelectedAction] = useState('');
  const [params, setParams] = useState<Record<string, string>>({ owner: '', repo: '', title: '', body: '' });

  const load = useCallback(async () => {
    if (!workspace) return;
    try {
      const result = await api<FabricData>(`workspaces/${workspace}/integrations`);
      setData(result);
      setError(null);
      setSelectedConnector((current) => current || result.connectors[0]?.id || '');
    } catch (err) {
      setError(err instanceof ApiError && err.status === 403 ? 'Your role cannot view this workspace’s integrations.' : (err as Error).message);
    }
  }, [workspace]);

  useEffect(() => {
    setData(null);
    setNotice(null);
    void load();
  }, [load]);

  async function createConnector(event: React.FormEvent) {
    event.preventDefault();
    if (busy) return;
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const result = await api<{ connector: Connector }>(`workspaces/${workspace}/integrations`, {
        method: 'POST',
        body: JSON.stringify({
          id: form.id,
          name: form.name,
          kind: form.kind,
          base_url: form.base_url || undefined,
          auth_type: form.auth_type,
          scopes: form.scopes,
        }),
      });
      setNotice(`Connected ${result.connector.name}. Add its credential, then test it.`);
      await load();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  async function saveSecret(id: string) {
    const secret = (secrets[id] ?? '').trim();
    if (!secret || busy) return;
    setBusy(true);
    setError(null);
    try {
      await api(`workspaces/${workspace}/integrations/${id}/credentials`, { method: 'POST', body: JSON.stringify({ secret }) });
      setSecrets((current) => ({ ...current, [id]: '' }));
      setNotice(`Credential saved for ${id}. It is stored encrypted and never returned.`);
      await load();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  async function revokeSecret(id: string) {
    if (busy) return;
    setBusy(true);
    setError(null);
    try {
      await api(`workspaces/${workspace}/integrations/${id}/credentials`, { method: 'DELETE' });
      setNotice(`Credential revoked for ${id}. The next call fails closed.`);
      await load();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  async function testConnector(id: string) {
    if (busy) return;
    setBusy(true);
    setError(null);
    try {
      const result = await api<{ receipt: Receipt }>(`workspaces/${workspace}/integrations/${id}/test`, { method: 'POST' });
      setNotice(`Test ${result.receipt.outcome}${result.receipt.evidence?.length ? ` · ${result.receipt.evidence.join(' · ')}` : ''}`);
      await load();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  async function runAction() {
    if (busy || !selectedConnector || !selectedAction) return;
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const result = await api<{ action: Action; receipt?: Receipt; approval_required?: boolean; message?: string }>(
        `workspaces/${workspace}/integrations/actions`,
        {
          method: 'POST',
          body: JSON.stringify({
            connector_id: selectedConnector,
            action: selectedAction,
            params,
            idempotency_key: crypto.randomUUID(),
          }),
        },
      );
      if (result.approval_required) {
        setNotice(result.message ?? 'This action is waiting for approval. Nothing was sent.');
      } else {
        setNotice(`${result.action.action} ${result.receipt?.outcome ?? 'finished'}${result.receipt?.evidence?.length ? ` · ${result.receipt.evidence.join(' · ')}` : ''}`);
      }
      await load();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  async function decide(id: string, verb: 'approve' | 'reject' | 'execute') {
    if (busy) return;
    setBusy(true);
    setError(null);
    try {
      const result = await api<{ action: Action; receipt?: Receipt }>(
        `workspaces/${workspace}/integrations/actions/${id}/${verb}`,
        { method: 'POST' },
      );
      setNotice(
        verb === 'execute'
          ? `Executed ${result.action.action} · ${result.receipt?.outcome ?? 'done'}`
          : `${verb === 'approve' ? 'Approved' : 'Rejected'} ${result.action.action}`,
      );
      await load();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  const connectors = data?.connectors ?? [];
  const catalog = data?.catalogs?.[selectedConnector] ?? [];
  const activeSpec = catalog.find((item) => item.name === selectedAction);

  return (
    <div className="space-y-4" data-integrations={connectors.length}>
      <header className="rounded-lg border border-zinc-800 bg-zinc-950 p-4">
        <div className="flex flex-wrap items-end justify-between gap-3">
          <div>
            <h1 className="text-base font-semibold text-zinc-100">Tool Fabric</h1>
            <p className="mt-1 max-w-2xl text-xs leading-relaxed text-zinc-400">
              Authenticated integrations the assistant can see and request actions against. Reads run immediately; sending, writing and deleting wait for
              explicit approval. Credentials are encrypted per workspace and never returned by the API.
            </p>
          </div>
          <div className="flex flex-wrap gap-2 text-[10px] uppercase tracking-wider text-zinc-500">
            <span className="rounded border border-zinc-800 px-2 py-1">{connectors.length} connectors</span>
            <span className="rounded border border-amber-500/30 px-2 py-1 text-amber-300" data-pending={data?.pending.length ?? 0}>
              {data?.pending.length ?? 0} in approval queue
            </span>
            <span className="rounded border border-zinc-800 px-2 py-1">{data?.receipts.length ?? 0} receipts</span>
          </div>
        </div>
      </header>

      {notice && <p className="rounded border border-emerald-500/30 bg-emerald-500/5 px-3 py-2 text-xs text-emerald-200">{notice}</p>}
      {error && <p className="rounded border border-amber-500/30 bg-amber-500/5 px-3 py-2 text-xs text-amber-200">{error}</p>}

      <div className="grid gap-4 xl:grid-cols-[minmax(0,1fr)_380px]">
        <div className="min-w-0 space-y-4">
          <section className="rounded-lg border border-zinc-800 bg-zinc-950">
            <div className="flex items-center justify-between border-b border-zinc-800 px-3 py-2">
              <h2 className="text-[11px] font-semibold uppercase tracking-[0.18em] text-zinc-500">Connectors</h2>
              <span className="text-[10px] text-zinc-600">{workspace}</span>
            </div>
            <div className="divide-y divide-zinc-900">
              {connectors.length === 0 ? (
                <p className="px-3 py-4 text-xs text-zinc-500">No integrations yet. Add one on the right.</p>
              ) : (
                connectors.map((connector) => (
                  <div key={connector.id} className="space-y-2 px-3 py-3">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <div className="min-w-0">
                        <p className="break-words text-sm text-zinc-100">
                          {connector.name} <span className="text-[10px] uppercase tracking-wider text-zinc-500">{connector.kind}</span>
                        </p>
                        <p className="break-all text-[10px] text-zinc-500">
                          {connector.scopes.join(', ')} · {connector.state}
                          {connector.has_credential ? ' · credential set' : ' · no credential'}
                          {connector.base_url ? ` · ${connector.base_url}` : ''}
                        </p>
                      </div>
                      <div className="flex flex-wrap gap-1">
                        <button onClick={() => void testConnector(connector.id)} disabled={busy} className="rounded border border-zinc-700 px-2 py-1 text-[10px] text-zinc-300 hover:border-zinc-500 disabled:opacity-40">
                          Test
                        </button>
                        <button onClick={() => void revokeSecret(connector.id)} disabled={busy || !connector.has_credential} className="rounded border border-zinc-700 px-2 py-1 text-[10px] text-zinc-300 hover:border-red-500/50 hover:text-red-300 disabled:opacity-40">
                          Revoke
                        </button>
                      </div>
                    </div>
                    {connector.auth_type !== 'none' && (
                      <div className="flex flex-wrap gap-1">
                        <input
                          type="password"
                          value={secrets[connector.id] ?? ''}
                          onChange={(event) => setSecrets((current) => ({ ...current, [connector.id]: event.target.value }))}
                          placeholder={connector.has_credential ? 'Replace credential (never shown)' : 'Paste API credential'}
                          className="min-w-0 flex-1 rounded border border-zinc-700 bg-black px-2 py-1 text-[11px] text-zinc-100 outline-none focus:border-emerald-500/60"
                          autoComplete="off"
                        />
                        <button onClick={() => void saveSecret(connector.id)} disabled={busy || !(secrets[connector.id] ?? '').trim()} className="rounded border border-emerald-500/40 px-2 py-1 text-[10px] text-emerald-300 disabled:opacity-40">
                          Save
                        </button>
                      </div>
                    )}
                    {connector.last_error && <p className="text-[10px] text-amber-300/80">{connector.last_error}</p>}
                  </div>
                ))
              )}
            </div>
          </section>

          <section className="rounded-lg border border-zinc-800 bg-zinc-950">
            <div className="border-b border-zinc-800 px-3 py-2">
              <h2 className="text-[11px] font-semibold uppercase tracking-[0.18em] text-zinc-500">Request an action</h2>
            </div>
            <div className="space-y-2 p-3">
              <div className="grid gap-2 sm:grid-cols-2">
                <label className="text-[10px] text-zinc-500">
                  Connector
                  <select
                    value={selectedConnector}
                    onChange={(event) => {
                      setSelectedConnector(event.target.value);
                      setSelectedAction('');
                    }}
                    className="mt-0.5 w-full rounded border border-zinc-700 bg-zinc-900 px-1.5 py-1 text-[11px] text-zinc-200"
                  >
                    <option value="">Select…</option>
                    {connectors.map((connector) => (
                      <option key={connector.id} value={connector.id}>
                        {connector.name}
                      </option>
                    ))}
                  </select>
                </label>
                <label className="text-[10px] text-zinc-500">
                  Action
                  <select
                    value={selectedAction}
                    onChange={(event) => setSelectedAction(event.target.value)}
                    className="mt-0.5 w-full rounded border border-zinc-700 bg-zinc-900 px-1.5 py-1 text-[11px] text-zinc-200"
                  >
                    <option value="">Select…</option>
                    {catalog.map((item) => (
                      <option key={item.name} value={item.name}>
                        {item.name} ({item.class})
                      </option>
                    ))}
                  </select>
                </label>
              </div>
              {activeSpec && <p className="text-[10px] text-zinc-500">{activeSpec.description}</p>}
              {activeSpec?.params.map((param) => (
                <label key={param} className="block text-[10px] text-zinc-500">
                  {param}
                  <input
                    value={params[param] ?? ''}
                    onChange={(event) => setParams((current) => ({ ...current, [param]: event.target.value }))}
                    className="mt-0.5 w-full rounded border border-zinc-700 bg-black px-2 py-1 text-[11px] text-zinc-100 outline-none focus:border-emerald-500/60"
                  />
                </label>
              ))}
              {activeSpec && activeSpec.class !== 'read' && (
                <p className="rounded border border-amber-500/30 bg-amber-500/5 px-2 py-1 text-[10px] text-amber-200">
                  This is a {activeSpec.class} action. Requesting it creates a pending approval; nothing external runs until a person with send permission approves
                  and then executes it.
                </p>
              )}
              <button
                onClick={() => void runAction()}
                disabled={busy || !selectedConnector || !selectedAction}
                className="rounded bg-emerald-500 px-3 py-1.5 text-xs font-semibold text-black hover:bg-emerald-400 disabled:opacity-40"
              >
                {activeSpec?.class === 'read' ? 'Run read' : 'Request approval'}
              </button>
            </div>
          </section>

          <section className="rounded-lg border border-zinc-800 bg-zinc-950" data-receipts={data?.receipts.length ?? 0}>
            <div className="border-b border-zinc-800 px-3 py-2">
              <h2 className="text-[11px] font-semibold uppercase tracking-[0.18em] text-zinc-500">Execution receipts</h2>
            </div>
            {data?.receipts.length ? (
              <ul className="max-h-72 divide-y divide-zinc-900 overflow-y-auto">
                {data.receipts.map((receipt) => (
                  <li key={receipt.id} className="px-3 py-2 text-[10px]">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className={outcomeTone(receipt.outcome)}>{receipt.outcome}</span>
                      <span className="text-zinc-300">
                        {receipt.connector_id} · {receipt.action}
                      </span>
                      <span className="text-zinc-600">
                        {receipt.http_status ?? '—'} · {receipt.duration_ms}ms · {formatDate(receipt.at)}
                      </span>
                    </div>
                    {receipt.requested_by && (
                      <p className="text-zinc-500">
                        requested by {receipt.requested_by}
                        {receipt.approved_by ? ` · approved by ${receipt.approved_by}` : ''}
                      </p>
                    )}
                    {receipt.evidence?.length ? <p className="text-zinc-500">{receipt.evidence.join(' · ')}</p> : null}
                    {receipt.error && <p className="text-red-300/80">{receipt.error}</p>}
                  </li>
                ))}
              </ul>
            ) : (
              <p className="px-3 py-3 text-[11px] text-zinc-500">No receipts yet.</p>
            )}
          </section>
        </div>

        <div className="min-w-0 space-y-4">
          <section className="rounded-lg border border-zinc-800 bg-zinc-950">
            <div className="border-b border-zinc-800 px-3 py-2">
              <h2 className="text-[11px] font-semibold uppercase tracking-[0.18em] text-zinc-500">Add connector</h2>
            </div>
            <form onSubmit={createConnector} className="space-y-2 p-3">
              <div className="grid grid-cols-2 gap-2">
                <label className="text-[10px] text-zinc-500">
                  ID
                  <input value={form.id} onChange={(event) => setForm((current) => ({ ...current, id: event.target.value }))} className="mt-0.5 w-full rounded border border-zinc-700 bg-black px-2 py-1 text-[11px] text-zinc-100" />
                </label>
                <label className="text-[10px] text-zinc-500">
                  Name
                  <input value={form.name} onChange={(event) => setForm((current) => ({ ...current, name: event.target.value }))} className="mt-0.5 w-full rounded border border-zinc-700 bg-black px-2 py-1 text-[11px] text-zinc-100" />
                </label>
              </div>
              <label className="block text-[10px] text-zinc-500">
                Kind
                <select value={form.kind} onChange={(event) => setForm((current) => ({ ...current, kind: event.target.value }))} className="mt-0.5 w-full rounded border border-zinc-700 bg-zinc-900 px-1.5 py-1 text-[11px] text-zinc-200">
                  <option value="github">github</option>
                  <option value="http">http (read-only)</option>
                </select>
              </label>
              <label className="block text-[10px] text-zinc-500">
                Base URL (optional for GitHub)
                <input value={form.base_url} onChange={(event) => setForm((current) => ({ ...current, base_url: event.target.value }))} placeholder="https://api.github.com" className="mt-0.5 w-full rounded border border-zinc-700 bg-black px-2 py-1 text-[11px] text-zinc-100" />
              </label>
              <div className="flex flex-wrap gap-2 text-[10px] text-zinc-400">
                {['read', 'write', 'send', 'delete'].map((scope) => (
                  <label key={scope} className="flex items-center gap-1">
                    <input
                      type="checkbox"
                      checked={form.scopes.includes(scope)}
                      onChange={(event) =>
                        setForm((current) => ({
                          ...current,
                          scopes: event.target.checked ? [...current.scopes, scope] : current.scopes.filter((item) => item !== scope),
                        }))
                      }
                    />
                    {scope}
                  </label>
                ))}
              </div>
              <p className="text-[9px] leading-relaxed text-zinc-600">
                The fabric isolates credentials by workspace, blocks private-network targets, rate-limits each connector and opens a circuit breaker after repeated
                failures.
              </p>
              <button type="submit" disabled={busy} className="rounded bg-zinc-100 px-3 py-1.5 text-xs font-semibold text-black hover:bg-white disabled:opacity-40">
                Add connector
              </button>
            </form>
          </section>

          <section className="rounded-lg border border-zinc-800 bg-zinc-950" data-approvals={data?.pending.length ?? 0}>
            <div className="border-b border-zinc-800 px-3 py-2">
              <h2 className="text-[11px] font-semibold uppercase tracking-[0.18em] text-zinc-500">Approval queue</h2>
            </div>
            {data?.pending.length ? (
              <ul className="divide-y divide-zinc-900">
                {data.pending.map((action) => (
                  <li key={action.id} className="space-y-1 px-3 py-2 text-[10px]">
                    <div className="flex flex-wrap items-center justify-between gap-1">
                      <span className="text-zinc-200">
                        {action.connector_id} · {action.action}
                      </span>
                      <span className={statusTone(action.status)}>{action.status}</span>
                    </div>
                    <p className="text-zinc-500">
                      requested by {action.requested_by ?? 'member'} · {formatDate(action.created_at)}
                      {action.approved_by ? ` · approved by ${action.approved_by}` : ''}
                    </p>
                    {action.params && <p className="truncate text-zinc-600">{Object.entries(action.params).map(([key, value]) => `${key}=${value}`).join(' · ')}</p>}
                    <div className="flex flex-wrap gap-1 pt-1">
                      {action.status === 'pending_approval' && (
                        <>
                          <button onClick={() => void decide(action.id, 'approve')} disabled={busy} className="rounded border border-emerald-500/40 px-2 py-0.5 text-emerald-300 disabled:opacity-40">
                            Approve
                          </button>
                          <button onClick={() => void decide(action.id, 'reject')} disabled={busy} className="rounded border border-zinc-700 px-2 py-0.5 text-zinc-300 disabled:opacity-40">
                            Reject
                          </button>
                        </>
                      )}
                      {action.status === 'approved' && (
                        <button onClick={() => void decide(action.id, 'execute')} disabled={busy} className="rounded border border-amber-500/50 px-2 py-0.5 text-amber-200 disabled:opacity-40">
                          Execute
                        </button>
                      )}
                    </div>
                  </li>
                ))}
              </ul>
            ) : (
              <p className="px-3 py-3 text-[11px] text-zinc-500">Nothing is waiting. Sensitive actions appear here before they run.</p>
            )}
          </section>

          <section className="rounded-lg border border-zinc-800 bg-zinc-950 p-3 text-[10px] leading-relaxed text-zinc-500">
            <p className="uppercase tracking-wider text-zinc-500">Policy</p>
            <ul className="mt-1 space-y-1">
              {(Object.entries(data?.policy ?? {}) as [string, string][]).map(([key, value]) => (
                <li key={key}>
                  <span className="text-zinc-400">{key.replaceAll('_', ' ')}:</span> {value}
                </li>
              ))}
            </ul>
            <p className="mt-2 text-zinc-600">Signed in as {session.user?.email ?? 'member'} · {new Date().getFullYear()}</p>
          </section>
        </div>
      </div>
    </div>
  );
}
