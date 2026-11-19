import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { Button } from '../../parts/controls';
import { PhotoViewerProvider, usePhotoViewer } from './context';
import type { PhotoItem, PhotoScope, PhotoViewerApi } from './types';

type MockImage = { width: number; height: number; closed: boolean; close: () => void };
type DrawRecord = { image: MockImage; args: [number, number, number, number] };

let images: MockImage[] = [];
let decodeGate: Promise<void> | null = null;
let decodeShouldReject = false;
let lastDraw: DrawRecord | null = null;
let stageWidth = 200;
let stageHeight = 120;
const resizeCallbacks = new Set<() => void>();

function installEnvironmentMocks() {
  images = [];
  decodeGate = null;
  decodeShouldReject = false;
  lastDraw = null;
  stageWidth = 200;
  stageHeight = 120;
  resizeCallbacks.clear();

  vi.stubGlobal('createImageBitmap', async () => {
    const image: MockImage = { width: 400, height: 200, closed: false, close() { this.closed = true; } };
    images.push(image);
    if (decodeGate) await decodeGate;
    if (decodeShouldReject) throw new Error('decode failed');
    return image as unknown as ImageBitmap;
  });

  vi.stubGlobal('ResizeObserver', class {
    private cb: () => void;
    constructor(cb: () => void) { this.cb = cb; }
    observe() { resizeCallbacks.add(this.cb); }
    unobserve() { resizeCallbacks.delete(this.cb); }
    disconnect() { resizeCallbacks.delete(this.cb); }
  });

  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockImplementation(() => ({
    drawImage(image: MockImage, dx: number, dy: number, dw: number, dh: number) {
      lastDraw = { image, args: [dx, dy, dw, dh] };
    },
  }) as unknown as CanvasRenderingContext2D);

  vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockImplementation(function (this: HTMLElement) {
    return this.classList.contains('chat-photo-image') ? stageWidth : 0;
  });
  vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockImplementation(function (this: HTMLElement) {
    return this.classList.contains('chat-photo-image') ? stageHeight : 0;
  });
  vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
    if (this.classList.contains('chat-photo-image')) {
      return { left: 0, top: 0, right: stageWidth, bottom: stageHeight, width: stageWidth, height: stageHeight, x: 0, y: 0, toJSON: () => ({}) };
    }
    return { left: 0, top: 0, right: 0, bottom: 0, width: 0, height: 0, x: 0, y: 0, toJSON: () => ({}) };
  });
}

function makeItem(id: string, name: string, read?: PhotoItem['read']): PhotoItem {
  return { id, name, mime: 'image/png', read: read ?? (async () => new Uint8Array([Number(id) || 1])) };
}

function ViewerHarness({
  items,
  scope = { source: 'A', chatId: 7 },
  tick = 0,
  onOuterEscape,
  onApi,
}: {
  items: readonly PhotoItem[];
  scope?: PhotoScope;
  tick?: number;
  onOuterEscape?: () => void;
  onApi?: (api: PhotoViewerApi) => void;
}) {
  return <div onKeyDown={event => { if (event.key === 'Escape') onOuterEscape?.(); }}>
    <PhotoViewerProvider scope={scope}>
      <TriggerControls items={items} scope={scope} tick={tick} onApi={onApi} />
    </PhotoViewerProvider>
  </div>;
}

function TriggerControls({
  items,
  scope,
  tick,
  onApi,
}: {
  items: readonly PhotoItem[];
  scope: PhotoScope;
  tick: number;
  onApi?: (api: PhotoViewerApi) => void;
}) {
  const viewer = usePhotoViewer();
  onApi?.(viewer);
  return <>
    <div key={tick}>
      {items.map((item, idx) => (
        <Button key={item.id ?? item.name} onPress={event => viewer.open({
          items,
          index: idx,
          scope,
          trigger: event.target as HTMLElement,
          resolveTrigger: () => document.querySelector<HTMLElement>(`[data-photo-trigger="${item.id ?? item.name}"]`),
        })} data-photo-trigger={item.id ?? item.name}>{item.name}</Button>
      ))}
    </div>
    <Button data-adopted-fallback="true">메뉴</Button>
  </>;
}

beforeEach(() => installEnvironmentMocks());
afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  delete (HTMLElement.prototype as { requestFullscreen?: unknown }).requestFullscreen;
  delete (document as { exitFullscreen?: unknown }).exitFullscreen;
  Object.defineProperty(document, 'fullscreenElement', { configurable: true, value: null });
});

it('opens with accessible roles, navigates with buttons and keys, and restores focus on close', async () => {
  const user = userEvent.setup();
  const outerEscape = vi.fn();
  const items = [makeItem('1', 'very-long-photo-name-for-checking-expansion.png'), makeItem('2', 'second.png'), makeItem('3', 'third.png')];
  const { container } = render(<ViewerHarness items={items} onOuterEscape={outerEscape} />);

  const opener = within(container).getByRole('button', { name: items[0].name });
  await user.click(opener);

  const dialog = await screen.findByRole('dialog', { name: '사진 보기' });
  expect(within(dialog).getByRole('button', { name: '닫기' })).toBe(document.activeElement);
  await waitFor(() => expect(within(dialog).getByRole('img', { name: items[0].name })).toBeTruthy());
  expect(within(dialog).getByText('1 / 3')).toBeTruthy();

  const nameButton = within(dialog).getByRole('button', { name: items[0].name });
  expect(nameButton.getAttribute('aria-expanded')).toBe('false');
  await user.click(nameButton);
  expect(nameButton.getAttribute('aria-expanded')).toBe('true');

  const prev = within(dialog).getByRole('button', { name: '이전 사진' });
  const next = within(dialog).getByRole('button', { name: '다음 사진' });
  expect((prev as HTMLButtonElement).disabled).toBe(true);
  expect((next as HTMLButtonElement).disabled).toBe(false);

  await user.keyboard('{ArrowRight}');
  expect(within(dialog).getByText('2 / 3')).toBeTruthy();
  expect(within(dialog).getByRole('button', { name: 'second.png' }).getAttribute('aria-expanded')).toBe('false');
  await waitFor(() => expect(within(dialog).getByRole('img', { name: 'second.png' })).toBeTruthy());

  fireEvent.keyDown(dialog, { key: 'ArrowRight', isComposing: true });
  expect(within(dialog).getByText('2 / 3')).toBeTruthy();

  await user.click(next);
  expect(within(dialog).getByText('3 / 3')).toBeTruthy();
  expect((next as HTMLButtonElement).disabled).toBe(true);

  await user.keyboard('{ArrowLeft}');
  expect(within(dialog).getByText('2 / 3')).toBeTruthy();

  for (let i = 0; i < 6; i++) {
    await user.tab();
    expect(dialog.contains(document.activeElement)).toBe(true);
  }

  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(outerEscape).not.toHaveBeenCalled();
  expect(document.activeElement).toBe(opener);
});

it('hides prev/next for a single photo and restores focus to a replaced trigger via resolveTrigger', async () => {
  const user = userEvent.setup();
  const items = [makeItem('1', 'only.png')];
  const { container, rerender } = render(<ViewerHarness items={items} tick={0} />);

  const originalTrigger = container.querySelector<HTMLElement>('[data-photo-trigger="1"]')!;
  await user.click(originalTrigger);
  const dialog = await screen.findByRole('dialog', { name: '사진 보기' });
  expect(within(dialog).queryByRole('button', { name: '이전 사진' })).toBeNull();
  expect(within(dialog).queryByRole('button', { name: '다음 사진' })).toBeNull();

  rerender(<ViewerHarness items={items} tick={1} />);
  const replacedTrigger = container.querySelector<HTMLElement>('[data-photo-trigger="1"]')!;
  expect(replacedTrigger).not.toBe(originalTrigger);

  await user.click(within(dialog).getByRole('button', { name: '닫기' }));
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(document.activeElement).toBe(replacedTrigger);
});

it('handles loading status, read/decode errors, and closes stale ImageBitmaps', async () => {
  const user = userEvent.setup();
  let releaseFirst!: (data: Uint8Array) => void;
  const firstPromise = new Promise<Uint8Array>(resolve => { releaseFirst = resolve; });
  const items = [
    makeItem('1', 'slow.png', () => firstPromise),
    makeItem('2', 'broken.png', async () => { throw new Error('network'); }),
    makeItem('3', 'late-decode.png'),
  ];
  const { container } = render(<ViewerHarness items={items} />);

  await user.click(within(container).getByRole('button', { name: 'slow.png' }));
  const dialog = await screen.findByRole('dialog', { name: '사진 보기' });
  expect(within(dialog).getByText('사진을 읽는 중입니다')).toBeTruthy();
  expect(dialog.querySelector('canvas')?.hasAttribute('hidden')).toBe(true);

  await user.click(within(dialog).getByRole('button', { name: '다음 사진' }));
  await waitFor(() => expect(within(dialog).getByText('사진을 읽지 못했습니다')).toBeTruthy());

  await act(async () => { releaseFirst(new Uint8Array([1])); await Promise.resolve(); });
  expect(within(dialog).getByText('사진을 읽지 못했습니다')).toBeTruthy();
  expect(lastDraw).toBeNull();

  let finishDecode!: () => void;
  decodeGate = new Promise<void>(resolve => { finishDecode = resolve; });
  await user.click(within(dialog).getByRole('button', { name: '다음 사진' }));
  await waitFor(() => expect(images.length).toBe(1));
  expect(images[0].closed).toBe(false);

  await user.click(within(dialog).getByRole('button', { name: '닫기' }));
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  await act(async () => { finishDecode(); await Promise.resolve(); });
  expect(images[0].closed).toBe(true);

  decodeGate = null;
  decodeShouldReject = true;
  await user.click(within(container).getByRole('button', { name: 'late-decode.png' }));
  const reopened = await screen.findByRole('dialog', { name: '사진 보기' });
  await waitFor(() => expect(within(reopened).getByText('사진을 읽지 못했습니다')).toBeTruthy());
  expect(reopened.querySelector('canvas')?.hasAttribute('hidden')).toBe(true);
});

it('supports zoom buttons, keys, wheel, pointer pan/pinch, and stage resize', async () => {
  const user = userEvent.setup();
  const { container } = render(<ViewerHarness items={[makeItem('1', 'zoom.png')]} />);
  await user.click(within(container).getByRole('button', { name: 'zoom.png' }));
  const dialog = await screen.findByRole('dialog', { name: '사진 보기' });
  await waitFor(() => expect(lastDraw).not.toBeNull());

  const fitRect = [...lastDraw!.args];
  const stage = dialog.querySelector('.chat-photo-image') as HTMLElement;
  const wheelEvent = Object.assign(new WheelEvent('wheel', { deltaY: -100, cancelable: true }), { clientX: 60, clientY: 60 });
  stage.dispatchEvent(wheelEvent);
  expect(wheelEvent.defaultPrevented).toBe(true);
  expect(lastDraw!.args[2]).toBeGreaterThan(fitRect[2]);

  await user.click(within(dialog).getByRole('button', { name: '사진 축소' }));
  await user.click(within(dialog).getByRole('button', { name: '사진 확대' }));
  const beforeKey = lastDraw!.args[2];
  await user.keyboard('+');
  expect(lastDraw!.args[2]).toBeGreaterThan(beforeKey);
  const afterPlus = lastDraw!.args[2];
  await user.keyboard('=');
  expect(lastDraw!.args[2]).toBeGreaterThan(afterPlus);
  await user.keyboard('-');
  expect(lastDraw!.args[2]).toBeLessThan(lastDraw!.args[2] * 1.01);

  fireEvent.pointerDown(stage, { pointerId: 1, button: 0, clientX: 100, clientY: 60 });
  fireEvent.pointerMove(stage, { pointerId: 1, button: 0, clientX: 10000, clientY: 60 });
  expect(lastDraw!.args[0]).toBeLessThanOrEqual(0);
  fireEvent.pointerUp(stage, { pointerId: 1, button: 0, clientX: 10000, clientY: 60 });

  await user.click(within(dialog).getByRole('button', { name: '화면 맞춤' }));
  expect(lastDraw!.args[2]).toBeCloseTo(fitRect[2]);

  fireEvent.pointerDown(stage, { pointerId: 1, button: 0, clientX: 60, clientY: 60 });
  fireEvent.pointerDown(stage, { pointerId: 2, button: 0, clientX: 140, clientY: 60 });
  fireEvent.pointerMove(stage, { pointerId: 2, button: 0, clientX: 180, clientY: 60 });
  expect(lastDraw!.args[2]).toBeGreaterThan(fitRect[2]);
  fireEvent.pointerCancel(stage, { pointerId: 1 });
  const afterCancel = [...lastDraw!.args];
  fireEvent.pointerMove(stage, { pointerId: 1, button: 0, clientX: 20, clientY: 60 });
  expect(lastDraw!.args).toEqual(afterCancel);

  fireEvent.pointerDown(stage, { pointerId: 3, button: 0, clientX: 100, clientY: 60 });
  fireEvent(stage, new Event('lostpointercapture', { bubbles: false }));
  fireEvent.lostPointerCapture(stage, { pointerId: 3 });
  fireEvent.pointerMove(stage, { pointerId: 3, button: 0, clientX: 20, clientY: 60 });
  expect(lastDraw!.args).toEqual(afterCancel);

  stageWidth = 300;
  stageHeight = 180;
  act(() => { resizeCallbacks.forEach(cb => cb()); });
  expect(lastDraw!.args[2] / 300).toBeCloseTo(afterCancel[2] / 200);
});

it('distinguishes unsupported fullscreen, native fullscreen Escape, browser exit, and late completion', async () => {
  const user = userEvent.setup();
  const { container } = render(<ViewerHarness items={[makeItem('1', 'full.png')]} />);
  await user.click(within(container).getByRole('button', { name: 'full.png' }));
  const dialog = await screen.findByRole('dialog', { name: '사진 보기' });
  const fullButton = within(dialog).getByRole('button', { name: '전체화면' });

  await user.click(fullButton);
  expect(fullButton.getAttribute('aria-pressed')).toBe('true');
  expect(dialog.querySelector('.chat-photo-full-status')?.textContent)
    .toBe('브라우저 전체화면을 사용할 수 없어 앱 화면 전체로 표시합니다');
  await user.click(fullButton);
  expect(fullButton.getAttribute('aria-pressed')).toBe('false');

  let deny = false;
  let resolvePendingFull: (() => void) | null | undefined = undefined;
  (HTMLElement.prototype as { requestFullscreen?: () => Promise<void> }).requestFullscreen = function () {
    if (deny) return Promise.reject(new Error('denied'));
    const enter = () => {
      Object.defineProperty(document, 'fullscreenElement', { configurable: true, value: this });
      document.dispatchEvent(new Event('fullscreenchange'));
    };
    if (resolvePendingFull !== undefined) {
      return new Promise<void>(resolve => { resolvePendingFull = () => { enter(); resolve(); }; });
    }
    enter();
    return Promise.resolve();
  };
  (document as { exitFullscreen?: () => Promise<void> }).exitFullscreen = async () => {
    Object.defineProperty(document, 'fullscreenElement', { configurable: true, value: null });
    document.dispatchEvent(new Event('fullscreenchange'));
  };

  await user.click(fullButton);
  const surface = dialog.querySelector('.chat-photo-surface');
  expect(document.fullscreenElement).toBe(surface);
  await user.keyboard('{Escape}');
  expect(screen.getByRole('dialog', { name: '사진 보기' })).toBe(dialog);

  await act(async () => { await document.exitFullscreen(); });
  expect(screen.getByRole('dialog', { name: '사진 보기' })).toBe(dialog);
  expect(fullButton.getAttribute('aria-pressed')).toBe('false');

  deny = true;
  await user.click(fullButton);
  expect(dialog.querySelector('.chat-photo-full-status')?.textContent)
    .toBe('브라우저 전체화면을 사용할 수 없어 앱 화면 전체로 표시합니다');
  await user.click(fullButton);
  deny = false;

  resolvePendingFull = null;
  await user.click(fullButton);
  await user.click(within(dialog).getByRole('button', { name: '닫기' }));
  await act(async () => { resolvePendingFull?.(); await Promise.resolve(); });
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(document.fullscreenElement).toBeNull();
});

it('closes on scope change or unmount, and keeps viewer open when adopting chat scope', async () => {
  const user = userEvent.setup();
  const items = [makeItem('1', 'a.png'), makeItem('2', 'b.png')];
  let viewerApi!: PhotoViewerApi;
  const { container, rerender, unmount } = render(
    <ViewerHarness items={items} scope={{ source: 'A', chatId: 0 }} onApi={api => { viewerApi = api; }} />,
  );

  await user.click(within(container).getByRole('button', { name: 'a.png' }));
  const dialog = await screen.findByRole('dialog', { name: '사진 보기' });
  await waitFor(() => expect(images.length).toBe(1));

  act(() => {
    viewerApi.adoptScope(
      { source: 'A', chatId: 0 },
      { source: 'A', chatId: 7 },
      () => container.querySelector<HTMLElement>('[data-adopted-fallback]'),
    );
  });
  rerender(<ViewerHarness items={items} scope={{ source: 'A', chatId: 7 }} onApi={api => { viewerApi = api; }} />);
  expect(screen.getByRole('dialog', { name: '사진 보기' })).toBe(dialog);
  expect(images[0].closed).toBe(false);

  // Late adoption from an unrelated source does not affect the active chat viewer.
  act(() => { viewerApi.adoptScope({ source: 'A', chatId: 0 }, { source: 'A', chatId: 99 }); });
  rerender(<ViewerHarness items={items} scope={{ source: 'B', chatId: 7 }} onApi={api => { viewerApi = api; }} />);
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(images[0].closed).toBe(true);

  await user.click(within(container).getByRole('button', { name: 'b.png' }));
  await screen.findByRole('dialog', { name: '사진 보기' });
  await waitFor(() => expect(images.length).toBe(2));
  unmount();
  expect(images[1].closed).toBe(true);
});
