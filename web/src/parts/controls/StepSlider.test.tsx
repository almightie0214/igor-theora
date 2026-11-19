import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { StepSlider } from './StepSlider';

it.each([[], ['low', 'high'], ['a', 'b', 'c', 'd', 'e', 'f']])('rejects an unsupported step count: %j', (...steps) => {
  expect(() => render(<StepSlider label="추론" steps={steps} />)).toThrow(RangeError);
});

it.each([
  ['low', 'medium', 'high'],
  ['minimal', 'low', 'medium', 'high'],
  ['minimal', 'low', 'medium', 'high', 'extra'],
] as const)('steps through %j using arrows and Home/End with named values and disabled handling', async (...steps) => {
  const user = userEvent.setup();
  const changes: number[] = [];
  const props = { label: '추론', steps, defaultValue: 0, onChange: (value: number) => changes.push(value) };
  const { rerender } = render(<StepSlider {...props} />);
  const slider = screen.getByRole('slider', { name: '추론' });
  await user.tab();
  expect(document.activeElement).toBe(slider);
  expect(slider.getAttribute('aria-valuetext')).toBe(steps[0]);
  await user.keyboard('{ArrowRight}');
  expect(changes).toEqual([1]);
  expect(slider.getAttribute('aria-valuetext')).toBe(steps[1]);
  expect(screen.getByRole('status').textContent).toBe(steps[1]);
  await user.keyboard('{End}{ArrowRight}');
  expect((slider as HTMLInputElement).value).toBe(String(steps.length - 1));
  expect(changes).toEqual([1, steps.length - 1]);
  await user.keyboard('{Home}{ArrowLeft}');
  expect(changes.at(-1)).toBe(0);
  const previous = [...changes];
  rerender(<StepSlider {...props} isDisabled />);
  await user.click(slider);
  await user.keyboard('{ArrowRight}');
  expect(changes).toEqual(previous);
});
