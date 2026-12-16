async function latestNotice() {
  const query = new URLSearchParams({ unread: '1' });
  for (;;) {
    const response = await fetch('/api/inbox?' + query, { cache: 'no-store' });
    if (!response.ok) throw new Error(String(response.status));
    const rows = await response.json();
    const decision = rows.find(row => row.kind === 'landing' || row.kind === 'stop');
    if (decision) return decision;
    if (rows.length < 200) return null;
    query.set('before', String(rows.at(-1).id));
  }
}

self.addEventListener('push', event => {
  event.waitUntil((async () => {
    const [decision, conversations] = await Promise.all([
      latestNotice().catch(() => null),
      fetch('/api/conversations', { cache: 'no-store' })
        .then(response => response.ok ? response.json() : []).catch(() => []),
    ]);
    const waiting = conversations.filter(row => row.status === 'asking' && row.ask_id);
    for (const row of waiting) {
      await self.registration.showNotification(row.ask_kind === 'question' ? '답 기다림' : '허락 기다림', {
        body: (row.title || row.id) + ' · ' + row.ask_summary,
        tag: row.id + '/' + row.ask_id,
        data: { conversation: row.id },
      });
    }

    if (!decision) {
      if (waiting.length) return;
      await self.registration.showNotification('Theora 알림', {
        body: '콘솔을 열어 확인하세요',
        data: { task: null },
      });
      return;
    }
    await self.registration.showNotification(
      decision.task + (decision.kind === 'landing' ? ' 착륙' : ' 멈춤'),
      {
        body: decision.choice === 'canceled' ? '' :
          (decision.kind === 'stop' ? decision.choice + ' · ' + decision.reason : decision.choice).replace(/\s+/g, ' ').trim(),
        tag: decision.task,
        data: { task: decision.task, conversation: decision.origin_conversation },
      },
    );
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
