import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { Button } from '../parts/controls';
import { Menu, ModalDialog } from '../parts/surfaces';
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

it('shows tooltip on keyboard focus for table cells, column headers and selectable menu item ARIA roles', () => {
  render(<Shell>
    <main>
      <table role="grid">
        <thead>
          <tr>
            <th role="columnheader" tabIndex={0} data-testid="colhead">
              <span data-testid="colhead-label">잘린 표 열 머리글 이름</span>
            </th>
          </tr>
        </thead>
        <tbody>
          <tr>
            <th role="rowheader" tabIndex={0} data-testid="rowhead">
              <div data-testid="rowhead-label">잘린 행 머리글 제목</div>
            </th>
            <td role="gridcell" tabIndex={0} data-testid="gridcell">
              <div data-testid="gridcell-label">잘린 격자 셀 본문 텍스트</div>
            </td>
          </tr>
        </tbody>
      </table>
      <div role="menu">
        <div role="menuitemradio" aria-checked="true" tabIndex={0} data-testid="radio">
          <span data-testid="radio-label">잘린 단일 선택 메뉴 항목</span>
        </div>
        <div role="menuitemcheckbox" aria-checked="false" tabIndex={0} data-testid="checkbox">
          <span data-testid="checkbox-label">잘린 다중 선택 메뉴 항목</span>
        </div>
      </div>
    </main>
  </Shell>);
  const cases = [
    ['colhead', 'colhead-label', '잘린 표 열 머리글 이름'],
    ['rowhead', 'rowhead-label', '잘린 행 머리글 제목'],
    ['gridcell', 'gridcell-label', '잘린 격자 셀 본문 텍스트'],
    ['radio', 'radio-label', '잘린 단일 선택 메뉴 항목'],
    ['checkbox', 'checkbox-label', '잘린 다중 선택 메뉴 항목'],
  ] as const;
  for (const [, labelId] of cases) setEllipsisLayout(screen.getByTestId(labelId), true);

  for (const [hostId, , expected] of cases) {
    const host = screen.getByTestId(hostId);
    fireEvent.focusIn(host);
    expect(screen.getByRole('tooltip').textContent).toBe(expected);
    fireEvent.focusOut(host);
    expect(screen.queryByRole('tooltip')).toBeNull();
  }
});

it('keeps a visible focus tooltip repositioned across scroll, closes when out of view or on pointer scroll, and resets coordinates before remeasuring', () => {
  render(<Shell>
    <main>
      <div data-testid="scroller" style={{ overflowY: 'auto' }}>
        <a href="/task/g/a" data-testid="left-link">왼쪽으로 옮길 매우 긴 잘린 제목</a>
        <a href="/task/g/b" data-testid="right-link">오른쪽 끝 잘린 제목</a>
      </div>
    </main>
  </Shell>);
  const scroller = screen.getByTestId('scroller');
  const leftLink = screen.getByTestId('left-link');
  const rightLink = screen.getByTestId('right-link');
  setEllipsisLayout(leftLink, true);
  setEllipsisLayout(rightLink, true);

  const rect = (left: number, top: number, width: number, height: number): DOMRect => ({
    left, top, width, height, right: left + width, bottom: top + height, x: left, y: top, toJSON: () => ({}),
  });
  let scrollerBox = rect(0, 100, 1024, 400);
  let leftBox = rect(40, 260, 120, 20);
  const rightBox = rect(900, 200, 100, 20);
  scroller.getBoundingClientRect = () => scrollerBox;
  leftLink.getBoundingClientRect = () => leftBox;
  rightLink.getBoundingClientRect = () => rightBox;

  // Focus-triggered scroll keeps the tooltip open and updates its position.
  fireEvent.focusIn(leftLink);
  const tip = screen.getByRole('tooltip');
  expect(tip.textContent).toBe('왼쪽으로 옮길 매우 긴 잘린 제목');
  const topBefore = tip.style.top;
  leftBox = rect(40, 180, 120, 20);
  fireEvent.scroll(scroller);
  expect(screen.getByRole('tooltip')).toBe(tip);
  expect(tip.style.top).not.toBe(topBefore);

  // Scrolling the focused anchor outside its scroll container hides display without dropping focus session;
  // scrolling back into view restores the focus tooltip, and resize unclip/reclip behaves the same way.
  leftBox = rect(40, 60, 120, 20);
  fireEvent.scroll(scroller);
  expect(screen.queryByRole('tooltip')).toBeNull();
  leftBox = rect(40, 220, 120, 20);
  fireEvent.scroll(scroller);
  expect(screen.getByRole('tooltip').textContent).toBe('왼쪽으로 옮길 매우 긴 잘린 제목');

  setEllipsisLayout(leftLink, false);
  fireEvent(window, new Event('resize'));
  expect(screen.queryByRole('tooltip')).toBeNull();
  setEllipsisLayout(leftLink, true);
  fireEvent(window, new Event('resize'));
  expect(screen.getByRole('tooltip').textContent).toBe('왼쪽으로 옮길 매우 긴 잘린 제목');

  // Escape permanently terminates the focus session so later scroll does not reopen the tooltip.
  fireEvent.keyDown(document, { key: 'Escape' });
  expect(screen.queryByRole('tooltip')).toBeNull();
  fireEvent.scroll(scroller);
  expect(screen.queryByRole('tooltip')).toBeNull();

  // Pointer tooltip closes immediately on scroll.
  leftBox = rect(40, 260, 120, 20);
  pointer(rightLink, 'pointerover');
  act(() => { vi.advanceTimersByTime(300); });
  expect(screen.getByRole('tooltip').textContent).toBe('오른쪽 끝 잘린 제목');
  fireEvent.scroll(scroller);
  expect(screen.queryByRole('tooltip')).toBeNull();

  // Switching directly from a right-edge pointer tooltip to a left focus tooltip resets inline left/top before measuring.
  pointer(rightLink, 'pointerover');
  act(() => { vi.advanceTimersByTime(300); });
  const mountedTip = screen.getByRole('tooltip');
  const seenBeforeMeasure: Array<{ left: string; top: string }> = [];
  mountedTip.getBoundingClientRect = () => {
    seenBeforeMeasure.push({ left: mountedTip.style.left, top: mountedTip.style.top });
    return rect(0, 0, 220, 24);
  };
  fireEvent.focusIn(leftLink);
  expect(screen.getByRole('tooltip').textContent).toBe('왼쪽으로 옮길 매우 긴 잘린 제목');
  expect(seenBeforeMeasure.at(-1)).toEqual({ left: '0px', top: '0px' });

  // Disconnecting or hiding the anchor via invalid layout clears the tooltip node cleanly.
  scrollerBox = rect(0, 100, 1024, 400);
  const other = document.createElement('div');
  other.setAttribute('role', 'tooltip');
  other.textContent = '다른 툴팁';
  document.body.append(other);
  fireEvent.scroll(scroller);
  expect(screen.getAllByRole('tooltip')).toEqual([other]);
  other.remove();
});

it('retains a focus session when focusin precedes async nested scroll-into-view and reveals the tooltip once visible', () => {
  render(<Shell>
    <main>
      <div data-testid="outer" style={{ overflowY: 'auto' }}>
        <div data-testid="inner" style={{ overflowX: 'auto' }}>
          <table role="grid">
            <tbody>
              <tr>
                <td role="gridcell" tabIndex={0} data-testid="offscreen-cell">
                  <div data-testid="offscreen-text">비동기 스크롤 뒤 화면 안으로 들어올 잘린 셀</div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </main>
  </Shell>);
  const outer = screen.getByTestId('outer');
  const inner = screen.getByTestId('inner');
  const cell = screen.getByTestId('offscreen-cell');
  const text = screen.getByTestId('offscreen-text');
  setEllipsisLayout(text, true);

  const rect = (left: number, top: number, width: number, height: number): DOMRect => ({
    left, top, width, height, right: left + width, bottom: top + height, x: left, y: top, toJSON: () => ({}),
  });
  outer.getBoundingClientRect = () => rect(0, 100, 600, 300);
  inner.getBoundingClientRect = () => rect(0, 100, 400, 300);
  // Initially outside both inner (x > 400) and outer (y > 400), simulating React Aria focus({ preventScroll: true }).
  let textBox = rect(460, 520, 120, 20);
  text.getBoundingClientRect = () => textBox;

  fireEvent.focusIn(cell);
  expect(screen.queryByRole('tooltip')).toBeNull();

  // First scroll (inner horizontal scrollIntoView) brings x inside inner, still below outer bottom.
  textBox = rect(120, 520, 120, 20);
  fireEvent.scroll(inner);
  expect(screen.queryByRole('tooltip')).toBeNull();

  // Second scroll (outer vertical scrollIntoViewport) brings y inside outer; tooltip now appears.
  textBox = rect(120, 240, 120, 20);
  fireEvent.scroll(outer);
  expect(screen.getByRole('tooltip').textContent).toBe('비동기 스크롤 뒤 화면 안으로 들어올 잘린 셀');
});

it('portals clipped tooltips to document.body as top-layer outside inert when triggered inside real Menu popover or ModalDialog', () => {
  const menuText = '포털 메뉴 표면 폭에 잘리는 매우 긴 프로젝트 항목 이름';
  const dialogText = '모달 대화상자 안에서 말줄임된 긴 본문 제목';
  render(<Shell>
    <main>
      <Menu label="선택 메뉴" selectionMode="single" trigger={<Button>메뉴 열기</Button>}
        items={[{ id: 'long', label: menuText }]} />
    </main>
  </Shell>);
  fireEvent.click(screen.getByRole('button', { name: '메뉴 열기' }));
  const item = screen.getByRole('menuitemradio', { name: menuText });
  const label = item.querySelector<HTMLElement>('.surface-label')!;
  setEllipsisLayout(label, true);

  fireEvent.focusIn(item);
  const menuTip = screen.getByRole('tooltip');
  expect(menuTip.textContent).toBe(menuText);
  expect(menuTip.parentElement).toBe(document.body);
  expect(menuTip.closest('[inert]')).toBeNull();
  expect(menuTip.closest('[aria-hidden="true"]')).toBeNull();
  expect(menuTip.hasAttribute('data-react-aria-top-layer')).toBe(true);
  fireEvent.focusOut(item);
  cleanup();

  render(<Shell>
    <main>
      <ModalDialog isOpen title="확인">
        <a href="/goal/g1" data-testid="modal-link">{dialogText}</a>
      </ModalDialog>
    </main>
  </Shell>);
  const link = screen.getByTestId('modal-link');
  setEllipsisLayout(link, true);
  pointer(link, 'pointerover');
  act(() => { vi.advanceTimersByTime(300); });
  const dialogTip = screen.getByRole('tooltip');
  expect(dialogTip.textContent).toBe(dialogText);
  expect(dialogTip.parentElement).toBe(document.body);
  expect(dialogTip.closest('[inert]')).toBeNull();
  expect(dialogTip.closest('[aria-hidden="true"]')).toBeNull();
});

it('skips clipped wrapper blocks whose inline descendant already has a title on both pointer and keyboard focus', () => {
  render(<Shell>
    <main>
      <table role="grid">
        <tbody>
          <tr>
            <td role="gridcell" tabIndex={0} data-testid="commit-cell">
              <div className="table-cell-content" data-testid="commit-wrap">
                <span data-testid="commit-span" title="0123456789abcdef0123456789abcdef01234567">0123456789ab</span>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
      <button type="button" data-testid="read-btn">
        <span className="control-button-content" data-testid="btn-wrap">
          <span data-testid="btn-span" title="전체 모델 이름">전체 모델 이름</span>
        </span>
      </button>
    </main>
  </Shell>);
  const commitWrap = screen.getByTestId('commit-wrap');
  const commitSpan = screen.getByTestId('commit-span');
  const btnWrap = screen.getByTestId('btn-wrap');
  const btnSpan = screen.getByTestId('btn-span');
  setEllipsisLayout(commitWrap, true);
  setEllipsisLayout(btnWrap, true);

  pointer(commitSpan, 'pointerover');
  act(() => { vi.advanceTimersByTime(400); });
  expect(screen.queryByRole('tooltip')).toBeNull();

  pointer(commitWrap, 'pointerover');
  act(() => { vi.advanceTimersByTime(400); });
  expect(screen.queryByRole('tooltip')).toBeNull();

  fireEvent.focusIn(screen.getByTestId('commit-cell'));
  expect(screen.queryByRole('tooltip')).toBeNull();

  pointer(btnSpan, 'pointerover');
  act(() => { vi.advanceTimersByTime(400); });
  expect(screen.queryByRole('tooltip')).toBeNull();

  fireEvent.focusIn(screen.getByTestId('read-btn'));
  expect(screen.queryByRole('tooltip')).toBeNull();
});
