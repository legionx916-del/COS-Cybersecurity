import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import express from 'express';

import { AuditLog } from './kernel/audit.js';
import { ISIKernel, PolicyViolation } from './kernel/isi.js';
import { MemoryAdapter } from './adapters/memory.js';
import { ModelSandbox } from './runtime/sandbox/model.js';
import { ToolSandbox } from './runtime/sandbox/tool.js';
import { PHASES as COMMON_PHASES } from './runtime/phases/index.js';
import { PHASES as SECURITY_AUDIT_PHASES } from './modes/security_audit/phases.js';
import { PHASES as RESEARCH_PHASES } from './modes/research_open/phases.js';
import { PHASES as CREATIVE_PHASES } from './modes/creative_synthesis/phases.js';

const here = path.dirname(fileURLToPath(import.meta.url));
const defaultRepoRoot = path.resolve(here, '..', '..');

export function createRuntime({ repoRoot = process.env.COS_RUNTIME_ROOT || defaultRepoRoot } = {}) {
  const ledgerDir = process.env.COS_LEDGER_DIR || path.join(repoRoot, 'ledger');
  const sandboxRoot = process.env.COS_SANDBOX_ROOT || path.join(repoRoot, 'sandbox');
  const toolJail = path.join(sandboxRoot, 'project');

  fs.mkdirSync(ledgerDir, { recursive: true });
  fs.mkdirSync(toolJail, { recursive: true });

  const audit = new AuditLog({ filePath: path.join(ledgerDir, 'cognition-audit.jsonl') });
  const memory = new MemoryAdapter({
    filePath: path.join(ledgerDir, 'cognition-memory.jsonl'),
    maxEntries: 500,
  });
  const modelSandbox = new ModelSandbox();
  const toolSandbox = new ToolSandbox({ allowedRoot: sandboxRoot });

  const kernel = new ISIKernel({
    modesDir: path.join(here, 'modes'),
    audit,
    memory,
    modelSandbox,
    toolSandbox,
    sandboxRoot,
  });

  kernel.registerPhases(COMMON_PHASES);
  kernel.registerPhases(SECURITY_AUDIT_PHASES, { mode: 'securityauditlocal_v1' });
  kernel.registerPhases(RESEARCH_PHASES, { mode: 'researchopenv1' });
  kernel.registerPhases(CREATIVE_PHASES, { mode: 'creativesynthesisv1' });

  const app = express();
  app.disable('x-powered-by');
  app.use(express.json({ limit: '256kb' }));

  app.get('/health', (_req, res) => {
    res.json({
      status: 'ONLINE',
      service: 'cos-cognition-runtime',
      version: '0.1.0',
      modes: kernel.listModes().length,
      sandboxes: {
        model: { local: modelSandbox.isLocalConfigured(), cloud: modelSandbox.isCloudConfigured() },
        tool: { jail: toolJail, timeoutMs: toolSandbox.timeoutMs },
      },
      memory_entries: memory.size(),
    });
  });

  app.get('/modes', (_req, res) => {
    res.json({ modes: kernel.listModes() });
  });

  app.post('/api/cos', async (req, res, next) => {
    const body = req.body ?? {};
    const mode = body.mode;

    if (!mode || typeof mode !== 'string') {
      return res.status(400).json({
        error: 'mode is required',
        available: kernel.listModes().map((m) => m.mode),
      });
    }

    const input =
      body.input ??
      (body.target || body.constraints || body.question || body.prompt
        ? {
            target: body.target,
            constraints: body.constraints,
            question: body.question,
            prompt: body.prompt,
          }
        : {});

    try {
      const result = await kernel.run(mode, input);
      return res.json(toPublicView(result));
    } catch (err) {
      return next(err);
    }
  });

  app.get('/api/cos/audit', (req, res) => {
    const traceId = typeof req.query.traceId === 'string' ? req.query.traceId : null;
    const records = traceId ? audit.forTrace(traceId) : audit.recent(Number(req.query.limit ?? 25));
    res.json({ records });
  });

  app.use((err, _req, res, _next) => {
    if (err instanceof PolicyViolation) {
      const status =
        err.code === 'MODE_NOT_FOUND'
          ? 404
          : ['TARGET_NOT_FOUND', 'TARGET_OUTSIDE_JAIL'].includes(err.code)
            ? 400
            : 403;
      return res.status(status).json({
        error: err.message,
        code: err.code,
        matchedPolicy: err.matchedPolicy,
      });
    }
    if (err?.type === 'entity.too.large') {
      return res.status(413).json({ error: 'request body exceeds 256KB limit' });
    }
    if (err instanceof SyntaxError) {
      return res.status(400).json({ error: 'invalid json body' });
    }
    console.error('[COS] unhandled cognition error:', err);
    return res.status(500).json({ error: 'internal cognition error', detail: err.message });
  });

  return { app, kernel, audit, memory, modelSandbox, toolSandbox, repoRoot, sandboxRoot, toolJail };
}

function toPublicView(result) {
  const state = result.state ?? {};

  return {
    mode: result.mode,
    traceId: result.traceId,
    summary: state.summary ?? null,
    sealed: Boolean(state.sealed),
    plan: state.plan ?? null,
    risk: state.risk ?? null,
    findings: Array.isArray(state.findings) ? state.findings : [],
    verification: state.verificationSummary ?? null,
    critic: state.critic ?? null,
    staticScan: state.staticScan ?? null,
    graph: state.graph
      ? { stats: state.graph.stats, artifacts: state.graph.artifacts.slice(0, 100) }
      : null,
    files: Array.isArray(state.files) ? state.files.slice(0, 100) : null,
    skipped: state.skipped ?? null,
    sliceStats: state.sliceStats ?? null,
    reasoning: state.reasoning
      ? {
          available: state.reasoning.available ?? null,
          engine: state.reasoning.engine ?? null,
          model: state.reasoning.model ?? null,
          reason: state.reasoning.reason ?? null,
          latencyMs: state.reasoning.latencyMs ?? null,
          text: state.reasoning.text ? String(state.reasoning.text).slice(0, 2000) : null,
        }
      : null,
    cloudReasoning: state.cloudReasoning
      ? {
          skipped: Boolean(state.cloudReasoning.skipped),
          available: state.cloudReasoning.available ?? null,
          reason: state.cloudReasoning.reason ?? null,
          engine: state.cloudReasoning.engine ?? null,
        }
      : null,
    researchBrief: state.researchBrief ?? null,
    creativeBrief: state.creativeBrief ?? null,
    memory:
      state.memoryWrite && typeof state.memoryWrite === 'object'
        ? {
            compression: state.memoryWrite.compression ?? null,
            importance: state.memoryWrite.importance ?? null,
            skipped: Boolean(state.memoryWrite.skipped),
            reason: state.memoryWrite.reason ?? null,
          }
        : null,
    audit: state.auditRecord
      ? { stage: state.auditRecord.stage, lineage: state.auditRecord.lineage ?? [] }
      : null,
    logs: result.logs ?? [],
  };
}

const isMain =
  Boolean(process.argv[1]) && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url);

if (isMain) {
  const port = Number(process.env.COS_RUNTIME_PORT || 4010);
  const { app } = createRuntime();
  app.listen(port, '0.0.0.0', () => {
    console.log(`COS cognition runtime listening on :${port}`);
  });
}
