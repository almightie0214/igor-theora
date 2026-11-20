import { t } from '../../../app/language';
import { AssistantApprovals, AssistantIdentity, AssistantUndo } from '../../assistant';
import type { AssistantProfile } from '../../assistant';
import { CopyBodyButton, turnCopyText } from '../../chat-files';
import type { ChatAttachment, QueueAction } from '../../chat-files';
import type { PhotoScope } from '../../chat-photo';
import { TurnSeat } from '../TurnSeat';
import { pendingTurn } from '../types';
import { AnswerBubble } from './AnswerBubble';
import { DecisionCard } from './DecisionCard';
import { DateDivider, TimeMark } from './TimeMark';
import { UserTurn } from './UserTurn';
import type { ForwardProject, TranscriptChat, TranscriptTurn } from './types';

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

function hasAnswerContent(turn: TranscriptTurn): boolean {
  return Boolean(
    pendingTurn(turn) || turn.run_id || turn.answer || turn.error
    || turn.asks?.length || turn.blocked?.length
    || turn.undo?.length || turn.undo_result || turn.decision?.questions?.length,
  );
}

export type TurnRowProps = {
  turn: TranscriptTurn;
  turns: readonly TranscriptTurn[];
  chat?: TranscriptChat;
  project: string;
  active: boolean;
  live: boolean;
  scope?: PhotoScope;
  allPhotos?: readonly ChatAttachment[];
  scopeKey: string;
  userDayDivider?: string;
  answerDayDivider?: string;
  hasPendingTurn: boolean;
  editing?: boolean;
  queueBusy?: boolean;
  queuePending?: boolean;
  hasAccepted?: boolean;
  isComposing?: boolean;
  canEdit: boolean;
  onQueueAction: (turn: TranscriptTurn, action: QueueAction) => void;
  profile?: Pick<AssistantProfile, 'name' | 'avatar'>;
  projects: readonly ForwardProject[];
};

export function TurnRow({ turn, turns, chat, project, active, live, scope, allPhotos, scopeKey,
  userDayDivider, answerDayDivider, hasPendingTurn, editing, queueBusy, queuePending, hasAccepted,
  isComposing, canEdit, onQueueAction, profile, projects }: TurnRowProps) {
  if (turn.kind === 'task_question') {
    return <TaskQuestionTurn turn={turn} scopeKey={scopeKey} userDayDivider={userDayDivider} />;
  }
  const showAnswer = hasAnswerContent(turn);
  return <article className="chat-turn" data-thread-turn={turn.id}>
    <DateDivider day={userDayDivider} />
    <UserTurn turn={turn} chat={chat} project={project} scope={scope} allPhotos={allPhotos} scopeKey={scopeKey}
      hasPendingTurn={hasPendingTurn} editing={editing} queueBusy={queueBusy} queuePending={queuePending}
      hasAccepted={hasAccepted} isComposing={isComposing} canEdit={canEdit} onQueueAction={onQueueAction} />
    <DateDivider day={answerDayDivider} />
    {showAnswer && (
      <div className="chat-answer" data-message={`${turn.id}:answer`}>
        <div className="chat-avatar"><AssistantIdentity profile={profile} photoOnly /></div>
        <div className="chat-answer-column">
          <TurnSeat turn={turn} project={project} chat={chat?.id} active={active} live={live}
            renderTurn={(_turn, slots) => <>
              {slots.progress}
              <AssistantApprovals turn={turn} project={project} />
              {slots.response}
            </>} />
          <AnswerBubble turn={turn} chatId={chat?.id} project={project} scopeKey={scopeKey} projects={projects} />
          <AssistantUndo turn={turn} project={project} />
          <DecisionCard chatId={chat?.id} turn={turn} turns={turns} pending={chat?.pending_choice === turn.id}
            project={project} allPhotos={allPhotos} scope={scope} />
        </div>
      </div>
    )}
  </article>;
}
