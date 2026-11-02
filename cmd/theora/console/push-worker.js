// Push carries no body; the content is read from the console inbox.
function genericNotice() {
  return self.registration.showNotification('Theora', {
    body: "Theora에 새 알림이 있습니다",
    data: {url: '/design'},
    tag: 'theora:general'
  });
}

let pushQueue = Promise.resolve();
self.addEventListener('push', event => {
  const job = pushQueue.then(genericNotice);
  pushQueue = job.catch(() => {});
  event.waitUntil(job);
});

self.addEventListener('notificationclick', event => {
  event.notification.close();
  event.waitUntil((async () => {
    const windows = await self.clients.matchAll({type: 'window', includeUncontrolled: true});
    const window = windows.find(client => {
      try { return new URL(client.url).origin === self.location.origin; } catch (_) { return false; }
    });
    if (window) {
      const moved = await window.navigate('/design');
      if (moved) return moved.focus();
    }
    return self.clients.openWindow('/design');
  })());
});
