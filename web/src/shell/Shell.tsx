import { useContext, useEffect, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { RouterProvider } from 'react-aria-components';
import { useAddress, useNavigate } from '../app/navigation';
import { t } from '../app/language';
import { ConsoleDataContext } from '../data';
import { IconButton } from '../parts/controls';
import { AreaError, ErrorToasts, useOptionalToasts } from '../parts/surfaces';
import { FoldedNavigation, Navigation, navigationFocusTarget } from './Navigation';
import { LayoutFocus } from './LayoutFocus';
import { readPreference, useEditing, useMedia, useViewport, writePreference } from './environment';
import { installedWindowHost, useWindowHost } from './window-host';
import type { WindowHost, WindowMode } from './window-host';
import { WindowControls } from './WindowControls';
import { ClippedTooltip } from './ClippedTooltip';
import { UsagePanelProvider, UsagePanelTrigger } from '../screens/usage/UsagePanel';
import pressableStyles from './pressable.css?url&no-inline';
import './shell.css';

export function Shell({ children, header, windowHost = installedWindowHost() }: {
  children: ReactNode; header?: ReactNode; windowHost?: WindowHost;
}) {
  const address = useAddress();
  const navigate = useNavigate();
  const phone = useMedia('(width < 760px)');
  const forcedCompact = useMedia('(width < 1024px)');
  const editing = useEditing();
  const [folded, setFolded] = useState(() => readPreference('shell:sidebar') === 'true');
  const compact = forcedCompact || folded;
  const windowMode = useWindowHost(windowHost);
  useViewport();
  const toggle = () => {
    setFolded(!folded);
    writePreference('shell:sidebar', String(!folded));
  };
  const sidebarToggle = !forcedCompact && <IconButton icon="panel" onPress={toggle} data-layout-focus="sidebar-toggle"
    aria-expanded={!compact} label={compact ? t('사이드바 펼치기') : t('사이드바 접기')} />;
  return <UsagePanelProvider><LayoutFocus mode={`${phone}:${forcedCompact}:${editing}:${Boolean(windowMode)}`} resolve={navigationFocusTarget}>
    <RouterProvider navigate={navigate}>
      {/* usePress recognizes its stylesheet ID and does not inject an inline copy. */}
      <link id="react-aria-pressable-style" rel="stylesheet" href={pressableStyles} />
      <div className="console-shell" data-compact={compact} data-app-window={Boolean(windowMode)}>
        {!phone && <aside className="shell-sidebar">
          <div className="shell-sidebar-head"><a className="shell-brand" href="/" aria-label="Theora" data-layout-focus="brand">
            <img src="/icon-32.png" alt="" width={28} height={28} />{!compact && 'Theora'}</a></div>
          <Navigation address={address} compact={compact} />
          <div className="shell-sidebar-bottom"><UsagePanelTrigger compact={compact} />{!windowMode && sidebarToggle}</div>
        </aside>}
        <div className="shell-workspace">
          <ShellHeader header={header} toggle={windowMode && sidebarToggle} host={windowHost} mode={windowMode}>
            {phone && editing && <FoldedNavigation address={address} />}
          </ShellHeader>
          <ShellErrors path={address.url.pathname + address.url.search} />
          <div className="shell-stage">{children}</div>
          {phone && !editing && <Navigation address={address} phone />}
        </div>
        <ClippedTooltip />
      </div>
    </RouterProvider>
  </LayoutFocus></UsagePanelProvider>;
}

function ShellHeader({ header, toggle, host, mode, children }: {
  header?: ReactNode; toggle: ReactNode; host?: WindowHost; mode?: WindowMode; children: ReactNode;
}) {
  return <header className="shell-header">
    {toggle}{header ?? <a href="/" className="shell-brand" data-layout-focus="brand">Theora</a>}
    {children}{host && mode && <WindowControls host={host} mode={mode} />}
  </header>;
}

function ShellErrors({ path }: { path: string }) {
  const store = useContext(ConsoleDataContext);
  const toasts = useOptionalToasts();
  const lastPath = useRef(path);
  useEffect(() => {
    if (lastPath.current === path) return;
    lastPath.current = path;
    store?.api.errors.setAddress(path);
  }, [store, path]);
  if (!store) return null;
  return <>
    <AreaError errors={store.api.errors} />
    {toasts && <ErrorToasts errors={store.api.errors} />}
  </>;
}
