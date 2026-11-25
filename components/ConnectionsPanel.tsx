'use client';

import Link from 'next/link';
import { useCallback, useEffect, useMemo, useState } from 'react';

type State =
  | 'DISCOVERED'
  | 'AUTH_REQUIRED'
  | 'AUTHENTICATING'
  | 'CONNECTED'
  | 'VERIFIED'
  | 'UNAVAILABLE'
  | 'UNSUPPORTED'
  | 'AUTH_FAILED'
  | 'PERMISSION_DENIED'
  | 'DEGRADED';

interface Verification {
  tested: string[];
  failed?: string[];
  latency_ms: number;
  model?: string;
  sample?: string;
  streaming_verified: boolean;
  tools_verified: boolean;
  at: string;
}

interface Profile {
  id: string;
  name: string;
  kind: string;
  provider?: string;
  protocol: string;
  endpoint?: string;
  model?: string;
  transport: string;
  auth_methods: string[];
  requires_credentials: boolean;
  capabilities: {
    text_generation: boolean;
    streaming: boolean;
    tool_calling: boolean;
    context_window?: number;
  };
  state: State;
  state_reason?: string;
  last_error?: string;
  last_verified_at?: string;
  verification?: Verification;
  credential: { configured: boolean; fields?: string[]; fingerprint?: string; updated_at?: string };
  documented_limitations?: string[];
  models?: string[];
  tools?: string[];
  agent_card?: { name: string; skills?: string[] };
  priority: number;
}

const STATE_STYLE: Record<State, string> = {
  VERIFIED: 'border-emerald-500 text-emerald-300 bg-emerald-950/40',
  CONNECTED: 'border-cyan-500 text-cyan-300 bg-cyan-950/40',
  AUTH_REQUIRED: 'border-amber-500 text-amber-300 bg-amber-950/30',
  AUTHENTICATING: 'border-cyan-700 text-cyan-300 bg-cyan-950/20',
  DISCOVERED: 'border-zinc-600 text-zinc-300 bg-zinc-900',
  UNAVAILABLE: 'border-zinc-700 text-zinc-400 bg-zinc-950',
  DEGRADED: 'border-orange-500 text-orange-300 bg-orange-950/30',
  AUTH_FAILED: 'border-red-500 text-red-300 bg-red-950/30',
  PERMISSION_DENIED: 'border-red-500 text-red-300 bg-red-950/30',
  UNSUPPORTED: 'border-zinc-800 text-zinc-500 bg-black',
};

const AUTH_FIELDS: Record<string, { key: string; label: string; secret: boolean }[]> = {
  api_key: [{ key: 'api_key', label: 'API key', secret: true }],
  bearer_token: [{ key: 'token', label: 'Bearer token', secret: true }],
  oauth2: [
    { key: 'refresh_token', label: 'Refresh token', secret: true },
    { key: 'client_id', label: 'OAuth client ID', secret: false },
    { key: 'client_secret', label: 'Client secret (optional)', secret: true },
    { key: 'token_endpoint', label: 'Token endpoint URL', secret: false },
  ],
  custom_header: [
    { key: 'header_name', label: 'Header name', secret: false },
    { key: 'header_value', label: 'Header value', secret: true },
  ],
  aws_sigv4: [
    { key: 'access_key', label: 'AWS access key id', secret: false },
    { key: 'secret_key', label: 'AWS secret access key', secret: true },
    { key: 'session_token', label: 'Session token (optional)', secret: true },
  ],
};

interface DiscoveryResult {
  id: string;
  name: string;
  protocol: string;
  endpoint: string;
  available: boolean;
  adopted: boolean;
  models?: string[];
  detail?: string;
}

interface OrchestrationResult {
  strategy: string;
  answer?: string;
  profile_id?: string;
  outputs: { profile_id: string; text?: string; error?: string; latency_ms?: number }[];
}

function capabilityBadges(profile: Profile) {
  const caps = profile.capabilities ?? { text_generation: false, streaming: false, tool_calling: false };
  const badges: string[] = [];
  if (caps.text_generation) badges.push('text');
  if (caps.streaming) badges.push('stream');
  if (caps.tool_calling) badges.push('tools');
  if (caps.context_window) badges.push(`${Math.round(caps.context_window / 1000)}k ctx`);
  return badges;
}

export default function ConnectionsPanel() {
  const [profiles, setProfiles] = useState<Profile[]>([]);
  const [loading, setLoading] = useState(true);
  const [busyId, setBusyId] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [expanded, setExpanded] = useState<string | null>(null);
  const [formValues, setFormValues] = useState<Record<string, string>>({});
  const [endpointDraft, setEndpointDraft] = useState<Record<string, string>>({});
  const [modelDraft, setModelDraft] = useState<Record<string, string>>({});
  const [apiVersionDraft, setApiVersionDraft] = useState<Record<string, string>>({});
  const [regionDraft, setRegionDraft] = useState<Record<string, string>>({});
  const [prompt, setPrompt] = useState('Reply with one sentence describing your capabilities.');
  const [answer, setAnswer] = useState<{ profile: string; text: string; latency: number } | null>(null);
  const [strategy, setStrategy] = useState<'auto' | 'chain' | 'fanout'>('auto');
  const [multi, setMulti] = useState<OrchestrationResult | null>(null);
  const [discovering, setDiscovering] = useState(false);
  const [discoveries, setDiscoveries] = useState<DiscoveryResult[]>([]);

  const refresh = useCallback(async () => {
    try {
      const response = await fetch('/api/connect/profiles', { cache: 'no-store' });
      const data = await response.json();
      if (!response.ok) {
        setError(data?.error ?? `connector returned HTTP ${response.status}`);
        setProfiles([]);
        return;
      }
      setProfiles(data.profiles ?? []);
      setError(null);
    } catch (err) {
      setError(`could not reach the console bridge: ${(err as Error).message}`);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  const counts = useMemo(() => {
    const summary: Record<string, number> = {};
    for (const profile of profiles) {
      summary[profile.state] = (summary[profile.state] ?? 0) + 1;
    }
    return summary;
  }, [profiles]);

  const ready = (counts.VERIFIED ?? 0) + (counts.CONNECTED ?? 0);

  const sortProfiles = (list: Profile[]) => {
    const order: Record<string, number> = { VERIFIED: 0, CONNECTED: 1, DEGRADED: 2, AUTH_REQUIRED: 3, DISCOVERED: 4, UNAVAILABLE: 5, AUTH_FAILED: 6, PERMISSION_DENIED: 7, UNSUPPORTED: 8 };
    return [...list].sort((a, b) => (order[a.state] ?? 9) - (order[b.state] ?? 9) || a.name.localeCompare(b.name));
  };

  const act = useCallback(
    async (id: string, path: string, init?: RequestInit) => {
      setBusyId(id);
      setError(null);
      setNotice(null);
      try {
        const response = await fetch(`/api/connect/profiles/${encodeURIComponent(id)}/${path}`, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(init?.body ? JSON.parse(String(init.body)) : {}),
          cache: 'no-store',
        });
        const data = await response.json();
        if (!response.ok) {
          setError(data?.error ?? `request failed with HTTP ${response.status}`);
          if (data?.profile) {
            setProfiles((prev) => sortProfiles(prev.map((p) => (p.id === id ? data.profile : p))));
          }
          return false;
        }
        setProfiles((prev) => sortProfiles(prev.map((p) => (p.id === id ? data.profile : p))));
        setNotice(`${data.profile.name}: ${data.profile.state}`);
        return true;
      } catch (err) {
        setError((err as Error).message);
        return false;
      } finally {
        setBusyId(null);
      }
    },
    [],
  );

  const saveCredentials = useCallback(
    async (profile: Profile) => {
      const values: Record<string, string> = {};
      for (const [key, value] of Object.entries(formValues)) {
        if (value.trim() !== '') values[key] = value.trim();
      }
      if (Object.keys(values).length === 0) {
        setError('Enter at least one credential field. Values are never displayed again after saving.');
        return;
      }
      const ok = await act(profile.id, 'credentials', { body: JSON.stringify({ values }) });
      if (ok) {
        setFormValues({});
        setExpanded(null);
      }
    },
    [act, formValues],
  );

  const removeCredentials = useCallback(
    async (profile: Profile) => {
      setBusyId(profile.id);
      setError(null);
      try {
        const response = await fetch(`/api/connect/profiles/${encodeURIComponent(profile.id)}/credentials`, {
          method: 'DELETE',
          cache: 'no-store',
        });
        const data = await response.json();
        if (!response.ok) {
          setError(data?.error ?? `HTTP ${response.status}`);
          return;
        }
        setProfiles((prev) => sortProfiles(prev.map((p) => (p.id === profile.id ? data.profile : p))));
        setNotice(`${profile.name}: credentials removed`);
      } finally {
        setBusyId(null);
      }
    },
    [],
  );

  const configure = useCallback(async (profile: Profile) => {
    const endpoint = endpointDraft[profile.id]?.trim();
    const model = modelDraft[profile.id]?.trim();
    const apiVersion = apiVersionDraft[profile.id]?.trim();
    const region = regionDraft[profile.id]?.trim();
    if (!endpoint && !model && !apiVersion && !region) {
      setError('Enter an endpoint, model, API version or region to apply configuration.');
      return;
    }
    setBusyId(profile.id);
    setError(null);
    try {
      const response = await fetch(`/api/connect/profiles/${encodeURIComponent(profile.id)}`, {
        method: 'PATCH',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          endpoint: endpoint || undefined,
          model: model || undefined,
          api_version: apiVersion || undefined,
          region: region || undefined,
        }),
        cache: 'no-store',
      });
      const data = await response.json();
      if (!response.ok) {
        setError(data?.error ?? `HTTP ${response.status}`);
        return;
      }
      setProfiles((prev) => sortProfiles(prev.map((p) => (p.id === profile.id ? data.profile : p))));
      setNotice(`${profile.name}: configuration updated — connect to establish a real connection`);
    } finally {
      setBusyId(null);
    }
  }, [apiVersionDraft, endpointDraft, modelDraft, regionDraft]);

  const discover = useCallback(async () => {
    setDiscovering(true);
    setError(null);
    setNotice(null);
    try {
      const response = await fetch('/api/connect/discover', { method: 'POST', cache: 'no-store' });
      const data = await response.json();
      if (!response.ok) {
        setError(data?.error ?? `discovery failed with HTTP ${response.status}`);
        return;
      }
      const found: DiscoveryResult[] = data.discovered ?? [];
      setDiscoveries(found);
      const available = found.filter((item) => item.available).length;
      setNotice(`Discovery probed ${found.length} local endpoints: ${available} answered. Adoption stops at DISCOVERED until you connect.`);
      await refresh();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setDiscovering(false);
    }
  }, [refresh]);

  const orchestrate = useCallback(async () => {
    setError(null);
    setMulti(null);
    try {
      const response = await fetch('/api/connect/orchestrate', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ prompt, strategy, max_agents: 3 }),
        cache: 'no-store',
      });
      const data = await response.json();
      setMulti(data?.orchestration ?? null);
      if (!response.ok) {
        setError(data?.error ?? `orchestration failed with HTTP ${response.status}`);
      }
      await refresh();
    } catch (err) {
      setError((err as Error).message);
    }
  }, [prompt, refresh, strategy]);

  const runPrompt = useCallback(async (profile: Profile) => {
    setBusyId(profile.id);
    setError(null);
    setAnswer(null);
    try {
      const response = await fetch('/api/connect/execute', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ prompt, profile: profile.id }),
        cache: 'no-store',
      });
      const data = await response.json();
      if (!response.ok) {
        setError(data?.error ?? `HTTP ${response.status}`);
        await refresh();
        return;
      }
      setAnswer({
        profile: data.result?.profile_id ?? profile.id,
        text: data.result?.response?.text ?? '(empty response)',
        latency: data.result?.response?.latency_ms ?? 0,
      });
    } finally {
      setBusyId(null);
    }
  }, [prompt, refresh]);

  return (
    <div className="mx-auto flex min-h-dvh w-full max-w-6xl flex-col gap-4 p-4 font-mono text-emerald-400">
      <header className="flex shrink-0 flex-wrap items-start justify-between gap-4 rounded border border-cyan-900 bg-zinc-950 p-4">
        <div>
          <h1 className="text-sm font-bold uppercase tracking-[0.2em] text-cyan-400">ISI Universal AI Connection Engine</h1>
          <p className="mt-1 text-[11px] uppercase tracking-widest text-zinc-500">
            discovery · authentication · capability negotiation · verification
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-3 text-[11px] tracking-wider">
          <span className="text-zinc-500">
            READY <span className="font-bold text-emerald-400">{ready}</span>/{profiles.length}
          </span>
          <button
            type="button"
            disabled={discovering}
            onClick={() => void discover()}
            className="rounded border border-cyan-800 px-3 py-1 font-bold uppercase text-cyan-400 hover:border-cyan-500 hover:text-cyan-200 disabled:opacity-40"
          >
            {discovering ? 'Scanning…' : 'Discover'}
          </button>
          <button
            type="button"
            onClick={() => void refresh()}
            className="rounded border border-zinc-700 px-3 py-1 font-bold uppercase text-zinc-300 hover:border-cyan-600 hover:text-cyan-300"
          >
            Refresh
          </button>
          <Link
            href="/"
            className="rounded border border-cyan-800 px-3 py-1 font-bold uppercase text-cyan-400 hover:border-cyan-500 hover:text-cyan-200"
          >
            Console
          </Link>
        </div>
      </header>

      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        {[
          { label: 'Verified', value: counts.VERIFIED ?? 0, tone: 'text-emerald-400' },
          { label: 'Connected', value: counts.CONNECTED ?? 0, tone: 'text-cyan-400' },
          { label: 'Needs credentials', value: (counts.AUTH_REQUIRED ?? 0) + (counts.AUTH_FAILED ?? 0), tone: 'text-amber-400' },
          { label: 'Unsupported (declared)', value: counts.UNSUPPORTED ?? 0, tone: 'text-zinc-500' },
        ].map((card) => (
          <div key={card.label} className="rounded border border-zinc-900 bg-zinc-950/60 p-3">
            <div className="text-[10px] uppercase tracking-widest text-zinc-500">{card.label}</div>
            <div className={`text-2xl font-bold ${card.tone}`}>{card.value}</div>
          </div>
        ))}
      </div>

      {error && (
        <div className="rounded border border-red-800 bg-red-950/30 p-3 text-xs text-red-300">
          <span className="font-bold uppercase">Blocked:</span> {error}
        </div>
      )}
      {notice && !error && (
        <div className="rounded border border-emerald-900 bg-emerald-950/20 p-3 text-xs text-emerald-300">{notice}</div>
      )}

      <section className="flex flex-col gap-2 rounded border border-zinc-900 bg-zinc-950/40 p-3">
        <label className="text-[10px] uppercase tracking-widest text-zinc-500" htmlFor="test-prompt">
          End-to-end test request
        </label>
        <div className="flex flex-col gap-2 sm:flex-row">
          <input
            id="test-prompt"
            value={prompt}
            onChange={(event) => setPrompt(event.target.value)}
            className="flex-1 rounded border border-zinc-800 bg-black px-3 py-2 text-sm text-zinc-100 focus:border-cyan-500 focus:outline-none"
          />
          <span className="self-center text-[11px] text-zinc-600">Use the prompt button on a connected profile →</span>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <label className="text-[10px] uppercase tracking-widest text-zinc-500" htmlFor="strategy">
            Strategy
          </label>
          <select
            id="strategy"
            value={strategy}
            onChange={(event) => setStrategy(event.target.value as 'auto' | 'chain' | 'fanout')}
            className="rounded border border-zinc-800 bg-black px-2 py-1 text-xs text-zinc-200 focus:border-cyan-500 focus:outline-none"
          >
            <option value="auto">auto (best verified, fail over)</option>
            <option value="chain">chain (first that answers)</option>
            <option value="fanout">fanout (up to 3 agents)</option>
          </select>
          <button
            type="button"
            onClick={() => void orchestrate()}
            className="rounded border border-emerald-800 px-3 py-1 text-[11px] font-bold uppercase tracking-wider text-emerald-400 hover:border-emerald-500"
          >
            Orchestrate
          </button>
        </div>
        {multi && (
          <div className="rounded border border-emerald-900 bg-black p-3 text-xs">
            <div className="text-[10px] uppercase tracking-widest text-zinc-500">
              orchestration · {multi.strategy} · {multi.outputs.length} agent{multi.outputs.length === 1 ? '' : 's'}
            </div>
            {multi.answer && <p className="mt-1 whitespace-pre-wrap text-emerald-100">{multi.answer}</p>}
            {multi.outputs.map((output) => (
              <div key={output.profile_id} className="mt-2 border-t border-zinc-900 pt-2 text-[11px]">
                <span className="text-cyan-400">{output.profile_id}</span>
                <span className="ml-2 text-zinc-600">{output.latency_ms ?? 0} ms</span>
                <p className={`mt-1 whitespace-pre-wrap ${output.error ? 'text-red-300' : 'text-zinc-300'}`}>
                  {output.error ?? output.text ?? '(no content)'}
                </p>
              </div>
            ))}
          </div>
        )}
        {discoveries.length > 0 && (
          <div className="rounded border border-zinc-800 bg-black p-3 text-[11px]">
            <div className="text-[10px] uppercase tracking-widest text-zinc-500">Discovery results</div>
            <ul className="mt-1 flex flex-col gap-1">
              {discoveries.map((item) => (
                <li key={item.id} className="flex flex-wrap items-center gap-2">
                  <span className={item.available ? 'text-emerald-400' : 'text-zinc-500'}>{item.name}</span>
                  <span className="text-zinc-600">{item.endpoint}</span>
                  <span className={item.available ? 'text-cyan-400' : 'text-zinc-500'}>{item.available ? 'answered' : 'no answer'}</span>
                  {item.adopted && <span className="text-amber-400">endpoint adopted → DISCOVERED</span>}
                  {item.detail && <span className="text-zinc-600">{item.detail}</span>}
                </li>
              ))}
            </ul>
          </div>
        )}
        {answer && (
          <div className="rounded border border-cyan-900 bg-black p-3 text-xs">
            <div className="text-[10px] uppercase tracking-widest text-zinc-500">
              {answer.profile} · {answer.latency} ms · live endpoint
            </div>
            <p className="mt-1 whitespace-pre-wrap text-cyan-100">{answer.text}</p>
          </div>
        )}
      </section>

      {loading && <p className="text-xs text-zinc-500">Loading connection profiles…</p>}

      <ul className="flex flex-col gap-2 pb-8">
        {sortProfiles(profiles).map((profile) => {
          const isBusy = busyId === profile.id;
          const isOpen = expanded === profile.id;
          const fields = (profile.auth_methods ?? []).flatMap((method) => AUTH_FIELDS[method] ?? []);
          const badges = capabilityBadges(profile);
          const unsupported = profile.state === 'UNSUPPORTED';

          return (
            <li key={profile.id} className={`rounded border bg-zinc-950/60 ${unsupported ? 'border-zinc-900 opacity-80' : 'border-zinc-800'}`}>
              <div className="flex flex-col gap-3 p-3">
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="text-sm font-bold text-zinc-100">{profile.name}</span>
                      <span className={`rounded border px-2 py-0.5 text-[10px] font-bold uppercase tracking-wider ${STATE_STYLE[profile.state]}`}>
                        {profile.state}
                      </span>
                      <span className="text-[10px] uppercase tracking-wider text-zinc-600">{profile.kind.replace(/_/g, ' ')}</span>
                      {profile.credential.configured && (
                        <span className="text-[10px] uppercase tracking-wider text-zinc-500">
                          key ••••{profile.credential.fingerprint}
                        </span>
                      )}
                    </div>
                    <div className="mt-1 flex flex-wrap items-center gap-x-4 gap-y-1 text-[11px] text-zinc-500">
                      <span>{profile.endpoint ?? 'no endpoint configured'}</span>
                      {profile.model && <span>model: {profile.model}</span>}
                      <span>auth: {(profile.auth_methods ?? []).join('/') || 'none'}</span>
                      {badges.map((badge) => (
                        <span key={badge} className="rounded border border-zinc-800 px-1.5 py-0.5 text-[10px] text-zinc-400">
                          {badge}
                        </span>
                      ))}
                      {profile.tools && profile.tools.length > 0 && (
                        <span className="text-zinc-500">
                          {profile.tools.length} tool{profile.tools.length === 1 ? '' : 's'}
                        </span>
                      )}
                      {profile.agent_card && <span>agent: {profile.agent_card.name}</span>}
                    </div>
                    {profile.state_reason && (
                      <p className={`mt-1 text-[11px] ${unsupported ? 'text-zinc-600' : 'text-zinc-400'}`}>{profile.state_reason}</p>
                    )}
                    {profile.verification && (
                      <p className="mt-1 text-[11px] text-emerald-500">
                        verified {profile.verification.latency_ms} ms · tested {profile.verification.tested.join(', ')}
                        {profile.verification.failed && profile.verification.failed.length > 0
                          ? ` · failed ${profile.verification.failed.join(', ')}`
                          : ''}
                      </p>
                    )}
                  </div>

                  {!unsupported && (
                    <div className="flex shrink-0 flex-wrap gap-2">
                      <button
                        type="button"
                        disabled={isBusy}
                        onClick={() => void act(profile.id, 'connect')}
                        className="rounded border border-cyan-800 px-3 py-1 text-[11px] font-bold uppercase tracking-wider text-cyan-400 hover:border-cyan-500 disabled:opacity-40"
                      >
                        {isBusy ? '…' : 'Connect'}
                      </button>
                      <button
                        type="button"
                        disabled={isBusy || !(profile.state === 'CONNECTED' || profile.state === 'VERIFIED' || profile.state === 'DEGRADED')}
                        onClick={() => void act(profile.id, 'verify')}
                        className="rounded border border-emerald-800 px-3 py-1 text-[11px] font-bold uppercase tracking-wider text-emerald-400 hover:border-emerald-500 disabled:opacity-30"
                      >
                        Verify
                      </button>
                      <button
                        type="button"
                        disabled={isBusy || !(profile.state === 'CONNECTED' || profile.state === 'VERIFIED' || profile.state === 'DEGRADED') || !profile.capabilities.text_generation}
                        onClick={() => void runPrompt(profile)}
                        className="rounded border border-zinc-700 px-3 py-1 text-[11px] font-bold uppercase tracking-wider text-zinc-300 hover:border-cyan-600 disabled:opacity-30"
                      >
                        Run prompt
                      </button>
                      <button
                        type="button"
                        onClick={() => setExpanded(isOpen ? null : profile.id)}
                        className="rounded border border-zinc-800 px-3 py-1 text-[11px] font-bold uppercase tracking-wider text-zinc-400 hover:border-zinc-600"
                      >
                        {isOpen ? 'Close' : 'Configure'}
                      </button>
                    </div>
                  )}
                </div>

                {isOpen && !unsupported && (
                  <div className="grid gap-3 rounded border border-zinc-900 bg-black p-3 lg:grid-cols-2">
                    <div className="flex flex-col gap-2">
                      <span className="text-[10px] uppercase tracking-widest text-zinc-500">Endpoint and model</span>
                      <input
                        placeholder={profile.endpoint ?? 'https://host/v1'}
                        value={endpointDraft[profile.id] ?? ''}
                        onChange={(event) => setEndpointDraft((prev) => ({ ...prev, [profile.id]: event.target.value }))}
                        className="rounded border border-zinc-800 bg-zinc-950 px-2 py-1 text-xs text-zinc-100 focus:border-cyan-500 focus:outline-none"
                      />
                      <input
                        placeholder={profile.model ?? 'model name'}
                        value={modelDraft[profile.id] ?? ''}
                        onChange={(event) => setModelDraft((prev) => ({ ...prev, [profile.id]: event.target.value }))}
                        className="rounded border border-zinc-800 bg-zinc-950 px-2 py-1 text-xs text-zinc-100 focus:border-cyan-500 focus:outline-none"
                      />
                      <div className="flex gap-2">
                        <input
                          placeholder="api-version (Azure)"
                          value={apiVersionDraft[profile.id] ?? ''}
                          onChange={(event) => setApiVersionDraft((prev) => ({ ...prev, [profile.id]: event.target.value }))}
                          className="w-1/2 rounded border border-zinc-800 bg-zinc-950 px-2 py-1 text-xs text-zinc-100 focus:border-cyan-500 focus:outline-none"
                        />
                        <input
                          placeholder="region (Bedrock)"
                          value={regionDraft[profile.id] ?? ''}
                          onChange={(event) => setRegionDraft((prev) => ({ ...prev, [profile.id]: event.target.value }))}
                          className="w-1/2 rounded border border-zinc-800 bg-zinc-950 px-2 py-1 text-xs text-zinc-100 focus:border-cyan-500 focus:outline-none"
                        />
                      </div>
                      <button
                        type="button"
                        disabled={isBusy}
                        onClick={() => void configure(profile)}
                        className="self-start rounded border border-zinc-700 px-3 py-1 text-[10px] font-bold uppercase tracking-wider text-zinc-300 hover:border-cyan-600 disabled:opacity-40"
                      >
                        Apply configuration
                      </button>
                    </div>

                    {fields.length > 0 && (
                      <div className="flex flex-col gap-2">
                        <span className="text-[10px] uppercase tracking-widest text-zinc-500">
                          Credentials (stored encrypted, never displayed again)
                        </span>
                        {fields.map((field) => (
                          <label key={field.key} className="flex flex-col gap-1 text-[10px] uppercase tracking-wider text-zinc-500">
                            {field.label}
                            <input
                              type={field.secret ? 'password' : 'text'}
                              autoComplete="off"
                              spellCheck={false}
                              value={formValues[field.key] ?? ''}
                              onChange={(event) => setFormValues((prev) => ({ ...prev, [field.key]: event.target.value }))}
                              className="rounded border border-zinc-800 bg-zinc-950 px-2 py-1 text-xs text-zinc-100 focus:border-cyan-500 focus:outline-none"
                            />
                          </label>
                        ))}
                        <div className="flex flex-wrap gap-2">
                          <button
                            type="button"
                            disabled={isBusy}
                            onClick={() => void saveCredentials(profile)}
                            className="rounded border border-cyan-800 px-3 py-1 text-[10px] font-bold uppercase tracking-wider text-cyan-400 hover:border-cyan-500 disabled:opacity-40"
                          >
                            Save and connect
                          </button>
                          {profile.credential.configured && (
                            <button
                              type="button"
                              disabled={isBusy}
                              onClick={() => void removeCredentials(profile)}
                              className="rounded border border-red-900 px-3 py-1 text-[10px] font-bold uppercase tracking-wider text-red-400 hover:border-red-600 disabled:opacity-40"
                            >
                              Delete stored credential
                            </button>
                          )}
                        </div>
                      </div>
                    )}

                    {profile.documented_limitations && profile.documented_limitations.length > 0 && (
                      <div className="lg:col-span-2">
                        <span className="text-[10px] uppercase tracking-widest text-zinc-600">Documented limitations</span>
                        <ul className="mt-1 list-inside list-disc text-[11px] text-zinc-500">
                          {profile.documented_limitations.map((limit) => (
                            <li key={limit}>{limit}</li>
                          ))}
                        </ul>
                      </div>
                    )}
                  </div>
                )}

                {unsupported && profile.documented_limitations && (
                  <ul className="list-inside list-disc text-[11px] text-zinc-600">
                    {profile.documented_limitations.map((limit) => (
                      <li key={limit}>{limit}</li>
                    ))}
                  </ul>
                )}
              </div>
            </li>
          );
        })}
      </ul>
    </div>
  );
}
