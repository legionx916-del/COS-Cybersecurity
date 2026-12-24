import fs from 'node:fs';
import path from 'node:path';

/**
 * Structured file-read worker. Returns capped content only, never a stream,
 * and re-validates the jail boundary in case it was ever invoked directly.
 */

const DEFAULT_MAX_BYTES = 131072;

export function assertJail(targetPath, jailRoot) {
  const root = path.resolve(jailRoot);
  const target = path.resolve(targetPath);
  if (target !== root && !target.startsWith(`${root}${path.sep}`)) {
    throw new Error('path escapes jail');
  }
  return target;
}

export function executeConstrainedRead(targetPath, maxBytes = DEFAULT_MAX_BYTES) {
  const buffer = fs.readFileSync(targetPath);
  const limit = Math.max(1, Math.min(Number(maxBytes) || DEFAULT_MAX_BYTES, DEFAULT_MAX_BYTES * 8));
  const truncated = buffer.length > limit;
  const slice = truncated ? buffer.subarray(0, limit) : buffer;

  return {
    status: 'SUCCESS',
    path: targetPath,
    size: buffer.length,
    truncated,
    content: slice.toString('utf8'),
  };
}

function main() {
  try {
    const inputArgs = JSON.parse(process.argv[2] || '{}');
    const targetPath = assertJail(inputArgs.targetPath, inputArgs.jailRoot);
    const result = executeConstrainedRead(targetPath, inputArgs.maxBytes);
    process.stdout.write(JSON.stringify(result));
    process.exit(0);
  } catch (error) {
    process.stderr.write(JSON.stringify({ status: 'ERROR', message: error.message }));
    process.exit(1);
  }
}

main();
