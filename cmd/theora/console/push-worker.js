function chatURL(url) {
  if (typeof url !== 'string') return null;
  const match = /^\/design\/([1-9]\d*)\?source=([0-9a-f]{64})$/.exec(url);
  return match && match[0] === url ? match : null;
}

function showNotice(event) {
  let payload;
  try { payload = event.data?.json(); } catch (_) {}
  const chat = chatURL(payload?.url);
  if (chat && payload.tag === `theora:chat:${chat[2]}:${chat[1]}` &&
      typeof payload.title === 'string' && typeof payload.body === 'string') {
    return self.registration.showNotification(payload.title, {
      body: payload.body, tag: payload.tag, renotify: true, data: {url: payload.url}
    });
  }
  return self.registration.showNotification('Theora', {
    body: "Theora에 새 알림이 있습니다",
    data: {url: '/design'},
    tag: 'theora:general'
  });
}

let pushQueue = Promise.resolve();
self.addEventListener('push', event => {
  const job = pushQueue.then(() => showNotice(event));
  pushQueue = job.catch(() => {});
  event.waitUntil(job);
});

self.addEventListener('notificationclick', event => {
  event.notification.close();
  const target = event.notification.data?.url;
  const url = chatURL(target) ? target : '/design';
  event.waitUntil((async () => {
    const windows = (await self.clients.matchAll({type: 'window', includeUncontrolled: true})).filter(client => {
      try { return new URL(client.url).origin === self.location.origin; } catch (_) { return false; }
    });
    const window = windows.find(client => client.focused) || windows.find(client => client.visibilityState === 'visible') || windows[0];
    let focused;
    if (window) {
      try { focused = await window.focus(); } catch (_) {}
    }
    if (focused) {
      focused.postMessage({type: 'theora-open', url});
      return;
    }
    return self.clients.openWindow(url);
  })());
});
