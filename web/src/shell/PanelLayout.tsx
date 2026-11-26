import { Component, useId, useRef, useState } from 'react';
import type { CSSProperties, ReactNode, RefObject } from 'react';
import { ReloadActivity } from '../header/ReloadBoundary';
import { Button, IconButton } from '../parts/controls';
import { t } from '../app/language';
import { usePanelFocus } from './panel-focus';
import { LayoutFocus } from './LayoutFocus';
import { panelRange, usePanelSizing, usePanelWidth } from './panel-sizing';
import './panels.css';

type ScrollPosition = { node: HTMLElement; top: number; left: number };

function captureListScrolls(root: HTMLElement | null): ScrollPosition[] {
  if (!root || !root.checkVisibility({ visibilityProperty: true })) return [];
  return [root, ...root.querySelectorAll<HTMLElement>('*')]
    .filter(node => node.checkVisibility({ visibilityProperty: true }) && (node.scrollTop !== 0 || node.scrollLeft !== 0))
    .map(node => ({ node, top: node.scrollTop, left: node.scrollLeft }));
}

function restoreListScrolls(positions: readonly ScrollPosition[]) {
  for (const { node, top, left } of positions) {
    if (!node.isConnected || !node.checkVisibility({ visibilityProperty: true })) continue;
    node.scrollTop = top;
    node.scrollLeft = left;
  }
}

type OverlayScrollProps = {
  listRef: RefObject<HTMLDivElement | null>;
  overlay: boolean;
  scope?: string;
  children: ReactNode;
};

/** Capture list scroll offsets right before an overlay covers the list and
 * restore them once the overlay lifts, without measuring CSS-hidden nodes. */
class PanelOverlayScroll extends Component<OverlayScrollProps, Record<string, never>, boolean | null> {
  private positions: ScrollPosition[] = [];

  getSnapshotBeforeUpdate(prev: OverlayScrollProps): boolean | null {
    if (prev.scope !== this.props.scope) this.positions = [];
    if (!prev.overlay && this.props.overlay) {
      this.positions = captureListScrolls(this.props.listRef.current);
    }
    return prev.overlay !== this.props.overlay ? prev.overlay : null;
  }

  componentDidUpdate(_prev: OverlayScrollProps, _state: Record<string, never>, prevOverlay: boolean | null) {
    if (prevOverlay && !this.props.overlay) {
      restoreListScrolls(this.positions);
      this.positions = [];
    }
  }

  render() {
    return this.props.children;
  }
}

export type PanelControls = {
  readonly overlay: boolean;
  readonly canExpand: boolean;
  readonly expanded: boolean;
  readonly active: boolean;
  readonly onExpand: () => void;
  readonly onClose: () => void;
};

export type PanelDetail = {
  id: string;
  focusKey?: string;
  title: string;
  context?: ReactNode;
  actions?: ReactNode;
  children?: ReactNode;
  render?: (controls: PanelControls) => ReactNode;
  keepListFocus?: boolean;
  returnFocus?: () => HTMLElement | null;
};

function usePanelExpanded(detailId: string | undefined) {
  const [expandedByPanel, setExpandedByPanel] = useState<Readonly<Record<string, boolean>>>({});
  const [previousId, setPreviousId] = useState(detailId);
  if (previousId !== detailId) {
    setPreviousId(detailId);
    if (previousId === 'task' && expandedByPanel.task) {
      setExpandedByPanel(current => ({ ...current, task: false }));
    }
  }
  const expanded = Boolean(detailId && expandedByPanel[detailId]);
  const toggleExpand = () => {
    if (!detailId) return;
    setExpandedByPanel(current => ({ ...current, [detailId]: !current[detailId] }));
  };
  const clearCurrent = () => {
    if (detailId && expandedByPanel[detailId]) {
      setExpandedByPanel(current => ({ ...current, [detailId]: false }));
    }
  };
  return { expanded, toggleExpand, clearCurrent };
}

function PanelResizer({ share, width, handle }: {
  share: number; width: number; handle: ReturnType<typeof usePanelSizing>['handle'];
}) {
  const range = panelRange(width);
  return <div className="shell-panel-resizer" role="separator" tabIndex={0} data-layout-focus="panel-size"
    aria-label={t('상세 패널')} aria-orientation="vertical" aria-valuenow={share}
    aria-valuemin={range.min} aria-valuemax={range.max}
    aria-valuetext={`${Math.round(share)}%`} {...handle} />;
}

function PanelDetailSurface({ detail, detailRef, controls, share, width, handle, titleId, heading, memoryKey }: {
  detail?: PanelDetail; detailRef: RefObject<HTMLDivElement | null>; controls: Omit<PanelControls, 'active'>;
  share: number; width: number; handle: ReturnType<typeof usePanelSizing>['handle'];
  titleId: string; heading: RefObject<HTMLHeadingElement | null>; memoryKey: string;
}) {
  const customHead = Boolean(detail?.render);
  const body = <>
    {detail && !controls.overlay && <PanelResizer share={share} width={width} handle={handle} />}
    <div hidden={customHead} inert={customHead || undefined}>
      <PanelHead detail={customHead ? undefined : detail} overlay={controls.overlay} canExpand={controls.canExpand}
        expanded={controls.expanded} onExpand={controls.onExpand} onClose={controls.onClose} titleId={titleId} heading={heading} />
      {!customHead && detail?.context && <div className="shell-panel-context">{detail.context}</div>}
    </div>
    <RetainedDetail key={memoryKey} detail={detail} controls={controls} />
  </>;
  return <div ref={detailRef} className="shell-panel-detail" hidden={!detail}
    role={customHead ? undefined : 'region'} aria-labelledby={customHead ? undefined : titleId}>{body}</div>;
}

export function PanelLayout({ children, detail, onClose, memoryKey, listScope, returnFocus, detailReturnFocus }: {
  children: ReactNode; detail?: PanelDetail; onClose: () => void; memoryKey: string; listScope?: string;
  returnFocus?: () => HTMLElement | null; detailReturnFocus?: () => HTMLElement | null;
}) {
  const stage = useRef<HTMLDivElement>(null);
  const width = usePanelWidth(stage);
  const { expanded, toggleExpand, clearCurrent } = usePanelExpanded(detail?.id);
  const canExpand = width >= 900;
  const overlay = !canExpand || expanded;
  const { list, detail: detailRef, heading, onFocusCapture, resolveLayout } = usePanelFocus({
    id: detail?.id, focusKey: detail?.focusKey, overlay, keepListFocus: detail?.keepListFocus,
    detailReturnFocus: detailReturnFocus ?? detail?.returnFocus, returnFocus,
  });
  const { share, handle } = usePanelSizing(`shell:panel:${memoryKey}:${detail?.id ?? ''}`, width);
  const titleId = useId();
  const close = () => { clearCurrent(); onClose(); };
  const controls: Omit<PanelControls, 'active'> = { overlay, canExpand, expanded, onExpand: toggleExpand, onClose: close };
  const openOverlay = Boolean(detail) && overlay;
  return <LayoutFocus mode={`${detail?.id ?? ''}:${overlay}:${canExpand}`} resolve={resolveLayout}>
    <PanelOverlayScroll listRef={list} overlay={openOverlay} scope={listScope}>
      <div className="shell-panels" ref={stage} data-overlay={openOverlay}
        style={{ '--panel-share': `${share}%` } as CSSProperties}>
        <div className="shell-panel-list" ref={list} tabIndex={-1} inert={openOverlay}
          aria-hidden={openOverlay || undefined} onFocusCapture={onFocusCapture}>{children}</div>
        <PanelDetailSurface detail={detail} detailRef={detailRef} controls={controls}
          share={share} width={width} handle={handle} titleId={titleId} heading={heading} memoryKey={memoryKey} />
      </div>
    </PanelOverlayScroll>
  </LayoutFocus>;
}
function PanelHead({ detail, overlay, canExpand, expanded, onExpand, onClose, titleId, heading }: {
  detail?: PanelDetail; overlay: boolean; canExpand: boolean; expanded: boolean;
  onExpand: () => void; onClose: () => void; titleId: string; heading: RefObject<HTMLHeadingElement | null>;
}) {
  return <div className="shell-panel-head">
    {overlay && <IconButton icon="reply" label={t('뒤로')} onPress={onClose} data-layout-focus="panel-dismiss" />}
    <h2 id={titleId} ref={heading} tabIndex={-1} data-layout-focus="panel-title"><PanelTitle key={detail?.id} title={detail?.title ?? ''} overlay={overlay} /></h2>
    <div className="shell-panel-actions">{detail?.actions}
      {canExpand && <IconButton icon={expanded ? 'collapse' : 'expand'}
        label={expanded ? t('축소') : t('확대')} onPress={onExpand} data-layout-focus="panel-expand" />}
      {!overlay && <IconButton icon="x" label={t('닫기')} onPress={onClose} data-layout-focus="panel-dismiss" />}
    </div>
  </div>;
}
function PanelTitle({ title, overlay }: { title: string; overlay: boolean }) {
  const [reading, setReading] = useState(false);
  return overlay ? <Button className="shell-panel-title" aria-expanded={reading} onPress={() => setReading(!reading)}>
    {title}</Button> : <span title={title}>{title}</span>;
}
function RetainedDetail({ detail, controls }: { detail?: PanelDetail; controls: Omit<PanelControls, 'active'> }) {
  const [panels, setPanels] = useState<PanelDetail[]>([]);
  if (detail && panels.find(panel => panel.id === detail.id) !== detail) {
    setPanels([...panels.filter(panel => panel.id !== detail.id), detail]);
  }
  return panels.map(panel => {
    const active = panel.id === detail?.id;
    return <ReloadActivity key={panel.id} mode={active ? 'visible' : 'hidden'}>
      <div className={panel.render ? 'shell-panel-body shell-panel-custom' : 'shell-panel-body'}>
        {panel.render ? panel.render({ ...controls, active }) : panel.children}
      </div>
    </ReloadActivity>;
  });
}
