import { act, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { readAddress } from '../app/address';
import type { Route } from '../app/route';
import { RegisteredScreens } from './ScreenRegion';

function Draft() { return <textarea aria-label="draft" />; }
function address(path: string) { return readAddress(new URL(path, 'http://localhost')); }
async function mount(name: string, path: string) {
  const route: Route = { name, paths: [/.*/], Screen: Draft };
  let view!: ReturnType<typeof render>;
  await act(async () => { view = render(<RegisteredScreens route={route} address={address(path)} fallback={null} />); });
  return { go: async (path: string) => { await act(async () => view.rerender(<RegisteredScreens route={route} address={address(path)} fallback={null} />)); } };
}
it('retains the board list through legacy entry, Task selection and foreign sources, but isolates project drafts', async () => {
  const user = userEvent.setup(), f = await mount('board', '/?view=status&project=A');
  const field = screen.getByRole('textbox'); await user.type(field, 'board draft'); (field as HTMLTextAreaElement).setSelectionRange(1, 5);
  for (const path of ['/task/g/t?from=tasks&project=A&source=A', '/task/peer/t?from=tasks&project=A&source=B', '/tasks?project=A']) {
    await f.go(path); expect(screen.getByRole('textbox')).toBe(field); expect((field as HTMLTextAreaElement).value).toBe('board draft');
    expect((field as HTMLTextAreaElement).selectionStart).toBe(1); expect((field as HTMLTextAreaElement).selectionEnd).toBe(5);
  }
  await f.go('/tasks?project=B'); const other = screen.getByRole('textbox'); expect(other).not.toBe(field);
  expect((other as HTMLTextAreaElement).value).toBe(''); await user.type(other, 'other project');
  await f.go('/tasks?project=A'); expect(screen.getByRole('textbox')).toBe(field); expect((field as HTMLTextAreaElement).value).toBe('board draft');
});
it.each(['detail', 'design'])('preserves %s target and source draft isolation', async name => {
  const user = userEvent.setup(), f = await mount(name, '/task/g/t?project=A&source=A');
  const a = screen.getByRole('textbox'); await user.type(a, 'Task A');
  await f.go('/task/g/other?project=A&source=A'); const b = screen.getByRole('textbox');
  expect(b).not.toBe(a); expect((b as HTMLTextAreaElement).value).toBe(''); await user.type(b, 'Task B');
  await f.go('/task/g/t?project=A&source=B'); expect(screen.getByRole('textbox')).not.toBe(a);
  await f.go('/task/g/t?project=A&source=A'); expect(screen.getByRole('textbox')).toBe(a); expect((a as HTMLTextAreaElement).value).toBe('Task A');
});
