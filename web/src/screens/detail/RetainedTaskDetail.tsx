import { Component, createRef, useContext, useState } from 'react';
import type { ReactNode, RefObject } from 'react';
import type { Address } from '../../app/address';
import { t } from '../../app/language';
import { CurrentProjectContext } from '../../app/navigation';
import type { PanelDetail } from '../../shell/PanelLayout';
import type { DetailPanelControls } from './DetailFacts';
import { detailTargetKey } from './detail-state';
import { resolveTaskRef } from './navigation';
import type { DetailTabRegistration, DetailTabSlots } from './tabs';
import { TaskDetail } from './TaskDetail';
import './detail.css';

export type RetainedEntry = { key: string; address: Address };
export type ScrollPosition = { node: HTMLElement; top: number; left: number };

export function nextEntries(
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

export function captureScrolls(root: HTMLElement | null): ScrollPosition[] {
  if (!root) return [];
  const nodes: HTMLElement[] = [root, ...root.querySelectorAll<HTMLElement>('*')];
  const pane = root.closest<HTMLElement>('.workspace-pane');
  if (pane && pane !== root && !root.contains(pane)) nodes.push(pane);
  return nodes
    .filter(node => node.scrollTop !== 0 || node.scrollLeft !== 0)
    .map(node => ({ node, top: node.scrollTop, left: node.scrollLeft }));
}

export function restoreScrolls(positions: readonly ScrollPosition[] | undefined) {
  if (!positions) return;
  for (const { node, top, left } of positions) {
    if (!node.isConnected) continue;
    node.scrollTop = top;
    node.scrollLeft = left;
  }
}

type LayerProps = {
  targetKey: string;
  active: boolean;
  layerRef?: RefObject<HTMLDivElement | null>;
  children: ReactNode;
};

type LayerSnapshot = { prevTargetKey: string; prevActive: boolean };

class RetainedLayerBoundary extends Component<LayerProps, Record<string, never>, LayerSnapshot | null> {
  private ownRef = createRef<HTMLDivElement>();
  private scrolls = new Map<string, ScrollPosition[]>();

  private setRef = (node: HTMLDivElement | null) => {
    this.ownRef.current = node;
    if (this.props.layerRef) this.props.layerRef.current = node;
  };

  private entryNode(key: string): HTMLElement | null {
    const layer = this.ownRef.current;
    if (!key || !layer) return null;
    for (const child of layer.children) {
      if (child instanceof HTMLElement && child.dataset.detailEntry === key) return child;
    }
    return null;
  }

  getSnapshotBeforeUpdate(prev: LayerProps): LayerSnapshot | null {
    if (prev.targetKey === this.props.targetKey && prev.active === this.props.active) return null;
    if (prev.active && prev.targetKey && (prev.targetKey !== this.props.targetKey || !this.props.active)) {
      this.scrolls.set(prev.targetKey, captureScrolls(this.entryNode(prev.targetKey)));
    }
    return { prevTargetKey: prev.targetKey, prevActive: prev.active };
  }

  componentDidUpdate(_prev: LayerProps, _state: Record<string, never>, snapshot: LayerSnapshot | null) {
    if (!snapshot) return;
    const { targetKey, active } = this.props;
    if (active && targetKey && (snapshot.prevTargetKey !== targetKey || !snapshot.prevActive)) {
      restoreScrolls(this.scrolls.get(targetKey));
    }
  }

  render() {
    const open = Boolean(this.props.targetKey);
    return <div ref={this.setRef} className="workspace-detail-layer" hidden={!open} inert={!open}>
      {this.props.children}
    </div>;
  }
}

export type RetainedTaskDetailProps = {
  address?: Address | null;
  active?: boolean;
  onClose?: () => void;
  onNavigate?: (href: string, options?: { replace?: boolean }) => void;
  copy?: (text: string) => Promise<void>;
  tabSlots?: DetailTabSlots;
  registrations?: readonly DetailTabRegistration[];
  now?: number;
  panel?: DetailPanelControls;
  layerRef?: RefObject<HTMLDivElement | null>;
};

/** Shared per-Task retained detail pool: preserves mounted drafts, tabs, disclosures,
 * and scroll positions across Task switches in both the Goal workspace and list panels. */
export function RetainedTaskDetail({
  address,
  active = true,
  onClose,
  onNavigate,
  copy,
  tabSlots,
  registrations,
  now,
  panel,
  layerRef,
}: RetainedTaskDetailProps) {
  const currentProject = useContext(CurrentProjectContext);
  const taskRef = address ? resolveTaskRef(address, currentProject) : null;
  const targetKey = taskRef ? detailTargetKey(taskRef) : '';
  const [entries, setEntries] = useState<readonly RetainedEntry[]>(() => nextEntries([], targetKey, address));
  const updated = nextEntries(entries, targetKey, address);
  if (updated !== entries) setEntries(updated);

  return <RetainedLayerBoundary targetKey={targetKey} active={active} layerRef={layerRef}>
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
          active={current && active}
          onClose={onClose}
          onNavigate={onNavigate}
          copy={copy}
          tabSlots={tabSlots}
          registrations={registrations}
          now={now}
          panel={panel}
        />
      </div>;
    })}
  </RetainedLayerBoundary>;
}

export function taskPanelDetail(
  address: Address,
  targetKey: string,
  options: { onClose?: () => void; returnFocus?: () => HTMLElement | null } = {},
): PanelDetail {
  return {
    id: 'task',
    focusKey: targetKey,
    title: t('Task 상세'),
    keepListFocus: true,
    returnFocus: options.returnFocus,
    render: controls => <RetainedTaskDetail
      address={address}
      active={controls.active}
      onClose={options.onClose ?? controls.onClose}
      panel={controls}
    />,
  };
}
