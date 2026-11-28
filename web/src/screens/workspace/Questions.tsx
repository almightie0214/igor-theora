import { useState } from 'react';
import { t } from '../../app/language';
import { SmallLabelButton } from '../../parts/controls';
import type { TaskRow, DetailQuestion } from '../detail/useTaskDetail';
import type { DesignDetail } from './details';
import { answerable } from './model';

type Card = { seq: number; task: string; taskSeq?: number; title: string; text: string; input?: number; open: boolean };
function questionCards(tasks: readonly TaskRow[], detail: DesignDetail | undefined, remembered: readonly Card[]) {
  // Delivery removes pending metadata, not the already acknowledged answer.
  const cards = new Map(remembered.filter(card => card.input).map(card => [card.seq, card]));
  for (const task of tasks.filter(answerable)) {
    const pending = task.pending_inputs.filter(input => input.kind === 'human_answer');
    for (const question of task.human_questions) {
      const input = cards.get(question.seq)?.input;
      cards.set(question.seq, { seq: question.seq, task: task.id, taskSeq: task.seq, title: task.title,
        text: questionText(question), input, open: !input });
    }
    for (const input of pending) {
      const prior = remembered.find(card => card.seq === input.question);
      cards.set(input.question, { seq: input.question, task: task.id, taskSeq: task.seq, title: task.title,
        text: prior?.text ?? '', input: input.id, open: false });
    }
  }
  addReceipts(cards, detail, remembered);
  return [...cards.values()].sort((a, b) => a.seq - b.seq);
}
function receiptCard(seq: number, turn: NonNullable<DesignDetail['turns']>[number], prior: Card | undefined): Card {
  return {
    seq, task: prior?.task ?? turn.task ?? '', taskSeq: prior?.taskSeq,
    title: prior?.title ?? '', text: prior?.text || turn.answer || '', input: turn.task_answer_input, open: false,
  };
}
function addReceipts(cards: Map<number, Card>, detail: DesignDetail | undefined, remembered: readonly Card[]) {
  for (const turn of detail?.turns ?? []) {
    if (!turn.task_question_seq || !turn.task_answer_input) continue;
    const seq = turn.task_question_seq;
    const prior = cards.get(seq) ?? remembered.find(card => card.seq === seq);
    // Completed question turns preserve identity after the unanswered list removes it.
    cards.set(seq, receiptCard(seq, turn, prior));
  }
}
function questionText(question: DetailQuestion) {
  return [question.summary, question.instruction, question.reason].filter(Boolean).join('\n');
}
/** Display identity survives reply receipt; open obligations still belong to rows. */
export function Questions({ owner, tasks, detail, onChat }: {
  owner: string; tasks: readonly TaskRow[]; detail?: DesignDetail; onChat: (questionSeq: number) => void;
}) {
  const [history, setHistory] = useState<{ owner: string; cards: readonly Card[] }>({ owner, cards: [] });
  const cards = questionCards(tasks, detail, history.owner === owner ? history.cards : []);
  if (history.owner !== owner || JSON.stringify(cards) !== JSON.stringify(history.cards)) setHistory({ owner, cards });
  return <div className="workspace-questions" aria-label={t('질문')}>
    {cards.map(card => <section key={card.seq} className="workspace-question" aria-label={`${t('질문')} #${card.seq}`}>
      <h3 data-user>{[card.title || (card.taskSeq ? `T-${card.taskSeq}` : ''), `#${card.seq}`].filter(Boolean).join(' · ')}</h3><p data-user>{card.text}</p>
      {card.input ? <p role="status">{t('Task 답을 입력 {0}로 접수했습니다. 실제 구현 반영이나 Task 성공을 뜻하지 않습니다.', card.input)}</p>
        : card.open && <SmallLabelButton onPress={() => onChat(card.seq)}>{t('대화에서 답하기')}</SmallLabelButton>}
    </section>)}
  </div>;
}
