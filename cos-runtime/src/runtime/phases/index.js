import {
  compressArtifact,
  rankArtifacts,
  selectSlices,
} from '../ingestion/filters.js';

/**
 * Shared cognition phases.
 *
 * These are the generic stages referenced by the mode JSON pipelines. They are
 * registered globally and may be overridden per mode.
 */

const PREFETCH_LIMIT = Number(process.env.COS_PREFETCH_MAX || 12);
const SLICE_MAX_CHARS = Number(process.env.COS_SLICE_MAX_CHARS || 4000);

export async function prefetchArtifactContents(state, context, limit = PREFETCH_LIMIT) {
  const graph = state.data.graph;
  const cache = new Map();
  if (!graph || !context.toolSandbox || !state.data.repoRoot) return cache;

  const ranked = rankArtifacts(graph.artifacts ?? []).slice(0, limit);

  for (const { artifact } of ranked) {
    try {
      const out = await context.toolSandbox.readFile(
        artifact.path,
        { ...context, root: state.data.repoRoot },
        { maxBytes: 32768 },
      );
      if (out?.content) cache.set(artifact.path, out.content);
    } catch (err) {
      context.audit.append({
        traceId: context.traceId,
        stage: 'artifact_read_skipped',
        path: artifact.path,
        reason: err.code ?? err.message,
      });
    }
  }

  return cache;
}

export async function localPreprocess(state, context) {
  const graph = state.data.graph;

  if (!graph) {
    return state.transition(
      'local_preprocess',
      {
        contextSlices: [],
        sliceStats: { slices: 0, estimatedTokens: 0, reason: 'no_artifact_graph' },
      },
      [{ stage: 'local_preprocess_skipped', reason: 'no_artifact_graph' }],
    );
  }

  const contents = state.data.fileCache ?? (await prefetchArtifactContents(state, context));
  const selection = selectSlices(graph, {
    maxArtifacts: PREFETCH_LIMIT,
    maxCharsPerArtifact: SLICE_MAX_CHARS,
    loadContent: (artifact) => contents.get(artifact.path) ?? null,
  });

  return state.transition(
    'local_preprocess',
    {
      fileCache: contents,
      contextSlices: selection.slices,
      sliceStats: {
        slices: selection.slices.length,
        totalChars: selection.totalChars,
        estimatedTokens: selection.estimatedTokens,
        redacted: true,
      },
    },
    [
      {
        stage: 'local_preprocess_complete',
        slices: selection.slices.length,
        estimatedTokens: selection.estimatedTokens,
      },
    ],
  );
}

export async function planPhase(state, context) {
  const mode = context.mode;
  const constraints = state.data.constraints ?? mode.constraints ?? {};
  const improvementThreshold = Number(
    mode.verification_policy?.improvement_threshold ?? constraints.improvementThreshold ?? 0.03,
  );

  const plan = {
    mode: mode.mode,
    phases: [...mode.pipeline],
    objective: mode.description ?? mode.mode,
    target: state.data.repoRoot ?? state.data.input?.target ?? mode.target ?? null,
    constraints,
    stops: {
      max_refinement_loops: Number(
        mode.verification_policy?.max_refinement_loops ?? constraints.maxRefinementLoops ?? 3,
      ),
      improvement_threshold: improvementThreshold,
      entropy_checks: true,
      similarity_detection: true,
    },
    budgets: {
      artifacts_considered: state.data.graph?.artifacts?.length ?? 0,
      slices_prepared: state.data.contextSlices?.length ?? 0,
    },
  };

  return state.transition('plan', { plan }, [{ stage: 'plan_ready', phases: plan.phases.length }]);
}

export async function reasonCloudIfAllowed(state, context) {
  const allowed = Boolean(context.mode.sandbox_policy?.cloud_models_allowed);

  if (!allowed) {
    return state.transition(
      'reason_cloud_if_allowed',
      {
        cloudReasoning: {
          skipped: true,
          reason: 'cloud_models_not_allowed',
          enforcedBy: 'policy_deny_cloud_models',
        },
      },
      [{ stage: 'cloud_reasoning_skipped', reason: 'cloud_models_not_allowed' }],
    );
  }

  if (!context.modelSandbox) {
    return state.transition(
      'reason_cloud_if_allowed',
      { cloudReasoning: { skipped: true, reason: 'model_sandbox_unavailable' } },
      [{ stage: 'cloud_reasoning_skipped', reason: 'model_sandbox_unavailable' }],
    );
  }

  const result = await context.modelSandbox.runCloud(
    'openai',
    'gpt-4o-mini',
    { mode: context.mode.mode, artifactSlices: state.data.contextSlices ?? [] },
    { cloud_models_allowed: true },
    context.mode,
  );

  return state.transition(
    'reason_cloud_if_allowed',
    { cloudReasoning: result },
    [
      {
        stage: result.available ? 'cloud_reasoning_complete' : 'cloud_reasoning_unavailable',
        reason: result.reason ?? null,
        latencyMs: result.latencyMs ?? null,
      },
    ],
  );
}

export async function toolPhaseIfAllowed(state, context) {
  const requests = state.data.toolRequests;
  if (!Array.isArray(requests) || requests.length === 0) {
    return state.transition(
      'tool_phase_if_allowed',
      { toolResults: [] },
      [{ stage: 'tool_phase_skipped', reason: 'no_tool_requests' }],
    );
  }

  if (!context.mode.execution_policy?.allow_network && !context.toolSandbox) {
    return state.transition(
      'tool_phase_if_allowed',
      { toolResults: [] },
      [{ stage: 'tool_phase_skipped', reason: 'tool_sandbox_unavailable' }],
    );
  }

  const results = [];
  for (const request of requests) {
    try {
      const out = await context.toolSandbox.executeTool(request, {
        ...context,
        root: state.data.repoRoot ?? context.sandboxRoot,
      });
      results.push({ request, result: out.result, durationMs: out.durationMs });
    } catch (err) {
      results.push({ request, error: err.code ?? err.message });
    }
  }

  return state.transition('tool_phase_if_allowed', { toolResults: results }, [
    { stage: 'tool_phase_complete', executed: results.length },
  ]);
}

export async function localCritic(state, context) {
  const findings = Array.isArray(state.data.findings) ? state.data.findings : [];
  const kept = [];
  const rejected = [];

  for (const finding of findings) {
    if (finding.verification?.verified === true && finding.evidence) kept.push(finding);
    else rejected.push(finding);
  }

  const required = Boolean(context.mode.verification_policy?.local_critic_required);

  return state.transition(
    'local_critic',
    { findings: kept, critic: { kept: kept.length, rejected: rejected.length, required } },
    [{ stage: 'local_critic_complete', kept: kept.length, rejected: rejected.length }],
  );
}

export async function synthesizePhase(state, context) {
  if (typeof state.data.summary === 'string' && state.data.summary.length > 0) {
    return state.transition('synthesize', {}, [{ stage: 'synthesis_already_present' }]);
  }

  const findings = Array.isArray(state.data.findings) ? state.data.findings : [];
  const reasoningText = state.data.reasoning?.text ?? null;

  const lines = [
    `COS ${context.mode.mode} completed.`,
    `Artifacts analyzed: ${state.data.graph?.artifacts?.length ?? 0}.`,
    `Verified findings: ${findings.length}.`,
  ];

  if (findings.length > 0) {
    for (const finding of findings.slice(0, 20)) {
      lines.push(`- ${finding.type} at ${finding.file}:${finding.line ?? '?'} (${finding.verification?.confidence ?? 'UNVERIFIED'})`);
    }
  }

  if (reasoningText) {
    lines.push('', 'Model advisory:', String(reasoningText).slice(0, 1200));
  } else if (state.data.reasoning?.reason) {
    lines.push('', `Model advisory unavailable: ${state.data.reasoning.reason}.`);
  }

  return state.transition('synthesize', { summary: lines.join('\n') }, [
    { stage: 'synthesis_complete', characters: lines.join('\n').length },
  ]);
}

export async function memoryUpdate(state, context) {
  if (!context.memory) {
    return state.transition(
      'memory_update',
      { memoryWrite: { skipped: true, reason: 'memory_unavailable' } },
      [{ stage: 'memory_write_skipped' }],
    );
  }

  const entry = state.data.memoryEntry ?? {
    mode: context.mode.mode,
    traceId: context.traceId,
    summary: state.data.summary ?? '',
    findings: state.data.findings ?? [],
    riskTier: state.data.risk?.tier ?? null,
    riskScore: state.data.risk?.score ?? null,
  };

  const record = await context.memory.write(
    { ...entry, mode: context.mode.mode, traceId: context.traceId },
    context.mode.memory_policy ?? {},
  );

  return state.transition('memory_update', { memoryWrite: record }, [
    { stage: 'memory_write_complete', compression: record.compression },
  ]);
}

export async function auditCommit(state, context) {
  const record = context.audit.append({
    traceId: context.traceId,
    stage: 'cognition_sealed',
    mode: context.mode.mode,
    phases: [...context.mode.pipeline],
    findings: Array.isArray(state.data.findings) ? state.data.findings.length : 0,
    risk: state.data.risk ?? null,
    summary: typeof state.data.summary === 'string' ? state.data.summary.slice(0, 500) : null,
    lineage: state.logs.map((log) => log.phase),
  });

  return state.transition(
    'audit_commit',
    { sealed: true, sealedAt: new Date().toISOString(), auditRecord: record },
    [{ stage: 'audit_commit_complete' }],
  );
}

export const PHASES = Object.freeze({
  local_preprocess: localPreprocess,
  plan: planPhase,
  reason_cloud_if_allowed: reasonCloudIfAllowed,
  tool_phase_if_allowed: toolPhaseIfAllowed,
  local_critic: localCritic,
  synthesize: synthesizePhase,
  memory_update: memoryUpdate,
  audit_commit: auditCommit,
});

export { compressArtifact };
