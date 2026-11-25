'use client';

import { useCallback, useEffect, useState } from 'react';
import AppShell from '@/components/AppShell';
import { api, ApiError, formatDate } from '@/lib/client';

interface StoreEntry {
  label: string;
  path: string;
  state?: 'present' | 'absent';
  error?: string;
  store?: {
    encryption: string;
    opportunities: number;
    contacts: number;
    drafts: number;
    accounts: number;
    audit_entries: number;
    negotiations: number;
    signals: number;
    deals: number;
  };
  identity?: { users: number; memberships: number; sessions: number; audit_entries: number };
}

interface Snapshot {
  directory: string;
  created_at: string;
  label?: string;
  git_head?: string;
  git_tags?: string[];
  verdict: string;
  changed: string[];
  totals?: Record<string, number>;
}

interface Checkpoint {
  tag: string;
  commit: string;
  created_at: string;
}

interface PreservationStatus {
  head: string;
  branch: string;
  dirty: boolean;
  checkpoints: Checkpoint[];
  stores: StoreEntry[];
  snapshots: Snapshot[];
  preservation_dir: string;
  data_dir: string;
  checked_at: string;
}

function verdictClass(verdict: string): string {
  if (verdict === 'PASS') return 'bg-emerald-500/10 text-emerald-300';
  if (verdict === 'CHANGED') return 'bg-amber-500/10 text-amber-200';
  return 'bg-zinc-800 text-zinc-300';
}

export default function PreservationPanel() {
  return (
    <AppShell>
      <PreservationBody />
    </AppShell>
  );
}

function PreservationBody() {
  const [status, setStatus] = useState<PreservationStatus | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const data = await api<PreservationStatus>('preservation/status');
      setStatus(data);
      setError(null);
    } catch (err) {
      setError(err instanceof ApiError && err.status === 403 ? 'Preservation status is visible to installation owners only.' : (err as Error).message);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="text-xl font-semibold text-zinc-100">Preservation</h1>
          <p className="mt-1 text-xs text-zinc-500">
            Read-only view of the Preservation &amp; Upgrade Manager. Snapshots are still taken from the command line, never from the browser.
          </p>
        </div>
        <button onClick={() => void load()} className="rounded border border-zinc-700 px-3 py-1.5 text-xs text-zinc-300 hover:border-zinc-500">
          {loading ? 'Refreshing…' : 'Refresh'}
        </button>
      </div>

      {error && <p className="rounded border border-amber-500/30 bg-amber-500/5 px-3 py-2 text-xs text-amber-200">{error}</p>}

      {status && (
        <>
          <div className="grid gap-3 sm:grid-cols-3">
            <div className="rounded-lg border border-zinc-800 bg-zinc-950 p-4">
              <p className="text-[10px] uppercase tracking-[0.18em] text-zinc-500">Current checkpoint</p>
              <p className="mt-2 font-mono text-lg text-zinc-100">{status.head || '—'}</p>
              <p className="mt-1 text-[11px] text-zinc-500">
                {status.branch || 'unknown branch'} · {status.dirty ? 'uncommitted changes' : 'working tree clean'}
              </p>
            </div>
            <div className="rounded-lg border border-zinc-800 bg-zinc-950 p-4">
              <p className="text-[10px] uppercase tracking-[0.18em] text-zinc-500">Checkpoints</p>
              <p className="mt-2 text-lg text-zinc-100">{status.checkpoints.length}</p>
              <p className="mt-1 truncate text-[11px] text-zinc-500">{status.checkpoints.slice(0, 4).map((item) => item.tag).join(' · ')}</p>
            </div>
            <div className="rounded-lg border border-zinc-800 bg-zinc-950 p-4">
              <p className="text-[10px] uppercase tracking-[0.18em] text-zinc-500">Snapshots on this install</p>
              <p className="mt-2 text-lg text-zinc-100">{status.snapshots.length}</p>
              <p className="mt-1 text-[11px] text-zinc-500">{status.preservation_dir}</p>
            </div>
          </div>

          <section className="rounded-lg border border-zinc-800 bg-zinc-950">
            <div className="border-b border-zinc-800 px-4 py-2.5">
              <h2 className="text-xs font-semibold uppercase tracking-[0.18em] text-zinc-400">Encrypted stores</h2>
            </div>
            <div className="divide-y divide-zinc-900">
              {status.stores.map((store) => (
                <div key={store.path} className="flex flex-wrap items-center justify-between gap-2 px-4 py-3 text-xs">
                  <div className="min-w-0">
                    <p className="truncate text-zinc-200">{store.label}</p>
                    <p className="truncate text-[11px] text-zinc-500">{store.path}</p>
                  </div>
                  <p className="text-[11px] text-zinc-400">
                    {store.error ? (
                      <span className="text-amber-300">{store.error}</span>
                    ) : store.identity ? (
                      `${store.identity.users} users · ${store.identity.memberships} memberships · ${store.identity.sessions} sessions`
                    ) : store.store ? (
                      `${store.store.opportunities} orgs · ${store.store.drafts} drafts · ${store.store.audit_entries} audit · ${store.store.encryption}`
                    ) : (
                      store.state ?? '—'
                    )}
                  </p>
                </div>
              ))}
            </div>
          </section>

          <section className="rounded-lg border border-zinc-800 bg-zinc-950">
            <div className="border-b border-zinc-800 px-4 py-2.5">
              <h2 className="text-xs font-semibold uppercase tracking-[0.18em] text-zinc-400">Snapshots and verdicts</h2>
            </div>
            {status.snapshots.length === 0 ? (
              <p className="px-4 py-6 text-xs text-zinc-500">
                No snapshots yet. Run <code className="text-zinc-300">./scripts/isi-preserve.sh</code> on the host before the next upgrade.
              </p>
            ) : (
              <div className="divide-y divide-zinc-900">
                {status.snapshots.map((snapshot) => (
                  <div key={snapshot.directory} className="flex flex-wrap items-center gap-3 px-4 py-3 text-xs">
                    <div className="min-w-0 flex-1">
                      <p className="truncate text-zinc-200">
                        {snapshot.label || snapshot.directory} <span className="text-[11px] text-zinc-500">· {formatDate(snapshot.created_at)}</span>
                      </p>
                      <p className="truncate text-[11px] text-zinc-500">
                        {snapshot.git_head ? `git ${snapshot.git_head}` : 'no git record'} ·{' '}
                        {snapshot.totals ? `${snapshot.totals.files ?? 0} files, ${snapshot.totals.users ?? 0} users, ${snapshot.totals.opportunities ?? 0} orgs` : 'no totals'}
                        {snapshot.changed.length > 0 && ` · changed: ${snapshot.changed.join(', ')}`}
                      </p>
                    </div>
                    <span className={`rounded px-1.5 py-0.5 text-[10px] uppercase tracking-wider ${verdictClass(snapshot.verdict)}`}>{snapshot.verdict.replaceAll('_', ' ')}</span>
                  </div>
                ))}
              </div>
            )}
          </section>

          <section className="rounded-lg border border-zinc-800 bg-zinc-950 p-4">
            <h2 className="text-xs font-semibold uppercase tracking-[0.18em] text-zinc-400">Before the next upgrade</h2>
            <pre className="mt-3 overflow-auto rounded bg-black/60 p-3 text-[11px] leading-relaxed text-zinc-300">{`# full run: inspect + vet + tests + snapshot + verify
./scripts/isi-preserve.sh

# with the master key so record counts are checked too
ISI_KEY_FILE=/secure/cos-master.key ./scripts/isi-preserve.sh

# rollback: stop the connector, restore the snapshot, restart
cp -a artifacts/preservation/<stamp>/data/. data/`}</pre>
            <p className="mt-3 text-[11px] leading-relaxed text-zinc-500">
              A snapshot is only proof when verification reports PASS and no record count went backwards. The manager reports what it could not verify instead of assuming it
              worked. Checked {formatDate(status.checked_at)} against {status.data_dir}.
            </p>
          </section>
        </>
      )}
    </div>
  );
}
