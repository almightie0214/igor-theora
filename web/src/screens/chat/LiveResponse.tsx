import { createContext, useContext, useEffect, useMemo, useSyncExternalStore } from 'react';
import { t } from '../../app/language';
import { useConsoleData } from '../../data';
import type { EventFactory } from '../../data/events';
import { CopyBodyButton } from '../chat-files/CopyButton';
import { streamCopyText } from '../chat-files/copy';
import { ResponseMessage } from './turns/ResponseMessage';
import type { TranscriptOptions } from './turns/types';
import { DesignStream } from './stream';
import type { StreamIdentity, StreamState } from './types';

export const ChatStreamContext = createContext<EventFactory>(path => new EventSource(path));
export function useDesignStream(identity: StreamIdentity, active: boolean) {
  const create = useContext(ChatStreamContext), store = useConsoleData();
  const { project, chat, turn, run } = identity;
  const stream = useMemo(() => new DesignStream({ project, chat, turn, run }, create,
    () => store.tables({ project, tables: ['design_turns'] })), [project, chat, turn, run, create, store]);
  useEffect(() => { if (active) return stream.start(); }, [stream, active]);
  const state = useSyncExternalStore(stream.subscribe, stream.getSnapshot, stream.getSnapshot);
  return { state, stream };
}
export function LiveResponse({ identity, active, state, stream, profile }: {
  profile?: TranscriptOptions['profile'];
  identity: StreamIdentity; active: boolean; state: StreamState; stream: DesignStream;
}) {
  const said = state.items.filter(item => item.kind === 'say' && item.text.trim());
  const replies = state.items.filter(item => item.kind === 'reply');
  const text = streamCopyText(state.items);
  return <section className="chat-stream" aria-label={t('실시간 응답 · 미확정')}>
    <small role="status">{state.status}</small>
    {!!(said.length + replies.length) && <ResponseMessage profile={profile} metadata={!!text && !state.done && (
      <div className="chat-stream-meta"><CopyBodyButton kind="stream" copyId={identity.turn}
        scopeKey={JSON.stringify(identity)} getText={() => streamCopyText(stream.getSnapshot().items)}
        isActive={() => active && !stream.getSnapshot().done} /></div>
    )}>
      {said.map(item => <div key={JSON.stringify([item.request, item.attempt, item.kind, item.item])}
        className="chat-stream-text chat-said" data-user>{item.text.trimEnd()}</div>)}
      {replies.map(item => <div key={JSON.stringify([item.request, item.attempt, item.kind, item.item])} className="chat-stream-item">
        <small>{t('답변 작성 중 · 미확정')}{item.truncated && t(' · 미리보기 한도 도달')}</small>
        <div className="chat-stream-text" data-user>{item.text.trimEnd()}</div>
      </div>)}
    </ResponseMessage>}
  </section>;
}
