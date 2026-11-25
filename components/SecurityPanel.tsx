'use client';

import { useCallback, useEffect, useState } from 'react';
import AppShell, { useShell } from '@/components/AppShell';
import { api, ApiError, formatDate } from '@/lib/client';

interface SessionRow {
  id: string;
  label?: string;
  created_at: string;
  expires_at: string;
  revoked_at?: string;
  expired: boolean;
  current?: boolean;
}

interface AuditRow {
  id: string;
  at: string;
  actor_email?: string;
  actor_id?: string;
  action: string;
  subject?: string;
  detail?: string;
}

interface RotationResult {
  rotated: boolean;
  key_id_before: string;
  key_id_after: string;
}

export default function SecurityPanel() {
  return (
    <AppShell>
      <SecurityBody />
    </AppShell>
  );
}

function SecurityBody() {
  const { session, workspace, workspaces } = useShell();
  const [sessions, setSessions] = useState<SessionRow[]>([]);
  const [audit, setAudit] = useState<AuditRow[] | null>(null);
  const [auditError, setAuditError] = useState<string | null>(null);
  const [confirmName, setConfirmName] = useState('');
  const [rotation, setRotation] = useState<RotationResult | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState<string | null>(null);

  const workspaceName = workspaces.find((item) => item.id === workspace)?.name ?? workspace;
  const myRole = session.role_for[workspace];

  const load = useCallback(async () => {
    try {
      const data = await api<{ sessions: SessionRow[] }>('auth/sessions');
      setSessions(data.sessions ?? []);
    } catch (err) {
      setError((err as Error).message);
    }
    try {
      const data = await api<{ audit: AuditRow[] }>('auth/audit');
      setAudit(data.audit ?? []);
      setAuditError(null);
    } catch (err) {
      setAudit([]);
      setAuditError(err instanceof ApiError && err.status === 403 ? 'The identity audit is owner-only.' : (err as Error).message);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  async function revoke(row: SessionRow) {
    setBusy(row.id);
    setError(null);
    setNotice(null);
    try {
      await api(`auth/sessions/${row.id}`, { method: 'DELETE' });
      if (row.current) {
        window.location.href = '/signin';
        return;
      }
      setNotice('Session revoked. Any client still holding that token is refused immediately.');
      await load();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(null);
    }
  }

  async function rotateKey(event: React.FormEvent) {
    event.preventDefault();
    if (confirmName.trim() !== workspaceName.trim()) {
      setError('Type the workspace name exactly to confirm the rotation.');
      return;
    }
    setBusy('rotate');
    setError(null);
    setNotice(null);
    setRotation(null);
    try {
      const data = await api<RotationResult>(`workspaces/${workspace}/rotate-key`, { method: 'POST', body: '{}' });
      setRotation(data);
      setConfirmName('');
      setNotice('Workspace data key rotated. Existing records were re-encrypted atomically and remain readable.');
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(null);
    }
  }

  return (
    <div className="space-y-5">
      <div>
        <h1 className="text-xl font-semibold text-zinc-100">Security</h1>
        <p className="mt-1 text-xs text-zinc-500">
          Sessions, identity activity and workspace keys. The application uses individual sessions: the shared connector token cannot reach a console route.
        </p>
      </div>

      {notice && <p className="rounded border border-emerald-500/30 bg-emerald-500/5 px-3 py-2 text-xs text-emerald-200">{notice}</p>}
      {error && <p className="rounded border border-amber-500/30 bg-amber-500/5 px-3 py-2 text-xs text-amber-200">{error}</p>}

      <div className="grid gap-4 lg:grid-cols-2">
        <section className="rounded-lg border border-zinc-800 bg-zinc-950">
          <div className="border-b border-zinc-800 px-4 py-2.5">
            <h2 className="text-xs font-semibold uppercase tracking-[0.18em] text-zinc-400">Your sessions</h2>
          </div>
          <div className="divide-y divide-zinc-900">
            {sessions.map((row) => {
              const active = !row.revoked_at && !row.expired;
              return (
                <div key={row.id} className="flex flex-wrap items-center gap-2 px-4 py-3 text-xs">
                  <div className="min-w-0 flex-1">
                    <p className="truncate text-zinc-200">
                      {row.label || 'session'} {row.current && <span className="rounded bg-emerald-500/10 px-1 text-[10px] uppercase text-emerald-300">this device</span>}
                    </p>
                    <p className="truncate text-[11px] text-zinc-500">
                      started {formatDate(row.created_at)} · {active ? `expires ${formatDate(row.expires_at)}` : row.revoked_at ? `revoked ${formatDate(row.revoked_at)}` : 'expired'}
                    </p>
                  </div>
                  {active ? (
                    <button
                      onClick={() => void revoke(row)}
                      disabled={busy === row.id}
                      className="rounded border border-zinc-700 px-2 py-1 text-[11px] text-zinc-300 hover:border-red-500/50 hover:text-red-300 disabled:opacity-40"
                    >
                      {row.current ? 'Sign out' : 'Revoke'}
                    </button>
                  ) : (
                    <span className="text-[10px] uppercase text-zinc-600">inactive</span>
                  )}
                </div>
              );
            })}
            {sessions.length === 0 && <p className="px-4 py-6 text-xs text-zinc-500">No sessions listed.</p>}
          </div>
        </section>

        <section className="rounded-lg border border-zinc-800 bg-zinc-950 p-4">
          <h2 className="text-xs font-semibold uppercase tracking-[0.18em] text-zinc-400">Workspace encryption key</h2>
          <p className="mt-2 text-xs leading-relaxed text-zinc-400">
            Every workspace has its own data key, wrapped by the installation master key. Rotating replaces only this workspace&apos;s key in a single atomic write; other
            workspaces are untouched and no record is lost.
          </p>
          <p className="mt-2 text-[11px] text-zinc-500">
            Workspace: <span className="text-zinc-300">{workspaceName}</span> · your role: <span className="text-zinc-300">{myRole ?? 'none'}</span>
          </p>
          <form onSubmit={rotateKey} className="mt-3 space-y-2">
            <input
              value={confirmName}
              onChange={(event) => setConfirmName(event.target.value)}
              placeholder={`Type "${workspaceName}" to confirm`}
              className="w-full rounded border border-zinc-700 bg-black px-3 py-2 text-sm text-zinc-100 outline-none focus:border-emerald-500/60"
            />
            <button
              type="submit"
              disabled={busy === 'rotate'}
              className="rounded border border-amber-500/40 px-3 py-1.5 text-xs font-semibold text-amber-300 hover:bg-amber-500/10 disabled:opacity-40"
            >
              {busy === 'rotate' ? 'Rotating…' : 'Rotate data key'}
            </button>
          </form>
          {rotation && (
            <p className="mt-3 rounded border border-emerald-500/30 bg-emerald-500/5 px-3 py-2 text-[11px] text-emerald-200">
              key id {rotation.key_id_before} → {rotation.key_id_after}
            </p>
          )}
          <p className="mt-3 text-[11px] leading-relaxed text-zinc-500">
            Session-only enforcement (<code className="text-zinc-300">ISI_REQUIRE_SESSION=1</code>) is deliberately off. Enable it only after every console operation has
            been exercised on individual sessions; the bridge already refuses the shared token for browser requests.
          </p>
        </section>
      </div>

      <section className="rounded-lg border border-zinc-800 bg-zinc-950">
        <div className="flex items-center justify-between border-b border-zinc-800 px-4 py-2.5">
          <h2 className="text-xs font-semibold uppercase tracking-[0.18em] text-zinc-400">Identity audit</h2>
          <span className="text-[11px] text-zinc-500">{auditError ?? `${audit?.length ?? 0} events`}</span>
        </div>
        <div className="max-h-96 overflow-auto">
          <table className="w-full text-left text-xs">
            <thead className="sticky top-0 bg-zinc-950 text-[10px] uppercase tracking-wider text-zinc-500">
              <tr>
                <th className="px-4 py-2">When</th>
                <th className="px-4 py-2">Action</th>
                <th className="px-4 py-2">Actor</th>
                <th className="px-4 py-2">Detail</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-zinc-900">
              {(audit ?? []).map((row) => (
                <tr key={row.id}>
                  <td className="whitespace-nowrap px-4 py-2 text-zinc-500">{formatDate(row.at)}</td>
                  <td className="px-4 py-2 text-zinc-200">{row.action}</td>
                  <td className="px-4 py-2 text-zinc-400">{row.actor_email ?? row.actor_id ?? '—'}</td>
                  <td className="px-4 py-2 text-zinc-500">{row.subject ? `${row.subject}${row.detail ? ` · ${row.detail}` : ''}` : row.detail ?? '—'}</td>
                </tr>
              ))}
            </tbody>
          </table>
          {audit?.length === 0 && <p className="px-4 py-6 text-xs text-zinc-500">No identity events recorded.</p>}
        </div>
      </section>
    </div>
  );
}
