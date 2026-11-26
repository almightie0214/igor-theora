import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { Shell } from './Shell';

function setEllipsisLayout(el: HTMLElement, clipped: boolean) {
  el.style.overflow = 'hidden';
  el.style.textOverflow = 'ellipsis';
  Object.defineProperty(el, 'clientWidth', { configurable: true, value: 80 });
  Object.defineProperty(el, 'scrollWidth', { configurable: true, value: clipped ? 220 : 60 });
}

function pointer(target: Element, type: 'pointerover' | 'pointerout' | 'pointerdown' | 'pointerup', init: PointerEventInit = {}) {
  fireEvent(target, new PointerEvent(type, { bubbles: true, cancelable: true, pointerType: 'mouse', ...init }));
}

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date', 'setTimeout', 'clearTimeout'] });
});

afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

it('shows the standard tooltip after hover delay only for clipped text and hides on leave or Escape', () => {
  render(<Shell>
    <main>
      <span data-testid="clipped">매우 긴 말줄임 작업 제목 전체 내용</span>
      <span data-testid="plain">짧은 제목</span>
    </main>
  </Shell>);
  const clipped = screen.getByTestId('clipped');
  const plain = screen.getByTestId('plain');
  setEllipsisLayout(clipped, true);
  setEllipsisLayout(plain, false);

  pointer(plain, 'pointerover');
  act(() => { vi.advanceTimersByTime(400); });
  expect(screen.queryByRole('tooltip')).toBeNull();

  pointer(clipped, 'pointerover');
  expect(screen.queryByRole('tooltip')).toBeNull();
  act(() => { vi.advanceTimersByTime(150); });
  expect(screen.queryByRole('tooltip')).toBeNull();
  act(() => { vi.advanceTimersByTime(150); });
  expect(screen.getByRole('tooltip').textContent).toBe('매우 긴 말줄임 작업 제목 전체 내용');

  pointer(clipped, 'pointerout', { relatedTarget: document.body });
  expect(screen.queryByRole('tooltip')).toBeNull();

  pointer(clipped, 'pointerover');
  act(() => { vi.advanceTimersByTime(300); });
  expect(screen.getByRole('tooltip').textContent).toBe('매우 긴 말줄임 작업 제목 전체 내용');
  fireEvent.keyDown(document, { key: 'Escape' });
  expect(screen.queryByRole('tooltip')).toBeNull();
});

it('shows tooltip immediately on keyboard focus for clipped links and buttons containing clipped text', () => {
  render(<Shell>
    <main>
      <a href="/task/g/t1" data-testid="link">키보드 포커스로 확인할 긴 Task 제목</a>
      <button type="button" data-testid="button">
        <span data-testid="label">버튼 안에 담긴 잘린 Goal 제목</span>
      </button>
    </main>
  </Shell>);
  const link = screen.getByTestId('link');
  const button = screen.getByTestId('button');
  const label = screen.getByTestId('label');
  setEllipsisLayout(link, true);
  setEllipsisLayout(label, true);

  fireEvent.focusIn(link);
  expect(screen.getByRole('tooltip').textContent).toBe('키보드 포커스로 확인할 긴 Task 제목');
  fireEvent.focusOut(link);
  expect(screen.queryByRole('tooltip')).toBeNull();

  fireEvent.focusIn(button);
  expect(screen.getByRole('tooltip').textContent).toBe('버튼 안에 담긴 잘린 Goal 제목');
  fireEvent.keyDown(document, { key: 'Escape' });
  expect(screen.queryByRole('tooltip')).toBeNull();

  pointer(link, 'pointerdown');
  fireEvent.focusIn(link);
  pointer(window as unknown as Element, 'pointerup');
  expect(screen.queryByRole('tooltip')).toBeNull();
});

it('skips elements that already have a title or another tooltip and ignores touch pointers', () => {
  render(<Shell>
    <main>
      <span data-testid="own-title" title="이미 있는 제목">자체 title이 있는 잘린 글자</span>
      <div title="부모 제목"><a href="/goal/g1" data-testid="parent-title">부모 title 안의 잘린 링크</a></div>
      <span data-testid="touch-target">터치에서는 툴팁을 띄우지 않는 잘린 글자</span>
      <span data-testid="aria-target" aria-describedby="existing-tip">이미 툴팁이 연결된 잘린 글자</span>
      <div id="existing-tip" role="tooltip">기존 툴팁</div>
    </main>
  </Shell>);
  const own = screen.getByTestId('own-title');
  const parentTitle = screen.getByTestId('parent-title');
  const touchTarget = screen.getByTestId('touch-target');
  const ariaTarget = screen.getByTestId('aria-target');
  [own, parentTitle, touchTarget, ariaTarget].forEach(node => setEllipsisLayout(node, true));

  pointer(own, 'pointerover');
  act(() => { vi.advanceTimersByTime(400); });
  expect(screen.getAllByRole('tooltip')).toHaveLength(1);
  expect(screen.getByRole('tooltip').textContent).toBe('기존 툴팁');

  fireEvent.focusIn(parentTitle);
  expect(screen.getAllByRole('tooltip')).toHaveLength(1);

  pointer(ariaTarget, 'pointerover');
  act(() => { vi.advanceTimersByTime(400); });
  expect(screen.getAllByRole('tooltip')).toHaveLength(1);

  screen.getByRole('tooltip').remove();
  pointer(touchTarget, 'pointerover', { pointerType: 'touch' });
  act(() => { vi.advanceTimersByTime(400); });
  expect(screen.queryByRole('tooltip')).toBeNull();
});
