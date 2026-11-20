import { useEffect, useRef } from 'react';
import { useApi } from '../../../data';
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
  const inFlight = useRef(new Set<string>());
  const ids = unreadTurnIds(turns);
  const signature = ids.join(',');
  const matchesProject = !chatProject || chatProject === project;

  useEffect(() => {
    if (!active || !chatId || chatId <= 0 || !matchesProject || !signature) return;
    const key = `${project}:${chatId}:${signature}`;
    const pending = inFlight.current;
    if (pending.has(key)) return;
    pending.add(key);
    const turnIds = signature.split(',').map(Number);
    // Unread badges already signal failure; do not disturb the user with a toast.
    void api.post('/design/read', { chat: chatId, turns: turnIds }, { project })
      .catch(() => {})
      .finally(() => { pending.delete(key); });
  }, [api, active, chatId, matchesProject, project, signature]);
}
