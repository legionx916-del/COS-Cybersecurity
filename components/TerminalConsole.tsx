'use client';

import Link from 'next/link';
import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';

interface Message {
  sender: 'USER' | 'SYSTEM' | 'QVM';
  text: string;
}

interface Probe {
  status: string;
  version?: string | null;
  policy?: string | null;
  capability?: string;
  detail?: string;
}

interface Simulation {
  status: string;
  cos_version?: string;
  module?: string;
  device?: { architecture: string };
  circuit?: string;
  counts?: Record<string, number>;
  shots?: number;
  seed?: number;
  capability?: string;
  detail?: string;
}

const INITIAL_MESSAGES: Message[] = [
  { sender: 'SYSTEM', text: 'COS operator console attached.' },
  { sender: 'SYSTEM', text: 'Probing the cos-qvm engine...' },
];

export default function TerminalConsole() {
  const [input, setInput] = useState('');
  const [messages, setMessages] = useState<Message[]>(INITIAL_MESSAGES);
  const [probe, setProbe] = useState<Probe | null>(null);
  const [simulation, setSimulation] = useState<Simulation | null>(null);
  const [busy, setBusy] = useState(false);

  const chatEndRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    chatEndRef.current?.scrollIntoView({ behavior: 'smooth' });
  }, [messages]);

  useEffect(() => {
    let cancelled = false;

    fetch('/api/stream')
      .then((res) => res.json())
      .then((data: Probe) => {
        if (cancelled) return;
        setProbe(data);
        setMessages((prev) => [
          ...prev,
          data.status === 'QVM_READY'
            ? { sender: 'SYSTEM', text: `cos-qvm ${data.version ?? '(unknown version)'} ready. Engine mode: exact statevector simulation.` }
            : { sender: 'SYSTEM', text: `[blocked] cos-qvm unavailable: ${data.detail ?? 'unknown error'}` },
        ]);
      })
      .catch(() => {
        if (cancelled) return;
        setProbe({ status: 'QVM_UNAVAILABLE', detail: 'console could not reach /api/stream' });
        setMessages((prev) => [
          ...prev,
          { sender: 'SYSTEM', text: '[blocked] console could not reach /api/stream.' },
        ]);
      });

    return () => {
      cancelled = true;
    };
  }, []);

  const handleSubmit = useCallback(
    async (event: React.FormEvent) => {
      event.preventDefault();
      if (!input.trim() || busy) return;

      const userPrompt = input;
      setInput('');
      setBusy(true);
      setMessages((prev) => [...prev, { sender: 'USER', text: userPrompt }]);

      try {
        const response = await fetch('/api/stream', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ raw_prompt: userPrompt }),
        });

        const data: Simulation = await response.json();
        setSimulation(data);

        if (!response.ok || data.status !== 'QVM_SIMULATION_OK') {
          setMessages((prev) => [
            ...prev,
            { sender: 'SYSTEM', text: `[blocked] ${data.status}: ${data.detail ?? 'engine returned no detail'}` },
          ]);
          return;
        }

        const shots = data.shots ?? 0;
        const outcomes = Object.entries(data.counts ?? {})
          .sort((a, b) => b[1] - a[1])
          .map(([state, count]) => `${state}=${count} (${((count / Math.max(shots, 1)) * 100).toFixed(1)}%)`)
          .join('  ');

        setMessages((prev) => [
          ...prev,
          {
            sender: 'SYSTEM',
            text: `Executed ${data.circuit ?? 'circuit'} on cos-qvm ${data.cos_version ?? ''} [${data.device?.architecture ?? 'unknown arch'}], seed ${data.seed}, ${shots} shots.`,
          },
          { sender: 'QVM', text: `Measurement distribution: ${outcomes}` },
        ]);
      } catch (error) {
        setMessages((prev) => [
          ...prev,
          { sender: 'SYSTEM', text: `[blocked] request failed: ${(error as Error).message}` },
        ]);
      } finally {
        setBusy(false);
      }
    },
    [busy, input],
  );

  const distribution = useMemo(() => {
    if (!simulation?.counts) return [];
    const total = simulation.shots || 1;
    return Object.entries(simulation.counts)
      .sort((a, b) => b[1] - a[1])
      .map(([state, count]) => ({
        state,
        count,
        percent: (count / total) * 100,
      }));
  }, [simulation]);

  const engineReady = probe?.status === 'QVM_READY';

  return (
    <div className="flex flex-col min-h-dvh w-full bg-black text-emerald-400 font-mono p-4 gap-3 select-none">
      <div className="flex shrink-0 flex-wrap justify-between items-center gap-4 border border-cyan-900 bg-zinc-950 p-3 rounded text-xs tracking-wider">
        <div className="flex flex-wrap items-center gap-6">
          <div>
            <span className="text-zinc-500">ENGINE:</span>{' '}
            <span className={engineReady ? 'text-cyan-400 font-bold' : 'text-amber-500 font-bold'}>
              {engineReady ? `cos-qvm ${probe?.version ?? ''}` : 'UNAVAILABLE'}
            </span>
          </div>
          <div>
            <span className="text-zinc-500">MODE:</span>{' '}
            <span className="text-emerald-400 font-bold">STATEVECTOR SIMULATION</span>
          </div>
          <div>
            <span className="text-zinc-500">ARCH:</span>{' '}
            <span className="text-zinc-300 font-bold">{simulation?.device?.architecture ?? '—'}</span>
          </div>
          <div>
            <span className="text-zinc-500">LAST_SEED:</span>{' '}
            <span className="text-orange-400 font-bold">{simulation?.seed ?? '—'}</span>
          </div>
        </div>
        <div className="flex items-center gap-4">
          <Link
            href="/connect"
            className="text-cyan-500 hover:text-cyan-300 font-bold uppercase tracking-wider"
          >
            AI connections →
          </Link>
          <Link
            href="/partnership"
            className="text-emerald-500 hover:text-emerald-300 font-bold uppercase tracking-wider"
          >
            Partnerships →
          </Link>
          <Link
            href="/business-development"
            className="text-cyan-400 hover:text-cyan-200 font-bold uppercase tracking-wider"
          >
            BD intelligence →
          </Link>
          <div className="text-cyan-600 font-bold">
            {engineReady ? `POLICY ${probe?.policy ?? '—'}` : 'NO ENGINE BINARY'}
          </div>
        </div>
      </div>

      <div className="flex-1 min-h-0 overflow-y-auto border border-zinc-900 bg-zinc-950/40 p-4 space-y-3 rounded">
        {messages.map((msg, idx) => (
          <div key={idx} className="text-sm leading-relaxed">
            {msg.sender === 'USER' && (
              <p>
                <span className="text-cyan-400 font-bold">&gt; USER:</span>{' '}
                <span className="text-zinc-100">{msg.text}</span>
              </p>
            )}
            {msg.sender === 'SYSTEM' && (
              <p>
                <span className="text-zinc-500 font-bold"># SYSTEM:</span>{' '}
                <span className="text-emerald-500">{msg.text}</span>
              </p>
            )}
            {msg.sender === 'QVM' && (
              <p>
                <span className="text-orange-500 font-bold">⚛ QVM:</span>{' '}
                <span className="text-cyan-200">{msg.text}</span>
              </p>
            )}
          </div>
        ))}
        <div ref={chatEndRef} />
      </div>

      {distribution.length > 0 && (
        <div className="shrink-0 border border-zinc-900 bg-zinc-950/60 p-3 rounded">
          <div className="text-[11px] uppercase tracking-widest text-zinc-500 mb-2">
            {simulation?.circuit ?? 'circuit'} · {simulation?.shots ?? 0} shots · seed {simulation?.seed}
          </div>
          <div className="space-y-1">
            {distribution.map((row) => (
              <div key={row.state} className="flex items-center gap-3 text-xs">
                <span className="text-orange-400 font-bold w-12">{row.state}</span>
                <div className="flex-1 h-2 bg-zinc-900 rounded overflow-hidden">
                  <div className="h-full bg-cyan-600" style={{ width: `${row.percent}%` }} />
                </div>
                <span className="text-zinc-400 w-24 text-right">
                  {row.count} · {row.percent.toFixed(1)}%
                </span>
              </div>
            ))}
          </div>
        </div>
      )}

      <form onSubmit={handleSubmit} className="flex shrink-0 gap-2 items-center">
        <span className="text-cyan-400 font-bold text-sm">&gt;</span>
        <input
          type="text"
          value={input}
          onChange={(e) => setInput(e.target.value)}
          placeholder="Submit a prompt to seed a reproducible cos-qvm run..."
          aria-label="Prompt"
          className="flex-1 bg-zinc-950 border border-zinc-800 text-zinc-100 px-3 py-2 rounded focus:outline-none focus:border-cyan-500 text-sm font-mono tracking-wide"
        />
        <button
          type="submit"
          disabled={busy || !engineReady}
          className="bg-zinc-900 hover:bg-zinc-800 disabled:opacity-40 disabled:cursor-not-allowed border border-cyan-800 text-cyan-400 font-bold px-4 py-2 rounded text-xs uppercase tracking-wider transition-all"
        >
          {busy ? 'Running' : 'Execute'}
        </button>
      </form>

      <p className="shrink-0 text-[11px] leading-relaxed text-zinc-600">
        Deterministic classical statevector simulation executed by the local cos-qvm binary. No QPU or
        quantum hardware is attached; results are exact amplitudes sampled with a seeded PRNG.
      </p>
    </div>
  );
}
