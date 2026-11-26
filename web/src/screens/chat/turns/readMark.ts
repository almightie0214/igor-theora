import { useEffect, useRef } from 'react';
import { useApi, useDataSelector } from '../../../data';
import type { TranscriptTurn } from './types';

export function unreadTurnIds(turns: readonly TranscriptTurn[]): number[] {
  return turns
    .filter(turn => turn.delivery !== 'cancelled' && turn.unread === true)
    .map(turn => turn.id);
}

/** Mark unread turns read only while this conversation is actually visible and active. */
export function useMarkRead({ chatId, chatProject, project, turns, active }: {
  chatId?: number;
  chatProject?: string;
  project: string;
  turns: readonly TranscriptTurn[];
  active: boolean;
}) {
  const api = useApi();
  const visible = useDataSelector(state => state.visible);
  const inFlight = useRef(new Set<string>());
  const done = useRef(new Set<string>());
  const ids = unreadTurnIds(turns);
  const signature = ids.join(',');
  const matchesProject = !chatProject || chatProject === project;

  useEffect(() => {
    const completed = done.current;
    if (!signature) { completed.clear(); return; }
    if (!active || !visible || !chatId || chatId <= 0 || !matchesProject) return;
    const key = `${project}:${chatId}:${signature}`;
    const pending = inFlight.current;
    if (pending.has(key) || completed.has(key)) return;
    pending.add(key);
    const turnIds = signature.split(',').map(Number);
    // Unread badges already signal failure; do not disturb the user with a toast.
    void api.post('/design/read', { chat: chatId, turns: turnIds }, { project })
      .then(() => { completed.add(key); })
      .catch(() => {})
      .finally(() => { pending.delete(key); });
  }, [api, active, visible, chatId, matchesProject, project, signature, turns]);
}
