// A push carries no words: the console writes them in the chosen language. Without an answer only the name shows.
self.addEventListener('push', event => {
  event.waitUntil((async () => {
    const notices = await fetch('/api/push/notices', { cache: 'no-store' })
      .then(response => response.ok ? response.json() : []).catch(() => []);
    if (!notices.length) await self.registration.showNotification('Theora', { data: {} });
    for (const { title, body, tag, conversation, task } of notices) {
      await self.registration.showNotification(title, { body, tag, data: { conversation, task } });
    }
  })());
});

self.addEventListener('notificationclick', event => {
  event.notification.close();
  const task = event.notification.data?.task;
  const conversation = event.notification.data?.conversation;
  const prefix = conversation ? '/c/' + encodeURIComponent(conversation) : '';
  const url = new URL(task ? prefix + '/task/' + encodeURIComponent(task) : prefix || '/inbox', self.location.origin);
  event.waitUntil((async () => {
    const windows = await self.clients.matchAll({ type: 'window', includeUncontrolled: true });
    const consoleWindow = windows.find(client => {
      const current = new URL(client.url);
      return current.origin === url.origin;
    });
    if (consoleWindow) {
      const focused = await consoleWindow.focus().catch(() => null);
      if (focused && (focused.url === url.href || await focused.navigate(url.href).catch(() => null))) return;
    }
    await self.clients.openWindow(url.href);
  })());
});
