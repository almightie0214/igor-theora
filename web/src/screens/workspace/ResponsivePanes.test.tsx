import { act, render as renderReact, screen } from '@testing-library/react';
import type { ReactNode } from 'react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import { Button } from '../../parts/controls';
import { ResponsivePanes } from './ResponsivePanes';
import { readFileSync } from 'node:fs';

// Vitest disables CSS imports; render the production stylesheet for native Tab visibility.
const layoutStyles = readFileSync('src/screens/workspace/layout.css', 'utf8');

async function resize(width: number) {
  await act(async () => { window.innerWidth = width; window.dispatchEvent(new Event('resize')); });
}
beforeEach(() => { window.innerWidth = 1050; });
function render(ui: ReactNode) {
  const mounted = renderReact(ui, { wrapper: ({ children }) => <><style>{layoutStyles}</style>{children}</> });
  // happy-dom initializes media-listener state on the first resize, not subscription.
  act(() => window.dispatchEvent(new Event('resize')));
  return mounted;
}
function Fixture() {
  return <><ResponsivePanes progress={<input aria-label="Progress" defaultValue="progress" />}
    chat={<textarea aria-label="Compose" defaultValue="unsent draft" />} /><Button>Outside</Button></>;
}

it.each(['진행', '대화'])('hands a focused %s tab to the corresponding panel at 1100 without leaving hidden focus', async label => {
  render(<Fixture />); const user = userEvent.setup();
  await user.click(screen.getByRole('tab', { name: label }));
  expect(document.activeElement).toBe(screen.getByRole('tab', { name: label }));
  await resize(1150);
  expect(screen.queryByRole('tablist')).toBeNull();
  expect(document.activeElement).toBe(screen.getByRole('region', { name: label }));
  expect(screen.getAllByRole('textbox')).toHaveLength(2);
  await resize(1050);
  expect(document.activeElement).toBe(screen.getByRole('tabpanel', { name: label }));
});

it('uses React Aria arrows and Home/End and never tabs into the hidden panel', async () => {
  render(<Fixture />); const user = userEvent.setup();
  await user.tab(); expect(document.activeElement).toBe(screen.getByRole('tab', { name: '진행' }));
  await user.keyboard('{End}'); expect(document.activeElement).toBe(screen.getByRole('tab', { name: '대화' }));
  expect(screen.queryByRole('textbox', { name: 'Progress' })).toBeNull();
  await user.tab(); expect(document.activeElement).toBe(screen.getByRole('textbox', { name: 'Compose' }));
  await user.tab(); expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Outside' }));
  await user.click(screen.getByRole('tab', { name: '대화' }));
  await user.keyboard('{Home}'); expect(document.activeElement).toBe(screen.getByRole('tab', { name: '진행' }));
  await user.tab(); expect(document.activeElement).toBe(screen.getByRole('textbox', { name: 'Progress' }));
  await user.tab(); expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Outside' }));
  await user.click(screen.getByRole('tab', { name: '진행' })); await user.keyboard('{ArrowRight}{ArrowLeft}');
  expect(document.activeElement).toBe(screen.getByRole('tab', { name: '진행' }));
});

it.each(['진행', '대화'])('allows Tab into the read-only %s panel while skipping the hidden panel', async label => {
  render(<><ResponsivePanes progress={<p>Progress state</p>} chat={<p>Chat state</p>} /><Button>Outside</Button></>);
  const user = userEvent.setup();
  await user.tab();
  await user.keyboard(label === '대화' ? '{End}' : '{Home}');
  const panel = screen.getByRole('tabpanel', { name: label });
  expect(screen.getAllByRole('tabpanel')).toHaveLength(1);
  await user.tab(); expect(document.activeElement).toBe(panel);
  await user.tab(); expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Outside' }));
  await user.tab({ shift: true }); expect(document.activeElement).toBe(panel);
  await user.tab({ shift: true }); expect(document.activeElement).toBe(screen.getByRole('tab', { name: label }));
  const other = label === '진행' ? '대화' : '진행';
  await user.keyboard(label === '진행' ? '{End}' : '{Home}');
  await user.tab(); expect(document.activeElement).toBe(screen.getByRole('tabpanel', { name: other }));
});

it.each([1050, 1150])('preserves a visible composer DOM, text, cursor, focus and scroll in both width directions from %i', async width => {
  window.innerWidth = width;
  render(<ResponsivePanes initialPane="chat" progress={<input aria-label="Progress" />}
    chat={<textarea aria-label="Compose" defaultValue="draft" />} />);
  const user = userEvent.setup(), input = screen.getByRole('textbox', { name: 'Compose' }) as HTMLTextAreaElement;
  await user.type(input, ' retained'); input.setSelectionRange(1, 4, 'backward');
  input.scrollTop = 60; input.scrollLeft = 20;
  const panel = input.parentElement!; panel.scrollTop = 120;
  let focuses = 0; input.addEventListener('focus', () => { focuses++; });
  for (const next of [width === 1050 ? 1150 : 1050, width]) {
    await resize(next);
    expect(screen.getByRole('textbox', { name: 'Compose' })).toBe(input);
    expect(document.activeElement).toBe(input); expect(input.value).toBe('draft retained');
    expect([input.selectionStart, input.selectionEnd, input.selectionDirection]).toEqual([1, 4, 'backward']);
    expect([input.scrollTop, input.scrollLeft, panel.scrollTop]).toEqual([60, 20, 120]);
    expect(focuses).toBe(0);
  }
});

it('keeps the currently focused wide panel visible on narrowing even when the earlier tab was different', async () => {
  window.innerWidth = 1150; render(<Fixture />); const user = userEvent.setup();
  const input = screen.getByRole('textbox', { name: 'Compose' });
  await user.click(input); await resize(1050);
  expect(document.activeElement).toBe(input); expect(screen.getByRole('textbox', { name: 'Compose' })).toBe(input);
  expect(screen.getByRole('tab', { name: '대화' }).getAttribute('aria-selected')).toBe('true');
});

it('moves a focused panel hidden by an explicit controlled tab change to the visible panel', async () => {
  const view = (pane: 'progress' | 'chat') => <ResponsivePanes pane={pane}
    progress={<input aria-label="Progress" />} chat={<textarea aria-label="Compose" />} />;
  const mounted = render(view('chat')); const input = screen.getByRole('textbox', { name: 'Compose' });
  input.focus(); mounted.rerender(view('progress'));
  expect(document.activeElement).toBe(screen.getByRole('tabpanel', { name: '진행' }));
  expect(screen.queryByRole('textbox', { name: 'Compose' })).toBeNull();
});
