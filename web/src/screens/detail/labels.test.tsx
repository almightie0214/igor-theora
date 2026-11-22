import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it } from 'vitest';
import { applyLanguage, langCode, languages, t } from '../../app/language';
import { TimeTag } from '../../parts/controls';
import { actionLabel, bulkSentence, clock, dateAt, goalLabel, groupOutcomeText, groupSentence, relative, stamp, taskEnded, taskLabel } from './labels';

const language = { langCode, languages, t };
const format = (id: string, ...args: unknown[]) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)]));
afterEach(() => applyLanguage(language));
const now = Date.parse('2026-11-18T12:00:00Z');

it.each([
  [-1, '1분 이내 후'], [0, '방금'], [59, '방금'], [60, '1분 전'], [-60, '1분 후'],
  [3599, '59분 전'], [3600, '1시간 전'], [3660, '1시간 1분 전'], [-3660, '1시간 1분 후'],
  [86400, '1일 전'], [90000, '1일 1시간 전'], [-90000, '1일 1시간 후'],
] as const)('formats a relative timestamp at %s seconds', (seconds, expected) => {
  applyLanguage({ ...language, t: format });
  expect(relative(new Date(now - seconds * 1000).toISOString(), now)).toBe(expected);
});

it.each([undefined, '', 'invalid', '0001-01-01T00:00:00Z'])('does not present an unknown timestamp as a real date: %s', at => {
  expect(dateAt(at)).toBeNull(); expect(stamp(at)).toBe('—'); expect(clock(at)).toBe('—');
  expect(relative(at ?? '', now)).toBe('관측 없음');
  const { container } = render(<TimeTag at={at} now={now} />);
  expect(container.textContent).toBe('—'); expect(screen.queryByRole('button')).toBeNull();
});

it('keeps offset instants and KST date rollover accurate and lets touch and keyboard reveal the full time', async () => {
  const at = '2026-11-18T23:30:04+09:00', same = '2026-11-18T14:30:04Z';
  expect(stamp(at)).toBe('2026-11-18 23:30 KST'); expect(stamp(same)).toBe(stamp(at));
  expect(stamp('2026-11-18T23:00:00Z')).toBe('2026-11-19 08:00 KST');
  const local = new Date(at);
  expect(clock(at)).toBe([local.getHours(), local.getMinutes(), local.getSeconds()].map(n => String(n).padStart(2, '0')).join(':'));
  const user = userEvent.setup(); render(<TimeTag at={at} now={now} text="시각" />);
  const trigger = screen.getByRole('button', { name: '시각' });
  await user.click(trigger);
  expect(trigger.getAttribute('aria-expanded')).toBe('true'); expect(trigger.textContent).toBe(stamp(at));
  expect(trigger.querySelector('time')?.dateTime).toBe(new Date(at).toISOString());
  await user.keyboard('{Enter}'); expect(trigger.textContent).toBe('시각');
});

it.each([
  [undefined, '2026-11-18T12:10:00Z', '방금'],
  ['2026-11-18T11:59:00Z', '2026-11-18T12:10:00Z', '방금'],
  ['2026-11-18T11:59:00Z', '2026-11-18T11:59:00Z', '11분 전'],
] as const)('uses the injected clock when a mounted timestamp changes from %s to %s', (initialAt, nextAt, expected) => {
  applyLanguage({ ...language, t: format });
  const { container, rerender } = render(<TimeTag at={initialAt} now={now} />);
  expect(container.textContent).toBe(initialAt ? '1분 전' : '—');
  const previous = screen.queryByRole('button');
  rerender(<TimeTag at={nextAt} now={now + 600000} />);
  const trigger = screen.getByRole('button', { name: expected });
  if (previous) expect(trigger).toBe(previous);
  expect(trigger.querySelector('time')?.dateTime).toBe(new Date(nextAt).toISOString());
});

it('uses runtime translations rather than fixing labels before language loading', () => {
  expect(actionLabel('stop')).toBe('일시정지');
  applyLanguage({ ...language, t: id => `translated:${id}` });
  expect(actionLabel('stop')).toBe('translated:일시정지');
  expect(actionLabel('restart')).toBe('translated:다시 시작');
  expect(relative('invalid', now)).toBe('translated:관측 없음');
});

it.each([
  ['done', '', true], ['blocked', 'closed: reason', true], ['blocked', 'retry', false], ['ready', '', false],
] as const)('identifies ended tasks without treating a retryable block as closed: %s', (status, blocked_reason, expected) => {
  expect(taskEnded({ status, blocked_reason })).toBe(expected);
});

it.each([
  ['stop', 'pending', '선택을 풀 Task 2개', '시작한 적 없는 Task는 대기로 돌아가고, 이미 시작했던 Task는 일시정지됩니다.'],
  ['stop', 'running', '일시정지할 Task 2개', 'Task만 일시정지하며 엔진과 자동시작은 끄지 않습니다.'],
  ['start', 'pending', '시작할 Task 2개', '필터 밖의 필요한 미완료 선행 Task도 함께 시작합니다.'],
  ['start', 'running', '시작할 Task 2개', '필터 밖의 필요한 미완료 선행 Task도 함께 시작합니다.'],
] as const)('explains %s in the %s group without conflating selection with execution', (action, status, target, consequence) => {
  applyLanguage({ ...language, t: format });
  const sentence = groupSentence(action, 2, status);
  expect(sentence).toContain(target); expect(sentence).toContain(consequence);
});

it('keeps user titles and project prefixes unchanged and explains bulk scope and partial outcomes', () => {
  applyLanguage({ ...language, t: format });
  expect(taskLabel({ id: 'task', seq: 12, title: '<user>' })).toBe('T-12 | <user>');
  expect(taskLabel({ id: 'task', title: '<user>' }, false)).toBe('task');
  const goal = { project: 'B', id: 'goal', seq: 7, title: '<Goal>' };
  expect(goalLabel(goal, true, 'B')).toBe('B-7 | <Goal>');
  expect(goalLabel({ ...goal, seq: undefined })).toBe('goal');
  expect(bulkSentence({ project: 'B', execution_scope: 'project' }, '<project>', 'stop')).toBe('<project> 의 미완료 Task 전체를 일시정지할까요? 자동시작도 꺼집니다.');
  expect(bulkSentence({ project: 'B', goal: 'g', execution_scope: 'goal' }, '<Goal>', 'start')).toContain('필요한 미완료 선행 Task도 함께 시작합니다.');
  const result = groupOutcomeText('start', { total: 5, sent: 4, accepted: 2, refused: 0, unconfirmed: 2, unsent: 1,
    failed: { project: 'B', target: 'g/t', accepted: null, reason: 'offline' } }, id => 'project ' + id);
  expect(result).toEqual({ bad: true, text: '시작 5개 중 접수 2 · 미확인 2 · 미전송 1 · 실제 상태는 SSE로 확인합니다 · project B g/t: offline' });
});
