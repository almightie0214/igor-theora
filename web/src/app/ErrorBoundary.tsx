import { Component } from 'react';
import type { ReactNode } from 'react';
import { useOptionalReload } from '../header/ReloadBoundary';
import { t } from './language';
import { isCurrentTabClick } from './navigation';
import { ScreenLoadError } from './route';

export function ScreenError() {
  const reload = useOptionalReload();
  return (
    <main className="app-message">
      <h1 role="alert">{t('오류')}</h1>
      <a href={window.location.href} data-document-reload="" onClick={event => {
        if (!reload || !isCurrentTabClick(event)) return;
        event.preventDefault();
        void reload.leave();
      }}>{t('새로고침')}</a>
    </main>
  );
}

export class ErrorBoundary extends Component<{ resetKey: string; onError?: (error: unknown) => void; children: ReactNode }, { failed: boolean; key: string }> {
  state = { failed: false, key: this.props.resetKey };

  static getDerivedStateFromError() { return { failed: true }; }

  static getDerivedStateFromProps({ resetKey }: { resetKey: string }, state: { key: string }) {
    return state.key === resetKey ? null : { failed: false, key: resetKey };
  }

  componentDidCatch(error: unknown) {
    if (error instanceof ScreenLoadError) error.reset();
    this.props.onError?.(error);
  }

  render() { return this.state.failed ? <ScreenError /> : this.props.children; }
}
