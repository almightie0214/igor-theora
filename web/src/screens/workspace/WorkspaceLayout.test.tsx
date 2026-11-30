import { act, render as renderReact, screen } from '@testing-library/react';
import type { ReactNode } from 'react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { beforeEach, expect, it } from 'vitest';
import { Button } from '../../parts/controls';
import { WorkspaceLayout } from './WorkspaceLayout';
import { ResponsivePanes } from './ResponsivePanes';
import layoutStyles from './layout.css?raw';

async function resize(width: number) {
  await act(async () => { window.innerWidth = width; window.dispatchEvent(new Event('resize')); });
}
beforeEach(() => { window.innerWidth = 390; });
function render(ui: ReactNode) {
  const mounted = renderReact(ui, { wrapper: ({ children }) => <><style>{layoutStyles}</style>{children}</> });
  // Initialize happy-dom's native media listener before testing either direction.
  act(() => window.dispatchEvent(new Event('resize')));
  return mounted;
}
function Fixture({ initialList = true }: { initialList?: boolean }) {
  const [listVisible, setListVisible] = useState(initialList);
  return <><WorkspaceLayout listVisible={listVisible} onBack={() => setListVisible(true)} list={<>
    <Button onPress={() => setListVisible(false)}>First</Button>
    <Button onPress={() => setListVisible(false)}>Second</Button>
  </>}><input aria-label="Draft" defaultValue="draft" /></WorkspaceLayout><Button>Outside</Button></>;
}

it('focuses the explicit phone Goal region on entry without stealing subsequent input focus', async () => {
  render(<Fixture initialList={false} />);
  expect(document.activeElement).toBe(screen.getByRole('region', { name: '진행' }));
  const input = screen.getByRole('textbox'); await userEvent.setup().click(input);
  await resize(390); expect(document.activeElement).toBe(input);
});

it('hands phone list focus into the opened area and Back to the exact opener without losing drafts or scroll', async () => {
  render(<Fixture />); const user = userEvent.setup();
  const opener = screen.getByRole('button', { name: 'Second' });
  const list = screen.getByRole('region', { name: 'Goal 목록' }); list.scrollTop = 80;
  await user.click(opener);
  const area = screen.getByRole('region', { name: '진행' });
  expect(document.activeElement).toBe(area);
  expect(screen.queryByRole('button', { name: 'First' })).toBeNull();
  const input = screen.getByRole('textbox', { name: 'Draft' }) as HTMLInputElement;
  await user.type(input, ' kept'); input.setSelectionRange(2, 5, 'backward'); area.scrollTop = 120;
  await user.click(screen.getByRole('button', { name: '뒤로' }));
  expect(document.activeElement).toBe(opener); expect(list.scrollTop).toBe(80);
  expect(screen.queryByRole('textbox')).toBeNull();
  await user.click(opener);
  expect(screen.getByRole('textbox')).toBe(input); expect(input.value).toBe('draft kept');
  expect([input.selectionStart, input.selectionEnd, input.selectionDirection]).toEqual([2, 5, 'backward']);
  expect(area.scrollTop).toBe(120);
});

it('excludes hidden regions from keyboard traversal and restores their controls on return', async () => {
  render(<Fixture />); const user = userEvent.setup();
  await user.tab(); expect(document.activeElement).toBe(screen.getByRole('button', { name: 'First' }));
  await user.keyboard('{Enter}');
  expect(document.activeElement).toBe(screen.getByRole('region', { name: '진행' }));
  await user.tab(); expect(document.activeElement).toBe(screen.getByRole('button', { name: '뒤로' }));
  await user.tab(); expect(document.activeElement).toBe(screen.getByRole('textbox'));
  await user.tab(); expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Outside' }));
  await user.click(screen.getByRole('button', { name: '뒤로' }));
  await user.tab(); expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Second' }));
  await user.tab(); expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Outside' }));
});

it('omits the list column on desktop and only moves focus when its own phone list, area or Back control disappears', async () => {
  window.innerWidth = 900; render(<Fixture initialList={false} />); const user = userEvent.setup();
  expect(screen.queryByRole('region', { name: 'Goal 목록' })).toBeNull();
  const input = screen.getByRole('textbox') as HTMLInputElement; await user.click(input);
  input.setSelectionRange(1, 3); input.scrollLeft = 40;
  let focuses = 0; input.addEventListener('focus', () => { focuses++; });
  await resize(390);
  expect(document.activeElement).toBe(input);
  const back = screen.getByRole('button', { name: '뒤로' }); back.focus();
  await resize(900); expect(document.activeElement).toBe(screen.getByRole('region', { name: '진행' }));
  await user.click(input);
  input.setSelectionRange(1, 3); input.scrollLeft = 40;
  focuses = 0;
  await resize(390); await resize(900);
  expect(document.activeElement).toBe(input); expect(focuses).toBe(0);
  expect([input.selectionStart, input.selectionEnd, input.scrollLeft]).toEqual([1, 3, 40]);

  // Widening from the focused phone list hands focus to the workspace area rather than body.
  await resize(390);
  await user.click(screen.getByRole('button', { name: '뒤로' }));
  const opener = screen.getByRole('button', { name: 'First' });
  opener.focus();
  await resize(900);
  expect(screen.queryByRole('region', { name: 'Goal 목록' })).toBeNull();
  expect(document.activeElement).toBe(screen.getByRole('region', { name: '진행' }));
});

it('returns focus from a disappearing area to the visible list even without an opener', async () => {
  window.innerWidth = 900; render(<Fixture />); const input = screen.getByRole('textbox');
  input.focus(); await resize(390);
  expect(document.activeElement).toBe(screen.getByRole('region', { name: 'Goal 목록' }));
  expect(screen.queryByRole('textbox')).toBeNull();
});

it('does not steal a nested panel handoff or focus a nested panel while the entire area is hidden', async () => {
  window.innerWidth = 1050;
  const view = (listVisible: boolean) => <WorkspaceLayout listVisible={listVisible} onBack={() => {}} list={<Button>List</Button>}>
    <ResponsivePanes progress={<input aria-label="Progress" />} chat={<input aria-label="Chat" />} />
  </WorkspaceLayout>;
  const mounted = render(view(false)); const user = userEvent.setup();
  await user.click(screen.getByRole('tab', { name: '대화' })); await resize(1150);
  expect(document.activeElement).toBe(screen.getByRole('region', { name: '대화' }));
  await user.click(screen.getByRole('textbox', { name: 'Chat' }));
  mounted.rerender(view(true)); await resize(390);
  expect(document.activeElement).toBe(screen.getByRole('region', { name: 'Goal 목록' }));
});
