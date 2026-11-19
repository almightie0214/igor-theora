import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { Badge, CountBadge, StatusIndicator, taskStatus } from './Status';
import type { TaskStatus } from './Status';

it.each([
  ['pending', '대기'], ['ready', '대기'], ['running', '실행 중'], ['paused', '일시정지'],
  ['closed', '닫힘'], ['blocked', '막힘'], ['done', '완료'], ['open', '열림'], ['warn', '경고'],
] as const)('shows %s with a readable label in every status presentation', (status, label) => {
  render(<>{(['inline', 'badge', 'tag'] as const).map(appearance =>
    <StatusIndicator key={appearance} status={status} appearance={appearance} />)}</>);
  expect(screen.getAllByText(label)).toHaveLength(3);
});

it.each<[{ status: TaskStatus; execution?: { active?: boolean; stopping?: boolean } }, TaskStatus]>([
  [{ status: 'ready' }, 'pending'],
  [{ status: 'pending', execution: { active: true } }, 'running'],
  [{ status: 'running', execution: { active: false } }, 'pending'],
  [{ status: 'running', execution: { stopping: true } }, 'running'],
  [{ status: 'running' }, 'running'],
  [{ status: 'closed' }, 'closed'],
])('projects execution truth for %j to %s', (task, expected) => {
  expect(taskStatus(task)).toBe(expected);
});

it('keeps badges noninteractive and exposes full positive counts, hiding zero', async () => {
  render(<><StatusIndicator status="closed" label="Goal 닫힘" /><Badge>API 키</Badge>
    <CountBadge count={1234} label="읽지 않은 답 1234개" /><CountBadge count={0} />
    <button>다음</button></>);
  expect(screen.getByText('Goal 닫힘')).toBeTruthy();
  expect(screen.getByText('API 키')).toBeTruthy();
  expect(screen.getByRole('img', { name: '읽지 않은 답 1234개' }).textContent).toBe('1234');
  expect(screen.queryByText('0')).toBeNull();
  await userEvent.setup().tab();
  expect(document.activeElement).toBe(screen.getByRole('button', { name: '다음' }));
});
