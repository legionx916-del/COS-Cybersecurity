'use client';

import { useCallback, useEffect, useMemo, useState } from 'react';
import { CATALOG, CATEGORIES, type CatalogCategory, type CatalogEntry } from '@/lib/ai-catalog';

interface Runtime {
  id: string;
  name: string;
  kind: 'llm' | 'image' | 'interface';
  endpoint: string;
  online: boolean;
  models: string[];
  note: string;
}

interface Detection {
  runtimes: Runtime[];
  chat: { name: string; endpoint: string; model: string } | null;
  provider: string;
  online: number;
  total: number;
}

interface CustomEntry {
  id: string;
  name: string;
  url: string;
  category: CatalogCategory;
  note: string;
}

const STORAGE_KEY = 'isi.launcher.custom';

function readCustom(): CustomEntry[] {
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY);
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    return parsed.filter(
      (entry): entry is CustomEntry =>
        typeof entry?.id === 'string' && typeof entry?.name === 'string' && typeof entry?.url === 'string',
    );
  } catch {
    return [];
  }
}

function normaliseUrl(value: string): string | null {
  const raw = value.trim();
  if (!raw) return null;
  const withScheme = /^[a-z][a-z0-9+.-]*:\/\//i.test(raw) ? raw : `https://${raw}`;
  try {
    const parsed = new URL(withScheme);
    if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') return null;
    return parsed.toString();
  } catch {
    return null;
  }
}

export default function AILauncher() {
  const [detection, setDetection] = useState<Detection | null>(null);
  const [error, setError] = useState('');
  const [query, setQuery] = useState('');
  const [category, setCategory] = useState<CatalogCategory | 'all'>('all');
  const [custom, setCustom] = useState<CustomEntry[]>([]);
  const [name, setName] = useState('');
  const [url, setUrl] = useState('');
  const [customCategory, setCustomCategory] = useState<CatalogCategory>('runtime');
  const [formError, setFormError] = useState('');

  const detect = useCallback(async () => {
    try {
      const res = await fetch('/api/providers', { cache: 'no-store' });
      setDetection(await res.json());
      setError('');
    } catch {
      setError('Could not read local runtimes.');
    }
  }, []);

  useEffect(() => {
    setCustom(readCustom());
    void detect();
  }, [detect]);

  const persist = (next: CustomEntry[]) => {
    setCustom(next);
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(next));
  };

  const addCustom = () => {
    const clean = normaliseUrl(url);
    if (!name.trim()) {
      setFormError('Give the app a name.');
      return;
    }
    if (!clean) {
      setFormError('That is not a usable http(s) address.');
      return;
    }
    const entry: CustomEntry = {
      id: `custom-${Date.now()}`,
      name: name.trim(),
      url: clean,
      category: customCategory,
      note: 'Added by you. Stored on this device only.',
    };
    persist([entry, ...custom]);
    setName('');
    setUrl('');
    setFormError('');
  };

  const removeCustom = (id: string) => persist(custom.filter((entry) => entry.id !== id));

  const catalogWithCustom: CatalogEntry[] = useMemo(
    () => [...CATALOG, ...custom.map((entry) => ({ ...entry, note: entry.note }))],
    [custom],
  );

  const filtered = useMemo(() => {
    const needle = query.trim().toLowerCase();
    return catalogWithCustom.filter((entry) => {
      if (category !== 'all' && entry.category !== category) return false;
      if (!needle) return true;
      return `${entry.name} ${entry.note} ${entry.category}`.toLowerCase().includes(needle);
    });
  }, [catalogWithCustom, category, query]);

  const runtimeFor = (id: string) => detection?.runtimes.find((runtime) => runtime.id === id);

  return (
    <div>
      <div className="statrow" style={{ marginBottom: 18 }}>
        <div className="stat">
          <b>{detection ? `${detection.online} / ${detection.total}` : '—'}</b>
          <span>local runtimes answering</span>
        </div>
        <div className="stat">
          <b>{detection?.chat ? detection.chat.name : 'none'}</b>
          <span>engine ISI would answer with</span>
        </div>
        <div className="stat">
          <b>{detection?.provider ?? 'deterministic'}</b>
          <span>current reply path</span>
        </div>
        <div className="stat">
          <b>{catalogWithCustom.length}</b>
          <span>apps and ecosystems listed</span>
        </div>
      </div>

      <div className="panel" style={{ marginBottom: 16 }}>
        <div className="panel-head">
          <h2 className="panel-title">on this device</h2>
          <span className="tag">{detection?.chat ? `model ${detection.chat.model}` : 'no key needed'}</span>
        </div>

        {error ? <p className="empty">{error}</p> : null}
        {!detection ? <p className="empty">Probing local ports…</p> : null}

        {detection ? (
          <div className="ai-grid">
            <div className="ai-card online">
              <div className="ai-head">
                <span className="ai-name">ISI</span>
                <span className="status-on">always here</span>
              </div>
              <p className="ai-note">
                The floating buddy. CrewAI, AutoGen and Swarm sit behind it, and the kernel sits in front of
                them.
              </p>
              <div className="ai-meta">tap the bubble, anywhere in the app</div>
            </div>

            {detection.runtimes.map((runtime) => (
              <div className={runtime.online ? 'ai-card online' : 'ai-card'} key={runtime.id}>
                <div className="ai-head">
                  <span className="ai-name">{runtime.name}</span>
                  <span className={runtime.online ? 'status-on' : 'status-off'}>
                    {runtime.online ? 'answering' : 'not running'}
                  </span>
                </div>
                <p className="ai-note">{runtime.note}</p>
                <div className="ai-meta">
                  {runtime.endpoint}
                  {runtime.online && runtime.models.length > 0 ? ` · ${runtime.models.length} model${runtime.models.length === 1 ? '' : 's'}` : ''}
                </div>
                {runtime.online && runtime.models.length > 0 ? (
                  <div className="ai-meta models">{runtime.models.slice(0, 4).join(' · ')}</div>
                ) : null}
              </div>
            ))}
          </div>
        ) : null}

        <p className="check-foot" style={{ paddingBottom: 0 }}>
          ISI checks these loopback ports on every visit and uses the first engine that answers with a
          model. Nothing leaves the device, and no key is involved. If none answer, ISI falls back to its
          deterministic brain and says so.
        </p>
      </div>

      <div className="panel" style={{ marginBottom: 16 }}>
        <div className="panel-head">
          <h2 className="panel-title">everything else</h2>
          <span className="tag">{filtered.length} shown</span>
        </div>

        <div className="launcher-toolbar">
          <input
            className="search-input"
            type="search"
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            placeholder="Search ecosystems, runtimes, platforms, assistants"
            aria-label="Search the AI catalog"
          />
          <div className="filter-row">
            <button
              type="button"
              className={category === 'all' ? 'filter active' : 'filter'}
              onClick={() => setCategory('all')}
            >
              All
            </button>
            {CATEGORIES.map((entry) => (
              <button
                key={entry.id}
                type="button"
                className={category === entry.id ? 'filter active' : 'filter'}
                onClick={() => setCategory(entry.id)}
              >
                {entry.label}
              </button>
            ))}
          </div>
        </div>

        <div className="ai-grid">
          {filtered.map((entry) => {
            const runtime = runtimeFor(entry.id);
            const isCustom = entry.id.startsWith('custom-');
            return (
              <div className={runtime?.online ? 'ai-card online' : 'ai-card'} key={entry.id}>
                <div className="ai-head">
                  <span className="ai-name">{entry.name}</span>
                  <span className="ai-cat">{entry.category}</span>
                </div>
                <p className="ai-note">{entry.note}</p>
                {entry.api ? <div className="ai-meta">{entry.api}</div> : null}
                <div className="ai-actions">
                  <a className="btn primary" href={entry.url} target="_blank" rel="noreferrer">
                    Open
                  </a>
                  {entry.docs ? (
                    <a className="btn" href={entry.docs} target="_blank" rel="noreferrer">
                      Docs
                    </a>
                  ) : null}
                  {isCustom ? (
                    <button type="button" className="btn" onClick={() => removeCustom(entry.id)}>
                      Remove
                    </button>
                  ) : null}
                </div>
              </div>
            );
          })}
        </div>

        {filtered.length === 0 ? <p className="empty">Nothing matches that search.</p> : null}
      </div>

      <div className="panel">
        <div className="panel-head">
          <h2 className="panel-title">add what you install</h2>
          <span className="tag">stored on this device</span>
        </div>
        <p className="note" style={{ marginBottom: 12 }}>
          Any AI application you download — a local runtime, a self-hosted front end, a website — can be
          added here. Give it a name and an address and it joins the launcher next to everything else.
        </p>
        <div className="add-form">
          <input
            className="search-input"
            value={name}
            onChange={(event) => setName(event.target.value)}
            placeholder="Name, e.g. Pocket Inference"
            aria-label="Application name"
          />
          <input
            className="search-input"
            value={url}
            onChange={(event) => setUrl(event.target.value)}
            placeholder="Address, e.g. http://127.0.0.1:8081"
            aria-label="Application address"
          />
          <select
            className="search-input"
            value={customCategory}
            onChange={(event) => setCustomCategory(event.target.value as CatalogCategory)}
            aria-label="Category"
          >
            {CATEGORIES.map((entry) => (
              <option key={entry.id} value={entry.id}>
                {entry.label}
              </option>
            ))}
          </select>
          <button type="button" className="btn primary" onClick={addCustom}>
            Add to launcher
          </button>
        </div>
        {formError ? <p className="empty" style={{ paddingTop: 8 }}>{formError}</p> : null}
        {custom.length > 0 ? (
          <p className="check-foot" style={{ paddingBottom: 0 }}>
            {custom.length} of your own {custom.length === 1 ? 'entry' : 'entries'} in the launcher. They stay
            in this browser, and ISI keeps using them after a restart.
          </p>
        ) : null}
      </div>
    </div>
  );
}
