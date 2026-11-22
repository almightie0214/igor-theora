import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { TablePreferences, TablePreferencesProvider } from '../../../parts/table';
import { UsageAnalysis } from './index';
import type { JudgeUsage, UsageAnalysisData } from './index';
import { aggregate, at, fixture, measure, reset } from './testData';

const judge: JudgeUsage = { name: 'Jev', status: '정상', url: 'https://typesafe.example/', pc_month_cost: '$4.2000', cap: '$5', percent: 84,
  today: { requests: 7, input: 70, output: 7, cost: '$0.0007' }, month: { requests: 9, input: 90, output: 9, cost: '$0.0009' },
  all: { requests: 99, input: 990, output: 99, cost: '$0.0099' } };
const preferences = () => new TablePreferences();
function element(data = fixture(), onClearFilters?: () => void, tablePreferences = preferences(), judgeData: JudgeUsage | null = judge) {
  return <TablePreferencesProvider preferences={tablePreferences}>
    <UsageAnalysis data={data} judge={judgeData} onClearFilters={onClearFilters} />
  </TablePreferencesProvider>;
}
it('renders conditions, exact metric evidence and numeric detail sorting without changing raw names', async () => {
  const user = userEvent.setup(), data = fixture();
  const input = { ...data, filters: { project: ['a', 'gone'], account: [null], status: ['completed', 'incomplete'], request_kind: ['response', 'refresh'] },
    rows: [data.rows![0], { ...data.rows![1], key: 'small', tokens: { ...aggregate.tokens, input: measure(900), output: measure(9) } }] };
  const before = JSON.stringify(input), prefs = preferences();
  const { container, rerender } = render(element(input, undefined, prefs));
  expect(JSON.stringify(input)).toBe(before);
  const conditions = screen.getByRole('region', { name: '적용 조건' });
  expect(conditions.textContent).toContain('프로젝트: First <project> / gone');
  expect(conditions.textContent).toContain('계정: 미기록');
  expect(conditions.textContent).toContain('상태: 완료 / 미완료');
  expect(conditions.textContent).toContain('요청 종류: 본 응답 / 캐시 갱신');
  const summary = screen.getByRole('region', { name: '사용량' });
  expect(summary.textContent).toContain('히트 분자 800 / 입력 분모 1,000');
  expect(summary.textContent).toContain('기록값 1,100 · 확인값 1,000 · 확인 4/4');
  const table = screen.getByRole('grid', { name: '상세 사용량' });
  const names = () => within(table).getAllByRole('rowheader').map(node => node.textContent);
  expect(names()).toEqual(['model<&>', 'small']);
  await user.click(within(table).getByRole('button', { name: '전체 입력' }));
  expect(names()).toEqual(['small', 'model<&>']);
  const expand = within(table).getByRole('button', { name: 'small' });
  expand.focus();
  await user.keyboard('{Enter}');
  expect(expand.getAttribute('aria-expanded')).toBe('true');
  const metric = summary.querySelector('details')!;
  await user.click(metric.querySelector('summary')!);
  expect(metric.open).toBe(true);
  rerender(element({ ...input, total: { ...aggregate, reuse_sum: 0.9 } }, undefined, prefs));
  expect(names()).toEqual(['small', 'model<&>']);
  expect(expand.getAttribute('aria-expanded')).toBe('true');
  expect(metric.open).toBe(true);
  expect(container.querySelector('.usage-summary')!.textContent).toContain('재사용 비율 합 0.9');
  expand.focus();
  rerender(element({ ...input, from: at(2) }, undefined, prefs));
  expect(document.activeElement).toBe(expand);
  await user.click(within(table).getByRole('button', { name: '전체 입력' }));
  expect(names()).toEqual(['model<&>', 'small']);
  await user.click(within(table).getByRole('button', { name: '전체 입력' }));
  expect(names()).toEqual(['model<&>', 'small']);
});
it('distinguishes no data, filtered zero, unavailable totals and independent partial failures', async () => {
  const user = userEvent.setup(), data = fixture();
  let clears = 0;
  const zero = { ...data, total: { ...aggregate, coverage: { ...aggregate.coverage, total: 0 } }, rows: [], series: [] };
  const { container, rerender } = render(element(zero, () => clears++));
  expect(screen.getByText('기록된 요청이 없습니다.')).toBeTruthy();
  expect(screen.queryByRole('button', { name: '필터 지우기' })).toBeNull();
  rerender(element({ ...zero, filters: { task: ['gone'] } }, () => clears++));
  expect(screen.getByText('조건에 맞는 기록이 없습니다.')).toBeTruthy();
  await user.click(screen.getByRole('button', { name: '필터 지우기' }));
  expect(clears).toBe(1);
  rerender(element({ ...data, available: false, total: null, partial: true, errors: [{ source: 'a', error: 'unreadable' }] }));
  expect(container.querySelector('.usage-summary')).toBeNull();
  expect(container.querySelector('.usage-detail')).toBeNull();
  expect(screen.getAllByText('사용량 자료를 읽지 못했습니다.').length).toBeGreaterThan(0);
  expect(container.querySelector('[data-usage-chart=quota]')).not.toBeNull();
  rerender(element({ ...data, partial: true, errors: [{ source: 'a', error: 'unreadable' }, { source: 'registry', error: 'unreadable' }] }));
  expect(container.querySelector('.usage-errors')!.textContent).toContain('출처 First <project>');
  expect(container.querySelector('.usage-errors')!.textContent).toContain('출처 프로젝트 목록');
  expect(container.querySelector('.usage-summary')).not.toBeNull();
  rerender(element({ ...data, home_available: false, quotas: null }));
  expect(screen.getByText('계정 한도 자료를 읽지 못했습니다.')).toBeTruthy();
  expect(container.querySelector('[data-usage-chart=quota]')).toBeNull();
  expect(container.querySelector('[data-usage-chart=tokens]')).not.toBeNull();
  rerender(element({ ...data, quotas: [] }));
  expect(screen.getByText('수집된 계정 한도가 없습니다.')).toBeTruthy();
  expect(screen.getByText('아직 한도 관측을 수집하지 않았습니다.')).toBeTruthy();
});
it('keeps quotas and UTC judge usage outside token filters and hides absent external console links', () => {
  const data: UsageAnalysisData = { ...fixture(), quotas: [{ provider: 'codex-auth', observed_at: at(1), plan: 'Plus',
    error: 'portal alice@example.com', error_at: at(2), windows: [{ label: '5h', used_percent: 123.456789, resets_at: reset }] }], collected_since: at(0) };
  const { container, rerender } = render(element(data));
  const quota = container.querySelector('.usage-quotas')!;
  expect(quota.textContent).toContain('123%');
  expect(quota.textContent).toContain('123.456789%');
  expect(quota.textContent).toContain('마지막 확인 1시간 전');
  expect(quota.textContent).toContain('portal al***@example.com');
  expect(screen.getByRole('link', { name: 'TypeSafe 콘솔' }).getAttribute('href')).toBe(judge.url);
  expect(container.querySelector('.usage-jev')!.textContent).toContain('PC 전체 · 이번 달 (UTC) $4.2000 (추정) / $5 · 84%');
  const text = quota.textContent;
  rerender(element({ ...data, filters: { task: ['gone'] }, total: null }, undefined, preferences(), { ...judge, name: 'Local', url: '' }));
  expect(quota.textContent).toBe(text);
  expect(screen.queryByRole('link', { name: 'TypeSafe 콘솔' })).toBeNull();
  expect(container.querySelector('.usage-jev')!.textContent).not.toContain('잔액은');
  expect(screen.getByRole('grid', { name: 'Jev 사용량' }).textContent).toContain('99');
  expect(container.querySelector('.usage-jev')!.textContent).toContain('정상');
});
it('opens full quota timestamps by hover and focus, preserving exact readings and expansion on new responses', async () => {
  const user = userEvent.setup();
  const data = { ...fixture(), quotas: [{ provider: 'codex-auth', observed_at: at(1), windows: [
    { label: '1주 · model', used_percent: 95, resets_at: reset },
  ] }, { provider: 'api', kind: 'api_key', credits: '12.345', observed_at: at(1) }] };
  const { container, rerender } = render(element(data));
  const quota = container.querySelector<HTMLElement>('.usage-quotas')!;
  const labelButton = within(quota).getByRole('button', { name: '1주 · model' });
  labelButton.focus();
  await user.keyboard(' ');
  expect(labelButton.getAttribute('aria-expanded')).toBe('true');
  await user.keyboard('{Enter}');
  expect(labelButton.getAttribute('aria-expanded')).toBe('false');
  const times = Array.from(quota.querySelectorAll<HTMLButtonElement>('.control-time'));
  await user.pointer({ target: document.body });
  await user.hover(times[0]);
  expect((await screen.findByRole('tooltip')).textContent).toBe('2026-01-08 09:00 KST');
  await user.unhover(times[0]);
  const reads = quota.querySelector('details')!;
  await user.click(within(reads).getByText('정확한 읽기'));
  reads.querySelector('summary')!.focus();
  await user.tab();
  expect(document.activeElement).toBe(times[1]);
  expect((await screen.findByRole('tooltip')).textContent).toBe('2026-01-01 10:00 KST');
  await user.keyboard('{Enter}');
  expect(times[1].getAttribute('aria-expanded')).toBe('true');
  expect(times[1].textContent).toBe('2026-01-01 10:00 KST');
  expect(reads.textContent).toContain(at(1));
  expect(quota.textContent).toContain('잔액 12.35');
  rerender(element({ ...data, as_of: at(3), quotas: [{ ...data.quotas[0], observed_at: at(2) }, data.quotas[1]] }));
  expect(reads.open).toBe(true);
  expect(document.activeElement).toBe(times[1]);
  expect(times[1].textContent).toBe('2026-01-01 11:00 KST');
  expect(reads.textContent).toContain(at(2));
  await user.keyboard(' ');
  expect(times[1].getAttribute('aria-expanded')).toBe('false');
  expect(times[1].textContent).toBe('1시간 전');
  rerender(element({ ...data, as_of: at(4) }));
  expect(times[1].textContent).toBe('3시간 전');
});
