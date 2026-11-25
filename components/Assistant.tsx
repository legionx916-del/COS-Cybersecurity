'use client';

import Link from 'next/link';
import { useCallback, useEffect, useRef, useState } from 'react';
import AppShell, { useShell } from '@/components/AppShell';
import AvatarStudio from '@/components/AvatarStudio';
import { api, ApiError, formatDate } from '@/lib/client';
import type { AvatarMood } from '@/lib/avatar';

interface Fact {
  label: string;
  value: string;
}

interface BriefingItem {
  kind: string;
  title: string;
  detail?: string;
  due?: string;
  overdue?: boolean;
}

interface Models {
  ready: number;
  total: number;
  connected?: string[];
  detail?: string;
}

interface Briefing {
  workspace_id?: string;
  workspace_name?: string;
  role?: string;
  permissions?: string[];
  facts?: Fact[];
  items?: BriefingItem[];
  gaps?: string[];
  models: Models;
  recorded_at?: string;
}

interface AssistantContext {
  workspace: string;
  role: string;
  permissions: string[];
  briefing: Briefing;
  capabilities: string[];
  tools?: { name: string; description: string }[];
  strategies?: string[];
  planner?: string;
}

interface Plan {
  intent: string;
  strategy: string;
  tools: string[];
  reasons?: string[];
}

interface ToolEvidence {
  tool: string;
  ok: boolean;
  error?: string;
  latency_ms?: number;
  summary?: string;
  facts?: Fact[];
  items?: BriefingItem[];
  notes?: string[];
}

interface Verification {
  verdict: string;
  figures_checked: number;
  figures_supported: number;
  unsupported?: string[];
  unsafe_claims?: string[];
  notes?: string[];
}

interface ConversationView {
  id: string;
  title: string;
  created_by?: string;
  created_at: string;
  updated_at: string;
  turns: number;
}

interface Message {
  id: string;
  role: 'user' | 'assistant';
  text: string;
  at: string;
  actor?: string;
  mode?: 'answered' | 'briefing' | 'error';
  profile_id?: string;
  model?: string;
  panel?: string[];
  synthesized?: boolean;
  evidence?: string[];
  error?: string;
  plan?: Plan;
  tools?: ToolEvidence[];
  verification?: Verification;
}

interface Conversation {
  id: string;
  title: string;
  messages: Message[];
}

interface AskResult {
  conversation: Conversation;
  reply: Message;
  mode: string;
  detail?: string;
}

const QUICK_PROMPTS = [
  'What needs attention in this workspace this week?',
  'Summarize the pipeline and the next best actions.',
  'Which follow-ups are overdue and why do they matter?',
  'Draft a plan for the highest-priority relationship.',
];

function verificationTone(verdict?: string) {
  switch (verdict) {
    case 'verified':
      return 'text-emerald-300';
    case 'partial':
      return 'text-amber-300';
    case 'unsupported':
    case 'no_evidence':
      return 'text-red-300';
    default:
      return 'text-zinc-400';
  }
}

// ExecutionTrace shows how the answer was produced: the plan, the read-only tools
// that ran, and the verification against their evidence. It is the engine's
// visible record, not a hidden chain of thought.
function ExecutionTrace({ message }: { message: Message }) {
  const plan = message.plan;
  const tools = message.tools ?? [];
  const verification = message.verification;
  if (!plan && tools.length === 0 && !verification) return null;
  const failures = tools.filter((tool) => !tool.ok).length;
  return (
    <details className="mt-2 rounded border border-zinc-800 bg-black/40 px-2 py-1.5">
      <summary className="cursor-pointer text-[10px] uppercase tracking-wider text-zinc-500">
        execution · {plan?.intent ?? 'workspace'} · {plan?.strategy ?? 'auto'} · {tools.length - failures}/{tools.length} tools
        {verification && <span className={verificationTone(verification.verdict)}> · {verification.verdict}</span>}
      </summary>
      <div className="mt-1.5 space-y-1 text-[10px] leading-relaxed text-zinc-400">
        {plan && (
          <p>
            Plan: intent <span className="text-zinc-300">{plan.intent}</span>, strategy{' '}
            <span className="text-zinc-300">{plan.strategy}</span>, tools{' '}
            <span className="text-zinc-300">{plan.tools.length > 0 ? plan.tools.join(', ') : 'none'}</span>
          </p>
        )}
        {plan?.reasons?.map((reason) => (
          <p key={reason} className="text-zinc-500">
            · {reason}
          </p>
        ))}
        {tools.map((tool) => (
          <p key={tool.tool} className={tool.ok ? 'text-zinc-400' : 'text-amber-300'}>
            {tool.tool} ·{' '}
            {tool.ok
              ? `${tool.facts?.length ?? 0} facts, ${tool.items?.length ?? 0} items`
              : tool.error ?? 'failed'}
            {typeof tool.latency_ms === 'number' ? ` · ${tool.latency_ms}ms` : ''}
          </p>
        ))}
        {verification && (
          <p className={verificationTone(verification.verdict)}>
            Verification · {verification.verdict} · {verification.figures_supported}/{verification.figures_checked} figures supported
            {verification.unsupported && verification.unsupported.length > 0 ? ` · unsupported: ${verification.unsupported.join(', ')}` : ''}
          </p>
        )}
        {verification?.notes?.map((note) => (
          <p key={note} className="text-zinc-500">
            · {note}
          </p>
        ))}
        {message.synthesized && <p className="text-emerald-300/80">Synthesized from {message.panel?.length ?? 0} models</p>}
      </div>
    </details>
  );
}

function modeBadge(message: Message) {
  if (message.role === 'user') return null;
  if (message.mode === 'briefing') {
    return <span className="rounded bg-amber-500/10 px-1.5 py-0.5 text-[10px] uppercase tracking-wider text-amber-300">recorded briefing · no model</span>;
  }
  if (message.mode === 'error') {
    return <span className="rounded bg-red-500/10 px-1.5 py-0.5 text-[10px] uppercase tracking-wider text-red-300">model error</span>;
  }
  return (
    <span className="rounded bg-emerald-500/10 px-1.5 py-0.5 text-[10px] uppercase tracking-wider text-emerald-300">
      {message.model || message.profile_id || 'model'}
    </span>
  );
}

export default function Assistant() {
  return (
    <AppShell>
      <AssistantBody />
    </AppShell>
  );
}

function AssistantBody() {
  const { session, workspace, workspaces } = useShell();
  const [context, setContext] = useState<AssistantContext | null>(null);
  const [conversations, setConversations] = useState<ConversationView[]>([]);
  const [activeId, setActiveId] = useState<string>('');
  const [messages, setMessages] = useState<Message[]>([]);
  const [title, setTitle] = useState('');
  const [input, setInput] = useState('');
  const [strategy, setStrategy] = useState<'auto' | 'panel' | 'chain'>('auto');
  const [buddyMood, setBuddyMood] = useState<AvatarMood>('idle');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [showThreads, setShowThreads] = useState(false);
  const composer = useRef<HTMLTextAreaElement | null>(null);
  const thread = useRef<HTMLDivElement | null>(null);

  const role = context?.role ?? session.role_for[workspace] ?? '—';
  const currentWorkspace = workspaces.find((item) => item.id === workspace);

  const loadContext = useCallback(async () => {
    if (!workspace) return;
    try {
      const [contextData, listData] = await Promise.all([
        api<AssistantContext>(`workspaces/${workspace}/assistant/context`),
        api<{ conversations: ConversationView[] }>(`workspaces/${workspace}/assistant/conversations`),
      ]);
      setContext(contextData);
      setConversations(listData.conversations ?? []);
      setError(null);
    } catch (err) {
      setError((err as Error).message);
    }
  }, [workspace]);

  useEffect(() => {
    setContext(null);
    setConversations([]);
    setActiveId('');
    setMessages([]);
    setTitle('');
    setInput('');
    void loadContext();
  }, [loadContext]);

  useEffect(() => {
    const node = thread.current;
    if (node) node.scrollTop = node.scrollHeight;
  }, [messages, busy]);

  async function openConversation(id: string) {
    setActiveId(id);
    setShowThreads(false);
    setBusy(true);
    setError(null);
    try {
      const data = await api<{ conversation: Conversation }>(`workspaces/${workspace}/assistant/conversations/${id}`);
      setMessages(data.conversation.messages ?? []);
      setTitle(data.conversation.title);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  function newConversation() {
    setActiveId('');
    setMessages([]);
    setTitle('');
    setShowThreads(false);
    setInput('');
    setTimeout(() => composer.current?.focus(), 0);
  }

  async function removeConversation(event: React.MouseEvent, id: string) {
    event.stopPropagation();
    setBusy(true);
    setError(null);
    try {
      await api(`workspaces/${workspace}/assistant/conversations/${id}`, { method: 'DELETE' });
      setConversations((current) => current.filter((item) => item.id !== id));
      if (id === activeId) newConversation();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  async function send(text?: string) {
    const message = (text ?? input).trim();
    if (!message || busy) return;
    setBusy(true);
    setBuddyMood('thinking');
    setError(null);
    setInput('');
    // Show the operator's turn immediately; the stored turn replaces it below.
    const optimistic: Message = { id: `pending-${Date.now()}`, role: 'user', text: message, at: new Date().toISOString() };
    setMessages((current) => [...current, optimistic]);
    try {
      const body: Record<string, unknown> = { message, strategy };
      if (activeId) body.conversation_id = activeId;
      const data = await api<{ result: AskResult }>(`workspaces/${workspace}/assistant/messages`, {
        method: 'POST',
        body: JSON.stringify(body),
      });
      const conversation = data.result.conversation;
      setActiveId(conversation.id);
      setTitle(conversation.title);
      setMessages((current) => [...current.filter((item) => item.id !== optimistic.id), ...(conversation.messages ?? [])]);
      setBuddyMood(data.result.reply.verification?.verdict === 'verified' ? 'celebrating' : 'idle');
      window.setTimeout(() => setBuddyMood('idle'), 2800);
      const view: ConversationView = {
        id: conversation.id,
        title: conversation.title,
        created_at: new Date().toISOString(),
        updated_at: new Date().toISOString(),
        turns: (conversations.find((item) => item.id === conversation.id)?.turns ?? 0) + 2,
      };
      setConversations((current) => [view, ...current.filter((item) => item.id !== conversation.id)]);
    } catch (err) {
      setBuddyMood('alert');
      window.setTimeout(() => setBuddyMood('idle'), 2800);
      setMessages((current) => current.filter((item) => item.id !== optimistic.id));
      if (err instanceof ApiError && err.status === 403) {
        setError(`Your role (${role}) cannot use this workspace's assistant. Ask an owner for a membership.`);
      } else {
        setError((err as Error).message);
      }
      setInput(message);
    } finally {
      setBusy(false);
      setTimeout(() => composer.current?.focus(), 0);
    }
  }

  const modelReady = context?.briefing.models.ready ?? 0;
  const modelTotal = context?.briefing.models.total ?? 0;

  return (
    <div className="grid gap-4 lg:grid-cols-[220px_minmax(0,1fr)_300px]">
      {/* Conversations */}
      <aside className={`rounded-lg border border-zinc-800 bg-zinc-950 ${showThreads ? '' : 'hidden lg:block'}`}>
        <div className="flex items-center justify-between border-b border-zinc-800 px-3 py-2">
          <h2 className="text-[11px] font-semibold uppercase tracking-[0.18em] text-zinc-500">Conversations</h2>
          <button onClick={newConversation} className="rounded border border-zinc-700 px-2 py-1 text-[11px] text-zinc-300 hover:border-emerald-500/50 hover:text-emerald-300">
            New
          </button>
        </div>
        <div className="max-h-72 overflow-y-auto p-2 lg:max-h-[calc(100dvh-14rem)]">
          {conversations.length === 0 ? (
            <p className="px-1 py-2 text-[11px] leading-relaxed text-zinc-500">No conversations yet. Ask the first question.</p>
          ) : (
            <ul className="space-y-1">
              {conversations.map((item) => (
                <li key={item.id}>
                  <div
                    className={`group flex items-start gap-1 rounded px-2 py-1.5 text-xs ${
                      item.id === activeId ? 'bg-zinc-800 text-zinc-100' : 'text-zinc-400 hover:bg-zinc-900'
                    }`}
                  >
                    <button onClick={() => void openConversation(item.id)} className="min-w-0 flex-1 text-left">
                      <span className="block truncate">{item.title}</span>
                      <span className="mt-0.5 block text-[10px] text-zinc-500">
                        {item.turns} turns · {formatDate(item.updated_at)}
                      </span>
                    </button>
                    <button
                      onClick={(event) => void removeConversation(event, item.id)}
                      aria-label={`Delete conversation ${item.title}`}
                      className="hidden shrink-0 rounded px-1 text-[11px] text-zinc-500 hover:text-red-300 group-hover:block"
                    >
                      ×
                    </button>
                  </div>
                </li>
              ))}
            </ul>
          )}
        </div>
      </aside>

      {/* Conversation */}
      <section className="flex min-h-[70dvh] flex-col rounded-lg border border-zinc-800 bg-zinc-950">
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-zinc-800 px-4 py-2.5">
          <div className="min-w-0">
            <h1 className="truncate text-sm font-semibold text-zinc-100">{title || 'Omnibot Buddy'}</h1>
            <p className="mt-0.5 text-[11px] text-zinc-500">
              {currentWorkspace?.name ?? 'Workspace'} · role <span className="text-zinc-300">{role}</span> · {modelReady}/{modelTotal} model
              {modelTotal === 1 ? '' : 's'} ready
            </p>
          </div>
          <div className="flex items-center gap-2">
            <button onClick={() => setShowThreads((value) => !value)} className="rounded border border-zinc-700 px-2 py-1 text-[11px] text-zinc-400 lg:hidden">
              Threads
            </button>
            <label className="flex items-center gap-1 text-[11px] text-zinc-500">
              Mode
              <select
                value={strategy}
                onChange={(event) => setStrategy(event.target.value as 'auto' | 'panel' | 'chain')}
                className="rounded border border-zinc-700 bg-zinc-900 px-1.5 py-1 text-[11px] text-zinc-200"
              >
                <option value="auto">Auto (planner)</option>
                <option value="panel">Panel of 3</option>
                <option value="chain">Chain fallback</option>
              </select>
            </label>
          </div>
        </div>

        <div ref={thread} className="flex-1 space-y-3 overflow-y-auto px-4 py-4" aria-live="polite">
          {messages.length === 0 ? (
            <div className="mx-auto max-w-xl py-6">
              <div className="flex items-center gap-3">
                <span className="grid h-9 w-9 place-items-center rounded border border-emerald-500/40 bg-emerald-500/10 text-xs font-bold text-emerald-300">OB</span>
                <div>
                  <p className="text-sm font-semibold text-zinc-100">Omnibot Buddy</p>
                  <p className="text-[11px] text-zinc-500">ISI enterprise assistant · workspace {currentWorkspace?.name ?? workspace}</p>
                </div>
              </div>
              <p className="mt-4 text-xs leading-relaxed text-zinc-400">
                I reason over the records saved in this workspace: pipeline, relationships, follow-ups, drafts and negotiations. I cannot send
                email, edit records, rotate keys or manage members; those stay with the screens and your role.
              </p>
              {modelReady === 0 ? (
                <p className="mt-3 rounded border border-amber-500/30 bg-amber-500/5 px-3 py-2 text-[11px] leading-relaxed text-amber-200">
                  No language model is connected, so answers are recorded briefings rather than model reasoning.{' '}
                  <Link href={`/connections?ws=${encodeURIComponent(workspace)}`} className="underline">
                    Connect a model
                  </Link>
                  .
                </p>
              ) : (
                <p className="mt-3 text-[11px] text-emerald-300/80">
                  {modelReady} model connection{modelReady === 1 ? '' : 's'} ready: {(context?.briefing.models.connected ?? []).join(', ')}
                </p>
              )}
              <div className="mt-4 grid gap-2 sm:grid-cols-2">
                {QUICK_PROMPTS.map((prompt) => (
                  <button
                    key={prompt}
                    onClick={() => void send(prompt)}
                    className="rounded border border-zinc-800 bg-black/40 px-3 py-2 text-left text-[11px] leading-relaxed text-zinc-300 hover:border-zinc-600"
                  >
                    {prompt}
                  </button>
                ))}
              </div>
            </div>
          ) : (
            messages.map((message) => (
              <div key={message.id} className={`flex ${message.role === 'user' ? 'justify-end' : 'justify-start'}`}>
                <div
                  className={`max-w-[85%] rounded-lg border px-3 py-2 ${
                    message.role === 'user'
                      ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-50'
                      : 'border-zinc-800 bg-black/50 text-zinc-200'
                  }`}
                >
                  <div className="mb-1 flex flex-wrap items-center gap-1.5 text-[10px] text-zinc-500">
                    <span className="uppercase tracking-wider">{message.role === 'user' ? message.actor || 'you' : 'Omnibot Buddy'}</span>
                    {modeBadge(message)}
                    <span>{formatDate(message.at)}</span>
                  </div>
                  <p className="whitespace-pre-wrap text-xs leading-relaxed">{message.text}</p>
                  {message.role === 'assistant' && (message.evidence?.length ?? 0) > 0 && (
                    <div className="mt-2 flex flex-wrap gap-1">
                      {message.evidence?.map((item) => (
                        <span key={item} className="rounded bg-zinc-800/70 px-1.5 py-0.5 text-[10px] text-zinc-400">
                          {item}
                        </span>
                      ))}
                      {(message.panel?.length ?? 0) > 1 && (
                        <span className="rounded bg-zinc-800/70 px-1.5 py-0.5 text-[10px] text-zinc-400">panel: {message.panel?.join(', ')}</span>
                      )}
                    </div>
                  )}
                  {message.role === 'assistant' && <ExecutionTrace message={message} />}
                </div>
              </div>
            ))
          )}
          {busy && (
            <div className="flex items-center gap-2 text-[11px] text-zinc-500">
              <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-emerald-400" />
              Omnibot Buddy is working…
            </div>
          )}
        </div>

        {error && <p className="mx-4 mb-2 rounded border border-amber-500/30 bg-amber-500/5 px-3 py-2 text-[11px] text-amber-200">{error}</p>}

        <form
          onSubmit={(event) => {
            event.preventDefault();
            void send();
          }}
          className="border-t border-zinc-800 p-3"
        >
          <textarea
            ref={composer}
            value={input}
            onChange={(event) => setInput(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === 'Enter' && !event.shiftKey) {
                event.preventDefault();
                void send();
              }
            }}
            rows={3}
            placeholder={`Ask Omnibot Buddy about ${currentWorkspace?.name ?? 'this workspace'}…`}
            className="w-full resize-none rounded border border-zinc-700 bg-black px-3 py-2 text-sm text-zinc-100 outline-none focus:border-emerald-500/60"
          />
          <div className="mt-2 flex items-center justify-between gap-2">
            <p className="text-[10px] text-zinc-500">
              Enter sends · Shift+Enter adds a line · the assistant never sends or changes records
            </p>
            <button
              type="submit"
              disabled={busy || !input.trim()}
              className="rounded bg-emerald-500 px-3 py-1.5 text-xs font-semibold text-black transition hover:bg-emerald-400 disabled:opacity-40"
            >
              Send
            </button>
          </div>
        </form>
      </section>

      {/* Recorded context */}
      <aside className="space-y-3">
        <section className="rounded-lg border border-zinc-800 bg-zinc-950">
          <div className="flex items-center justify-between border-b border-zinc-800 px-3 py-2">
            <h2 className="text-[11px] font-semibold uppercase tracking-[0.18em] text-zinc-500">What I can see</h2>
            <span className="text-[10px] uppercase tracking-wider text-zinc-500">{role}</span>
          </div>
          <div className="space-y-2 p-3">
            {!context ? (
              <p className="text-[11px] text-zinc-500">Loading recorded context…</p>
            ) : (
              <>
                {(context.briefing.facts ?? []).length === 0 ? (
                  <p className="text-[11px] text-zinc-500">No recorded facts yet in this workspace.</p>
                ) : (
                  <ul className="space-y-1.5">
                    {context.briefing.facts?.map((fact) => (
                      <li key={fact.label} className="text-[11px] leading-snug">
                        <span className="block text-zinc-500">{fact.label}</span>
                        <span className="text-zinc-200">{fact.value}</span>
                      </li>
                    ))}
                  </ul>
                )}
                {(context.briefing.gaps ?? []).length > 0 && (
                  <div className="rounded border border-zinc-800 bg-black/40 px-2 py-1.5">
                    <p className="text-[10px] uppercase tracking-wider text-zinc-500">Recorded gaps</p>
                    <ul className="mt-1 space-y-1">
                      {context.briefing.gaps?.map((gap) => (
                        <li key={gap} className="text-[10px] leading-snug text-amber-200/80">
                          {gap}
                        </li>
                      ))}
                    </ul>
                  </div>
                )}
                {(context.tools?.length ?? 0) > 0 && (
                  <div className="rounded border border-zinc-800 bg-black/40 px-2 py-1.5">
                    <p className="text-[10px] uppercase tracking-wider text-zinc-500">Read-only tools</p>
                    <ul className="mt-1 space-y-0.5">
                      {context.tools?.map((tool) => (
                        <li key={tool.name} title={tool.description} className="truncate text-[10px] text-zinc-400">
                          · {tool.name}
                        </li>
                      ))}
                    </ul>
                  </div>
                )}
                <div className="pt-1">
                  <p className="text-[10px] uppercase tracking-wider text-zinc-500">Your role allows</p>
                  <ul className="mt-1 space-y-0.5">
                    {context.capabilities.map((capability) => (
                      <li key={capability} className="text-[10px] leading-snug text-zinc-400">
                        · {capability}
                      </li>
                    ))}
                  </ul>
                </div>
              </>
            )}
          </div>
        </section>

        {context && (context.briefing.items ?? []).length > 0 && (
          <section className="rounded-lg border border-zinc-800 bg-zinc-950">
            <div className="border-b border-zinc-800 px-3 py-2">
              <h2 className="text-[11px] font-semibold uppercase tracking-[0.18em] text-zinc-500">Recorded items</h2>
            </div>
            <ul className="max-h-64 space-y-1.5 overflow-y-auto p-3">
              {context.briefing.items?.slice(0, 8).map((item, index) => (
                <li key={`${item.kind}-${index}`} className="text-[11px] leading-snug">
                  <span className="text-[10px] uppercase tracking-wider text-zinc-500">{item.kind.replaceAll('_', ' ')}</span>
                  <span className={`block truncate ${item.overdue ? 'text-amber-200' : 'text-zinc-300'}`}>{item.title}</span>
                  {item.detail && <span className="block truncate text-[10px] text-zinc-500">{item.detail}</span>}
                </li>
              ))}
            </ul>
          </section>
        )}

        <section className="rounded-lg border border-zinc-800 bg-zinc-950 p-3">
          <h2 className="text-[11px] font-semibold uppercase tracking-[0.18em] text-zinc-500">Supporting screens</h2>
          <div className="mt-2 grid gap-1.5">
            {[
              { href: '/command-center', label: 'Command center' },
              { href: '/business-development', label: 'Business development' },
              { href: '/partnership', label: 'Outreach' },
              { href: '/connections', label: 'AI connections' },
              { href: '/mailboxes', label: 'Mailboxes' },
            ].map((item) => (
              <Link
                key={item.href}
                href={`${item.href}?ws=${encodeURIComponent(workspace)}`}
                className="rounded border border-zinc-800 px-2 py-1 text-[11px] text-zinc-400 transition hover:border-zinc-600 hover:text-zinc-200"
              >
                {item.label}
              </Link>
            ))}
          </div>
        </section>
      </aside>

      <AvatarStudio workspace={workspace} mood={buddyMood} />
    </div>
  );
}
