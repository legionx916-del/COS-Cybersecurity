import type { AgentRun, Proposal, TrinityInput } from './types';
import { formatCurrency } from '@/lib/leads';

/**
 * CrewAI layer: a fixed crew of specialists, each with one job and one typed artifact.
 * Deterministic by construction — no external calls, so a run is reproducible byte for byte.
 */

let sequence = 0;

function proposal(p: Omit<Proposal, 'id'>): Proposal {
  sequence += 1;
  return { ...p, id: `prop-${sequence}` };
}

const TIERS: Record<string, { tier: string; monthly: number; fits: string }> = {
  Sentinel: { tier: 'Sentinel Baseline', monthly: 2400, fits: '25-250 seats, no security function' },
  Guardian: { tier: 'Guardian SOC', monthly: 6800, fits: 'regulated work, audit or insurer pressure' },
  Sovereign: { tier: 'Sovereign Quantum', monthly: 18500, fits: 'long-lived secrets, quantum exposure' },
};

function classify(message: string) {
  const text = message.toLowerCase();
  if (/(quantum|pqc|willow|crypto|harvest)/.test(text)) return 'Sovereign';
  if (/(hipaa|soc 2|soc2|iso|nist|cmmc|audit|insurer|compliance|regulator)/.test(text)) return 'Guardian';
  if (/(ransom|breach|incident|compromis|attack|intrusion)/.test(text)) return 'Guardian';
  return 'Sentinel';
}

export function runCrew(input: TrinityInput): AgentRun[] {
  const { message, lead } = input;
  const text = message.toLowerCase();
  const tierKey = classify(message);
  const tier = TIERS[tierKey];
  const acv = tier.monthly * 12;

  const intake: AgentRun = {
    agent: 'Intake',
    role: 'triage and fact extraction',
    summary: lead
      ? `Account ${lead.company} in ${lead.city}, ${lead.state}. ${lead.employees} staff, buying score ${lead.score}/100. Request: "${message.trim()}".`
      : `Request: "${message.trim()}". No account attached, so the crew works from the message alone.`,
    proposals: [],
  };

  const scope: AgentRun = {
    agent: 'Scope',
    role: 'engagement sizing',
    summary: lead
      ? `Recommends ${tier.tier} at ${formatCurrency(tier.monthly)} per month. Best fit: ${tier.fits}. Year one ${formatCurrency(acv)}.`
      : `Recommended shape is ${tier.tier} at ${formatCurrency(tier.monthly)} per month, for ${tier.fits}.`,
    proposals: [
      proposal({
        agent: 'Scope',
        domain: 'Cybersecurity',
        action: 'issue_quote',
        target: lead ? lead.company : 'prospective account',
        scope: `${tier.tier} · ${formatCurrency(tier.monthly)}/mo · ${formatCurrency(acv)} year one`,
        confidence: lead ? Math.min(0.95, 0.6 + lead.score / 250) : 0.62,
        rationale: lead
          ? `${lead.recommendedTier === tier.tier ? 'Matches' : 'Adjusts'} the tier on file, driven by ${lead.signals[0].toLowerCase()}.`
          : `No account data, so sized from the request: ${tier.fits}.`,
        evidence: lead ? [lead.signals[0], lead.gap] : [tier.fits],
      }),
    ],
  };

  // The domain follows the action: containment is a Security operation, an assessment is commercial
  // cybersecurity work. Filing an assessment under Security is what made the kernel refuse it.
  const remediationAction =
    /(ransom|breach|compromis|intrusion|attack)/.test(text) ||
    (lead ? /(ransom|breach)/i.test(lead.signals.join(' ')) : false)
      ? 'isolate_device'
      : 'open_assessment';

  const remediation: AgentRun = {
    agent: 'Remediation',
    role: 'containment and recovery',
    summary: lead
      ? `Gap in scope: ${lead.gap}`
      : 'No account gap on file, so remediation proposes a scoping assessment rather than a control change.',
    proposals: [
      proposal({
        agent: 'Remediation',
        domain: remediationAction === 'isolate_device' ? 'Security' : 'Cybersecurity',
        action: remediationAction,
        target: lead ? lead.company : 'prospective account',
        scope: lead ? lead.gap : '45-minute technical assessment',
        confidence: lead ? Math.min(0.92, 0.55 + lead.score / 300) : 0.58,
        rationale: lead
          ? `Direct response to the recorded gap: ${lead.gap}`
          : 'Assessment first, because no verified exposure is on record yet.',
        evidence: lead ? lead.signals : ['no account signals on file'],
      }),
    ],
  };

  const compliance: AgentRun = {
    agent: 'Compliance',
    role: 'control mapping and evidence',
    summary: lead
      ? `Maps the gap to SOC 2, HIPAA and ISO 27001 controls. Evidence available: ${lead.signals.length} recorded signals.`
      : 'Maps any proposed control to SOC 2, HIPAA and ISO 27001 obligations.',
    proposals: [
      proposal({
        agent: 'Compliance',
        domain: 'Cybersecurity',
        action: 'issue_recommendation',
        target: lead ? lead.company : 'prospective account',
        scope: lead ? `${lead.sector} control baseline` : 'generic control baseline',
        confidence: 0.7,
        rationale: 'Every recommendation must carry the control it satisfies and the evidence that proves it.',
        evidence: lead ? lead.signals.slice(0, 3) : ['baseline control set'],
      }),
    ],
  };

  const commerce: AgentRun = {
    agent: 'Commerce',
    role: 'partner economics',
    summary: lead
      ? `At the 15% base rate this engagement pays ${formatCurrency(Math.round(acv * 0.15))}, and ${formatCurrency(
          Math.round(acv * 0.22),
        )} at Principal rate.`
      : `At the 15% base rate a ${tier.tier} engagement pays ${formatCurrency(Math.round(acv * 0.15))} per year.`,
    proposals: [
      proposal({
        agent: 'Commerce',
        domain: 'Cybersecurity',
        action: 'issue_outreach',
        target: lead ? lead.company : 'prospective account',
        scope: lead ? `outreach to ${lead.contact.name}, ${lead.contact.role}` : 'outreach to the named contact',
        confidence: 0.66,
        rationale: lead ? lead.angle : 'Offer the assessment before the retainer.',
        evidence: lead ? [lead.angle] : ['assessment-first play'],
      }),
    ],
  };

  return [intake, scope, remediation, compliance, commerce];
}
