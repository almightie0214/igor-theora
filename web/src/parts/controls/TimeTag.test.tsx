import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it } from 'vitest';
import { applyLanguage, langCode, languages, t } from '../../app/language';
import { TimeTag, dateAt, relativeTime, stamp } from './TimeTag';

const original = { langCode, languages, t };
const format = (id: string, ...args: unknown[]) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)]));
afterEach(() => applyLanguage(original));
const now = Date.parse('2026-11-18T12:00:00Z');

it.each([undefined, null, '', 'invalid', '0001-01-01T00:00:00Z'])('renders an em-dash for unknown timestamp %s', at => {
  expect(dateAt(at)).toBeNull();
  expect(stamp(at)).toBe('—');
  const { container } = render(<TimeTag at={at} now={now} />);
  expect(container.textContent).toBe('—');
  expect(screen.queryByRole('button')).toBeNull();
});

it('expands relative time to absolute KST stamp by click and keyboard and keeps the same DOM node on clock ticks', async () => {
  applyLanguage({ ...original, t: format });
  const user = userEvent.setup();
  const at = '2026-11-18T11:55:00Z';
  const { rerender } = render(<TimeTag at={at} now={now} />);
  const trigger = screen.getByRole('button', { name: '5분 전' });
  expect(relativeTime(at, now)).toBe('5분 전');
  expect(trigger.getAttribute('aria-expanded')).toBe('false');
  await user.click(trigger);
  expect(trigger.getAttribute('aria-expanded')).toBe('true');
  expect(trigger.textContent).toBe('2026-11-18 20:55 KST');
  await user.keyboard('{Enter}');
  expect(trigger.getAttribute('aria-expanded')).toBe('false');
  expect(trigger.textContent).toBe('5분 전');
  rerender(<TimeTag at={at} now={now + 60000} />);
  expect(screen.getByRole('button', { name: '6분 전' })).toBe(trigger);
});
