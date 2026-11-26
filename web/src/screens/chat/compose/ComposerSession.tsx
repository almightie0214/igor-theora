import { createContext, useContext } from 'react';
import type { ReactNode } from 'react';
import { useChatSession } from '../session';
import type { TimelineItem } from '../timeline';
import { ChatTranscript } from '../turns';
import type { ChatTranscriptProps } from '../turns/ChatTranscript';
import type { LocalRequest as TranscriptRequest, TranscriptOptions, TranscriptTurn } from '../turns/types';
import { canStartQueueEdit, executeQueueEdit } from '../../chat-files';
import type { Turn } from '../types';
import { PhotoViewerProvider, useOptionalPhotoViewer } from '../../chat-photo';
import { useComposer } from './useComposer';
import type { Composer } from './useComposer';

const ComposerContext = createContext<Composer | null>(null);
export const useOptionalComposer = () => useContext(ComposerContext);
export function ComposerSession({ children }: { children: ReactNode }) {
  const session = useChatSession();
  return session.target?.project && session.target.kind !== 'notice'
    ? <ConnectedSession>{children}</ConnectedSession> : children;
}
function ConnectedSession({ children }: { children: ReactNode }) {
  const composer = useComposer(), existingViewer = useOptionalPhotoViewer();
  const content = <ComposerContext value={composer}>{children}</ComposerContext>;
  return existingViewer ? content : <PhotoViewerProvider scope={{ source: composer.target.project, chatId: composer.chat ?? 0 }}>{content}</PhotoViewerProvider>;
}
async function startEdit(c: Composer, turn: Turn) {
  const slot = c.owner.slot(c.key), initial = c.owner.get(slot);
  if (!initial.ready || initial.busy || initial.accepted) return;
  const canStart = () => {
    const state = c.owner.get(slot);
    return state.ready && !c.current().pendingChoice && canStartQueueEdit({ composing: state.composing,
      pendingSend: state.draft.requests.some(r => r.state !== 'rejected'), editing: !!state.draft.edit, text: state.draft.text, files: state.draft.files });
  };
  c.owner.patch(slot, { busy: true, error: '' });
  try {
    const revision = initial.revision;
    const result = await executeQueueEdit(c.api, { turn, source: c.target.project, canStart,
      isCurrent: () => c.isCurrent() && c.owner.get(slot).revision === revision, waitIdle: () => c.owner.files.whenIdle() });
    if (result && c.owner.change(slot, { text: result.text, files: result.files, edit: result.target })) c.focus();
  } catch (error) { c.owner.patch(slot, { error: error instanceof Error ? error.message : String(error) }); }
  finally { c.owner.patch(slot, { busy: false }); }
}
function mergeAccepted(
  items: readonly TimelineItem[],
  turns: readonly TranscriptTurn[],
  accepted?: Turn,
): { items: readonly TimelineItem[]; turns: readonly TranscriptTurn[] } {
  if (!accepted) return { items, turns };
  const existing = turns.find(turn => turn.id === accepted.id);
  if (existing) {
    if ((existing.edit_version ?? 0) >= (accepted.edit_version ?? 0)) return { items, turns };
    return {
      turns: turns.map(turn => (turn.id === accepted.id ? accepted : turn)),
      items: items.map(item => (item.kind === 'turn' && item.turn.id === accepted.id ? { ...item, turn: accepted } : item)),
    };
  }
  return {
    turns: [...turns, accepted],
    items: [...items, { kind: 'turn', key: `turn:${accepted.id}`, at: accepted.created_at ?? '', turn: accepted }],
  };
}

export function ComposerTranscript(props: ChatTranscriptProps) {
  const c = useOptionalComposer();
  if (!c) return <ChatTranscript {...props} />;
  const merged = mergeAccepted(props.items, props.turns, c.entry.accepted);
  const localRequests = c.entry.draft.requests.map(request => ({ ...request, key: c.key }));
  const localAction = (request: TranscriptRequest) => {
    const slot = c.owner.slot(c.key), stored = c.owner.get(slot).draft.requests.find(r => r.payload.request_id === request.payload.request_id);
    if (!stored || c.owner.get(slot).busy) return;
    void (stored.state === 'uncertain' ? c.actions.retry(slot, stored, c.accepted)
      : c.owner.restore(slot, stored, c.isCurrent).then(restored => { if (restored && c.isCurrent()) c.focus(); }))
      .catch(error => c.owner.patch(slot, { error: String(error) }));
  };
  const options: TranscriptOptions = { localRequests, activeLocalKey: c.key, onLocalAction: localAction,
    editingTurnId: c.entry.draft.edit?.id, queueBusy: c.entry.busy, hasAccepted: !!c.entry.accepted,
    isComposing: c.entry.composing, onQueueEdit: c.entry.ready ? turn => { void startEdit(c, turn); } : undefined,
    profile: props.profile ?? c.assistant };
  return <ChatTranscript {...props} {...options} items={merged.items} turns={merged.turns} />;
}
