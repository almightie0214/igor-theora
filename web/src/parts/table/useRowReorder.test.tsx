import { act, render, screen } from '@testing-library/react';
import { expect, it } from 'vitest';
import { insideScrollBounds, rowReorderHandle, useRowReorder } from './useRowReorder';

function rect(top: number, height = 36): DOMRect {
  return { left: 0, right: 300, top, bottom: top + height, width: 300, height, x: 0, y: top, toJSON: () => ({}) } as DOMRect;
}

function Harness({ enabled = true, capturePointer = false, onCommit, onActive }: {
  enabled?: boolean; capturePointer?: boolean; onCommit: (from: string, to: string) => void; onActive?: (active: boolean) => void;
}) {
  const { root, drag, handlers } = useRowReorder<string>({
    enabled, capturePointer, onCommit, onActiveChange: onActive,
    resolveItem: (target, container, touch) => rowReorderHandle(target, container, '[data-row-handle]', touch)?.dataset.rowHandle ?? null,
    resolveDrop: (container, item, point) => {
      if (!insideScrollBounds(container, point)) return null;
      const hit = [...container.querySelectorAll<HTMLElement>('[data-row-handle]')].find(node => {
        const box = node.closest('tr')!.getBoundingClientRect();
        return point.x >= box.left && point.x <= box.right && point.y >= box.top && point.y <= box.bottom;
      });
      const id = hit?.dataset.rowHandle ?? null;
      return id && id !== item ? id : null;
    },
  });
  return <div ref={root} data-testid="reorder-root" {...handlers}>
    <div className="table-scroll" data-testid="scroll">
      <table>
        <thead><tr><th>Name<div className="table-resize-boundary" data-testid="resize-boundary"><input type="range" role="slider" aria-label="Name 열 너비" /></div></th></tr></thead>
        <tbody>
          <tr data-testid="row-a"><td><button type="button" data-row-handle="a">A</button><span data-testid="cell-a">Cell A</span></td></tr>
          <tr data-testid="row-b"><td><button type="button" data-row-handle="b">B</button><span data-testid="cell-b">Cell B</span></td></tr>
        </tbody>
      </table>
    </div>
    <output data-testid="drag">{drag ? `${drag.item}->${drag.target}` : ''}</output>
  </div>;
}

function stubGeometry() {
  screen.getByTestId('scroll').getBoundingClientRect = () => rect(0, 100);
  screen.getByTestId('row-a').getBoundingClientRect = () => rect(0, 36);
  screen.getByTestId('row-b').getBoundingClientRect = () => rect(36, 36);
}

function dispatchPointer(target: EventTarget, type: string, init: PointerEventInit & { pageX?: number; pageY?: number }) {
  const event = new PointerEvent(type, { bubbles: true, cancelable: true, ...init });
  Object.defineProperty(event, 'pageX', { value: init.pageX ?? init.clientX ?? 0 });
  Object.defineProperty(event, 'pageY', { value: init.pageY ?? init.clientY ?? 0 });
  act(() => { target.dispatchEvent(event); });
}

it('commits a reorder across rows and cancels cleanly on Escape without committing or suppressing clicks', () => {
  const commits: [string, string][] = [], states: boolean[] = [];
  render(<Harness onCommit={(from, to) => commits.push([from, to])} onActive={active => states.push(active)} />);
  stubGeometry();
  const cell = screen.getByTestId('cell-a');
  dispatchPointer(cell, 'pointerdown', { button: 0, pointerId: 1, pointerType: 'mouse', clientX: 20, clientY: 10 });
  dispatchPointer(window, 'pointermove', { pointerId: 1, pointerType: 'mouse', clientX: 20, clientY: 50 });
  expect(screen.getByTestId('drag').textContent).toBe('a->b');
  dispatchPointer(window, 'pointerup', { pointerId: 1, pointerType: 'mouse', clientX: 20, clientY: 50 });
  expect(commits).toEqual([['a', 'b']]);
  expect(states).toEqual([true, false]);

  // Escape cancels an active drag without committing.
  dispatchPointer(cell, 'pointerdown', { button: 0, pointerId: 2, pointerType: 'mouse', clientX: 20, clientY: 10 });
  dispatchPointer(window, 'pointermove', { pointerId: 2, pointerType: 'mouse', clientX: 20, clientY: 50 });
  expect(screen.getByTestId('drag').textContent).toBe('a->b');
  act(() => { window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true })); });
  expect(screen.getByTestId('drag').textContent).toBe('');
  dispatchPointer(window, 'pointerup', { pointerId: 2, pointerType: 'mouse', clientX: 20, clientY: 50 });
  expect(commits).toEqual([['a', 'b']]);
  expect(states).toEqual([true, false, true, false]);
});

it('rejects touch drags started outside the handle and drops outside scroll bounds', () => {
  const commits: [string, string][] = [];
  render(<Harness onCommit={(from, to) => commits.push([from, to])} />);
  stubGeometry();
  dispatchPointer(screen.getByTestId('cell-a'), 'pointerdown', { button: 0, pointerId: 3, pointerType: 'touch', clientX: 20, clientY: 10 });
  dispatchPointer(window, 'pointermove', { pointerId: 3, pointerType: 'touch', clientX: 20, clientY: 50 });
  dispatchPointer(window, 'pointerup', { pointerId: 3, pointerType: 'touch', clientX: 20, clientY: 50 });
  expect(commits).toEqual([]);

  dispatchPointer(screen.getByRole('button', { name: 'A' }), 'pointerdown', { button: 0, pointerId: 4, pointerType: 'touch', clientX: 20, clientY: 10 });
  dispatchPointer(window, 'pointermove', { pointerId: 4, pointerType: 'touch', clientX: 20, clientY: 150 });
  dispatchPointer(window, 'pointerup', { pointerId: 4, pointerType: 'touch', clientX: 20, clientY: 150 });
  expect(commits).toEqual([]);
});

it('ignores column resize boundary drags and keeps previous order on pointercancel, lostpointercapture and unmount', () => {
  const commits: [string, string][] = [], states: boolean[] = [];
  const view = render(<Harness capturePointer onCommit={(from, to) => commits.push([from, to])} onActive={active => states.push(active)} />);
  stubGeometry();

  // Dragging a column resize boundary must never reorder rows.
  dispatchPointer(screen.getByTestId('resize-boundary'), 'pointerdown', { button: 0, pointerId: 10, pointerType: 'mouse', clientX: 20, clientY: 10 });
  dispatchPointer(window, 'pointermove', { pointerId: 10, pointerType: 'mouse', clientX: 20, clientY: 50 });
  dispatchPointer(window, 'pointerup', { pointerId: 10, pointerType: 'mouse', clientX: 20, clientY: 50 });
  expect(commits).toEqual([]); expect(states).toEqual([]);

  const cell = screen.getByTestId('cell-a'), root = screen.getByTestId('reorder-root');
  // pointercancel cancels active drag without committing.
  dispatchPointer(cell, 'pointerdown', { button: 0, pointerId: 11, pointerType: 'mouse', clientX: 20, clientY: 10 });
  dispatchPointer(window, 'pointermove', { pointerId: 11, pointerType: 'mouse', clientX: 20, clientY: 50 });
  expect(screen.getByTestId('drag').textContent).toBe('a->b');
  dispatchPointer(window, 'pointercancel', { pointerId: 11, pointerType: 'mouse', clientX: 20, clientY: 50 });
  expect(screen.getByTestId('drag').textContent).toBe('');
  dispatchPointer(window, 'pointerup', { pointerId: 11, pointerType: 'mouse', clientX: 20, clientY: 50 });
  expect(commits).toEqual([]);

  // lostpointercapture on root cancels active drag without committing.
  dispatchPointer(cell, 'pointerdown', { button: 0, pointerId: 12, pointerType: 'mouse', clientX: 20, clientY: 10 });
  dispatchPointer(window, 'pointermove', { pointerId: 12, pointerType: 'mouse', clientX: 20, clientY: 50 });
  expect(screen.getByTestId('drag').textContent).toBe('a->b');
  dispatchPointer(root, 'lostpointercapture', { pointerId: 12, pointerType: 'mouse', clientX: 20, clientY: 50 });
  expect(screen.getByTestId('drag').textContent).toBe('');
  dispatchPointer(window, 'pointerup', { pointerId: 12, pointerType: 'mouse', clientX: 20, clientY: 50 });
  expect(commits).toEqual([]);

  // Unmounting (leaving screen) during an active drag cleans up without committing.
  dispatchPointer(cell, 'pointerdown', { button: 0, pointerId: 13, pointerType: 'mouse', clientX: 20, clientY: 10 });
  dispatchPointer(window, 'pointermove', { pointerId: 13, pointerType: 'mouse', clientX: 20, clientY: 50 });
  expect(screen.getByTestId('drag').textContent).toBe('a->b');
  view.unmount();
  dispatchPointer(window, 'pointerup', { pointerId: 13, pointerType: 'mouse', clientX: 20, clientY: 50 });
  expect(commits).toEqual([]);
  expect(states).toEqual([true, false, true, false, true, false]);
});
