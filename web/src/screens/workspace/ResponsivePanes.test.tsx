import { act, fireEvent, render as renderReact, screen } from '@testing-library/react';
import type { ReactNode } from 'react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import { Button } from '../../parts/controls';
import { ResponsivePanes } from './ResponsivePanes';
import { CHAT_WIDTH_KEY, DEFAULT_CHAT_WIDTH, MAX_CHAT_WIDTH, MIN_CHAT_WIDTH } from './paneWidth';
import layoutStyles from './layout.css?raw';

async function resize(width: number) {
  await act(async () => { window.innerWidth = width; window.dispatchEvent(new Event('resize')); });
}
beforeEach(() => {
  localStorage.clear();
  window.innerWidth = 1050;
});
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

it('resizes the chat pane between 340 and 760 with separator ArrowLeft/ArrowRight, saves it, and hands focus off on narrow', async () => {
  window.innerWidth = 1200;
  const mounted = render(<Fixture />);
  const separator = screen.getByRole('separator', { name: '대화 칸 폭 조절' });
  expect(separator.getAttribute('aria-valuenow')).toBe(String(DEFAULT_CHAT_WIDTH));
  expect(separator.getAttribute('aria-valuemin')).toBe(String(MIN_CHAT_WIDTH));
  expect(separator.getAttribute('aria-valuemax')).toBe(String(MAX_CHAT_WIDTH));

  // Focus separator and press ArrowLeft to widen chat pane, then ArrowRight to narrow it.
  act(() => separator.focus());
  expect(document.activeElement).toBe(separator);
  fireEvent.keyDown(separator, { key: 'ArrowLeft' });
  expect(separator.getAttribute('aria-valuenow')).toBe('480');
  expect(localStorage.getItem(CHAT_WIDTH_KEY)).toBe('480');

  fireEvent.keyDown(separator, { key: 'ArrowRight' });
  fireEvent.keyDown(separator, { key: 'ArrowRight' });
  expect(separator.getAttribute('aria-valuenow')).toBe('440');
  expect(localStorage.getItem(CHAT_WIDTH_KEY)).toBe('440');

  // Repeated ArrowRight clamps at 340; repeated ArrowLeft clamps at 760.
  for (let i = 0; i < 10; i++) fireEvent.keyDown(separator, { key: 'ArrowRight' });
  expect(separator.getAttribute('aria-valuenow')).toBe('340');
  expect(localStorage.getItem(CHAT_WIDTH_KEY)).toBe('340');

  for (let i = 0; i < 30; i++) fireEvent.keyDown(separator, { key: 'ArrowLeft' });
  expect(separator.getAttribute('aria-valuenow')).toBe('760');
  expect(localStorage.getItem(CHAT_WIDTH_KEY)).toBe('760');

  // Pointer drag updates width within 340-760 and pointercancel restores the starting width.
  fireEvent.pointerDown(separator, { button: 0, pointerId: 1, clientX: 600, pointerType: 'mouse' });
  fireEvent.pointerMove(separator, { pointerId: 1, clientX: 720, pointerType: 'mouse' });
  expect(separator.getAttribute('aria-valuenow')).toBe('640');
  fireEvent.pointerCancel(separator, { pointerId: 1, pointerType: 'mouse' });
  expect(separator.getAttribute('aria-valuenow')).toBe('760');

  fireEvent.pointerDown(separator, { button: 0, pointerId: 2, clientX: 600, pointerType: 'mouse' });
  fireEvent.pointerMove(separator, { pointerId: 2, clientX: 760, pointerType: 'mouse' });
  fireEvent.pointerUp(separator, { pointerId: 2, pointerType: 'mouse' });
  expect(separator.getAttribute('aria-valuenow')).toBe('600');
  expect(localStorage.getItem(CHAT_WIDTH_KEY)).toBe('600');

  // Narrowing below 1100 hides the separator and hands focus to the active panel.
  act(() => separator.focus());
  await resize(1050);
  expect(screen.queryByRole('separator', { name: '대화 칸 폭 조절' })).toBeNull();
  expect(document.activeElement).toBe(screen.getByRole('tabpanel', { name: '진행' }));

  mounted.unmount();

  // Remounting at >= 1100 restores the saved 600px chat pane width.
  window.innerWidth = 1200;
  render(<Fixture />);
  const restored = screen.getByRole('separator', { name: '대화 칸 폭 조절' });
  expect(restored.getAttribute('aria-valuenow')).toBe('600');
  const panes = restored.closest<HTMLElement>('.workspace-panes')!;
  expect(panes.style.getPropertyValue('--workspace-chat-width')).toBe('600px');
});

it('uses effective container-clamped width for ARIA, keyboard steps, and pointer drag when available space is narrower than saved preference', async () => {
  localStorage.setItem(CHAT_WIDTH_KEY, '760');
  window.innerWidth = 1100;
  const originalRect = HTMLDivElement.prototype.getBoundingClientRect;
  const originalObserver = globalThis.ResizeObserver;
  let containerWidth = 812;
  const observers = new Set<() => void>();
  HTMLDivElement.prototype.getBoundingClientRect = () => DOMRect.fromRect({ width: containerWidth, height: 800 });
  globalThis.ResizeObserver = class {
    #notify: () => void;
    constructor(cb: ResizeObserverCallback) { this.#notify = () => cb([], this as unknown as ResizeObserver); }
    observe() { observers.add(this.#notify); }
    unobserve() {}
    disconnect() { observers.delete(this.#notify); }
  } as unknown as typeof ResizeObserver;
  try {
    render(<Fixture />);
    const separator = screen.getByRole('separator', { name: '대화 칸 폭 조절' });
    // Available max at 812px container = 812 - 240 - 1 = 571.
    expect(separator.getAttribute('aria-valuenow')).toBe('571');
    expect(separator.getAttribute('aria-valuemax')).toBe('571');
    expect(separator.closest<HTMLElement>('.workspace-panes')!.style.getPropertyValue('--workspace-chat-width')).toBe('571px');

    // Widening back before editing preserves the saved 760 preference.
    containerWidth = 1152;
    await act(async () => { observers.forEach(notify => notify()); });
    expect(separator.getAttribute('aria-valuenow')).toBe('760');
    expect(separator.getAttribute('aria-valuemax')).toBe('760');

    // Narrowing again clamps effective width to 571; first ArrowRight steps immediately to 551.
    containerWidth = 812;
    await act(async () => { observers.forEach(notify => notify()); });
    expect(separator.getAttribute('aria-valuenow')).toBe('571');

    // Dragging right 100px from effective 571 immediately moves to 471; cancel restores saved 760 (effective 571).
    fireEvent.pointerDown(separator, { button: 0, pointerId: 1, clientX: 400, pointerType: 'mouse' });
    fireEvent.pointerMove(separator, { pointerId: 1, clientX: 500, pointerType: 'mouse' });
    expect(separator.getAttribute('aria-valuenow')).toBe('471');
    fireEvent.pointerCancel(separator, { pointerId: 1, pointerType: 'mouse' });
    expect(separator.getAttribute('aria-valuenow')).toBe('571');
    expect(localStorage.getItem(CHAT_WIDTH_KEY)).toBe('760');

    // First ArrowRight steps immediately from 571 -> 551 without dead presses.
    fireEvent.keyDown(separator, { key: 'ArrowRight' });
    expect(separator.getAttribute('aria-valuenow')).toBe('551');
    expect(localStorage.getItem(CHAT_WIDTH_KEY)).toBe('551');
  } finally {
    HTMLDivElement.prototype.getBoundingClientRect = originalRect;
    globalThis.ResizeObserver = originalObserver;
  }
});

it.each([1050, 1150])('shows only the chat at %ipx while there is no progress pane, then splits without remounting it', async width => {
  const chat = <textarea aria-label="Compose" defaultValue="unsent draft" />;
  const view = render(<ResponsivePanes pane="progress" chat={chat} />);
  await resize(width);
  expect(screen.queryByRole('tablist')).toBeNull();
  expect(screen.queryByRole('separator')).toBeNull();
  expect(screen.queryByRole('region', { name: '진행' })).toBeNull();
  const compose = screen.getByRole('textbox', { name: 'Compose' });
  expect(compose.closest('[hidden],[inert]')).toBeNull();
  expect(compose.closest('.workspace-panes')!.hasAttribute('data-solo')).toBe(true);
  await userEvent.setup().type(compose, '!');
  view.rerender(<ResponsivePanes pane="chat" progress={<p>Draft</p>} chat={chat} />);
  expect(screen.getByRole('textbox', { name: 'Compose' })).toBe(compose);
  expect((compose as HTMLTextAreaElement).value).toBe('unsent draft!');
  expect(screen.getByText('Draft').closest('.workspace-panes')!.hasAttribute('data-solo')).toBe(false);
});

it('puts a design chat first and its draft in the sized right panel', async () => {
  render(<ResponsivePanes draftSide progress={<p>Draft</p>} chat={<p>Chat</p>} />);
  expect(screen.getAllByRole('tab').map(tab => tab.textContent)).toEqual(['대화', '초안']);
  await resize(1150);
  const chat = screen.getByRole('region', { name: '대화' }), draft = screen.getByRole('region', { name: '초안' });
  const separator = screen.getByRole('separator', { name: '초안 칸 폭 조절' });
  expect(chat.compareDocumentPosition(separator) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  expect(separator.compareDocumentPosition(draft) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
});
