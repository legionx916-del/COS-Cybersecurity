/**
 * Deterministic context filters.
 *
 * Raw repositories are never fed to a model. Artifacts are ranked, redacted and
 * compressed first, which cuts token cost, hallucination surface and leakage.
 */

const SECRET_PATTERNS = Object.freeze([
  { regex: /\bsk-[A-Za-z0-9_-]{16,}\b/g, replacement: '[REDACTED_API_KEY]' },
  { regex: /\b(?:ghp|gho|ghs|github_pat)_[A-Za-z0-9_]{16,}\b/g, replacement: '[REDACTED_GITHUB_TOKEN]' },
  { regex: /\bAKIA[0-9A-Z]{16}\b/g, replacement: '[REDACTED_AWS_KEY]' },
  {
    regex: /((?:api[_-]?key|secret|token|password|passwd)\s*[:=]\s*['"])[^'"]{4,}(['"])/gi,
    replacement: '$1[REDACTED]$2',
  },
  {
    regex: /(-----BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY-----)[\s\S]*?(-----END [^-]+-----)/g,
    replacement: '$1 [REDACTED] $2',
  },
]);

export function redactSecrets(text) {
  let out = String(text ?? '');
  for (const { regex, replacement } of SECRET_PATTERNS) {
    out = out.replace(regex, replacement);
  }
  return out;
}

export function estimateTokens(text) {
  return Math.ceil(String(text ?? '').length / 4);
}

/** Truncates at a line boundary and marks the cut. */
export function compressArtifact(content, { maxChars = 4000 } = {}) {
  const redacted = redactSecrets(content);
  if (redacted.length <= maxChars) {
    return { content: redacted, truncated: false, originalChars: redacted.length };
  }

  const cut = redacted.lastIndexOf('\n', maxChars);
  const boundary = cut > maxChars * 0.6 ? cut : maxChars;
  return {
    content: `${redacted.slice(0, boundary)}\n[TRUNCATED ${redacted.length - boundary} chars]`,
    truncated: true,
    originalChars: redacted.length,
  };
}

const FLAG_WEIGHTS = Object.freeze({
  eval: 3,
  shellExec: 2,
  sqlConcat: 2.5,
  pathTraversal: 1.5,
  secretHints: 3,
});

const SENSITIVE_PATH_HINTS = Object.freeze([
  'auth', 'login', 'session', 'crypto', 'key', 'secret', 'token', 'admin',
  'db', 'database', 'sql', 'query', 'exec', 'shell', 'upload', 'route', 'api',
]);

/** Ranks artifacts by deterministic risk so only the strongest slices travel. */
export function rankArtifacts(artifacts = []) {
  return [...artifacts]
    .map((artifact) => {
      let score = 0;
      for (const [flag, weight] of Object.entries(FLAG_WEIGHTS)) {
        if (flag === 'secretHints') score += (artifact.flags?.secretHints ?? 0) * weight;
        else if (artifact.flags?.[flag]) score += weight;
      }
      const lower = artifact.path.toLowerCase();
      if (SENSITIVE_PATH_HINTS.some((hint) => lower.includes(hint))) score += 1.5;
      if (artifact.lineCount > 400) score += 0.5;
      return { artifact, score };
    })
    .sort((a, b) => b.score - a.score || a.artifact.path.localeCompare(b.artifact.path));
}

export function selectSlices(graph, { maxArtifacts = 12, maxCharsPerArtifact = 4000, loadContent } = {}) {
  const ranked = rankArtifacts(graph?.artifacts ?? []).slice(0, maxArtifacts);
  const slices = [];

  for (const { artifact, score } of ranked) {
    const raw = typeof loadContent === 'function' ? loadContent(artifact) : null;
    if (typeof raw !== 'string') continue;
    const compressed = compressArtifact(raw, { maxChars: maxCharsPerArtifact });
    slices.push({
      path: artifact.path,
      language: artifact.language,
      riskScore: Number(score.toFixed(2)),
      truncated: compressed.truncated,
      content: compressed.content,
      estimatedTokens: estimateTokens(compressed.content),
    });
  }

  return {
    slices,
    totalChars: slices.reduce((sum, s) => sum + s.content.length, 0),
    estimatedTokens: slices.reduce((sum, s) => sum + s.estimatedTokens, 0),
  };
}
