import fs from 'node:fs';
import path from 'node:path';
import { createHmac, randomBytes, timingSafeEqual } from 'node:crypto';

import { CognitionState } from '../runtime/state.js';
import { PipelineRegistry } from '../runtime/registry.js';

/**
 * Raised whenever a cognition mode, capability or sandbox policy is violated.
 * The kernel refuses to execute instead of degrading silently.
 */
export class PolicyViolation extends Error {
  constructor(message, { code = 'POLICY_VIOLATION', matchedPolicy = null, details = {} } = {}) {
    super(message);
    this.name = 'PolicyViolation';
    this.code = code;
    this.matchedPolicy = matchedPolicy;
    this.details = details;
  }
}

const REQUIRED_MODE_KEYS = [
  'mode',
  'version',
  'sandbox_policy',
  'memory_policy',
  'execution_policy',
  'verification_policy',
  'pipeline',
];

const EXECUTION_GATES = Object.freeze({
  shell_exec: 'allow_shell',
  network_fetch: 'allow_network',
  file_write: 'allow_file_write',
});

export function validateMode(mode, { file = 'mode.json' } = {}) {
  if (!mode || typeof mode !== 'object') {
    throw new Error(`${file}: mode definition must be an object`);
  }
  for (const key of REQUIRED_MODE_KEYS) {
    if (!(key in mode)) throw new Error(`${file}: missing required key "${key}"`);
  }
  if (!Array.isArray(mode.pipeline) || mode.pipeline.length === 0) {
    throw new Error(`${file}: pipeline must be a non-empty array of phase names`);
  }
  if (mode.pipeline.some((p) => typeof p !== 'string' || p.length === 0)) {
    throw new Error(`${file}: pipeline entries must be non-empty phase names`);
  }
  return mode;
}

/**
 * Loads every `modes/<dir>/mode.json` (+ optional policies.json).
 */
export function discoverModes(modesDir) {
  if (!fs.existsSync(modesDir)) {
    throw new Error(`Modes directory not found: ${modesDir}`);
  }

  const modes = new Map();

  for (const entry of fs.readdirSync(modesDir, { withFileTypes: true })) {
    if (!entry.isDirectory()) continue;

    const dir = path.join(modesDir, entry.name);
    const modePath = path.join(dir, 'mode.json');
    if (!fs.existsSync(modePath)) continue;

    const mode = validateMode(JSON.parse(fs.readFileSync(modePath, 'utf8')), { file: modePath });

    const policiesPath = path.join(dir, 'policies.json');
    const policies = fs.existsSync(policiesPath)
      ? JSON.parse(fs.readFileSync(policiesPath, 'utf8'))
      : {};

    if (modes.has(mode.mode)) {
      throw new Error(`Duplicate cognition mode "${mode.mode}" (${modePath})`);
    }

    modes.set(mode.mode, Object.freeze({ ...mode, dir, policies }));
  }

  if (modes.size === 0) throw new Error(`No cognition modes found in ${modesDir}`);
  return modes;
}

/**
 * Relative-path allowlist check used by capability mediation.
 * "." or "**" allow the whole repository; "src/**" allows a subtree.
 */
export function isPathAllowed(relativePath, allowlist = []) {
  const normalized = path.posix
    .normalize(String(relativePath ?? '').replace(/\\/g, '/'))
    .replace(/^\.\//, '');

  if (normalized.startsWith('..')) return false;
  if (!Array.isArray(allowlist) || allowlist.length === 0) return false;

  return allowlist.some((rule) => {
    const r = String(rule).replace(/\\/g, '/');
    if (r === '.' || r === './' || r === '' || r === '**') return true;
    if (r.endsWith('/**')) {
      const prefix = r.slice(0, -3);
      return normalized === prefix || normalized.startsWith(`${prefix}/`);
    }
    return normalized === r || normalized.startsWith(`${r.replace(/\/$/, '')}/`);
  });
}

/**
 * ISI = cognition governance kernel.
 *
 * Models propose. ISI authorizes. Tools execute. Verification confirms.
 * Memory compresses. Every decision is written to the audit ledger.
 */
export class ISIKernel {
  constructor({
    modesDir,
    audit,
    memory = null,
    modelSandbox = null,
    toolSandbox = null,
    sandboxRoot = null,
    capabilitySecret = null,
  } = {}) {
    if (!modesDir) throw new Error('ISIKernel requires modesDir');
    if (!audit) throw new Error('ISIKernel requires an audit log');

    this.modes = discoverModes(modesDir);
    this.audit = audit;
    this.memory = memory;
    this.modelSandbox = modelSandbox;
    this.toolSandbox = toolSandbox;
    this.sandboxRoot = sandboxRoot;
    this.capabilitySecret =
      capabilitySecret ?? process.env.COS_CAPABILITY_SECRET ?? randomBytes(32).toString('hex');

    this.registry = new PipelineRegistry();

    if (modelSandbox && typeof modelSandbox.attachKernel === 'function') {
      modelSandbox.attachKernel(this);
    }
    if (toolSandbox && typeof toolSandbox.attachKernel === 'function') {
      toolSandbox.attachKernel(this);
    }

    for (const mode of this.modes.values()) {
      this.registry.registerMode(mode.mode, mode.pipeline);
    }
  }

  listModes() {
    return [...this.modes.values()].map((m) => ({
      mode: m.mode,
      version: m.version,
      description: m.description ?? '',
      phases: [...m.pipeline],
      cloud_models_allowed: Boolean(m.sandbox_policy?.cloud_models_allowed),
      tool_sandbox_required: Boolean(m.sandbox_policy?.tool_sandbox_required),
    }));
  }

  getMode(modeName) {
    const mode = this.modes.get(modeName);
    if (!mode) {
      throw new PolicyViolation(`Unknown cognition mode: ${modeName}`, {
        code: 'MODE_NOT_FOUND',
      });
    }
    return mode;
  }

  registerPhases(phases, options = {}) {
    this.registry.registerPhases(phases, options);
    return this;
  }

  /** Refuse to run a mode whose declared sandbox is missing. */
  enforceModePolicy(mode) {
    if (mode.sandbox_policy?.tool_sandbox_required && !this.toolSandbox) {
      throw new PolicyViolation(
        `Tool sandbox required by ${mode.mode} but not available`,
        { code: 'SANDBOX_UNAVAILABLE', matchedPolicy: 'policy_require_tool_sandbox' },
      );
    }
    if (mode.sandbox_policy?.model_sandbox_required && !this.modelSandbox) {
      throw new PolicyViolation(
        `Model sandbox required by ${mode.mode} but not available`,
        { code: 'SANDBOX_UNAVAILABLE', matchedPolicy: 'policy_require_model_sandbox' },
      );
    }
    if (mode.memory_policy?.store_raw_input === false && !this.memory) {
      throw new PolicyViolation(
        `Mode ${mode.mode} forbids raw input storage but no memory adapter is attached`,
        { code: 'MEMORY_UNAVAILABLE', matchedPolicy: 'policy_require_memory' },
      );
    }
    return true;
  }

  assertCloudAllowed(mode) {
    if (!mode.sandbox_policy?.cloud_models_allowed) {
      throw new PolicyViolation(`Cloud models are not allowed in ${mode.mode}`, {
        code: 'CLOUD_NOT_ALLOWED',
        matchedPolicy: 'policy_deny_cloud_models',
      });
    }
    return true;
  }

  /**
   * Centralized capability authorization. Nothing in the runtime executes a
   * tool without passing through here first.
   */
  authorizeCapability(request, context = {}) {
    const mode = context.mode ?? this.getMode(context.modeName ?? '');
    const capability = request?.tool;
    const params = request?.params ?? {};
    const base = {
      traceId: context.traceId ?? null,
      stage: 'capability_decision',
      capability: capability ?? null,
      signer: 'isi_kernel_core',
      params: this.summarizeParams(params),
    };

    if (!capability) {
      return this.deny(base, 'CAPABILITY_MISSING', 'policy_deny_missing_capability');
    }

    const manifest = mode.policies?.capabilities?.[capability];
    if (!manifest || manifest.allowed !== true) {
      return this.deny(base, 'CAPABILITY_NOT_ALLOWED', 'policy_deny_unknown_capability');
    }

    const gateKey = EXECUTION_GATES[capability];
    if (gateKey && !mode.execution_policy?.[gateKey]) {
      return this.deny(base, 'EXECUTION_FORBIDDEN', `policy_deny_${gateKey}`);
    }

    const allowlist = manifest.path_allowlist ?? mode.policies?.path_allowlist ?? [];
    if (params.targetPath && !isPathAllowed(params.targetPath, allowlist)) {
      return this.deny(base, 'PATH_NOT_ALLOWED', 'policy_deny_path_allowlist');
    }

    if (capability === 'constrained_grep') {
      const pattern = String(params.pattern ?? '');
      const maxPattern = Number(manifest.max_pattern_length ?? 200);
      if (!pattern || pattern.length > maxPattern) {
        return this.deny(base, 'PATTERN_REJECTED', 'policy_deny_pattern_length');
      }
    }

    if (capability === 'read_file' && request.params?.maxBytes != null) {
      const maxBytes = Number(manifest.max_bytes ?? 262144);
      if (Number(request.params.maxBytes) > maxBytes) {
        return this.deny(base, 'READ_TOO_LARGE', 'policy_deny_read_bytes');
      }
    }

    const token = this.signCapability(request, context);
    const record = this.audit.append({
      ...base,
      status: 'APPROVED',
      matchedPolicy: `policy_allow_${capability}`,
      executionPolicy: mode.execution_policy,
    });

    return {
      allowed: true,
      token,
      matchedPolicy: record.matchedPolicy,
      audit: record,
    };
  }

  deny(base, code, matchedPolicy) {
    const record = this.audit.append({
      ...base,
      status: 'DENIED',
      code,
      matchedPolicy,
    });
    return { allowed: false, code, reason: code, matchedPolicy, audit: record };
  }

  summarizeParams(params = {}) {
    const out = {};
    for (const [key, value] of Object.entries(params ?? {})) {
      out[key] = typeof value === 'string' ? value.slice(0, 240) : value;
    }
    return Object.freeze(out);
  }

  capabilityPayload(request, context = {}) {
    return JSON.stringify({
      tool: request?.tool ?? null,
      params: request?.params ?? null,
      traceId: context.traceId ?? null,
    });
  }

  signCapability(request, context = {}) {
    return createHmac('sha256', this.capabilitySecret)
      .update(this.capabilityPayload(request, context))
      .digest('hex');
  }

  verifyCapability(token, request, context = {}) {
    if (typeof token !== 'string' || token.length !== 64) return false;
    const expected = this.signCapability(request, context);
    const provided = Buffer.from(token, 'hex');
    const wanted = Buffer.from(expected, 'hex');
    return provided.length === wanted.length && timingSafeEqual(provided, wanted);
  }

  async run(modeName, input = {}) {
    const mode = this.getMode(modeName);
    this.enforceModePolicy(mode);

    const state = CognitionState.create({
      mode: mode.mode,
      modeVersion: mode.version,
      input,
      sandboxRoot: this.sandboxRoot,
      startedAt: new Date().toISOString(),
    });

    const context = {
      kernel: this,
      mode,
      modeName: mode.mode,
      traceId: state.traceId,
      modelSandbox: this.modelSandbox,
      toolSandbox: this.toolSandbox,
      memory: this.memory,
      audit: this.audit,
      sandboxRoot: this.sandboxRoot,
      capabilities: mode.policies?.capabilities ?? {},
    };

    this.audit.append({
      traceId: state.traceId,
      stage: 'cognition_start',
      mode: mode.mode,
      modeVersion: mode.version,
      target: input?.target ?? mode.target ?? null,
      constraints: input?.constraints ?? mode.constraints ?? null,
    });

    const finalState = await this.registry.executeMode(mode.mode, state, context);

    this.audit.append({
      traceId: finalState.traceId,
      stage: 'cognition_complete',
      mode: mode.mode,
      phases: [...mode.pipeline],
      sealed: Boolean(finalState.data.sealed),
      summary: typeof finalState.data.summary === 'string' ? finalState.data.summary.slice(0, 500) : null,
    });

    return {
      mode: mode.mode,
      traceId: finalState.traceId,
      state: finalState.data,
      logs: finalState.logs,
    };
  }
}
