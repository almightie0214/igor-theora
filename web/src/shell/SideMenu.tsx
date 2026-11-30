import { useCallback, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import type { MouseEvent as ReactMouseEvent, ReactNode } from 'react';
import { Button } from '@astryxdesign/core/Button';
import { Divider } from '@astryxdesign/core/Divider';
import { Popover } from '@astryxdesign/core/Popover';
import { StatusDot } from '@astryxdesign/core/StatusDot';
import type { StatusDotVariant } from '@astryxdesign/core/StatusDot';
import { Text } from '@astryxdesign/core/Text';
import type { Address } from '../app/address';
import { langCode, languages, t } from '../app/language';
import { isCurrentTabClick, useNavigate } from '../app/navigation';
import type { EngineState } from '../data';
import { ConsoleDataContext, useHomeEngine } from '../data';
import { ActionsContext } from '../header/actions';
import { EngineControl, engineStatus } from '../header/engine';
import {
  EngineObservations,
  EngineStopConfirmDialog,
  SharedEngineHostContext,
  useEngineControlToasts,
  useEngineMenuView,
} from '../header/EngineMenu';
import type { SharedEngineHost } from '../header/EngineMenu';
import { selectLanguage } from '../header/LanguageMenu';
import { useOptionalReload } from '../header/ReloadBoundary';
import { Icon } from '../parts/controls';
import { EngineToasts, useOptionalToasts } from '../parts/surfaces';
import { ThemeMenuPanel } from '../screens/theme/ThemeList';
import { useThemes } from '../screens/theme/ThemeServices';
import { UsagePanelBody, useUsageSummary } from '../screens/usage/UsagePanel';

type MenuView = 'root' | 'theme' | 'language';
type EngineViewState = ReturnType<typeof useEngineMenuView>;

class ConfirmTrigger {
  private handler: (() => void) | null = null;
  bind(fn: (() => void) | null) { this.handler = fn; }
  open = () => { this.handler?.(); };
}

function engineDotVariant(engine?: EngineState, pending?: boolean): StatusDotVariant {
  if (pending) return 'warning';
  const status = engineStatus(engine);
  if (status === 'running') return 'success';
  if (status === 'warn') return 'warning';
  return engine?.error ? 'error' : 'neutral';
}

function SideMenuEngineToasts() {
  const engine = useHomeEngine();
  const toasts = useOptionalToasts();
  if (!engine || !toasts) return null;
  return <EngineToasts engine={engine} />;
}

function SideMenuEngineOwner({ control, confirmTrigger, onBeforeModal, onModalClosed }: {
  control: EngineControl;
  confirmTrigger: ConfirmTrigger;
  onBeforeModal?: () => void;
  onModalClosed?: () => void;
}) {
  const [confirm, setConfirm] = useState(false);
  useEffect(() => control.start(), [control]);
  useEngineControlToasts(control);
  useLayoutEffect(() => {
    confirmTrigger.bind(() => {
      onBeforeModal?.();
      setConfirm(true);
    });
    return () => confirmTrigger.bind(null);
  }, [confirmTrigger, onBeforeModal]);
  const handleOpenChange = (open: boolean) => {
    setConfirm(open);
    if (!open) onModalClosed?.();
  };
  const handleConfirm = () => {
    setConfirm(false);
    onModalClosed?.();
    void control.request('engine-stop');
  };
  return (
    <>
      <SideMenuEngineToasts />
      <EngineStopConfirmDialog isOpen={confirm} onOpenChange={handleOpenChange} onConfirm={handleConfirm} />
    </>
  );
}

/** Owns the persistent EngineControl, EngineToasts, and stop-confirm modal at Shell level
 * without re-rendering Shell children on engine updates. */
export function SideMenuEngineProvider({ children, onBeforeModal, onModalClosed }: {
  children: ReactNode;
  onBeforeModal?: () => void;
  onModalClosed?: () => void;
}) {
  const store = useContext(ConsoleDataContext);
  const actions = useContext(ActionsContext);
  const bundle = useMemo<{ host: SharedEngineHost; confirmTrigger: ConfirmTrigger } | null>(() => {
    if (!store || !actions) return null;
    const confirmTrigger = new ConfirmTrigger();
    return {
      confirmTrigger,
      host: {
        control: new EngineControl(store, actions),
        openStopConfirm: confirmTrigger.open,
      },
    };
  }, [store, actions]);
  return (
    <SharedEngineHostContext value={bundle?.host ?? null}>
      {children}
      {bundle && (
        <SideMenuEngineOwner
          control={bundle.host.control}
          confirmTrigger={bundle.confirmTrigger}
          onBeforeModal={onBeforeModal}
          onModalClosed={onModalClosed}
        />
      )}
    </SharedEngineHostContext>
  );
}

export function SideMenu({ address, compact, onNavigate, onBeforeModal }: {
  address: Address;
  compact: boolean;
  onNavigate?: () => void;
  onBeforeModal?: () => void;
}) {
  const host = useContext(SharedEngineHostContext);
  if (!host) return null;
  return <ConnectedSideMenu host={host} address={address} compact={compact} onNavigate={onNavigate} onBeforeModal={onBeforeModal} />;
}

function useSideMenuController({ engineView, onNavigate, onBeforeModal }: {
  engineView: EngineViewState;
  onNavigate?: () => void;
  onBeforeModal?: () => void;
}) {
  const navigate = useNavigate();
  const reload = useOptionalReload();
  const { selected: selectedTheme, preview: previewTheme } = useThemes();
  const [open, setOpen] = useState(false);
  const [view, setView] = useState<MenuView>('root');
  const triggerRef = useRef<HTMLButtonElement | null>(null);
  const backRef = useRef<HTMLButtonElement | null>(null);
  const themeBtnRef = useRef<HTMLButtonElement | null>(null);
  const langBtnRef = useRef<HTMLButtonElement | null>(null);
  const lastSubViewRef = useRef<'theme' | 'language' | null>(null);
  const themeCommittedRef = useRef(false);

  const restoreThemeIfNeeded = useCallback(() => {
    if (view === 'theme' && !themeCommittedRef.current) previewTheme();
    themeCommittedRef.current = false;
  }, [view, previewTheme]);

  const closeMenu = useCallback(() => {
    restoreThemeIfNeeded();
    setOpen(false);
    setView('root');
    lastSubViewRef.current = null;
  }, [restoreThemeIfNeeded]);

  const handleOpenChange = useCallback((next: boolean) => {
    if (!next) { closeMenu(); return; }
    setOpen(true);
  }, [closeMenu]);

  useLayoutEffect(() => {
    if (!open) return;
    if (view === 'theme' || view === 'language') {
      lastSubViewRef.current = view;
      backRef.current?.focus({ preventScroll: true });
      return;
    }
    const target = lastSubViewRef.current === 'theme' ? themeBtnRef.current
      : lastSubViewRef.current === 'language' ? langBtnRef.current : null;
    lastSubViewRef.current = null;
    target?.focus({ preventScroll: true });
  }, [open, view]);

  const follow = (to: string) => (event: ReactMouseEvent) => {
    if (!isCurrentTabClick(event)) return;
    event.preventDefault();
    closeMenu();
    navigate(to);
    onNavigate?.();
  };

  const handleEngineAction = () => {
    closeMenu();
    triggerRef.current?.focus({ preventScroll: true });
    engineView.runEngine();
  };

  const handleRestartAction = () => {
    closeMenu();
    engineView.runRestart();
  };

  const handleThemeDone = () => {
    themeCommittedRef.current = true;
    setOpen(false);
    setView('root');
    lastSubViewRef.current = null;
    onNavigate?.();
  };

  const handleLanguagePick = (code: string) => {
    closeMenu();
    if (!reload || code === langCode) return;
    if (onBeforeModal) onBeforeModal();
    else triggerRef.current?.focus({ preventScroll: true });
    selectLanguage(reload, code);
  };

  const openTheme = () => { themeCommittedRef.current = false; setView('theme'); };
  const openLanguage = () => setView('language');
  const leaveSubView = () => { restoreThemeIfNeeded(); setView('root'); };

  return {
    open, view, reload, selectedTheme, triggerRef, backRef, themeBtnRef, langBtnRef,
    handleOpenChange, leaveSubView, follow, handleEngineAction, handleRestartAction,
    handleThemeDone, handleLanguagePick, openTheme, openLanguage,
  };
}

function ConnectedSideMenu({ host, address, compact, onNavigate, onBeforeModal }: {
  host: SharedEngineHost;
  address: Address;
  compact: boolean;
  onNavigate?: () => void;
  onBeforeModal?: () => void;
}) {
  const summary = useUsageSummary();
  const engineView = useEngineMenuView(host.control, host.openStopConfirm);
  const ctrl = useSideMenuController({ engineView, onNavigate, onBeforeModal });
  const triggerLabel = summary ? `${engineView.label} · ${summary}` : engineView.label;
  const dotVariant = engineDotVariant(engineView.engine, Boolean(engineView.pending));
  const dotPulsing = !engineView.pending && engineStatus(engineView.engine) === 'running';

  return (
    <Popover
      isOpen={ctrl.open}
      onOpenChange={ctrl.handleOpenChange}
      placement={compact ? 'end' : 'above'}
      alignment={compact ? 'end' : 'start'}
      width={320}
      padding={2}
      label={t('메뉴')}
      className="shell-side-menu-popover"
      content={ctrl.open ? <SideMenuContent address={address} engineView={engineView} ctrl={ctrl} /> : null}
    >
      {triggerProps => (
        <Button
          {...triggerProps}
          ref={el => { ctrl.triggerRef.current = el; triggerProps.ref(el); }}
          className="shell-side-menu-trigger"
          data-compact={compact}
          data-layout-focus="side-menu"
          variant="ghost"
          size="sm"
          width={compact ? undefined : '100%'}
          isIconOnly={compact}
          label={triggerLabel}
          aria-label={triggerLabel}
          tooltip={compact ? triggerLabel : undefined}
          icon={<StatusDot variant={dotVariant} label={engineView.label} isPulsing={dotPulsing} />}
          onClick={() => {
            if (!ctrl.open) ctrl.triggerRef.current?.focus({ preventScroll: true });
            triggerProps.onClick();
          }}
        />
      )}
    </Popover>
  );
}

function SideMenuContent({ address, engineView, ctrl }: {
  address: Address;
  engineView: EngineViewState;
  ctrl: ReturnType<typeof useSideMenuController>;
}) {
  const currentLanguageName = languages.find(item => item.code === langCode)?.name ?? langCode;
  return (
    <div className="shell-side-menu-body">
      {ctrl.view === 'root' && (
        <>
          <EngineMenuSection engineView={engineView} onEngine={ctrl.handleEngineAction} onRestart={ctrl.handleRestartAction} />
          <Divider />
          <UsageMenuSection address={address} active={ctrl.open} onFollow={ctrl.follow} />
          <Divider />
          <NavigationMenuSection address={address} onFollow={ctrl.follow} />
          <Divider />
          <PreferencesMenuSection
            selectedThemeName={ctrl.selectedTheme.name}
            currentLanguageName={currentLanguageName}
            languageBusy={Boolean(ctrl.reload?.busy)}
            themeBtnRef={ctrl.themeBtnRef}
            langBtnRef={ctrl.langBtnRef}
            onOpenTheme={ctrl.openTheme}
            onOpenLanguage={ctrl.openLanguage}
          />
        </>
      )}
      {ctrl.view === 'theme' && (
        <SideMenuSubView title={t('테마')} backRef={ctrl.backRef} onBack={ctrl.leaveSubView}>
          <ThemeMenuPanel onDone={ctrl.handleThemeDone} />
        </SideMenuSubView>
      )}
      {ctrl.view === 'language' && (
        <SideMenuSubView title={t('언어')} backRef={ctrl.backRef} onBack={ctrl.leaveSubView}>
          <LanguageMenuList busy={Boolean(ctrl.reload?.busy)} onPick={ctrl.handleLanguagePick} />
        </SideMenuSubView>
      )}
    </div>
  );
}

function SideMenuSubView({ title, backRef, onBack, children }: {
  title: string;
  backRef: { current: HTMLButtonElement | null };
  onBack: () => void;
  children: ReactNode;
}) {
  return (
    <div className="shell-side-menu-subview">
      <div className="shell-side-menu-subhead">
        <Button ref={backRef} variant="ghost" size="sm" label={t('뒤로')} onClick={onBack} />
        <Text type="label">{title}</Text>
      </div>
      {children}
    </div>
  );
}

function LanguageMenuList({ busy, onPick }: { busy: boolean; onPick: (code: string) => void }) {
  return (
    <div className="shell-side-menu-lang-list" role="menu" aria-label={t('언어')}>
      {languages.map(language => {
        const selected = language.code === langCode;
        return (
          <button
            key={language.code}
            type="button"
            role="menuitemradio"
            aria-checked={selected}
            disabled={busy}
            className="surface-item shell-side-menu-lang-item"
            data-selected={selected || undefined}
            onClick={() => onPick(language.code)}
          >
            <span className="surface-check">{selected && <Icon name="check" />}</span>
            <span className="surface-label">{language.name}</span>
          </button>
        );
      })}
    </div>
  );
}

function EngineMenuSection({ engineView, onEngine, onRestart }: {
  engineView: EngineViewState;
  onEngine: () => void;
  onRestart: () => void;
}) {
  const { engine, pending, label, names, readable, stopped, engineBusy, restartBusy } = engineView;
  const engineActionLabel = pending ? label : stopped ? t('엔진 켜기') : t('엔진 끄기');
  const engineSummary = names ? `${label} · ${names}` : label;
  return (
    <section className="shell-side-menu-section" aria-label={t('엔진')}>
      <div className="shell-side-menu-heading">
        <span>{t('엔진')}</span>
        <span className="shell-side-menu-status">{engineSummary}</span>
      </div>
      {!readable && <p className="header-engine-unavailable">{t('상태 확인 불가')}</p>}
      {readable && (
        <>
          <Button
            variant="ghost"
            size="sm"
            width="100%"
            className="shell-side-menu-item"
            data-danger={!stopped}
            icon={<Icon name="power" />}
            label={engineActionLabel}
            isDisabled={engineBusy}
            onClick={onEngine}
          />
          {stopped && (
            <p className="shell-side-menu-note">
              {t('엔진을 켜면 Task 선택과 자동시작이 초기화되어 아무 Task도 실행하지 않습니다.')}
            </p>
          )}
        </>
      )}
      <Button
        variant="ghost"
        size="sm"
        width="100%"
        className="shell-side-menu-item"
        icon={<Icon name="refresh" />}
        label={t('UI 재시작')}
        isDisabled={restartBusy}
        onClick={onRestart}
      />
      <EngineObservations engine={engine} />
    </section>
  );
}

function UsageMenuSection({ address, active, onFollow }: {
  address: Address;
  active: boolean;
  onFollow: (to: string) => (event: ReactMouseEvent) => void;
}) {
  return (
    <section className="shell-side-menu-section" aria-label={t('사용현황')}>
      <div className="shell-side-menu-heading">
        <span>{t('사용현황')}</span>
      </div>
      <UsagePanelBody active={active} />
      <Button
        href="/usage"
        variant="ghost"
        size="sm"
        width="100%"
        className="shell-side-menu-item"
        icon={<Icon name="chart" />}
        label={t('사용량 자세히')}
        aria-current={address.path === '/usage' ? 'page' : undefined}
        onClick={onFollow('/usage')}
      />
    </section>
  );
}

function NavigationMenuSection({ address, onFollow }: {
  address: Address;
  onFollow: (to: string) => (event: ReactMouseEvent) => void;
}) {
  return (
    <div className="shell-side-menu-section">
      <Button
        href="/projects"
        variant="ghost"
        size="sm"
        width="100%"
        className="shell-side-menu-item"
        icon={<Icon name="folder" />}
        label={t('프로젝트')}
        aria-current={address.path === '/projects' ? 'page' : undefined}
        onClick={onFollow('/projects')}
      />
      <Button
        href="/compare"
        variant="ghost"
        size="sm"
        width="100%"
        className="shell-side-menu-item"
        icon={<Icon name="compare" />}
        label={t('비교')}
        aria-current={address.path === '/compare' ? 'page' : undefined}
        onClick={onFollow('/compare')}
      />
      <Button
        href="/settings"
        variant="ghost"
        size="sm"
        width="100%"
        className="shell-side-menu-item"
        icon={<Icon name="settings" />}
        label={t('설정')}
        aria-current={address.path?.startsWith('/settings') ? 'page' : undefined}
        onClick={onFollow('/settings')}
      />
    </div>
  );
}

function PreferencesMenuSection({
  selectedThemeName, currentLanguageName, languageBusy, themeBtnRef, langBtnRef, onOpenTheme, onOpenLanguage,
}: {
  selectedThemeName: string;
  currentLanguageName: string;
  languageBusy: boolean;
  themeBtnRef: { current: HTMLButtonElement | null };
  langBtnRef: { current: HTMLButtonElement | null };
  onOpenTheme: () => void;
  onOpenLanguage: () => void;
}) {
  return (
    <div className="shell-side-menu-section">
      <Button
        ref={themeBtnRef}
        variant="ghost"
        size="sm"
        width="100%"
        className="shell-side-menu-item"
        icon={<Icon name="moon" />}
        label={t('테마')}
        endContent={<span className="shell-side-menu-item-end"><Text type="supporting" size="sm">{selectedThemeName}</Text></span>}
        onClick={onOpenTheme}
      />
      <Button
        ref={langBtnRef}
        variant="ghost"
        size="sm"
        width="100%"
        className="shell-side-menu-item"
        icon={<Icon name="globe" />}
        label={t('언어')}
        isDisabled={languageBusy}
        endContent={<span className="shell-side-menu-item-end"><Text type="supporting" size="sm">{currentLanguageName}</Text></span>}
        onClick={onOpenLanguage}
      />
    </div>
  );
}
