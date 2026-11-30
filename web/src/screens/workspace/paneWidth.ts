import { useCallback, useRef } from 'react';
import type { KeyboardEvent as ReactKeyboardEvent, PointerEvent as ReactPointerEvent } from 'react';
import { readPreference, writePreference } from '../../shell/environment';

export const CHAT_WIDTH_KEY = 'workspace:chat-width';
export const DEFAULT_CHAT_WIDTH = 460;
export const MIN_CHAT_WIDTH = 340;
export const MAX_CHAT_WIDTH = 760;
export const MIN_PROGRESS_WIDTH = 240;
export const SEPARATOR_WIDTH = 1;
export const CHAT_WIDTH_STEP = 20;

export function clampChatWidth(width: number): number {
  return Math.min(MAX_CHAT_WIDTH, Math.max(MIN_CHAT_WIDTH, Math.round(width)));
}

export function chatWidthRange(containerWidth: number): { readonly min: number; readonly max: number } {
  if (!Number.isFinite(containerWidth) || containerWidth <= 0) {
    return { min: MIN_CHAT_WIDTH, max: MAX_CHAT_WIDTH };
  }
  const available = Math.floor(containerWidth - MIN_PROGRESS_WIDTH - SEPARATOR_WIDTH);
  return {
    min: MIN_CHAT_WIDTH,
    max: Math.min(MAX_CHAT_WIDTH, Math.max(MIN_CHAT_WIDTH, available)),
  };
}

export function effectiveChatWidth(preferred: number, containerWidth: number): number {
  const { min, max } = chatWidthRange(containerWidth);
  return Math.min(max, Math.max(min, Math.round(preferred)));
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

export function useChatPaneResize(
  preferredWidth: number,
  setPreferredWidth: (width: number) => void,
  containerWidth: number,
) {
  const range = chatWidthRange(containerWidth);
  const width = effectiveChatWidth(preferredWidth, containerWidth);
  const drag = useRef<{ id: number; x: number; startWidth: number; restorePreferred: number } | null>(null);

  const commit = useCallback((value: number) => {
    setPreferredWidth(effectiveChatWidth(value, containerWidth));
  }, [containerWidth, setPreferredWidth]);

  const onKeyDown = useCallback((event: ReactKeyboardEvent<HTMLDivElement>) => {
    let next: number | null = null;
    if (event.key === 'ArrowLeft') next = width + CHAT_WIDTH_STEP;
    else if (event.key === 'ArrowRight') next = width - CHAT_WIDTH_STEP;
    else if (event.key === 'Home') next = range.min;
    else if (event.key === 'End') next = range.max;
    if (next === null) return;
    event.preventDefault();
    commit(next);
  }, [width, range.min, range.max, commit]);

  const onPointerDown = useCallback((event: ReactPointerEvent<HTMLDivElement>) => {
    if (event.pointerType === 'mouse' && event.button !== 0) return;
    event.preventDefault();
    drag.current = { id: event.pointerId, x: event.clientX, startWidth: width, restorePreferred: preferredWidth };
    try { event.currentTarget.setPointerCapture?.(event.pointerId); } catch { /* Ignore capture failures. */ }
  }, [width, preferredWidth]);

  const onPointerMove = useCallback((event: ReactPointerEvent<HTMLDivElement>) => {
    const session = drag.current;
    if (session?.id !== event.pointerId) return;
    commit(session.startWidth + (session.x - event.clientX));
  }, [commit]);

  const onPointerCancel = useCallback((event: ReactPointerEvent<HTMLDivElement>) => {
    const session = drag.current;
    if (session?.id !== event.pointerId) return;
    drag.current = null;
    setPreferredWidth(session.restorePreferred);
  }, [setPreferredWidth]);

  const finish = useCallback((event: ReactPointerEvent<HTMLDivElement>) => {
    if (drag.current?.id === event.pointerId) drag.current = null;
  }, []);

  return {
    width,
    min: range.min,
    max: range.max,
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
