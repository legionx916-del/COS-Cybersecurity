'use client';

import { useRouter, useSearchParams } from 'next/navigation';
import { useEffect, useState } from 'react';
import type { AuthStatus } from '@/lib/session';

export default function SignInForm() {
  const router = useRouter();
  const searchParams = useSearchParams();
  const next = searchParams.get('next') || '/command-center';

  const [status, setStatus] = useState<AuthStatus | null>(null);
  const [mode, setMode] = useState<'signin' | 'bootstrap'>('signin');
  const [email, setEmail] = useState('');
  const [name, setName] = useState('');
  const [password, setPassword] = useState('');
  const [confirm, setConfirm] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    void (async () => {
      try {
        const response = await fetch('/api/auth/status', { cache: 'no-store' });
        const data = (await response.json()) as AuthStatus;
        setStatus(data);
        if (data.bootstrap_available) setMode('bootstrap');
      } catch (err) {
        setStatus({ identity_available: false, bootstrap_available: false, detail: (err as Error).message });
      }
    })();
  }, []);

  async function submit(event: React.FormEvent) {
    event.preventDefault();
    setError(null);
    if (mode === 'bootstrap' && password !== confirm) {
      setError('The two passwords do not match.');
      return;
    }
    setBusy(true);
    try {
      if (mode === 'bootstrap') {
        const created = await fetch('/api/connect/auth/bootstrap', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ email: email.trim(), name: name.trim() || 'Installation owner', password }),
        });
        const payload = await created.json();
        if (!created.ok) throw new Error(payload?.error ?? `account creation failed with HTTP ${created.status}`);
        setMode('signin');
      }
      const response = await fetch('/api/auth/login', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ email: email.trim(), password, label: 'console' }),
      });
      const payload = await response.json();
      if (!response.ok) throw new Error(payload?.error ?? `sign-in failed with HTTP ${response.status}`);
      router.replace(next.startsWith('/') ? next : '/command-center');
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="w-full max-w-md">
      <div className="mb-6 flex items-center gap-3">
        <span className="grid h-10 w-10 place-items-center rounded border border-emerald-500/40 bg-emerald-500/10 text-sm font-bold text-emerald-300">OB</span>
        <div>
          <h1 className="text-lg font-semibold text-zinc-100">Omnibot Buddy</h1>
          <p className="text-xs uppercase tracking-[0.2em] text-zinc-500">Enterprise command center</p>
        </div>
      </div>

      <div className="rounded-lg border border-zinc-800 bg-zinc-950 p-6">
        {mode === 'bootstrap' ? (
          <div className="mb-5 rounded border border-emerald-500/30 bg-emerald-500/5 p-3 text-xs text-emerald-200/90">
            No accounts exist yet. Create the installation owner. This first account owns the platform and can invite everyone else.
          </div>
        ) : (
          <p className="mb-5 text-xs text-zinc-400">
            {status?.identity_available === false
              ? status.detail ?? 'The identity store is unavailable.'
              : 'Sign in with your Omnibot Buddy account. Sessions are revocable from the security page.'}
          </p>
        )}

        <form onSubmit={submit} className="space-y-3">
          {mode === 'bootstrap' && (
            <label className="block text-xs uppercase tracking-wider text-zinc-400">
              Name
              <input
                value={name}
                onChange={(event) => setName(event.target.value)}
                className="mt-1 w-full rounded border border-zinc-700 bg-black px-3 py-2 text-sm text-zinc-100 outline-none focus:border-emerald-500/60"
                placeholder="Your name"
              />
            </label>
          )}
          <label className="block text-xs uppercase tracking-wider text-zinc-400">
            Email
            <input
              type="email"
              required
              autoComplete="username"
              value={email}
              onChange={(event) => setEmail(event.target.value)}
              className="mt-1 w-full rounded border border-zinc-700 bg-black px-3 py-2 text-sm text-zinc-100 outline-none focus:border-emerald-500/60"
              placeholder="you@company.com"
            />
          </label>
          <label className="block text-xs uppercase tracking-wider text-zinc-400">
            Password
            <input
              type="password"
              required
              minLength={mode === 'bootstrap' ? 12 : 1}
              autoComplete={mode === 'bootstrap' ? 'new-password' : 'current-password'}
              value={password}
              onChange={(event) => setPassword(event.target.value)}
              className="mt-1 w-full rounded border border-zinc-700 bg-black px-3 py-2 text-sm text-zinc-100 outline-none focus:border-emerald-500/60"
              placeholder={mode === 'bootstrap' ? 'At least 12 characters' : ''}
            />
          </label>
          {mode === 'bootstrap' && (
            <label className="block text-xs uppercase tracking-wider text-zinc-400">
              Confirm password
              <input
                type="password"
                required
                minLength={12}
                autoComplete="new-password"
                value={confirm}
                onChange={(event) => setConfirm(event.target.value)}
                className="mt-1 w-full rounded border border-zinc-700 bg-black px-3 py-2 text-sm text-zinc-100 outline-none focus:border-emerald-500/60"
              />
            </label>
          )}

          {error && <p className="rounded border border-red-500/30 bg-red-500/5 px-3 py-2 text-xs text-red-300">{error}</p>}

          <button
            type="submit"
            disabled={busy}
            className="w-full rounded bg-emerald-500 px-3 py-2 text-sm font-semibold text-black transition hover:bg-emerald-400 disabled:opacity-50"
          >
            {busy ? 'Working…' : mode === 'bootstrap' ? 'Create owner and sign in' : 'Sign in'}
          </button>
        </form>

        {status?.bootstrap_available === false && (
          <p className="mt-4 text-[11px] leading-relaxed text-zinc-500">
            Accounts are created by an installation owner or through a workspace invitation. If you were invited, sign in with the invited address.
          </p>
        )}
        {status?.require_session && (
          <p className="mt-2 text-[11px] text-emerald-300/80">Session-only mode is on: the shared connector token cannot access the application.</p>
        )}
      </div>
      <p className="mt-4 text-center text-[11px] text-zinc-600">Omnibot Buddy runs on ISI infrastructure. All actions are audited.</p>
    </div>
  );
}
