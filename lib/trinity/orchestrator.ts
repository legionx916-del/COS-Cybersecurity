import { randomUUID } from 'node:crypto';
import { respond } from '@/lib/isi-brain';
import { authorize, snapshot, type Authorized, type Decision, type VerifyError } from '@/lib/cos/engine';
import { getLead, type Lead } from '@/lib/leads';
import { runCrew } from './crew';
import { runDebate } from './autogen';
import { runSwarm } from './swarm';
import type { AgentRun, KernelOutcome, Pattern, Proposal, RunRecord } from './types';

/**
 * ISI Trinity orchestrator.
 *
 * Picks the pattern that fits the request, runs the engines, then sends every proposal through
 * the deterministic safety kernel. The orchestrator can propose and route; it has no path to
 * execution that skips the kernel.
 */

export function choosePattern(message: string): { pattern: Pattern; reason: string } {
  const text = message.toLowerCase().trim();

  // Open, comparative questions go to the swarm: several lenses, measured agreement.
  if (/\b(what should|which|compare|versus|vs\b|better option|why|how do i|how should|options)\b/.test(text)) {
    return {
      pattern: 'swarm',
      reason: 'The request asks for a comparative judgement, so Swarm answers it from independent lenses and reports measured agreement.',
    };
  }

  // Decisions with competing costs go to negotiation.
  if (/\b(should|either|isolate|contain|decide|choose|trade-?off)\b/.test(text)) {
    return {
      pattern: 'debate',
      reason: 'The request is a decision with competing costs, so AutoGen negotiates before anything is proposed.',
    };
  }

  return {
    pattern: 'crew',
    reason: 'The request is work, so the CrewAI specialists file proposals directly.',
  };
}

function isAuthorized(decision: Decision): decision is Authorized {
  return decision.ok === true;
}

function gate(proposal: Proposal): KernelOutcome {
  const state = snapshot();
  const decision = authorize({
    action: proposal.action,
    subject: `${proposal.target} · ${proposal.scope}`,
    domain: proposal.domain,
    epoch: state.epoch,
    state_hash: state.state_hash,
    attested: true,
    signers: state.nodes.slice(0, state.threshold),
    identity: { actor: proposal.agent, channel: 'agent', origin: 'trinity' },
    agent: proposal.agent,
    rationale: proposal.rationale,
    evidence: proposal.evidence,
    human_approval: false,
  });

  if (!isAuthorized(decision)) {
    const error = decision as VerifyError;
    return {
      proposalId: proposal.id,
      agent: proposal.agent,
      action: proposal.action,
      target: proposal.target,
      ok: false,
      fault: {
        step: error.step,
        level: error.level,
        code: error.code,
        message: error.message,
      },
    };
  }

  const receipt = decision.receipt;
  return {
    proposalId: proposal.id,
    agent: proposal.agent,
    action: proposal.action,
    target: proposal.target,
    ok: true,
    receipt: {
      id: receipt.receipt_id,
      epoch: receipt.epoch,
      hash: receipt.decision_hash,
      prev: receipt.prev_hash,
    },
  };
}

function withDebateChoice(agents: AgentRun[], chosen: string): AgentRun[] {
  return agents.map((agent) => ({
    ...agent,
    proposals: agent.proposals.map((proposal) =>
      proposal.action === 'isolate_device' || proposal.action === 'open_assessment'
        ? { ...proposal, action: chosen, rationale: `${proposal.rationale} Negotiated outcome: ${chosen}.` }
        : proposal,
    ),
  }));
}

function summarise(outcomes: KernelOutcome[]): string {
  const authorized = outcomes.filter((o) => o.ok);
  const refused = outcomes.filter((o) => !o.ok);

  const lines = [
    `Kernel: ${authorized.length} of ${outcomes.length} proposals authorized at epoch ${snapshot().epoch}.`,
  ];

  for (const outcome of authorized) {
    lines.push(
      `Authorized ${outcome.action} for ${outcome.target} — receipt ${outcome.receipt?.hash.slice(0, 16)}…`,
    );
  }

  for (const outcome of refused) {
    lines.push(
      `Refused ${outcome.action} for ${outcome.target} — ${outcome.fault?.step} level ${outcome.fault?.level} (${outcome.fault?.code})${outcome.fault?.code === 'HUMAN_APPROVAL_REQUIRED' ? '; a human operator can approve it in the kernel console' : ''}.`,
    );
  }

  return lines.join('\n');
}

export function runTrinity(message: string, leadId?: string): RunRecord {
  const lead: Lead | undefined = getLead(leadId);
  const base = respond(message, leadId);
  const { pattern, reason } = choosePattern(message);

  let agents = runCrew({ message, lead });
  let debate;
  let swarm;

  if (pattern === 'debate') {
    debate = runDebate({ message, lead });
    agents = withDebateChoice(agents, debate.chosen);
  }

  if (pattern === 'swarm') {
    swarm = runSwarm({ message, lead });
  }

  const proposals = agents.flatMap((agent) => agent.proposals);
  const outcomes = proposals.map(gate);

  const body = [
    base.reply,
    '',
    `Trinity routed this through ${pattern}. ${reason}`,
  ];

  if (debate) {
    body.push(
      `AutoGen negotiated ${debate.rounds.length} rounds and resolved: ${debate.resolution}`,
      `Resolver: ${debate.resolver}.`,
    );
  }

  if (swarm) {
    body.push(
      `Swarm agreement: ${(swarm.agreement * 100).toFixed(0)}% across ${swarm.workers.length} lenses.`,
      swarm.consensus,
    );
  }

  body.push('', summarise(outcomes));

  const record: RunRecord = {
    id: randomUUID(),
    pattern,
    reason,
    leadId: lead?.id,
    agents,
    debate,
    swarm,
    outcomes,
    reply: body.join('\n'),
    chips: base.chips,
    link: base.link,
  };

  return record;
}
