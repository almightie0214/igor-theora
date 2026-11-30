import { t } from '../../../app/language';
import { DeliveryStatusIcon, SentAttachmentList, resolveDeliveryStatus } from '../../chat-files';
import type { ChatAttachment } from '../../chat-files';
import type { PhotoScope } from '../../chat-photo';
import { DecisionSurface, PendingChoiceCard } from '../choice';
import { choiceAnswerLines } from './format';
import { TimeMark } from './TimeMark';
import type { DecisionSpec, TranscriptTurn } from './types';

function AnsweredCard({ turn, decision, answer, project, scope, allPhotos, applied }: {
  turn: TranscriptTurn;
  decision: DecisionSpec;
  answer: TranscriptTurn;
  project: string;
  scope?: PhotoScope;
  allPhotos?: readonly ChatAttachment[];
  applied?: boolean;
}) {
  const titles = decision.questions.map(question => question.title);
  const lines = choiceAnswerLines(answer.text ?? '', titles);
  return <DecisionSurface turnId={turn.id} kind={decision.kind} className="decision-answered">
    {lines.map((line, index) => <p key={index} data-user="" className="decision-answer">✓ {line}</p>)}
    {!!answer.attachments?.length && <SentAttachmentList items={answer.attachments} source={project}
      scope={scope} allPhotos={allPhotos} layout="flat" />}
    <div className="decision-meta">
      <TimeMark at={answer.created_at} />
      <DeliveryStatusIcon status={resolveDeliveryStatus(answer, Boolean(answer.applied || applied))} />
    </div>
  </DecisionSurface>;
}

function ClosedCard({ turn, decision }: { turn: TranscriptTurn; decision: DecisionSpec }) {
  return <DecisionSurface turnId={turn.id} kind={decision.kind}>
    {decision.questions.map((question, index) => <h3 key={index} data-user="">{question.title}</h3>)}
    <div className="decision-meta">
      <TimeMark at={turn.choice_closed_at} />
      <small>{t('닫음')}</small>
    </div>
  </DecisionSurface>;
}

export function DecisionCard({ chatId, turn, turns, pending, project, allPhotos, scope, scopeKey, appliedTurns }: {
  chatId?: number;
  turn: TranscriptTurn;
  turns: readonly TranscriptTurn[];
  pending: boolean;
  project: string;
  allPhotos?: readonly ChatAttachment[];
  scope?: PhotoScope;
  scopeKey?: string;
  appliedTurns?: ReadonlySet<string>;
}) {
  const decision = turn.decision;
  if (!decision?.questions?.length) return null;
  const answer = turns.find(item => item.kind === 'answer' && item.source_turn_id === turn.id && item.delivery !== 'cancelled');
  if (answer) {
    const applied = Boolean(scopeKey && appliedTurns?.has(`${scopeKey}:${answer.id}`));
    return <AnsweredCard turn={turn} decision={decision} answer={answer} project={project} scope={scope} allPhotos={allPhotos} applied={applied} />;
  }
  if (turn.choice_closed_at) return <ClosedCard turn={turn} decision={decision} />;
  if (pending) return <PendingChoiceCard chatId={chatId} turn={turn} decision={decision} project={project} />;
  return <DecisionSurface turnId={turn.id} kind={decision.kind}>
    {decision.questions.map((question, index) => <h3 key={index} data-user="">{question.title}</h3>)}
  </DecisionSurface>;
}
