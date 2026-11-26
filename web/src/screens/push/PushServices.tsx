import { createContext, useContext, useEffect, useEffectEvent, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { readAddress } from '../../app/address';
import { t } from '../../app/language';
import { useNavigate } from '../../app/navigation';
import { useApi } from '../../data';
import { useReload } from '../../header/ReloadBoundary';
import { useToasts } from '../../parts/surfaces';
import { browserPush } from './browser';
import type { PushBrowser } from './browser';
import { PushController } from './PushController';

const Context = createContext<PushController | null>(null);
export function usePush() {
  const value = useContext(Context);
  if (!value) throw new Error('PushServices required');
  return value;
}
function destination(data: unknown) {
  if (!data || typeof data !== 'object') return;
  const message = data as { type?: unknown; url?: unknown };
  if (message.type !== 'theora-open' || typeof message.url !== 'string') return;
  const url = URL.parse(message.url, window.location.href);
  if (!url || url.origin !== window.location.origin) return;
  const address = readAddress(url);
  if (!address.legacyScreen && address.path !== '/' && address.path !== '/inbox') return;
  if (address.legacyScreen === 'settings' && !address.settingsTab) return;
  return url;
}
function sameChat(url: URL) {
  const current = new URL(window.location.href);
  return /^\/design\/[1-9]\d*$/.test(url.pathname) && url.pathname === current.pathname
    && url.searchParams.get('source') === current.searchParams.get('source');
}

export function PushServices({ children, browser = browserPush, messages = navigator.serviceWorker }: {
  children: ReactNode; browser?: PushBrowser; messages?: EventTarget;
}) {
  const api = useApi(), navigate = useNavigate(), reload = useReload(), toasts = useToasts();
  const [controller] = useState(() => new PushController(api, browser));
  const sequence = useRef(0);
  const receive = useEffectEvent(async (event: Event) => {
    const url = destination((event as MessageEvent<unknown>).data);
    if (!url || sameChat(url)) return;
    const order = ++sequence.current;
    try {
      // Activity retains drafts on in-app navigation; dirty only blocks document reloads.
      await reload.settle();
      if (order !== sequence.current || sameChat(url)) return;
      navigate(url.pathname + url.search + url.hash);
    } catch (error) {
      toasts.show({ title: error instanceof Error ? error.message : String(error), key: 'push-open', kind: 'error',
        description: <a href={url.pathname + url.search + url.hash}>{t('다시 시도')}</a> });
    }
  });
  useEffect(() => {
    const listener = (event: Event) => { void receive(event); };
    const cancel = () => { sequence.current++; };
    const navigation = ['theora:navigate', 'popstate', 'hashchange'];
    messages?.addEventListener('message', listener);
    navigation.forEach(name => window.addEventListener(name, cancel));
    return () => {
      cancel(); messages?.removeEventListener('message', listener);
      navigation.forEach(name => window.removeEventListener(name, cancel));
    };
  }, [messages]);
  const { register } = reload;
  useEffect(() => register({ settle: () => controller.settle(), dirty: () => false }), [controller, register]);
  return <Context value={controller}>{children}</Context>;
}
