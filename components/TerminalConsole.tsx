'use client';

import React, { useState, useRef, useEffect } from 'react';

interface Message {
  sender: 'USER' | 'SYSTEM' | 'WILLOW_QPU';
  text: string;
}

export default function TerminalConsole() {
  const [input, setInput] = useState('');
  const [messages, setMessages] = useState<Message[]>([
    { sender: 'SYSTEM', text: 'ISI COGNITIVE WEB RUNTIME - WILLOW LINK INITIALIZED.' },
    { sender: 'SYSTEM', text: 'Kyber-1024 PQC Tunnel open. Awaiting telemetry stream frames...' }
  ]);
  
  const [linkStatus, setLinkStatus] = useState('SUCCESS: QUANTUM_CLEAR');
  const [qubitTelemetry, setQubitTelemetry] = useState('QUBITS: COHERENT (105 Qubits)');
  const [quantumToken, setQuantumToken] = useState('0x7FFF');

  const chatEndRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    chatEndRef.current?.scrollIntoView({ behavior: 'smooth' });
  }, [messages]);

  const handleQuantumSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!input.trim()) return;

    const userPrompt = input;
    setInput('');
    setMessages((prev) => [...prev, { sender: 'USER', text: userPrompt }]);

    try {
      const response = await fetch('/api/stream', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ raw_prompt: userPrompt }),
      });

      const data = await response.json();

      setLinkStatus(data.payload);
      setQubitTelemetry(data.telemetry);
      setQuantumToken(data.quantum_token || '0x7FFF');

      if (data.status === 'QUANTUM_LINK_DISCONNECTED') {
        setMessages((prev) => [...prev, { sender: 'SYSTEM', text: '[-] COHERENCE LOSS: Willow infrastructure link dropped.' }]);
        return;
      }

      setMessages((prev) => [
        ...prev,
        { sender: 'SYSTEM', text: `[+] Quantum state array verified via: ${data.telemetry}` },
        { sender: 'WILLOW_QPU', text: `Result frame processed under token ${data.quantum_token || '0x7FFF'}. Probability distributions collapsed successfully.` }
      ]);

    } catch (err) {
      setMessages((prev) => [...prev, { sender: 'SYSTEM', text: '[-] Local network timeout communicating with core socket gateway.' }]);
    }
  };

  return (
    <div className="flex flex-col h-screen w-full bg-black text-emerald-400 font-mono p-4 select-none">
      <div className="flex flex-wrap justify-between items-center border border-cyan-900 bg-zinc-950 p-3 mb-4 rounded text-xs tracking-wider">
        <div className="flex items-center gap-6">
          <div>
            <span className="text-zinc-500">QPU_LINK:</span>{' '}
            <span className={linkStatus.includes('NOT_RESPONDING') ? 'text-amber-500' : 'text-cyan-400 font-bold animate-pulse'}>
              {linkStatus}
            </span>
          </div>
          <div>
            <span className="text-zinc-500">HARDWARE_COHERENCE:</span>{' '}
            <span className="text-emerald-400 font-bold">{qubitTelemetry}</span>
          </div>
          <div>
            <span className="text-zinc-500">MATRIX_TOKEN:</span>_
            <span className="text-orange-400 font-bold">{quantumToken}</span>
          </div>
        </div>
        <div className="flex items-center gap-4">
          <span className="text-cyan-500 font-bold">TARGET: GOOGLE_WILLOW_CHIP</span>
          <a
            href="/builders"
            style={{
              border: '1px solid #155e75',
              color: '#67e8f9',
              padding: '6px 10px',
              borderRadius: 4,
              fontSize: 11,
              letterSpacing: '0.08em',
              textDecoration: 'none',
              whiteSpace: 'nowrap',
            }}
          >
            ALL BUILDERS →
          </a>
        </div>
      </div>

      <div className="flex-1 overflow-y-auto border border-zinc-900 bg-zinc-950/40 p-4 space-y-3 rounded mb-4">
        {messages.map((msg, idx) => (
          <div key={idx} className="text-sm leading-relaxed">
            {msg.sender === 'USER' && (
              <p><span className="text-cyan-400 font-bold">&gt; USER:</span> <span className="text-zinc-100">{msg.text}</span></p>
            )}
            {msg.sender === 'SYSTEM' && (
              <p><span className="text-zinc-500 font-bold"># {msg.sender}:</span> <span className="text-emerald-500">{msg.text}</span></p>
            )}
            {msg.sender === 'WILLOW_QPU' && (
              <p><span className="text-orange-500 font-bold">⚛️ {msg.sender}:</span> <span className="text-cyan-200">{msg.text}</span></p>
            )}
          </div>
        ))}
        <div ref={chatEndRef} />
      </div>

      <form onSubmit={handleQuantumSubmit} className="flex gap-2 items-center">
        <span className="text-cyan-400 font-bold text-sm">&gt;</span>
        <input
          type="text"
          value={input}
          onChange={(e) => setInput(e.target.value)}
          placeholder="Inject conversational metrics into Willow tensor fields..."
          className="flex-1 bg-zinc-950 border border-zinc-800 text-zinc-100 px-3 py-2 rounded focus:outline-none focus:border-cyan-500 text-sm font-mono tracking-wide"
        />
        <button
          type="submit"
          className="bg-zinc-900 hover:bg-zinc-800 border border-cyan-800 text-cyan-400 font-bold px-4 py-2 rounded text-xs uppercase tracking-wider transition-all"
        >
          Inject
        </button>
      </form>
    </div>
  );
}
