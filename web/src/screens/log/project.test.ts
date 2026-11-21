import { beforeEach, expect, it } from 'vitest';
import { applyDetailLanguage } from '../detail/detail-test-fixture';
import { chipLabel, chipTone, diffWordRanges, sourceParts } from './format';
import { countItems, LogProjection } from './project';
import { event, run } from './test-fixture';
import type { EventRow } from './types';

beforeEach(() => applyDetailLanguage());

it.each([
  ['stage_start', 'implement', 'start', '구현'], ['model_response', '모델', 'model', '모델'],
  ['note', 'note', 'note', '기록'], ['tool_call', 'read_file', 'read', '읽기'],
  ['tool_call', 'list_dir', 'read', '목록'], ['tool_call', 'search', 'read', '검색'],
  ['tool_call', 'read_output', 'read', '출력'], ['tool_call', 'diff', 'read', '비교'],
  ['tool_call', 'skill', 'read', '스킬'], ['tool_call', 'edit_file', 'edit', '수정'],
  ['tool_call', 'write_file', 'edit', '쓰기'], ['tool_call', 'delete_file', 'edit', '삭제'],
  ['tool_call', 'run', 'run', '명령'], ['tool_call', 'submit', 'submit', '제출'],
  ['tool_call', 'submit_review', 'submit', '판정'],
])('labels %s/%s', (kind, label, tone, text) => {
  expect(chipLabel(event(1, kind, { label }))).toBe(text);
  expect(chipTone(event(1, kind, { label }))).toBe(tone);
  if (kind === 'tool_call') expect(chipTone(event(1, kind, { label, tone: 'error' }))).toBe('error');
});
it('parses all server truncation languages by Unicode points and marks changed words', () => {
  for (const suffix of ['… 20자 더 (원문 보기)', '… 20 more characters (view original)', '… あと20文字（原文を表示）', '… 另有20字（查看原文）', '… 另有20字（檢視原文）']) {
    expect(sourceParts('한😀字' + suffix)).toEqual({ text: '한😀字', cut: 3 });
  }
  expect(sourceParts('plain')).toEqual({ text: 'plain', cut: 0 });
  expect(diffWordRanges(['title', '- hello old world', '+ hello new world', '- lone'])).toEqual([[0, 0], [6, 9], [6, 9], [0, 0]]);
});
it('projects model timing, refresh isolation, served models, pending usage, commentary and call pairing per run', () => {
  const projector = new LogProjection();
  const entry = run(10, [
    event(1, 'model_request', { model: 'a', effort: 'high', at: '2026-01-01T00:00:00Z' }),
    event(2, 'model_response', { model: 'a', calls: 1, usage: 'main', usage_title: 'main detail' }),
    event(3, 'model_request', { refresh: true, effort: 'low', at: '2026-01-01T00:01:00Z' }),
    event(4, 'model_response', { refresh: true, model: 'refresh', calls: 0, message: 'discard', usage: 'refresh', at: '2026-01-01T00:01:02Z' }),
    event(5, 'tool_call', { label: 'run', call: 'a' }),
    event(6, 'tool_call', { label: 'read_file', call: 'b' }),
    event(7, 'tool_result', { call: 'a', result: 'exit 1', tone: 'error' }),
    event(8, 'tool_result', { call: 'missing', result: 'standalone' }),
    event(9, 'model_request', { effort: 'medium' }),
    event(10, 'model_response', { model: 'b', requested_model: 'org/b', served: ['B1', 'B2'], calls: 2, usage: 'pending' }),
    event(11, 'model_response', { model: 'b', calls: 0 }),
  ], { open: false, gates: [run(11, [event(12, 'tool_result', { call: 'b', result: 'must not pair with parent' })])] });
  const view = projector.project([entry])[0], rows = view.items as EventRow[];
  expect(view.effort).toBe('medium');
  expect(rows.map(item => [item.event.label, item.event.text, item.usage])).toEqual([
    ['캐시 갱신', '', 'refresh · 2초'], ['run', 'event 5', 'main · 2초'], ['read_file', 'event 6', ''],
    [undefined, 'event 8', ''], ['모델 전환', 'a · b', ''], ['응답 모델', 'org/b · B1, B2', ''],
    ['모델', '(호출 2개)', 'pending · 0초'], ['모델', '(빈 응답)', ''],
  ]);
  expect(rows[1].seq).toBe(7); expect(rows[1].usageTitle).toBe('main detail');
  expect(rows[2].result).toBeUndefined();
  expect(countItems([view])).toBe(9);
});
it('reuses unchanged runs, gates and rows on SSE while folding commentary reset and immediate result pairing', () => {
  const projector = new LogProjection(), ended = run(10, [event(1, 'note')], { open: false });
  const gate = run(12, [event(3, 'note')], { open: false });
  const before = run(11, [event(2, 'tool_call', { label: 'write_file', more: true })], { gates: [gate] });
  const first = projector.project([ended, before]);
  const next = projector.project([ended, { ...before, events: [...before.events,
    event(4, 'tool_result', { result: 'written', tone: 'ok' }),
    event(5, 'note', { design_stream: true }),
    event(6, 'note', { design_stream: 'commentary', request: 1, item: 1, op: 'begin', text: 'plan' }),
    event(7, 'note', { design_stream: 'commentary', request: 1, item: 1, op: 'append', text: ' more' }),
  ] }]);
  expect(next[0]).toBe(first[0]); expect(next[1].gates).toBe(first[1].gates);
  expect((next[1].items[0] as EventRow).seq).toBe(2);
  expect(next[1].items[1]).toMatchObject({ commentary: 'plan more' });
  const reset = projector.project([ended, { ...before, events: [...before.events,
    event(6, 'note', { design_stream: 'commentary', op: 'begin', request: 1, item: 1, text: 'gone' }),
    event(7, 'note', { design_stream: 'commentary', op: 'reset', request: 1, item: 1 }),
  ] }]);
  expect(reset[1].items).toHaveLength(1);
});
