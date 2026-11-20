import { useEffect, useMemo, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { useApi, useConsoleData, useDataSelector } from '../../../data';
import { Callout } from '../../../parts/surfaces';
import { executeQueueCommand } from '../../chat-files';
import type { QueueAction } from '../../chat-files';
import { PhotoViewerProvider, useOptionalPhotoViewer } from '../../chat-photo';
import type { PhotoScope } from '../../chat-photo';
import type { TimelineItem } from '../timeline';
import { TurnSeat } from '../TurnSeat';
import type { RenderTurn } from '../TurnSeat';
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
  const sources = useDataSelector(state => state.sources);
  return useMemo(() => {
    if (override) return override;
    return Object.entries(sources).map(([id, snapshot]) => ({
      id,
      name: typeof snapshot.project?.name === 'string' && snapshot.project.name ? snapshot.project.name : id,
    }));
  }, [override, sources]);
}

function useDefaultQueueAction({ chatId, project, onQueueAction }: {
  chatId?: number;
  project: string;
  onQueueAction?: (turn: TranscriptTurn, action: QueueAction) => void;
}) {
  const api = useApi(), store = useConsoleData();
  const [busyTurn, setBusyTurn] = useState<number | null>(null);
  const [error, setError] = useState<{ key: string; message: string } | null>(null);
  const key = `${project}:${chatId ?? 0}`, currentKey = useRef(key);
  useEffect(() => { currentKey.current = key; }, [key]);
  const handle = (turn: TranscriptTurn, action: QueueAction) => {
    if (onQueueAction) { onQueueAction(turn, action); return; }
    if (action === 'edit' || !chatId || busyTurn !== null) return;
    const captured = key;
    setBusyTurn(turn.id);
    setError(null);
    void executeQueueCommand(api, {
      action, chatId, turn, source: project,
      isCurrent: () => currentKey.current === captured,
      reload: async () => { store.tables({ project, tables: ['design_turns'] }); },
    }).catch(failure => {
      if (currentKey.current === captured) {
        setError({ key: captured, message: failure instanceof Error ? failure.message : String(failure) });
      }
    }).finally(() => {
      setBusyTurn(current => (current === turn.id ? null : current));
    });
  };
  return { busyTurn, error: error?.key === key ? error.message : '', handle };
}

export type ChatTranscriptProps = TranscriptOptions & {
  items: readonly TimelineItem[];
  turns: readonly TranscriptTurn[];
  chat?: TranscriptChat;
  project: string;
  active: boolean;
  live?: number;
  renderTurn?: RenderTurn;
};

export function ChatTranscript(props: ChatTranscriptProps) {
  const { items, turns, chat, project, active, live, renderTurn, renderChoice, localRequests,
    activeLocalKey, onLocalAction, editingTurnId, queueBusy, hasAccepted, isComposing,
    onQueueAction, profile, projects: projectOverride, allPhotos: photosOverride } = props;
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
  const queue = useDefaultQueueAction({ chatId: chat?.id, project, onQueueAction });

  return <PhotoBoundary scope={photoScope}>
    {queue.error && <Callout kind="error">{queue.error}</Callout>}
    {annotated.map(entry => (
      <div key={entry.key} data-reading-key={entry.key}>
        {entry.kind === 'news'
          ? <>
            <DateDivider day={entry.dayDivider} />
            <p className="chat-task-news">
              <TimeMark at={entry.item.at} /> · <a href={entry.item.news.href} data-user="">{entry.item.news.text}</a>
            </p>
          </>
          : <TurnSeat turn={entry.turn} project={project} chat={chat?.id} active={active} live={live === entry.turn.id}
            renderTurn={renderTurn ?? ((_turn, slots) => (
              <TurnRow turn={entry.turn} turns={turns} slots={slots} chat={chat} project={project}
                scope={photoScope} allPhotos={allPhotos} scopeKey={scopeKey}
                userDayDivider={entry.userDayDivider} answerDayDivider={entry.answerDayDivider}
                hasPendingTurn={hasPendingTurn} editing={editingTurnId === entry.turn.id}
                queueBusy={queueBusy || queue.busyTurn === entry.turn.id} hasAccepted={hasAccepted}
                isComposing={isComposing} canEdit={Boolean(onQueueAction)} onQueueAction={queue.handle}
                renderChoice={renderChoice} profile={profile} projects={projects} />
            ))} />}
      </div>
    ))}
    {!!localRequests?.length && (
      <div className="chat-local-messages">
        {localRequests.map(request => (
          <LocalBubble key={request.payload.request_id} request={request}
            activeKey={activeLocalKey ?? request.key} scope={photoScope}
            scopeKey={scopeKey} onAction={onLocalAction} />
        ))}
      </div>
    )}
  </PhotoBoundary>;
}
