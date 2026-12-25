// A push carries no words: the console tells what still waits for the person, one notice for each conversation. What this
// device showed before does not come again, so the time of the last one is kept.
self.addEventListener('push', event => {
  event.waitUntil((async () => {
    const notices = await fetch('/api/push/notices', { cache: 'no-store' })
      .then(response => response.ok ? response.json() : []).catch(() => []);
    // A browser asks for no notice while its own page has the person's eyes.
    const front = (await self.clients.matchAll({ type: 'window', includeUncontrolled: true })).some(client => client.focused);
    const cache = await caches.open('notices');
    const last = Number(await (await cache.match('/last'))?.text() ?? 0);
    const fresh = notices.filter(notice => Date.parse(notice.at) > last);
    // The browser wants to see something for every push, also when the person has looked meanwhile.
    if (!fresh.length) {
      const latest = notices.at(-1);
      if (!front) await self.registration.showNotification(latest?.title ?? 'Theora', { body: latest?.body, tag: latest?.id ?? 'theora', silent: true, data: latest?.path });
      return;
    }
    for (const { id, path, title, body, always } of fresh) if (always || !front) await self.registration.showNotification(title, { body, tag: id, renotify: true, data: path });
    await cache.put('/last', new Response(String(Date.parse(fresh.at(-1).at))));
  })());
});

self.addEventListener('notificationclick', event => {
  event.notification.close();
  const url = new URL(event.notification.data ?? '/now', self.location.origin);
  event.waitUntil((async () => {
    const windows = await self.clients.matchAll({ type: 'window', includeUncontrolled: true });
    const consoleWindow = windows.find(client => new URL(client.url).origin === url.origin);
    if (consoleWindow) {
      const focused = await consoleWindow.focus().catch(() => null);
      if (focused && (focused.url === url.href || await focused.navigate(url.href).catch(() => null))) return;
    }
    await self.clients.openWindow(url.href);
  })());
});
