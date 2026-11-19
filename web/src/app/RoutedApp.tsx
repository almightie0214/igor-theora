import { Suspense, useContext, useEffect, useMemo } from 'react';
import type { Address } from './address';
import { ErrorBoundary } from './ErrorBoundary';
import { t } from './language';
import { CurrentProjectContext, followInternalLink, useAddress } from './navigation';
import { createRouter } from './route';
import type { Route } from './route';
import { Shell } from '../shell/Shell';
import { ShellServices } from '../shell/ShellServices';
import { RegisteredScreens } from '../shell/ScreenRegion';
import { Header } from '../header/Header';
import { HeaderServices } from '../header/HeaderServices';
import { PullRefresh } from '../header/PullRefresh';
import { useWorkspaceSummary } from '../screens/workspace/summary';
import { GestureServices } from '../screens/gestures/GestureServices';
import { PushServices } from '../screens/push/PushServices';

function heading(address: Address) {
  if (address.path === '/' && !address.query.has('view')) return t('로컬 콘솔');
  switch (address.legacyScreen) {
    case 'tasks': return t('Task 보드');
    case 'done': return t('작업 이력');
    case 'decisions': return t('결정');
    case 'design': return t('대화');
    case 'compare': return t('비교');
    case 'usage': return t('사용량');
    case 'settings': return t('설정');
    case 'projects': return t('프로젝트');
    default: return t('대상을 찾을 수 없습니다.');
  }
}

function RouteOutlet({ address, routes }: { address: Address; routes: readonly Route[] }) {
  const match = useMemo(() => createRouter(routes), [routes]);
  const currentProject = useContext(CurrentProjectContext);
  useEffect(() => {
    const follow = (event: MouseEvent) => followInternalLink(event, match, currentProject);
    document.addEventListener('click', follow);
    return () => document.removeEventListener('click', follow);
  }, [match, currentProject]);
  return <RegisteredScreens route={match(address)} address={address}
    fallback={<main className="app-message"><h1>{heading(address)}</h1></main>} />;
}

export function RoutedApp({ routes }: { routes: readonly Route[] }) {
  return <ShellServices><HeaderServices><PushServices><GestureServices><RoutedShell routes={routes} /></GestureServices></PushServices></HeaderServices></ShellServices>;
}
function RoutedShell({ routes }: { routes: readonly Route[] }) {
  const address = useAddress(), summary = useWorkspaceSummary();
  return (
    <Shell header={<Header />} attentionCount={summary.attentionCount}><PullRefresh><ErrorBoundary resetKey={address.url.href}>
      <Suspense fallback={<main role="status" className="app-message">{t('불러오는 중')}</main>}>
        <RouteOutlet address={address} routes={routes} />
      </Suspense>
    </ErrorBoundary></PullRefresh></Shell>
  );
}
