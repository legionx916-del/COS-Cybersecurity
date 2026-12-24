import {
  createHash,
  createPrivateKey,
  createPublicKey,
  generateKeyPairSync,
  sign as cryptoSign,
  verify as cryptoVerify,
  type KeyObject,
} from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';

/**
 * Local key material for the COS control plane.
 *
 * Every signing key lives in one state directory with 0600 permissions and never leaves it. No
 * key is committed, returned over HTTP or written into a log: callers only ever see fingerprints.
 */

export type KeyAlgorithm = 'ed25519' | 'ml-dsa-65';

export interface KeyPair {
  algorithm: KeyAlgorithm;
  kid: string;
  publicKey: KeyObject;
  privateKey: KeyObject;
  publicPem: string;
  privatePem: string;
}

export function resolveStateDir(dir?: string): string {
  const chosen = dir || process.env.ISI_STATE_DIR || path.join(process.cwd(), '.legion-state', 'isi-cos');
  fs.mkdirSync(chosen, { recursive: true, mode: 0o700 });
  return chosen;
}

function writePrivate(file: string, data: string): void {
  if (fs.existsSync(file)) return;
  const descriptor = fs.openSync(file, 'wx', 0o600);
  try {
    fs.writeFileSync(descriptor, data, 'utf8');
    fs.fsyncSync(descriptor);
  } finally {
    fs.closeSync(descriptor);
  }
}

function writePublic(file: string, data: string): void {
  if (fs.existsSync(file)) return;
  fs.writeFileSync(file, data, { encoding: 'utf8', mode: 0o644 });
}

export function loadOrCreateKeyPair(name: string, algorithm: KeyAlgorithm, stateDir: string): KeyPair {
  const dir = resolveStateDir(stateDir);
  const privatePath = path.join(dir, `${name}.key.pem`);
  const publicPath = path.join(dir, `${name}.pub.pem`);

  let privatePem: string;
  let publicPem: string;

  if (fs.existsSync(privatePath) && fs.existsSync(publicPath)) {
    privatePem = fs.readFileSync(privatePath, 'utf8');
    publicPem = fs.readFileSync(publicPath, 'utf8');
  } else {
    const pair = algorithm === 'ed25519' ? generateKeyPairSync('ed25519') : generateKeyPairSync('ml-dsa-65');
    const rawPrivate = pair.privateKey.export({ type: 'pkcs8', format: 'pem' });
    const rawPublic = pair.publicKey.export({ type: 'spki', format: 'pem' });
    privatePem = String(rawPrivate);
    publicPem = String(rawPublic);
    writePrivate(privatePath, privatePem);
    writePublic(publicPath, publicPem);
  }

  const privateKey = createPrivateKey(privatePem);
  const publicKey = createPublicKey(publicPem);
  const expectedType = algorithm === 'ed25519' ? 'ed25519' : 'ml-dsa-65';
  if (privateKey.asymmetricKeyType !== expectedType || publicKey.asymmetricKeyType !== expectedType) {
    throw new Error(`Key ${name} in ${dir} is not a ${algorithm} key.`);
  }

  return {
    algorithm,
    kid: createHash('sha256').update(publicPem).digest('hex').slice(0, 16),
    publicKey,
    privateKey,
    publicPem,
    privatePem,
  };
}

/** Signs UTF-8 bytes and returns a hex signature. Ed25519 and ML-DSA-65 take a null digest. */
export function signBytes(privateKey: KeyObject, data: string | Buffer): string {
  return cryptoSign(null, typeof data === 'string' ? Buffer.from(data, 'utf8') : data, privateKey).toString('hex');
}

export function verifyBytes(publicKey: KeyObject, data: string | Buffer, signatureHex: string): boolean {
  try {
    const signature = Buffer.from(signatureHex, 'hex');
    if (signature.length === 0) return false;
    return cryptoVerify(null, typeof data === 'string' ? Buffer.from(data, 'utf8') : data, publicKey, signature);
  } catch {
    return false;
  }
}
