export type Device = { device: string };
export type Subscription = Pick<PushSubscription, 'endpoint' | 'toJSON' | 'unsubscribe'>;
export type Manager = {
  getSubscription: () => Promise<Subscription | null>;
  subscribe: (options: PushSubscriptionOptionsInit) => Promise<Subscription>;
};
export type PushBrowser = {
  unavailable: () => 'install' | 'unsupported' | undefined;
  permission: () => NotificationPermission;
  requestPermission: () => Promise<NotificationPermission>;
  manager: () => Promise<Manager>;
  record: (value?: Device | null) => Promise<Device | null>;
};

function unavailable() {
  const ios = /iPad|iPhone|iPod/.test(navigator.userAgent)
    || navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1;
  const standalone = (navigator as Navigator & { standalone?: boolean }).standalone
    || window.matchMedia('(display-mode: standalone)').matches;
  if (ios && !standalone) return 'install';
  if (!('serviceWorker' in navigator) || !('PushManager' in window)
    || !('Notification' in window) || !('indexedDB' in window)) return 'unsupported';
}

async function record(value?: Device | null): Promise<Device | null> {
  const db = await new Promise<IDBDatabase>((resolve, reject) => {
    const request = indexedDB.open('theora-push', 1);
    request.onupgradeneeded = () => request.result.createObjectStore('state');
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => reject(request.error);
  });
  try {
    return await new Promise<Device | null>((resolve, reject) => {
      const tx = db.transaction('state', value === undefined ? 'readonly' : 'readwrite');
      const store = tx.objectStore('state');
      const request = value === undefined ? store.get('device')
        : value ? store.put(value, 'device') : store.delete('device');
      tx.oncomplete = () => resolve(value === undefined ? (request.result as Device | undefined) ?? null : value);
      tx.onerror = () => reject(tx.error);
      tx.onabort = () => reject(tx.error ?? new Error('storage aborted'));
    });
  } finally { db.close(); }
}

export const browserPush: PushBrowser = {
  unavailable,
  permission: () => Notification.permission,
  requestPermission: () => Notification.requestPermission(),
  manager: async () => {
    await navigator.serviceWorker.register('/push-worker.js', { scope: '/' });
    return (await navigator.serviceWorker.ready).pushManager;
  },
  record,
};

export function applicationKey(text: string) {
  const bytes = atob(text.replace(/-/g, '+').replace(/_/g, '/') + '='.repeat((4 - text.length % 4) % 4));
  return Uint8Array.from(bytes, c => c.charCodeAt(0));
}
