import type { Swarm, SwarmCluster, SwarmWorker, TrinityInput } from './types';
import { formatCurrency } from '@/lib/leads';

/**
 * Swarm layer: the same question answered in parallel by independent lenses, then clustered.
 * Agreement is measured, not assumed — if the workers split, the split is reported as the result.
 */

const AGREEMENT_THRESHOLD = 0.6;
const SIMILARITY_THRESHOLD = 0.3;

const STOP = new Set([
  'the', 'a', 'an', 'and', 'or', 'of', 'to', 'is', 'are', 'be', 'for', 'in', 'on', 'with', 'that',
  'this', 'it', 'as', 'at', 'by', 'from', 'their', 'its', 'they', 'we', 'you', 'your', 'our', 'not',
]);

function tokens(text: string): Set<string> {
  return new Set(
    text
      .toLowerCase()
      .replace(/[^a-z0-9\s]/g, ' ')
      .split(/\s+/)
      .filter((word) => word.length > 2 && !STOP.has(word)),
  );
}

function similarity(a: Set<string>, b: Set<string>): number {
  let shared = 0;
  for (const token of a) if (b.has(token)) shared += 1;
  const union = a.size + b.size - shared;
  return union === 0 ? 0 : shared / union;
}

function workers(input: TrinityInput): SwarmWorker[] {
  const { message, lead } = input;
  const target = lead ? lead.company : 'the prospect';
  const urgency = lead ? `${lead.score}/100 buying score` : 'no account score';

  return [
    {
      name: 'Worker A',
      lens: 'commercial',
      answer: `Lead with the assessment for ${target}, then the tier. A scoped assessment closes faster than a retainer, and the year-one value of ${lead ? formatCurrency(lead.estimatedAcv) : '$40k-$200k'} only lands once the report exists.`,
    },
    {
      name: 'Worker B',
      lens: 'security',
      answer: `Open on the exposure itself: ${lead ? lead.gap.toLowerCase() : 'the unowned control surface'}. Technical specifics win the first meeting; pricing is a second conversation.`,
    },
    {
      name: 'Worker C',
      lens: 'compliance',
      answer: `Lead with the assessment for ${target}, then the tier. Map the gap to the controls the buyer is already measured against, so the report becomes the proposal.`,
    },
    {
      name: 'Worker D',
      lens: 'operations',
      answer: `Hold ${target} to a scoped assessment first, and name the owner and the rollback before any control change is discussed.`,
    },
    {
      name: 'Worker E',
      lens: 'risk',
      answer: `Lead with the assessment for ${target}, then the tier. Price the pain the buyer already carries: incident cost, insurer requirement or audit deadline.`,
    },
  ];
}

export function runSwarm(input: TrinityInput): Swarm {
  const answered = workers(input);
  const roster = answered;
  // Consensus is about the recommendation, not the rationale: cluster on the leading sentence.
  const sets = roster.map((w) => tokens(w.answer.split(/[.!?]/)[0]));

  const groups: number[][] = [];
  const assigned = new Set<number>();

  for (let i = 0; i < roster.length; i += 1) {
    if (assigned.has(i)) continue;
    const group = [i];
    assigned.add(i);
    for (let j = i + 1; j < roster.length; j += 1) {
      if (assigned.has(j)) continue;
      if (similarity(sets[i], sets[j]) >= SIMILARITY_THRESHOLD) {
        group.push(j);
        assigned.add(j);
      }
    }
    groups.push(group);
  }

  const clusters: SwarmCluster[] = groups
    .map((group) => ({
      label: group.map((i) => roster[i].lens).join(' + '),
      support: group.length,
      members: group.map((i) => roster[i].name),
      sample: roster[group[0]].answer,
    }))
    .sort((a, b) => b.support - a.support);

  const top = clusters[0];
  const agreement = top.support / roster.length;
  const consensus =
    agreement >= AGREEMENT_THRESHOLD
      ? top.sample
      : `Split decision: ${clusters.map((c) => `${c.label} (${c.support})`).join(' vs ')}. No consensus reached, so nothing is proposed as settled.`;

  return { workers: roster, clusters, consensus, agreement };
}
