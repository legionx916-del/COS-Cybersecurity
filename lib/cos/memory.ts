import { createHash } from 'node:crypto';
import { findApproval, type ApprovalRecord } from './constitution';

/**
 * Memory governance.
 *
 * Four partitions with different write rules. Working and long-term memory are ordinary storage.
 * Protected memory and system rules cannot be written by an agent at all: a write needs a human
 * approval record for the exact action, and every write is versioned so a rollback is possible.
 */

export type Partition = 'working' | 'long_term' | 'protected' | 'system_rules';

export interface MemoryEntry {
  partition: Partition;
  key: string;
  value: string;
  version: number;
  written_by: string;
  written_at: number;
  digest: string;
}

export interface WriteRequest {
  partition: Partition;
  key: string;
  value: string;
  actor: string;
  channel: 'human' | 'agent' | 'system';
}

export type WriteResult =
  | { ok: true; entry: MemoryEntry }
  | { ok: false; code: string; message: string; approval?: ApprovalRecord };

type Store = Map<string, MemoryEntry[]>;

function store(): Store {
  const g = globalThis as unknown as { __cosMemory?: Store };
  if (!g.__cosMemory) g.__cosMemory = new Map();
  return g.__cosMemory;
}

function digest(entry: Omit<MemoryEntry, 'digest'>): string {
  return createHash('sha3-512')
    .update(JSON.stringify(entry))
    .digest('hex');
}

const GUARDED: Partition[] = ['protected', 'system_rules'];

export function writeMemory(request: WriteRequest): WriteResult {
  const { partition, key, value, actor, channel } = request;
  const history = store().get(`${partition}:${key}`) ?? [];

  if (GUARDED.includes(partition) && channel !== 'human') {
    return {
      ok: false,
      code: 'MEMORY_PROTECTED',
      message: `Partition "${partition}" is human-write-only; an ${channel} channel cannot modify it.`,
    };
  }

  if (GUARDED.includes(partition)) {
    const approval = findApproval(`write_${partition}`);
    if (!approval) {
      return {
        ok: false,
        code: 'HUMAN_APPROVAL_REQUIRED',
        message: `Writing "${partition}" requires an explicit approval record for write_${partition}.`,
        approval: undefined,
      };
    }
  }

  const previous = history[history.length - 1];
  const draft: Omit<MemoryEntry, 'digest'> = {
    partition,
    key,
    value,
    version: (previous?.version ?? 0) + 1,
    written_by: actor,
    written_at: Date.now(),
  };
  const entry: MemoryEntry = { ...draft, digest: digest(draft) };
  store().set(`${partition}:${key}`, [...history, entry]);
  return { ok: true, entry };
}

export function readMemory(partition: Partition, key: string): MemoryEntry | undefined {
  const history = store().get(`${partition}:${key}`) ?? [];
  return history[history.length - 1];
}

export function history(partition: Partition, key: string): MemoryEntry[] {
  return store().get(`${partition}:${key}`) ?? [];
}

export function rollback(partition: Partition, key: string, toVersion: number): MemoryEntry | undefined {
  const entries = history(partition, key);
  const target = entries.find((entry) => entry.version === toVersion);
  if (!target) return undefined;
  const restored: MemoryEntry = {
    ...target,
    version: (entries[entries.length - 1]?.version ?? 0) + 1,
    written_at: Date.now(),
    digest: digest({
      partition,
      key,
      value: target.value,
      version: (entries[entries.length - 1]?.version ?? 0) + 1,
      written_by: target.written_by,
      written_at: Date.now(),
    }),
  };
  store().set(`${partition}:${key}`, [...entries, restored]);
  return restored;
}

export function partitionInventory(): { partition: Partition; keys: number; entries: number }[] {
  const counts = new Map<Partition, { keys: number; entries: number }>();
  for (const [compound, entries] of store()) {
    const partition = compound.split(':')[0] as Partition;
    const current = counts.get(partition) ?? { keys: 0, entries: 0 };
    counts.set(partition, { keys: current.keys + 1, entries: current.entries + entries.length });
  }
  return (['working', 'long_term', 'protected', 'system_rules'] as Partition[]).map((partition) => ({
    partition,
    keys: counts.get(partition)?.keys ?? 0,
    entries: counts.get(partition)?.entries ?? 0,
  }));
}
