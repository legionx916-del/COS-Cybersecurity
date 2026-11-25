'use client';

export class ApiError extends Error {
  status: number;
  code?: string;

  constructor(message: string, status: number, code?: string) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
  }
}

// Every console request goes through the same-origin bridge. A 401 means the
// session is gone: callers send the operator back to the sign-in screen.
export async function api<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(`/api/connect/${path.replace(/^\/+/, '')}`, {
    cache: 'no-store',
    ...init,
    headers: {
      ...(init?.body ? { 'Content-Type': 'application/json' } : {}),
      ...((init?.headers as Record<string, string> | undefined) ?? {}),
    },
  });
  const text = await response.text();
  let data: unknown = {};
  try {
    data = text ? JSON.parse(text) : {};
  } catch {
    data = { error: text.slice(0, 300) };
  }
  if (!response.ok) {
    const payload = data as { error?: string; code?: string };
    throw new ApiError(payload?.error ?? `request failed with HTTP ${response.status}`, response.status, payload?.code);
  }
  return data as T;
}

export function formatMoney(cents: number, currency: string): string {
  if (!Number.isFinite(cents)) return '—';
  try {
    return new Intl.NumberFormat('en-US', { style: 'currency', currency: currency || 'USD', maximumFractionDigits: 0 }).format(cents / 100);
  } catch {
    return `${(cents / 100).toLocaleString()} ${currency}`;
  }
}

export function formatDate(value?: string | null): string {
  if (!value) return '—';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return date.toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });
}
