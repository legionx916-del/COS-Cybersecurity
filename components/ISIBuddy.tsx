'use client';

import Link from 'next/link';
import { useCallback, useEffect, useRef, useState } from 'react';

/**
 * The ISI buddy.
 *
 * A draggable companion that floats over every screen. It is the face of the three engines: the chat
 * behind it routes to the same Trinity endpoint as the main interface, and every reply carries the
 * kernel's decision or the reason for refusal. It survives navigation, remembers where it was put,
 * and never leaves the device to ask who it is talking to.
 */

interface Message {
  id: number;
  role: 'isi' | 'you';
  text: string;
  meta?: string;
}

const OPENING: Message = {
  id: 0,
  role: 'isi',
  text: 'ISI here. CrewAI runs the work, AutoGen negotiates the hard calls, Swarm answers comparisons. Nothing executes without the kernel. What do you need?',
};

const CHIPS = ['What is the job?', 'Which offer first?', 'Open the launcher'];

const POSITION_KEY = 'isi.buddy.position';

interface Position {
  x: number;
  y: number;
}

export default function ISIBuddy() {
  const [open, setOpen] = useState(false);
  const [messages, setMessages] = useState<Message[]>([OPENING]);
  const [input, setInput] = useState('');
  const [busy, setBusy] = useState(false);
  const [engine, setEngine] = useState('deterministic');
  const [position, setPosition] = useState<Position | null>(null);
  const [dragging, setDragging] = useState(false);

  const idRef = useRef(1);
  const suppressClick = useRef(false);
  const dragRef = useRef<{ startX: number; startY: number; originX: number; originY: number; moved: boolean } | null>(
    null,
  );
  const scroller = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    try {
      const raw = window.localStorage.getItem(POSITION_KEY);
      if (raw) {
        const parsed = JSON.parse(raw) as Position;
        if (typeof parsed.x === 'number' && typeof parsed.y === 'number') setPosition(parsed);
      }
    } catch {
      // a fresh position is fine
    }
  }, []);

  useEffect(() => {
    fetch('/api/providers', { cache: 'no-store' })
      .then((res) => res.json())
      .then((data: { provider?: string }) => setEngine(data.provider || 'deterministic'))
      .catch(() => setEngine('deterministic'));
  }, []);

  useEffect(() => {
    if (scroller.current) scroller.current.scrollTop = scroller.current.scrollHeight;
  }, [messages, open]);

  const clamp = (x: number, y: number): Position => {
    const size = 56;
    const maxX = Math.max(8, window.innerWidth - size - 10);
    const maxY = Math.max(8, window.innerHeight - size - 10);
    return { x: Math.min(Math.max(8, x), maxX), y: Math.min(Math.max(8, y), maxY) };
  };

  const onPointerDown = (event: React.PointerEvent<HTMLButtonElement>) => {
    const base = position ?? {
      x: window.innerWidth - 76,
      y: window.innerHeight - 96,
    };
    dragRef.current = { startX: event.clientX, startY: event.clientY, originX: base.x, originY: base.y, moved: false };
    setDragging(true);
    event.currentTarget.setPointerCapture(event.pointerId);
  };

  const onPointerMove = (event: React.PointerEvent<HTMLButtonElement>) => {
    const drag = dragRef.current;
    if (!drag) return;
    const dx = event.clientX - drag.startX;
    const dy = event.clientY - drag.startY;
    if (Math.abs(dx) > 3 || Math.abs(dy) > 3) drag.moved = true;
    setPosition(clamp(drag.originX + dx, drag.originY + dy));
  };

  const onPointerUp = (event: React.PointerEvent<HTMLButtonElement>) => {
    const drag = dragRef.current;
    dragRef.current = null;
    setDragging(false);
    if (event.currentTarget.hasPointerCapture(event.pointerId)) {
      event.currentTarget.releasePointerCapture(event.pointerId);
    }
    if (position) {
      try {
        window.localStorage.setItem(POSITION_KEY, JSON.stringify(position));
      } catch {
        // position is a convenience, not a requirement
      }
    }
    // A drag must not also count as a tap. The click handler below opens the panel for both a tap
    // and a keyboard activation (Enter / Space), which a pointerup-only handler would miss.
    suppressClick.current = Boolean(drag?.moved);
  };

  const send = useCallback(
    async (text: string) => {
      const trimmed = text.trim();
      if (!trimmed || busy) return;

      setMessages((prev) => [...prev, { id: idRef.current++, role: 'you', text: trimmed }]);
      setInput('');
      setBusy(true);

      try {
        const res = await fetch('/api/trinity', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ message: trimmed }),
        });
        const data = await res.json();

        const authorised = data?.run?.outcomes?.filter((o: { ok: boolean }) => o.ok).length ?? 0;
        const refused = (data?.run?.outcomes?.length ?? 0) - authorised;
        const meta = data?.run
          ? `${data.run.pattern} · ${authorised} authorized · ${refused} refused · ${data.provider}`
          : undefined;

        setMessages((prev) => [
          ...prev,
          { id: idRef.current++, role: 'isi', text: data.reply || 'No reply came back.', meta },
        ]);
        if (data.provider) setEngine(data.provider);
      } catch {
        setMessages((prev) => [
          ...prev,
          { id: idRef.current++, role: 'isi', text: 'I could not reach the local endpoint. The engines are still here.' },
        ]);
      } finally {
        setBusy(false);
      }
    },
    [busy],
  );

  const style = position
    ? { left: position.x, top: position.y }
    : { right: 20, bottom: 84 };

  return (
    <>
      {open ? (
        <section className="buddy-panel" aria-label="ISI chat">
          <header className="buddy-head">
            <span className="buddy-title">ISI</span>
            <span className="buddy-engine">{engine}</span>
            <button type="button" className="buddy-close" onClick={() => setOpen(false)} aria-label="Close ISI">
              ×
            </button>
          </header>

          <div className="buddy-scroll" ref={scroller}>
            {messages.map((message) => (
              <div key={message.id} className={message.role === 'you' ? 'buddy-msg you' : 'buddy-msg isi'}>
                <p>{message.text}</p>
                {message.meta ? <span className="buddy-meta">{message.meta}</span> : null}
              </div>
            ))}
            {busy ? <div className="buddy-msg isi"><p>Working…</p></div> : null}
          </div>

          <div className="buddy-chips">
            {CHIPS.map((chip) => (
              <button key={chip} type="button" className="buddy-chip" onClick={() => void send(chip)}>
                {chip}
              </button>
            ))}
          </div>

          <form
            className="buddy-input"
            onSubmit={(event) => {
              event.preventDefault();
              void send(input);
            }}
          >
            <input
              value={input}
              onChange={(event) => setInput(event.target.value)}
              placeholder="Ask ISI"
              aria-label="Message ISI"
            />
            <button type="submit" disabled={busy}>
              Send
            </button>
          </form>

          <footer className="buddy-foot">
            <Link href="/launcher">Launcher</Link>
            <Link href="/cos">Kernel</Link>
            <Link href="/map">Accounts</Link>
          </footer>
        </section>
      ) : null}

      <button
        type="button"
        className={dragging ? 'buddy dragging' : 'buddy'}
        style={style}
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onPointerUp={onPointerUp}
        onPointerCancel={onPointerUp}
        onClick={() => {
          if (suppressClick.current) {
            suppressClick.current = false;
            return;
          }
          setOpen((value) => !value);
        }}
        aria-label={open ? 'Collapse ISI' : 'Open ISI'}
        aria-expanded={open}
      >
        <span className="buddy-face">
          <span className="buddy-eye" />
          <span className="buddy-eye" />
        </span>
        <span className="buddy-name">ISI</span>
      </button>
    </>
  );
}
