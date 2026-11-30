import { useCallback, useContext, useEffect, useLayoutEffect, useRef, useState } from 'react';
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
import { focusReady, focusVisible, visibleHeading } from './ScreenRegion';
import { readPreference, useMedia, useViewport, writePreference } from './environment';
import { installedWindowHost, useWindowHost } from './window-host';
import type { WindowHost, WindowMode } from './window-host';
import { WindowControls } from './WindowControls';
import { ClippedTooltip } from './ClippedTooltip';
import { SideMenuEngineProvider } from './SideMenu';
import { ShellCommandPalette, useGlobalFindShortcut } from './ShellCommandPalette';
import { useHeaderProjects } from '../header/HeaderServices';
import { HeaderNoticeSlot } from '../header/HeaderTools';
import { useOptionalReload } from '../header/ReloadBoundary';
import { UsagePanelProvider } from '../screens/usage/UsagePanel';
import astryxSlideStyles from './astryx-slide-rules.css?url&no-inline';
import pressableStyles from './pressable.css?url&no-inline';
import './shell.css';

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
  const [drawerNavTick, setDrawerNavTick] = useState(0);
  const closedTargetRef = useRef<'goal-import' | 'side-menu' | 'command-palette'>('goal-import');
  const closeMobileDrawerBeforeModal = useCallback(() => {
    const drawer = mobileNavRef.current;
    if (drawer?.open || drawerOpen) {
      // Close the native modal drawer synchronously before opening the portalled
      // React Aria dialog so top-layer inertness clears immediately and FocusScope
      // records the live phone toggle instead of a button inside the closed drawer.
      if (drawer?.open) drawer.close();
      setDrawerOpen(false);
      phoneToggleRef.current?.focus({ preventScroll: true });
    }
  }, [drawerOpen, mobileNavRef, phoneToggleRef, setDrawerOpen]);
  const closeMobileDrawerForNavigation = useCallback(() => {
    const drawer = mobileNavRef.current;
    if (drawer?.open || drawerOpen) {
      // Close synchronously so top-layer inertness clears before the new screen mounts
      // and MobileNav's delayed close timer never steals focus back to the drawer toggle.
      if (drawer?.open) drawer.close();
      setDrawerOpen(false);
      const active = document.activeElement;
      if (active instanceof HTMLElement && active !== document.body) active.blur();
      setDrawerNavTick(tick => tick + 1);
    }
  }, [drawerOpen, mobileNavRef, setDrawerOpen]);
  useEffect(() => {
    if (drawerNavTick === 0 || drawerOpen || goalImportOpen || findOpen) return;
    const active = document.activeElement;
    if (active instanceof HTMLElement && active !== document.body && focusReady(active)) return;
    const root = shellRef.current;
    if (!root) return;
    const stage = root.querySelector<HTMLElement>('.shell-stage');
    if (focusVisible(stage ? visibleHeading(stage) : null)) return;
    focusVisible(layoutTarget(root, 'mobile-nav-toggle') ?? layoutTarget(root, 'sidebar-toggle'));
  }, [drawerNavTick, drawerOpen, goalImportOpen, findOpen, shellRef]);
  const openGoalImport = useCallback(() => {
    closeMobileDrawerBeforeModal();
    setGoalImportOpen(true);
  }, [closeMobileDrawerBeforeModal]);
  const openFind = useCallback(() => {
    closeMobileDrawerBeforeModal();
    setFindOpen(true);
  }, [closeMobileDrawerBeforeModal]);
  const noteGoalImportClosed = useCallback(() => {
    closedTargetRef.current = 'goal-import';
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
    findOpen, setFindOpen, openFind, noteFindClosed,
    closeMobileDrawerBeforeModal, closeMobileDrawerForNavigation, noteSideMenuModalClosed,
  };
}

function PhoneNavToggle({ toggleRef, open, onToggle }: {
  toggleRef: RefObject<HTMLButtonElement | null>; open: boolean; onToggle: () => void;
}) {
  return (
    <IconButton
      ref={toggleRef}
      icon={<Icon name="panel" />}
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
                    onOpenGoalImport={modals.openGoalImport}
                    onOpenFind={modals.openFind}
                  />
                )}
              >
                <div className="shell-workspace">
                  <ShellHeader header={header} phoneToggle={phoneToggle} host={windowHost} mode={windowMode} />
                  <HeaderNoticeSlot />
                  <ShellErrors path={address.url.pathname + address.url.search} />
                  <div className="shell-stage">{children}</div>
                </div>
              </Layout>
              {phone && (
                <MobileNavigation
                  address={address}
                  isOpen={drawerOpen}
                  onOpenChange={setDrawerOpen}
                  onNavigate={modals.closeMobileDrawerForNavigation}
                  onOpenGoalImport={modals.openGoalImport}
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
      {header ?? (phoneToggle ? <a href="/" className="shell-brand" data-layout-focus="brand">Theora</a> : null)}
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
