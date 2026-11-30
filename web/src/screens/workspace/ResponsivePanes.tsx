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
  progress: ReactNode; chat: ReactNode; attention?: boolean;
  initialPane?: Pane; pane?: Pane; onPaneChange?: (pane: Pane) => void;
};

/** The same two panel nodes survive every width and tab change. */
export function ResponsivePanes({ progress, chat, attention, initialPane = 'progress', pane, onPaneChange }: ResponsivePanesProps) {
  const wide = useMedia('(width >= 1100px)');
  const [localPane, setLocalPane] = useState<Pane>(initialPane);
  const selected = pane ?? localPane;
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
    if (wide && tabListRef.current?.contains(previous)) {
      const target = previous.dataset.workspaceTab === 'chat' ? chatRef : progressRef;
      target.current?.focus({ preventScroll: true });
    } else if (!wide) {
      const target = selected === 'chat' ? chatRef : progressRef;
      target.current?.focus({ preventScroll: true });
    }
  }
  const wideStyle = wide ? ({ '--workspace-chat-width': `${chatWidth}px` } as CSSProperties) : undefined;
  return <WorkspaceFocusBoundary className="workspace-panes-boundary" onHiddenFocus={handoff}>
    <Tabs ref={panesRef} selectedKey={selected} onSelectionChange={key => select(key as Pane)}
      className="workspace-panes control-tabs" data-wide={wide || undefined} style={wideStyle}>
      <div ref={tabListRef} hidden={wide} inert={wide} className="workspace-pane-tabs">
        <TabList aria-label={t('Goal 작업 공간')} className="control-tab-list">
          <Tab id="progress" className="control-tab" data-workspace-tab="progress">{t('진행')}</Tab>
          <Tab id="chat" className="control-tab" data-workspace-tab="chat" aria-label={attention ? t('대화 · 답이 필요함') : t('대화')}>
            {t('대화')}{attention && <span className="workspace-attention-dot" aria-hidden="true" />}</Tab>
        </TabList>
      </div>
      <TabPanel id="progress" ref={progressRef} shouldForceMount className="workspace-pane control-tab-panel"
        render={(props, { isInert }) => <div {...props} hidden={!wide && isInert} inert={!wide && isInert}
          onFocusCapture={() => { if (wide && selected !== 'progress') select('progress'); }}
          role={wide ? 'region' : 'tabpanel'} aria-label={t('진행')} aria-labelledby={wide ? undefined : props['aria-labelledby']}
          tabIndex={wide ? -1 : props.tabIndex ?? -1} />}>{progress}</TabPanel>
      <div
        className="workspace-pane-resizer"
        role="separator"
        tabIndex={wide ? 0 : -1}
        hidden={!wide}
        inert={!wide}
        aria-label={t('대화 칸 폭 조절')}
        aria-orientation="vertical"
        aria-valuenow={chatWidth}
        aria-valuemin={minWidth}
        aria-valuemax={maxWidth}
        aria-valuetext={`${chatWidth}px`}
        {...resizeHandle}
      />
      <TabPanel id="chat" ref={chatRef} shouldForceMount className="workspace-pane control-tab-panel"
        render={(props, { isInert }) => <div {...props} hidden={!wide && isInert} inert={!wide && isInert}
          onFocusCapture={() => { if (wide && selected !== 'chat') select('chat'); }}
          role={wide ? 'region' : 'tabpanel'} aria-label={t('대화')} aria-labelledby={wide ? undefined : props['aria-labelledby']}
          tabIndex={wide ? -1 : props.tabIndex ?? -1} />}>{chat}</TabPanel>
    </Tabs>
  </WorkspaceFocusBoundary>;
}
