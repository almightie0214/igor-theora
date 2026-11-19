import { t } from '../app/language';
import { IconButton } from '../parts/controls';
import type { WindowHost, WindowMode } from './window-host';
import './window.css';

export function WindowControls({ host, mode }: { host: WindowHost; mode: WindowMode }) {
  return <div className="shell-window-controls">
    <IconButton icon="minimize" label={t('최소화')} onPress={() => host.postMessage('minimize')}
      data-layout-focus="window-minimize" />
    <IconButton icon={mode === 'maximized' ? 'restore' : 'maximize'}
      label={mode === 'maximized' ? t('이전 크기로 복원') : t('최대화')}
      onPress={() => host.postMessage('maximize')} data-layout-focus="window-maximize" />
    <IconButton icon="close" label={t('닫기')} onPress={() => host.postMessage('close')}
      data-layout-focus="window-close" />
  </div>;
}
