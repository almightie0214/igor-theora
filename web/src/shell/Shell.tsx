import { useCallback, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import type { ReactNode, RefObject } from 'react';
import { IconButton } from '@astryxdesign/core/IconButton';
import { Layout } from '@astryxdesign/core/Layout';
import { RouterProvider } from 'react-aria-components';
import { useAddress, useNavigate } from '../app/navigation';
import { t } from '../app/language';
import { ConsoleDataContext } from '../data';
import { Icon } from '../parts/controls';
import { AreaError, Callout, ErrorToasts, useOptionalToasts } from '../parts/surfaces';
import { GoalImportDialog } from '../screens/workspace/GoalImport';
import { MobileNavigation, SideNavigation, navigationFocusTarget } from './Navigation';
import { LayoutFocus, layoutTarget } from './LayoutFocus';
import { DrawerFocusContext, focusReady, focusVisible, screenHeading } from './ScreenRegion';
import { readPreference, useMedia, useTextSizeAttribute, useViewport, writePreference } from './environment';
import { installedWindowHost, useWindowHost } from './window-host';
import type { WindowHost, WindowMode } from './window-host';
import { WindowControls } from './WindowControls';
import { ClippedTooltip } from './ClippedTooltip';
import { SideMenuEngineProvider } from './SideMenu';
import { ShellCommandPalette, useGlobalFindShortcut } from './ShellCommandPalette';
import { useHeaderProjects } from '../header/HeaderServices';
import { HeaderListBar } from '../header/HeaderListBar';
import { HeaderNoticeSlot } from '../header/HeaderTools';
import { useOptionalReload } from '../header/ReloadBoundary';
import { UsagePanelProvider } from '../screens/usage/UsagePanel';
import astryxSlideStyles from './astryx-slide-rules.css?url&no-inline';
import pressableStyles from './pressable.css?url&no-inline';
import './shell.css';

function headerBarSettling(root: HTMLElement): HTMLElement | null {
  const bar = root.querySelector<HTMLElement>('.shell-header .header-bar-custom');
  if (!bar) return null;
  const headings = [...bar.querySelectorAll<HTMLElement>('[role="heading"]')];
  const hasActiveHeading = headings.some(node => node.style.display !== 'none' && !node.closest('[hidden],[inert]'));
  return bar.hasAttribute('data-empty') === hasActiveHeading ? bar : null;
}

function useDrawerNavigationFocus(
  mobileNavRef: RefObject<HTMLDialogElement | null>,
  shellRef: RefObject<HTMLDivElement | null>,
  drawerOpen: boolean,
  setDrawerOpen: (open: boolean) => void,
  blocked: boolean,
) {
  const [drawerNavTick, setDrawerNavTick] = useState(0);
  const pendingRef = useRef(false);
  const openRef = useRef(drawerOpen);
  const blockedRef = useRef(blocked);
  useLayoutEffect(() => {
    openRef.current = drawerOpen;
    blockedRef.current = blocked;
  }, [drawerOpen, blocked]);
  const cancelRef = useRef<(() => void) | null>(null);
  const barObserverRef = useRef<MutationObserver | null>(null);
  const clearPending = useCallback(() => {
    pendingRef.current = false;
    barObserverRef.current?.disconnect();
    barObserverRef.current = null;
    cancelRef.current?.();
    cancelRef.current = null;
  }, []);
  const finishFocus = useCallback(() => {
    if (!pendingRef.current || openRef.current || blockedRef.current) return;
    const root = shellRef.current;
    if (!root) return;
    const isLoading = () => {
      const stage = root.querySelector<HTMLElement>('.shell-stage');
      return [...(stage?.querySelectorAll<HTMLElement>('[data-screen-loading]') ?? [])].some(focusReady);
    };
    if (isLoading()) return;
    const applyFocus = () => {
      clearPending();
      if (focusVisible(screenHeading(root))) return;
      focusVisible(layoutTarget(root, 'mobile-nav-toggle') ?? layoutTarget(root, 'sidebar-toggle'));
    };
    const settlingBar = headerBarSettling(root);
    if (settlingBar) {
      barObserverRef.current?.disconnect();
      const observer = new MutationObserver(() => {
        if (!pendingRef.current || openRef.current || blockedRef.current || isLoading() || headerBarSettling(root)) return;
        applyFocus();
      });
      observer.observe(settlingBar, { attributes: true, attributeFilter: ['data-empty'] });
      barObserverRef.current = observer;
      return;
    }
    applyFocus();
  }, [clearPending, shellRef]);
  const drawerFocus = useMemo(
    () => ({ isPending: () => pendingRef.current, notifyReady: finishFocus }),
    [finishFocus],
  );
  const closeMobileDrawerForNavigation = useCallback(() => {
    const drawer = mobileNavRef.current;
    if (drawer?.open || drawerOpen) {
      // Close synchronously so top-layer inertness clears before the new screen mounts
      // and MobileNav's delayed close timer never steals focus back to the drawer toggle.
      if (drawer?.open) drawer.close();
      setDrawerOpen(false);
      const active = document.activeElement;
      if (active instanceof HTMLElement && active !== document.body) active.blur();
      clearPending();
      pendingRef.current = true;
      const cancel = () => clearPending();
      document.addEventListener('pointerdown', cancel, true);
      document.addEventListener('keydown', cancel, true);
      cancelRef.current = () => {
        document.removeEventListener('pointerdown', cancel, true);
        document.removeEventListener('keydown', cancel, true);
      };
      setDrawerNavTick(tick => tick + 1);
    }
  }, [clearPending, drawerOpen, mobileNavRef, setDrawerOpen]);
  useEffect(() => {
    if (drawerNavTick === 0) return;
    finishFocus();
  }, [drawerNavTick, finishFocus]);
  useEffect(() => {
    if (drawerOpen || blocked) clearPending();
  }, [drawerOpen, blocked, clearPending]);
  useEffect(() => clearPending, [clearPending]);
  return { drawerFocus, clearPending, closeMobileDrawerForNavigation };
}

function useShellModalFocus(
  mobileNavRef: RefObject<HTMLDialogElement | null>,
  phoneToggleRef: RefObject<HTMLButtonElement | null>,
  shellRef: RefObject<HTMLDivElement | null>,
  drawerOpen: boolean,
  setDrawerOpen: (open: boolean) => void,
) {
  const [goalImportOpen, setGoalImportOpen] = useState(false);
  const [findOpen, setFindOpen] = useState(false);
  const [closedTick, setClosedTick] = useState(0);
  const closedTargetRef = useRef<'side-menu' | 'command-palette'>('command-palette');
  const { drawerFocus, clearPending, closeMobileDrawerForNavigation } = useDrawerNavigationFocus(
    mobileNavRef, shellRef, drawerOpen, setDrawerOpen, goalImportOpen || findOpen,
  );
  const closeMobileDrawerBeforeModal = useCallback(() => {
    clearPending();
    const drawer = mobileNavRef.current;
    if (drawer?.open || drawerOpen) {
      // Close the native modal drawer synchronously before opening the portalled
      // React Aria dialog so top-layer inertness clears immediately and FocusScope
      // records the live phone toggle instead of a button inside the closed drawer.
      if (drawer?.open) drawer.close();
      setDrawerOpen(false);
      phoneToggleRef.current?.focus({ preventScroll: true });
    }
  }, [clearPending, drawerOpen, mobileNavRef, phoneToggleRef, setDrawerOpen]);
  const openGoalImport = useCallback(() => {
    closeMobileDrawerBeforeModal();
    setGoalImportOpen(true);
  }, [closeMobileDrawerBeforeModal]);
  const openFind = useCallback(() => {
    closeMobileDrawerBeforeModal();
    setFindOpen(true);
  }, [closeMobileDrawerBeforeModal]);
  const noteGoalImportClosed = useCallback(() => {
    closedTargetRef.current = 'command-palette';
    setClosedTick(tick => tick + 1);
  }, []);
  const noteFindClosed = useCallback(() => {
    closedTargetRef.current = 'command-palette';
    setClosedTick(tick => tick + 1);
  }, []);
  const noteSideMenuModalClosed = useCallback(() => {
    closedTargetRef.current = 'side-menu';
    setClosedTick(tick => tick + 1);
  }, []);
  useEffect(() => {
    if (closedTick === 0 || goalImportOpen || findOpen) return;
    const active = document.activeElement;
    if (active instanceof HTMLElement && active !== document.body && focusReady(active)) return;
    const root = shellRef.current;
    if (!root) return;
    focusVisible(
      layoutTarget(root, closedTargetRef.current)
      ?? layoutTarget(root, 'mobile-nav-toggle')
      ?? layoutTarget(root, 'sidebar-toggle'),
    );
  }, [closedTick, goalImportOpen, findOpen, shellRef]);
  return {
    goalImportOpen, setGoalImportOpen, openGoalImport, noteGoalImportClosed,
    findOpen, setFindOpen, openFind, noteFindClosed, drawerFocus,
    closeMobileDrawerBeforeModal, closeMobileDrawerForNavigation, noteSideMenuModalClosed,
  };
}

function PhoneNavToggle({ toggleRef, open, onToggle }: {
  toggleRef: RefObject<HTMLButtonElement | null>; open: boolean; onToggle: () => void;
}) {
  return (
    <IconButton
      ref={toggleRef}
      icon={<Icon name="menu" />}
      label={t('탐색 열기')}
      variant="ghost"
      size="sm"
      className="shell-mobile-nav-toggle"
      aria-expanded={open}
      data-layout-focus="mobile-nav-toggle"
      onClick={onToggle}
    />
  );
}

export function Shell({ children, header, windowHost = installedWindowHost() }: {
  children: ReactNode; header?: ReactNode; windowHost?: WindowHost;
}) {
  const address = useAddress();
  const navigate = useNavigate();
  const hasStore = Boolean(useContext(ConsoleDataContext));
  const phone = useMedia('(width < 760px)');
  const [compact, setCompact] = useState(() => readPreference('shell:sidebar') === 'true');
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [previousPhone, setPreviousPhone] = useState(phone);
  if (previousPhone !== phone) {
    setPreviousPhone(phone);
    if (!phone && drawerOpen) setDrawerOpen(false);
  }
  const windowMode = useWindowHost(windowHost);
  useViewport();
  useTextSizeAttribute();
  const shellRef = useRef<HTMLDivElement>(null);
  const mobileNavRef = useRef<HTMLDialogElement>(null);
  const phoneToggleRef = useRef<HTMLButtonElement>(null);
  const modals = useShellModalFocus(mobileNavRef, phoneToggleRef, shellRef, drawerOpen, setDrawerOpen);
  useGlobalFindShortcut(modals.findOpen, modals.openFind);
  const changeCollapsed = useCallback((next: boolean) => {
    setCompact(next);
    writePreference('shell:sidebar', String(next));
  }, []);
  const toggleDrawer = useCallback(() => setDrawerOpen(open => !open), []);
  const phoneToggle = phone ? <PhoneNavToggle toggleRef={phoneToggleRef} open={drawerOpen} onToggle={toggleDrawer} /> : null;
  return (
    <UsagePanelProvider>
      <SideMenuEngineProvider onBeforeModal={modals.closeMobileDrawerBeforeModal} onModalClosed={modals.noteSideMenuModalClosed}>
        <LayoutFocus mode={`${phone}:${compact}:${Boolean(windowMode)}`} resolve={navigationFocusTarget}>
          <RouterProvider navigate={navigate}>
            {/* usePress and Astryx Layer recognize their stylesheet IDs and do not inject inline copies under CSP. */}
            <link id="react-aria-pressable-style" rel="stylesheet" href={pressableStyles || undefined} />
            <link id="astryx-layer-slide-rules" rel="stylesheet" href={astryxSlideStyles || undefined} />
            <div ref={shellRef} className="console-shell" data-compact={compact} data-app-window={Boolean(windowMode)}>
              <Layout
                className="shell-layout"
                height="fill"
                padding={0}
                start={!phone && (
                  <SideNavigation
                    address={address}
                    compact={compact}
                    onCollapsedChange={changeCollapsed}
                    onOpenFind={modals.openFind}
                  />
                )}
              >
                <div className="shell-workspace">
                  <ShellHeader header={header} phoneToggle={phoneToggle} host={windowHost} mode={windowMode} />
                  {header && address.list && <HeaderListBar />}
                  <HeaderNoticeSlot />
                  <ShellErrors path={address.url.pathname + address.url.search} />
                  <div className="shell-stage">
                    <DrawerFocusContext value={modals.drawerFocus}>{children}</DrawerFocusContext>
                  </div>
                </div>
              </Layout>
              {phone && (
                <MobileNavigation
                  address={address}
                  isOpen={drawerOpen}
                  onOpenChange={setDrawerOpen}
                  onNavigate={modals.closeMobileDrawerForNavigation}
                  onOpenFind={modals.openFind}
                  onBeforeModal={modals.closeMobileDrawerBeforeModal}
                  dialogRef={mobileNavRef}
                />
              )}
              {hasStore && (
                <GoalImportDialog
                  project={address.project}
                  isOpen={modals.goalImportOpen}
                  onOpenChange={modals.setGoalImportOpen}
                  onClosed={modals.noteGoalImportClosed}
                />
              )}
              <ShellCommandPalette
                address={address}
                isOpen={modals.findOpen}
                onOpenChange={modals.setFindOpen}
                onClosed={modals.noteFindClosed}
                onOpenGoalImport={hasStore ? modals.openGoalImport : undefined}
              />
              <ClippedTooltip />
              <ReloadDrawerGuard onBusy={modals.closeMobileDrawerBeforeModal} />
            </div>
          </RouterProvider>
        </LayoutFocus>
      </SideMenuEngineProvider>
    </UsagePanelProvider>
  );
}

function ReloadDrawerGuard({ onBusy }: { onBusy: () => void }) {
  const reload = useOptionalReload();
  useLayoutEffect(() => {
    if (reload?.busy) onBusy();
  }, [reload?.busy, onBusy]);
  return null;
}

function ShellHeader({ header, phoneToggle, host, mode }: {
  header?: ReactNode; phoneToggle: ReactNode; host?: WindowHost; mode?: WindowMode;
}) {
  return (
    <header className="shell-header">
      {phoneToggle}
      {header ?? (phoneToggle ? <a href="/" className="shell-header-brand" data-layout-focus="brand">Theora</a> : null)}
      {host && mode && <WindowControls host={host} mode={mode} />}
    </header>
  );
}

function RegistryAreaError() {
  const { error } = useHeaderProjects();
  return error ? <div className="surface-area-error"><Callout kind="error">{error}</Callout></div> : null;
}

function ShellErrors({ path }: { path: string }) {
  const store = useContext(ConsoleDataContext);
  const toasts = useOptionalToasts();
  useLayoutEffect(() => {
    store?.api.errors.setAddress(path);
  }, [store, path]);
  if (!store) return null;
  return (
    <>
      <RegistryAreaError />
      <AreaError errors={store.api.errors} />
      {toasts && <ErrorToasts errors={store.api.errors} />}
    </>
  );
}
