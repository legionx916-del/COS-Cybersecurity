'use client';

import { useCallback, useEffect, useRef, useState } from 'react';
import AvatarStage from '@/components/AvatarStage';
import { api, ApiError } from '@/lib/client';
import { DEFAULT_AVATAR, type AvatarMood, type AvatarState } from '@/lib/avatar';

interface Props {
  workspace: string;
  mood?: AvatarMood;
}

const SUGGESTIONS = [
  'Turn into a silver android with glowing blue eyes',
  'Float smoothly and add energy particles',
  'Make it a liquid holographic orb',
  'Redesign yourself completely',
];

export default function AvatarStudio({ workspace, mood = 'idle' }: Props) {
  const [state, setState] = useState<AvatarState | null>(null);
  const [open, setOpen] = useState(false);
  const [prompt, setPrompt] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [offset, setOffset] = useState({ x: 0, y: 0 });
  const drag = useRef<{ x: number; y: number; ox: number; oy: number } | null>(null);

  const load = useCallback(async () => {
    if (!workspace) return;
    try {
      const data = await api<AvatarState>(`workspaces/${workspace}/avatar`);
      setState(data);
      setError(null);
    } catch (err) {
      setError(err instanceof ApiError && err.status === 403 ? 'Your role cannot view this workspace companion.' : (err as Error).message);
    }
  }, [workspace]);

  useEffect(() => {
    setState(null);
    setNotice(null);
    void load();
  }, [load]);

  async function design(text?: string) {
    const value = (text ?? prompt).trim();
    if (!value || busy) return;
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const data = await api<AvatarState & { result?: { applied: boolean; reason?: string } }>(`workspaces/${workspace}/avatar/design`, {
        method: 'POST',
        body: JSON.stringify({ prompt: value }),
      });
      setState({ ...data });
      setPrompt('');
      if (data.result?.applied) {
        setNotice(`Applied ${data.changes?.length ?? 0} change${(data.changes?.length ?? 0) === 1 ? '' : 's'} as revision ${data.current}.`);
      } else {
        setNotice(data.decision?.reason || data.result?.reason || 'Nothing was changed.');
      }
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  async function restore(revision: number) {
    if (busy) return;
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const data = await api<AvatarState>(`workspaces/${workspace}/avatar/restore`, {
        method: 'POST',
        body: JSON.stringify({ revision }),
      });
      setState({ ...data });
      setNotice(`Restored revision ${revision} as revision ${data.current}.`);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  async function saveSpec(patch: Partial<NonNullable<AvatarState>['spec']>) {
    if (!state || busy) return;
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const data = await api<AvatarState>(`workspaces/${workspace}/avatar`, {
        method: 'PUT',
        body: JSON.stringify({ spec: { ...state.spec, ...patch } }),
      });
      setState({ ...data });
      setNotice('Saved as a new revision.');
    } catch (err) {
      setError(err instanceof ApiError && err.status === 403 ? 'Saving a manual configuration needs write permission.' : (err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  function startDrag(event: React.PointerEvent) {
    drag.current = { x: event.clientX, y: event.clientY, ox: offset.x, oy: offset.y };
    (event.target as HTMLElement).setPointerCapture(event.pointerId);
  }
  function moveDrag(event: React.PointerEvent) {
    if (!drag.current) return;
    setOffset({ x: drag.current.ox + event.clientX - drag.current.x, y: drag.current.oy + event.clientY - drag.current.y });
  }
  function endDrag() {
    drag.current = null;
  }

  const spec = state?.spec ?? DEFAULT_AVATAR;
  const assets = state?.engine.assets;
  const unsupported = assets && !assets.generation;

  return (
    <div
      className="fixed bottom-4 right-4 z-40"
      style={{ transform: `translate(${offset.x}px, ${offset.y}px)` }}
      data-avatar-studio={open ? 'open' : 'collapsed'}
    >
      {!open ? (
        <div className="flex items-center gap-2 rounded-xl border border-emerald-500/20 bg-zinc-950/90 p-1.5 shadow-[0_0_40px_rgba(16,185,129,0.10)] backdrop-blur">
          <AvatarStage spec={spec} mood={mood} compact className="h-24 w-24 rounded-lg bg-black" />
          <div className="pr-1">
            <p className="text-[10px] uppercase tracking-[0.18em] text-zinc-500">Buddy</p>
            <p className="max-w-[110px] truncate text-[11px] text-zinc-300">{state?.spec.form ?? 'loading'}</p>
            <button
              onClick={() => setOpen(true)}
              className="mt-1 rounded border border-emerald-500/40 px-2 py-0.5 text-[10px] text-emerald-300 hover:bg-emerald-500/10"
            >
              Customize
            </button>
          </div>
        </div>
      ) : (
        <div className="max-h-[82dvh] w-[min(380px,calc(100vw-2rem))] overflow-y-auto rounded-xl border border-zinc-700 bg-zinc-950/95 shadow-2xl backdrop-blur">
          <div
            className="flex items-center justify-between border-b border-zinc-800 px-3 py-2"
            onPointerDown={startDrag}
            onPointerMove={moveDrag}
            onPointerUp={endDrag}
            style={{ touchAction: 'none', cursor: 'grab' }}
          >
            <div>
              <h2 className="text-xs font-semibold text-zinc-100">3D companion studio</h2>
              <p className="text-[10px] text-zinc-500">
                {state?.engine.name ?? 'three.js'} · {state?.engine.webgl ? 'WebGL' : 'starting'} · {state?.current ? `revision ${state.current}` : 'loading'}
              </p>
            </div>
            <button onClick={() => setOpen(false)} className="rounded border border-zinc-700 px-2 py-1 text-[10px] text-zinc-300 hover:border-zinc-500">
              Minimize
            </button>
          </div>

          <div className="relative">
            <AvatarStage spec={spec} mood={mood} className="h-52 w-full bg-gradient-to-b from-zinc-900/40 to-black" />
            <div className="pointer-events-none absolute left-2 bottom-2 flex flex-wrap gap-1">
              <span className="rounded bg-black/70 px-1.5 py-0.5 text-[9px] uppercase tracking-wider text-emerald-300">{spec.form}</span>
              <span className="rounded bg-black/70 px-1.5 py-0.5 text-[9px] uppercase tracking-wider text-zinc-400">{spec.quality}</span>
              {mood !== 'idle' && <span className="rounded bg-black/70 px-1.5 py-0.5 text-[9px] uppercase tracking-wider text-cyan-300">{mood}</span>}
            </div>
          </div>

          <div className="space-y-3 p-3">
            <form
              onSubmit={(event) => {
                event.preventDefault();
                void design();
              }}
            >
              <label htmlFor="avatar-prompt" className="text-[10px] uppercase tracking-wider text-zinc-500">
                Describe your companion
              </label>
              <textarea
                id="avatar-prompt"
                value={prompt}
                onChange={(event) => setPrompt(event.target.value)}
                rows={2}
                placeholder="Make my assistant a silver android with glowing blue eyes and floating energy particles"
                className="mt-1 w-full resize-none rounded border border-zinc-700 bg-black px-2 py-1.5 text-xs text-zinc-100 outline-none focus:border-emerald-500/60"
              />
              <div className="mt-1.5 flex items-center justify-between gap-2">
                <p className="text-[10px] text-zinc-500">Every change is previewed as a new revision. No generated code is executed.</p>
                <button
                  type="submit"
                  disabled={busy || !prompt.trim()}
                  className="rounded bg-emerald-500 px-2.5 py-1 text-[11px] font-semibold text-black hover:bg-emerald-400 disabled:opacity-40"
                >
                  {busy ? 'Working…' : 'Apply'}
                </button>
              </div>
            </form>

            <div className="flex flex-wrap gap-1">
              {SUGGESTIONS.map((suggestion) => (
                <button
                  key={suggestion}
                  onClick={() => void design(suggestion)}
                  disabled={busy}
                  className="rounded border border-zinc-800 px-1.5 py-0.5 text-[9px] text-zinc-400 hover:border-zinc-600 hover:text-zinc-200 disabled:opacity-40"
                >
                  {suggestion}
                </button>
              ))}
            </div>

            {notice && <p className="rounded border border-emerald-500/30 bg-emerald-500/5 px-2 py-1 text-[10px] leading-relaxed text-emerald-200">{notice}</p>}
            {error && <p className="rounded border border-amber-500/30 bg-amber-500/5 px-2 py-1 text-[10px] leading-relaxed text-amber-200">{error}</p>}

            <div className="grid grid-cols-2 gap-2">
              <label className="text-[10px] text-zinc-500">
                Quality
                <select
                  value={spec.quality}
                  disabled={busy}
                  onChange={(event) => void saveSpec({ quality: event.target.value as typeof spec.quality })}
                  className="mt-0.5 w-full rounded border border-zinc-700 bg-zinc-900 px-1 py-1 text-[11px] text-zinc-200"
                >
                  {['ultra', 'high', 'balanced', 'performance', 'mobile'].map((option) => (
                    <option key={option} value={option}>
                      {option}
                    </option>
                  ))}
                </select>
              </label>
              <label className="text-[10px] text-zinc-500">
                Edition
                <select
                  value={spec.edition}
                  disabled={busy}
                  onChange={(event) => void saveSpec({ edition: event.target.value as typeof spec.edition })}
                  className="mt-0.5 w-full rounded border border-zinc-700 bg-zinc-900 px-1 py-1 text-[11px] text-zinc-200"
                >
                  {['business', 'personal', 'youth'].map((option) => (
                    <option key={option} value={option}>
                      {option}
                    </option>
                  ))}
                </select>
              </label>
              <label className="col-span-2 text-[10px] text-zinc-500">
                Age band (declared, not verified)
                <select
                  value={spec.age_band}
                  disabled={busy}
                  onChange={(event) => void saveSpec({ age_band: event.target.value as typeof spec.age_band })}
                  className="mt-0.5 w-full rounded border border-zinc-700 bg-zinc-900 px-1 py-1 text-[11px] text-zinc-200"
                >
                  {['adult', 'teen', 'youth', 'child'].map((option) => (
                    <option key={option} value={option}>
                      {option}
                    </option>
                  ))}
                </select>
              </label>
            </div>

            <div>
              <p className="text-[10px] uppercase tracking-wider text-zinc-500">History</p>
              <ul className="mt-1 space-y-1" data-avatar-versions={state?.versions.length ?? 0}>
                {(state?.versions ?? []).slice(-6).reverse().map((version) => (
                  <li key={version.revision} className="flex items-start justify-between gap-2 rounded border border-zinc-800 bg-black/30 px-2 py-1">
                    <div className="min-w-0">
                      <p className="truncate text-[10px] text-zinc-300">
                        r{version.revision} · {version.summary}
                      </p>
                      <p className="text-[9px] text-zinc-600">
                        {version.actor ?? 'member'} · {new Date(version.at).toLocaleTimeString()}
                      </p>
                    </div>
                    {version.revision === state?.current ? (
                      <span className="shrink-0 text-[9px] uppercase tracking-wider text-emerald-400">current</span>
                    ) : (
                      <button
                        onClick={() => void restore(version.revision)}
                        disabled={busy}
                        className="shrink-0 rounded border border-zinc-700 px-1.5 py-0.5 text-[9px] text-zinc-300 hover:border-zinc-500 disabled:opacity-40"
                      >
                        Restore
                      </button>
                    )}
                  </li>
                ))}
              </ul>
            </div>

            {unsupported && (
              <p className="text-[9px] leading-relaxed text-zinc-600">
                Image, sticker, GIF and voice generation are not built yet — this build renders the companion in real time and stores its configuration. Age bands are declarative and not legally verified.
              </p>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
