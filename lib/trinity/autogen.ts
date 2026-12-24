import type { Debate, DebateRound, TrinityInput } from './types';

/**
 * AutoGen layer: bounded negotiation between specialists who disagree.
 * The debate is deterministic, capped at three rounds, and must terminate in one resolution
 * with a named resolver. It cannot loop, and it cannot act — it only produces a proposal input.
 */

const CRITICAL = /(ransom|breach|compromis|intrusion|attack|exfiltration|fraud)/i;

export function runDebate(input: TrinityInput): Debate {
  const { message, lead } = input;
  const signals = lead ? lead.signals : [];
  const critical = CRITICAL.test(message) || signals.some((s) => CRITICAL.test(s));

  const rounds: DebateRound[] = [
    {
      round: 1,
      speaker: 'Security Advocate',
      claim: 'Contain first. Isolate the affected surface before scoping anything else.',
      evidence: signals[0] ?? (critical ? 'The request describes an active incident.' : 'No active incident on record, so containment is precautionary.'),
    },
    {
      round: 1,
      speaker: 'Operations Advocate',
      claim: 'Stage the change. Isolating a production surface can cost more than the exposure.',
      evidence: lead ? `${lead.employees} staff depend on the affected systems; the recorded gap is ${lead.gap.toLowerCase()}` : 'No account data on file to size the operational blast radius.',
    },
    {
      round: 2,
      speaker: 'Security Advocate',
      claim: critical
        ? 'The evidence set contains an active-compromise indicator. Precautionary staging is not defensible here.'
        : 'Containment can be scoped to the affected segment only, which preserves the rest of the estate.',
      evidence: critical ? signals.find((s) => CRITICAL.test(s)) ?? 'Request language indicates active compromise.' : 'Segmentation limits containment to the exposed segment.',
    },
    {
      round: 2,
      speaker: 'Operations Advocate',
      claim: critical
        ? 'Accept containment for the exposed segment, but require a named owner and a rollback window before execution.'
        : 'Accept a scoped assessment first, with containment pre-authorized if the assessment confirms exposure.',
      evidence: 'Both positions converge once the blast radius is named and reversible.',
    },
    {
      round: 3,
      speaker: 'Security Advocate',
      claim: critical ? 'Concede the rollback window. Require the containment to be recorded.' : 'Concede sequencing. Require containment authority if exposure is confirmed.',
      evidence: 'Convergence on a single executable action.',
    },
  ];

  const chosen = critical ? 'isolate_device' : 'open_assessment';

  return {
    topic: lead ? `Containment posture for ${lead.company}` : 'Containment posture for the request',
    rounds,
    resolver: 'Policy resolver (safety-first weighting)',
    resolution: critical
      ? 'Containment authorized for the exposed surface, with a named owner and a recorded rollback window. The kernel decides whether it executes.'
      : 'Scoped assessment first; containment stays pre-authorized and unexecuted until exposure is confirmed by evidence.',
    chosen,
  };
}
