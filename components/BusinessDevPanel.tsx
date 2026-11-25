'use client';

import Link from 'next/link';
import { useCallback, useEffect, useMemo, useState } from 'react';

interface Opportunity {
  id: string;
  organization: string;
  industry?: string;
  category: string;
  stage: string;
  compatibility: number;
  evidence?: { claim: string; source: string }[];
  contacts?: { id?: string; name: string; email?: string }[];
}

interface Match {
  opportunity_id: string;
  organization: string;
  category: string;
  stage: string;
  score: number;
  band: string;
  breakdown: { sector: number; capability: number; compatibility: number; evidence: number };
  reasons?: string[];
  gaps?: string[];
  compatibility: number;
  evidence_count: number;
  contacts: number;
  contactable_contacts: number;
  next_action?: string;
}

interface MatchReport {
  thesis: { name: string; sectors?: string[]; capabilities?: string[]; require_evidence: boolean; min_compatibility: number };
  weights: { sector: number; capability: number; compatibility: number; evidence: number };
  matches: Match[];
  excluded?: { organization: string; reason: string }[];
  warnings?: string[];
  checked_at: string;
}

interface Deal {
  opportunity_id: string;
  value_cents: number;
  currency: string;
  probability?: number;
  next_action?: string;
  next_action_due?: string;
  owner?: string;
  notes?: string;
  updated_at: string;
}

interface Forecast {
  as_of: string;
  deals: number;
  open_deals: number;
  won_deals: number;
  by_stage: { stage: string; deals: number; open_value_cents: number; weighted_cents: number; default_probability: number; operator_probability_deals: number; closed: boolean }[];
  currencies: {
    currency: string;
    deals: number;
    open_value_cents: number;
    weighted_cents: number;
    won_value_cents: number;
    contracted_cents: number;
    realized_cents: number;
    variance_cents: number;
  }[];
  weighted_total_cents?: number;
  currency?: string;
  deals_without_value: number;
  next_actions_due: number;
  assumptions: string[];
  warnings?: string[];
}

interface FollowUp {
  opportunity_id: string;
  organization: string;
  stage: string;
  owner?: string;
  action: string;
  due?: string;
  overdue: boolean;
  days_overdue?: number;
  days_waiting?: number;
  last_email?: string;
}

interface FollowUpReport {
  as_of: string;
  window_hours: number;
  due: FollowUp[];
  awaiting_reply: FollowUp[];
  overdue: number;
}

interface Proposal {
  id: string;
  opportunity_id: string;
  organization: string;
  title: string;
  markdown: string;
  version: number;
  generated_by: string;
  created_by: string;
  created_at: string;
}

interface RaiseProfile {
  round: string;
  instrument?: string;
  target_amount_cents: number;
  currency: string;
  min_ticket_cents?: number;
  max_ticket_cents?: number;
  use_of_funds?: string[];
  traction?: string[];
  configured: boolean;
}

interface Campaign {
  id: string;
  name: string;
  category?: string;
  stage?: string;
  approach: string;
  tone: string;
  sender_name: string;
  status: string;
  max_per_plan: number;
  draft_ids?: string[];
  created_at: string;
}

interface CampaignPlan {
  plan: {
    created: { id: string; recipient_email: string; subject: string; status: string }[];
    skipped?: { organization: string; email?: string; reason: string }[];
    warnings?: string[];
  };
}

interface WorkspaceSummary {
  id: string;
  name: string;
  slug: string;
  default: boolean;
  opportunities: number;
  drafts: number;
  pending_approval: number;
  audit_entries: number;
  configured_mailboxes?: string[];
  error?: string;
}

interface NextAction {
  opportunity_id: string;
  organization: string;
  stage: string;
  kind: string;
  priority: number;
  breakdown: { fit: number; urgency: number; value: number; momentum: number };
  reasons?: string[];
  action: string;
  draft_id?: string;
  overdue: boolean;
}

interface NextActionReport {
  as_of: string;
  actions: NextAction[];
  criteria: string[];
  warnings?: string[];
  weights: { fit: number; urgency: number; value: number; momentum: number };
}

interface Negotiation {
  id: string;
  opportunity_id: string;
  organization: string;
  status: string;
  terms?: string[];
  counterparty_name?: string;
  agreement_ref?: string;
  signed_at?: string;
  notes?: string;
}

interface MarketSignal {
  id: string;
  kind: string;
  organization: string;
  claim: string;
  source: string;
  impact?: string;
  created_at: string;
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

const STAGES = ['IDENTIFIED', 'QUALIFIED', 'CONTACTED', 'ENGAGED', 'PARTNERED', 'DECLINED', 'ARCHIVED'];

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

async function request<T>(workspace: string, path: string, init?: RequestInit): Promise<T> {
  const base = workspace ? `workspaces/${workspace}/partnership` : 'partnership';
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

function money(cents: number, currency: string): string {
  return `${currency} ${(cents / 100).toLocaleString(undefined, { maximumFractionDigits: 2 })}`;
}

function splitLines(value: string): string[] {
  return value
    .split('\n')
    .map((line) => line.trim())
    .filter((line) => line.length > 0);
}

function splitTerms(value: string): string[] {
  return value
    .split(',')
    .map((term) => term.trim())
    .filter((term) => term.length > 0);
}

function day(value?: string): string {
  return value ? value.slice(0, 10) : '';
}

function toTimestamp(value: string): string | undefined {
  const trimmed = value.trim();
  if (!trimmed) return undefined;
  const parsed = new Date(`${trimmed}T00:00:00Z`);
  return Number.isNaN(parsed.getTime()) ? undefined : parsed.toISOString();
}

const inputClass =
  'rounded border border-zinc-800 bg-black px-2 py-1 text-xs text-zinc-100 focus:border-cyan-500 focus:outline-none';
const buttonClass =
  'rounded border border-emerald-800 px-3 py-1 text-[11px] font-bold uppercase tracking-wider text-emerald-400 hover:border-emerald-500 disabled:opacity-40';

export default function BusinessDevPanel({ initialWorkspace = '' }: { initialWorkspace?: string }) {
  const [workspace, setWorkspace] = useState(initialWorkspace);
  const [workspaces, setWorkspaces] = useState<WorkspaceSummary[]>([]);
  const [workspaceName, setWorkspaceName] = useState('');
  const [actions, setActions] = useState<NextActionReport | null>(null);
  const [actionSender, setActionSender] = useState('');
  const [negotiations, setNegotiations] = useState<Negotiation[]>([]);
  const [signals, setSignals] = useState<MarketSignal[]>([]);

  // Negotiation editor
  const [negOpportunity, setNegOpportunity] = useState('');
  const [negStatus, setNegStatus] = useState('IN_DISCUSSION');
  const [negTerms, setNegTerms] = useState('');
  const [negCounterparty, setNegCounterparty] = useState('');
  const [negCounterpartyRole, setNegCounterpartyRole] = useState('');
  const [negRef, setNegRef] = useState('');
  const [negSigned, setNegSigned] = useState('');
  const [negNotes, setNegNotes] = useState('');

  // Market signal editor
  const [signalKind, setSignalKind] = useState('competitor');
  const [signalOrg, setSignalOrg] = useState('');
  const [signalClaim, setSignalClaim] = useState('');
  const [signalSource, setSignalSource] = useState('');
  const [signalImpact, setSignalImpact] = useState('');
  const [opportunities, setOpportunities] = useState<Opportunity[]>([]);
  const [deals, setDeals] = useState<Deal[]>([]);
  const [forecast, setForecast] = useState<Forecast | null>(null);
  const [followUps, setFollowUps] = useState<FollowUpReport | null>(null);
  const [proposals, setProposals] = useState<Proposal[]>([]);
  const [campaigns, setCampaigns] = useState<Campaign[]>([]);
  const [raise, setRaise] = useState<RaiseProfile | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState<string | null>(null);

  // Thesis
  const [thesisName, setThesisName] = useState('');
  const [sectors, setSectors] = useState('');
  const [capabilities, setCapabilities] = useState('');
  const [minCompatibility, setMinCompatibility] = useState('0');
  const [requireEvidence, setRequireEvidence] = useState(true);
  const [report, setReport] = useState<MatchReport | null>(null);

  // Deal editor
  const [dealOpportunity, setDealOpportunity] = useState('');
  const [dealValue, setDealValue] = useState('');
  const [dealCurrency, setDealCurrency] = useState('USD');
  const [dealProbability, setDealProbability] = useState('');
  const [dealOwner, setDealOwner] = useState('');
  const [dealAction, setDealAction] = useState('');
  const [dealDue, setDealDue] = useState('');

  // Proposal composer
  const [proposalOpportunity, setProposalOpportunity] = useState('');
  const [objectives, setObjectives] = useState('');
  const [scope, setScope] = useState('');
  const [timeline, setTimeline] = useState('');
  const [nextSteps, setNextSteps] = useState('');
  const [proposal, setProposal] = useState<Proposal | null>(null);

  // Raise profile
  const [raiseRound, setRaiseRound] = useState('');
  const [raiseInstrument, setRaiseInstrument] = useState('');
  const [raiseTarget, setRaiseTarget] = useState('');
  const [raiseCurrency, setRaiseCurrency] = useState('USD');
  const [raiseUse, setRaiseUse] = useState('');
  const [raiseTraction, setRaiseTraction] = useState('');

  // Campaigns
  const [campaignName, setCampaignName] = useState('');
  const [campaignCategory, setCampaignCategory] = useState('');
  const [campaignStage, setCampaignStage] = useState('');
  const [campaignApproach, setCampaignApproach] = useState('strategic_partnership');
  const [campaignTone, setCampaignTone] = useState('direct');
  const [campaignSender, setCampaignSender] = useState('');
  const [campaignRole, setCampaignRole] = useState('Founder');
  const [campaignOrg, setCampaignOrg] = useState('Omnibot Buddy');
  const [campaignPlan, setCampaignPlan] = useState<CampaignPlan['plan'] | null>(null);

  // Every request below carries the active workspace, so switching tenants
  // re-reads only that tenant's store.
  const call = useCallback(
    <T,>(path: string, init?: RequestInit) => request<T>(workspace, path, init),
    [workspace],
  );

  useEffect(() => {
    void (async () => {
      try {
        const response = await fetch('/api/connect/workspaces', { cache: 'no-store' });
        const data = await response.json();
        if (!response.ok) throw new Error(data?.error ?? `workspace list failed with HTTP ${response.status}`);
        setWorkspaces(data.workspaces ?? []);
      } catch (err) {
        setError((err as Error).message);
      }
    })();
  }, [workspace]);

  const refresh = useCallback(async () => {
    try {
      const [
        opportunityData,
        thesisData,
        dealData,
        forecastData,
        followUpData,
        proposalData,
        raiseData,
        campaignData,
        negotiationData,
        signalData,
      ] = await Promise.all([
          call<{ opportunities: Opportunity[] }>('opportunities'),
          call<{ thesis: MatchReport['thesis']; configured: boolean }>('thesis'),
          call<{ deals: Deal[] }>('deals'),
          call<{ forecast: Forecast }>('forecast'),
          call<{ follow_ups: FollowUpReport }>('follow-ups'),
          call<{ proposals: Proposal[] }>('proposals'),
          call<{ raise: RaiseProfile; configured: boolean }>('raise'),
          call<{ campaigns: Campaign[] }>('campaigns'),
          call<{ negotiations: Negotiation[] }>('negotiations'),
          call<{ signals: MarketSignal[] }>('market-signals'),
        ]);
      setOpportunities(opportunityData.opportunities ?? []);
      setDeals(dealData.deals ?? []);
      setForecast(forecastData.forecast ?? null);
      setFollowUps(followUpData.follow_ups ?? null);
      setProposals(proposalData.proposals ?? []);
      setCampaigns(campaignData.campaigns ?? []);
      setNegotiations(negotiationData.negotiations ?? []);
      setSignals(signalData.signals ?? []);
      setRaise(raiseData.configured ? raiseData.raise : null);
      if (thesisData.configured && thesisData.thesis) {
        setThesisName((current) => current || thesisData.thesis.name);
        setSectors((current) => current || (thesisData.thesis.sectors ?? []).join(', '));
        setCapabilities((current) => current || (thesisData.thesis.capabilities ?? []).join(', '));
        setMinCompatibility((current) =>
          current === '0' ? String(thesisData.thesis.min_compatibility ?? 0) : current,
        );
        setRequireEvidence(thesisData.thesis.require_evidence);
      }
      if (raiseData.configured && raiseData.raise) {
        setRaiseRound((current) => current || raiseData.raise.round);
        setRaiseInstrument((current) => current || (raiseData.raise.instrument ?? ''));
        setRaiseTarget((current) => current || String(raiseData.raise.target_amount_cents / 100));
        setRaiseCurrency((current) => current || raiseData.raise.currency);
        setRaiseUse((current) => current || (raiseData.raise.use_of_funds ?? []).join('\n'));
        setRaiseTraction((current) => current || (raiseData.raise.traction ?? []).join('\n'));
      }
      setError(null);
    } catch (err) {
      setError((err as Error).message);
    }
  }, [call]);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  const deal = useMemo(
    () => deals.find((item) => item.opportunity_id === dealOpportunity) ?? null,
    [dealOpportunity, deals],
  );

  useEffect(() => {
    if (!deal) return;
    setDealValue(String(deal.value_cents / 100));
    setDealCurrency(deal.currency);
    setDealProbability(deal.probability === undefined ? '' : String(deal.probability));
    setDealOwner(deal.owner ?? '');
    setDealAction(deal.next_action ?? '');
    setDealDue(day(deal.next_action_due));
  }, [deal]);

  const saveThesis = useCallback(async () => {
    setBusy('thesis');
    setError(null);
    setNotice(null);
    try {
      await call('thesis', {
        method: 'PUT',
        body: JSON.stringify({
          name: thesisName.trim(),
          sectors: splitTerms(sectors),
          capabilities: splitTerms(capabilities),
          min_compatibility: Number(minCompatibility) || 0,
          require_evidence: requireEvidence,
          actor: 'console operator',
        }),
      });
      setNotice('Thesis saved. Matching now scores against these criteria.');
      await refresh();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(null);
    }
  }, [call, capabilities, minCompatibility, refresh, requireEvidence, sectors, thesisName]);

  const runMatch = useCallback(async () => {
    setBusy('match');
    setError(null);
    setNotice(null);
    try {
      const data = await call<{ report: MatchReport }>('match', { method: 'POST', body: '{}' });
      setReport(data.report);
      setNotice(`${data.report.matches.length} candidate(s) scored against the saved thesis.`);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(null);
    }
  }, [call]);

  const saveDeal = useCallback(async () => {
    if (!dealOpportunity) return;
    setBusy('deal');
    setError(null);
    setNotice(null);
    try {
      const probability = dealProbability.trim() === '' ? undefined : Number(dealProbability);
      await call(`deals/${dealOpportunity}`, {
        method: 'PUT',
        body: JSON.stringify({
          value_cents: Math.round((Number(dealValue) || 0) * 100),
          currency: dealCurrency.trim().toUpperCase(),
          probability,
          owner: dealOwner.trim(),
          next_action: dealAction.trim(),
          next_action_due: toTimestamp(dealDue),
          actor: 'console operator',
        }),
      });
      setNotice('Planning record saved. The forecast recomputes from these numbers.');
      await refresh();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(null);
    }
  }, [call, dealAction, dealCurrency, dealDue, dealOpportunity, dealOwner, dealProbability, dealValue, refresh]);

  const generateProposal = useCallback(async () => {
    if (!proposalOpportunity) return;
    setBusy('proposal');
    setError(null);
    setNotice(null);
    try {
      const data = await call<{ proposal: Proposal }>(`opportunities/${proposalOpportunity}/proposal`, {
        method: 'POST',
        body: JSON.stringify({
          objectives: splitLines(objectives),
          scope: splitLines(scope),
          timeline: timeline.trim(),
          next_steps: splitLines(nextSteps),
          actor: 'console operator',
        }),
      });
      setProposal(data.proposal);
      setNotice(`Proposal v${data.proposal.version} generated from recorded facts.`);
      await refresh();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(null);
    }
  }, [call, nextSteps, objectives, proposalOpportunity, refresh, scope, timeline]);

  const saveRaise = useCallback(async () => {
    setBusy('raise');
    setError(null);
    setNotice(null);
    try {
      await call('raise', {
        method: 'PUT',
        body: JSON.stringify({
          round: raiseRound.trim(),
          instrument: raiseInstrument.trim(),
          target_amount_cents: Math.round((Number(raiseTarget) || 0) * 100),
          currency: raiseCurrency.trim().toUpperCase(),
          use_of_funds: splitLines(raiseUse),
          traction: splitLines(raiseTraction),
          actor: 'console operator',
        }),
      });
      setNotice('Raise profile saved. Investor proposals and drafts now quote these operator-supplied facts.');
      await refresh();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(null);
    }
  }, [call, raiseCurrency, raiseInstrument, raiseRound, raiseTarget, raiseTraction, raiseUse, refresh]);

  const createCampaign = useCallback(async () => {
    setBusy('campaign');
    setError(null);
    setNotice(null);
    try {
      await call('campaigns', {
        method: 'POST',
        body: JSON.stringify({
          name: campaignName.trim(),
          category: campaignCategory || undefined,
          stage: campaignStage || undefined,
          approach: campaignApproach,
          tone: campaignTone,
          sender_name: campaignSender.trim(),
          sender_role: campaignRole.trim(),
          sender_organization: campaignOrg.trim(),
          max_per_plan: 5,
          actor: campaignSender.trim() || 'console operator',
        }),
      });
      setCampaignName('');
      setNotice('Campaign saved. Plan it to render drafts — every draft still needs its own approval.');
      await refresh();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(null);
    }
  }, [call, campaignApproach, campaignCategory, campaignName, campaignOrg, campaignRole, campaignSender, campaignStage, campaignTone, refresh]);

  const planCampaign = useCallback(
    async (campaign: Campaign) => {
      setBusy(`plan-${campaign.id}`);
      setError(null);
      setNotice(null);
      setCampaignPlan(null);
      try {
        const data = await call<CampaignPlan>(`campaigns/${campaign.id}/plan`, { method: 'POST', body: '{}' });
        setCampaignPlan(data.plan);
        setNotice(
          `${data.plan.created.length} draft(s) created, ${data.plan.skipped?.length ?? 0} skipped. Approve each draft on the outreach page.`,
        );
        await refresh();
      } catch (err) {
        setError((err as Error).message);
      } finally {
        setBusy(null);
      }
    },
    [call, refresh],
  );

  const createWorkspace = useCallback(async () => {
    setBusy('workspace');
    setError(null);
    setNotice(null);
    try {
      const response = await fetch('/api/connect/workspaces', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name: workspaceName.trim(), actor: 'console operator' }),
      });
      const data = await response.json();
      if (!response.ok) throw new Error(data?.error ?? `workspace creation failed with HTTP ${response.status}`);
      setWorkspaceName('');
      setWorkspace(data.workspace.id);
      setNotice(
        `Workspace "${data.workspace.name}" created: its own encrypted records, mailbox authorizations and audit trail.`,
      );
      const listResponse = await fetch('/api/connect/workspaces', { cache: 'no-store' });
      const listData = await listResponse.json();
      setWorkspaces(listData.workspaces ?? []);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(null);
    }
  }, [workspaceName]);

  const rankActions = useCallback(async () => {
    setBusy('actions');
    setError(null);
    setNotice(null);
    try {
      const data = await call<{ next_actions: NextActionReport }>('next-actions', { method: 'POST', body: '{}' });
      setActions(data.next_actions);
      setNotice(`${data.next_actions.actions.length} action(s) ranked from recorded facts.`);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(null);
    }
  }, [call]);

  const prepareAction = useCallback(
    async (opportunityId: string) => {
      setBusy(`prepare-${opportunityId}`);
      setError(null);
      setNotice(null);
      try {
        const data = await call<{ draft: { id: string; recipient_email: string; status: string } }>(
          'next-actions/prepare',
          {
            method: 'POST',
            body: JSON.stringify({
              opportunity_id: opportunityId,
              sender_name: (actionSender || campaignSender).trim(),
              sender_role: campaignRole.trim(),
              sender_organization: campaignOrg.trim(),
              actor: 'console operator',
            }),
          },
        );
        setNotice(
          `Draft ${data.draft.id} prepared for ${data.draft.recipient_email}. It is ${data.draft.status}: a named person must approve it before anything is sent.`,
        );
        await refresh();
      } catch (err) {
        setError((err as Error).message);
      } finally {
        setBusy(null);
      }
    },
    [actionSender, call, campaignOrg, campaignRole, campaignSender, refresh],
  );

  const recordNegotiation = useCallback(async () => {
    if (!negOpportunity) return;
    setBusy('negotiation');
    setError(null);
    setNotice(null);
    try {
      const data = await call<{ negotiation: Negotiation }>(`negotiations/${negOpportunity}`, {
        method: 'PUT',
        body: JSON.stringify({
          status: negStatus,
          terms: splitLines(negTerms),
          counterparty_name: negCounterparty.trim(),
          counterparty_role: negCounterpartyRole.trim(),
          agreement_ref: negRef.trim(),
          signed_at: toTimestamp(negSigned),
          notes: negNotes.trim(),
          actor: 'console operator',
        }),
      });
      setNotice(`${data.negotiation.organization}: negotiation recorded as ${data.negotiation.status}.`);
      await refresh();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(null);
    }
  }, [call, negCounterparty, negCounterpartyRole, negNotes, negOpportunity, negRef, negSigned, negStatus, negTerms, refresh]);

  const addSignal = useCallback(async () => {
    setBusy('signal');
    setError(null);
    setNotice(null);
    try {
      await call('market-signals', {
        method: 'POST',
        body: JSON.stringify({
          kind: signalKind,
          organization: signalOrg.trim(),
          claim: signalClaim.trim(),
          source: signalSource.trim(),
          impact: signalImpact.trim(),
          actor: 'console operator',
        }),
      });
      setSignalOrg('');
      setSignalClaim('');
      setSignalSource('');
      setSignalImpact('');
      setNotice('Signal recorded with its source. An observation without a source is refused.');
      await refresh();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(null);
    }
  }, [call, refresh, signalClaim, signalImpact, signalKind, signalOrg, signalSource]);

  return (
    <div className="mx-auto flex min-h-dvh w-full max-w-6xl flex-col gap-4 p-4 font-mono text-emerald-400">
      <header className="flex flex-wrap items-start justify-between gap-4 rounded border border-cyan-900 bg-zinc-950 p-4">
        <div>
          <h1 className="text-lg font-bold uppercase tracking-widest text-cyan-300">
            Business Development Intelligence
          </h1>
          <p className="mt-1 max-w-2xl text-[11px] leading-relaxed text-zinc-500">
            Matching, pipeline forecasting and proposals are arithmetic over recorded facts and operator-supplied
            numbers. Nothing is estimated here, and every generated draft still needs a named human approval.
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
          <Link href="/partnership" className="rounded border border-emerald-800 px-3 py-1 text-emerald-400 hover:border-emerald-500">
            Outreach
          </Link>
          <Link href="/connect" className="rounded border border-cyan-800 px-3 py-1 text-cyan-400 hover:border-cyan-500">
            AI connections
          </Link>
        </div>
      </header>

      <section className="flex flex-wrap items-center gap-2 rounded border border-zinc-900 bg-zinc-950/60 p-3">
        <span className="text-[10px] uppercase tracking-widest text-zinc-500">Workspace</span>
        <select
          value={workspace || 'default'}
          onChange={(event) => setWorkspace(event.target.value === 'default' ? '' : event.target.value)}
          className={inputClass}
        >
          <option value="default">Default workspace</option>
          {workspaces
            .filter((item) => !item.default)
            .map((item) => (
              <option key={item.id} value={item.id}>
                {item.name} · {item.opportunities} org(s) · {item.pending_approval} pending
              </option>
            ))}
        </select>
        <input
          value={workspaceName}
          onChange={(event) => setWorkspaceName(event.target.value)}
          placeholder="New workspace name"
          className={inputClass}
        />
        <button
          type="button"
          disabled={busy !== null || workspaceName.trim() === ''}
          onClick={() => void createWorkspace()}
          className={buttonClass}
        >
          {busy === 'workspace' ? 'Creating…' : 'Create workspace'}
        </button>
        <span className="text-[10px] leading-relaxed text-zinc-600">
          Every workspace has its own encrypted records, mailbox authorizations and audit trail. Switching the workspace
          in the top bar carries across outreach, business development and the command center.
        </span>
      </section>

      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        {[
          { label: 'Planned deals', value: forecast?.deals ?? 0 },
          { label: 'Open pipeline', value: forecast?.open_deals ?? 0 },
          {
            label: 'Weighted',
            value: forecast?.weighted_total_cents !== undefined && forecast?.currency
              ? money(forecast.weighted_total_cents, forecast.currency)
              : forecast?.currencies?.length
                ? `${forecast.currencies.length} currencies`
                : '—',
          },
          { label: 'Actions due', value: forecast?.next_actions_due ?? 0 },
        ].map((card) => (
          <div key={card.label} className="rounded border border-zinc-900 bg-zinc-950/60 p-3">
            <div className="text-[10px] uppercase tracking-widest text-zinc-500">{card.label}</div>
            <div className="text-xl font-bold text-emerald-300">{card.value}</div>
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
        <h2 className="text-[11px] font-bold uppercase tracking-widest text-zinc-400">1 · Thesis and strategic matching</h2>
        <div className="grid gap-2 sm:grid-cols-2">
          <input
            value={thesisName}
            onChange={(event) => setThesisName(event.target.value)}
            placeholder="Mandate name (required)"
            className={inputClass}
          />
          <input
            value={minCompatibility}
            onChange={(event) => setMinCompatibility(event.target.value)}
            placeholder="Minimum recorded compatibility (0–100)"
            className={inputClass}
          />
          <input
            value={sectors}
            onChange={(event) => setSectors(event.target.value)}
            placeholder="Sectors, comma separated (e.g. inference infrastructure)"
            className={inputClass}
          />
          <input
            value={capabilities}
            onChange={(event) => setCapabilities(event.target.value)}
            placeholder="Capabilities sought, comma separated (e.g. marketplace, SDK)"
            className={inputClass}
          />
        </div>
        <label className="flex items-center gap-2 text-[11px] text-zinc-400">
          <input
            type="checkbox"
            checked={requireEvidence}
            onChange={(event) => setRequireEvidence(event.target.checked)}
          />
          Require at least one cited claim before a candidate can be scored
        </label>
        <div className="flex flex-wrap gap-2">
          <button type="button" disabled={busy !== null || thesisName.trim() === ''} onClick={() => void saveThesis()} className={buttonClass}>
            {busy === 'thesis' ? 'Saving…' : 'Save thesis'}
          </button>
          <button
            type="button"
            disabled={busy !== null}
            onClick={() => void runMatch()}
            className="rounded border border-cyan-800 px-3 py-1 text-[11px] font-bold uppercase tracking-wider text-cyan-300 hover:border-cyan-500 disabled:opacity-40"
          >
            {busy === 'match' ? 'Scoring…' : 'Score pipeline'}
          </button>
          <span className="self-center text-[10px] text-zinc-600">
            Weights: sector {report?.weights.sector ?? 40} · capability {report?.weights.capability ?? 30} · compatibility{' '}
            {report?.weights.compatibility ?? 20} · evidence {report?.weights.evidence ?? 10}
          </span>
        </div>

        {report && (
          <div className="rounded border border-zinc-800 bg-black p-2 text-xs">
            <div className="flex flex-wrap gap-3 text-[10px] text-zinc-600">
              <span>{report.matches.length} matched</span>
              <span>{report.excluded?.length ?? 0} excluded</span>
              <span>{new Date(report.checked_at).toLocaleString()}</span>
            </div>
            {(report.warnings ?? []).map((warning) => (
              <p key={warning} className="mt-1 text-[11px] text-amber-400">
                ! {warning}
              </p>
            ))}
            <ul className="mt-2 flex flex-col gap-2">
              {report.matches.map((match) => (
                <li key={match.opportunity_id} className="rounded border border-zinc-900 p-2">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="text-zinc-100">{match.organization}</span>
                    <span className="rounded border border-cyan-800 px-2 py-0.5 text-[10px] text-cyan-300">
                      {match.score}/100 · {match.band}
                    </span>
                    <span className="text-zinc-600">{match.stage}</span>
                    <span className="text-zinc-600">
                      {match.contactable_contacts}/{match.contacts} contactable
                    </span>
                    <span className="text-zinc-600">{match.evidence_count} cited</span>
                    <button
                      type="button"
                      onClick={() => setDealOpportunity(match.opportunity_id)}
                      className="ml-auto rounded border border-zinc-800 px-2 py-0.5 text-[10px] text-zinc-400 hover:border-cyan-700"
                    >
                      Plan deal
                    </button>
                  </div>
                  <div className="mt-1 flex flex-wrap gap-3 text-[10px] text-zinc-500">
                    <span>sector {match.breakdown.sector}</span>
                    <span>capability {match.breakdown.capability}</span>
                    <span>compatibility {match.breakdown.compatibility}</span>
                    <span>evidence {match.breakdown.evidence}</span>
                  </div>
                  {(match.reasons ?? []).map((reason) => (
                    <p key={reason} className="text-[11px] text-emerald-500">
                      + {reason}
                    </p>
                  ))}
                  {(match.gaps ?? []).map((gap) => (
                    <p key={gap} className="text-[11px] text-amber-500">
                      − {gap}
                    </p>
                  ))}
                </li>
              ))}
            </ul>
            {(report.excluded ?? []).length > 0 && (
              <div className="mt-2 text-[10px] text-zinc-500">
                {report.excluded?.map((item) => (
                  <p key={item.organization}>
                    {item.organization}: {item.reason}
                  </p>
                ))}
              </div>
            )}
          </div>
        )}
      </section>

      <section className="flex flex-col gap-2 rounded border border-zinc-900 bg-zinc-950/40 p-3">
        <h2 className="text-[11px] font-bold uppercase tracking-widest text-zinc-400">2 · Pipeline and forecast</h2>
        <div className="grid gap-2 sm:grid-cols-3">
          <select value={dealOpportunity} onChange={(event) => setDealOpportunity(event.target.value)} className={inputClass}>
            <option value="">select opportunity</option>
            {opportunities.map((item) => (
              <option key={item.id} value={item.id}>
                {item.organization}
              </option>
            ))}
          </select>
          <input value={dealValue} onChange={(event) => setDealValue(event.target.value)} placeholder="Deal value (e.g. 25000)" className={inputClass} />
          <input value={dealCurrency} onChange={(event) => setDealCurrency(event.target.value)} placeholder="Currency (USD)" className={inputClass} />
          <input
            value={dealProbability}
            onChange={(event) => setDealProbability(event.target.value)}
            placeholder="Probability % (blank = stage default)"
            className={inputClass}
          />
          <input value={dealOwner} onChange={(event) => setDealOwner(event.target.value)} placeholder="Owner" className={inputClass} />
          <input value={dealDue} onChange={(event) => setDealDue(event.target.value)} placeholder="Next action date (YYYY-MM-DD)" className={inputClass} />
        </div>
        <input
          value={dealAction}
          onChange={(event) => setDealAction(event.target.value)}
          placeholder="Next action (what happens next, and who owns it)"
          className={inputClass}
        />
        <button type="button" disabled={busy !== null || !dealOpportunity} onClick={() => void saveDeal()} className={`self-start ${buttonClass}`}>
          {busy === 'deal' ? 'Saving…' : 'Save planning record'}
        </button>

        {forecast && (
          <div className="rounded border border-zinc-800 bg-black p-2 text-xs">
            <div className="flex flex-wrap gap-3 text-[10px] text-zinc-500">
              <span>{forecast.deals} deal(s)</span>
              <span>{forecast.open_deals} open</span>
              <span>{forecast.won_deals} won</span>
              <span>{forecast.deals_without_value} without a value</span>
            </div>
            <table className="mt-2 w-full text-left text-[11px]">
              <thead className="text-[10px] uppercase text-zinc-600">
                <tr>
                  <th className="py-1">Currency</th>
                  <th>Deals</th>
                  <th>Open value</th>
                  <th>Weighted</th>
                  <th>Won</th>
                  <th>Contracted</th>
                  <th>Realized</th>
                </tr>
              </thead>
              <tbody className="text-zinc-300">
                {forecast.currencies.map((row) => (
                  <tr key={row.currency} className="border-t border-zinc-900">
                    <td className="py-1 text-cyan-300">{row.currency}</td>
                    <td>{row.deals}</td>
                    <td>{money(row.open_value_cents, row.currency)}</td>
                    <td>{money(row.weighted_cents, row.currency)}</td>
                    <td>{money(row.won_value_cents, row.currency)}</td>
                    <td>{money(row.contracted_cents, row.currency)}</td>
                    <td>{money(row.realized_cents, row.currency)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
            <div className="mt-2 grid gap-1 text-[10px] text-zinc-500">
              {forecast.by_stage.map((row) => (
                <span key={row.stage}>
                  {row.stage}: {row.deals} deal(s), default {row.default_probability}%
                  {row.operator_probability_deals > 0 ? `, ${row.operator_probability_deals} operator override(s)` : ''}
                  {row.closed ? ' (closed)' : ''}
                </span>
              ))}
            </div>
            {(forecast.warnings ?? []).map((warning) => (
              <p key={warning} className="mt-1 text-[11px] text-amber-400">
                ! {warning}
              </p>
            ))}
            <details className="mt-2 text-[10px] text-zinc-500">
              <summary className="cursor-pointer text-zinc-400">Assumptions behind these numbers</summary>
              <ul className="mt-1 list-disc pl-4">
                {forecast.assumptions.map((assumption) => (
                  <li key={assumption}>{assumption}</li>
                ))}
              </ul>
            </details>
          </div>
        )}
      </section>

      <section className="flex flex-col gap-2 rounded border border-zinc-900 bg-zinc-950/40 p-3">
        <h2 className="text-[11px] font-bold uppercase tracking-widest text-zinc-400">3 · Follow-ups and silent threads</h2>
        {followUps && (
          <div className="grid gap-2 sm:grid-cols-2">
            <div className="rounded border border-zinc-800 bg-black p-2 text-xs">
              <div className="text-[10px] uppercase text-zinc-500">
                Scheduled within {Math.round(followUps.window_hours / 24)} day(s) · {followUps.overdue} overdue
              </div>
              <ul className="mt-1 flex flex-col gap-1">
                {followUps.due.length === 0 && <li className="text-[11px] text-zinc-600">Nothing scheduled.</li>}
                {followUps.due.map((item) => (
                  <li key={`${item.opportunity_id}-${item.action}`} className="text-[11px]">
                    <span className={item.overdue ? 'text-red-400' : 'text-zinc-300'}>
                      {item.organization}: {item.action}
                    </span>
                    <span className="ml-2 text-zinc-600">
                      {item.due ? day(item.due) : 'no date'}
                      {item.overdue ? ` · ${item.days_overdue}d overdue` : ''}
                      {item.owner ? ` · ${item.owner}` : ''}
                    </span>
                  </li>
                ))}
              </ul>
            </div>
            <div className="rounded border border-zinc-800 bg-black p-2 text-xs">
              <div className="text-[10px] uppercase text-zinc-500">Awaiting a reply (7+ days, no answer recorded)</div>
              <ul className="mt-1 flex flex-col gap-1">
                {followUps.awaiting_reply.length === 0 && <li className="text-[11px] text-zinc-600">No silent threads.</li>}
                {followUps.awaiting_reply.map((item) => (
                  <li key={`${item.opportunity_id}-waiting`} className="text-[11px]">
                    <span className="text-amber-300">{item.organization}</span>
                    <span className="ml-2 text-zinc-600">
                      {item.days_waiting}d · {item.last_email}
                    </span>
                  </li>
                ))}
              </ul>
            </div>
          </div>
        )}
      </section>

      <section className="flex flex-col gap-2 rounded border border-zinc-900 bg-zinc-950/40 p-3">
        <h2 className="text-[11px] font-bold uppercase tracking-widest text-zinc-400">4 · Business proposal</h2>
        <div className="grid gap-2 sm:grid-cols-2">
          <select
            value={proposalOpportunity}
            onChange={(event) => setProposalOpportunity(event.target.value)}
            className={inputClass}
          >
            <option value="">select opportunity</option>
            {opportunities.map((item) => (
              <option key={item.id} value={item.id}>
                {item.organization}
              </option>
            ))}
          </select>
          <input value={timeline} onChange={(event) => setTimeline(event.target.value)} placeholder="Timeline (your words)" className={inputClass} />
        </div>
        <textarea
          value={objectives}
          onChange={(event) => setObjectives(event.target.value)}
          rows={2}
          placeholder="Objectives ISI brings — one per line"
          className={inputClass}
        />
        <textarea
          value={scope}
          onChange={(event) => setScope(event.target.value)}
          rows={2}
          placeholder="Proposed scope — one per line"
          className={inputClass}
        />
        <textarea
          value={nextSteps}
          onChange={(event) => setNextSteps(event.target.value)}
          rows={2}
          placeholder="Next steps — one per line (optional)"
          className={inputClass}
        />
        <button
          type="button"
          disabled={busy !== null || !proposalOpportunity}
          onClick={() => void generateProposal()}
          className={`self-start ${buttonClass}`}
        >
          {busy === 'proposal' ? 'Generating…' : 'Generate proposal'}
        </button>
        {proposal && (
          <div className="rounded border border-zinc-800 bg-black p-3 text-xs">
            <div className="flex flex-wrap items-center gap-2 text-[10px] text-zinc-500">
              <span className="text-cyan-300">
                {proposal.title} · v{proposal.version}
              </span>
              <span>{proposal.generated_by}</span>
              <span>by {proposal.created_by}</span>
            </div>
            <pre className="mt-2 max-h-80 overflow-auto whitespace-pre-wrap text-[11px] leading-relaxed text-zinc-300">
              {proposal.markdown}
            </pre>
          </div>
        )}
        {proposals.length > 0 && (
          <ul className="flex flex-col gap-1">
            {proposals.map((item) => (
              <li key={item.id} className="flex flex-wrap items-center gap-2 rounded border border-zinc-900 bg-black px-2 py-1 text-[11px]">
                <span className="text-zinc-300">{item.organization}</span>
                <span className="text-zinc-600">
                  v{item.version} · {day(item.created_at)}
                </span>
                <button
                  type="button"
                  onClick={() => setProposal(item)}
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
        <h2 className="text-[11px] font-bold uppercase tracking-widest text-zinc-400">5 · Fundraising profile</h2>
        <p className="text-[10px] text-zinc-600">
          Only you supply these figures. Investor-category proposals quote them verbatim; the module adds no round,
          amount or traction of its own.
        </p>
        <div className="grid gap-2 sm:grid-cols-3">
          <input value={raiseRound} onChange={(event) => setRaiseRound(event.target.value)} placeholder="Round (e.g. Seed)" className={inputClass} />
          <input value={raiseInstrument} onChange={(event) => setRaiseInstrument(event.target.value)} placeholder="Instrument (e.g. SAFE)" className={inputClass} />
          <input value={raiseTarget} onChange={(event) => setRaiseTarget(event.target.value)} placeholder="Target amount" className={inputClass} />
          <input value={raiseCurrency} onChange={(event) => setRaiseCurrency(event.target.value)} placeholder="Currency (USD)" className={inputClass} />
          <textarea
            value={raiseUse}
            onChange={(event) => setRaiseUse(event.target.value)}
            rows={2}
            placeholder="Use of funds — one per line (required)"
            className={`sm:col-span-2 ${inputClass}`}
          />
          <textarea
            value={raiseTraction}
            onChange={(event) => setRaiseTraction(event.target.value)}
            rows={2}
            placeholder="Traction you can defend — one per line (optional)"
            className={`sm:col-span-3 ${inputClass}`}
          />
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <button type="button" disabled={busy !== null} onClick={() => void saveRaise()} className={buttonClass}>
            {busy === 'raise' ? 'Saving…' : 'Save raise profile'}
          </button>
          {raise?.configured && (
            <span className="text-[10px] text-zinc-500">
              stored: {raise.round} · {money(raise.target_amount_cents, raise.currency)}
            </span>
          )}
        </div>
      </section>

      <section className="flex flex-col gap-2 rounded border border-zinc-900 bg-zinc-950/40 p-3">
        <h2 className="text-[11px] font-bold uppercase tracking-widest text-zinc-400">6 · Personalized campaigns</h2>
        <div className="grid gap-2 sm:grid-cols-3">
          <input value={campaignName} onChange={(event) => setCampaignName(event.target.value)} placeholder="Campaign name" className={inputClass} />
          <select value={campaignCategory} onChange={(event) => setCampaignCategory(event.target.value)} className={inputClass}>
            <option value="">any category</option>
            {CATEGORIES.map((item) => (
              <option key={item} value={item}>
                {item.replace(/_/g, ' ')}
              </option>
            ))}
          </select>
          <select value={campaignStage} onChange={(event) => setCampaignStage(event.target.value)} className={inputClass}>
            <option value="">any stage</option>
            {STAGES.map((item) => (
              <option key={item} value={item}>
                {item}
              </option>
            ))}
          </select>
          <select value={campaignApproach} onChange={(event) => setCampaignApproach(event.target.value)} className={inputClass}>
            {APPROACHES.map((item) => (
              <option key={item} value={item}>
                {item.replace(/_/g, ' ')}
              </option>
            ))}
          </select>
          <select value={campaignTone} onChange={(event) => setCampaignTone(event.target.value)} className={inputClass}>
            {TONES.map((item) => (
              <option key={item} value={item}>
                {item}
              </option>
            ))}
          </select>
          <input value={campaignSender} onChange={(event) => setCampaignSender(event.target.value)} placeholder="Sender name (required)" className={inputClass} />
          <input value={campaignRole} onChange={(event) => setCampaignRole(event.target.value)} placeholder="Sender role" className={inputClass} />
          <input value={campaignOrg} onChange={(event) => setCampaignOrg(event.target.value)} placeholder="Sender organization" className={inputClass} />
        </div>
        <button
          type="button"
          disabled={busy !== null || campaignName.trim() === '' || campaignSender.trim() === ''}
          onClick={() => void createCampaign()}
          className={`self-start ${buttonClass}`}
        >
          {busy === 'campaign' ? 'Saving…' : 'Create campaign'}
        </button>

        <ul className="flex flex-col gap-1">
          {campaigns.map((campaign) => (
            <li key={campaign.id} className="flex flex-wrap items-center gap-2 rounded border border-zinc-900 bg-black px-2 py-1 text-[11px]">
              <span className="text-zinc-200">{campaign.name}</span>
              <span className="rounded border border-zinc-700 px-1.5 py-0.5 text-[10px] text-zinc-400">{campaign.status}</span>
              <span className="text-zinc-600">
                {campaign.approach.replace(/_/g, ' ')} · {campaign.tone} · {campaign.draft_ids?.length ?? 0} draft(s)
              </span>
              <button
                type="button"
                disabled={busy !== null}
                onClick={() => void planCampaign(campaign)}
                className="ml-auto rounded border border-cyan-900 px-2 py-0.5 text-[10px] text-cyan-400 hover:border-cyan-600 disabled:opacity-40"
              >
                {busy === `plan-${campaign.id}` ? 'Planning…' : 'Plan drafts'}
              </button>
            </li>
          ))}
        </ul>

        {campaignPlan && (
          <div className="rounded border border-zinc-800 bg-black p-2 text-xs">
            <div className="text-[10px] uppercase text-zinc-500">
              {campaignPlan.created.length} created · {campaignPlan.skipped?.length ?? 0} skipped
            </div>
            <ul className="mt-1 flex flex-col gap-1">
              {campaignPlan.created.map((draft) => (
                <li key={draft.id} className="text-[11px] text-emerald-300">
                  {draft.recipient_email} · {draft.status} · {draft.subject}
                </li>
              ))}
              {(campaignPlan.skipped ?? []).map((skip) => (
                <li key={`${skip.organization}-${skip.email ?? skip.reason}`} className="text-[11px] text-amber-400">
                  skipped {skip.organization}: {skip.reason}
                </li>
              ))}
            </ul>
            <Link href="/partnership" className="mt-2 inline-block text-[11px] text-cyan-400 hover:text-cyan-300">
              Approve these drafts in Outreach →
            </Link>
          </div>
        )}
      </section>

      <section className="flex flex-col gap-2 rounded border border-zinc-900 bg-zinc-950/40 p-3">
        <h2 className="text-[11px] font-bold uppercase tracking-widest text-zinc-400">7 · Next best actions</h2>
        <p className="text-[10px] text-zinc-600">
          Priority is computed from recorded fit, urgency, value and momentum. The queue writes nothing and sends
          nothing; preparing a draft still leaves it PENDING_APPROVAL.
        </p>
        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            disabled={busy !== null}
            onClick={() => void rankActions()}
            className={buttonClass}
          >
            {busy === 'actions' ? 'Ranking…' : 'Rank next actions'}
          </button>
          <input
            value={actionSender}
            onChange={(event) => setActionSender(event.target.value)}
            placeholder="Sender name for prepared drafts"
            className={inputClass}
          />
        </div>
        {actions && (
          <div className="rounded border border-zinc-800 bg-black p-2 text-xs">
            {(actions.warnings ?? []).map((warning) => (
              <p key={warning} className="text-[11px] text-amber-400">
                ! {warning}
              </p>
            ))}
            <ul className="mt-1 flex flex-col gap-2">
              {actions.actions.map((action) => (
                <li key={`${action.opportunity_id}-${action.kind}`} className="rounded border border-zinc-900 p-2">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="rounded border border-cyan-800 px-1.5 py-0.5 text-[10px] text-cyan-300">
                      {action.priority}
                    </span>
                    <span className="text-zinc-100">{action.organization}</span>
                    <span className="text-zinc-500">{action.kind.replace(/_/g, ' ')}</span>
                    <span className="text-zinc-600">{action.stage}</span>
                    <span className="text-[10px] text-zinc-600">
                      fit {action.breakdown.fit} · urgency {action.breakdown.urgency} · value {action.breakdown.value} ·
                      momentum {action.breakdown.momentum}
                    </span>
                    {!['send_approved_draft', 'approve_or_edit_draft', 'record_realized_revenue', 'advance_negotiation', 'close_research_gap'].includes(
                      action.kind,
                    ) && (
                      <button
                        type="button"
                        disabled={busy !== null}
                        onClick={() => void prepareAction(action.opportunity_id)}
                        className="ml-auto rounded border border-emerald-900 px-2 py-0.5 text-[10px] text-emerald-400 hover:border-emerald-600 disabled:opacity-40"
                      >
                        {busy === `prepare-${action.opportunity_id}` ? 'Preparing…' : 'Prepare draft'}
                      </button>
                    )}
                  </div>
                  <p className="mt-1 text-[11px] text-zinc-300">{action.action}</p>
                  {(action.reasons ?? []).map((reason) => (
                    <p key={reason} className="text-[10px] text-zinc-600">
                      + {reason}
                    </p>
                  ))}
                </li>
              ))}
            </ul>
            <details className="mt-2 text-[10px] text-zinc-500">
              <summary className="cursor-pointer text-zinc-400">How priority is computed</summary>
              <ul className="mt-1 list-disc pl-4">
                {actions.criteria.map((criterion) => (
                  <li key={criterion}>{criterion}</li>
                ))}
              </ul>
            </details>
          </div>
        )}
      </section>

      <section className="flex flex-col gap-2 rounded border border-zinc-900 bg-zinc-950/40 p-3">
        <h2 className="text-[11px] font-bold uppercase tracking-widest text-zinc-400">8 · Negotiations and agreements</h2>
        <div className="grid gap-2 sm:grid-cols-3">
          <select value={negOpportunity} onChange={(event) => setNegOpportunity(event.target.value)} className={inputClass}>
            <option value="">select opportunity</option>
            {opportunities.map((item) => (
              <option key={item.id} value={item.id}>
                {item.organization}
              </option>
            ))}
          </select>
          <select value={negStatus} onChange={(event) => setNegStatus(event.target.value)} className={inputClass}>
            {['PREPARING', 'IN_DISCUSSION', 'TERMS_PROPOSED', 'AGREEMENT_SIGNED', 'STALLED', 'ABANDONED'].map((item) => (
              <option key={item} value={item}>
                {item.replace(/_/g, ' ')}
              </option>
            ))}
          </select>
          <input
            value={negCounterparty}
            onChange={(event) => setNegCounterparty(event.target.value)}
            placeholder="Counterparty signatory"
            className={inputClass}
          />
          <input
            value={negCounterpartyRole}
            onChange={(event) => setNegCounterpartyRole(event.target.value)}
            placeholder="Counterparty role"
            className={inputClass}
          />
          <input value={negRef} onChange={(event) => setNegRef(event.target.value)} placeholder="Agreement reference (required when signed)" className={inputClass} />
          <input value={negSigned} onChange={(event) => setNegSigned(event.target.value)} placeholder="Signed date (YYYY-MM-DD)" className={inputClass} />
        </div>
        <textarea
          value={negTerms}
          onChange={(event) => setNegTerms(event.target.value)}
          rows={2}
          placeholder="Agreed or discussed terms — one per line"
          className={inputClass}
        />
        <input value={negNotes} onChange={(event) => setNegNotes(event.target.value)} placeholder="Notes" className={inputClass} />
        <button
          type="button"
          disabled={busy !== null || !negOpportunity}
          onClick={() => void recordNegotiation()}
          className={`self-start ${buttonClass}`}
        >
          {busy === 'negotiation' ? 'Saving…' : 'Save negotiation'}
        </button>
        <p className="text-[10px] text-zinc-600">
          Marking an agreement signed moves that opportunity to PARTNERED and requires a reference plus at least one
          recorded term.
        </p>
        <ul className="flex flex-col gap-1">
          {negotiations.map((item) => (
            <li key={item.id} className="rounded border border-zinc-900 bg-black px-2 py-1 text-[11px]">
              <div className="flex flex-wrap items-center gap-2">
                <span className="text-zinc-200">{item.organization}</span>
                <span className="rounded border border-zinc-700 px-1.5 py-0.5 text-[10px] text-zinc-400">{item.status}</span>
                {item.agreement_ref && <span className="text-cyan-600">{item.agreement_ref}</span>}
                {item.signed_at && <span className="text-zinc-600">signed {day(item.signed_at)}</span>}
              </div>
              {(item.terms ?? []).length > 0 && <p className="text-zinc-500">{(item.terms ?? []).join(' · ')}</p>}
            </li>
          ))}
        </ul>
      </section>

      <section className="flex flex-col gap-2 rounded border border-zinc-900 bg-zinc-950/40 p-3">
        <h2 className="text-[11px] font-bold uppercase tracking-widest text-zinc-400">9 · Market and competitor signals</h2>
        <div className="grid gap-2 sm:grid-cols-3">
          <select value={signalKind} onChange={(event) => setSignalKind(event.target.value)} className={inputClass}>
            {['competitor', 'market', 'funding', 'regulation', 'customer'].map((item) => (
              <option key={item} value={item}>
                {item}
              </option>
            ))}
          </select>
          <input value={signalOrg} onChange={(event) => setSignalOrg(event.target.value)} placeholder="Organization" className={inputClass} />
          <input value={signalSource} onChange={(event) => setSignalSource(event.target.value)} placeholder="Source URL (required)" className={inputClass} />
        </div>
        <input value={signalClaim} onChange={(event) => setSignalClaim(event.target.value)} placeholder="What was observed" className={inputClass} />
        <input value={signalImpact} onChange={(event) => setSignalImpact(event.target.value)} placeholder="Why it matters to ISI" className={inputClass} />
        <button
          type="button"
          disabled={busy !== null || signalOrg.trim() === '' || signalClaim.trim() === '' || signalSource.trim() === ''}
          onClick={() => void addSignal()}
          className={`self-start ${buttonClass}`}
        >
          {busy === 'signal' ? 'Saving…' : 'Record signal'}
        </button>
        <ul className="flex flex-col gap-1">
          {signals.map((item) => (
            <li key={item.id} className="rounded border border-zinc-900 bg-black px-2 py-1 text-[11px]">
              <div className="flex flex-wrap items-center gap-2">
                <span className="text-cyan-300">{item.kind}</span>
                <span className="text-zinc-200">{item.organization}</span>
                <span className="text-zinc-600">{item.source}</span>
              </div>
              <p className="text-zinc-400">{item.claim}</p>
              {item.impact && <p className="text-[10px] text-zinc-600">impact: {item.impact}</p>}
            </li>
          ))}
        </ul>
      </section>
    </div>
  );
}
