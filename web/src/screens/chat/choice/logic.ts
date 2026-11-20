import { t } from '../../../app/language';
import type { ChoiceQuestion } from '../turns/types';
import type { ChoiceAnswerDraft, ChoiceAnswerPayloadItem, ChoiceAnswerRequest } from './types';

export function validChoiceAnswer(answer: ChoiceAnswerDraft | null | undefined): answer is ChoiceAnswerDraft {
  return Boolean(answer?.option_id);
}

export function choiceDone(answers: readonly (ChoiceAnswerDraft | null)[], questionCount: number): boolean {
  return questionCount > 0 && answers.length === questionCount && answers.every(validChoiceAnswer);
}

export function nextOpenQuestion(answers: readonly (ChoiceAnswerDraft | null)[], from: number): number {
  const start = Math.max(0, from);
  const after = answers.findIndex((answer, index) => index >= start && !validChoiceAnswer(answer));
  if (after >= 0) return after;
  return answers.findIndex(answer => !validChoiceAnswer(answer));
}

export function choiceOptionSummary(question: ChoiceQuestion, answer: ChoiceAnswerDraft): string {
  return question.options.find(option => option.id === answer.option_id)?.label ?? '';
}

export function questionHeadingText(question: ChoiceQuestion, answer: ChoiceAnswerDraft | null, shown: boolean): string {
  if (!shown && validChoiceAnswer(answer)) {
    return `✓ ${question.title}: ${choiceOptionSummary(question, answer)}`;
  }
  return question.title;
}

export function buildChoiceAnswers(answers: readonly (ChoiceAnswerDraft | null)[]): ChoiceAnswerPayloadItem[] {
  return answers.map(answer => {
    if (!validChoiceAnswer(answer)) {
      throw new Error('Incomplete choice answers');
    }
    return answer.text?.trim()
      ? { option_id: answer.option_id, text: answer.text }
      : { option_id: answer.option_id };
  });
}

export function buildChoiceRequest(input: {
  chatId: number;
  sourceTurnId: number;
  answers: readonly (ChoiceAnswerDraft | null)[];
  requestId: string;
}): ChoiceAnswerRequest {
  return {
    chat: input.chatId,
    source_turn_id: input.sourceTurnId,
    request_id: input.requestId,
    accepts_choices: true,
    answers: buildChoiceAnswers(input.answers),
  };
}

export function advanceCopy(state: { busy: boolean; retry: boolean; done: boolean }): {
  readonly title: string;
  readonly label: string;
} {
  const title = state.busy
    ? t('답 확인 중…')
    : state.retry
      ? t('같은 답 재확인')
      : state.done
        ? t('선택 보내기 (Ctrl+Enter)')
        : t('다음 질문 (Ctrl+Enter)');
  return { title, label: title.replace(' (Ctrl+Enter)', '') };
}

export function choiceStatusText(state: { closing: boolean; busy: boolean; retry: boolean }): string {
  if (state.closing) return t('결정 카드 닫는 중…');
  if (state.busy) return t('답 확인 중…');
  if (state.retry) return t('같은 답 재확인 · 보내기 버튼을 다시 누르세요');
  return '';
}
