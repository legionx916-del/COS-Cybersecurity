'use client';

import { useEffect, useRef, useState } from 'react';
import Link from 'next/link';
import { getLead } from '@/lib/leads';

interface ReceiptMeta {
  id: string;
  epoch: number;
  hash: string;
  prev: string;
}

interface RunMeta {
  pattern: string;
  agents: string[];
  authorized: number;
  refused: number;
}

interface Msg {
  id: number;
  role: 'isi' | 'user';
  text: string;
  link?: { href: string; label: string };
  receipt?: ReceiptMeta;
  meta?: RunMeta;
}

interface Reply {
  reply: string;
  chips: string[];
  link?: { href: string; label: string };
  receipt?: ReceiptMeta;
  provider?: string;
  run?: {
    pattern: string;
    agents: { agent: string; role: string; proposals: number }[];
    outcomes: { ok: boolean }[];
  };
}

const OPENING =
  'ISI Trinity online. Three engines behind one interface.\n\nCrewAI runs the specialists. AutoGen negotiates when they disagree. Swarm answers the same question from independent lenses and reports measured agreement. None of them can execute anything: every proposal they file goes through the deterministic safety kernel, and you either see a signed receipt or the exact reason it was refused.\n\nWhat do you want worked?';

const OPENING_CHIPS = [
  'Tell me about the job',
  'How much can I earn?',
  'Show me the packages',
  'What is COS-Cybersecurity?',
  'Open the territory map',
];

export default function ISIChat() {
  const [messages, setMessages] = useState<Msg[]>([
    { id: 0, role: 'isi', text: OPENING, link: { href: '/map', label: 'Open the territory map' } },
  ]);
  const [chips, setChips] = useState<string[]>(OPENING_CHIPS);
  const [input, setInput] = useState('');
  const [busy, setBusy] = useState(false);
  const [leadId, setLeadId] = useState<string | undefined>(undefined);
  const [provider, setProvider] = useState('deterministic');

  const endRef = useRef<HTMLDivElement>(null);
  const idRef = useRef(1);
  const bootRef = useRef(false);

  useEffect(() => {
    endRef.current?.scrollIntoView({ behavior: 'smooth', block: 'end' });
  }, [messages, busy]);

  const send = async (text: string, activeLead?: string) => {
    const trimmed = text.trim();
    if (!trimmed || busy) return;

    setMessages((prev) => [...prev, { id: idRef.current++, role: 'user', text: trimmed }]);
    setInput('');
    setBusy(true);

    try {
      const res = await fetch('/api/trinity', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ message: trimmed, leadId: activeLead ?? leadId }),
      });
      const data: Reply = await res.json();

      const meta: RunMeta | undefined = data.run
        ? {
            pattern: data.run.pattern,
            agents: data.run.agents.map((a) => a.agent),
            authorized: data.run.outcomes.filter((o) => o.ok).length,
            refused: data.run.outcomes.filter((o) => !o.ok).length,
          }
        : undefined;

      setMessages((prev) => [
        ...prev,
        { id: idRef.current++, role: 'isi', text: data.reply, link: data.link, receipt: data.receipt, meta },
      ]);
      if (Array.isArray(data.chips) && data.chips.length) setChips(data.chips);
      if (data.provider) setProvider(data.provider);
    } catch {
      setMessages((prev) => [
        ...prev,
        {
          id: idRef.current++,
          role: 'isi',
          text: 'The Trinity link dropped mid-run. Send that again and the orchestrator will re-route it.',
        },
      ]);
    } finally {
      setBusy(false);
    }
  };

  const loadBrief = async (id: string) => {
    setLeadId(id);
    const lead = getLead(id);
    if (!lead) return;

    setBusy(true);
    try {
      const res = await fetch('/api/trinity', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ message: 'brief', leadId: id }),
      });
      const data: Reply = await res.json();
      setMessages((prev) => [
        ...prev,
        {
          id: idRef.current++,
          role: 'isi',
          text: `Account handed over from the territory map.\n\n${data.reply}`,
          link: data.link,
          receipt: data.receipt,
          meta: data.run
            ? {
                pattern: data.run.pattern,
                agents: data.run.agents.map((a) => a.agent),
                authorized: data.run.outcomes.filter((o) => o.ok).length,
                refused: data.run.outcomes.filter((o) => !o.ok).length,
              }
            : undefined,
        },
      ]);
      if (data.chips?.length) setChips(data.chips);
    } catch {
      setMessages((prev) => [
        ...prev,
        { id: idRef.current++, role: 'isi', text: `Could not pull the brief for ${lead.company}.` },
      ]);
    } finally {
      setBusy(false);
    }
  };

  useEffect(() => {
    if (bootRef.current) return;
    bootRef.current = true;

    const params = new URLSearchParams(window.location.search);
    const id = params.get('lead');
    if (id && getLead(id)) void loadBrief(id);
  }, []);

  const onSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    void send(input);
  };

  return (
    <section className="panel chat" aria-label="ISI Trinity chatbot">
      <div className="panel-head">
        <h2 className="panel-title">ISI · trinity channel</h2>
        <span className="tag">{provider === 'deterministic' ? 'deterministic brain' : provider}</span>
      </div>

      <div className="chat-body">
        {messages.map((m) => (
          <div key={m.id} className={m.role === 'user' ? 'msg user' : 'msg'}>
            <span className="msg-who">{m.role === 'user' ? 'you' : 'isi'}</span>
            <div className="bubble">{m.text}</div>

            {m.meta ? (
              <div className="run-strip">
                <span className="pill pattern">{m.meta.pattern}</span>
                {m.meta.agents.map((agent) => (
                  <span className="pill" key={agent}>
                    {agent}
                  </span>
                ))}
                <span className={m.meta.refused > 0 ? 'pill refused' : 'pill ok'}>
                  kernel {m.meta.authorized} authorized · {m.meta.refused} refused
                </span>
              </div>
            ) : null}

            {m.receipt ? (
              <span className="chat-receipt">
                COS · epoch {m.receipt.epoch} · receipt {m.receipt.hash.slice(0, 16)}…
              </span>
            ) : null}

            {m.link ? (
              <Link href={m.link.href} className="msg-link">
                {m.link.label} →
              </Link>
            ) : null}
          </div>
        ))}
        <div ref={endRef} />
      </div>

      {busy ? <div className="typing">trinity is working the request…</div> : null}

      <div className="chips">
        {chips.map((chip) => (
          <button key={chip} type="button" className="chip" onClick={() => void send(chip)} disabled={busy}>
            {chip}
          </button>
        ))}
      </div>

      <form className="composer" onSubmit={onSubmit}>
        <input
          value={input}
          onChange={(e) => setInput(e.target.value)}
          placeholder="Ask, decide, or hand Trinity a task…"
          aria-label="Message ISI Trinity"
        />
        <button className="send" type="submit" disabled={busy || !input.trim()}>
          Send
        </button>
      </form>
    </section>
  );
}
