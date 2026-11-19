import { Component, createRef } from 'react';
import type { ReactNode } from 'react';

type Snapshot = { active: HTMLElement | null; left: number; top: number };
/** React can move a surviving row while sorting. Capture before the DOM commit,
 * not during render or after a delayed focus request from an earlier update. */
export class MarkdownContinuity extends Component<{ children: ReactNode }, object, Snapshot | null> {
  private root = createRef<HTMLDivElement>();
  getSnapshotBeforeUpdate(): Snapshot | null {
    const root = this.root.current, box = root?.firstElementChild;
    if (!(box instanceof HTMLElement)) return null;
    const active = document.activeElement;
    return { active: active instanceof HTMLElement && root?.contains(active) ? active : null,
      left: box.scrollLeft, top: box.scrollTop };
  }
  componentDidUpdate(_props: { children: ReactNode }, _state: object, snapshot: Snapshot | null) {
    const box = this.root.current?.firstElementChild;
    if (!snapshot || !(box instanceof HTMLElement)) return;
    const active = snapshot.active;
    if (active?.isConnected && document.activeElement !== active) active.focus({ preventScroll: true });
    box.scrollLeft = snapshot.left; box.scrollTop = snapshot.top;
  }
  render() { return <div className="surface-markdown-table-state" ref={this.root}>{this.props.children}</div>; }
}
