'use client';

import Link from 'next/link';
import { useCallback, useEffect, useMemo, useState } from 'react';

type Stage = 'IDENTIFIED' | 'QUALIFIED' | 'CONTACTED' | 'ENGAGED' | 'PARTNERED' | 'DECLINED' | 'ARCHIVED';
type DraftStatus = 'PENDING_APPROVAL' | 'APPROVED' | 'SENT' | 'REPLIED' | 'BOUNCED' | 'DECLINED' | 'CANCELED';

interface Evidence {
  claim: string;
  source: string;
}

interface Contact {
  id?: string;
  name: string;
  role?: string;
  email?: string;
  source: string;
  verified?: boolean;
}

interface Opportunity {
  id: string;
  organization: string;
  website?: string;
  industry?: string;
  category: string;
  stage: Stage;
  summary?: string;
  compatibility: number;
  compatibility_basis?: string;
  mutual_benefits?: string[];
  commercial_value?: string;
  contacts?: Contact[];
  evidence?: Evidence[];
  confidence: string;
  research_method: string;
  warnings?: string[];
  created_at: string;
}

interface ResearchResult {
  organization: string;
  website?: string;
  analysis: Opportunity;
  method: string;
  backend?: string;
  sources?: { url: string; title?: string; excerpt?: string }[];
  warnings?: string[];
  dropped_contacts?: string[];
  ai_failed: boolean;
}

interface Draft {
  id: string;
  opportunity_id: string;
  contact_id: string;
  recipient_name: string;
  recipient_email: string;
  approach: string;
  tone: string;
  subject: string;
  body: string;
  status: DraftStatus;
  generated_by: string;
  approved_by?: string;
  provider?: string;
  provider_message_id?: string;
  sent_at?: string;
  warnings?: string[];
}

interface Provider {
  name: string;
  capabilities: { send: boolean; oauth: boolean; delivery_status: boolean };
  configured: boolean;
  account?: { account?: string; has_access_token: boolean; has_password: boolean };
}

interface Analytics {
  opportunities: number;
  drafts: number;
  pending_approval: number;
  sent: number;
  replied: number;
  bounced: number;
  response_rate: number;
  follow_ups_due: number;
  suppressed: number;
}

const CATEGORIES = [
  'strategic_partnership',
  'technology_partnership',
  'investor',
  'business_development',
  'ai_ecosystem',
  'reseller_distributor',
  'joint_venture',
  'mentor_advisor',
  'enterprise_customer',
  'community_partnership',
];

const APPROACHES = [
  'professional_introduction',
  'strategic_partnership',
  'investment_inquiry',
  'technology_integration',
  'business_development',
  'follow_up',
  'meeting_request',
  'collaboration_proposal',
];

const TONES = ['professional', 'formal', 'friendly', 'direct'];

const STAGE_STYLE: Record<Stage, string> = {
  IDENTIFIED: 'border-zinc-700 text-zinc-300',
  QUALIFIED: 'border-cyan-800 text-cyan-300',
  CONTACTED: 'border-cyan-600 text-cyan-200',
  ENGAGED: 'border-emerald-600 text-emerald-300',
  PARTNERED: 'border-emerald-400 text-emerald-200',
  DECLINED: 'border-red-800 text-red-300',
  ARCHIVED: 'border-zinc-800 text-zinc-500',
};

const DRAFT_STYLE: Record<DraftStatus, string> = {
  PENDING_APPROVAL: 'border-amber-700 text-amber-300',
  APPROVED: 'border-cyan-500 text-cyan-300',
  SENT: 'border-emerald-700 text-emerald-300',
  REPLIED: 'border-emerald-500 text-emerald-200',
  BOUNCED: 'border-red-700 text-red-300',
  DECLINED: 'border-red-900 text-red-400',
  CANCELED: 'border-zinc-800 text-zinc-500',
};

async function callInWorkspace<T>(workspace: string, path: string, init?: RequestInit): Promise<T> {
  const base = workspace && workspace !== 'default' ? `workspaces/${workspace}/partnership` : 'partnership';
  const response = await fetch(`/api/connect/${base}/${path}`, {
    cache: 'no-store',
    ...init,
    headers: { 'Content-Type': 'application/json', ...(init?.headers ?? {}) },
  });
  const data = await response.json();
  if (!response.ok) {
    throw new Error(data?.error ?? `request failed with HTTP ${response.status}`);
  }
  return data as T;
}

export default function OutreachPanel({ workspace = '' }: { workspace?: string }) {
  const [opportunities, setOpportunities] = useState<Opportunity[]>([]);
  const [drafts, setDrafts] = useState<Draft[]>([]);
  const [providers, setProviders] = useState<Provider[]>([]);
  const [analytics, setAnalytics] = useState<Analytics | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState<string | null>(null);

  // Every request follows the active workspace, so the outreach panel shows the
  // same tenant the rest of the console is switched to.
  const call = useCallback(<T,>(path: string, init?: RequestInit) => callInWorkspace<T>(workspace, path, init), [workspace]);

  // Research form
  const [organization, setOrganization] = useState('');
  const [website, setWebsite] = useState('');
  const [industry, setIndustry] = useState('');
  const [category, setCategory] = useState('strategic_partnership');
  const [notes, setNotes] = useState('');
  const [sourcesText, setSourcesText] = useState('');
  const [contactName, setContactName] = useState('');
  const [contactRole, setContactRole] = useState('');
  const [contactEmail, setContactEmail] = useState('');
  const [contactSource, setContactSource] = useState('');
  const [research, setResearch] = useState<ResearchResult | null>(null);

  // Draft composer
  const [senderName, setSenderName] = useState('');
  const [senderRole, setSenderRole] = useState('Founder');
  const [senderOrg, setSenderOrg] = useState('Omnibot Buddy');
  const [opportunityId, setOpportunityId] = useState('');
  const [contactId, setContactId] = useState('');
  const [approach, setApproach] = useState('strategic_partnership');
  const [tone, setTone] = useState('professional');
  const [context, setContext] = useState('');
  const [draft, setDraft] = useState<Draft | null>(null);
  const [subject, setSubject] = useState('');
  const [body, setBody] = useState('');
  const [approver, setApprover] = useState('');
  const [providerName, setProviderName] = useState('smtp');

  // Mailbox authorization
  const [mailProvider, setMailProvider] = useState('gmail');
  const [mailAccount, setMailAccount] = useState('');
  const [mailToken, setMailToken] = useState('');
  const [mailRefresh, setMailRefresh] = useState('');
  const [mailHost, setMailHost] = useState('127.0.0.1');
  const [mailPort, setMailPort] = useState('2525');

  const refresh = useCallback(async () => {
    try {
      const [opportunityData, draftData, providerData, analyticsData] = await Promise.all([
        call<{ opportunities: Opportunity[] }>('opportunities'),
        call<{ drafts: Draft[] }>('drafts'),
        call<{ providers: Provider[] }>('providers'),
        call<{ analytics: Analytics }>('analytics'),
      ]);
      setOpportunities(opportunityData.opportunities ?? []);
      setDrafts(draftData.drafts ?? []);
      setProviders(providerData.providers ?? []);
      setAnalytics(analyticsData.analytics ?? null);
      setError(null);
    } catch (err) {
      setError((err as Error).message);
    }
  }, []);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  const selectedOpportunity = useMemo(
    () => opportunities.find((item) => item.id === opportunityId) ?? null,
    [opportunities, opportunityId],
  );
  const selectableContacts = useMemo(
    () => (selectedOpportunity?.contacts ?? []).filter((contact) => Boolean(contact.email)),
    [selectedOpportunity],
  );

  const runResearch = useCallback(async () => {
    setBusy('research');
    setError(null);
    setNotice(null);
    setResearch(null);
    try {
      const sources = sourcesText
        .split('\n')
        .map((line) => line.trim())
        .filter((line) => line.length > 0);
      const contacts =
        contactName.trim() || contactEmail.trim()
          ? [
              {
                name: contactName.trim(),
                role: contactRole.trim(),
                email: contactEmail.trim(),
                source: contactSource.trim(),
              },
            ]
          : [];
      const data = await call<{ research: ResearchResult }>('research', {
        method: 'POST',
        body: JSON.stringify({
          organization: organization.trim(),
          website: website.trim(),
          industry: industry.trim(),
          category,
          notes: notes.trim(),
          sources,
          contacts,
        }),
      });
      setResearch(data.research);
      setNotice(
        `${data.research.organization}: ${data.research.method}${
          data.research.ai_failed ? ' (AI backend unavailable, operator facts only)' : ''
        }`,
      );
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(null);
    }
  }, [category, contactEmail, contactName, contactRole, contactSource, industry, notes, organization, sourcesText, website]);

  const acceptResearch = useCallback(async () => {
    if (!research) return;
    setBusy('accept');
    setError(null);
    try {
      const data = await call<{ opportunity: Opportunity; created: boolean }>('opportunities', {
        method: 'POST',
        body: JSON.stringify({ research, actor: senderName.trim() || 'console operator' }),
      });
      setOpportunityId(data.opportunity.id);
      setContactId(data.opportunity.contacts?.[0]?.id ?? '');
      setNotice(data.created ? 'Opportunity added to the pipeline.' : 'This organization is already in the pipeline.');
      setResearch(null);
      await refresh();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(null);
    }
  }, [refresh, research, senderName]);

  const generateDraft = useCallback(async () => {
    setBusy('generate');
    setError(null);
    setNotice(null);
    setDraft(null);
    try {
      const data = await call<{ draft: Draft }>('drafts', {
        method: 'POST',
        body: JSON.stringify({
          opportunity_id: opportunityId,
          contact_id: contactId,
          approach,
          tone,
          sender_name: senderName.trim(),
          sender_role: senderRole.trim(),
          sender_organization: senderOrg.trim(),
          context: context.trim(),
        }),
      });
      setDraft(data.draft);
      setSubject(data.draft.subject);
      setBody(data.draft.body);
      setNotice('Draft generated. It cannot be sent until a named person approves it.');
      await refresh();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(null);
    }
  }, [approach, contactId, context, opportunityId, senderName, senderOrg, senderRole, tone]);

  const loadDraft = useCallback((item: Draft) => {
    setDraft(item);
    setSubject(item.subject);
    setBody(item.body);
    setError(null);
    setNotice(null);
  }, []);

  const saveEdits = useCallback(async () => {
    if (!draft) return;
    setBusy('edit');
    setError(null);
    try {
      const data = await call<{ draft: Draft }>(`drafts/${draft.id}`, {
        method: 'PATCH',
        body: JSON.stringify({ subject, body, actor: senderName.trim() || 'console operator' }),
      });
      setDraft(data.draft);
      setNotice('Edits saved. Any previous approval was reset; approve the new text before sending.');
      await refresh();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(null);
    }
  }, [body, draft, refresh, senderName, subject]);

  const approveDraft = useCallback(async () => {
    if (!draft) return;
    setBusy('approve');
    setError(null);
    try {
      const data = await call<{ draft: Draft }>(`drafts/${draft.id}/approve`, {
        method: 'POST',
        body: JSON.stringify({ approved_by: approver.trim() }),
      });
      setDraft(data.draft);
      setNotice(`Approved by ${data.draft.approved_by}. Sending is now allowed.`);
      await refresh();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(null);
    }
  }, [approver, draft, refresh]);

  const sendDraft = useCallback(async () => {
    if (!draft) return;
    setBusy('send');
    setError(null);
    setNotice(null);
    try {
      const data = await call<{ result: { draft: Draft; provider_message_id?: string; accepted: boolean } }>(
        `drafts/${draft.id}/send`,
        { method: 'POST', body: JSON.stringify({ provider: providerName, actor: approver.trim() || senderName.trim() }) },
      );
      setDraft(data.result.draft);
      setNotice(
        data.result.accepted
          ? `Accepted by ${providerName}${data.result.provider_message_id ? ` (message ${data.result.provider_message_id})` : ''}.`
          : `${providerName} did not confirm acceptance.`,
      );
      await refresh();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(null);
    }
  }, [approver, draft, providerName, refresh, senderName]);

  const recordResponse = useCallback(
    async (outcome: string) => {
      if (!draft) return;
      setBusy('response');
      setError(null);
      try {
        const data = await call<{ draft: Draft }>(`drafts/${draft.id}/response`, {
          method: 'POST',
          body: JSON.stringify({ outcome, note: '', actor: approver.trim() || senderName.trim() || 'console operator' }),
        });
        setDraft(data.draft);
        setNotice(`Recorded: ${outcome}.`);
        await refresh();
      } catch (err) {
        setError((err as Error).message);
      } finally {
        setBusy(null);
      }
    },
    [approver, draft, refresh, senderName],
  );

  const verifyProvider = useCallback(
    async (name: string) => {
      setBusy(`verify-${name}`);
      setError(null);
      setNotice(null);
      try {
        const data = await call<{ verification: { reachable: boolean; authenticated: boolean; endpoint: string; detail?: string } }>(
          `providers/${name}/verify`,
          { method: 'POST' },
        );
        setNotice(
          `${name}: ${data.verification.reachable ? 'reachable' : 'unreachable'}, ${
            data.verification.authenticated ? 'authenticated' : 'not authenticated'
          }. ${data.verification.detail ?? ''}`,
        );
        await refresh();
      } catch (err) {
        setError((err as Error).message);
      } finally {
        setBusy(null);
      }
    },
    [refresh],
  );

  const storeMailbox = useCallback(async () => {
    setBusy('mailbox');
    setError(null);
    setNotice(null);
    try {
      const payload: Record<string, unknown> = { account: mailAccount.trim() };
      if (mailProvider === 'smtp') {
        payload.password = mailToken;
        payload.settings = { host: mailHost.trim(), port: mailPort.trim(), tls: 'starttls' };
      } else {
        payload.access_token = mailToken;
        if (mailRefresh.trim()) payload.refresh_token = mailRefresh.trim();
      }
      await call(`accounts/${mailProvider}`, { method: 'PUT', body: JSON.stringify(payload) });
      setMailToken('');
      setMailRefresh('');
      setNotice(`${mailProvider} mailbox stored encrypted. Verify the connection before sending.`);
      await refresh();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(null);
    }
  }, [mailAccount, mailHost, mailPort, mailProvider, mailRefresh, mailToken, refresh]);

  return (
    <div className="mx-auto flex min-h-dvh w-full max-w-6xl flex-col gap-4 p-4 font-mono text-emerald-400">
      <header className="flex flex-wrap items-start justify-between gap-4 rounded border border-cyan-900 bg-zinc-950 p-4">
        <div>
          <h1 className="text-lg font-bold uppercase tracking-widest text-cyan-300">Partnership &amp; Outreach Intelligence</h1>
          <p className="mt-1 max-w-2xl text-[11px] leading-relaxed text-zinc-500">
            Research uses only operator-supplied public sources. Contacts and claims without a source are discarded.
            A named human must approve every message before the module will send it.
          </p>
        </div>
        <div className="flex flex-wrap gap-2 text-[11px] font-bold uppercase">
          <button
            type="button"
            onClick={() => void refresh()}
            className="rounded border border-zinc-700 px-3 py-1 text-zinc-300 hover:border-cyan-600 hover:text-cyan-300"
          >
            Refresh
          </button>
          <Link
            href="/business-development"
            className="rounded border border-emerald-800 px-3 py-1 text-emerald-400 hover:border-emerald-500"
          >
            BD intelligence
          </Link>
          <Link href="/connect" className="rounded border border-cyan-800 px-3 py-1 text-cyan-400 hover:border-cyan-500">
            AI connections
          </Link>
          <Link href="/" className="rounded border border-zinc-700 px-3 py-1 text-zinc-300 hover:border-cyan-600">
            Console
          </Link>
        </div>
      </header>

      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        {[
          { label: 'Opportunities', value: analytics?.opportunities ?? 0 },
          { label: 'Awaiting approval', value: analytics?.pending_approval ?? 0 },
          { label: 'Sent', value: analytics?.sent ?? 0 },
          { label: 'Response rate', value: `${Math.round((analytics?.response_rate ?? 0) * 100)}%` },
        ].map((card) => (
          <div key={card.label} className="rounded border border-zinc-900 bg-zinc-950/60 p-3">
            <div className="text-[10px] uppercase tracking-widest text-zinc-500">{card.label}</div>
            <div className="text-2xl font-bold text-emerald-300">{card.value}</div>
          </div>
        ))}
      </div>

      {error && (
        <div className="rounded border border-red-800 bg-red-950/30 p-3 text-xs text-red-300">
          <span className="font-bold uppercase">Blocked:</span> {error}
        </div>
      )}
      {notice && !error && (
        <div className="rounded border border-emerald-900 bg-emerald-950/20 p-3 text-xs text-emerald-300">{notice}</div>
      )}

      <section className="flex flex-col gap-2 rounded border border-zinc-900 bg-zinc-950/40 p-3">
        <h2 className="text-[11px] font-bold uppercase tracking-widest text-zinc-400">1 · Research an organization</h2>
        <div className="grid gap-2 sm:grid-cols-2">
          <input
            value={organization}
            onChange={(event) => setOrganization(event.target.value)}
            placeholder="Organization name (required)"
            className="rounded border border-zinc-800 bg-black px-3 py-2 text-sm text-zinc-100 focus:border-cyan-500 focus:outline-none"
          />
          <input
            value={website}
            onChange={(event) => setWebsite(event.target.value)}
            placeholder="Website (https://…)"
            className="rounded border border-zinc-800 bg-black px-3 py-2 text-sm text-zinc-100 focus:border-cyan-500 focus:outline-none"
          />
          <input
            value={industry}
            onChange={(event) => setIndustry(event.target.value)}
            placeholder="Industry"
            className="rounded border border-zinc-800 bg-black px-3 py-2 text-sm text-zinc-100 focus:border-cyan-500 focus:outline-none"
          />
          <select
            value={category}
            onChange={(event) => setCategory(event.target.value)}
            className="rounded border border-zinc-800 bg-black px-3 py-2 text-sm text-zinc-200 focus:border-cyan-500 focus:outline-none"
          >
            {CATEGORIES.map((item) => (
              <option key={item} value={item}>
                {item.replace(/_/g, ' ')}
              </option>
            ))}
          </select>
        </div>
        <textarea
          value={sourcesText}
          onChange={(event) => setSourcesText(event.target.value)}
          rows={2}
          placeholder="Public source URLs, one per line (max 4). Private/loopback addresses are refused."
          className="rounded border border-zinc-800 bg-black px-3 py-2 text-xs text-zinc-100 focus:border-cyan-500 focus:outline-none"
        />
        <textarea
          value={notes}
          onChange={(event) => setNotes(event.target.value)}
          rows={2}
          placeholder="Operator notes / why this relationship makes sense"
          className="rounded border border-zinc-800 bg-black px-3 py-2 text-xs text-zinc-100 focus:border-cyan-500 focus:outline-none"
        />
        <div className="grid gap-2 sm:grid-cols-4">
          <input
            value={contactName}
            onChange={(event) => setContactName(event.target.value)}
            placeholder="Contact name"
            className="rounded border border-zinc-800 bg-black px-2 py-1 text-xs text-zinc-100 focus:border-cyan-500 focus:outline-none"
          />
          <input
            value={contactRole}
            onChange={(event) => setContactRole(event.target.value)}
            placeholder="Role"
            className="rounded border border-zinc-800 bg-black px-2 py-1 text-xs text-zinc-100 focus:border-cyan-500 focus:outline-none"
          />
          <input
            value={contactEmail}
            onChange={(event) => setContactEmail(event.target.value)}
            placeholder="Email"
            className="rounded border border-zinc-800 bg-black px-2 py-1 text-xs text-zinc-100 focus:border-cyan-500 focus:outline-none"
          />
          <input
            value={contactSource}
            onChange={(event) => setContactSource(event.target.value)}
            placeholder="Source URL (required for contacts)"
            className="rounded border border-zinc-800 bg-black px-2 py-1 text-xs text-zinc-100 focus:border-cyan-500 focus:outline-none"
          />
        </div>
        <div className="flex flex-wrap gap-2">
          <button
            type="button"
            disabled={busy !== null || organization.trim() === ''}
            onClick={() => void runResearch()}
            className="rounded border border-emerald-800 px-3 py-1 text-[11px] font-bold uppercase tracking-wider text-emerald-400 hover:border-emerald-500 disabled:opacity-40"
          >
            {busy === 'research' ? 'Researching…' : 'Research'}
          </button>
          <span className="self-center text-[10px] text-zinc-600">
            Without a connected AI backend this runs in operator-supplied mode and scores nothing.
          </span>
        </div>

        {research && (
          <div className="rounded border border-zinc-800 bg-black p-3 text-xs">
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-cyan-300">{research.organization}</span>
              <span className="text-zinc-600">{research.method}</span>
              <span className="text-zinc-600">confidence {research.analysis.confidence}</span>
              <span className="text-zinc-600">compatibility {research.analysis.compatibility}/100</span>
            </div>
            {research.analysis.summary && <p className="mt-2 text-zinc-300">{research.analysis.summary}</p>}
            {research.analysis.compatibility_basis && (
              <p className="mt-1 text-zinc-500">basis: {research.analysis.compatibility_basis}</p>
            )}
            {research.analysis.mutual_benefits && research.analysis.mutual_benefits.length > 0 && (
              <ul className="mt-2 list-disc pl-5 text-zinc-300">
                {research.analysis.mutual_benefits.map((item) => (
                  <li key={item}>{item}</li>
                ))}
              </ul>
            )}
            {(research.analysis.evidence ?? []).length > 0 && (
              <div className="mt-2 space-y-1">
                {research.analysis.evidence?.map((item) => (
                  <div key={`${item.claim}-${item.source}`} className="text-[11px] text-zinc-400">
                    <span className="text-zinc-300">{item.claim}</span>
                    <span className="ml-2 text-cyan-700">{item.source}</span>
                  </div>
                ))}
              </div>
            )}
            {(research.warnings ?? []).length > 0 && (
              <ul className="mt-2 space-y-1 text-[11px] text-amber-400">
                {research.warnings?.map((warning) => (
                  <li key={warning}>! {warning}</li>
                ))}
              </ul>
            )}
            {(research.dropped_contacts ?? []).length > 0 && (
              <p className="mt-1 text-[11px] text-red-400">
                dropped contacts: {research.dropped_contacts?.join('; ')}
              </p>
            )}
            <button
              type="button"
              disabled={busy !== null}
              onClick={() => void acceptResearch()}
              className="mt-2 rounded border border-cyan-800 px-3 py-1 text-[11px] font-bold uppercase tracking-wider text-cyan-300 hover:border-cyan-500 disabled:opacity-40"
            >
              {busy === 'accept' ? 'Saving…' : 'Review done — add to pipeline'}
            </button>
          </div>
        )}
      </section>

      <section className="flex flex-col gap-2 rounded border border-zinc-900 bg-zinc-950/40 p-3">
        <h2 className="text-[11px] font-bold uppercase tracking-widest text-zinc-400">2 · Pipeline</h2>
        {opportunities.length === 0 && <p className="text-xs text-zinc-600">No opportunities yet.</p>}
        <ul className="flex flex-col gap-2">
          {opportunities.map((item) => (
            <li key={item.id} className="rounded border border-zinc-900 bg-black p-2 text-xs">
              <div className="flex flex-wrap items-center gap-2">
                <span className="text-zinc-100">{item.organization}</span>
                <span className={`rounded border px-2 py-0.5 text-[10px] ${STAGE_STYLE[item.stage]}`}>{item.stage}</span>
                <span className="text-zinc-600">{item.category.replace(/_/g, ' ')}</span>
                <span className="text-zinc-600">{item.research_method}</span>
                <span className="text-zinc-600">{(item.contacts ?? []).length} contact(s)</span>
                <button
                  type="button"
                  onClick={() => {
                    setOpportunityId(item.id);
                    setContactId(item.contacts?.[0]?.id ?? '');
                  }}
                  className="ml-auto rounded border border-cyan-900 px-2 py-0.5 text-[10px] text-cyan-500 hover:border-cyan-600"
                >
                  Select
                </button>
              </div>
              {item.summary && <p className="mt-1 text-[11px] text-zinc-500">{item.summary}</p>}
              <div className="mt-1 flex flex-wrap gap-3 text-[10px] text-zinc-600">
                {(item.contacts ?? []).map((contact) => (
                  <span key={`${contact.name}-${contact.email}`}>
                    {contact.name}
                    {contact.role ? ` · ${contact.role}` : ''} {contact.email ? `<${contact.email}>` : ''}
                  </span>
                ))}
              </div>
            </li>
          ))}
        </ul>
      </section>

      <section className="flex flex-col gap-2 rounded border border-zinc-900 bg-zinc-950/40 p-3">
        <h2 className="text-[11px] font-bold uppercase tracking-widest text-zinc-400">3 · Draft and approve</h2>
        <div className="grid gap-2 sm:grid-cols-3">
          <input
            value={senderName}
            onChange={(event) => setSenderName(event.target.value)}
            placeholder="Your name (required)"
            className="rounded border border-zinc-800 bg-black px-3 py-2 text-sm text-zinc-100 focus:border-cyan-500 focus:outline-none"
          />
          <input
            value={senderRole}
            onChange={(event) => setSenderRole(event.target.value)}
            placeholder="Your role"
            className="rounded border border-zinc-800 bg-black px-3 py-2 text-sm text-zinc-100 focus:border-cyan-500 focus:outline-none"
          />
          <input
            value={senderOrg}
            onChange={(event) => setSenderOrg(event.target.value)}
            placeholder="Your organization"
            className="rounded border border-zinc-800 bg-black px-3 py-2 text-sm text-zinc-100 focus:border-cyan-500 focus:outline-none"
          />
        </div>
        <div className="grid gap-2 sm:grid-cols-4">
          <select
            value={opportunityId}
            onChange={(event) => {
              setOpportunityId(event.target.value);
              const next = opportunities.find((item) => item.id === event.target.value);
              setContactId(next?.contacts?.[0]?.id ?? '');
            }}
            className="rounded border border-zinc-800 bg-black px-2 py-1 text-xs text-zinc-200"
          >
            <option value="">select opportunity</option>
            {opportunities.map((item) => (
              <option key={item.id} value={item.id}>
                {item.organization}
              </option>
            ))}
          </select>
          <select
            value={contactId}
            onChange={(event) => setContactId(event.target.value)}
            className="rounded border border-zinc-800 bg-black px-2 py-1 text-xs text-zinc-200"
          >
            <option value="">select contact</option>
            {selectableContacts.map((contact) => (
              <option key={contact.id} value={contact.id}>
                {contact.name} &lt;{contact.email}&gt;
              </option>
            ))}
          </select>
          <select
            value={approach}
            onChange={(event) => setApproach(event.target.value)}
            className="rounded border border-zinc-800 bg-black px-2 py-1 text-xs text-zinc-200"
          >
            {APPROACHES.map((item) => (
              <option key={item} value={item}>
                {item.replace(/_/g, ' ')}
              </option>
            ))}
          </select>
          <select
            value={tone}
            onChange={(event) => setTone(event.target.value)}
            className="rounded border border-zinc-800 bg-black px-2 py-1 text-xs text-zinc-200"
          >
            {TONES.map((item) => (
              <option key={item} value={item}>
                {item}
              </option>
            ))}
          </select>
        </div>
        <input
          value={context}
          onChange={(event) => setContext(event.target.value)}
          placeholder="Optional context to weave in (your own words; no invented facts)"
          className="rounded border border-zinc-800 bg-black px-3 py-2 text-xs text-zinc-100 focus:border-cyan-500 focus:outline-none"
        />
        <button
          type="button"
          disabled={busy !== null || !opportunityId || !contactId || senderName.trim() === ''}
          onClick={() => void generateDraft()}
          className="self-start rounded border border-emerald-800 px-3 py-1 text-[11px] font-bold uppercase tracking-wider text-emerald-400 hover:border-emerald-500 disabled:opacity-40"
        >
          {busy === 'generate' ? 'Generating…' : 'Generate draft'}
        </button>

        {draft && (
          <div className="rounded border border-zinc-800 bg-black p-3 text-xs">
            <div className="flex flex-wrap items-center gap-2">
              <span className={`rounded border px-2 py-0.5 text-[10px] ${DRAFT_STYLE[draft.status]}`}>{draft.status}</span>
              <span className="text-zinc-400">
                {draft.recipient_name} &lt;{draft.recipient_email}&gt;
              </span>
              <span className="text-zinc-600">{draft.generated_by}</span>
              {draft.approved_by && <span className="text-emerald-400">approved by {draft.approved_by}</span>}
            </div>
            {(draft.warnings ?? []).length > 0 && (
              <ul className="mt-1 space-y-1 text-[11px] text-amber-400">
                {draft.warnings?.map((warning) => (
                  <li key={warning}>! {warning}</li>
                ))}
              </ul>
            )}
            <input
              value={subject}
              onChange={(event) => setSubject(event.target.value)}
              className="mt-2 w-full rounded border border-zinc-800 bg-zinc-950 px-2 py-1 text-xs text-zinc-100 focus:border-cyan-500 focus:outline-none"
            />
            <textarea
              value={body}
              onChange={(event) => setBody(event.target.value)}
              rows={16}
              className="mt-2 w-full rounded border border-zinc-800 bg-zinc-950 px-2 py-2 text-xs leading-relaxed text-zinc-200 focus:border-cyan-500 focus:outline-none"
            />
            <p className="mt-1 text-[10px] text-zinc-600">
              Editing resets approval. The unsubscribe footer is enforced at approval and again at send.
            </p>
            <div className="mt-2 flex flex-wrap items-center gap-2">
              <button
                type="button"
                disabled={busy !== null}
                onClick={() => void saveEdits()}
                className="rounded border border-zinc-700 px-2 py-1 text-[10px] uppercase text-zinc-300 hover:border-cyan-600"
              >
                Save edits
              </button>
              <input
                value={approver}
                onChange={(event) => setApprover(event.target.value)}
                placeholder="Approver full name"
                className="rounded border border-zinc-800 bg-black px-2 py-1 text-[11px] text-zinc-100 focus:border-cyan-500 focus:outline-none"
              />
              <button
                type="button"
                disabled={busy !== null || approver.trim() === ''}
                onClick={() => void approveDraft()}
                className="rounded border border-cyan-700 px-2 py-1 text-[10px] uppercase text-cyan-300 hover:border-cyan-400 disabled:opacity-40"
              >
                Approve
              </button>
              <select
                value={providerName}
                onChange={(event) => setProviderName(event.target.value)}
                className="rounded border border-zinc-800 bg-black px-2 py-1 text-[11px] text-zinc-200"
              >
                {providers.map((provider) => (
                  <option key={provider.name} value={provider.name}>
                    {provider.name}
                    {provider.configured ? '' : ' (not connected)'}
                  </option>
                ))}
              </select>
              <button
                type="button"
                disabled={busy !== null || draft.status !== 'APPROVED'}
                onClick={() => void sendDraft()}
                className="rounded border border-emerald-600 px-2 py-1 text-[10px] font-bold uppercase text-emerald-300 hover:border-emerald-400 disabled:opacity-40"
              >
                {busy === 'send' ? 'Sending…' : 'Send approved'}
              </button>
              <select
                value=""
                onChange={(event) => {
                  if (event.target.value) void recordResponse(event.target.value);
                }}
                className="rounded border border-zinc-800 bg-black px-2 py-1 text-[11px] text-zinc-200"
              >
                <option value="">record response…</option>
                <option value="replied">replied</option>
                <option value="bounced">bounced</option>
                <option value="declined">declined</option>
                <option value="unsubscribed">unsubscribed</option>
              </select>
            </div>
          </div>
        )}

        {drafts.length > 0 && (
          <ul className="flex flex-col gap-1">
            {drafts.map((item) => (
              <li key={item.id} className="flex flex-wrap items-center gap-2 rounded border border-zinc-900 bg-black px-2 py-1 text-[11px]">
                <span className={`rounded border px-1.5 py-0.5 text-[10px] ${DRAFT_STYLE[item.status]}`}>{item.status}</span>
                <span className="text-zinc-300">{item.recipient_email}</span>
                <span className="text-zinc-600">{item.subject}</span>
                <button
                  type="button"
                  onClick={() => loadDraft(item)}
                  className="ml-auto rounded border border-zinc-800 px-2 py-0.5 text-[10px] text-zinc-400 hover:border-cyan-700"
                >
                  Open
                </button>
              </li>
            ))}
          </ul>
        )}
      </section>

      <section className="flex flex-col gap-2 rounded border border-zinc-900 bg-zinc-950/40 p-3">
        <h2 className="text-[11px] font-bold uppercase tracking-widest text-zinc-400">4 · Authorized mailboxes</h2>
        <ul className="flex flex-col gap-1 text-[11px]">
          {providers.map((provider) => (
            <li key={provider.name} className="flex flex-wrap items-center gap-2 rounded border border-zinc-900 bg-black px-2 py-1">
              <span className="text-cyan-300">{provider.name}</span>
              <span className={provider.configured ? 'text-emerald-400' : 'text-zinc-500'}>
                {provider.configured ? 'connected' : 'not connected'}
              </span>
              {provider.account?.account && <span className="text-zinc-500">{provider.account.account}</span>}
              {provider.capabilities.oauth && <span className="text-zinc-600">oauth</span>}
              <button
                type="button"
                disabled={busy !== null || !provider.configured}
                onClick={() => void verifyProvider(provider.name)}
                className="ml-auto rounded border border-zinc-800 px-2 py-0.5 text-[10px] text-zinc-300 hover:border-cyan-600 disabled:opacity-40"
              >
                {busy === `verify-${provider.name}` ? 'Testing…' : 'Test connection'}
              </button>
            </li>
          ))}
        </ul>
        <div className="grid gap-2 sm:grid-cols-3">
          <select
            value={mailProvider}
            onChange={(event) => setMailProvider(event.target.value)}
            className="rounded border border-zinc-800 bg-black px-2 py-1 text-xs text-zinc-200"
          >
            <option value="gmail">gmail (OAuth)</option>
            <option value="outlook">outlook (OAuth)</option>
            <option value="smtp">smtp (relay)</option>
          </select>
          <input
            value={mailAccount}
            onChange={(event) => setMailAccount(event.target.value)}
            placeholder="Mailbox address"
            className="rounded border border-zinc-800 bg-black px-2 py-1 text-xs text-zinc-100 focus:border-cyan-500 focus:outline-none"
          />
          {mailProvider === 'smtp' ? (
            <div className="flex gap-2">
              <input
                value={mailHost}
                onChange={(event) => setMailHost(event.target.value)}
                placeholder="SMTP host"
                className="w-2/3 rounded border border-zinc-800 bg-black px-2 py-1 text-xs text-zinc-100 focus:border-cyan-500 focus:outline-none"
              />
              <input
                value={mailPort}
                onChange={(event) => setMailPort(event.target.value)}
                placeholder="port"
                className="w-1/3 rounded border border-zinc-800 bg-black px-2 py-1 text-xs text-zinc-100 focus:border-cyan-500 focus:outline-none"
              />
            </div>
          ) : (
            <input
              value={mailRefresh}
              onChange={(event) => setMailRefresh(event.target.value)}
              placeholder="Refresh token (optional, keeps the mailbox usable)"
              className="rounded border border-zinc-800 bg-black px-2 py-1 text-xs text-zinc-100 focus:border-cyan-500 focus:outline-none"
            />
          )}
        </div>
        <div className="flex flex-wrap gap-2">
          <input
            value={mailToken}
            onChange={(event) => setMailToken(event.target.value)}
            type="password"
            placeholder={mailProvider === 'smtp' ? 'SMTP password (optional for loopback relay)' : 'OAuth access token'}
            className="min-w-[18rem] flex-1 rounded border border-zinc-800 bg-black px-2 py-1 text-xs text-zinc-100 focus:border-cyan-500 focus:outline-none"
          />
          <button
            type="button"
            disabled={busy !== null || mailAccount.trim() === '' || mailToken.trim() === ''}
            onClick={() => void storeMailbox()}
            className="rounded border border-cyan-800 px-3 py-1 text-[11px] font-bold uppercase tracking-wider text-cyan-400 hover:border-cyan-500 disabled:opacity-40"
          >
            {busy === 'mailbox' ? 'Storing…' : 'Store encrypted'}
          </button>
        </div>
        <p className="text-[10px] leading-relaxed text-zinc-600">
          Tokens are written to the AES-256-GCM partnership store and never returned by the API. Gmail and Outlook
          require a token the mailbox owner authorized; SMTP permits plaintext only for a loopback relay.
        </p>
      </section>
    </div>
  );
}
