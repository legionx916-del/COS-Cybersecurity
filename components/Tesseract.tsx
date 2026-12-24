'use client';

import { useCallback, useEffect, useRef, useState } from 'react';
import { useLegionBus } from '@/lib/use-legion-bus';
import {
  EDGES,
  FACE_POLYGONS,
  SANDBOX_META,
  SANDBOX_ORDER,
  VERTICES,
  isSandboxId,
  pointAlongRoute,
  project,
  routeFor,
  type SandboxId,
  type ViewAngles,
} from '@/lib/tesseract-geometry';

const VIEW = 480;
const CENTER = VIEW / 2;
const SCALE = 92;
const PULSE_MS = 2200;
const MAX_PULSES = 24;

interface Pulse {
  id: string;
  at: number;
  source: SandboxId;
  target: SandboxId;
  epoch: number;
}

const FACE_EDGES = EDGES.filter((edge) => edge.kind === 'face');
const BUS_EDGES = EDGES.filter((edge) => edge.kind === 'bus');

function pointsOf(indices: readonly number[], projected: { x: number; y: number }[]): string {
  return indices.map((index) => `${projected[index].x.toFixed(1)},${projected[index].y.toFixed(1)}`).join(' ');
}

export default function Tesseract() {
  const { status, url, retryIn, attempt, join, events, sandboxes, kernel, published, dropped, decision, refusal, lastDispatch, send } =
    useLegionBus();

  const anglesRef = useRef<ViewAngles>({ xw: 0.44, yw: 0.22, yz: 0.04 });
  const draggingRef = useRef(false);
  const pointerRef = useRef({ x: 0, y: 0 });
  const pulseRef = useRef<Pulse[]>([]);
  const seenRef = useRef<Set<string>>(new Set());
  const [clock, setClock] = useState(0);

  const [source, setSource] = useState<SandboxId>('trinity');
  const [target, setTarget] = useState<SandboxId>('inference');
  const [kind, setKind] = useState('review');
  const [text, setText] = useState('deploy the new configuration');

  useEffect(() => {
    let frame = 0;
    let last = 0;
    const loop = (time: number) => {
      if (time - last >= 33) {
        last = time;
        if (!draggingRef.current) {
          anglesRef.current = {
            xw: anglesRef.current.xw + 0.0032,
            yw: anglesRef.current.yw + 0.0016,
            yz: anglesRef.current.yz,
          };
        }
        setClock(time);
      }
      frame = requestAnimationFrame(loop);
    };
    frame = requestAnimationFrame(loop);
    return () => cancelAnimationFrame(frame);
  }, []);

  useEffect(() => {
    if (events.length === 0) return;
    const seen = seenRef.current;
    const now = typeof performance === 'undefined' ? Date.now() : performance.now();
    for (const event of events) {
      if (seen.has(event.event_id)) continue;
      seen.add(event.event_id);
      if (!isSandboxId(event.source) || !isSandboxId(event.target)) continue;
      pulseRef.current.push({
        id: event.event_id,
        at: now,
        source: event.source,
        target: event.target,
        epoch: event.epoch,
      });
    }
    if (pulseRef.current.length > MAX_PULSES) {
      pulseRef.current = pulseRef.current.slice(-MAX_PULSES);
    }
  }, [events]);

  const onPointerDown = useCallback((event: React.PointerEvent<SVGSVGElement>) => {
    draggingRef.current = true;
    pointerRef.current = { x: event.clientX, y: event.clientY };
    if (event.currentTarget.setPointerCapture) {
      event.currentTarget.setPointerCapture(event.pointerId);
    }
  }, []);

  const onPointerMove = useCallback((event: React.PointerEvent<SVGSVGElement>) => {
    if (!draggingRef.current) return;
    const dx = event.clientX - pointerRef.current.x;
    const dy = event.clientY - pointerRef.current.y;
    pointerRef.current = { x: event.clientX, y: event.clientY };
    anglesRef.current = {
      xw: anglesRef.current.xw + dx * 0.008,
      yw: anglesRef.current.yw + dy * 0.006,
      yz: anglesRef.current.yz,
    };
  }, []);

  const onPointerUp = useCallback((event: React.PointerEvent<SVGSVGElement>) => {
    draggingRef.current = false;
    try {
      event.currentTarget.releasePointerCapture(event.pointerId);
    } catch {
      // the pointer was already released by the browser
    }
  }, []);

  const angles = anglesRef.current;
  const projected = VERTICES.map((vertex) => project(vertex.position, angles, SCALE, CENTER, CENTER));
  const joined = join?.joined ?? [];
  const phase = join?.phase ?? 'offline';
  const activePulses = pulseRef.current.filter((pulse) => clock - pulse.at <= PULSE_MS);

  const requestJoin = (sandbox: SandboxId, action: 'join' | 'split') => {
    send({
      type: action,
      sandbox,
      actor: 'operator',
      channel: 'human',
      rationale: `operator ${action} of ${sandbox} from the tesseract console`,
    });
  };

  const requestAll = (action: 'join_all' | 'split_all') => {
    send({
      type: action,
      actor: 'operator',
      channel: 'human',
      rationale: `operator ${action === 'join_all' ? 'fused' : 'split'} every sandbox from the tesseract console`,
    });
  };

  const dispatch = (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    send({
      type: 'dispatch',
      source,
      target,
      kind: kind.trim() || 'message',
      payload: { text },
      actor: 'operator',
      channel: 'human',
    });
  };

  const statusLine =
    status === 'connected'
      ? `connected · ${url}`
      : status === 'connecting'
        ? `connecting · ${url}`
        : `disconnected · retrying in ${retryIn}s (attempt ${attempt})`;

  return (
    <div className="tess-grid">
      <section className="panel tess-stage">
        <div className="panel-head">
          <h2 className="panel-title">Legion tesseract · four faces, one bus</h2>
          <span className={`tag tess-phase ${phase}`}>{phase}</span>
        </div>

        <svg
          className="tess-svg"
          viewBox={`0 0 ${VIEW} ${VIEW}`}
          role="img"
          aria-label="Four-dimensional tesseract with the four sandboxes as faces and the shared bus as gray edges"
          onPointerDown={onPointerDown}
          onPointerMove={onPointerMove}
          onPointerUp={onPointerUp}
          onPointerCancel={onPointerUp}
        >
          <defs>
            <radialGradient id="tess-floor" cx="50%" cy="45%" r="60%">
              <stop offset="0%" stopColor="rgba(0,229,160,0.08)" />
              <stop offset="100%" stopColor="rgba(0,229,160,0)" />
            </radialGradient>
          </defs>

          <circle cx={CENTER} cy={CENTER} r={CENTER - 8} fill="url(#tess-floor)" />

          {SANDBOX_ORDER.map((cell) => {
            const isJoined = joined.includes(cell);
            return (
              <polygon
                key={`face-${cell}`}
                points={pointsOf(FACE_POLYGONS[cell], projected)}
                fill={SANDBOX_META[cell].color}
                fillOpacity={isJoined ? 0.14 : 0.04}
                stroke={SANDBOX_META[cell].color}
                strokeOpacity={isJoined ? 0.85 : 0.3}
                strokeWidth={isJoined ? 1.6 : 1}
                strokeDasharray={isJoined ? undefined : '4 4'}
              />
            );
          })}

          {BUS_EDGES.map((edge) => {
            const a = projected[edge.a];
            const b = projected[edge.b];
            const crossing = activePulses.some((pulse) => {
              const route = routeFor(pulse.source, pulse.target);
              return route ? route.includes(edge.a) && route.includes(edge.b) : false;
            });
            return (
              <line
                key={`bus-${edge.id}`}
                x1={a.x}
                y1={a.y}
                x2={b.x}
                y2={b.y}
                stroke={crossing ? '#9fb6b8' : '#4a6568'}
                strokeOpacity={crossing ? 0.9 : 0.5}
                strokeWidth={crossing ? 1.5 : 1}
              />
            );
          })}

          {FACE_EDGES.map((edge) => {
            const a = projected[edge.a];
            const b = projected[edge.b];
            const cell = VERTICES[edge.a].cell;
            return (
              <line
                key={`face-edge-${edge.id}`}
                x1={a.x}
                y1={a.y}
                x2={b.x}
                y2={b.y}
                stroke={SANDBOX_META[cell].color}
                strokeOpacity={0.55}
                strokeWidth={1.2}
              />
            );
          })}

          {VERTICES.map((vertex) => {
            const point = projected[vertex.index];
            return (
              <circle
                key={`vertex-${vertex.index}`}
                cx={point.x}
                cy={point.y}
                r={1.9}
                fill={SANDBOX_META[vertex.cell].color}
                fillOpacity={0.75}
              />
            );
          })}

          {SANDBOX_ORDER.map((cell) => {
            const face = FACE_POLYGONS[cell].map((index) => projected[index]);
            const cx = face.reduce((sum, point) => sum + point.x, 0) / face.length;
            const cy = face.reduce((sum, point) => sum + point.y, 0) / face.length;
            const isJoined = joined.includes(cell);
            return (
              <text
                key={`label-${cell}`}
                x={cx}
                y={cy}
                textAnchor="middle"
                className="tess-face-label"
                fill={SANDBOX_META[cell].color}
                fillOpacity={isJoined ? 1 : 0.65}
              >
                {SANDBOX_META[cell].label}
              </text>
            );
          })}

          {activePulses.map((pulse) => {
            const route = routeFor(pulse.source, pulse.target);
            if (!route) return null;
            const progress = Math.min(1, Math.max(0, (clock - pulse.at) / PULSE_MS));
            const point = pointAlongRoute(route, progress, angles, SCALE, CENTER, CENTER);
            const radius = 4.4 - Math.min(1.8, point.depth * 0.9);
            return (
              <g key={`pulse-${pulse.id}`}>
                <circle cx={point.x} cy={point.y} r={radius * 2.4} fill={SANDBOX_META[pulse.source].color} fillOpacity={0.12} />
                <circle cx={point.x} cy={point.y} r={radius} fill={SANDBOX_META[pulse.source].color} />
              </g>
            );
          })}
        </svg>

        <div className="tess-legend">
          {SANDBOX_ORDER.map((cell) => (
            <span key={`legend-${cell}`} className="tess-legend-item">
              <span className="tess-swatch" style={{ background: SANDBOX_META[cell].color }} />
              {SANDBOX_META[cell].label}
              <em>{joined.includes(cell) ? 'joined' : 'separate'}</em>
            </span>
          ))}
          <span className="tess-legend-item">
            <span className="tess-swatch bus" />
            shared bus
            <em>gray</em>
          </span>
        </div>

        <p className="tess-status" aria-live="polite">
          <span className={`tess-dot ${status}`} />
          {statusLine}
          {dropped > 0 ? ` · ${dropped} out-of-order event${dropped === 1 ? '' : 's'} dropped` : ''}
        </p>

        <p className="tess-note">
          {events.length === 0
            ? 'idle · no crossing has happened since this client connected, so no dot is drawn'
            : `${events.length} crossing event${events.length === 1 ? '' : 's'} on the bus · epoch ${events[events.length - 1].epoch}`}
        </p>
      </section>

      <aside className="tess-side">
        <section className="panel">
          <div className="panel-head">
            <h2 className="panel-title">kernel · join authority</h2>
            <span className="tag">{phase}</span>
          </div>
          <div className="tess-block">
            <div className="kv">
              <span>revision</span>
              <span>{join?.revision ?? 0}</span>
            </div>
            <div className="kv">
              <span>decision epoch</span>
              <span>{join?.epoch ?? 0}</span>
            </div>
            <div className="kv">
              <span>decided by</span>
              <span>{join?.decided_by ?? 'genesis'}</span>
            </div>
            <div className="kv">
              <span>kernel key</span>
              <span>{kernel?.key_fingerprint ?? 'not connected'}</span>
            </div>
            <div className="kv">
              <span>constitution</span>
              <span>{kernel ? kernel.constitution.version : 'not connected'}</span>
            </div>
            <div className="kv">
              <span>published events</span>
              <span>{published}</span>
            </div>
          </div>

          <div className="tess-block">
            {SANDBOX_ORDER.map((cell) => {
              const isJoined = joined.includes(cell);
              return (
                <div className="tess-row" key={`row-${cell}`}>
                  <div className="tess-row-name">
                    <span className="tess-swatch" style={{ background: SANDBOX_META[cell].color }} />
                    {SANDBOX_META[cell].label}
                    <small>{SANDBOX_META[cell].role}</small>
                  </div>
                  <button
                    type="button"
                    className="btn"
                    disabled={status !== 'connected'}
                    onClick={() => requestJoin(cell, isJoined ? 'split' : 'join')}
                  >
                    {isJoined ? 'split' : 'join'}
                  </button>
                </div>
              );
            })}
          </div>

          <div className="tess-block tess-actions">
            <button type="button" className="btn primary" disabled={status !== 'connected'} onClick={() => requestAll('join_all')}>
              Fuse all four
            </button>
            <button type="button" className="btn" disabled={status !== 'connected'} onClick={() => requestAll('split_all')}>
              Split all four
            </button>
          </div>

          {decision ? (
            <div className={`tess-verdict ${decision.allow ? 'pass' : 'fail'}`}>
              <div className="tess-verdict-head">
                <span>{decision.allow ? 'kernel allowed' : 'kernel refused'}</span>
                <span>
                  {decision.action} · {decision.sandbox}
                </span>
              </div>
              <p>{decision.reason}</p>
              <p className="hash">
                {decision.code} · {decision.decision_id} · sig {decision.signature.slice(0, 16)}…
              </p>
            </div>
          ) : null}

          {refusal ? (
            <div className="tess-verdict fail">
              <div className="tess-verdict-head">
                <span>last refusal</span>
                <span>{refusal.code}</span>
              </div>
              <p>{refusal.message}</p>
            </div>
          ) : null}
        </section>

        <section className="panel">
          <div className="panel-head">
            <h2 className="panel-title">cross the bus</h2>
            <span className="tag">real dispatch</span>
          </div>
          <form className="tess-form" onSubmit={dispatch}>
            <label>
              from
              <select value={source} onChange={(event) => setSource(event.target.value as SandboxId)}>
                {SANDBOX_ORDER.map((cell) => (
                  <option key={`from-${cell}`} value={cell}>
                    {SANDBOX_META[cell].label}
                  </option>
                ))}
              </select>
            </label>
            <label>
              to
              <select value={target} onChange={(event) => setTarget(event.target.value as SandboxId)}>
                {SANDBOX_ORDER.map((cell) => (
                  <option key={`to-${cell}`} value={cell}>
                    {SANDBOX_META[cell].label}
                  </option>
                ))}
              </select>
            </label>
            <label className="wide">
              event type
              <input value={kind} onChange={(event) => setKind(event.target.value)} maxLength={48} />
            </label>
            <label className="wide">
              payload text
              <textarea value={text} onChange={(event) => setText(event.target.value)} rows={3} maxLength={2000} />
            </label>
            <button type="submit" className="btn primary" disabled={status !== 'connected' || source === target}>
              Dispatch
            </button>
          </form>
          <p className="tess-note">
            {source === target
              ? 'a sandbox cannot dispatch to itself; pick two different faces'
              : 'the crossing is refused unless both faces are joined. The kernel decides that, not this form.'}
          </p>
        </section>

        <section className="panel">
          <div className="panel-head">
            <h2 className="panel-title">bus log</h2>
            <span className="tag">{sandboxes.length} sandboxes</span>
          </div>
          <div className="tess-log">
            {events.length === 0 ? (
              <p className="tess-empty">no events received. Nothing is simulated here, so nothing is shown.</p>
            ) : (
              events
                .slice(-8)
                .reverse()
                .map((event) => (
                  <div className="tess-event" key={event.event_id}>
                    <span className="tess-event-epoch">{event.epoch}</span>
                    <div>
                      <div className="tess-event-route">
                        {event.source} → {event.target}
                      </div>
                      <div className="tess-event-meta">
                        {event.kind} · {new Date(event.timestamp * 1000).toLocaleTimeString()} · {event.payload_sha256.slice(0, 12)}…
                      </div>
                    </div>
                  </div>
                ))
            )}
          </div>
          {lastDispatch ? (
            <p className="tess-note">
              last target reply: {JSON.stringify(lastDispatch.result).slice(0, 160)}
              {JSON.stringify(lastDispatch.result).length > 160 ? '…' : ''}
            </p>
          ) : null}
        </section>
      </aside>
    </div>
  );
}
