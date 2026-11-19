import { useState } from 'react';
import { fireEvent, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { UsageCharts } from './index';
import type { UsageAnalysisData, UsageChartSelection, UsageRateMetric } from './index';
import { account, aggregate, at, excludedReasons, fixture, label, measure } from './testData';

function StatefulCharts({ data }: { readonly data: UsageAnalysisData }) {
  const [selected, setSelected] = useState<UsageChartSelection | null>(null);
  const [hiddenRates, setHiddenRates] = useState<UsageRateMetric[]>([]);
  return <UsageCharts data={data} view={{ selected, hiddenRates }} onSelect={setSelected}
    onToggleRate={rate => setHiddenRates(previous => previous.includes(rate) ? previous.filter(item => item !== rate) : [...previous, rate])} />;
}
const chartAt = (root: HTMLElement, kind: string, index = 0) => root.querySelectorAll<HTMLElement>(`[data-usage-chart="${kind}"]`)[index];
const marks = (root: Element) => Array.from(root.querySelectorAll<SVGGElement>('svg [data-usage-pick]'));
const pick = (node: Element) => JSON.parse(node.getAttribute('data-usage-pick')!);
const detail = (root: HTMLElement) => root.querySelector<HTMLElement>('.usage-selection')!;

it('renders separate account/window charts and excludes incomplete relation intervals without mutating evidence', () => {
  const data = fixture(), before = JSON.stringify(data);
  const { container } = render(<StatefulCharts data={data} />);
  expect(JSON.stringify(data)).toBe(before);
  expect(marks(chartAt(container, 'tokens'))).toHaveLength(2);
  expect(marks(chartAt(container, 'relation'))).toHaveLength(2);
  expect(chartAt(container, 'relation').querySelectorAll('.usage-excluded button')).toHaveLength(excludedReasons.length);
  expect(chartAt(container, 'quota').textContent).toContain('주기 시작 미확인');
  expect(chartAt(container, 'relation').textContent).toContain('구간 2/13 · 합계 2%p / 1,090 토큰 · 비율 0.001834862385321101');
  expect(chartAt(container, 'relation', 1).textContent).toContain('구간 0/0 · 합계 0%p / 0 토큰 · 비율 —');
  expect(chartAt(container, 'relation', 2).textContent).toContain('합계 9%p');
  expect(marks(chartAt(container, 'quota', 1)).every(node => pick(node).label === '5h')).toBe(true);
  expect(marks(chartAt(container, 'quota', 2)).map(pick)).toEqual([{ kind: 'quota', account: 'second', label, seq: 100 }]);
  expect(marks(chartAt(container, 'share'))[0].getAttribute('aria-label')).toContain('기록 토큰 1,190 / 2,380 · 비중 50.0%');
});
it('selects raw keys from nested SVG, excluded reads, quota and null share with keyboard and pointer', async () => {
  const user = userEvent.setup();
  const { container } = render(<StatefulCharts data={fixture()} />);
  const point = marks(chartAt(container, 'relation'))[0];
  expect(point.getAttribute('tabindex')).toBe('0');
  expect(point.getAttribute('aria-label')).toContain('계정 1');
  await user.click(point.querySelector('circle')!);
  expect(point.getAttribute('aria-pressed')).toBe('true');
  expect(JSON.parse(detail(container).querySelector('code')!.textContent!)).toEqual({ kind: 'relation', account, label, from_seq: 1, to_seq: 2 });
  expect(detail(container).textContent).toContain('구간 (2026-01-01T01:00:00Z, 2026-01-01T02:00:00Z]');
  expect(detail(container).textContent).toContain('두 관측 사이 3,600초');
  expect(detail(container).textContent).toContain('기록값 1,190 · 확인값 1,090');
  expect(detail(container).textContent).toContain('적용 모델: model<&>');
  const excluded = Array.from(chartAt(container, 'relation').querySelectorAll<HTMLButtonElement>('.usage-excluded button'));
  excluded.find(node => pick(node).from_seq === 8)!.focus();
  await user.keyboard('{Enter}');
  expect(detail(container).textContent).toContain('부분 기간');
  expect(detail(container).textContent).toContain('—%p');
  excluded.at(-1)!.focus();
  await user.keyboard(' ');
  expect(detail(container).textContent).toContain('토큰 미확인');
  expect(detail(container).textContent).toContain('2%p');
  marks(chartAt(container, 'quota'))[0].focus();
  await user.keyboard('{Enter}');
  expect(detail(container).textContent).toContain('10% · 리셋 2026-01-08T00:00:00Z');
  await user.click(marks(chartAt(container, 'share'))[1]);
  expect(JSON.parse(detail(container).querySelector('code')!.textContent!).key).toBeNull();
  expect(detail(container).textContent).toContain('미기록');
  expect(container.querySelector('script')).toBeNull();
});
it('shows exact rate evidence and preserves focus and open readings while reflecting new period and parent view', async () => {
  const user = userEvent.setup(), data = fixture();
  const selected = { kind: 'cache', at: at(1), metric: 'reuse' } as const;
  const { container, rerender } = render(<UsageCharts data={data} view={{ selected }} />);
  const cache = chartAt(container, 'cache');
  expect(marks(cache)[0].getAttribute('aria-label')).toContain('캐시 히트 80.0% · 계산 가능 3/4');
  expect(marks(cache)[2].getAttribute('aria-label')).toContain('0.0%');
  expect(detail(container).textContent).toContain('히트 분자 800 / 입력 분모 1,000');
  expect(detail(container).textContent).toContain('요청별 재사용률의 동일 비중 평균');
  expect(detail(container).textContent).toContain('재사용 비율 합 0.6 / 계산 가능 2');
  const reads = chartAt(container, 'tokens').querySelector('details')!;
  await user.click(within(reads).getByText('정확한 읽기'));
  const survivingPoint = marks(cache)[1];
  survivingPoint.focus();
  const updated = { ...data, from: at(1), to: at(22), zone: 'Asia/Seoul', series: data.series!.map(point => ({ ...point, reuse_sum: 0.9 })) };
  rerender(<UsageCharts data={updated} view={{ selected, hiddenRates: ['hit'] }} />);
  expect(detail(container).textContent).toContain('2026-01-01T01:00:00Z – 2026-01-01T22:00:00Z · Asia/Seoul');
  expect(detail(container).textContent).toContain('재사용 비율 합 0.9');
  expect(reads.open).toBe(true);
  expect(document.activeElement).toBe(survivingPoint);
  expect(marks(cache).every(node => pick(node).metric === 'reuse')).toBe(true);
  const hit = within(cache).getByRole('button', { name: '캐시 히트' });
  expect(hit.getAttribute('aria-pressed')).toBe('false');
  hit.focus();
  rerender(<UsageCharts data={updated} view={{ selected: null, hiddenRates: [] }} />);
  expect(detail(container)).toBeNull();
  expect(hit.getAttribute('aria-pressed')).toBe('true');
  expect(document.activeElement).toBe(hit);
  expect(reads.open).toBe(true);
});
it('toggles both legend rates with Enter, Space and pointer without clearing selected detail', async () => {
  const user = userEvent.setup();
  const { container } = render(<StatefulCharts data={fixture()} />);
  const cache = chartAt(container, 'cache');
  await user.click(marks(cache)[1]);
  const before = detail(container).querySelector('code')!.textContent;
  const hit = within(cache).getByRole('button', { name: '캐시 히트' });
  const reuse = within(cache).getByRole('button', { name: '평균 재사용' });
  hit.focus();
  await user.keyboard('{Enter}');
  expect(hit.getAttribute('aria-pressed')).toBe('false');
  expect(marks(cache).every(node => pick(node).metric === 'reuse')).toBe(true);
  reuse.focus();
  await user.keyboard(' ');
  expect(reuse.getAttribute('aria-pressed')).toBe('false');
  expect(marks(cache)).toHaveLength(0);
  await user.click(hit);
  expect(hit.getAttribute('aria-pressed')).toBe('true');
  expect(marks(cache).map(node => pick(node).metric)).toEqual(['hit', 'hit']);
  expect(detail(container).querySelector('code')!.textContent).toBe(before);
});
it('navigates SVG marks, exact reads and exclusions with arrows and Home/End while leaving Tab alone', async () => {
  const user = userEvent.setup(), selections: UsageChartSelection[] = [];
  const { container } = render(<UsageCharts data={fixture()} onSelect={key => selections.push(key)} />);
  const reads = chartAt(container, 'tokens').querySelector('details')!;
  await user.click(within(reads).getByText('정확한 읽기'));
  const lists = [marks(chartAt(container, 'cache')), Array.from(reads.querySelectorAll('button')),
    Array.from(chartAt(container, 'relation').querySelectorAll<HTMLButtonElement>('.usage-excluded button'))];
  expect(lists[1].map(pick)).toEqual(marks(chartAt(container, 'tokens')).map(pick));
  for (const nodes of lists) {
    nodes[0].focus();
    for (const [key, index] of [['ArrowRight', 1], ['ArrowLeft', 0], ['End', nodes.length - 1], ['Home', 0], ['ArrowUp', nodes.length - 1], ['ArrowDown', 0]] as const) {
      const n = selections.length;
      fireEvent.keyDown(document.activeElement!, { key });
      expect(document.activeElement).toBe(nodes[index]);
      expect(selections).toHaveLength(n + 1);
      expect(selections.at(-1)).toEqual(pick(nodes[index]));
    }
    for (const key of ['{Enter}', ' ']) {
      const n = selections.length;
      await user.keyboard(key);
      expect(selections).toHaveLength(n + 1);
      expect(selections.at(-1)).toEqual(pick(nodes[0]));
    }
  }
  lists[0][0].focus();
  const n = selections.length;
  await user.tab();
  expect(document.activeElement).not.toBe(lists[0][0]);
  expect(selections).toHaveLength(n);
});
it.each(['missing', 'unknown', 'invalid', 'zero', 'request_kind'])('does not plot unavailable %s as zero', async reason => {
  const user = userEvent.setup(), data = fixture();
  const uncertain = { ...aggregate, at: at(1), hit: null, reuse: null,
    coverage: { ...aggregate.coverage, hit_n: 0, reuse_n: 0, hit_reasons: { [reason]: 4 }, reuse_reasons: { [reason]: 4 } } };
  const { container } = render(<StatefulCharts data={{ ...data, series: [uncertain], rows: [{ ...aggregate, key: 'unknown', tokens: { ...aggregate.tokens, input_output: measure(0, 0, 0, 4) } }] }} />);
  expect(marks(chartAt(container, 'cache'))).toHaveLength(0);
  expect(marks(chartAt(container, 'share'))[0].getAttribute('aria-label')).toContain('기록 토큰 — / 0 · 비중 —');
  await user.click(marks(chartAt(container, 'tokens'))[0]);
  expect(detail(container).textContent).toContain('— 계산 가능 0/4');
});
it('does not retarget removed selection, overrides from the parent or unavailable history', () => {
  const data = fixture(), selections: UsageChartSelection[] = [];
  const selected = { kind: 'share', by: 'model', key: null } as const;
  const { container, rerender } = render(<UsageCharts data={{ ...data, available: false, total: null, home_available: false, rows: [] }}
    view={{ selected }} onSelect={key => selections.push(key)} />);
  expect(screen.getByText('그래프에 표시할 자료가 없습니다.')).toBeTruthy();
  expect(chartAt(container, 'tokens')).toBeUndefined();
  expect(chartAt(container, 'quota')).toBeUndefined();
  expect(detail(container)).toBeNull();
  rerender(<UsageCharts data={data} view={{ selected }} onSelect={key => selections.push(key)} />);
  expect(detail(container).textContent).toContain('미기록');
  rerender(<UsageCharts data={{ ...data, rows: [data.rows![0]] }} view={{ selected }} onSelect={key => selections.push(key)} />);
  expect(detail(container)).toBeNull();
  expect(marks(chartAt(container, 'share'))).toHaveLength(1);
  expect(marks(chartAt(container, 'share'))[0].getAttribute('aria-pressed')).toBe('false');
  expect(selections).toHaveLength(0);
});
