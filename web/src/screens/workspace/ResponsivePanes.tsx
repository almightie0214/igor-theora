import { useRef, useState } from 'react';
import type { CSSProperties, ReactNode } from 'react';
import { Tabs, TabList, Tab, TabPanel } from 'react-aria-components';
import { t } from '../../app/language';
import { useMedia } from '../../shell/environment';
import { usePanelWidth } from '../../shell/panel-sizing';
import { WorkspaceFocusBoundary } from './WorkspaceLayout';
import type { Pane } from './navigation';
import { useChatPaneResize } from './paneWidth';
import { useWorkspaceChatWidth } from './summary';

export type ResponsivePanesProps = {
  /** Absent: the chat is the only pane (no tabs, no split). */
  progress?: ReactNode; chat: ReactNode; attention?: boolean;
  /** The progress slot holds a design chat's draft: the chat leads and the draft is the right side panel. */
  draftSide?: boolean;
  initialPane?: Pane; pane?: Pane; onPaneChange?: (pane: Pane) => void;
};

/** The same two panel nodes survive every width and tab change. */
export function ResponsivePanes({ progress, chat, attention, draftSide, initialPane = 'progress', pane, onPaneChange }: ResponsivePanesProps) {
  const wide = useMedia('(width >= 1100px)');
  const [localPane, setLocalPane] = useState<Pane>(initialPane);
  const solo = progress == null, flat = wide || solo, split = wide && !solo;
  const selected = solo ? 'chat' : pane ?? localPane;
  const panesRef = useRef<HTMLDivElement>(null);
  const containerWidth = usePanelWidth(panesRef);
  const { width: preferredWidth, setWidth: setPreferredWidth } = useWorkspaceChatWidth();
  const { width: chatWidth, min: minWidth, max: maxWidth, handle: resizeHandle } = useChatPaneResize(
    preferredWidth,
    setPreferredWidth,
    containerWidth,
  );
  const progressRef = useRef<HTMLDivElement>(null), chatRef = useRef<HTMLDivElement>(null);
  const tabListRef = useRef<HTMLDivElement>(null);
  function select(next: Pane) { setLocalPane(next); onPaneChange?.(next); }
  function handoff(previous: HTMLElement) {
    if (solo) chatRef.current?.focus({ preventScroll: true });
    else if (wide && tabListRef.current?.contains(previous)) {
      const target = previous.dataset.workspaceTab === 'chat' ? chatRef : progressRef;
      target.current?.focus({ preventScroll: true });
    } else if (!wide) {
      const target = selected === 'chat' ? chatRef : progressRef;
      target.current?.focus({ preventScroll: true });
    }
  }
  const wideStyle = split ? ({ '--workspace-chat-width': `${chatWidth}px` } as CSSProperties) : undefined;
  const label = draftSide ? { side: t('초안'), resize: t('초안 칸 폭 조절') } : { side: t('진행'), resize: t('대화 칸 폭 조절') };
  // The right column is always the sized one: the chat beside Goal progress, the draft beside a design chat.
  const ordered = <T,>(items: T[]) => (draftSide ? items.reverse() : items);
  const progressTab = <Tab key="progress" id="progress" className="control-tab" data-workspace-tab="progress">{label.side}</Tab>;
  const chatTab = <Tab key="chat" id="chat" className="control-tab" data-workspace-tab="chat" aria-label={attention ? t('대화 · 답이 필요함') : t('대화')}>
    {t('대화')}{attention && <span className="workspace-attention-dot" aria-hidden="true" />}</Tab>;
  const progressPanel = <TabPanel key="progress" id="progress" ref={progressRef} shouldForceMount className="workspace-pane control-tab-panel"
    render={(props, { isInert }) => <div {...props} hidden={solo || (!wide && isInert)} inert={solo || (!wide && isInert)}
      onFocusCapture={() => { if (wide && selected !== 'progress') select('progress'); }}
      role={wide ? 'region' : 'tabpanel'} aria-label={label.side} aria-labelledby={wide ? undefined : props['aria-labelledby']}
      tabIndex={wide ? -1 : props.tabIndex ?? -1} />}>{progress}</TabPanel>;
  const resizer = <div
    key="resizer"
    className="workspace-pane-resizer"
    role="separator"
    tabIndex={split ? 0 : -1}
    hidden={!split}
    inert={!split}
    aria-label={label.resize}
    aria-orientation="vertical"
    aria-valuenow={chatWidth}
    aria-valuemin={minWidth}
    aria-valuemax={maxWidth}
    aria-valuetext={`${chatWidth}px`}
    {...resizeHandle}
  />;
  const chatPanel = <TabPanel key="chat" id="chat" ref={chatRef} shouldForceMount className="workspace-pane control-tab-panel"
    render={(props, { isInert }) => <div {...props} hidden={!flat && isInert} inert={!flat && isInert}
      onFocusCapture={() => { if (split && selected !== 'chat') select('chat'); }}
      role={flat ? 'region' : 'tabpanel'} aria-label={t('대화')} aria-labelledby={flat ? undefined : props['aria-labelledby']}
      tabIndex={flat ? -1 : props.tabIndex ?? -1} />}>{chat}</TabPanel>;
  return <WorkspaceFocusBoundary className="workspace-panes-boundary" onHiddenFocus={handoff}>
    <Tabs ref={panesRef} selectedKey={selected} onSelectionChange={key => select(key as Pane)}
      className="workspace-panes control-tabs" data-wide={split || undefined} data-solo={solo || undefined} style={wideStyle}>
      <div ref={tabListRef} hidden={flat} inert={flat} className="workspace-pane-tabs">
        <TabList aria-label={t('Goal 작업 공간')} className="control-tab-list">
          {ordered([progressTab, chatTab])}
        </TabList>
      </div>
      {ordered([progressPanel, resizer, chatPanel])}
    </Tabs>
  </WorkspaceFocusBoundary>;
}
