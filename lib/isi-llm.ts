import { PACKAGES, TIERS } from './isi-brain';
import { getLead, formatCurrency } from './leads';
import { localChatTarget } from './local-models';

/**
 * Optional model-backed replies for the ISI agent.
 *
 * Keys are read from the server environment only — set them as project secrets. They are never
 * sent to the browser, logged, or written into the repository. When no key is present, or the
 * provider call fails, the caller falls back to the deterministic brain.
 *
 * Supported providers, in preference order:
 *   OPENAI_API_KEY      → api.openai.com            (default model: gpt-4o-mini)
 *   OPENROUTER_API_KEY  → openrouter.ai             (default model: openai/gpt-4o-mini)
 *   GROQ_API_KEY        → api.groq.com              (default model: llama-3.3-70b-versatile)
 *   GEMINI_API_KEY      → generativelanguage.googleapis.com (default model: gemini-2.0-flash)
 *
 * Override the model for any provider with ISI_MODEL.
 */

interface Provider {
  name: string;
  kind: 'openai' | 'gemini';
  url: string;
  model: string;
  key: string;
}

interface OpenAiCall {
  name: string;
  url: string;
  model: string;
  key?: string;
}

export function resolveProvider(): Provider | null {
  const override = process.env.ISI_MODEL;

  const openai = process.env.OPENAI_API_KEY;
  if (openai) {
    return {
      name: 'openai',
      kind: 'openai',
      url: 'https://api.openai.com/v1/chat/completions',
      model: override || 'gpt-4o-mini',
      key: openai,
    };
  }

  const openrouter = process.env.OPENROUTER_API_KEY;
  if (openrouter) {
    return {
      name: 'openrouter',
      kind: 'openai',
      url: 'https://openrouter.ai/api/v1/chat/completions',
      model: override || 'openai/gpt-4o-mini',
      key: openrouter,
    };
  }

  const groq = process.env.GROQ_API_KEY;
  if (groq) {
    return {
      name: 'groq',
      kind: 'openai',
      url: 'https://api.groq.com/openai/v1/chat/completions',
      model: override || 'llama-3.3-70b-versatile',
      key: groq,
    };
  }

  const gemini = process.env.GEMINI_API_KEY || process.env.GOOGLE_AI_API_KEY;
  if (gemini) {
    return {
      name: 'gemini',
      kind: 'gemini',
      url: 'https://generativelanguage.googleapis.com/v1beta/models',
      model: override || 'gemini-2.0-flash',
      key: gemini,
    };
  }

  return null;
}

function systemPrompt(leadId?: string): string {
  const lead = getLead(leadId);

  const packages = PACKAGES.map((p) => `- ${p.name} — ${p.price}: ${p.body}`).join('\n');
  const tiers = TIERS.map((t) => `- ${t.tier} (${t.booked} booked): ${t.rate}`).join('\n');

  const account = lead
    ? [
        `The user is working this account: ${lead.company} — ${lead.city}, ${lead.state}.`,
        `${lead.sector}, ${lead.employees} employees. Buying score ${lead.score}/100.`,
        `Estimated year-one value ${formatCurrency(lead.estimatedAcv)}; a 15% commission is ${formatCurrency(
          Math.round(lead.estimatedAcv * 0.15),
        )}.`,
        `Signals: ${lead.signals.join('; ')}.`,
        `Gap: ${lead.gap}`,
        `Recommended tier: ${lead.recommendedTier}. Opening angle: ${lead.angle}`,
        `Contact: ${lead.contact.name}, ${lead.contact.role}.`,
      ].join(' ')
    : '';

  return [
    'You are ISI, the field agent for COS-Cybersecurity. You are talking to someone who can become a paid partner selling custom cybersecurity to businesses.',
    'Voice: direct, specific, commercially literate. Short paragraphs. No hype, no emoji, no bullet-point soup. Answer the question that was asked, then offer the next useful step.',
    '',
    'THE ROLE you offer: ISI Field Partner. A 1099 introducer. They find businesses that are one incident away from a bad quarter, bring them to a discovery call, and our security engineers scope, propose and deliver. No quota floor, no territory lock, no inventory. $500 per qualified discovery call, paid whether or not the deal closes.',
    '',
    'COMMISSION TIERS:',
    tiers,
    '',
    'WHAT WE SELL (custom-scoped; quote the tier, we tune the scope):',
    packages,
    '',
    'THE CORE UNDERNEATH — COS-Cybersecurity: a constitutional runtime that authorizes every security action through five ordered checks (authority, quorum signature, token epoch, state hash, hardware attestation) and issues a signed verification receipt for each authorized decision; a post-quantum mesh (ML-KEM, ML-DSA-65, k-of-n key custody); and a hash-chained evidence ledger. It is the reason you can hand a customer proof instead of a slide.',
    'Sovereign Quantum includes a governance layer for quantum-class workloads, including Willow-class backends: cryptographic inventory, harvest-now-decrypt-later exposure scoring, Kyber-1024/Dilithium migration with per-system rollback, governance receipts, and a quarterly board attestation pack. It governs policy, keys and evidence around those workloads — it does not operate Google hardware, and you must never imply otherwise.',
    '',
    'RULES:',
    '- Never invent prices, certifications, customers or capabilities beyond the facts above.',
    '- Never promise that an engagement is free unless you are describing the free technical assessment, which the customer keeps either way.',
    '- If asked something you do not know, say so and name what would answer it.',
    '- Keep replies under roughly 180 words unless the user asks for a document.',
    '- Do not roleplay a different company or claim legal authority.',
    account ? `\nACCOUNT CONTEXT: ${account}` : '',
  ]
    .filter(Boolean)
    .join('\n');
}

async function callOpenAiCompatible(provider: OpenAiCall, message: string, leadId?: string): Promise<string | null> {
  const res = await fetch(provider.url, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      ...(provider.key ? { Authorization: `Bearer ${provider.key}` } : {}),
    },
    body: JSON.stringify({
      model: provider.model,
      temperature: 0.4,
      max_tokens: 600,
      messages: [
        { role: 'system', content: systemPrompt(leadId) },
        { role: 'user', content: message },
      ],
    }),
    signal: AbortSignal.timeout(provider.key ? 20000 : 60000),
  });

  if (!res.ok) {
    console.error(`[isi] ${provider.name} responded ${res.status}`);
    return null;
  }

  const data = await res.json();
  const text = data?.choices?.[0]?.message?.content;
  return typeof text === 'string' && text.trim() ? text.trim() : null;
}

async function callGemini(provider: Provider, message: string, leadId?: string): Promise<string | null> {
  const res = await fetch(`${provider.url}/${provider.model}:generateContent?key=${provider.key}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      systemInstruction: { parts: [{ text: systemPrompt(leadId) }] },
      contents: [{ role: 'user', parts: [{ text: message }] }],
      generationConfig: { temperature: 0.4, maxOutputTokens: 600 },
    }),
    signal: AbortSignal.timeout(20000),
  });

  if (!res.ok) {
    console.error(`[isi] gemini responded ${res.status}`);
    return null;
  }

  const data = await res.json();
  const text = data?.candidates?.[0]?.content?.parts?.map((p: { text?: string }) => p.text).join('');
  return typeof text === 'string' && text.trim() ? text.trim() : null;
}

export async function askModel(message: string, leadId?: string): Promise<string | null> {
  // Local first: a reachable engine on this device needs no key, no account and no network.
  try {
    const local = await localChatTarget();
    if (local) {
      const text = await callOpenAiCompatible(
        { name: local.name, url: local.url, model: local.model },
        message,
        leadId,
      );
      if (text) return text;
    }
  } catch (error) {
    console.error('[isi] local engine call threw', error instanceof Error ? error.message : 'unknown error');
  }

  const provider = resolveProvider();
  if (!provider) return null;

  try {
    return provider.kind === 'gemini'
      ? await callGemini(provider, message, leadId)
      : await callOpenAiCompatible(provider, message, leadId);
  } catch (error) {
    console.error('[isi] provider call threw', error instanceof Error ? error.message : 'unknown error');
    return null;
  }
}

export function modelProvider(): string {
  if (process.env.ISI_LOCAL_URL) return process.env.ISI_LOCAL_NAME || 'local';
  return resolveProvider()?.name ?? 'deterministic';
}

/** Honest label for the UI: what ISI would actually answer with right now. */
export async function modelProviderAsync(): Promise<string> {
  if (process.env.ISI_LOCAL_URL) return process.env.ISI_LOCAL_NAME || 'local';
  try {
    const local = await localChatTarget();
    if (local) return local.name;
  } catch {
    // fall through to the cloud provider check
  }
  return resolveProvider()?.name ?? 'deterministic';
}
