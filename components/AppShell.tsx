'use client';

import Link from 'next/link';
import { usePathname, useRouter, useSearchParams } from 'next/navigation';
import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react';
import { api, ApiError } from '@/lib/client';
import type { SessionState } from '@/lib/session';

export interface WorkspaceSummary {
  id: string;
  name: string;
  created_at?: string;
  created_by?: string;
  opportunities?: number;
  drafts?: number;
}

interface ShellValue {
  session: SessionState;
  workspaces: WorkspaceSummary[];
  workspace: string;
  setWorkspace: (id: string) => void;
  refreshWorkspaces: () => Promise<void>;
  signOut: () => Promise<void>;
}

const ShellContext = createContext<ShellValue | null>(null);

export function useShell(): ShellValue {
  const value = useContext(ShellContext);
  if (!value) throw new Error('useShell must be used inside AppShell');
  return value;
}

const NAV = [
  { href: '/assistant', label: 'Assistant' },
  { href: '/command-center', label: 'Command center' },
  { href: '/business-development', label: 'Business development' },
  { href: '/partnership', label: 'Outreach' },
  { href: '/team', label: 'Team' },
  { href: '/connections', label: 'AI connections' },
  { href: '/integrations', label: 'Integrations' },
  { href: '/mailboxes', label: 'Mailboxes' },
  { href: '/security', label: 'Security' },
  { href: '/preservation', label: 'Preservation' },
  { href: '/console', label: 'Console' },
];

const STORAGE_KEY = 'ob_workspace';

export default function AppShell({ children }: { children: ReactNode }) {
  const router = useRouter();
  const pathname = usePathname();
  const searchParams = useSearchParams();
  const [session, setSession] = useState<SessionState | null>(null);
  const [workspaces, setWorkspaces] = useState<WorkspaceSummary[]>([]);
  const [workspace, setWorkspaceState] = useState('');
  const [error, setError] = useState<string | null>(null);

  const requested = searchParams.get('ws') ?? '';

  const refreshWorkspaces = useCallback(async () => {
    const data = await api<{ workspaces: WorkspaceSummary[] }>('workspaces');
    setWorkspaces(data.workspaces ?? []);
  }, []);

  useEffect(() => {
    let cancelled = false;
    void (async () => {
      try {
        const me = await fetch('/api/auth/session', { cache: 'no-store' });
        if (!me.ok) {
          const next = encodeURIComponent(`${pathname}${requested ? `?ws=${requested}` : ''}`);
          router.replace(`/signin?next=${next}`);
          return;
        }
        const data = (await me.json()) as SessionState;
        if (cancelled) return;
        setSession(data);
        await refreshWorkspaces();
      } catch (err) {
        if (!cancelled) setError((err as Error).message);
      }
    })();
    return () => {
      cancelled = true;
    };
    // Only on mount: navigation between console pages keeps the shell alive.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    if (!session) return;
    const stored = typeof window !== 'undefined' ? window.localStorage.getItem(STORAGE_KEY) : '';
    // A remembered workspace is only valid while the signed-in user is still a
    // member of it. Otherwise the previous user's choice would leak across
    // sessions and every request would be refused.
    const visible = new Set(workspaces.map((item) => item.id));
    // An explicit ?ws= always wins (the connector enforces membership), then a
    // remembered workspace the user can still see, then their first workspace.
    // Falling back to "default" before the list has loaded is what made a
    // tenant URL snap back to the default workspace.
    setWorkspaceState((current) => {
      if (requested) return requested;
      if (stored && visible.has(stored)) return stored;
      if (current && visible.has(current)) return current;
      return workspaces[0]?.id ?? '';
    });
  }, [requested, session, workspaces]);

  const setWorkspace = useCallback(
    (id: string) => {
      setWorkspaceState(id);
      if (typeof window !== 'undefined') window.localStorage.setItem(STORAGE_KEY, id);
      const params = new URLSearchParams(searchParams.toString());
      params.set('ws', id);
      router.replace(`${pathname}?${params.toString()}`);
    },
    [pathname, router, searchParams],
  );

  const signOut = useCallback(async () => {
    try {
      await fetch('/api/auth/logout', { method: 'POST' });
    } finally {
      router.replace('/signin');
    }
  }, [router]);

  const value = useMemo<ShellValue | null>(
    () => (session ? { session, workspaces, workspace, setWorkspace, refreshWorkspaces, signOut } : null),
    [session, workspaces, workspace, setWorkspace, refreshWorkspaces, signOut],
  );

  if (error) {
    return (
      <main className="min-h-dvh bg-black p-8 text-sm text-red-300">
        <p className="font-semibold">The console could not start.</p>
        <p className="mt-2 text-red-200/80">{error}</p>
        <p className="mt-4 text-zinc-400">
          Start the connector with <code className="text-zinc-200">go run ./cmd/isi-connector</code> and set
          <code className="mx-1 text-zinc-200">ISI_CONNECTOR_TOKEN</code> in the console&apos;s <code>.env</code>.
        </p>
      </main>
    );
  }

  // Children never mount without a concrete workspace: an empty id would be
  // read as the workspace collection and produce spurious authorization errors.
  if (!session || !value || !workspace) {
    return <main className="grid min-h-dvh place-items-center bg-black text-xs uppercase tracking-[0.3em] text-zinc-500">Opening Omnibot Buddy…</main>;
  }

  return (
    <ShellContext.Provider value={value}>
      <div className="min-h-dvh bg-black text-zinc-200">
        <header className="border-b border-zinc-800 bg-zinc-950/90">
          <div className="mx-auto flex max-w-7xl flex-wrap items-center gap-3 px-4 py-3">
            <Link href="/assistant" className="mr-2 flex items-center gap-2">
              <span className="grid h-7 w-7 place-items-center rounded border border-emerald-500/40 bg-emerald-500/10 text-xs font-bold text-emerald-300">OB</span>
              <span className="text-sm font-semibold tracking-tight text-zinc-100">Omnibot Buddy</span>
              <span className="rounded bg-zinc-800 px-1.5 py-0.5 text-[10px] uppercase tracking-widest text-zinc-400">ISI</span>
            </Link>
            <nav className="flex flex-wrap items-center gap-1 text-xs">
              {NAV.map((item) => {
                const active = pathname === item.href;
                return (
                  <Link
                    key={item.href}
                    href={`${item.href}?ws=${encodeURIComponent(workspace)}`}
                    className={`rounded px-2 py-1 transition ${
                      active ? 'bg-zinc-800 text-zinc-100' : 'text-zinc-400 hover:bg-zinc-900 hover:text-zinc-200'
                    }`}
                  >
                    {item.label}
                  </Link>
                );
              })}
            </nav>
            <div className="ml-auto flex items-center gap-2 text-xs">
              <select
                aria-label="Active workspace"
                value={workspace}
                onChange={(event) => setWorkspace(event.target.value)}
                className="rounded border border-zinc-700 bg-zinc-900 px-2 py-1 text-zinc-200"
              >
                {workspaces.length === 0 && <option value="default">default</option>}
                {workspaces.map((item) => (
                  <option key={item.id} value={item.id}>
                    {item.name}
                  </option>
                ))}
              </select>
              <span className="hidden text-zinc-400 sm:inline">
                {session.user.name}
                {session.user.is_owner && <span className="ml-1 rounded bg-emerald-500/10 px-1 text-[10px] uppercase text-emerald-300">owner</span>}
              </span>
              <button onClick={() => void signOut()} className="rounded border border-zinc-700 px-2 py-1 text-zinc-300 hover:border-zinc-500">
                Sign out
              </button>
            </div>
          </div>
        </header>
        <div className="mx-auto max-w-7xl px-4 py-6">{children}</div>
      </div>
    </ShellContext.Provider>
  );
}
