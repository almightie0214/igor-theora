import { Component } from 'react';
import type { ReactNode } from 'react';
import { t } from './language';

export function ScreenError() {
  return (
    <main className="app-message">
      <h1 role="alert">{t('오류')}</h1>
      <a href={window.location.href}>{t('새로고침')}</a>
    </main>
  );
}

export class ErrorBoundary extends Component<{ resetKey: string; children: ReactNode }, { failed: boolean; key: string }> {
  state = { failed: false, key: this.props.resetKey };

  static getDerivedStateFromError() { return { failed: true }; }

  static getDerivedStateFromProps({ resetKey }: { resetKey: string }, state: { key: string }) {
    return state.key === resetKey ? null : { failed: false, key: resetKey };
  }

  render() { return this.state.failed ? <ScreenError /> : this.props.children; }
}
