import { ChatMessageList, ChatSystemMessage } from '@astryxdesign/core/Chat';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { useApi, useConsoleData, useDataSelector } from '../../../data';
import { Callout } from '../../../parts/surfaces';
import { executeQueueCommand } from '../../chat-files';
import type { QueueAction } from '../../chat-files';
import { PhotoViewerProvider, useOptionalPhotoViewer } from '../../chat-photo';
import type { PhotoScope } from '../../chat-photo';
import type { TimelineItem } from '../timeline';
import { pendingTurn } from '../types';
import { annotateTimelineDays, collectSentPhotos } from './format';
import { useMarkRead } from './readMark';
import { DateDivider, TimeMark } from './TimeMark';
import { TurnRow } from './TurnRow';
import { LocalBubble } from './UserTurn';
import type { ForwardProject, TranscriptChat, TranscriptOptions, TranscriptTurn } from './types';
import './turns.css';

function PhotoBoundary({ scope, children }: { scope: PhotoScope; children: ReactNode }) {
  const existing = useOptionalPhotoViewer();
  return existing ? <>{children}</> : <PhotoViewerProvider scope={scope}>{children}</PhotoViewerProvider>;
}

function useStoreProjects(override?: readonly ForwardProject[]): readonly ForwardProject[] {
  return useDataSelector(useCallback(state => {
    if (override) return override;
    return Object.entries(state.sources).map(([id, snapshot]) => ({
      id,
      name: typeof snapshot.project?.name === 'string' && snapshot.project.name ? snapshot.project.name : id,
    }));
  }, [override]));
}

function queueTurnKey(scopeKey: string, turnId: number): string {
  return `${scopeKey}:${turnId}`;
}

function useDefaultQueueAction({ chatId, project, externalBusy, onQueueAction, onQueueEdit }: {
  chatId?: number;
  project: string;
  externalBusy: boolean;
  onQueueAction?: (turn: TranscriptTurn, action: QueueAction) => void;
  onQueueEdit?: (turn: TranscriptTurn) => void;
}) {
  const api = useApi(), store = useConsoleData();
  const [busyKeys, setBusyKeys] = useState<ReadonlySet<string>>(() => new Set());
  const busyRef = useRef(new Set<string>());
  const [error, setError] = useState<{ key: string; message: string } | null>(null);
  const scopeKey = `${project}:${chatId ?? 0}`;
  const [prevScope, setPrevScope] = useState(scopeKey);
  if (prevScope !== scopeKey) {
    setPrevScope(scopeKey);
    setError(null);
  }
  const currentKey = useRef(scopeKey), mountedRef = useRef(true);
  useEffect(() => { currentKey.current = scopeKey; }, [scopeKey]);
  useEffect(() => {
    mountedRef.current = true;
    return () => { mountedRef.current = false; };
  }, []);

  const canHandleDefault = Boolean(chatId && chatId > 0);
  const isTurnPending = (turnId: number) => !onQueueAction && busyKeys.has(queueTurnKey(scopeKey, turnId));
  const isTurnLocked = (turnId: number) => externalBusy || (!onQueueAction && (!canHandleDefault || isTurnPending(turnId)));

  const handle = (turn: TranscriptTurn, action: QueueAction) => {
    if (onQueueAction) {
      if (!externalBusy) onQueueAction(turn, action);
      return;
    }
    const turnKey = queueTurnKey(scopeKey, turn.id);
    if (!canHandleDefault || externalBusy || busyRef.current.has(turnKey)) return;
    if (action === 'edit') { onQueueEdit?.(turn); return; }
    const captured = scopeKey;
    const isCurrent = () => mountedRef.current && currentKey.current === captured;
    busyRef.current.add(turnKey);
    setBusyKeys(new Set(busyRef.current));
    setError(prev => (prev?.key === captured ? null : prev));
    void executeQueueCommand(api, {
      action, chatId: chatId!, turn, source: project, isCurrent,
      reload: async () => { store.tables({ project, tables: ['design_turns'] }); },
    }).catch(failure => {
      if (isCurrent()) {
        setError({ key: captured, message: failure instanceof Error ? failure.message : String(failure) });
      }
    }).finally(() => {
      busyRef.current.delete(turnKey);
      if (mountedRef.current) setBusyKeys(new Set(busyRef.current));
    });
  };
  return { isTurnPending, isTurnLocked, error: error?.key === scopeKey ? error.message : '', handle };
}

export type ChatTranscriptProps = TranscriptOptions & {
  items: readonly TimelineItem[];
  turns: readonly TranscriptTurn[];
  chat?: TranscriptChat;
  project: string;
  active: boolean;
  live?: number;
};

export function ChatTranscript(props: ChatTranscriptProps) {
  const { items, turns, chat, project, active, live, localRequests,
    activeLocalKey, onLocalAction, editingTurnId, queueBusy, hasAccepted, isComposing,
    onQueueAction, onQueueEdit, profile, projects: projectOverride, allPhotos: photosOverride } = props;
  useMarkRead({ chatId: chat?.id, chatProject: chat?.project, project, turns, active });
  const projects = useStoreProjects(projectOverride);
  const allPhotos = useMemo(() => photosOverride ?? collectSentPhotos(turns), [photosOverride, turns]);
  const annotated = useMemo(() => annotateTimelineDays(items), [items]);
  const hasPendingTurn = useMemo(
    () => turns.some(turn => turn.delivery !== 'cancelled' && pendingTurn(turn)),
    [turns],
  );
  const photoScope = useMemo<PhotoScope>(() => ({ source: project, chatId: chat?.id ?? 0 }), [project, chat?.id]);
  const scopeKey = `${project}:${chat?.id ?? 0}`;
  const [appliedTurns, setAppliedTurns] = useState<ReadonlySet<string>>(() => new Set());
  const markApplied = useCallback((turnId: number) => {
    const key = `${scopeKey}:${turnId}`;
    setAppliedTurns(prev => (prev.has(key) ? prev : new Set(prev).add(key)));
  }, [scopeKey]);
  const queue = useDefaultQueueAction({
    chatId: chat?.id, project, externalBusy: Boolean(queueBusy), onQueueAction, onQueueEdit,
  });

  return <PhotoBoundary scope={photoScope}>
    {queue.error && <Callout kind="error">{queue.error}</Callout>}
    <ChatMessageList isStreaming={Boolean(live)}>
      {annotated.map(entry => (
        <div key={entry.key} data-reading-key={entry.key}>
          {entry.kind === 'news'
            ? <>
              <DateDivider day={entry.dayDivider} />
              <ChatSystemMessage className="chat-notice">
                <span><TimeMark at={entry.item.at} /> · <a href={entry.item.news.href} data-user="">{entry.item.news.text}</a></span>
              </ChatSystemMessage>
            </>
            : <TurnRow turn={entry.turn} turns={turns} chat={chat} project={project} active={active} live={live === entry.turn.id}
              scope={photoScope} allPhotos={allPhotos} scopeKey={scopeKey}
              userDayDivider={entry.userDayDivider} answerDayDivider={entry.answerDayDivider}
              hasPendingTurn={hasPendingTurn} editing={editingTurnId === entry.turn.id}
              queueBusy={queue.isTurnLocked(entry.turn.id)} queuePending={queue.isTurnPending(entry.turn.id)}
              hasAccepted={hasAccepted} isComposing={isComposing}
              canEdit={Boolean(onQueueAction || onQueueEdit)} onQueueAction={queue.handle}
              profile={profile} projects={projects}
              applied={appliedTurns.has(`${scopeKey}:${entry.turn.id}`)} appliedTurns={appliedTurns} onApplied={markApplied} />}
        </div>
      ))}
      {localRequests?.map(request => (
        <LocalBubble key={request.payload.request_id} request={request}
          activeKey={activeLocalKey ?? request.key} scope={photoScope}
          scopeKey={scopeKey} onAction={onLocalAction} />
      ))}
    </ChatMessageList>
  </PhotoBoundary>;
}
