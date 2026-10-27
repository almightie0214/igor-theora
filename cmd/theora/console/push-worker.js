// Push is a wake-up signal; the journal is the source of notification content.
function openState() {
  return new Promise((resolve, reject) => {
    const request = indexedDB.open('theora-push', 1);
    request.onupgradeneeded = () => request.result.createObjectStore('state');
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => reject(request.error);
  });
}

async function readState() {
  const db = await openState();
  try {
    return await new Promise((resolve, reject) => {
      const tx = db.transaction('state', 'readonly');
      const request = tx.objectStore('state').get('device');
      let value;
      request.onsuccess = () => { value = request.result; };
      tx.oncomplete = () => resolve(value);
      tx.onerror = () => reject(tx.error);
      tx.onabort = () => reject(tx.error);
    });
  } finally {
    db.close();
  }
}

async function savePosition(state, through) {
  const db = await openState();
  try {
    await new Promise((resolve, reject) => {
      const tx = db.transaction('state', 'readwrite');
      const store = tx.objectStore('state');
      const request = store.get('device');
      request.onsuccess = () => {
        const current = request.result;
        // A settings action may have removed or replaced this device while fetching.
        if (current && current.device === state.device && current.after === state.after) {
          store.put({device: current.device, after: through}, 'device');
        }
      };
      tx.oncomplete = () => resolve();
      tx.onerror = () => reject(tx.error);
      tx.onabort = () => reject(tx.error);
    });
  } finally {
    db.close();
  }
}

function consolePath(value) {
  if (typeof value !== 'string' || !value.startsWith('/') || value.startsWith('//') || /[\\\x00-\x1f\x7f]/.test(value)) return '/design';
  const path = value.split(/[?#]/, 1)[0];
  const pages = /^\/(?:|design(?:\/[0-9]+)?|settings(?:\/(?:accounts|mcp|chat|roles|notify|execution|theme))?|tasks|done|projects|usage-view|compare(?:\/report\/[a-z0-9-]{1,24})?|task\/[A-Za-z0-9._-]+\/[A-Za-z0-9._-]+)$/;
  if (!pages.test(path) || path.split('/').some(part => part === '.' || part === '..')) return '/design';
  const url = new URL(value, self.location.origin);
  return url.origin === self.location.origin ? url.pathname + url.search + url.hash : '/design';
}

function genericNotice() {
  return self.registration.showNotification('Theora', {
    body: "Theora에 새 알림이 있습니다",
    data: {url: '/design'},
    tag: 'theora:general'
  });
}

async function showPush() {
  let state;
  let result;
  try {
    state = await readState();
    if (!state || typeof state.device !== 'string' || !state.device || !Number.isSafeInteger(state.after) || state.after < 0) throw new Error('no device');
    const query = new URLSearchParams({device: state.device, after: String(state.after)});
    const response = await fetch('/api/notices?' + query.toString(), {cache: 'no-store'});
    if (!response.ok) throw new Error('notice lookup failed');
    result = await response.json();
    if (!Array.isArray(result.notices) || !Number.isSafeInteger(result.through) || result.through < state.after) throw new Error('invalid notices');
  } catch (_) {
    await genericNotice();
    return;
  }
  if (!result.notices.length) {
    await genericNotice();
  } else {
    for (const notice of result.notices) {
      await self.registration.showNotification(notice.title || 'Theora', {
        body: notice.body || '',
        tag: JSON.stringify([self.location.origin, notice.project || '', notice.key]),
        data: {url: consolePath(notice.url)}
      });
    }
  }
  try {
    await savePosition(state, result.through);
  } catch (_) {
    if (result.notices.length) await genericNotice();
  }
}

let pushQueue = Promise.resolve();
self.addEventListener('push', event => {
  const job = pushQueue.then(showPush);
  pushQueue = job.catch(() => {});
  event.waitUntil(job);
});

self.addEventListener('notificationclick', event => {
  event.notification.close();
  const path = consolePath(event.notification.data && event.notification.data.url);
  event.waitUntil((async () => {
    const windows = await self.clients.matchAll({type: 'window', includeUncontrolled: true});
    const window = windows.find(client => {
      try { return new URL(client.url).origin === self.location.origin; } catch (_) { return false; }
    });
    if (window) {
      const moved = await window.navigate(path);
      if (moved) return moved.focus();
    }
    return self.clients.openWindow(path);
  })());
});
