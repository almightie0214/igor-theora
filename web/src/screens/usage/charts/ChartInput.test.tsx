import { fireEvent, render, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { UsageCharts } from './index';
import type { UsageChartSelection, UsageRateMetric } from './index';
import { fixture } from './testData';

it.each(['tokens', 'share', 'cache', 'quota', 'relation'])('ignores modifier activation and IME on %s marks, exact readings, exclusions and legends', async kind => {
  const user = userEvent.setup(), selections: UsageChartSelection[] = [], toggles: UsageRateMetric[] = [];
  const { container } = render(<UsageCharts data={fixture()} onSelect={key => selections.push(key)} onToggleRate={rate => toggles.push(rate)} />);
  const section = container.querySelector<HTMLElement>(`[data-usage-chart="${kind}"]`)!;
  await user.click(within(section).getByText('정확한 읽기'));
  const targets = Array.from(section.querySelectorAll<HTMLElement>('[data-usage-pick], [data-usage-rate]'));
  expect(targets.length).toBeGreaterThan(0);
  for (const target of targets) {
    target.focus();
    for (const extra of [{ ctrlKey: true }, { altKey: true }, { metaKey: true }]) {
      fireEvent.click(target, extra);
      for (const key of ['Enter', ' ', 'ArrowRight', 'ArrowLeft', 'ArrowUp', 'ArrowDown', 'Home', 'End']) {
        fireEvent.keyDown(target, { key, ...extra });
        fireEvent.keyUp(target, { key, ...extra });
      }
    }
    for (const key of ['Enter', ' ', 'ArrowRight', 'ArrowLeft', 'ArrowUp', 'ArrowDown', 'Home', 'End']) {
      fireEvent.keyDown(target, { key, isComposing: true });
      fireEvent.keyUp(target, { key, isComposing: true });
    }
    expect(selections).toHaveLength(0);
    expect(toggles).toHaveLength(0);
    expect(document.activeElement).toBe(target);
    // The same target remains operable after guarded input, through Aria press.
    await user.keyboard('{Enter}');
    if (target.hasAttribute('data-usage-rate')) {
      expect(toggles.splice(0)).toEqual([target.getAttribute('data-usage-rate')]);
    } else {
      expect(selections.splice(0)).toEqual([JSON.parse(target.getAttribute('data-usage-pick')!)]);
    }
  }
});
