import type { Lead } from '@/lib/leads';

export type Pattern = 'crew' | 'debate' | 'swarm';

export type Domain = 'Cybersecurity' | 'Security';

export interface Proposal {
  id: string;
  agent: string;
  domain: Domain;
  action: string;
  target: string;
  scope: string;
  confidence: number;
  rationale: string;
  evidence: string[];
}

export interface AgentRun {
  agent: string;
  role: string;
  summary: string;
  proposals: Proposal[];
}

export interface DebateRound {
  round: number;
  speaker: string;
  claim: string;
  evidence: string;
}

export interface Debate {
  topic: string;
  rounds: DebateRound[];
  resolver: string;
  resolution: string;
  chosen: string;
}

export interface SwarmWorker {
  name: string;
  lens: string;
  answer: string;
}

export interface SwarmCluster {
  label: string;
  support: number;
  members: string[];
  sample: string;
}

export interface Swarm {
  workers: SwarmWorker[];
  clusters: SwarmCluster[];
  consensus: string;
  agreement: number;
}

export interface KernelOutcome {
  proposalId: string;
  agent: string;
  action: string;
  target: string;
  ok: boolean;
  receipt?: { id: string; epoch: number; hash: string; prev: string };
  fault?: { step: string; level: number; code: string; message: string };
}

export interface RunRecord {
  id: string;
  pattern: Pattern;
  reason: string;
  leadId?: string;
  agents: AgentRun[];
  debate?: Debate;
  swarm?: Swarm;
  outcomes: KernelOutcome[];
  reply: string;
  chips: string[];
  link?: { href: string; label: string };
}

export interface TrinityInput {
  message: string;
  lead?: Lead;
}
