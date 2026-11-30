import { useId } from 'react';
import { ChatMessage, ChatMessageBubble, ChatSystemMessage } from '@astryxdesign/core/Chat';
import { IconButton } from '@astryxdesign/core/IconButton';
import { CircleAlert, LoaderCircle, TriangleAlert } from 'lucide-react';
import { t } from '../../../app/language';
import { SourceBox } from '../../../parts/surfaces';
import {
  CopyBodyButton, DeliveryStatusIcon, LocalAttachmentList, QueueMessage,
  SentAttachmentList, localCopyText, resolveDeliveryStatus,
  resolveQueueActionsState, turnCopyText,
} from '../../chat-files';
import type { ChatAttachment, QueueAction, QueueActionsState } from '../../chat-files';
import type { PhotoScope } from '../../chat-photo';
import { retroCardText, reviewText, reviseRevision } from './format';
import { TimeMark } from './TimeMark';
import type { LocalRequest, TranscriptChat, TranscriptTurn } from './types';

function SystemTurn({ turn }: { turn: TranscriptTurn }) {
  const text = turn.text ?? '';
  const label = turn.kind === 'review' ? reviewText(text) : t('검토 지적 반영 · {0}', reviseRevision(text));
  return <div data-message={`${turn.id}:system`}>
    <ChatSystemMessage className="chat-notice"><span>{label}</span><TimeMark at={turn.created_at} /></ChatSystemMessage>
    {turn.kind === 'revise' && (
      <details className="chat-findings">
        <summary>{t('검토 지적 보기')}</summary>
        <SourceBox text={text} format="text" />
      </details>
    )}
  </div>;
}

function BubbleContent({ turn, project, scope, allPhotos, scopeKey, applied }: {
  turn: TranscriptTurn;
  project: string;
  scope?: PhotoScope;
  allPhotos?: readonly ChatAttachment[];
  scopeKey: string;
  applied?: boolean;
}) {
  return <ChatMessage sender="user" metadata={
    <div className="chat-bubble-meta chat-user-meta">
      <CopyBodyButton kind="user" copyId={turn.id} scopeKey={scopeKey} getText={() => turnCopyText(turn, 'user')} />
      <TimeMark at={turn.created_at} />
      <DeliveryStatusIcon status={resolveDeliveryStatus(turn, Boolean(turn.applied || applied))} />
    </div>
  }>
    <ChatMessageBubble>
      {!!turn.attachments?.length && <SentAttachmentList items={turn.attachments} source={project}
        scope={scope} allPhotos={allPhotos} layout="bubble" />}
      {!!turn.text && <p data-user="" className="turn-text">{retroCardText(turn.text)}</p>}
    </ChatMessageBubble>
  </ChatMessage>;
}

export function UserTurn({ turn, chat, project, scope, allPhotos, scopeKey, hasPendingTurn,
  editing, queueBusy, queuePending, hasAccepted, isComposing, canEdit, onQueueAction, applied }: {
  turn: TranscriptTurn;
  chat?: TranscriptChat;
  project: string;
  scope?: PhotoScope;
  allPhotos?: readonly ChatAttachment[];
  scopeKey: string;
  hasPendingTurn: boolean;
  editing?: boolean;
  queueBusy?: boolean;
  queuePending?: boolean;
  hasAccepted?: boolean;
  isComposing?: boolean;
  canEdit: boolean;
  onQueueAction: (turn: TranscriptTurn, action: QueueAction) => void;
  applied?: boolean;
}) {
  if (turn.kind === 'answer') return null;
  if (turn.kind === 'review' || turn.kind === 'revise') return <SystemTurn turn={turn} />;
  const baseState = resolveQueueActionsState(turn, chat ?? {}, { hasPendingTurn, busy: queueBusy, hasAccepted });
  const queueState: QueueActionsState = canEdit ? baseState : {
    ...baseState,
    disabled: { ...baseState.disabled, edit: true },
  };
  const bubble = <BubbleContent turn={turn} project={project} scope={scope} allPhotos={allPhotos} scopeKey={scopeKey} applied={applied} />;
  const showQueuePending = Boolean(queuePending && queueState.waiting);
  return <div className="chat-user" data-message={`${turn.id}:user`} data-editing={editing ? '' : undefined}
    aria-busy={showQueuePending || undefined}>
    <QueueMessage turnId={turn.id} state={queueState} isComposing={isComposing}
      onAction={action => onQueueAction(turn, action)}>
      {bubble}
    </QueueMessage>
    {showQueuePending && (
      <small className="chat-queue-status" role="status">{t('요청 중…')}</small>
    )}
  </div>;
}

function LocalStatus({ request, onAction }: {
  request: LocalRequest;
  onAction?: (request: LocalRequest) => void;
}) {
  const reasonId = useId();
  if (request.state === 'sending') {
    const label = t('보내는 중');
    return <span className="chat-delivery-icon" role="img" tabIndex={0} aria-label={label} title={label}>
      <LoaderCircle size={14} className="chat-spin" aria-hidden />
    </span>;
  }
  const label = request.state === 'uncertain'
    ? t('전송 결과 미확인 · 눌러서 다시 확인')
    : t('보내지 못함 · 눌러서 입력칸으로 되돌리기');
  return <>
    <IconButton variant="ghost" size="sm" className="chat-local-action" label={label} tooltip={label}
      icon={request.state === 'rejected' ? <CircleAlert size={14} /> : <TriangleAlert size={14} />}
      aria-describedby={request.reason ? reasonId : undefined} onClick={() => onAction?.(request)} />
    {request.reason && <span id={reasonId} className="chat-sr">{request.reason}</span>}
  </>;
}

export function LocalBubble({ request, activeKey, scope, scopeKey, onAction }: {
  request: LocalRequest;
  activeKey: string;
  scope?: PhotoScope;
  scopeKey: string;
  onAction?: (request: LocalRequest) => void;
}) {
  return <ChatMessage sender="user" data-local={request.payload.request_id} data-state={request.state} metadata={
    <div className="chat-bubble-meta chat-user-meta">
      <CopyBodyButton kind="local" copyId={request.payload.request_id} scopeKey={scopeKey}
        getText={() => localCopyText(request, activeKey)} />
      <TimeMark at={request.at} />
      <LocalStatus request={request} onAction={onAction} />
    </div>
  }>
    <ChatMessageBubble>
      {!!request.files.length && <LocalAttachmentList files={request.files} scope={scope} />}
      {!!request.payload.text && <p data-user="" className="turn-text">{request.payload.text}</p>}
    </ChatMessageBubble>
  </ChatMessage>;
}
