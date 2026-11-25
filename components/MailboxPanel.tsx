'use client';

import Link from 'next/link';
import { useCallback, useEffect, useState } from 'react';
import AppShell, { useShell } from '@/components/AppShell';
import { api, formatDate } from '@/lib/client';

interface ProviderStatus {
  provider: string;
  account?: string;
  configured: boolean;
  has_access_token?: boolean;
  has_refresh_token?: boolean;
  has_password?: boolean;
  expires_at?: string | null;
  connected_at?: string | null;
  updated_at?: string | null;
  settings?: Record<string, string>;
  capabilities?: Record<string, unknown>;
}

interface Verification {
  ok?: boolean;
  provider?: string;
  detail?: string;
  checked_at?: string;
  error?: string;
}

interface ProvidersResponse {
  providers: ProviderStatus[];
  registered: string[];
  limits?: { daily_send_limit?: number; duplicate_window_hours?: number; max_draft_length?: number };
}

export default function MailboxPanel() {
  return (
    <AppShell>
      <MailboxBody />
    </AppShell>
  );
}

function MailboxBody() {
  const { workspace, workspaces } = useShell();
  const [data, setData] = useState<ProvidersResponse | null>(null);
  const [verifications, setVerifications] = useState<Record<string, Verification>>({});
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState<string | null>(null);

  const workspaceName = workspaces.find((item) => item.id === workspace)?.name ?? workspace;
  const base = `workspaces/${workspace}/partnership`;

  const load = useCallback(async () => {
    try {
      const payload = await api<ProvidersResponse>(`${base}/providers`);
      setData(payload);
      setError(null);
    } catch (err) {
      setError((err as Error).message);
    }
  }, [base]);

  useEffect(() => {
    void load();
  }, [load]);

  async function verify(provider: string) {
    setBusy(provider);
    setError(null);
    setNotice(null);
    try {
      const payload = await api<{ verification: Verification }>(`${base}/providers/${provider}/verify`, { method: 'POST', body: '{}' });
      setVerifications((current) => ({ ...current, [provider]: payload.verification }));
      setNotice(
        payload.verification?.ok
          ? `${provider} responded correctly.`
          : `${provider} did not confirm: ${payload.verification?.detail ?? payload.verification?.error ?? 'no detail returned'}`,
      );
      await load();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(null);
    }
  }

  async function disconnect(provider: string) {
    setBusy(provider);
    setError(null);
    setNotice(null);
    try {
      await api(`${base}/accounts/${provider}`, { method: 'DELETE' });
      setNotice(`${provider} credentials were removed from ${workspaceName}.`);
      await load();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(null);
    }
  }

  return (
    <div className="space-y-5">
      <div>
        <h1 className="text-xl font-semibold text-zinc-100">Mailboxes</h1>
        <p className="mt-1 text-xs text-zinc-500">
          Connections for <span className="text-zinc-300">{workspaceName}</span>. Credentials are encrypted in this workspace&apos;s own store and never returned to the browser.
        </p>
      </div>

      {notice && <p className="rounded border border-emerald-500/30 bg-emerald-500/5 px-3 py-2 text-xs text-emerald-200">{notice}</p>}
      {error && <p className="rounded border border-amber-500/30 bg-amber-500/5 px-3 py-2 text-xs text-amber-200">{error}</p>}

      <div className="rounded border border-zinc-800 bg-zinc-950 p-3 text-[11px] text-zinc-400">
        Connecting a mailbox needs credentials you supply yourself: a Google OAuth refresh token, a Microsoft Graph token, or SMTP settings. The full credential form lives on the{' '}
        <Link href={`/partnership?ws=${encodeURIComponent(workspace)}`} className="text-emerald-300 hover:underline">
          outreach page
        </Link>
        . Sending always requires a separate approval on the draft.
      </div>

      <div className="grid gap-3 md:grid-cols-3">
        {(data?.providers ?? []).map((provider) => {
          const verification = verifications[provider.provider];
          return (
            <section key={provider.provider} className="rounded-lg border border-zinc-800 bg-zinc-950 p-4">
              <div className="flex items-center justify-between">
                <h2 className="text-sm font-semibold capitalize text-zinc-200">{provider.provider}</h2>
                <span
                  className={`rounded px-1.5 py-0.5 text-[10px] uppercase tracking-wider ${
                    provider.configured ? 'bg-emerald-500/10 text-emerald-300' : 'bg-zinc-800 text-zinc-400'
                  }`}
                >
                  {provider.configured ? 'connected' : 'not connected'}
                </span>
              </div>
              <dl className="mt-3 space-y-1 text-[11px] text-zinc-500">
                <div className="flex justify-between gap-2">
                  <dt>Account</dt>
                  <dd className="truncate text-zinc-300">{provider.account || '—'}</dd>
                </div>
                <div className="flex justify-between gap-2">
                  <dt>Credential</dt>
                  <dd className="text-zinc-300">
                    {provider.has_refresh_token ? 'refresh token' : provider.has_access_token ? 'access token' : provider.has_password ? 'password' : '—'}
                  </dd>
                </div>
                <div className="flex justify-between gap-2">
                  <dt>Updated</dt>
                  <dd className="text-zinc-300">{formatDate(provider.updated_at ?? provider.connected_at)}</dd>
                </div>
              </dl>
              {verification && (
                <p className={`mt-2 rounded px-2 py-1 text-[10px] ${verification.ok ? 'bg-emerald-500/10 text-emerald-200' : 'bg-amber-500/10 text-amber-200'}`}>
                  {verification.ok ? 'verified' : 'not verified'} · {verification.detail ?? verification.error ?? 'no detail'}
                </p>
              )}
              <div className="mt-3 flex gap-2">
                <button
                  onClick={() => void verify(provider.provider)}
                  disabled={busy === provider.provider}
                  className="rounded border border-zinc-700 px-2 py-1 text-[11px] text-zinc-300 hover:border-emerald-500/40 disabled:opacity-40"
                >
                  {busy === provider.provider ? 'Testing…' : 'Test connection'}
                </button>
                {provider.configured && (
                  <button
                    onClick={() => void disconnect(provider.provider)}
                    disabled={busy === provider.provider}
                    className="rounded border border-zinc-700 px-2 py-1 text-[11px] text-zinc-400 hover:border-red-500/50 hover:text-red-300 disabled:opacity-40"
                  >
                    Disconnect
                  </button>
                )}
              </div>
            </section>
          );
        })}
      </div>

      {data?.limits && (
        <p className="text-[11px] text-zinc-500">
          Guardrails: {data.limits.daily_send_limit ?? '—'} sends/day · {data.limits.duplicate_window_hours ?? '—'}h duplicate window ·{' '}
          {data.limits.max_draft_length ?? '—'} character drafts.
        </p>
      )}
    </div>
  );
}
