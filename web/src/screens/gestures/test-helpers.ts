import { fireEvent } from '@testing-library/react';
export function pointer(target: Element, type: string, extra: PointerEventInit = {}) {
  const event = new PointerEvent(type, { bubbles: true, cancelable: true, pointerType: 'mouse', pointerId: 7,
    button: 2, buttons: type === 'pointerup' ? 0 : 2, clientX: 100, clientY: 100, ...extra });
  fireEvent(target, event); return event;
}
export function stroke(target: Element, sequence: string, finish = true) {
  pointer(target, 'pointerdown'); let x = 100, y = 100;
  for (const direction of sequence) {
    x += direction === 'L' ? -20 : direction === 'R' ? 20 : 0;
    y += direction === 'U' ? -20 : direction === 'D' ? 20 : 0;
    pointer(target, 'pointermove', { clientX: x, clientY: y });
  }
  if (finish) pointer(target, 'pointerup', { clientX: x, clientY: y });
}
export function scrollMetrics(node: HTMLElement) {
  node.style.overflowY = 'auto';
  Object.defineProperties(node, { scrollHeight: { configurable: true, value: 1000 }, clientHeight: { configurable: true, value: 100 } });
  node.scrollTop = 250;
}
