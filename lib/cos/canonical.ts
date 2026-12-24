import { createHash } from 'node:crypto';

/**
 * Deterministic serialisation (RFC 8785 style) and hashing.
 *
 * The audit chain, approval payload digests and capability claims all depend on two processes
 * producing the same bytes for the same value. Rules: object keys sorted by UTF-16 code unit
 * order, no whitespace, arrays in order, numbers in ECMAScript JSON form, undefined object
 * properties omitted. Anything JSON cannot represent deterministically throws, so callers fail
 * closed instead of hashing an accidental "null".
 */

export function canonicalJson(value: unknown): string {
  return JSON.stringify(canonicalise(value, new Set<object>(), 0));
}

function canonicalise(value: unknown, seen: Set<object>, depth: number): unknown {
  if (depth > 64) throw new Error('Canonical value is nested too deeply.');
  if (value === null) return null;
  const kind = typeof value;
  if (kind === 'string' || kind === 'boolean') return value;
  if (kind === 'number') {
    if (!Number.isFinite(value as number)) throw new Error('Canonical value contains a non-finite number.');
    return value;
  }
  if (kind === 'undefined' || kind === 'function' || kind === 'symbol' || kind === 'bigint') {
    throw new Error(`Canonical value cannot contain a ${kind}.`);
  }
  if (Array.isArray(value)) {
    if (seen.has(value)) throw new Error('Canonical value contains a cycle.');
    seen.add(value);
    const out = value.map((item) => (item === undefined ? null : canonicalise(item, seen, depth + 1)));
    seen.delete(value);
    return out;
  }
  if (kind === 'object') {
    const obj = value as Record<string, unknown>;
    if (seen.has(obj)) throw new Error('Canonical value contains a cycle.');
    seen.add(obj);
    const out: Record<string, unknown> = {};
    for (const key of Object.keys(obj).sort()) {
      const entry = obj[key];
      if (entry === undefined) continue;
      out[key] = canonicalise(entry, seen, depth + 1);
    }
    seen.delete(obj);
    return out;
  }
  throw new Error(`Canonical value cannot contain a ${kind}.`);
}

export function sha256Hex(data: string | Buffer): string {
  return createHash('sha256').update(data).digest('hex');
}

/** SHA-256 over the canonical form of a JSON value. */
export function digestJson(value: unknown): string {
  return sha256Hex(canonicalJson(value));
}

/** Fingerprint of a public key in PEM form: first 16 hex characters of its SHA-256. */
export function keyFingerprint(publicPem: string): string {
  return sha256Hex(publicPem).slice(0, 16);
}
