import { Component, createRef, useContext, useEffect, useRef } from 'react';
import type { ReactNode } from 'react';
import { t } from '../../app/language';
import { Button } from '../../parts/controls';
import { useMedia } from '../../shell/environment';
import { DrawerFocusContext, focusReady } from '../../shell/ScreenRegion';
import './layout.css';

type FocusProps = {
  children: ReactNode; className: string;
  onHiddenFocus: (previous: HTMLElement) => void;
};

type FocusSnapshot = { active: Element | null; contained: boolean };

/** Capture before React hides or removes a subtree: native blur may already have happened by layout effects. */
export class WorkspaceFocusBoundary extends Component<FocusProps> {
  private root = createRef<HTMLDivElement>();
  getSnapshotBeforeUpdate(): FocusSnapshot {
    const active = document.activeElement;
    return { active, contained: Boolean(active && this.root.current?.contains(active)) };
  }
  componentDidUpdate(_props: FocusProps, _state: unknown, snapshot: FocusSnapshot) {
    const root = this.root.current;
    const previous = snapshot.active;
    if (!root || root.closest('[hidden],[inert]') || !(previous instanceof HTMLElement)) return;
    const active = document.activeElement;
    // A nested focus owner may already have handed focus to a visible target.
    if (active instanceof HTMLElement && active !== document.body && active !== previous && focusReady(active)) return;
    const hidden = root.contains(previous) && Boolean(previous.closest('[hidden],[inert]'));
    const removed = snapshot.contained && !previous.isConnected;
    if (hidden || removed) this.props.onHiddenFocus(previous);
  }
  render() { return <div ref={this.root} className={this.props.className}>{this.props.children}</div>; }
}

export type WorkspaceLayoutProps = {
  list?: ReactNode; children: ReactNode;
  /** No target (including an explicit Back) shows the phone list. */
  listVisible: boolean; onBack: () => void;
};

export function WorkspaceLayout({ list, children, listVisible, onBack }: WorkspaceLayoutProps) {
  const phone = useMedia('(width < 760px)');
  const drawerFocus = useContext(DrawerFocusContext);
  const listRef = useRef<HTMLDivElement>(null), areaRef = useRef<HTMLDivElement>(null);
  const backRef = useRef<HTMLButtonElement>(null), opener = useRef<HTMLElement | null>(null);
  const hideList = phone && !listVisible, hideArea = phone && listVisible;
  const prevListVisible = useRef<boolean | null>(null);
  useEffect(() => {
    const was = prevListVisible.current;
    prevListVisible.current = listVisible;
    if (!phone || listVisible || was === false || drawerFocus?.isPending()) return;
    // A newly visited explicit phone route, or a non-drawer transition into the workspace area.
    const active = document.activeElement;
    if (!(active instanceof HTMLElement && areaRef.current?.contains(active) && focusReady(active))) {
      areaRef.current?.focus({ preventScroll: true });
    }
  }, [phone, listVisible, drawerFocus]);
  function handoff(previous: HTMLElement) {
    if (!phone) {
      if (!previous.isConnected || previous === backRef.current) {
        areaRef.current?.focus({ preventScroll: true });
      }
      return;
    }
    if (hideList && listRef.current?.contains(previous)) {
      opener.current = previous;
      areaRef.current?.focus({ preventScroll: true });
    } else if (hideArea && areaRef.current?.contains(previous)) {
      const saved = opener.current;
      const destination = listRef.current?.contains(saved) ? saved : listRef.current;
      destination?.focus({ preventScroll: true });
    }
  }
  return <WorkspaceFocusBoundary className="workspace-layout" onHiddenFocus={handoff}>
    {phone && (
      <div ref={listRef} className="workspace-list" role="region" aria-label={t('Goal 목록')}
        tabIndex={-1} hidden={hideList} inert={hideList}>{list}</div>
    )}
    <div ref={areaRef} className="workspace-area" role="region" aria-label={t('진행')}
      tabIndex={-1} hidden={hideArea} inert={hideArea}>
      <div hidden={!phone} inert={!phone} className="workspace-back">
        <Button ref={backRef} onPress={onBack}>{t('뒤로')}</Button>
      </div>
      {children}
    </div>
  </WorkspaceFocusBoundary>;
}
