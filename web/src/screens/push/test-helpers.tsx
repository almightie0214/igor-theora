import { render } from '@testing-library/react';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../data';
import { ReloadBoundary } from '../../header/ReloadBoundary';
import { PushServices } from './PushServices';
import { PushSettings } from './settings';
import type { Device, PushBrowser, Subscription } from './browser';
import type { ReactNode } from 'react';

export function fixture() {
  const state = {
    missing: undefined as ReturnType<PushBrowser['unavailable']>, permission: 'default' as NotificationPermission,
    grant: 'granted' as NotificationPermission, permissions: 0, subscribed: false, unsubscribeOK: true,
    storageFail: false, storageReadFail: false, managerFail: false, subscribeFail: false, serverActive: false, supported: true,
    saved: null as Device | null, registered: 0, subscriptions: 0, unsubscriptions: 0,
    failedPath: '', held: null as Promise<Response> | null, options: null as PushSubscriptionOptionsInit | null,
  };
  const calls: { path: string; body?: unknown }[] = [];
  const subscription: Subscription = {
    endpoint: 'https://push.invalid/test', toJSON: () => ({ keys: { p256dh: 'public', auth: 'auth' } }),
    unsubscribe: async () => { state.unsubscriptions++; if (state.unsubscribeOK) state.subscribed = false; return state.unsubscribeOK; },
  };
  const browser: PushBrowser = {
    unavailable: () => state.missing, permission: () => state.permission,
    requestPermission: async () => { state.permissions++; state.permission = state.grant; return state.grant; },
    manager: async () => {
      state.registered++;
      if (state.managerFail) throw new Error('worker failed');
      return {
        getSubscription: async () => state.subscribed ? subscription : null,
        subscribe: async options => {
          state.subscriptions++; state.options = options;
          if (state.subscribeFail) throw new Error('push failed');
          state.subscribed = true; return subscription;
        },
      };
    },
    record: async value => {
      if (value === undefined) { if (state.storageReadFail) throw new Error('read failed'); return state.saved; }
      if (state.storageFail) throw new Error('write failed');
      state.saved = value; return value;
    },
  };
  const api = new ApiClient(async (path, init) => {
    calls.push({ path, body: init.body ? JSON.parse(String(init.body)) as unknown : undefined });
    if (state.held && init.method === 'POST') return state.held;
    if (state.failedPath && path.startsWith(state.failedPath)) return Response.json({ error: 'offline' }, { status: 500 });
    if (path.startsWith('/api/push')) return Response.json({ supported: state.supported, active: state.serverActive, public_key: '-_8' });
    return Response.json(path.endsWith('/subscribe') ? { device: 'B' } : {});
  });
  const store = new ConsoleStore(api), messages = new EventTarget();
  store.base({ sources: [{ project: 'A', current: true, snapshot: { tasks: [] }, after: 0 }] });
  function tree(children: ReactNode = <PushSettings />) {
    return <ConsoleDataProvider store={store}><ReloadBoundary><PushServices browser={browser} messages={messages}>
      {children}
    </PushServices></ReloadBoundary></ConsoleDataProvider>;
  }
  return { state, calls, browser, api, store, messages, tree, mount: () => render(tree()) };
}
