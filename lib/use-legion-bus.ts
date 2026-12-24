'use client';

import { useCallback, useEffect, useRef, useState } from 'react';
import {
  isServerMessage,
  type DecisionRecord,
  type JoinRecord,
  type KernelInfo,
  type LegionEvent,
  type RefusalRecord,
  type SandboxDescriptor,
  type ServerMessage,
} from './legion-types';

const RECONNECT_BASE_MS = 500;
const RECONNECT_MAX_MS = 15000;
const EVENT_BUFFER = 60;

export type BusStatus = 'connecting' | 'connected' | 'disconnected';

export interface DispatchReply {
  event: LegionEvent;
  source: string;
  target: string;
  result: Record<string, unknown>;
}

export interface LegionBus {
  status: BusStatus;
  url: string;
  retryIn: number;
  attempt: number;
  join: JoinRecord | null;
  events: LegionEvent[];
  sandboxes: SandboxDescriptor[];
  kernel: KernelInfo | null;
  published: number;
  dropped: number;
  decision: DecisionRecord | null;
  refusal: RefusalRecord | null;
  lastDispatch: DispatchReply | null;
  send: (message: Record<string, unknown>) => boolean;
}

/** Resolves the socket URL: an explicit env var wins, otherwise the runtime on port 8000. */
export function legionSocketUrl(): string {
  const explicit = process.env.NEXT_PUBLIC_LEGION_WS_URL;
  if (explicit) return explicit;
  if (typeof window === 'undefined') return 'ws://127.0.0.1:8000/ws/legion';
  const scheme = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
  return `${scheme}//${window.location.hostname}:8000/ws/legion`;
}

export function useLegionBus(): LegionBus {
  const [status, setStatus] = useState<BusStatus>('connecting');
  const [url, setUrl] = useState('');
  const [retryIn, setRetryIn] = useState(0);
  const [attempt, setAttempt] = useState(0);
  const [join, setJoin] = useState<JoinRecord | null>(null);
  const [events, setEvents] = useState<LegionEvent[]>([]);
  const [sandboxes, setSandboxes] = useState<SandboxDescriptor[]>([]);
  const [kernel, setKernel] = useState<KernelInfo | null>(null);
  const [published, setPublished] = useState(0);
  const [dropped, setDropped] = useState(0);
  const [decision, setDecision] = useState<DecisionRecord | null>(null);
  const [refusal, setRefusal] = useState<RefusalRecord | null>(null);
  const [lastDispatch, setLastDispatch] = useState<DispatchReply | null>(null);

  const socketRef = useRef<WebSocket | null>(null);
  const lastEpoch = useRef(-1);
  const attemptRef = useRef(0);
  const reconnectRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const countdownRef = useRef<ReturnType<typeof setInterval> | null>(null);
  const manualClose = useRef(false);

  const applyMessage = useCallback((message: ServerMessage) => {
    switch (message.type) {
      case 'snapshot': {
        lastEpoch.current = message.epoch;
        setJoin(message.join);
        setSandboxes(message.sandboxes);
        setKernel(message.kernel);
        setPublished(message.published);
        setEvents(message.events.slice(-EVENT_BUFFER));
        break;
      }
      case 'event': {
        const event = message.event;
        if (event.epoch <= lastEpoch.current) {
          setDropped((count) => count + 1);
          console.warn(`legion: dropped out-of-order event ${event.event_id} (epoch ${event.epoch} after ${lastEpoch.current})`);
          break;
        }
        lastEpoch.current = event.epoch;
        setEvents((previous) => [...previous, event].slice(-EVENT_BUFFER));
        break;
      }
      case 'join': {
        setJoin(message.join);
        setDecision(message.decision);
        break;
      }
      case 'join_result': {
        setJoin(message.join);
        setDecision(message.decision);
        setRefusal(message.ok ? null : message.error);
        break;
      }
      case 'join_all_result': {
        setJoin(message.join);
        const last = message.results.length > 0 ? message.results[message.results.length - 1] : null;
        if (last) setDecision(last.decision);
        const failed = message.results.find((entry) => !entry.ok);
        setRefusal(failed ? failed.error : null);
        break;
      }
      case 'dispatch_result': {
        setLastDispatch({
          event: message.event,
          source: message.source,
          target: message.target,
          result: message.result,
        });
        setRefusal(null);
        break;
      }
      case 'refusal': {
        setRefusal({ code: message.code, message: message.message });
        break;
      }
      case 'dropped': {
        setDropped((count) => count + 1);
        console.warn(`legion: server dropped event ${message.event_id} (epoch ${message.epoch})`);
        break;
      }
      case 'pong':
        break;
      default:
        break;
    }
  }, []);

  const connect = useCallback(() => {
    if (typeof window === 'undefined' || manualClose.current) return;

    const target = legionSocketUrl();
    setUrl(target);
    setStatus((previous) => (previous === 'connected' ? previous : 'connecting'));

    let socket: WebSocket;
    try {
      socket = new WebSocket(target);
    } catch (error) {
      console.error('legion: could not open the socket', error);
      setStatus('disconnected');
      return;
    }
    socketRef.current = socket;

    socket.onopen = () => {
      attemptRef.current = 0;
      setAttempt(0);
      setRetryIn(0);
      setStatus('connected');
      if (countdownRef.current) {
        clearInterval(countdownRef.current);
        countdownRef.current = null;
      }
    };

    socket.onmessage = (event) => {
      let parsed: unknown;
      try {
        parsed = JSON.parse(String(event.data));
      } catch {
        console.warn('legion: socket sent a message that is not JSON');
        return;
      }
      if (!isServerMessage(parsed)) {
        console.warn('legion: socket sent a message without a type');
        return;
      }
      applyMessage(parsed);
    };

    socket.onerror = () => {
      console.warn(`legion: socket error against ${target}`);
    };

    socket.onclose = () => {
      socketRef.current = null;
      if (manualClose.current) return;
      setStatus('disconnected');

      const delay = Math.min(RECONNECT_MAX_MS, RECONNECT_BASE_MS * 2 ** attemptRef.current);
      attemptRef.current += 1;
      setAttempt(attemptRef.current);
      setRetryIn(Math.ceil(delay / 1000));
      const startedAt = Date.now();

      if (countdownRef.current) clearInterval(countdownRef.current);
      countdownRef.current = setInterval(() => {
        const remaining = Math.max(0, delay - (Date.now() - startedAt));
        setRetryIn(Math.ceil(remaining / 1000));
        if (remaining <= 0 && countdownRef.current) {
          clearInterval(countdownRef.current);
          countdownRef.current = null;
        }
      }, 250);

      reconnectRef.current = setTimeout(() => {
        reconnectRef.current = null;
        connect();
      }, delay);
    };
  }, [applyMessage]);

  useEffect(() => {
    manualClose.current = false;
    connect();
    return () => {
      manualClose.current = true;
      if (reconnectRef.current) clearTimeout(reconnectRef.current);
      if (countdownRef.current) clearInterval(countdownRef.current);
      const socket = socketRef.current;
      socketRef.current = null;
      if (socket && (socket.readyState === WebSocket.OPEN || socket.readyState === WebSocket.CONNECTING)) {
        socket.close();
      }
    };
  }, [connect]);

  const send = useCallback((message: Record<string, unknown>) => {
    const socket = socketRef.current;
    if (!socket || socket.readyState !== WebSocket.OPEN) {
      setRefusal({ code: 'SOCKET_NOT_OPEN', message: 'the runtime socket is not connected, so nothing was sent' });
      return false;
    }
    socket.send(JSON.stringify(message));
    return true;
  }, []);

  return {
    status,
    url,
    retryIn,
    attempt,
    join,
    events,
    sandboxes,
    kernel,
    published,
    dropped,
    decision,
    refusal,
    lastDispatch,
    send,
  };
}
