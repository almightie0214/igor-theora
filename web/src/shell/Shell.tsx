import { useCallback, useContext, useLayoutEffect, useState } from 'react';
import type { ReactNode } from 'react';
import { IconButton } from '@astryxdesign/core/IconButton';
import { Layout } from '@astryxdesign/core/Layout';
import { RouterProvider } from 'react-aria-components';
import { useAddress, useNavigate } from '../app/navigation';
import { t } from '../app/language';
import { ConsoleDataContext } from '../data';
import { Icon } from '../parts/controls';
import { AreaError, ErrorToasts, useOptionalToasts } from '../parts/surfaces';
import { MobileNavigation, SideNavigation, navigationFocusTarget } from './Navigation';
import { LayoutFocus } from './LayoutFocus';
import { readPreference, useMedia, useViewport, writePreference } from './environment';
import { installedWindowHost, useWindowHost } from './window-host';
import type { WindowHost, WindowMode } from './window-host';
import { WindowControls } from './WindowControls';
import { ClippedTooltip } from './ClippedTooltip';
import { UsagePanelProvider } from '../screens/usage/UsagePanel';
import astryxSlideStyles from './astryx-slide-rules.css?url&no-inline';
import pressableStyles from './pressable.css?url&no-inline';
import './shell.css';

export function Shell({ children, header, windowHost = installedWindowHost() }: {
  children: ReactNode; header?: ReactNode; windowHost?: WindowHost;
}) {
  const address = useAddress();
  const navigate = useNavigate();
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
  const changeCollapsed = useCallback((next: boolean) => {
    setCompact(next);
    writePreference('shell:sidebar', String(next));
  }, []);
  const phoneToggle = phone ? (
    <IconButton
      icon={<Icon name="panel" />}
      label={t('탐색 열기')}
      variant="ghost"
      size="sm"
      className="shell-mobile-nav-toggle"
      aria-expanded={drawerOpen}
      data-layout-focus="mobile-nav-toggle"
      onClick={() => setDrawerOpen(open => !open)}
    />
  ) : null;
  return (
    <UsagePanelProvider>
      <LayoutFocus mode={`${phone}:${compact}:${Boolean(windowMode)}`} resolve={navigationFocusTarget}>
        <RouterProvider navigate={navigate}>
          {/* usePress and Astryx Layer recognize their stylesheet IDs and do not inject inline copies under CSP. */}
          <link id="react-aria-pressable-style" rel="stylesheet" href={pressableStyles || undefined} />
          <link id="astryx-layer-slide-rules" rel="stylesheet" href={astryxSlideStyles || undefined} />
          <div className="console-shell" data-compact={compact} data-app-window={Boolean(windowMode)}>
            <Layout
              className="shell-layout"
              height="fill"
              padding={0}
              start={!phone && <SideNavigation address={address} compact={compact} onCollapsedChange={changeCollapsed} />}
            >
              <div className="shell-workspace">
                <ShellHeader header={header} phoneToggle={phoneToggle} host={windowHost} mode={windowMode} />
                <ShellErrors path={address.url.pathname + address.url.search} />
                <div className="shell-stage">{children}</div>
              </div>
            </Layout>
            {phone && <MobileNavigation address={address} isOpen={drawerOpen} onOpenChange={setDrawerOpen} />}
            <ClippedTooltip />
          </div>
        </RouterProvider>
      </LayoutFocus>
    </UsagePanelProvider>
  );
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

function ShellErrors({ path }: { path: string }) {
  const store = useContext(ConsoleDataContext);
  const toasts = useOptionalToasts();
  useLayoutEffect(() => {
    store?.api.errors.setAddress(path);
  }, [store, path]);
  if (!store) return null;
  return (
    <>
      <AreaError errors={store.api.errors} />
      {toasts && <ErrorToasts errors={store.api.errors} />}
    </>
  );
}
