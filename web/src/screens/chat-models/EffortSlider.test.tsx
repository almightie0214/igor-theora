import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { useState } from 'react';
import { applyLanguage } from '../../app/language';
import { EffortSlider } from './EffortSlider';
import { effortDisplay } from './model-calc';

applyLanguage({ langCode: 'ko', languages: [], t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, n: string) => String(args[Number(n)])) });

function display(levels: readonly string[] | null | undefined, value: string) {
  return effortDisplay({ codex: [{ id: 'Alpha', reasoning_efforts: levels }] }, { provider: 'codex', model: 'Alpha', effort: value });
}

it.each([
  ['low', 'high'],
  ['low', 'medium', 'high'],
  ['none', 'low', 'medium', 'high'],
  ['none', 'low', 'medium', 'high', 'xhigh'],
  ['none', 'low', 'medium', 'high', 'xhigh', 'max'],
])('uses the actual supported steps %j and commits a keyboard gesture only once', async (...levels) => {
  const user = userEvent.setup();
  const commits: number[] = [];
  function Controlled() {
    const [value, setValue] = useState(levels[0]);
    return <EffortSlider value={value} display={display(levels, value)} onCommit={index => {
      commits.push(index); setValue(levels[index]);
    }} />;
  }
  render(<Controlled />);
  const slider = screen.getByRole('slider', { name: '추론 강도' }) as HTMLInputElement;
  expect(slider.max).toBe(String(levels.length - 1));
  expect(slider.getAttribute('aria-valuetext')).toBe(levels[0]);
  await user.tab();
  expect(document.activeElement).toBe(slider);
  await user.keyboard('[ArrowRight>]');
  expect(commits).toEqual([1]);
  expect(slider.getAttribute('aria-valuetext')).toBe(levels[1]);
  await user.keyboard('[/ArrowRight]');
  expect(commits).toEqual([1]);
  await user.keyboard('{End}');
  expect(commits).toEqual([1, levels.length - 1]);
  expect(slider.getAttribute('aria-valuetext')).toBe(levels.at(-1));
  await user.keyboard('{Home}');
  expect(commits).toEqual([1, levels.length - 1, 0]);
});

it.each([
  [undefined, '지원 미확인'],
  [null, '지원 미확인'],
  [[], '강도 미지원'],
] as const)('preserves the saved value and accessible explanation without inventing steps: %j', async (levels, note) => {
  const commits: number[] = [];
  const user = userEvent.setup();
  render(<EffortSlider value="high" display={display(levels, 'high')} onCommit={index => commits.push(index)} />);
  expect(screen.queryByRole('slider')).toBeNull();
  const group = screen.getByRole('group', { name: '추론 강도' });
  const description = document.getElementById(group.getAttribute('aria-describedby') || '');
  expect(description?.textContent).toBe(`저장 선택 high · ${note}`);
  expect(group.textContent).toBe('high');
  await user.tab();
  await user.keyboard('{ArrowRight}{End}');
  expect(commits).toEqual([]);
});

it('does not rewrite an out-of-list saved value on mount/update; explicit manipulation chooses a supported step', async () => {
  const user = userEvent.setup();
  const commits: number[] = [];
  const levels = ['low', 'medium', 'high'];
  const props = { value: 'max', display: display(levels, 'max'), onCommit: (index: number) => commits.push(index) };
  const { rerender } = render(<EffortSlider {...props} />);
  const slider = screen.getByRole('slider', { name: '추론 강도' });
  expect(slider.getAttribute('aria-valuetext')).toBe('max');
  const described = slider.getAttribute('aria-describedby');
  expect(described?.split(' ').map(id => document.getElementById(id)?.textContent).join(' ')).toContain('지원 목록에 없음');
  rerender(<EffortSlider {...props} pc />);
  expect(commits).toEqual([]);
  expect(screen.getByRole('slider')).toBe(slider);
  await user.tab();
  await user.keyboard('{Home}{End}');
  expect(commits).toEqual([0, 2]);
});

it('offers one supported step as an explicit action and no implicit commit on capability/value changes', async () => {
  const user = userEvent.setup();
  const commits: number[] = [];
  const onCommit = (index: number) => commits.push(index);
  const { rerender } = render(<EffortSlider value="max" display={display(['high'], 'max')} onCommit={onCommit} />);
  const button = screen.getByRole('button', { name: '추론 강도 · high' });
  expect(button.textContent).toBe('high');
  expect(screen.getByText('저장 선택 max · 지원 목록에 없음')).toBeTruthy();
  expect(commits).toEqual([]);
  await user.click(button);
  expect(commits).toEqual([0]);
  rerender(<EffortSlider value="high" display={display(['high'], 'high')} onCommit={onCommit} />);
  expect(commits).toEqual([0]);
  rerender(<EffortSlider value="" display={display(undefined, '')} onCommit={onCommit} />);
  expect(screen.getByRole('group').textContent).toBe('선택 없음');
  expect(screen.getByText('저장 선택 선택 없음 · 지원 미확인')).toBeTruthy();
});
