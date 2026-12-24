#!/usr/bin/env node
/**
 * Independent ISI COS audit verifier.
 *
 * Reads an append-only receipt log and an ML-DSA-65 audit public key, then checks sequence
 * continuity, duplicate and reordered entries, canonical entry hashes, hash links, ML-DSA-65
 * signatures, timestamp consistency, policy version transitions and signed checkpoints. It uses
 * only node:crypto and does not import application code, so it can verify a log copied to another
 * machine.
 *
 * Usage:
 *   node scripts/isi-cos-audit-verify.mjs --input <receipts.log> --public-key <audit-signing.pub.pem> \
 *     [--checkpoints <checkpoints.log>] [--strict]
 */

import { createHash, createPublicKey, verify as cryptoVerify } from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';

const GENESIS_HASH = '0'.repeat(64);
const KNOWN_POLICY_VERSIONS = ['1.0'];

function usage(message) {
  if (message) console.error(`error: ${message}`);
  console.error('usage: node scripts/isi-cos-audit-verify.mjs --input <receipts.log> --public-key <audit-signing.pub.pem> [--checkpoints <checkpoints.log>] [--strict]');
  process.exit(2);
}

function parseArgs(argv) {
  const args = { input: '', publicKey: '', checkpoints: '', strict: false };
  for (let i = 0; i < argv.length; i += 1) {
    const token = argv[i];
    if (token === '--input') args.input = argv[++i] ?? '';
    else if (token === '--public-key') args.publicKey = argv[++i] ?? '';
    else if (token === '--checkpoints') args.checkpoints = argv[++i] ?? '';
    else if (token === '--strict') args.strict = true;
    else usage(`unknown argument ${token}`);
  }
  if (!args.publicKey) usage('--public-key is required');
  if (!args.input) args.input = path.join(process.cwd(), '.legion-state', 'isi-cos', 'audit', 'receipts.log');
  if (!args.checkpoints) {
    const sibling = path.join(path.dirname(args.input), 'checkpoints.log');
    if (fs.existsSync(sibling)) args.checkpoints = sibling;
  }
  return args;
}

function canonicalise(value, seen = new Set(), depth = 0) {
  if (depth > 64) throw new Error('value nested too deeply');
  if (value === null) return null;
  const kind = typeof value;
  if (kind === 'string' || kind === 'boolean') return value;
  if (kind === 'number') {
    if (!Number.isFinite(value)) throw new Error('non-finite number');
    return value;
  }
  if (kind !== 'object') throw new Error(`unsupported type ${kind}`);
  if (Array.isArray(value)) {
    if (seen.has(value)) throw new Error('cycle');
    seen.add(value);
    const out = value.map((item) => (item === undefined ? null : canonicalise(item, seen, depth + 1)));
    seen.delete(value);
    return out;
  }
  if (seen.has(value)) throw new Error('cycle');
  seen.add(value);
  const out = {};
  for (const key of Object.keys(value).sort()) {
    if (value[key] === undefined) continue;
    out[key] = canonicalise(value[key], seen, depth + 1);
  }
  seen.delete(value);
  return out;
}

function canonicalJson(value) {
  return JSON.stringify(canonicalise(value));
}

function sha256Hex(data) {
  return createHash('sha256').update(data).digest('hex');
}

function bodyHash(receipt) {
  const { entry_hash: _entryHash, signature: _signature, ...body } = receipt;
  return sha256Hex(canonicalJson(body) + receipt.prev_hash);
}

function verifyHex(publicKey, data, signatureHex) {
  try {
    const signature = Buffer.from(signatureHex, 'hex');
    if (signature.length === 0) return false;
    return cryptoVerify(null, Buffer.from(data, 'utf8'), publicKey, signature);
  } catch {
    return false;
  }
}

function readJsonLines(file) {
  if (!fs.existsSync(file)) return [];
  return fs
    .readFileSync(file, 'utf8')
    .split('\n')
    .filter((line) => line.trim().length > 0)
    .map((line, index) => {
      try {
        return JSON.parse(line);
      } catch {
        throw new Error(`${file}:${index + 1} is not valid JSON`);
      }
    });
}

function main() {
  const args = parseArgs(process.argv.slice(2));
  let publicKey;
  try {
    const pem = fs.readFileSync(args.publicKey, 'utf8');
    publicKey = createPublicKey(pem);
    if (publicKey.asymmetricKeyType !== 'ml-dsa-65') throw new Error('public key is not ML-DSA-65');
  } catch (error) {
    console.error(`AUDIT VERIFIER ERROR: cannot load public key: ${error.message}`);
    process.exit(2);
  }

  let receipts;
  let checkpoints;
  try {
    receipts = readJsonLines(args.input);
    checkpoints = args.checkpoints ? readJsonLines(args.checkpoints) : [];
  } catch (error) {
    console.error(`AUDIT VERIFIER ERROR: ${error.message}`);
    process.exit(2);
  }

  const errors = [];
  const checks = {
    sequence: true,
    chain: true,
    signatures: true,
    timestamps: true,
    policy: true,
    checkpoints: true,
    tamper: true,
  };
  const fail = (bucket, code, message) => {
    checks[bucket] = false;
    errors.push(`${code}: ${message}`);
  };

  let previousHash = GENESIS_HASH;
  let lastTime = -Infinity;
  let lastPolicy = KNOWN_POLICY_VERSIONS[0];
  const seenSequences = new Set();
  const seenEvents = new Set();

  receipts.forEach((receipt, index) => {
    const seq = Number.isInteger(receipt.sequence) ? receipt.sequence : null;
    if (seq === null || seq !== index) fail('sequence', 'SEQUENCE_GAP', `entry ${index} has sequence ${String(receipt.sequence)}, expected ${index}`);
    if (seq !== null && seenSequences.has(seq)) fail('sequence', 'SEQUENCE_DUPLICATE', `sequence ${seq} appears twice`);
    if (seq !== null) seenSequences.add(seq);
    if (receipt.event_id) {
      if (seenEvents.has(receipt.event_id)) fail('sequence', 'EVENT_ID_DUPLICATE', `event ${receipt.event_id} appears twice`);
      seenEvents.add(receipt.event_id);
    }

    if (receipt.prev_hash !== previousHash) fail('chain', 'HASH_LINK_BROKEN', `entry ${index} does not link to the previous hash`);

    let recomputed = null;
    try {
      recomputed = bodyHash(receipt);
    } catch (error) {
      fail('tamper', 'ENTRY_NOT_CANONICAL', `entry ${index}: ${error.message}`);
    }
    if (recomputed !== null && recomputed !== receipt.entry_hash) {
      fail('chain', 'ENTRY_HASH_MISMATCH', `entry ${index} was modified`);
    }

    if (recomputed !== null) {
      if (!verifyHex(publicKey, receipt.entry_hash, receipt.signature)) fail('signatures', 'SIGNATURE_INVALID', `entry ${index} signature does not verify`);
    } else {
      fail('signatures', 'SIGNATURE_INVALID', `entry ${index} cannot be verified`);
    }

    const parsed = Date.parse(receipt.timestamp);
    if (!Number.isFinite(parsed) || typeof receipt.time_ms !== 'number' || Math.abs(parsed - receipt.time_ms) > 1500) {
      fail('timestamps', 'TIMESTAMP_INVALID', `entry ${index} has an inconsistent timestamp`);
    } else if (receipt.time_ms < lastTime) {
      fail('timestamps', 'TIMESTAMP_REVERSED', `entry ${index} is earlier than the previous entry`);
    }
    if (typeof receipt.time_ms === 'number') lastTime = Math.max(lastTime, receipt.time_ms);

    if (!KNOWN_POLICY_VERSIONS.includes(receipt.policy_version)) {
      fail('policy', 'POLICY_VERSION_UNKNOWN', `entry ${index} names policy ${String(receipt.policy_version)}`);
    } else if (receipt.policy_version !== lastPolicy) {
      fail('policy', 'POLICY_VERSION_TRANSITION', `entry ${index} changes policy without a signed transition`);
      lastPolicy = receipt.policy_version;
    }

    previousHash = receipt.entry_hash;
  });

  for (const checkpoint of checkpoints) {
    const target = receipts[checkpoint.sequence];
    if (!target) {
      fail('checkpoints', 'CHECKPOINT_SEQUENCE_MISSING', `checkpoint names sequence ${checkpoint.sequence}`);
      continue;
    }
    if (target.entry_hash !== checkpoint.head_hash) fail('checkpoints', 'CHECKPOINT_HEAD_MISMATCH', `chain differs from checkpoint at sequence ${checkpoint.sequence}`);
    const { signature, ...body } = checkpoint;
    if (!verifyHex(publicKey, canonicalJson(body), signature)) fail('checkpoints', 'CHECKPOINT_SIGNATURE_INVALID', `checkpoint at sequence ${checkpoint.sequence} signature does not verify`);
  }

  if (checks.chain === false || checks.tamper === false) checks.tamper = false;

  const strictClean = !args.strict || errors.filter((error) => !error.startsWith('TIMESTAMP_')).length === 0;
  const verified =
    checks.sequence &&
    checks.chain &&
    checks.signatures &&
    checks.timestamps &&
    checks.policy &&
    checks.checkpoints &&
    checks.tamper &&
    errors.length === 0 &&
    strictClean;

  console.log('ISI COS AUDIT VERIFIER');
  console.log('');
  console.log(`Receipt count:       ${receipts.length}`);
  console.log(`Checkpoints:         ${checkpoints.length}`);
  console.log(`Sequence integrity:  ${checks.sequence ? 'PASS' : 'FAIL'}`);
  console.log(`Hash-chain integrity:${checks.chain ? ' PASS' : ' FAIL'}`);
  console.log(`Signature checks:   ${checks.signatures ? 'PASS' : 'FAIL'}`);
  console.log(`Timestamp checks:   ${checks.timestamps ? 'PASS' : 'FAIL'}`);
  console.log(`Policy transitions: ${checks.policy ? 'PASS' : 'FAIL'}`);
  console.log(`Checkpoint checks:  ${checks.checkpoints ? 'PASS' : 'FAIL'}`);
  console.log(`Tamper detection:   ${checks.tamper ? 'PASS' : 'FAIL'}`);
  if (errors.length > 0) {
    console.log('');
    for (const error of errors.slice(0, 25)) console.log(`  - ${error}`);
    if (errors.length > 25) console.log(`  ... ${errors.length - 25} more`);
  }
  console.log('');
  console.log(`Head: ${previousHash}`);
  console.log(`FINAL RESULT: ${verified ? 'VERIFIED' : 'FAILED'}`);
  process.exit(verified ? 0 : 1);
}

main();
