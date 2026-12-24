import fs from 'node:fs';
import path from 'node:path';

/**
 * Resolves a repository target inside the sandbox jail.
 * Anything that escapes the jail is refused before the indexer runs.
 */
export function resolveRepository(targetPath, jailRoot) {
  const anchor = path.resolve(jailRoot);
  const requested = String(targetPath ?? '.');
  const full = path.resolve(anchor, requested);

  if (full !== anchor && !full.startsWith(`${anchor}${path.sep}`)) {
    throw new Error('Repository path escapes jail');
  }
  if (!fs.existsSync(full)) {
    throw new Error(`Repository path does not exist: ${requested}`);
  }

  const stat = fs.statSync(full);
  if (!stat.isDirectory()) {
    throw new Error(`Repository path must be a directory: ${requested}`);
  }

  return fs.realpathSync(full);
}
