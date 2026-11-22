import { useId, useRef, useState } from 'react';
import type { CSSProperties, ReactNode, RefObject } from 'react';
import { ReloadActivity } from '../header/ReloadBoundary';
import { Button, IconButton } from '../parts/controls';
import { t } from '../app/language';
import { usePanelFocus } from './panel-focus';
import { LayoutFocus, layoutTarget } from './LayoutFocus';
import { panelRange, usePanelSizing, usePanelWidth } from './panel-sizing';
import './panels.css';

export type PanelDetail = {
  id: string; title: string; context?: ReactNode; actions?: ReactNode; children: ReactNode;
};
export function PanelLayout({ children, detail, onClose, memoryKey, returnFocus }: {
  children: ReactNode; detail?: PanelDetail; onClose: () => void; memoryKey: string;
  returnFocus?: () => HTMLElement | null;
}) {
  const stage = useRef<HTMLDivElement>(null);
  const { list, heading, onFocusCapture, returnTarget } = usePanelFocus(detail?.id, returnFocus);
  const width = usePanelWidth(stage);
  const [expanded, setExpanded] = useState(false);
  const overlay = width < 900 || expanded;
  const { share, handle } = usePanelSizing(`shell:panel:${memoryKey}:${detail?.id ?? ''}`, width);
  const titleId = useId();
  const close = () => { setExpanded(false); onClose(); };
  return <LayoutFocus mode={`${Boolean(detail)}:${overlay}:${width >= 900}`}
    resolve={(saved, root) => layoutTarget(root, saved.key) ?? layoutTarget(root, 'panel-title') ?? returnTarget()}>
    <div className="shell-panels" ref={stage} data-overlay={Boolean(detail) && overlay}
    style={{ '--panel-share': `${share}%` } as CSSProperties}>
    <div className="shell-panel-list" ref={list} tabIndex={-1} inert={Boolean(detail) && overlay}
      onFocusCapture={onFocusCapture}>{children}</div>
    <section className="shell-panel-detail" hidden={!detail} aria-labelledby={titleId}>
      {detail && !overlay && <div className="shell-panel-resizer" role="separator" tabIndex={0} data-layout-focus="panel-size"
        aria-label={t('상세 패널')} aria-orientation="vertical" aria-valuenow={share}
        aria-valuemin={panelRange(width).min} aria-valuemax={panelRange(width).max}
        aria-valuetext={`${Math.round(share)}%`} {...handle} />}
      <PanelHead detail={detail} overlay={overlay} canExpand={width >= 900} expanded={expanded}
        onExpand={() => setExpanded(!expanded)} onClose={close} titleId={titleId} heading={heading} />
      {detail?.context && <div className="shell-panel-context">{detail.context}</div>}
      <RetainedDetail key={memoryKey} detail={detail} />
    </section>
  </div></LayoutFocus>;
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
function RetainedDetail({ detail }: { detail?: PanelDetail }) {
  const [panels, setPanels] = useState<PanelDetail[]>([]);
  if (detail && panels.find(panel => panel.id === detail.id) !== detail) {
    setPanels([...panels.filter(panel => panel.id !== detail.id), detail]);
  }
  return panels.map(panel => <ReloadActivity key={panel.id} mode={panel.id === detail?.id ? 'visible' : 'hidden'}>
    <div className="shell-panel-body">{panel.children}</div>
  </ReloadActivity>);
}
