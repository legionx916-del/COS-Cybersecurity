import fs from 'node:fs';
import path from 'node:path';
import { spawn } from 'node:child_process';

import { PolicyViolation } from '../../kernel/isi.js';

/**
 * Capability -> worker script map. The tool name never becomes a path, so a
 * malformed capability cannot reach an arbitrary file on disk.
 */
const WORKERS = Object.freeze({
  constrained_grep: 'grep_worker.js',
  read_file: 'read_worker.js',
});

const MAX_OUTPUT_BYTES = 1024 * 1024;

/**
 * Tool Sandbox: the only path through which real-world effects happen.
 *
 * Tools cannot reason. They receive structured parameters only, run inside a
 * short-lived child process with a stripped environment, a hard timeout, an
 * output ceiling and a filesystem jail.
 */
export class ToolSandbox {
  constructor({
    allowedRoot,
    workersDir = path.join(import.meta.dirname, 'workers'),
    timeoutMs = Number(process.env.COS_TOOL_TIMEOUT_MS || 5000),
  } = {}) {
    if (!allowedRoot) throw new Error('ToolSandbox requires allowedRoot');
    this.allowedRoot = path.resolve(allowedRoot);
    this.workersDir = workersDir;
    this.timeoutMs = timeoutMs;
    this.kernel = null;
  }

  attachKernel(kernel) {
    this.kernel = kernel;
    return this;
  }

  /** Absolute jail anchor; created on demand so a fresh checkout still works. */
  anchor() {
    fs.mkdirSync(this.allowedRoot, { recursive: true });
    return this.allowedRoot;
  }

  /**
   * Resolves `relativePath` under `root` and refuses anything that escapes the
   * jail. Both the requested root and the final target are checked.
   */
  resolveSafePath(relativePath, root = this.anchor()) {
    const jail = this.anchor();
    const anchor = path.resolve(jail, path.relative(jail, path.resolve(root)));
    const target = path.resolve(anchor, String(relativePath ?? '.'));

    const inside = (candidate) =>
      candidate === jail || candidate.startsWith(`${jail}${path.sep}`);

    if (!inside(anchor) || !inside(target)) {
      throw new PolicyViolation(
        `Path traversal attempt blocked: ${relativePath}`,
        { code: 'PATH_TRAVERSAL', matchedPolicy: 'policy_deny_jail_escape' },
      );
    }

    return target;
  }

  async executeTool(capabilityRequest, context = {}) {
    if (!this.kernel) {
      throw new PolicyViolation('ISI kernel not attached to tool sandbox', {
        code: 'KERNEL_MISSING',
      });
    }

    const tool = capabilityRequest?.tool;

    const decision = this.kernel.authorizeCapability(capabilityRequest, context);
    if (!decision.allowed) {
      throw new PolicyViolation(
        `Capability ${tool ?? 'unknown'} denied: ${decision.code}`,
        {
          code: decision.code ?? 'CAPABILITY_DENIED',
          matchedPolicy: decision.matchedPolicy,
          details: { params: capabilityRequest?.params ?? {} },
        },
      );
    }

    const workerFile = WORKERS[tool];
    if (!workerFile) {
      throw new PolicyViolation(`No sandboxed worker for capability ${tool}`, {
        code: 'NO_WORKER',
      });
    }

    const root = this.resolveSafePath(context.root ?? '.', this.anchor());
    const targetPath = this.resolveSafePath(capabilityRequest?.params?.targetPath, root);

    if (!fs.existsSync(targetPath)) {
      throw new PolicyViolation(`Target does not exist inside jail: ${capabilityRequest.params.targetPath}`, {
        code: 'TARGET_MISSING',
      });
    }

    const args = JSON.stringify({
      ...(capabilityRequest.params ?? {}),
      targetPath,
      jailRoot: this.anchor(),
    });

    const startedAt = Date.now();

    return new Promise((resolve, reject) => {
      let settled = false;
      let stdout = '';
      let stderr = '';

      const child = spawn(process.execPath, [path.join(this.workersDir, workerFile), args], {
        cwd: root,
        timeout: this.timeoutMs,
        env: { NODE_ENV: 'production' },
        stdio: ['ignore', 'pipe', 'pipe'],
        windowsHide: true,
      });

      const settle = (fn, value) => {
        if (settled) return;
        settled = true;
        fn(value);
      };

      const fail = (err) => {
        if (settled) return;
        settled = true;
        if (!child.killed) child.kill('SIGKILL');
        reject(err);
      };

      child.stdout.on('data', (chunk) => {
        stdout += chunk;
        if (Buffer.byteLength(stdout) > MAX_OUTPUT_BYTES) {
          fail(
            new PolicyViolation('Tool worker exceeded output ceiling', {
              code: 'OUTPUT_LIMIT',
              matchedPolicy: 'policy_limit_worker_output',
            }),
          );
        }
      });

      child.stderr.on('data', (chunk) => {
        stderr += chunk;
        if (Buffer.byteLength(stderr) > MAX_OUTPUT_BYTES) {
          fail(
            new PolicyViolation('Tool worker exceeded error ceiling', {
              code: 'OUTPUT_LIMIT',
              matchedPolicy: 'policy_limit_worker_output',
            }),
          );
        }
      });

      child.on('error', (err) => fail(err));

      child.on('close', (code, signal) => {
        if (settled) return;

        const durationMs = Date.now() - startedAt;

        if (code !== 0) {
          if (signal === 'SIGTERM' || signal === 'SIGKILL') {
            return fail(
              new PolicyViolation(`Tool worker timed out after ${this.timeoutMs}ms`, {
                code: 'TOOL_TIMEOUT',
                matchedPolicy: 'policy_limit_worker_timeout',
              }),
            );
          }
          return fail(
            new PolicyViolation(
              `Worker exited with code ${code}. Error: ${stderr.trim()}`,
              { code: 'WORKER_FAILED', details: { worker: workerFile } },
            ),
          );
        }

        let structured;
        try {
          structured = JSON.parse(stdout.trim() || '{}');
        } catch {
          return fail(
            new PolicyViolation('Worker returned corrupted non-JSON payload', {
              code: 'WORKER_PAYLOAD',
            }),
          );
        }

        this.kernel.audit.append({
          traceId: context.traceId ?? null,
          stage: 'tool_execution',
          capability: tool,
          actor: 'llm_agent_core',
          action: {
            proposedBy: 'model_inference_block',
            capabilityRequested: tool,
            parameters: this.kernel.summarizeParams(capabilityRequest?.params ?? {}),
          },
          authorization: {
            status: 'APPROVED',
            signer: 'isi_kernel_core',
            matchedPolicy: decision.matchedPolicy,
          },
          execution: {
            engine: 'ChildProcessWorker',
            worker: workerFile,
            durationMs,
            exitCode: code,
            rawPayloadSize: Buffer.byteLength(stdout),
          },
        });

        settle(resolve, {
          result: structured,
          engine: 'ChildProcessWorker',
          capability: tool,
          durationMs,
          exitCode: code,
          rawPayloadSize: Buffer.byteLength(stdout),
        });
      });
    });
  }

  /** Convenience wrapper used by cognition phases. */
  async grep(targetPath, pattern, context = {}, { maxMatches = 200 } = {}) {
    const out = await this.executeTool(
      { tool: 'constrained_grep', params: { targetPath, pattern, maxMatches } },
      context,
    );
    return out.result;
  }

  async readFile(targetPath, context = {}, { maxBytes = 131072 } = {}) {
    const out = await this.executeTool(
      { tool: 'read_file', params: { targetPath, maxBytes } },
      context,
    );
    return out.result;
  }
}
