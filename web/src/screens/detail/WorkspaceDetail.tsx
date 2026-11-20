import { Component, createRef, useContext, useEffect, useRef, useState } from 'react';
import type { ReactNode, RefObject } from 'react';
import { readAddress } from '../../app/address';
import type { Address } from '../../app/address';
import { CurrentProjectContext } from '../../app/navigation';
import { useDataSelector } from '../../data';
import { useMedia } from '../../shell/environment';
import { focusReady, focusVisible } from '../../shell/ScreenRegion';
import { detailTargetKey } from './detail-state';
import { resolveTaskRef } from './navigation';
import type { DetailTabRegistration, DetailTabSlots, DetailTaskRef } from './tabs';
import { TaskDetail } from './TaskDetail';
import './detail.css';

export type WorkspaceDetailLifecycle = {
  /** Fact 1: logical detail open determined solely by (source, goal, task) in the address. */
  detailOpen: boolean;
  /** Fact 2: whether this screen, Goal area, and progress pane are actually displayed. */
  surfaceVisible: boolean;
  /** Derived display state: detail is actually shown on screen (detailOpen && surfaceVisible). */
  detailDisplayed: boolean;
  /** Derived display state: progress is actually shown on screen (!detailOpen && surfaceVisible). */
  progressVisible: boolean;
  /** Fact 3: read/log/timer demand for the detail overlay (detailDisplayed && documentVisible). */
  detailDemand: boolean;
  /** Fact 3: read/log/timer demand for the covered progress pane (progressVisible && documentVisible). */
  progressDemand: boolean;
};

/**
 * Separates logical detail open (address), actual surface display (screen + Goal area + progress pane),
 * and full read/log/timer demand (including browser document visibility).
 */
export function workspaceDetailLifecycle(
  detailOpen: boolean,
  surfaceVisible: boolean,
  documentVisible: boolean,
): WorkspaceDetailLifecycle {
  const detailDisplayed = detailOpen && surfaceVisible;
  const progressVisible = !detailOpen && surfaceVisible;
  return {
    detailOpen,
    surfaceVisible,
    detailDisplayed,
    progressVisible,
    detailDemand: detailDisplayed && documentVisible,
    progressDemand: progressVisible && documentVisible,
  };
}

export type WorkspaceDetailProps = {
  /** Current workspace address; a valid Task (source, goal, task) logically opens the overlay. */
  address?: Address | null;
  /**
   * Actual display state of the enclosing screen + Goal area + progress pane.
   * Must exclude document visibility so background tab hide/return never triggers layout or focus changes.
   */
  visible?: boolean;
  /** Underlying progress content (or render prop receiving separated lifecycle & demand states). */
  children: ReactNode | ((lifecycle: WorkspaceDetailLifecycle) => ReactNode);
  /** Explicit close handler (e.g. navigate back to the Goal address). */
  onClose?: () => void;
  /** Optional navigation override forwarded to TaskDetail. */
  onNavigate?: (href: string, options?: { replace?: boolean }) => void;
  /** Optional clipboard writer forwarded to TaskDetail. */
  copy?: (text: string) => Promise<void>;
  /** Optional tab slot overrides/registrations forwarded to TaskDetail. */
  tabSlots?: DetailTabSlots;
  registrations?: readonly DetailTabRegistration[];
  /** Optional deterministic clock forwarded to TaskDetail. */
  now?: number;
  /** Optional fallback focus resolver inside the progress pane when the original opener is unavailable. */
  returnFocus?: (closed: DetailTaskRef, progressRoot: HTMLElement) => HTMLElement | null;
};

type RetainedEntry = { key: string; address: Address };
type ScrollPosition = { node: HTMLElement; top: number; left: number };

function nextEntries(
  entries: readonly RetainedEntry[],
  key: string,
  address: Address | null | undefined,
): readonly RetainedEntry[] {
  if (!key || !address) return entries;
  const index = entries.findIndex(entry => entry.key === key);
  if (index < 0) return [...entries, { key, address }];
  if (entries[index].address.url.href === address.url.href) return entries;
  return entries.map((entry, idx) => (idx === index ? { key, address } : entry));
}

function captureScrolls(root: HTMLElement | null): ScrollPosition[] {
  if (!root) return [];
  const nodes: HTMLElement[] = [root, ...root.querySelectorAll<HTMLElement>('*')];
  const pane = root.closest<HTMLElement>('.workspace-pane');
  if (pane && pane !== root && !root.contains(pane)) nodes.push(pane);
  return nodes
    .filter(node => node.scrollTop !== 0 || node.scrollLeft !== 0)
    .map(node => ({ node, top: node.scrollTop, left: node.scrollLeft }));
}

function restoreScrolls(positions: readonly ScrollPosition[] | undefined) {
  if (!positions) return;
  for (const { node, top, left } of positions) {
    if (!node.isConnected) continue;
    node.scrollTop = top;
    node.scrollLeft = left;
  }
}

function findSameTargetControl(
  progressRoot: HTMLElement,
  closedRef: DetailTaskRef,
  currentProject: string,
): HTMLElement | null {
  const wantKey = detailTargetKey(closedRef);
  for (const node of progressRoot.querySelectorAll<HTMLElement>('[data-detail-target]')) {
    if (node.dataset.detailTarget === wantKey && focusReady(node)) return node;
  }
  for (const link of progressRoot.querySelectorAll<HTMLAnchorElement>('a[href]')) {
    if (!focusReady(link)) continue;
    const rawHref = link.getAttribute('href') ?? '';
    const url = URL.parse(rawHref, window.location.href);
    if (!url || url.origin !== window.location.origin) continue;
    const ref = resolveTaskRef(readAddress(url, { currentProject }), currentProject);
    if (ref && detailTargetKey(ref) === wantKey) return link;
  }
  return null;
}

type BoundaryProps = {
  targetKey: string;
  taskRef: DetailTaskRef | null;
  visible: boolean;
  detailDisplayed: boolean;
  phone: boolean;
  currentProject: string;
  returnFocus?: (closed: DetailTaskRef, progressRoot: HTMLElement) => HTMLElement | null;
  progressRef: RefObject<HTMLDivElement | null>;
  layerRef: RefObject<HTMLDivElement | null>;
  children: ReactNode;
};

type BoundarySnapshot = {
  active: Element | null;
  prevTargetKey: string;
  prevTaskRef: DetailTaskRef | null;
  prevVisible: boolean;
};

const hostMarkers = new WeakMap<HTMLElement, Set<symbol>>();

function markMobileNavHost(host: HTMLElement, token: symbol) {
  let active = hostMarkers.get(host);
  if (!active) {
    active = new Set();
    hostMarkers.set(host, active);
  }
  active.add(token);
  host.dataset.workspaceDetailVisible = 'true';
}

function unmarkMobileNavHost(host: HTMLElement, token: symbol) {
  const active = hostMarkers.get(host);
  if (!active) return;
  active.delete(token);
  if (active.size === 0) {
    hostMarkers.delete(host);
    delete host.dataset.workspaceDetailVisible;
  }
}

/**
 * Owns opener capture, detail entry focus, close focus return, scroll preservation,
 * and reference-counted mobile nav visibility propagation strictly on actual display state.
 * Never treats document or pane visibility return as a new open/close.
 */
class DetailSurfaceBoundary extends Component<BoundaryProps, Record<string, never>, BoundarySnapshot | null> {
  private root = createRef<HTMLDivElement>();
  private token = Symbol('workspace-detail');
  private markedHosts = new Set<HTMLElement>();
  private guardedArea: HTMLElement | null = null;
  private rescuingNavFocus = false;
  private commitFocusTarget: HTMLElement | null = null;
  private opener: HTMLElement | null = null;
  private progressScrolls: ScrollPosition[] = [];
  private detailScrolls = new Map<string, ScrollPosition[]>();

  /**
   * Re-applies a logical open/close focus target once after commit if an enclosing
   * WorkspaceFocusBoundary (!wide) overwrote it with the parent .workspace-pane.
   */
  confirmCommitFocus() {
    const target = this.commitFocusTarget;
    this.commitFocusTarget = null;
    if (!target || !this.props.visible) return;
    const active = document.activeElement;
    const pane = this.root.current?.closest<HTMLElement>('.workspace-pane');
    if (active === target) return;
    if (active === pane || active === document.body || active === null) {
      focusVisible(target);
    }
  }

  private onHiddenNavFocus = (event: FocusEvent) => {
    if (this.rescuingNavFocus || !this.props.detailDisplayed || !this.props.phone) return;
    const target = event.target;
    if (!(target instanceof HTMLElement)) return;
    if (!target.closest('.workspace-back, .workspace-pane-tabs') || focusReady(target)) return;
    event.stopImmediatePropagation();
    this.rescuingNavFocus = true;
    try {
      focusVisible(this.entryNode(this.props.targetKey));
    } finally {
      this.rescuingNavFocus = false;
    }
  };

  private syncHiddenNavGuard() {
    const nextArea = this.props.detailDisplayed && this.props.phone
      ? this.root.current?.closest<HTMLElement>('.workspace-area') ?? null
      : null;
    if (this.guardedArea === nextArea) return;
    this.guardedArea?.removeEventListener('focusin', this.onHiddenNavFocus, true);
    this.guardedArea = nextArea;
    this.guardedArea?.addEventListener('focusin', this.onHiddenNavFocus, true);
  }

  private syncMobileNavHosts() {
    const next = new Set<HTMLElement>();
    if (this.props.detailDisplayed && this.root.current) {
      const area = this.root.current.closest<HTMLElement>('.workspace-area');
      const panes = this.root.current.closest<HTMLElement>('.workspace-panes');
      if (area) next.add(area);
      if (panes) next.add(panes);
    }
    for (const host of this.markedHosts) {
      if (!next.has(host)) {
        unmarkMobileNavHost(host, this.token);
        this.markedHosts.delete(host);
      }
    }
    for (const host of next) {
      if (!this.markedHosts.has(host)) {
        markMobileNavHost(host, this.token);
        this.markedHosts.add(host);
      }
    }
  }

  private entryNode(key: string): HTMLElement | null {
    if (!key) return null;
    const layer = this.props.layerRef.current;
    if (!layer) return null;
    for (const child of layer.children) {
      if (child instanceof HTMLElement && child.dataset.detailEntry === key) return child;
    }
    return null;
  }

  private shouldReturnFocus(previous: Element | null): boolean {
    const root = this.root.current;
    if (!root) return false;
    if (!(previous instanceof HTMLElement) || previous === document.body) return true;
    if (root.contains(previous)) return true;
    return !focusReady(previous);
  }

  private focusProgressReturn(savedOpener: HTMLElement | null, closedRef: DetailTaskRef | null): HTMLElement | null {
    const progress = this.props.progressRef.current;
    if (!progress) return null;
    if (savedOpener && progress.contains(savedOpener) && focusVisible(savedOpener)) return savedOpener;
    if (closedRef) {
      const custom = this.props.returnFocus?.(closedRef, progress);
      if (custom && progress.contains(custom) && focusVisible(custom)) return custom;
      const fallback = findSameTargetControl(progress, closedRef, this.props.currentProject);
      if (focusVisible(fallback)) return fallback;
    }
    return focusVisible(progress) ? progress : null;
  }

  private rescueHiddenMobileNav(previous: Element | null) {
    if (!this.props.detailDisplayed || !this.props.phone || !(previous instanceof HTMLElement)) return;
    const area = this.root.current?.closest('.workspace-area');
    if (!area?.contains(previous)) return;
    if (!previous.closest('.workspace-back, .workspace-pane-tabs') || focusReady(previous)) return;
    focusVisible(this.entryNode(this.props.targetKey));
  }

  componentDidMount() {
    this.syncMobileNavHosts();
    this.syncHiddenNavGuard();
    if (!this.props.targetKey || !this.props.visible) return;
    const active = document.activeElement;
    if (active === null || active === document.body || this.root.current?.contains(active)) {
      focusVisible(this.entryNode(this.props.targetKey));
    }
  }

  componentWillUnmount() {
    this.guardedArea?.removeEventListener('focusin', this.onHiddenNavFocus, true);
    this.guardedArea = null;
    for (const host of this.markedHosts) {
      unmarkMobileNavHost(host, this.token);
    }
    this.markedHosts.clear();
  }

  private captureLeavingScroll(prev: BoundaryProps) {
    if (!prev.visible) return;
    if (!prev.targetKey && (this.props.targetKey || !this.props.visible)) {
      this.progressScrolls = captureScrolls(this.props.progressRef.current);
      return;
    }
    if (prev.targetKey && (prev.targetKey !== this.props.targetKey || !this.props.visible)) {
      this.detailScrolls.set(prev.targetKey, captureScrolls(this.entryNode(prev.targetKey)));
    }
  }

  getSnapshotBeforeUpdate(prev: BoundaryProps): BoundarySnapshot | null {
    const changed = prev.targetKey !== this.props.targetKey
      || prev.visible !== this.props.visible
      || prev.detailDisplayed !== this.props.detailDisplayed
      || prev.phone !== this.props.phone;
    if (!changed) return null;

    const active = document.activeElement;
    if (!prev.targetKey && this.props.targetKey) {
      const progress = this.props.progressRef.current;
      this.opener = active instanceof HTMLElement && progress?.contains(active) ? active : null;
    }
    this.captureLeavingScroll(prev);
    return { active, prevTargetKey: prev.targetKey, prevTaskRef: prev.taskRef, prevVisible: prev.visible };
  }

  componentDidUpdate(_prev: BoundaryProps, _state: Record<string, never>, snapshot: BoundarySnapshot | null) {
    this.syncMobileNavHosts();
    this.syncHiddenNavGuard();
    if (!snapshot) return;
    const { prevTargetKey, prevTaskRef, prevVisible, active } = snapshot;
    const { targetKey, visible } = this.props;
    if (visible) {
      if (!targetKey && (prevTargetKey || !prevVisible)) restoreScrolls(this.progressScrolls);
      else if (targetKey && (prevTargetKey !== targetKey || !prevVisible)) restoreScrolls(this.detailScrolls.get(targetKey));
    }
    if (prevTargetKey !== targetKey) {
      if (targetKey) {
        const entry = visible ? this.entryNode(targetKey) : null;
        this.commitFocusTarget = focusVisible(entry) ? entry : null;
        return;
      }
      const savedOpener = this.opener;
      this.opener = null;
      this.commitFocusTarget = visible && this.shouldReturnFocus(active)
        ? this.focusProgressReturn(savedOpener, prevTaskRef)
        : null;
      return;
    }
    this.commitFocusTarget = null;
    this.rescueHiddenMobileNav(active);
  }

  render() {
    return <div
      ref={this.root}
      className="workspace-detail-surface"
      data-detail-visible={this.props.detailDisplayed ? 'true' : undefined}
    >{this.props.children}</div>;
  }
}

export function WorkspaceDetail({
  address,
  visible = true,
  children,
  onClose,
  onNavigate,
  copy,
  tabSlots,
  registrations,
  now,
  returnFocus,
}: WorkspaceDetailProps) {
  const currentProject = useContext(CurrentProjectContext);
  const documentVisible = useDataSelector(state => state.visible);
  const phone = useMedia('(width < 760px)');
  const taskRef = address ? resolveTaskRef(address, currentProject) : null;
  const targetKey = taskRef ? detailTargetKey(taskRef) : '';
  const lifecycle = workspaceDetailLifecycle(Boolean(taskRef), visible, documentVisible);
  const [entries, setEntries] = useState<readonly RetainedEntry[]>(() => nextEntries([], targetKey, address));
  const updated = nextEntries(entries, targetKey, address);
  if (updated !== entries) setEntries(updated);
  const boundaryRef = useRef<DetailSurfaceBoundary>(null);
  const progressRef = useRef<HTMLDivElement>(null);
  const layerRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    boundaryRef.current?.confirmCommitFocus();
  }, [targetKey]);

  return <DetailSurfaceBoundary
    ref={boundaryRef}
    targetKey={targetKey}
    taskRef={taskRef}
    visible={visible}
    detailDisplayed={lifecycle.detailDisplayed}
    phone={phone}
    currentProject={currentProject}
    returnFocus={returnFocus}
    progressRef={progressRef}
    layerRef={layerRef}
  >
    <div
      ref={progressRef}
      className="workspace-detail-progress"
      tabIndex={-1}
      hidden={lifecycle.detailOpen}
      inert={lifecycle.detailOpen}
    >
      {typeof children === 'function' ? children(lifecycle) : children}
    </div>
    <div
      ref={layerRef}
      className="workspace-detail-layer"
      hidden={!lifecycle.detailOpen}
      inert={!lifecycle.detailOpen}
    >
      {updated.map(entry => {
        const current = entry.key === targetKey;
        return <div
          key={entry.key}
          className="workspace-detail-entry"
          data-detail-entry={entry.key}
          tabIndex={-1}
          hidden={!current}
          inert={!current}
        >
          <TaskDetail
            address={entry.address}
            active={current && lifecycle.surfaceVisible}
            onClose={onClose}
            onNavigate={onNavigate}
            copy={copy}
            tabSlots={tabSlots}
            registrations={registrations}
            now={now}
          />
        </div>;
      })}
    </div>
  </DetailSurfaceBoundary>;
}
