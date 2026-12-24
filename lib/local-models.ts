import { createHash } from 'node:crypto';

/**
 * Local AI runtime discovery.
 *
 * ISI is local-first: it looks for inference engines already running on this device before it looks
 * for a cloud provider, and it needs no key for any of them. Termux, a laptop and a desktop all work
 * the same way — everything is probed on loopback with a short timeout so an offline device answers
 * in well under a second.
 */

export type RuntimeKind = 'llm' | 'image' | 'interface';

export interface LocalTarget {
  id: string;
  name: string;
  kind: RuntimeKind;
  port: number;
  probe: string;
  chat?: string;
  modelsFrom?: 'ollama' | 'openai';
  note: string;
}

export interface LocalRuntime {
  id: string;
  name: string;
  kind: RuntimeKind;
  endpoint: string;
  online: boolean;
  models: string[];
  note: string;
}

export const LOCAL_TARGETS: LocalTarget[] = [
  {
    id: 'ollama',
    name: 'Ollama',
    kind: 'llm',
    port: 11434,
    probe: '/api/tags',
    chat: '/v1/chat/completions',
    modelsFrom: 'ollama',
    note: 'Runs open-weight models locally; exposes an OpenAI-compatible endpoint.',
  },
  {
    id: 'lmstudio',
    name: 'LM Studio',
    kind: 'llm',
    port: 1234,
    probe: '/v1/models',
    chat: '/v1/chat/completions',
    modelsFrom: 'openai',
    note: 'Local model host with an OpenAI-compatible server.',
  },
  {
    id: 'jan',
    name: 'Jan',
    kind: 'llm',
    port: 1337,
    probe: '/v1/models',
    chat: '/v1/chat/completions',
    modelsFrom: 'openai',
    note: 'Desktop and Android local assistant; OpenAI-compatible server when started.',
  },
  {
    id: 'llamacpp',
    name: 'llama.cpp server',
    kind: 'llm',
    port: 8080,
    probe: '/v1/models',
    chat: '/v1/chat/completions',
    modelsFrom: 'openai',
    note: 'Also serves LocalAI and most GGUF stacks on the same port.',
  },
  {
    id: 'vllm',
    name: 'vLLM',
    kind: 'llm',
    port: 8000,
    probe: '/v1/models',
    chat: '/v1/chat/completions',
    modelsFrom: 'openai',
    note: 'High-throughput local serving for larger GPUs.',
  },
  {
    id: 'textgen',
    name: 'Text generation web UI',
    kind: 'llm',
    port: 5000,
    probe: '/v1/models',
    chat: '/v1/chat/completions',
    modelsFrom: 'openai',
    note: 'oobabooga server, OpenAI-compatible mode.',
  },
  {
    id: 'koboldcpp',
    name: 'KoboldCpp',
    kind: 'llm',
    port: 5001,
    probe: '/api/v1/model',
    note: 'Single-binary GGUF runner, common on Android and low-power hardware.',
  },
  {
    id: 'openwebui',
    name: 'Open WebUI',
    kind: 'interface',
    port: 3001,
    probe: '/api/config',
    note: 'Self-hosted chat front end over local or remote models.',
  },
  {
    id: 'comfyui',
    name: 'ComfyUI',
    kind: 'image',
    port: 8188,
    probe: '/system_stats',
    note: 'Node-graph image and video generation on local hardware.',
  },
  {
    id: 'a1111',
    name: 'Stable Diffusion web UI',
    kind: 'image',
    port: 7860,
    probe: '/sdapi/v1/sd-models',
    note: 'Automatic1111 image generation API.',
  },
];

interface ProbeCache {
  runtimes: LocalRuntime[];
  at: number;
}

const CACHE_TTL = 15_000;

function cacheSlot(): { value?: ProbeCache } {
  const g = globalThis as unknown as { __isiLocalProbe?: ProbeCache };
  return { get value() { return g.__isiLocalProbe; }, set value(v) { g.__isiLocalProbe = v; } };
}

async function fetchJson(url: string): Promise<unknown | null> {
  try {
    const res = await fetch(url, { signal: AbortSignal.timeout(700), cache: 'no-store' });
    if (!res.ok) return null;
    return await res.json();
  } catch {
    return null;
  }
}

function modelsOf(target: LocalTarget, payload: unknown): string[] {
  const data = payload as { models?: { name?: string }[]; data?: { id?: string }[] };
  if (target.modelsFrom === 'ollama') {
    return (data?.models ?? []).map((m) => m.name).filter((n): n is string => Boolean(n));
  }
  return (data?.data ?? []).map((m) => m.id).filter((n): n is string => Boolean(n));
}

export async function probeRuntimes(): Promise<LocalRuntime[]> {
  const slot = cacheSlot();
  if (slot.value && Date.now() - slot.value.at < CACHE_TTL) return slot.value.runtimes;

  const runtimes = await Promise.all(
    LOCAL_TARGETS.map(async (target): Promise<LocalRuntime> => {
      const base = `http://127.0.0.1:${target.port}`;
      const payload = await fetchJson(`${base}${target.probe}`);
      return {
        id: target.id,
        name: target.name,
        kind: target.kind,
        endpoint: base,
        online: payload !== null,
        models: payload ? modelsOf(target, payload).slice(0, 24) : [],
        note: target.note,
      };
    }),
  );

  slot.value = { runtimes, at: Date.now() };
  return runtimes;
}

export interface LocalChat {
  id: string;
  name: string;
  endpoint: string;
  url: string;
  model: string;
}

/**
 * The local model ISI should talk to, if any. An explicit ISI_LOCAL_URL wins; otherwise the first
 * reachable engine with at least one model is used. No key is involved anywhere in this path.
 */
export async function localChatTarget(): Promise<LocalChat | null> {
  const explicit = process.env.ISI_LOCAL_URL;
  const explicitModel = process.env.ISI_LOCAL_MODEL;

  if (explicit) {
    const base = explicit.replace(/\/$/, '');
    const payload = await fetchJson(`${base}/v1/models`);
    const models = payload ? modelsOf({ modelsFrom: 'openai' } as LocalTarget, payload) : [];
    return {
      id: 'configured',
      name: process.env.ISI_LOCAL_NAME || 'configured local engine',
      endpoint: base,
      url: `${base}/v1/chat/completions`,
      model: explicitModel || models[0] || 'local-model',
    };
  }

  const runtimes = await probeRuntimes();
  const target = LOCAL_TARGETS.find((t) => {
    const runtime = runtimes.find((r) => r.id === t.id);
    return t.kind === 'llm' && t.chat && runtime?.online && runtime.models.length > 0;
  });

  if (!target) return null;

  const runtime = runtimes.find((r) => r.id === target.id);
  if (!runtime) return null;

  return {
    id: target.id,
    name: target.name,
    endpoint: runtime.endpoint,
    url: `${runtime.endpoint}${target.chat}`,
    model: explicitModel || runtime.models[0],
  };
}

export function localFingerprint(runtimes: LocalRuntime[]): string {
  const online = runtimes.filter((r) => r.online).map((r) => `${r.id}:${r.models.join(',')}`);
  return createHash('sha3-256').update(online.join('|')).digest('hex').slice(0, 16);
}
