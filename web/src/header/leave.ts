import { isLeaveBlocked } from '../app/navigation';
import type { ApiClient } from '../data';
import type { ReloadWork } from './ReloadBoundary';

export type ReloadOutcome = 'reloaded' | 'declined' | 'aborted' | 'busy' | 'failed';

export function rememberFocus() {
  const focus = document.activeElement;
  const field = focus instanceof HTMLInputElement || focus instanceof HTMLTextAreaElement ? focus : undefined;
  const selection = field ? [field.selectionStart, field.selectionEnd, field.selectionDirection] as const : undefined;
  return () => {
    if (!(focus instanceof HTMLElement) || !focus.isConnected) return;
    focus.focus({ preventScroll: true });
    if (field && selection && selection[0] !== null && selection[1] !== null) field.setSelectionRange(selection[0], selection[1], selection[2] ?? undefined);
  };
}
export async function performReload({ works, signal, language, api, dirty, confirm, reload }: {
  works: Set<ReloadWork>; signal: AbortSignal; language?: string; api: ApiClient;
  dirty: () => boolean; confirm: () => Promise<boolean>; reload: () => void;
}): Promise<'reloaded' | 'declined' | 'aborted'> {
  if (isLeaveBlocked()) return 'aborted';
  let abort: (() => void) | undefined;
  const cancelled = new Promise<false>(resolve => { abort = () => resolve(false); signal.addEventListener('abort', abort, { once: true }); });
  try {
    const settled = await Promise.race([Promise.all([...works].map(work => work.settle())), cancelled]);
    if (settled === false || signal.aborted) return 'aborted';
    if (dirty() || [...works].some(work => work.dirty())) {
      const accepted = await Promise.race([confirm(), cancelled]);
      if (signal.aborted) return 'aborted';
      if (!accepted) return 'declined';
    }
    if (language) await api.post('/settings/language', { language }, { signal });
    if (signal.aborted || isLeaveBlocked()) return 'aborted';
    reload();
    return 'reloaded';
  } finally { if (abort) signal.removeEventListener('abort', abort); }
}
