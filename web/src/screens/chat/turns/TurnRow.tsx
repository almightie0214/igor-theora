import { useCallback, useState } from 'react';
import { ChatSystemMessage } from '@astryxdesign/core/Chat';
import { t } from '../../../app/language';
import { AssistantApprovals, AssistantUndo } from '../../assistant';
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
  return <article className="chat-turn" data-thread-turn={turn.id} data-task-question-seq={turn.task_question_seq}>
    <DateDivider day={userDayDivider} />
    <ChatSystemMessage className="chat-notice" data-message={`${turn.id}:answer`}>
      <span>{t('Task 질문')} · <span data-user="" className="chat-notice-text">{turn.answer ?? ''}</span></span>
      <TimeMark at={turn.answered_at} />
      <CopyBodyButton kind="answer" copyId={turn.id} scopeKey={scopeKey} getText={() => turnCopyText(turn, 'answer')} />
    </ChatSystemMessage>
    {/* Receipt notice stays mounted so the live status update keeps the same node. */}
    <ChatSystemMessage className="chat-notice" data-task-answer-status="" hidden={!turn.task_answer_status}>
      {turn.task_answer_status ?? ''}
    </ChatSystemMessage>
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
  applied?: boolean;
  appliedTurns?: ReadonlySet<string>;
  onApplied?: (turnId: number) => void;
};

export function TurnRow({ turn, turns, chat, project, active, live, scope, allPhotos, scopeKey,
  userDayDivider, answerDayDivider, hasPendingTurn, editing, queueBusy, queuePending, hasAccepted,
  isComposing, canEdit, onQueueAction, profile, projects, applied, appliedTurns, onApplied }: TurnRowProps) {
  const [localApplied, setLocalApplied] = useState<string | null>(null);
  const turnKey = `${scopeKey}:${turn.id}`;
  const isApplied = Boolean(turn.applied || applied || localApplied === turnKey);
  const handleApplied = useCallback(() => {
    setLocalApplied(turnKey);
    onApplied?.(turn.id);
  }, [turnKey, onApplied, turn.id]);
  if (turn.kind === 'task_question') {
    return <TaskQuestionTurn turn={turn} scopeKey={scopeKey} userDayDivider={userDayDivider} />;
  }
  const showAnswer = hasAnswerContent(turn);
  // The register card's answer is a notice, not a designer bubble.
  const registered = turn.kind === 'answer' && !!turn.answer && !turn.error
    && turns.find(item => item.id === turn.source_turn_id)?.decision?.kind === 'register';
  return <article className="chat-turn" data-thread-turn={turn.id}>
    <DateDivider day={userDayDivider} />
    <UserTurn turn={turn} chat={chat} project={project} scope={scope} allPhotos={allPhotos} scopeKey={scopeKey}
      hasPendingTurn={hasPendingTurn} editing={editing} queueBusy={queueBusy} queuePending={queuePending}
      hasAccepted={hasAccepted} isComposing={isComposing} canEdit={canEdit} onQueueAction={onQueueAction} applied={isApplied} />
    <DateDivider day={answerDayDivider} />
    {showAnswer && (
      <div className="turn-responses" data-message={`${turn.id}:answer`}>
        <TurnSeat turn={turn} project={project} chat={chat?.id} active={active} live={live} profile={profile}
          applied={isApplied} onApplied={handleApplied}
          renderTurn={(_turn, slots) => <>
            {slots.progress}
            <AssistantApprovals turn={turn} project={project} />
            {slots.response}
          </>} />
        {registered
          ? <ChatSystemMessage className="chat-notice"><span data-user="" className="chat-notice-text">{turn.answer}</span></ChatSystemMessage>
          : <AnswerBubble profile={profile} turn={turn} chatId={chat?.id} project={project} scopeKey={scopeKey} projects={projects} />}
        <AssistantUndo turn={turn} project={project} />
        <DecisionCard chatId={chat?.id} turn={turn} turns={turns} pending={chat?.pending_choice === turn.id}
          project={project} allPhotos={allPhotos} scope={scope} scopeKey={scopeKey} appliedTurns={appliedTurns} />
      </div>
    )}
  </article>;
}
