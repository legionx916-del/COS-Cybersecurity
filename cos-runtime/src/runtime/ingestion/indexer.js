import fs from 'node:fs';
import path from 'node:path';

const SKIP_DIRECTORIES = new Set([
  '.git',
  'node_modules',
  'dist',
  'build',
  'out',
  'target',
  '.next',
  '.venv',
  'venv',
  '__pycache__',
  '.cache',
  '.freebuff',
  'coverage',
]);

const BINARY_EXTENSIONS = new Set([
  '.png', '.jpg', '.jpeg', '.gif', '.webp', '.ico', '.pdf', '.zip', '.gz', '.tar',
  '.exe', '.dll', '.so', '.dylib', '.bin', '.gguf', '.onnx', '.pt', '.woff', '.woff2',
  '.ttf', '.otf', '.mp3', '.mp4', '.mov', '.wav',
]);

export function isBinaryPath(filePath) {
  return BINARY_EXTENSIONS.has(path.extname(filePath).toLowerCase());
}

/**
 * Deterministic repository index. Models never walk the filesystem; this runs
 * before any inference and produces the bounded artifact list they may see.
 */
export function indexRepository(
  root,
  { maxFiles = 500, maxFileSizeKB = 256, allowBinaryFiles = false, skipDirectories = [] } = {},
) {
  const files = [];
  const skipped = { directories: 0, tooLarge: 0, binary: 0, limit: 0 };
  const skip = new Set([...SKIP_DIRECTORIES, ...skipDirectories]);
  const byteLimit = Math.max(1, Number(maxFileSizeKB)) * 1024;

  const walk = (dir) => {
    if (files.length >= maxFiles) return;

    let entries;
    try {
      entries = fs.readdirSync(dir, { withFileTypes: true });
    } catch {
      return;
    }

    for (const entry of entries) {
      if (files.length >= maxFiles) {
        skipped.limit += 1;
        return;
      }

      const full = path.join(dir, entry.name);
      const rel = path.relative(root, full);

      if (entry.isSymbolicLink()) continue;

      if (entry.isDirectory()) {
        if (skip.has(entry.name)) {
          skipped.directories += 1;
          continue;
        }
        walk(full);
        continue;
      }

      if (!entry.isFile()) continue;
      if (!allowBinaryFiles && isBinaryPath(full)) {
        skipped.binary += 1;
        continue;
      }

      let stat;
      try {
        stat = fs.statSync(full);
      } catch {
        continue;
      }

      if (stat.size > byteLimit) {
        skipped.tooLarge += 1;
        continue;
      }

      files.push({
        path: rel.split(path.sep).join('/'),
        fullPath: full,
        size: stat.size,
        ext: path.extname(full).toLowerCase(),
      });
    }
  };

  walk(root);

  files.sort((a, b) => a.path.localeCompare(b.path));
  return { root, files, skipped, constraints: { maxFiles, maxFileSizeKB, allowBinaryFiles } };
}
