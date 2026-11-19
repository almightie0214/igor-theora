import { useEffect, useLayoutEffect, useState } from 'react';

export type WindowMessage = { data: unknown };
export type WindowHost = {
  postMessage: (message: string) => void;
  addEventListener: (type: 'message', listener: (event: WindowMessage) => void) => void;
  removeEventListener: (type: 'message', listener: (event: WindowMessage) => void) => void;
};
export type WindowMode = 'maximized' | 'restored';
export function installedWindowHost(): WindowHost | undefined {
  return (window as Window & { chrome?: { webview?: WindowHost } }).chrome?.webview;
}

/** A WebView's presence is not confirmation that its native titlebar changed. */
export function useWindowHost(host: WindowHost | undefined) {
  const [state, setState] = useState<{ host: WindowHost | undefined; mode?: WindowMode }>({ host });
  if (state.host !== host) setState({ host });
  useEffect(() => {
    if (!host) return;
    const receive = (event: WindowMessage) => {
      if (event.data === 'maximized' || event.data === 'restored') setState({ host, mode: event.data });
    };
    host.addEventListener('message', receive);
    host.postMessage('titlebar');
    return () => host.removeEventListener('message', receive);
  }, [host]);
  const confirmed = state.host === host && Boolean(state.mode);
  useLayoutEffect(() => {
    document.documentElement.classList.toggle('app-window', confirmed);
    return () => document.documentElement.classList.remove('app-window');
  }, [confirmed]);
  return state.host === host ? state.mode : undefined;
}
