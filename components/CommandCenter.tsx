'use client';

import Link from 'next/link';
import { useCallback, useEffect, useState } from 'react';
import AppShell, { useShell } from '@/components/AppShell';
import { api, ApiError, formatDate, formatMoney } from '@/lib/client';

interface Forecast {
  open_deals: number;
  won_deals: number;
  weighted_total_cents?: number;
  currency?: string;
  currencies?: { currency: string; weighted_cents: number; realized_cents: number; contracted_cents: number; open_value_cents: number }[];
  next_actions_due?: number;
}

interface FollowUps {
  overdue: number;
  due: { organization: string; action: string; due?: string; days_overdue?: number }[];
}

interface Draft {
  id: string;
  organization: string;
  status: string;
  subject?: string;
}

interface Negotiation {
  id: string;
  organization: string;
  status: string;
  agreement_ref?: string;
}

interface Opportunity {
  id: string;
  organization: string;
  stage: string;
  compatibility: number;
}

interface Signal {
  id: string;
  organization: string;
  claim: string;
  source: string;
  created_at: string;
}

interface NextAction {
  opportunity_id: string;
  organization: string;
  action: string;
  kind: string;
  priority: number;
  overdue: boolean;
  reasons?: string[];
}

interface AuditEntry {
  at: string;
  actor: string;
  action: string;
  subject?: string;
  detail?: string;
}

interface WorkspaceDetail {
  id: string;
  name: string;
  slug: string;
  default: boolean;
  opportunities: number;
  drafts: number;
  pending_approval: number;
}

function Card({ label, value, hint, tone = 'default' }: { label: string; value: string; hint?: string; tone?: 'default' | 'warn' | 'good' }) {
  const toneClass = tone === 'warn' ? 'text-amber-300' : tone === 'good' ? 'text-emerald-300' : 'text-zinc-100';
  return (
    <div className="rounded-lg border border-zinc-800 bg-zinc-950 p-4">
      <p className="text-[10px] uppercase tracking-[0.18em] text-zinc-500">{label}</p>
      <p className={`mt-2 text-2xl font-semibold ${toneClass}`}>{value}</p>
      {hint && <p className="mt-1 text-[11px] text-zinc-500">{hint}</p>}
    </div>
  );
}

function Panel({ title, action, children }: { title: string; action?: React.ReactNode; children: React.ReactNode }) {
  return (
    <section className="rounded-lg border border-zinc-800 bg-zinc-950">
      <div className="flex items-center justify-between border-b border-zinc-800 px-4 py-2.5">
        <h2 className="text-xs font-semibold uppercase tracking-[0.18em] text-zinc-400">{title}</h2>
        {action}
      </div>
      <div className="p-4">{children}</div>
    </section>
  );
}

export default function CommandCenter() {
  return (
    <AppShell>
      <CommandCenterBody />
    </AppShell>
  );
}

function CommandCenterBody() {
  const { session, workspace, workspaces, setWorkspace, refreshWorkspaces } = useShell();
  const [forecast, setForecast] = useState<Forecast | null>(null);
  const [followUps, setFollowUps] = useState<FollowUps | null>(null);
  const [drafts, setDrafts] = useState<Draft[]>([]);
  const [negotiations, setNegotiations] = useState<Negotiation[]>([]);
  const [opportunities, setOpportunities] = useState<Opportunity[]>([]);
  const [signals, setSignals] = useState<Signal[]>([]);
  const [actions, setActions] = useState<NextAction[]>([]);
  const [audit, setAudit] = useState<AuditEntry[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [newWorkspace, setNewWorkspace] = useState('');
  const [busy, setBusy] = useState(false);

  const role = session.role_for[workspace] ?? (session.user.is_owner ? 'owner' : '—');
  const base = `workspaces/${workspace}/partnership`;
  const currentWorkspace = workspaces.find((item) => item.id === workspace);

  const load = useCallback(async () => {
    // Wait for a concrete workspace: an empty id would hit the collection route.
    if (!workspace) return;
    try {
      const [forecastData, followUpData, draftData, negotiationData, opportunityData, signalData, actionData] = await Promise.all([
        api<{ forecast: Forecast }>(`${base}/forecast`),
        api<{ follow_ups: FollowUps }>(`${base}/follow-ups`),
        api<{ drafts: Draft[] }>(`${base}/drafts`),
        api<{ negotiations: Negotiation[] }>(`${base}/negotiations`),
        api<{ opportunities: Opportunity[] }>(`${base}/opportunities`),
        api<{ signals: Signal[] }>(`${base}/market-signals`),
        api<{ next_actions?: { actions?: NextAction[] } }>(`${base}/next-actions`, {
          method: 'POST',
          body: JSON.stringify({ limit: 6 }),
        }),
      ]);
      setForecast(forecastData.forecast);
      setFollowUps(followUpData.follow_ups);
      setDrafts(draftData.drafts ?? []);
      setNegotiations(negotiationData.negotiations ?? []);
      setOpportunities(opportunityData.opportunities ?? []);
      setSignals(signalData.signals ?? []);
      setActions(actionData.next_actions?.actions ?? []);
      setError(null);
    } catch (err) {
      if (err instanceof ApiError && err.status === 403) {
        setError(`Your role (${role}) cannot read this workspace. Ask an owner for a membership.`);
      } else {
        setError((err as Error).message);
      }
    }
    try {
      const auditData = await api<{ audit: AuditEntry[] }>('auth/audit');
      setAudit(auditData.audit ?? []);
    } catch {
      setAudit(null);
    }
  }, [base, role, workspace]);

  useEffect(() => {
    void load();
  }, [load]);

  const currency = forecast?.currency ?? forecast?.currencies?.[0]?.currency ?? 'USD';
  const weighted = forecast?.weighted_total_cents ?? (forecast?.currencies ?? []).reduce((sum, item) => sum + item.weighted_cents, 0);
  const realized = (forecast?.currencies ?? []).reduce((sum, item) => sum + item.realized_cents, 0);
  const contracted = (forecast?.currencies ?? []).reduce((sum, item) => sum + item.contracted_cents, 0);
  const pendingDrafts = drafts.filter((draft) => draft.status === 'PENDING').length;
  const openNegotiations = negotiations.filter((item) => !['SIGNED', 'CLOSED', 'DECLINED'].includes(item.status)).length;

  async function createWorkspace(event: React.FormEvent) {
    event.preventDefault();
    if (!newWorkspace.trim()) return;
    setBusy(true);
    setError(null);
    try {
      const data = await api<{ workspace: WorkspaceDetail }>('workspaces', {
        method: 'POST',
        body: JSON.stringify({ name: newWorkspace.trim(), actor: session.user.email }),
      });
      setNewWorkspace('');
      setNotice(`Workspace "${data.workspace.name}" created with its own encrypted store and data key.`);
      await refreshWorkspaces();
      setWorkspace(data.workspace.id);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="text-xl font-semibold text-zinc-100">{currentWorkspace?.name ?? 'Workspace'}</h1>
          <p className="mt-1 text-xs text-zinc-500">
            Signed in as {session.user.email} · role <span className="text-zinc-300">{role}</span> · session{' '}
            <span className="text-zinc-400">{session.session_id.slice(0, 10)}…</span>
          </p>
        </div>
        {session.user.is_owner && (
          <form onSubmit={createWorkspace} className="flex items-center gap-2">
            <input
              value={newWorkspace}
              onChange={(event) => setNewWorkspace(event.target.value)}
              placeholder="New workspace name"
              className="w-56 rounded border border-zinc-700 bg-black px-3 py-1.5 text-sm text-zinc-100 outline-none focus:border-emerald-500/60"
            />
            <button
              type="submit"
              disabled={busy || !newWorkspace.trim()}
              className="rounded border border-emerald-500/40 px-3 py-1.5 text-xs font-semibold text-emerald-300 hover:bg-emerald-500/10 disabled:opacity-40"
            >
              Create workspace
            </button>
          </form>
        )}
      </div>

      {notice && <p className="rounded border border-emerald-500/30 bg-emerald-500/5 px-3 py-2 text-xs text-emerald-200">{notice}</p>}
      {error && <p className="rounded border border-amber-500/30 bg-amber-500/5 px-3 py-2 text-xs text-amber-200">{error}</p>}

      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <Card label="Weighted pipeline" value={formatMoney(weighted, currency)} hint={`${forecast?.open_deals ?? 0} open deals`} />
        <Card label="Contracted" value={formatMoney(contracted, currency)} hint="Signed agreements" tone="good" />
        <Card label="Realized revenue" value={formatMoney(realized, currency)} hint="Payments and invoices booked" tone="good" />
        <Card
          label="Needs attention"
          value={String((followUps?.overdue ?? 0) + pendingDrafts)}
          hint={`${followUps?.overdue ?? 0} overdue follow-ups · ${pendingDrafts} drafts awaiting approval`}
          tone={(followUps?.overdue ?? 0) + pendingDrafts > 0 ? 'warn' : 'default'}
        />
      </div>

      <div className="grid gap-4 lg:grid-cols-2">
        <Panel title="Next best actions" action={<span className="text-[11px] text-zinc-500">{actions.length} ranked</span>}>
          {actions.length === 0 ? (
            <p className="text-xs text-zinc-500">No ranked actions yet. Add opportunities and a thesis in business development.</p>
          ) : (
            <ul className="space-y-2">
              {actions.slice(0, 6).map((action) => (
                <li key={`${action.opportunity_id}-${action.kind}`} className="rounded border border-zinc-800 bg-black/40 px-3 py-2">
                  <div className="flex items-center justify-between gap-2">
                    <p className="truncate text-sm text-zinc-200">{action.organization}</p>
                    <span className={`shrink-0 text-[10px] uppercase tracking-wider ${action.overdue ? 'text-amber-300' : 'text-zinc-500'}`}>
                      {action.kind.replaceAll('_', ' ')}
                    </span>
                  </div>
                  <p className="mt-1 text-xs text-zinc-400">{action.action}</p>
                </li>
              ))}
            </ul>
          )}
        </Panel>

        <Panel title="Overdue and due follow-ups">
          {!followUps || followUps.due.length === 0 ? (
            <p className="text-xs text-zinc-500">Nothing due in the current window.</p>
          ) : (
            <ul className="space-y-2">
              {followUps.due.slice(0, 6).map((item) => (
                <li key={`${item.organization}-${item.action}`} className="flex items-start justify-between gap-3 rounded border border-zinc-800 bg-black/40 px-3 py-2">
                  <div className="min-w-0">
                    <p className="truncate text-sm text-zinc-200">{item.organization}</p>
                    <p className="truncate text-xs text-zinc-400">{item.action}</p>
                  </div>
                  <span className={`shrink-0 text-[10px] uppercase tracking-wider ${item.days_overdue ? 'text-amber-300' : 'text-zinc-500'}`}>
                    {item.days_overdue ? `${item.days_overdue}d late` : formatDate(item.due)}
                  </span>
                </li>
              ))}
            </ul>
          )}
        </Panel>

        <Panel title="Relationships">
          {opportunities.length === 0 ? (
            <p className="text-xs text-zinc-500">No researched organizations in this workspace yet.</p>
          ) : (
            <div className="space-y-2">
              <p className="text-[11px] text-zinc-500">{opportunities.length} organizations · {opportunities.filter((item) => item.stage !== 'IDENTIFIED').length} in motion</p>
              <ul className="space-y-1.5">
                {opportunities.slice(0, 5).map((item) => (
                  <li key={item.id} className="flex items-center justify-between gap-2 text-xs">
                    <span className="truncate text-zinc-300">{item.organization}</span>
                    <span className="shrink-0 rounded bg-zinc-800 px-1.5 py-0.5 text-[10px] uppercase text-zinc-400">{item.stage.replaceAll('_', ' ')}</span>
                  </li>
                ))}
              </ul>
            </div>
          )}
        </Panel>

        <Panel title="Negotiations and agreements" action={<span className="text-[11px] text-zinc-500">{openNegotiations} open</span>}>
          {negotiations.length === 0 ? (
            <p className="text-xs text-zinc-500">No negotiations recorded.</p>
          ) : (
            <ul className="space-y-2">
              {negotiations.slice(0, 5).map((item) => (
                <li key={item.id} className="flex items-center justify-between gap-2 rounded border border-zinc-800 bg-black/40 px-3 py-2">
                  <div className="min-w-0">
                    <p className="truncate text-sm text-zinc-200">{item.organization}</p>
                    {item.agreement_ref && <p className="truncate text-[11px] text-zinc-500">ref {item.agreement_ref}</p>}
                  </div>
                  <span className="shrink-0 text-[10px] uppercase tracking-wider text-zinc-400">{item.status.replaceAll('_', ' ')}</span>
                </li>
              ))}
            </ul>
          )}
        </Panel>

        <Panel title="Market signals">
          {signals.length === 0 ? (
            <p className="text-xs text-zinc-500">No sourced signals recorded.</p>
          ) : (
            <ul className="space-y-2">
              {signals.slice(0, 4).map((signal) => (
                <li key={signal.id} className="rounded border border-zinc-800 bg-black/40 px-3 py-2">
                  <p className="text-xs text-zinc-300">{signal.claim}</p>
                  <p className="mt-1 truncate text-[11px] text-zinc-500">{signal.organization} · {signal.source}</p>
                </li>
              ))}
            </ul>
          )}
        </Panel>

        <Panel
          title="Security activity"
          action={
            <Link href={`/security?ws=${encodeURIComponent(workspace)}`} className="text-[11px] text-emerald-300 hover:underline">
              Open security
            </Link>
          }
        >
          {!audit ? (
            <p className="text-xs text-zinc-500">The identity audit is visible to installation owners only.</p>
          ) : audit.length === 0 ? (
            <p className="text-xs text-zinc-500">No identity events yet.</p>
          ) : (
            <ul className="space-y-1.5">
              {audit.slice(0, 5).map((entry, index) => (
                <li key={`${entry.at}-${index}`} className="flex items-start justify-between gap-2 text-xs">
                  <span className="truncate text-zinc-300">{entry.action}</span>
                  <span className="shrink-0 text-[10px] text-zinc-500">{formatDate(entry.at)}</span>
                </li>
              ))}
            </ul>
          )}
        </Panel>
      </div>

      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        {[
          { href: '/business-development', label: 'Business development', copy: 'Thesis matching, deals, forecasts, proposals, campaigns.' },
          { href: '/partnership', label: 'Outreach', copy: 'Evidence-backed research and approval-gated email.' },
          { href: '/team', label: 'Team', copy: 'Invite people and assign workspace roles.' },
          { href: '/preservation', label: 'Preservation', copy: 'Checkpoints, snapshots and verification verdicts.' },
        ].map((item) => (
          <Link
            key={item.href}
            href={`${item.href}?ws=${encodeURIComponent(workspace)}`}
            className="rounded-lg border border-zinc-800 bg-zinc-950 p-4 transition hover:border-zinc-600"
          >
            <p className="text-sm font-semibold text-zinc-200">{item.label}</p>
            <p className="mt-1 text-[11px] leading-relaxed text-zinc-500">{item.copy}</p>
          </Link>
        ))}
      </div>
    </div>
  );
}
