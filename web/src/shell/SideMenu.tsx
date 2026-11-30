import { useCallback, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import type { MouseEvent as ReactMouseEvent, ReactNode } from 'react';
import { Dialog, DialogHeader } from '@astryxdesign/core/Dialog';
import { DropdownMenu } from '@astryxdesign/core/DropdownMenu';
import type { DropdownMenuButtonProps } from '@astryxdesign/core/DropdownMenu';
import { StatusDot } from '@astryxdesign/core/StatusDot';
import type { StatusDotVariant } from '@astryxdesign/core/StatusDot';
import type { Address } from '../app/address';
import { langCode, t } from '../app/language';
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
import { EngineToasts, useOptionalToasts } from '../parts/surfaces';
import { useThemes } from '../screens/theme/ThemeServices';
import type { Theme } from '../screens/theme/ThemeServices';
import { useUsageSummary } from '../screens/usage/UsagePanel';
import { SideMenuItems } from './SideMenuItems';

export type EngineViewState = ReturnType<typeof useEngineMenuView>;
export type SideMenuController = ReturnType<typeof useSideMenuController>;

class ModalTrigger {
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

function EngineDetailsBody() {
  return <EngineObservations engine={useHomeEngine()} />;
}

/** The diagnostic lines (revision, pid, work in progress, projects not taken) live in this small window, not in the menu. */
function EngineDetailsDialog({ isOpen, onOpenChange }: { isOpen: boolean; onOpenChange: (open: boolean) => void }) {
  return (
    <Dialog isOpen={isOpen} onOpenChange={onOpenChange} width={480} purpose="info">
      <DialogHeader title={t('엔진 자세히')} onOpenChange={onOpenChange} />
      {isOpen && <EngineDetailsBody />}
    </Dialog>
  );
}

function useModalState(trigger: ModalTrigger, onBeforeModal?: () => void, onModalClosed?: () => void) {
  const [open, setOpen] = useState(false);
  useLayoutEffect(() => {
    trigger.bind(() => {
      onBeforeModal?.();
      setOpen(true);
    });
    return () => trigger.bind(null);
  }, [trigger, onBeforeModal]);
  const change = (next: boolean) => {
    setOpen(next);
    if (!next) onModalClosed?.();
  };
  return [open, change] as const;
}

function SideMenuEngineOwner({ control, confirmTrigger, detailsTrigger, onBeforeModal, onModalClosed }: {
  control: EngineControl;
  confirmTrigger: ModalTrigger;
  detailsTrigger: ModalTrigger;
  onBeforeModal?: () => void;
  onModalClosed?: () => void;
}) {
  const [confirm, changeConfirm] = useModalState(confirmTrigger, onBeforeModal, onModalClosed);
  const [details, changeDetails] = useModalState(detailsTrigger, onBeforeModal, onModalClosed);
  useEffect(() => control.start(), [control]);
  useEngineControlToasts(control);
  const handleConfirm = () => {
    changeConfirm(false);
    void control.request('engine-stop');
  };
  return (
    <>
      <SideMenuEngineToasts />
      <EngineStopConfirmDialog isOpen={confirm} onOpenChange={changeConfirm} onConfirm={handleConfirm} />
      <EngineDetailsDialog isOpen={details} onOpenChange={changeDetails} />
    </>
  );
}

/** Owns the persistent EngineControl, EngineToasts, the stop-confirm modal and the engine details window at Shell
 * level without re-rendering Shell children on engine updates. Modals live here so a closed phone drawer never hides them. */
export function SideMenuEngineProvider({ children, onBeforeModal, onModalClosed }: {
  children: ReactNode;
  onBeforeModal?: () => void;
  onModalClosed?: () => void;
}) {
  const store = useContext(ConsoleDataContext);
  const actions = useContext(ActionsContext);
  const bundle = useMemo(() => {
    if (!store || !actions) return null;
    const confirmTrigger = new ModalTrigger(), detailsTrigger = new ModalTrigger();
    const host: SharedEngineHost = {
      control: new EngineControl(store, actions),
      openStopConfirm: confirmTrigger.open,
      openDetails: detailsTrigger.open,
    };
    return { host, confirmTrigger, detailsTrigger };
  }, [store, actions]);
  return (
    <SharedEngineHostContext value={bundle?.host ?? null}>
      {children}
      {bundle && (
        <SideMenuEngineOwner
          control={bundle.host.control}
          confirmTrigger={bundle.confirmTrigger}
          detailsTrigger={bundle.detailsTrigger}
          onBeforeModal={onBeforeModal}
          onModalClosed={onModalClosed}
        />
      )}
    </SharedEngineHostContext>
  );
}

export function SideMenu({ address, compact, onNavigate, onClose, onBeforeModal }: {
  address: Address;
  compact: boolean;
  onNavigate?: () => void;
  onClose?: () => void;
  onBeforeModal?: () => void;
}) {
  const host = useContext(SharedEngineHostContext);
  if (!host) return null;
  return <ConnectedSideMenu host={host} address={address} compact={compact} onNavigate={onNavigate} onClose={onClose} onBeforeModal={onBeforeModal} />;
}

/** The menu opens at its content height; only the visible shell height (less 8 above and below) bounds it. */
function visibleMenuHeight() {
  return Math.max(0, Math.floor((window.visualViewport?.height ?? window.innerHeight) - 16));
}

function useSideMenuController({ engineView, onNavigate, onClose, onBeforeModal, openDetails }: {
  engineView: EngineViewState;
  onNavigate?: () => void;
  onClose?: () => void;
  onBeforeModal?: () => void;
  openDetails: () => void;
}) {
  const navigate = useNavigate();
  const reload = useOptionalReload();
  const { preview } = useThemes();
  const [open, setOpen] = useState(false);
  const [maxHeight, setMaxHeight] = useState(visibleMenuHeight);
  const triggerRef = useRef<HTMLButtonElement | null>(null);
  const previewedRef = useRef(false);

  // A theme row previews on focus (hover focuses it); leaving without picking puts the chosen theme back.
  const restoreTheme = useCallback(() => {
    if (!previewedRef.current) return;
    previewedRef.current = false;
    preview();
  }, [preview]);
  const previewTheme = (theme: Theme) => {
    previewedRef.current = true;
    preview(theme);
  };

  const closeMenu = useCallback(() => {
    restoreTheme();
    setOpen(false);
  }, [restoreTheme]);

  const handleOpenChange = useCallback((next: boolean) => {
    if (!next) { closeMenu(); return; }
    setMaxHeight(visibleMenuHeight());
    setOpen(true);
  }, [closeMenu]);

  const follow = (to: string) => (event: ReactMouseEvent) => {
    if (!isCurrentTabClick(event)) return;
    event.preventDefault();
    closeMenu();
    onNavigate?.();
    navigate(to);
  };

  const handoffBeforeExternalSurface = () => {
    if (onBeforeModal) onBeforeModal();
    else triggerRef.current?.focus({ preventScroll: true });
  };

  const handleEngineAction = () => {
    closeMenu();
    triggerRef.current?.focus({ preventScroll: true });
    engineView.runEngine();
  };

  const handleRestartAction = () => {
    closeMenu();
    handoffBeforeExternalSurface();
    engineView.runRestart();
  };

  const handleDetails = () => {
    closeMenu();
    openDetails();
  };

  const handleThemePicked = () => {
    previewedRef.current = false;
    setOpen(false);
    (onClose ?? onNavigate)?.();
  };

  const handleLanguagePick = (code: string) => {
    closeMenu();
    if (!reload || code === langCode) return;
    handoffBeforeExternalSurface();
    selectLanguage(reload, code);
  };

  return {
    open, maxHeight, reload, triggerRef,
    handleOpenChange, follow, handleEngineAction, handleRestartAction, handleDetails,
    previewTheme, restoreTheme, handleThemePicked, handleLanguagePick,
  };
}

type SideMenuButton = DropdownMenuButtonProps & { 'data-layout-focus': string };

function ConnectedSideMenu({ host, address, compact, onNavigate, onClose, onBeforeModal }: {
  host: SharedEngineHost;
  address: Address;
  compact: boolean;
  onNavigate?: () => void;
  onClose?: () => void;
  onBeforeModal?: () => void;
}) {
  const summary = useUsageSummary();
  const engineView = useEngineMenuView(host.control, host.openStopConfirm);
  const ctrl = useSideMenuController({ engineView, onNavigate, onClose, onBeforeModal, openDetails: host.openDetails });
  const triggerLabel = summary ? `${engineView.label} · ${summary}` : engineView.label;
  const dotVariant = engineDotVariant(engineView.engine, Boolean(engineView.pending));
  const dotPulsing = !engineView.pending && engineStatus(engineView.engine) === 'running';
  const button: SideMenuButton = {
    ref: ctrl.triggerRef,
    'data-layout-focus': 'side-menu',
    variant: 'ghost',
    size: 'sm',
    width: compact ? undefined : '100%',
    isIconOnly: compact,
    label: triggerLabel,
    'aria-label': triggerLabel,
    tooltip: compact ? triggerLabel : undefined,
    icon: <StatusDot variant={dotVariant} label={engineView.label} isPulsing={dotPulsing} />,
  };

  return (
    <DropdownMenu
      button={button}
      isMenuOpen={ctrl.open}
      onOpenChange={ctrl.handleOpenChange}
      placement={compact ? 'end' : 'above'}
      alignment={compact ? 'end' : 'start'}
      menuWidth={272}
      menuMaxHeight={ctrl.maxHeight}
    >
      <SideMenuItems address={address} engineView={engineView} ctrl={ctrl} />
    </DropdownMenu>
  );
}
