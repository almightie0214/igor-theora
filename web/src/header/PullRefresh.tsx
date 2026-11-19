import { useEffect, useEffectEvent, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { t } from '../app/language';
import { Icon } from '../parts/controls';
import { useReload } from './ReloadBoundary';
import { installPull } from './pull';

export function PullRefresh({ children }: { children: ReactNode }) {
  const root = useRef<HTMLDivElement>(null), reload = useReload();
  const [phase, setPhase] = useState<'pull' | 'ready' | 'busy' | null>(null);
  const leave = useEffectEvent((signal: AbortSignal) => reload.leave({ signal }));
  const busy = useEffectEvent(() => reload.busy);
  useEffect(() => root.current ? installPull(root.current, setPhase, leave, busy) : undefined, []);
  return <div className="header-pull-root" ref={root}>{children}
    {phase && <div role="status" className="header-pull-state"><Icon className={phase === 'busy' ? 'control-spin' : ''} name={phase === 'busy' ? 'spinner' : phase === 'ready' ? 'refresh' : 'down'} />
      {phase === 'busy' ? t('새로고침 중') : phase === 'ready' ? t('놓으면 새로고침') : t('당겨서 새로고침')}</div>}
  </div>;
}
