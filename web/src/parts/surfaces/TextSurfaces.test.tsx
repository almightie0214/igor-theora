import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { SourceBox } from './TextSurfaces';

it.each(['text', 'code', 'diff'] as const)('copies all %s source text, reports truncation and keeps copy failures in its region', async format => {
  const source = '命令\n  x < y\n' + 'z'.repeat(1000), copied: string[] = [];
  let fail = true;
  const user = userEvent.setup();
  render(<SourceBox format={format} text={source} truncatedAt={1000} copy={async value => {
    if (fail) throw new Error('복사 거부'); copied.push(value);
  }} />);
  expect(screen.getByText(source, { normalizer: text => text }).textContent).toBe(source);
  expect(screen.getByRole('status').textContent).toContain('잘렸습니다');
  const copy = screen.getByRole('button', { name: '복사' });
  await user.click(copy);
  expect(screen.getByRole('alert').textContent).toBe('복사 거부');
  fail = false; await user.click(copy);
  await waitFor(() => expect(screen.queryByRole('alert')).toBeNull());
  expect(copied).toEqual([source]);
});
