import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { readFixture } from '../workspace/test-harness';
import { WorkEvents } from './WorkEvents';

it('reads full event content only on visible expansion, keeps failures readable and cancels hidden reads', async () => {
  const f = readFixture(), user = userEvent.setup();
  const events = [{ seq: 9, kind: 'tool_call', label: 'read_file', text: 'summary', more: true }];
  const view = (active: boolean) => <WorkEvents events={events} project="B" active={active} />;
  const mounted = render(view(true), { wrapper: f.Wrapper }); expect(f.requests.calls).toHaveLength(0);
  await user.click(screen.getByText('read_file · summary'));
  await waitFor(() => expect(f.requests.calls).toHaveLength(1));
  expect(f.requests.calls[0].path).toBe('/api/log/theora-designer/designer?event=9&project=B');
  await act(async () => f.requests.calls[0].reply({ error: 'body unavailable' }, 500));
  expect(screen.getByRole('alert').textContent).toBe('body unavailable');
  await user.click(screen.getByText('read_file · summary')); await user.click(screen.getByText('read_file · summary'));
  await waitFor(() => expect(f.requests.calls).toHaveLength(2));
  mounted.rerender(view(false)); expect(f.requests.calls[1].init.signal?.aborted).toBe(true);
  await act(async () => f.requests.calls[1].reply({ text: 'late hidden body' }));
  expect(screen.queryByText('late hidden body')).toBeNull();
  mounted.rerender(view(true)); await waitFor(() => expect(f.requests.calls).toHaveLength(3));
  await act(async () => f.requests.calls[2].reply({ text: 'full content\nsecond line' }));
  expect(screen.getByText('full content second line', { selector: 'pre' })).toBeTruthy();
});
