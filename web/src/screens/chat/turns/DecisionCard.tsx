import { t } from '../../../app/language';
import { DeliveryStatusIcon, SentAttachmentList, resolveDeliveryStatus } from '../../chat-files';
import type { ChatAttachment } from '../../chat-files';
import type { PhotoScope } from '../../chat-photo';
import { choiceAnswerLines, orderedChoiceOptions } from './format';
import { TimeMark } from './TimeMark';
import type { DecisionSpec, RenderChoice, TranscriptTurn } from './types';

function AnsweredCard({ turn, decision, answer, project, scope, allPhotos }: {
  turn: TranscriptTurn;
  decision: DecisionSpec;
  answer: TranscriptTurn;
  project: string;
  scope?: PhotoScope;
  allPhotos?: readonly ChatAttachment[];
}) {
  const titles = decision.questions.map(question => question.title);
  const lines = choiceAnswerLines(answer.text ?? '', titles);
  return <section className="chat-choice chat-choice-done" data-choice={turn.id}
    data-choice-kind={decision.kind || undefined} aria-label={t('결정 질문')}>
    {lines.map((line, index) => <p key={index} data-user="" className="chat-choice-answer">✓ {line}</p>)}
    {!!answer.attachments?.length && <SentAttachmentList items={answer.attachments} source={project}
      scope={scope} allPhotos={allPhotos} layout="flat" />}
    <div className="chat-choice-meta">
      <TimeMark at={answer.created_at} />
      <DeliveryStatusIcon status={resolveDeliveryStatus(answer, answer.applied)} />
    </div>
  </section>;
}

function ClosedCard({ turn, decision }: { turn: TranscriptTurn; decision: DecisionSpec }) {
  return <section className="chat-choice chat-choice-closed" data-choice={turn.id}
    data-choice-kind={decision.kind || undefined} aria-label={t('결정 질문')}>
    {decision.questions.map((question, index) => <h3 key={index} data-user="">{question.title}</h3>)}
    <div className="chat-choice-meta">
      <TimeMark at={turn.choice_closed_at} />
      <small className="chat-choice-reply">{t('닫음')}</small>
    </div>
  </section>;
}

function PendingCardSeat({ turn, decision }: { turn: TranscriptTurn; decision: DecisionSpec }) {
  return <section className="chat-choice chat-choice-pending" data-choice={turn.id}
    data-choice-kind={decision.kind || undefined} aria-label={t('결정 질문')}>
    <div className="chat-choice-questions">
      {decision.questions.map((question, index) => (
        <section key={index} className="chat-choice-question" data-choice-question={index}>
          <h3 data-user="">{question.title}</h3>
          {question.description && <p data-user="">{question.description}</p>}
          <ul className="chat-choice-options">
            {orderedChoiceOptions(question).map(option => (
              <li key={option.id} className="chat-choice-option">
                <strong data-user="">{option.label}</strong>
                {option.id === question.recommended && <small className="chat-recommended">{t('추천')}</small>}
                {option.description && <span data-user="">{option.description}</span>}
              </li>
            ))}
          </ul>
        </section>
      ))}
    </div>
  </section>;
}

export function DecisionCard({ turn, turns, pending, project, chatId, allPhotos, scope, renderChoice }: {
  turn: TranscriptTurn;
  turns: readonly TranscriptTurn[];
  pending: boolean;
  project: string;
  chatId?: number;
  allPhotos?: readonly ChatAttachment[];
  scope?: PhotoScope;
  renderChoice?: RenderChoice;
}) {
  const decision = turn.decision;
  if (!decision?.questions?.length) return null;
  const answer = turns.find(item => item.kind === 'answer' && item.source_turn_id === turn.id && item.delivery !== 'cancelled');
  if (answer) {
    return <AnsweredCard turn={turn} decision={decision} answer={answer} project={project} scope={scope} allPhotos={allPhotos} />;
  }
  if (turn.choice_closed_at) return <ClosedCard turn={turn} decision={decision} />;
  if (pending) {
    return renderChoice
      ? <>{renderChoice({ turn, decision, project, chatId })}</>
      : <PendingCardSeat turn={turn} decision={decision} />;
  }
  return <section className="chat-choice" data-choice={turn.id}
    data-choice-kind={decision.kind || undefined} aria-label={t('결정 질문')}>
    {decision.questions.map((question, index) => <h3 key={index} data-user="">{question.title}</h3>)}
  </section>;
}
