import { t } from '../../../app/language';
import { AssistantApprovals, AssistantIdentity, AssistantUndo } from '../../assistant';
import type { AssistantProfile } from '../../assistant';
import { CopyBodyButton, turnCopyText } from '../../chat-files';
import type { ChatAttachment, QueueAction } from '../../chat-files';
import type { PhotoScope } from '../../chat-photo';
import type { TurnSlots } from '../TurnSeat';
import { AnswerBubble } from './AnswerBubble';
import { DecisionCard } from './DecisionCard';
import { DateDivider, TimeMark } from './TimeMark';
import { UserTurn } from './UserTurn';
import type { ForwardProject, RenderChoice, TranscriptChat, TranscriptTurn } from './types';

function TaskQuestionTurn({ turn, scopeKey, userDayDivider }: {
  turn: TranscriptTurn;
  scopeKey: string;
  userDayDivider?: string;
}) {
  return <article className="chat-turn" data-thread-turn={turn.id}>
    <DateDivider day={userDayDivider} />
    <div className="chat-answer chat-task-question" data-message={`${turn.id}:answer`}>
      <div className="chat-answer-column">
        <div className="chat-bubble theirs">
          <small className="chat-task-question-label">{t('Task 질문')}</small>
          <p data-user="" className="chat-message">{turn.answer ?? ''}</p>
          <div className="chat-bubble-meta">
            <CopyBodyButton kind="answer" copyId={turn.id} scopeKey={scopeKey} getText={() => turnCopyText(turn, 'answer')} />
            <TimeMark at={turn.answered_at} />
          </div>
        </div>
        <div className="chat-task-answer-status" data-task-answer-status="">{turn.task_answer_status ?? ''}</div>
      </div>
    </div>
  </article>;
}

function hasAnswerContent(turn: TranscriptTurn, slots: TurnSlots): boolean {
  return Boolean(
    slots.progress || slots.response || turn.answer || turn.error
    || turn.asks?.length || turn.blocked?.length
    || turn.undo?.length || turn.undo_result || turn.decision?.questions?.length,
  );
}

export type TurnRowProps = {
  turn: TranscriptTurn;
  turns: readonly TranscriptTurn[];
  slots: TurnSlots;
  chat?: TranscriptChat;
  project: string;
  scope?: PhotoScope;
  allPhotos?: readonly ChatAttachment[];
  scopeKey: string;
  userDayDivider?: string;
  answerDayDivider?: string;
  hasPendingTurn: boolean;
  editing?: boolean;
  queueBusy?: boolean;
  hasAccepted?: boolean;
  isComposing?: boolean;
  canEdit: boolean;
  onQueueAction: (turn: TranscriptTurn, action: QueueAction) => void;
  renderChoice?: RenderChoice;
  profile?: Pick<AssistantProfile, 'name' | 'avatar'>;
  projects: readonly ForwardProject[];
};

export function TurnRow({ turn, turns, slots, chat, project, scope, allPhotos, scopeKey,
  userDayDivider, answerDayDivider, hasPendingTurn, editing, queueBusy, hasAccepted,
  isComposing, canEdit, onQueueAction, renderChoice, profile, projects }: TurnRowProps) {
  if (turn.kind === 'task_question') {
    return <TaskQuestionTurn turn={turn} scopeKey={scopeKey} userDayDivider={userDayDivider} />;
  }
  const hasBubble = Boolean(turn.answer || turn.error || slots.response);
  const showAnswer = hasAnswerContent(turn, slots);
  return <article className="chat-turn" data-thread-turn={turn.id}>
    <DateDivider day={userDayDivider} />
    <UserTurn turn={turn} chat={chat} project={project} scope={scope} allPhotos={allPhotos} scopeKey={scopeKey}
      hasPendingTurn={hasPendingTurn} editing={editing} queueBusy={queueBusy} hasAccepted={hasAccepted}
      isComposing={isComposing} canEdit={canEdit} onQueueAction={onQueueAction} />
    <DateDivider day={answerDayDivider} />
    {showAnswer && (
      <div className="chat-answer" data-message={`${turn.id}:answer`} data-has-bubble={hasBubble || undefined}>
        {hasBubble && <div className="chat-avatar"><AssistantIdentity profile={profile} photoOnly /></div>}
        <div className="chat-answer-column">
          {slots.progress}
          <AssistantApprovals turn={turn} project={project} />
          {slots.response}
          <AnswerBubble turn={turn} chatId={chat?.id} project={project} scopeKey={scopeKey} projects={projects} />
          <AssistantUndo turn={turn} project={project} />
          <DecisionCard turn={turn} turns={turns} pending={chat?.pending_choice === turn.id}
            project={project} chatId={chat?.id} allPhotos={allPhotos} scope={scope} renderChoice={renderChoice} />
        </div>
      </div>
    )}
  </article>;
}
