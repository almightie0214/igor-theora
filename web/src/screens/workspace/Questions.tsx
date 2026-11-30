import { useState } from 'react';
import { Badge } from '@astryxdesign/core/Badge';
import { Button } from '@astryxdesign/core/Button';
import { Card as Surface } from '@astryxdesign/core/Card';
import { Code } from '@astryxdesign/core/Code';
import { IconButton } from '@astryxdesign/core/IconButton';
import { HStack, VStack } from '@astryxdesign/core/Stack';
import { Text } from '@astryxdesign/core/Text';
import { ChevronLeft, ChevronRight } from 'lucide-react';
import { t } from '../../app/language';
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
/** 질문이 둘 이상이면 카드를 쌓지 않고 한 장씩 넘겨 본다. */
function Pager({ index, count, onPage }: { index: number; count: number; onPage: (index: number) => void }) {
  return <HStack gap={1} align="center" className="workspace-question-pager">
    <Text size="sm" color="secondary">{`${index + 1}/${count}`}</Text>
    <IconButton variant="ghost" size="sm" icon={<ChevronLeft size={14} />} label={t('이전')} tooltip={t('이전')}
      isDisabled={index === 0} onClick={() => onPage(index - 1)} />
    <IconButton variant="ghost" size="sm" icon={<ChevronRight size={14} />} label={t('다음')} tooltip={t('다음')}
      isDisabled={index === count - 1} onClick={() => onPage(index + 1)} />
  </HStack>;
}
/** Display identity survives reply receipt; open obligations still belong to rows. */
export function Questions({ owner, tasks, detail, onChat }: {
  owner: string; tasks: readonly TaskRow[]; detail?: DesignDetail; onChat: (questionSeq: number) => void;
}) {
  const [history, setHistory] = useState<{ owner: string; cards: readonly Card[] }>({ owner, cards: [] });
  const [picked, setPicked] = useState<{ owner: string; seq: number } | null>(null);
  const cards = questionCards(tasks, detail, history.owner === owner ? history.cards : []);
  if (history.owner !== owner || JSON.stringify(cards) !== JSON.stringify(history.cards)) setHistory({ owner, cards });
  if (!cards.length) return null;
  // 고른 쪽이 없으면 아직 답하지 않은 첫 질문을 보인다.
  const chosen = cards.findIndex(card => picked?.owner === owner && card.seq === picked.seq);
  const index = chosen >= 0 ? chosen : Math.max(0, cards.findIndex(card => card.open));
  const card = cards[index];
  return <div className="workspace-questions" aria-label={t('질문')}>
    <section key={card.seq} className="workspace-question" aria-label={`${t('질문')} #${card.seq}`}>
      <Surface><VStack gap={2}>
        <HStack gap={2} align="center" wrap="wrap">
          <Badge variant="warning" label={t('질문')} />
          {card.taskSeq ? <Code>{`T-${card.taskSeq}`}</Code> : null}
          {card.title && <Text weight="semibold" data-user="">{card.title}</Text>}
          {cards.length > 1 && <Pager index={index} count={cards.length} onPage={next => setPicked({ owner, seq: cards[next].seq })} />}
        </HStack>
        <p data-user>{card.text}</p>
        {card.input ? <p role="status">{t('Task 답을 입력 {0}로 접수했습니다. 실제 구현 반영이나 Task 성공을 뜻하지 않습니다.', card.input)}</p>
          : card.open && <HStack><Button label={t('대화에서 답하기')} variant="primary" size="sm" onClick={() => onChat(card.seq)} /></HStack>}
      </VStack></Surface>
    </section>
  </div>;
}
