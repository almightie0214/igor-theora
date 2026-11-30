import { useCallback, useEffect, useRef, useState } from 'react';
import type { KeyboardEvent as ReactKeyboardEvent, PointerEvent as ReactPointerEvent } from 'react';
import { readPreference, writePreference } from '../../shell/environment';

export const CHAT_WIDTH_KEY = 'workspace:chat-width';
export const DEFAULT_CHAT_WIDTH = 460;
export const MIN_CHAT_WIDTH = 340;
export const MAX_CHAT_WIDTH = 760;
export const CHAT_WIDTH_STEP = 20;

const widthListeners = new Set<(width: number) => void>();

export function clampChatWidth(width: number): number {
  return Math.min(MAX_CHAT_WIDTH, Math.max(MIN_CHAT_WIDTH, Math.round(width)));
}

export function readChatWidth(): number {
  const raw = readPreference(CHAT_WIDTH_KEY);
  if (raw === null || raw.trim() === '') return DEFAULT_CHAT_WIDTH;
  const parsed = Number(raw);
  return Number.isFinite(parsed) ? clampChatWidth(parsed) : DEFAULT_CHAT_WIDTH;
}

export function writeChatWidth(width: number): number {
  const next = clampChatWidth(width);
  writePreference(CHAT_WIDTH_KEY, String(next));
  return next;
}

export function useChatPaneWidth() {
  const [width, setWidth] = useState<number>(() => readChatWidth());
  const drag = useRef<{ id: number; x: number; startWidth: number } | null>(null);

  useEffect(() => {
    const sync = (next: number) => setWidth(next);
    widthListeners.add(sync);
    return () => { widthListeners.delete(sync); };
  }, []);

  const commit = useCallback((value: number) => {
    const next = writeChatWidth(value);
    setWidth(next);
    widthListeners.forEach(listener => listener(next));
  }, []);

  const onKeyDown = useCallback((event: ReactKeyboardEvent<HTMLDivElement>) => {
    let next: number | null = null;
    if (event.key === 'ArrowLeft') next = width + CHAT_WIDTH_STEP;
    else if (event.key === 'ArrowRight') next = width - CHAT_WIDTH_STEP;
    else if (event.key === 'Home') next = MIN_CHAT_WIDTH;
    else if (event.key === 'End') next = MAX_CHAT_WIDTH;
    if (next === null) return;
    event.preventDefault();
    commit(next);
  }, [width, commit]);

  const onPointerDown = useCallback((event: ReactPointerEvent<HTMLDivElement>) => {
    if (event.pointerType === 'mouse' && event.button !== 0) return;
    event.preventDefault();
    drag.current = { id: event.pointerId, x: event.clientX, startWidth: width };
    try { event.currentTarget.setPointerCapture?.(event.pointerId); } catch { /* Ignore capture failures. */ }
  }, [width]);

  const onPointerMove = useCallback((event: ReactPointerEvent<HTMLDivElement>) => {
    const session = drag.current;
    if (session?.id !== event.pointerId) return;
    commit(session.startWidth + (session.x - event.clientX));
  }, [commit]);

  const onPointerCancel = useCallback((event: ReactPointerEvent<HTMLDivElement>) => {
    const session = drag.current;
    if (session?.id !== event.pointerId) return;
    drag.current = null;
    commit(session.startWidth);
  }, [commit]);

  const finish = useCallback((event: ReactPointerEvent<HTMLDivElement>) => {
    if (drag.current?.id === event.pointerId) drag.current = null;
  }, []);

  return {
    width,
    handle: {
      onKeyDown,
      onPointerDown,
      onPointerMove,
      onPointerCancel,
      onPointerUp: finish,
      onLostPointerCapture: finish,
    },
  };
}
