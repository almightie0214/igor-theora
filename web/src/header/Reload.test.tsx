import { useEffect } from 'react';
import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { ApiClient, ConsoleStore, ConsoleDataProvider } from '../data';
import { deferred } from '../data/test-helpers';
import { Button } from '../parts/controls';
import { ReloadBoundary, useReload } from './ReloadBoundary';
import type { ReloadWork } from './ReloadBoundary';

function Commands({ work }: { work: ReloadWork }) {
  const { leave, register } = useReload(); useEffect(() => register(work), [register, work]);
  return <><Button onPress={() => { void leave(); }}>Reload fixture</Button><textarea aria-label="draft" /></>;
}
function mount(work: ReloadWork, reload: () => void) {
  return render(<ConsoleDataProvider store={new ConsoleStore(new ApiClient(async () => new Response('{}')))}>
    <ReloadBoundary reload={reload}><Commands work={work} /></ReloadBoundary>
  </ConsoleDataProvider>);
}
it.each(['theora:navigate', 'popstate', 'visibilitychange'])('waits for pending work and cancels stale completion on %s', async event => {
  const user = userEvent.setup(), idle = deferred<void>(); let reloads = 0;
  mount({ settle: () => idle.promise, dirty: () => false }, () => { reloads++; });
  await user.click(screen.getByRole('button', { name: 'Reload fixture' })); expect(reloads).toBe(0);
  act(() => {
    if (event === 'visibilitychange') { Object.defineProperty(document, 'hidden', { configurable: true, value: true }); document.dispatchEvent(new Event(event)); }
    else window.dispatchEvent(new Event(event));
  });
  await act(async () => idle.resolve()); expect(reloads).toBe(0);
  if (event === 'visibilitychange') Object.defineProperty(document, 'hidden', { configurable: true, value: false });
  await user.click(screen.getByRole('button', { name: 'Reload fixture' })); await waitFor(() => expect(reloads).toBe(1));
});
it('does not treat settled but dirty work as saved and retains value, selection and focus on cancel', async () => {
  const user = userEvent.setup(), idle = deferred<void>(); let reloads = 0;
  mount({ settle: () => idle.promise, dirty: () => true }, () => { reloads++; });
  const field = screen.getByRole('textbox') as HTMLTextAreaElement;
  await user.type(field, 'retained draft'); field.setSelectionRange(2, 5, 'backward');
  await user.click(screen.getByRole('button', { name: 'Reload fixture' })); expect(screen.queryByRole('dialog')).toBeNull();
  await act(async () => idle.resolve()); await user.click(screen.getByRole('button', { name: '취소' }));
  expect(field.value).toBe('retained draft'); expect([field.selectionStart, field.selectionEnd]).toEqual([2, 5]);
  expect(reloads).toBe(0); expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Reload fixture' }));
});
it('shows settlement failures without losing drafts and permits retry', async () => {
  const user = userEvent.setup(); let broken = true, reloads = 0;
  mount({ settle: async () => { if (broken) throw new Error('storage failed'); }, dirty: () => false }, () => { reloads++; });
  await user.click(screen.getByRole('button', { name: 'Reload fixture' })); expect(screen.getByRole('alert').textContent).toContain('storage failed'); expect(reloads).toBe(0);
  broken = false; await user.click(screen.getByRole('button', { name: 'Reload fixture' })); await waitFor(() => expect(reloads).toBe(1));
});
