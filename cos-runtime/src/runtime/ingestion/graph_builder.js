import path from 'node:path';

/**
 * Builds the controlled artifact graph that cognition reasons over.
 * The graph — not the filesystem — is the model's substrate.
 */
export function buildArtifactGraph(files = [], { parsed = new Map() } = {}) {
  const artifacts = files.map((file, index) => {
    const meta = parsed.get(file.path) ?? {};
    return {
      id: `file_${String(index + 1).padStart(3, '0')}`,
      path: file.path,
      language: meta.language ?? guessLanguage(file.path),
      size: file.size ?? 0,
      lineCount: meta.lineCount ?? 0,
      imports: [],
      functions: meta.functions ?? [],
      routes: meta.routes ?? [],
      flags: {
        eval: Boolean(meta.hasEval),
        shellExec: Boolean(meta.hasShellExec),
        sqlConcat: Boolean(meta.hasSqlConcat),
        pathTraversal: Boolean(meta.hasPathTraversal),
        secretHints: meta.secretHints?.length ?? 0,
      },
    };
  });

  const bySuffix = new Map();
  for (const artifact of artifacts) {
    const noExt = artifact.path.replace(/\.[^./]+$/, '');
    bySuffix.set(noExt, artifact.id);
    bySuffix.set(path.posix.basename(noExt), artifact.id);
  }

  const edges = [];

  artifacts.forEach((artifact, index) => {
    const meta = parsed.get(artifact.path) ?? {};
    const resolved = [];

    for (const rawImport of meta.imports ?? []) {
      const normalized = String(rawImport).replace(/^\.\//, '').replace(/\.[a-z]+$/i, '');
      const targetId =
        bySuffix.get(normalized) ??
        bySuffix.get(path.posix.basename(normalized)) ??
        null;

      if (targetId && targetId !== artifact.id) {
        resolved.push(targetId);
        edges.push({ from: artifact.id, to: targetId, kind: 'import', specifier: rawImport });
      }
    }

    artifacts[index] = { ...artifact, imports: [...new Set(resolved)] };
  });

  return {
    artifacts,
    edges,
    stats: {
      artifacts: artifacts.length,
      edges: edges.length,
      languages: countBy(artifacts, 'language'),
    },
  };
}

export function guessLanguage(p) {
  if (p.endsWith('.js') || p.endsWith('.mjs') || p.endsWith('.cjs') || p.endsWith('.jsx')) return 'javascript';
  if (p.endsWith('.ts') || p.endsWith('.tsx')) return 'typescript';
  if (p.endsWith('.py')) return 'python';
  if (p.endsWith('.go')) return 'go';
  if (p.endsWith('.rs')) return 'rust';
  if (p.endsWith('.kt')) return 'kotlin';
  return 'unknown';
}

function countBy(items, key) {
  const out = {};
  for (const item of items) {
    const value = item[key] ?? 'unknown';
    out[value] = (out[value] ?? 0) + 1;
  }
  return out;
}
