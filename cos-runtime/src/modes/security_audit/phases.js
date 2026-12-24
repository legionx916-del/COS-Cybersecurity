import { PolicyViolation } from '../../kernel/isi.js';
import { buildArtifactGraph } from '../../runtime/ingestion/graph_builder.js';
import { indexRepository } from '../../runtime/ingestion/indexer.js';
import { parseArtifact } from '../../runtime/ingestion/parser.js';
import { resolveRepository } from '../../runtime/ingestion/resolver.js';
import { verifyFindings } from '../../runtime/verify/security_audit_verifier.js';

const FLAG_FOR_PATTERN = Object.freeze({
  EVAL_USAGE: 'eval',
  SHELL_EXEC: 'shellExec',
  SQL_CONCAT: 'sqlConcat',
  HARDCODED_SECRET: 'secretHints',
  PATH_TRAVERSAL: 'pathTraversal',
});

const MAX_MODEL_FINDINGS = 50;
const STATIC_SCAN_BUDGET = Number(process.env.COS_STATIC_SCAN_MAX || 40);

/**
 * Phase 1 — Ingestion & Policy Pinning.
 * Deterministic systems run before any model: resolve, index, parse, graph.
 */
export async function ingestRepository(state, context) {
  const mode = context.mode;
  const input = state.data.input ?? {};
  const target = { ...(mode.target ?? {}), ...(input.target ?? {}) };
  const constraints = {
    maxFiles: 500,
    maxFileSizeKB: 256,
    allowBinaryFiles: false,
    ...(mode.constraints ?? {}),
    ...(input.constraints ?? {}),
  };

  if (!context.sandboxRoot) {
    throw new Error('COS_SANDBOX_ROOT is not configured; refusing to resolve a repository');
  }

  let repoRoot;
  try {
    repoRoot = resolveRepository(target.path ?? '.', context.sandboxRoot);
  } catch (err) {
    const outside = /escapes jail/.test(err.message);
    throw new PolicyViolation(err.message, {
      code: outside ? 'TARGET_OUTSIDE_JAIL' : 'TARGET_NOT_FOUND',
      matchedPolicy: 'policy_repository_jail',
      details: { target: target.path ?? '.' },
    });
  }

  const index = indexRepository(repoRoot, constraints);

  const parsed = new Map();
  for (const file of index.files) {
    const meta = parseArtifact(file, constraints);
    if (meta) parsed.set(file.path, meta);
  }

  const graph = buildArtifactGraph(index.files, { parsed });

  const inspectableFiles = index.files.map((file) => ({
    path: file.path,
    size: file.size,
    ext: file.ext,
  }));

  return state.transition(
    'ingest_repository',
    {
      repoRoot,
      constraints,
      files: inspectableFiles,
      skipped: index.skipped,
      graph,
    },
    [
      {
        stage: 'repository_indexed',
        root: repoRoot,
        files: inspectableFiles.length,
        artifacts: graph.artifacts.length,
        edges: graph.edges.length,
        skipped: index.skipped,
      },
    ],
  );
}

/**
 * Phase 2 — Static Deterministic Pass.
 * Every pattern is executed through the tool sandbox under capability mediation.
 */
export async function staticDeterministicPass(state, context) {
  const graph = state.data.graph;
  const repoRoot = state.data.repoRoot;
  const rules = context.mode.policies?.static_patterns ?? [];
  const findings = [];
  let budget = STATIC_SCAN_BUDGET;
  let executed = 0;

  for (const rule of rules) {
    if (budget <= 0) break;

    const flag = FLAG_FOR_PATTERN[rule.id];
    const candidates = (graph?.artifacts ?? [])
      .filter((artifact) => {
        if (!flag) return true;
        if (flag === 'secretHints') return (artifact.flags?.secretHints ?? 0) > 0;
        return Boolean(artifact.flags?.[flag]);
      })
      .slice(0, budget);

    for (const artifact of candidates) {
      if (budget <= 0) break;
      budget -= 1;
      executed += 1;

      try {
        const result = await context.toolSandbox.grep(
          artifact.path,
          rule.pattern,
          { ...context, root: repoRoot },
          { maxMatches: 50 },
        );

        for (const match of result.matches ?? []) {
          findings.push({
            type: rule.id,
            file: artifact.path,
            line: match.line,
            text: match.text,
            severity: Number(rule.severity ?? 0.5),
            confidence: 0.9,
            source: 'static',
          });
        }
      } catch (err) {
        context.audit.append({
          traceId: context.traceId,
          stage: 'static_scan_skipped',
          path: artifact.path,
          pattern: rule.id,
          reason: err.code ?? err.message,
        });
      }
    }
  }

  // Deduplicate by type + file + line so overlapping rules stay readable.
  const seen = new Set();
  const deduped = findings.filter((finding) => {
    const key = `${finding.type}:${finding.file}:${finding.line}`;
    if (seen.has(key)) return false;
    seen.add(key);
    return true;
  });

  return state.transition(
    'static_deterministic_pass',
    { staticFindings: deduped, staticScan: { executed, budgetRemaining: budget, rules: rules.length } },
    [{ stage: 'static_pass_complete', executed, findings: deduped.length }],
  );
}

/**
 * Phase 3 — Local Reasoning Loop.
 * Local-only model (Ollama / llama.cpp). A missing model is reported, not fatal.
 */
export async function localReasoning(state, context) {
  const slices = state.data.contextSlices ?? [];

  if (!context.modelSandbox) {
    return state.transition(
      'local_reasoning',
      {
        reasoning: { available: false, reason: 'model_sandbox_unavailable' },
        modelFindings: [],
      },
      [{ stage: 'local_reasoning_skipped', reason: 'model_sandbox_unavailable' }],
    );
  }

  const modelName = context.mode.models?.planner ?? 'local_sandbox';
  const result = await context.modelSandbox.runLocal(
    modelName,
    {
      mode: context.mode.mode,
      task: 'security_audit',
      instructions: [
        'You are a local security reviewer inside a governed cognition runtime.',
        'Only report issues that are visible in the provided repository slices.',
        'Return a JSON array of objects: [{"type": "SQL_INJECTION|EVAL_USAGE|SHELL_EXEC|HARDCODED_SECRET|PATH_TRAVERSAL", "targetFile": "<path>", "line": <number>, "claim": "<one sentence>"}].',
        'Return [] when nothing is found. No prose outside the JSON array.',
      ].join(' '),
      artifactSlices: slices,
    },
    { cloud_models_allowed: false },
  );

  let modelFindings = [];
  if (result.available && result.text) {
    modelFindings = parseModelFindings(result.text, slices);
  }

  return state.transition(
    'local_reasoning',
    {
      reasoning: {
        available: result.available,
        engine: result.engine,
        model: result.model,
        reason: result.reason ?? null,
        latencyMs: result.latencyMs ?? null,
        text: result.text ?? null,
      },
      modelFindings,
    },
    [
      {
        stage: 'local_reasoning_complete',
        available: result.available,
        modelFindings: modelFindings.length,
      },
    ],
  );
}

export function parseModelFindings(text, slices = []) {
  const allowedFiles = new Set(slices.map((slice) => slice.path));
  const match = String(text).match(/\[[\s\S]*\]/);
  if (!match) return [];

  let parsed;
  try {
    parsed = JSON.parse(match[0]);
  } catch {
    return [];
  }
  if (!Array.isArray(parsed)) return [];

  return parsed
    .filter((item) => item && typeof item === 'object' && item.type && item.targetFile)
    .filter((item) => allowedFiles.size === 0 || allowedFiles.has(String(item.targetFile)))
    .slice(0, MAX_MODEL_FINDINGS)
    .map((item) => ({
      type: String(item.type).toUpperCase(),
      file: String(item.targetFile),
      line: Number.isFinite(Number(item.line)) ? Number(item.line) : null,
      text: String(item.claim ?? '').slice(0, 400),
      severity: 0.7,
      confidence: 0.6,
      source: 'local_model',
    }));
}

/**
 * Phase 4 — Dual Verification.
 * Probabilistic claims are checked deterministically; unbacked claims are dropped.
 */
export async function dualVerification(state, context) {
  const candidates = [...(state.data.staticFindings ?? []), ...(state.data.modelFindings ?? [])];
  const contents = new Map(state.data.fileCache ?? []);
  const repoRoot = state.data.repoRoot;

  for (const file of new Set(candidates.map((finding) => finding.file))) {
    if (contents.has(file)) continue;
    try {
      const out = await context.toolSandbox.readFile(
        file,
        { ...context, root: repoRoot },
        { maxBytes: 262144 },
      );
      if (out?.content) contents.set(file, out.content);
    } catch (err) {
      context.audit.append({
        traceId: context.traceId,
        stage: 'verification_read_skipped',
        path: file,
        reason: err.code ?? err.message,
      });
    }
  }

  const verified = verifyFindings(candidates, contents);

  return state.transition(
    'dual_verification',
    {
      fileCache: contents,
      findings: verified,
      verificationSummary: {
        candidates: candidates.length,
        confirmed: verified.filter((f) => f.verification?.verified).length,
        rejected: verified.filter((f) => !f.verification?.verified).length,
      },
    },
    [
      {
        stage: 'dual_verification_complete',
        candidates: candidates.length,
        engines: ['DeterministicASTVerifier', 'DeterministicPatternVerifier'],
      },
    ],
  );
}

/**
 * Phase 5 — Risk Scoring.
 * Weighted scoring, not majority vote, plus the compressed memory entry.
 */
export async function riskScoring(state, context) {
  const weights = context.mode.policies?.risk_weights ?? {};
  const thresholds = context.mode.policies?.risk_thresholds ?? {
    log: 0,
    warn: 0.3,
    throttle: 0.6,
    block: 0.8,
  };

  const confirmed = (state.data.findings ?? []).filter((f) => f.verification?.verified);

  const raw = confirmed.reduce((sum, finding) => {
    const weight = Number(weights[finding.type] ?? 0.5);
    const severity = Number(finding.severity ?? 0.5);
    return sum + weight * severity;
  }, 0);

  const score = confirmed.length === 0 ? 0 : Math.min(1, raw / Math.max(1, confirmed.length));

  let tier = 'log';
  for (const candidate of ['warn', 'throttle', 'block']) {
    if (score >= Number(thresholds[candidate] ?? 1)) tier = candidate;
  }

  const risk = {
    score: Number(score.toFixed(3)),
    tier,
    confirmed: confirmed.length,
    rejected: (state.data.findings ?? []).length - confirmed.length,
    thresholds,
  };

  const memoryEntry = {
    mode: context.mode.mode,
    traceId: context.traceId,
    summary: `${confirmed.length} verified finding(s); risk ${risk.score} (${tier}).`,
    findings: confirmed,
    riskTier: tier,
    riskScore: risk.score,
    importance: Math.min(1, 0.3 + risk.score),
  };

  return state.transition(
    'risk_scoring',
    { risk, memoryEntry },
    [{ stage: 'risk_scored', score: risk.score, tier, confirmed: confirmed.length }],
  );
}

export const PHASES = Object.freeze({
  ingest_repository: ingestRepository,
  static_deterministic_pass: staticDeterministicPass,
  local_reasoning: localReasoning,
  dual_verification: dualVerification,
  risk_scoring: riskScoring,
});

export const PIPELINE = Object.freeze([
  'ingest_repository',
  'static_deterministic_pass',
  'local_preprocess',
  'plan',
  'local_reasoning',
  'dual_verification',
  'risk_scoring',
  'local_critic',
  'synthesize',
  'memory_update',
  'audit_commit',
]);
