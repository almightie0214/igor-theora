import { useState } from 'react';
import type { ReactNode } from 'react';
import { RouterProvider } from 'react-aria-components';
import { useAddress, useNavigate } from '../app/navigation';
import { t } from '../app/language';
import { IconButton } from '../parts/controls';
import { FoldedNavigation, Navigation } from './Navigation';
import { readPreference, useEditing, useMedia, useViewport, writePreference } from './environment';
import pressableStyles from './pressable.css?url&no-inline';
import './shell.css';

export function Shell({ children, header, attentionCount = 0 }: {
  children: ReactNode; header?: ReactNode; attentionCount?: number;
}) {
  const address = useAddress();
  const navigate = useNavigate();
  const phone = useMedia('(width < 760px)');
  const forcedCompact = useMedia('(width < 1024px)');
  const editing = useEditing();
  const [folded, setFolded] = useState(() => readPreference('shell:sidebar') === 'true');
  const compact = forcedCompact || folded;
  useViewport();
  const toggle = () => {
    setFolded(!folded);
    writePreference('shell:sidebar', String(!folded));
  };
  return <RouterProvider navigate={navigate}>
    {/* usePress recognizes its stylesheet ID and does not inject an inline copy. */}
    <link id="react-aria-pressable-style" rel="stylesheet" href={pressableStyles} />
    <div className="console-shell" data-compact={compact}>
    {!phone && <aside className="shell-sidebar">
      <a className="shell-brand" href="/" aria-label="Theora"><img src="/icon-32.png" alt="" width={28} height={28} />{!compact && 'Theora'}</a>
      <Navigation address={address} compact={compact} attentionCount={attentionCount} />
      {!forcedCompact && <div className="shell-sidebar-bottom"><IconButton icon="panel" onPress={toggle}
        aria-expanded={!compact} label={compact ? t('사이드바 펼치기') : t('사이드바 접기')} /></div>}
    </aside>}
    <div className="shell-workspace">
      <header className="shell-header">{header ?? <a href="/" className="shell-brand">Theora</a>}
        {phone && editing && <FoldedNavigation address={address} attentionCount={attentionCount} />}
      </header>
      <div className="shell-stage">{children}</div>
      {phone && !editing && <Navigation address={address} phone attentionCount={attentionCount} />}
    </div>
  </div></RouterProvider>;
}
