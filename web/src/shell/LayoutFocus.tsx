import { Component, createRef } from 'react';
import type { ReactNode } from 'react';
import { focusReady, focusVisible } from './ScreenRegion';
import './layout-focus.css';

export type LayoutFocusSnapshot = { node: HTMLElement; key: string; href: string };
type Props = {
  mode: string; children: ReactNode;
  resolve: (snapshot: LayoutFocusSnapshot, root: HTMLDivElement) => HTMLElement | null;
};

/** getSnapshotBeforeUpdate runs before React removes or hides the focused node.
 * A layout effect alone is too late to distinguish that node from body focus. */
export class LayoutFocus extends Component<Props, Record<string, never>, LayoutFocusSnapshot | null> {
  private root = createRef<HTMLDivElement>();
  private focused: HTMLElement | null = null;
  private pending: MutationObserver | null = null;
  private pendingSnapshot: LayoutFocusSnapshot | null = null;
  getSnapshotBeforeUpdate(previous: Props): LayoutFocusSnapshot | null {
    if (previous.mode === this.props.mode) return null;
    const node = document.activeElement;
    if (!(node instanceof HTMLElement) || !this.root.current) return null;
    if (node === document.body) return this.pendingSnapshot;
    // React focus capture includes the owner's portalled menus as well.
    if (!this.root.current.contains(node) && node !== this.focused) return null;
    return {
      node, key: layoutFocusKey(node),
      href: node.closest('[data-layout-href]')?.getAttribute('data-layout-href')
        ?? node.closest('a[href]')?.getAttribute('href') ?? '',
    };
  }
  componentDidUpdate(_previous: Props, _state: Record<string, never>, snapshot: LayoutFocusSnapshot | null) {
    if (_previous.mode !== this.props.mode) this.cancelPending();
    if (!snapshot || !this.root.current) return;
    if (this.handoff(snapshot)) return;
    // Modal cleanup can clear the shell's inert ancestor after this commit.
    // Wait for that actual visibility boundary, not a guessed frame delay.
    this.pendingSnapshot = snapshot;
    this.pending = new MutationObserver(() => {
      if (!this.root.current || !layoutOwnerVisible(this.root.current) || this.handoff(snapshot)) this.cancelPending();
    });
    this.pending.observe(document.body, { subtree: true, childList: true, attributes: true,
      attributeFilter: ['hidden', 'inert', 'style', 'class'] });
    document.addEventListener('focusin', this.cancelForFocus, true);
  }
  componentWillUnmount() { this.cancelPending(); }
  private handoff(snapshot: LayoutFocusSnapshot) {
    if (!this.root.current) return true;
    if (focusReady(snapshot.node) && document.activeElement === snapshot.node) return true;
    const active = document.activeElement;
    // Another owner may already have handed focus to the new screen/panel.
    if (active instanceof HTMLElement && active !== document.body && active !== snapshot.node && focusReady(active)) return true;
    return focusVisible(this.props.resolve(snapshot, this.root.current));
  }
  private cancelForFocus = (event: FocusEvent) => {
    if (event.target instanceof HTMLElement && event.target !== document.body && focusReady(event.target)) this.cancelPending();
  };
  private cancelPending() {
    this.pending?.disconnect(); this.pending = null; this.pendingSnapshot = null;
    document.removeEventListener('focusin', this.cancelForFocus, true);
  }
  render() {
    return <div className="shell-layout-focus" ref={this.root} onFocusCapture={event => {
      if (event.target instanceof HTMLElement) this.focused = event.target;
    }}>{this.props.children}</div>;
  }
}

function layoutFocusKey(node: HTMLElement): string {
  const direct = node.closest('[data-layout-focus]')?.getAttribute('data-layout-focus');
  if (direct) return direct;
  if (node.closest('[data-layout-focus-scope="side-heading"]') && node.tagName === 'BUTTON') {
    return 'sidebar-project';
  }
  return '';
}

function layoutOwnerVisible(root: HTMLElement) {
  if (root.closest('[hidden]')) return false;
  for (let node: HTMLElement | null = root; node; node = node.parentElement) {
    if (getComputedStyle(node).display !== 'contents' && !node.checkVisibility({ visibilityProperty: true })) return false;
  }
  return root.isConnected;
}

export function layoutTarget(root: HTMLElement, key: string) {
  return [...root.querySelectorAll<HTMLElement>('[data-layout-focus]')]
    .find(node => node.dataset.layoutFocus === key && focusReady(node)) ?? null;
}
