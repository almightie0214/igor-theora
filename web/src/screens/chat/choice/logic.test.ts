import { afterEach, beforeEach, expect, it } from 'vitest';
import { applyLanguage } from '../../../app/language';
import type { ChoiceQuestion } from '../turns/types';
import {
  advanceCopy, buildChoiceAnswers, buildChoiceRequest, choiceDone,
  choiceOptionSummary, choiceStatusText, nextOpenQuestion, questionHeadingText, validChoiceAnswer,
} from './logic';

beforeEach(() => {
  applyLanguage({
    langCode: 'ko',
    languages: [],
    t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])),
  });
});

afterEach(() => {
  applyLanguage({ langCode: 'ko', languages: [], t: id => id });
});

it('validates answers and computes completion and next open question index', () => {
  expect(validChoiceAnswer(null)).toBe(false);
  expect(validChoiceAnswer(undefined)).toBe(false);
  expect(validChoiceAnswer({ option_id: '' })).toBe(false);
  expect(validChoiceAnswer({ option_id: 'a' })).toBe(true);
  expect(validChoiceAnswer({ option_id: 'a', text: 'note' })).toBe(true);

  expect(choiceDone([], 0)).toBe(false);
  expect(choiceDone([{ option_id: 'a' }], 2)).toBe(false);
  expect(choiceDone([{ option_id: 'a' }, null], 2)).toBe(false);
  expect(choiceDone([{ option_id: 'a' }, { option_id: 'b' }], 2)).toBe(true);

  expect(nextOpenQuestion([null, null], 0)).toBe(0);
  expect(nextOpenQuestion([{ option_id: 'a' }, null, null], 1)).toBe(1);
  expect(nextOpenQuestion([null, { option_id: 'b' }], 2)).toBe(0);
  expect(nextOpenQuestion([{ option_id: 'a' }, { option_id: 'b' }], 0)).toBe(-1);
});

it('formats question summary headings for open, collapsed answered, and collapsed unanswered states', () => {
  const question: ChoiceQuestion = {
    title: '방식',
    options: [{ id: 'a', label: '첫째' }, { id: 'b', label: '둘째' }],
  };
  expect(choiceOptionSummary(question, { option_id: 'a' })).toBe('첫째');
  expect(choiceOptionSummary(question, { option_id: 'missing' })).toBe('');
  expect(questionHeadingText(question, null, false)).toBe('방식');
  expect(questionHeadingText(question, { option_id: 'a' }, true)).toBe('방식');
  expect(questionHeadingText(question, { option_id: 'a' }, false)).toBe('✓ 방식: 첫째');
});

it('builds answer payloads omitting blank text while preserving raw non-blank text', () => {
  const rawNote = '  초안에 반영해 주세요\n다음 줄  ';
  expect(buildChoiceAnswers([
    { option_id: 'a', text: rawNote },
    { option_id: 'b', text: ' \n\t\u3000 ' },
    { option_id: 'c', text: '' },
    { option_id: 'd' },
  ])).toEqual([
    { option_id: 'a', text: rawNote },
    { option_id: 'b' },
    { option_id: 'c' },
    { option_id: 'd' },
  ]);

  expect(() => buildChoiceAnswers([{ option_id: 'a' }, null])).toThrow('Incomplete choice answers');

  const request = buildChoiceRequest({
    chatId: 7,
    sourceTurnId: 73,
    answers: [{ option_id: 'a', text: rawNote }],
    requestId: 'req-1',
  });
  expect(request).toEqual({
    chat: 7,
    source_turn_id: 73,
    request_id: 'req-1',
    accepts_choices: true,
    answers: [{ option_id: 'a', text: rawNote }],
  });
});

it.each([
  { state: { busy: false, retry: false, done: false }, title: '다음 질문 (Ctrl+Enter)', label: '다음 질문' },
  { state: { busy: false, retry: false, done: true }, title: '선택 보내기 (Ctrl+Enter)', label: '선택 보내기' },
  { state: { busy: false, retry: true, done: true }, title: '같은 답 재확인', label: '같은 답 재확인' },
  { state: { busy: true, retry: true, done: true }, title: '답 확인 중…', label: '답 확인 중…' },
])('computes advance button copy for $title', ({ state, title, label }) => {
  expect(advanceCopy(state)).toEqual({ title, label });
});

it.each([
  { state: { closing: false, busy: false, retry: false }, expected: '' },
  { state: { closing: true, busy: false, retry: false }, expected: '결정 카드 닫는 중…' },
  { state: { closing: false, busy: true, retry: false }, expected: '답 확인 중…' },
  { state: { closing: false, busy: false, retry: true }, expected: '같은 답 재확인 · 보내기 버튼을 다시 누르세요' },
  { state: { closing: true, busy: true, retry: true }, expected: '결정 카드 닫는 중…' },
])('computes card footer status text', ({ state, expected }) => {
  expect(choiceStatusText(state)).toBe(expected);
});
