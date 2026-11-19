import { Component, useLayoutEffect, useRef } from 'react';
import type { ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { rememberFocus } from './leave';

/** Keep a single React subtree while its DOM host moves between toolbar and popover. */
export function SlotHost({ node, className }: { node: HTMLElement; className?: string }) {
  const host = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const target = host.current;
    if (!target || node.parentElement === target) return;
    const restore = node.contains(document.activeElement) ? rememberFocus() : null;
    const move = (target as HTMLElement & { moveBefore?: (child: Node, before: Node | null) => void }).moveBefore;
    if (move && node.isConnected && target.isConnected) move.call(target, node, null);
    else target.append(node);
    if (restore && !node.contains(document.activeElement)) restore();
  }, [node]);
  return <div ref={host} className={className} />;
}
export function PortalSlot({ slot, children }: { slot: HTMLElement; children: ReactNode }) {
  return createPortal(<div className="header-slot-portal" onKeyDown={event => {
    if (event.key !== 'Escape' || event.isDefaultPrevented()) return;
    if (!(event.target instanceof Node) || !event.currentTarget.contains(event.target)) return;
    slot.parentElement?.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', code: 'Escape', bubbles: true, cancelable: true }));
  }}>{children}</div>, slot);
}
export class PreservedFocus extends Component<{
  mode: string; slots: readonly HTMLElement[]; onRestore: (restore: () => void) => void; children: ReactNode;
}, Record<string, never>, (() => void) | null> {
  getSnapshotBeforeUpdate(previous: { mode: string }) {
    if (previous.mode === this.props.mode) return null;
    return this.props.slots.some(slot => slot.contains(document.activeElement)) ? rememberFocus() : null;
  }
  componentDidUpdate(_previous: unknown, _state: unknown, restore: (() => void) | null) {
    if (!restore) return;
    restore(); this.props.onRestore(restore);
  }
  render() { return this.props.children; }
}
