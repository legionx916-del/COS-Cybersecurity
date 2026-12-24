import { PolicyViolation } from '../../kernel/isi.js';

/**
 * Model Sandbox: the only path through which text reaches a model.
 *
 * Models cannot execute. They see curated, redacted context prepared by the
 * cognition phases, and they can never reach the tool sandbox directly.
 */
export class ModelSandbox {
  constructor({
    localUrl = process.env.COS_LOCAL_MODEL_URL || 'http://localhost:8081/completion',
    cloudProxyUrl = process.env.COS_CLOUD_PROXY_URL || '',
    timeoutMs = Number(process.env.COS_MODEL_TIMEOUT_MS || 30000),
    maxTokens = Number(process.env.COS_LOCAL_MAX_TOKENS || 300),
  } = {}) {
    this.localUrl = localUrl;
    this.cloudProxyUrl = cloudProxyUrl;
    this.timeoutMs = timeoutMs;
    this.maxTokens = maxTokens;
    this.kernel = null;
  }

  attachKernel(kernel) {
    this.kernel = kernel;
    return this;
  }

  isLocalConfigured() {
    return Boolean(this.localUrl);
  }

  isCloudConfigured() {
    return Boolean(this.cloudProxyUrl);
  }

  toPrompt(input) {
    if (typeof input === 'string') return input;
    if (!input || typeof input !== 'object') return String(input ?? '');
    const parts = [];
    if (input.mode) parts.push(`Cognition mode: ${input.mode}`);
    if (Array.isArray(input.artifactSlices)) {
      parts.push('Repository slices:');
      for (const slice of input.artifactSlices) {
        parts.push(`--- ${slice.path} ---`);
        parts.push(slice.content);
      }
    }
    const { artifactSlices, ...rest } = input;
    parts.push(JSON.stringify(rest, null, 2));
    return parts.join('\n');
  }

  async postJson(url, payload) {
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), this.timeoutMs);
    const startedAt = Date.now();

    try {
      const res = await fetch(url, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload),
        signal: controller.signal,
      });

      if (!res.ok) {
        return {
          available: false,
          reason: `model endpoint returned ${res.status}`,
          latencyMs: Date.now() - startedAt,
        };
      }

      const data = await res.json();
      return {
        available: true,
        data,
        text: extractText(data),
        latencyMs: Date.now() - startedAt,
      };
    } catch (err) {
      const cause = err.cause?.code ? ` (${err.cause.code})` : '';
      return {
        available: false,
        reason:
          err.name === 'AbortError'
            ? `model call timed out after ${this.timeoutMs}ms`
            : `${err.message}${cause}`,
        latencyMs: Date.now() - startedAt,
      };
    } finally {
      clearTimeout(timer);
    }
  }

  /**
   * Local/private inference. A missing local model is reported, not thrown:
   * deterministic phases must still be able to finish an audit.
   */
  async runLocal(modelName, input, policy = {}) {
    const result = await this.postJson(this.localUrl, {
      model: modelName,
      prompt: this.toPrompt(input),
      n_predict: this.maxTokens,
      input,
      policy,
    });

    if (!result.available) {
      return {
        available: false,
        engine: 'local',
        model: modelName,
        reason: result.reason,
        latencyMs: result.latencyMs,
      };
    }

    return {
      available: true,
      engine: 'local',
      model: modelName,
      text: result.text,
      latencyMs: result.latencyMs,
    };
  }

  /**
   * Cloud inference is gated by the cognition mode's sandbox policy. Calling it
   * from a local-only mode throws instead of silently leaking data.
   */
  async runCloud(provider, model, input, policy = {}, mode = null) {
    if (mode) this.kernel?.assertCloudAllowed(mode);
    else if (!policy.cloud_models_allowed) {
      throw new PolicyViolation('Cloud models are not allowed by this cognition mode', {
        code: 'CLOUD_NOT_ALLOWED',
        matchedPolicy: 'policy_deny_cloud_models',
      });
    }

    if (!this.cloudProxyUrl) {
      return {
        available: false,
        engine: 'cloud',
        provider,
        model,
        reason: 'no cloud proxy configured (set COS_CLOUD_PROXY_URL)',
      };
    }

    const result = await this.postJson(this.cloudProxyUrl, {
      provider,
      model,
      messages: [{ role: 'user', content: this.toPrompt(input) }],
    });

    return result.available
      ? {
          available: true,
          engine: 'cloud',
          provider,
          model,
          text: result.text,
          latencyMs: result.latencyMs,
        }
      : {
          available: false,
          engine: 'cloud',
          provider,
          model,
          reason: result.reason,
          latencyMs: result.latencyMs,
        };
  }
}

function extractText(data) {
  if (!data || typeof data !== 'object') return typeof data === 'string' ? data : null;
  if (typeof data.content === 'string') return data.content;
  if (typeof data.response === 'string') return data.response;
  if (typeof data.text === 'string') return data.text;
  if (typeof data.reply === 'string') return data.reply;
  const choice = data.choices?.[0];
  if (choice?.message?.content) return choice.message.content;
  if (choice?.text) return choice.text;
  return null;
}
