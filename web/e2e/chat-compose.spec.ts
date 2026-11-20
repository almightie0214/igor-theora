import { expect, test } from './test';

test('default composer persists unsent text and attachment in IndexedDB and restores a fixture rejection after one Ctrl+Enter send', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/design/1');
  const input = page.getByRole('textbox', { name: '메시지 (32 KiB)', exact: true });
  await expect(input).toBeEnabled(); await input.fill('작성부 브라우저 확인');
  await page.locator('.chat-compose-seat input[type=file]').setInputFiles({ name: 'note.txt', mimeType: 'text/plain', buffer: Buffer.from('fixture attachment') });
  await expect(page.getByRole('button', { name: 'note.txt 제거', exact: true })).toBeVisible();
  const png = await page.evaluate(() => {
    const canvas = document.createElement('canvas'); canvas.width = 2; canvas.height = 2;
    canvas.getContext('2d')!.fillRect(0, 0, 2, 2); return canvas.toDataURL('image/png').split(',')[1];
  });
  await page.locator('.chat-compose-seat input[type=file]').setInputFiles({ name: 'photo.png', mimeType: 'image/png', buffer: Buffer.from(png, 'base64') });
  const photo = page.getByRole('button', { name: '사진 보기 · photo.png', exact: true });
  await photo.click();
  const viewer = page.getByRole('dialog', { name: '사진 보기', exact: true });
  await expect(viewer.getByRole('img', { name: 'photo.png', exact: true })).toBeVisible();
  await viewer.getByRole('button', { name: '닫기', exact: true }).click(); await expect(photo).toBeFocused();
  await page.getByRole('button', { name: '파일 첨부', exact: true }).focus();
  // Complete storage transactions without repairing memory into storage before navigation.
  await page.evaluate(() => new Promise<void>((resolve, reject) => {
    const open = indexedDB.open('theora-react-compose', 1);
    open.onsuccess = () => { const db = open.result; const tx = db.transaction('drafts', 'readonly'); tx.objectStore('drafts').getAll(); tx.oncomplete = () => { db.close(); resolve(); }; tx.onerror = () => reject(tx.error); };
    open.onerror = () => reject(open.error);
  }));
  await page.reload(); await expect(input).toHaveValue('작성부 브라우저 확인');
  await expect(page.getByRole('button', { name: 'note.txt 제거', exact: true })).toBeVisible();
  await photo.click(); await expect(viewer.getByRole('img', { name: 'photo.png', exact: true })).toBeVisible();
  await viewer.getByRole('button', { name: '닫기', exact: true }).click(); await expect(photo).toBeFocused();
  const writes: unknown[] = [];
  page.on('request', request => { if (request.method() === 'POST' && new URL(request.url()).pathname === '/design/send') writes.push(request.postDataJSON()); });
  await page.evaluate(() => {
    const descriptor = Object.getOwnPropertyDescriptor(IDBObjectStore.prototype, 'put')!;
    (window as unknown as { restoreComposeStorage: () => void }).restoreComposeStorage = () => Object.defineProperty(IDBObjectStore.prototype, 'put', descriptor);
    Object.defineProperty(IDBObjectStore.prototype, 'put', { ...descriptor, value: function(this: IDBObjectStore, ...args: Parameters<IDBObjectStore['put']>) {
      const request = descriptor.value.apply(this, args); this.transaction.abort(); return request;
    } });
  });
  await input.press('Control+Enter');
  await expect(input).toHaveAttribute('aria-invalid', 'true'); await expect(input).toHaveValue('작성부 브라우저 확인');
  expect(writes).toHaveLength(0);
  await page.evaluate(() => (window as unknown as { restoreComposeStorage: () => void }).restoreComposeStorage());
  // A fresh document reads the unchanged durable record, not the failed writer's memory.
  await page.reload(); await expect(input).toHaveValue('작성부 브라우저 확인');
  await expect(page.getByRole('button', { name: 'note.txt 제거', exact: true })).toBeVisible();
  const response = page.waitForResponse(response => new URL(response.url()).pathname === '/design/send' && response.request().method() === 'POST');
  await input.press('Control+Enter');
  // The stock fixture has no reviewer model; definite rejection restores the original input.
  expect((await response).status()).toBe(400);
  await expect(input).toHaveValue('작성부 브라우저 확인'); await expect(input).toHaveAttribute('aria-invalid', 'true');
  expect(writes).toHaveLength(1);
  expect(writes[0]).toMatchObject({ chat: 1, text: '작성부 브라우저 확인', accepts_choices: true, request_id: expect.any(String), attachments: [{ name: 'note.txt', mime: 'text/plain', data: Buffer.from('fixture attachment').toString('base64') }, { name: 'photo.png', mime: 'image/png', data: png }] });
  await expect(page.getByRole('button', { name: 'note.txt 제거', exact: true })).toBeVisible();
});

test('PC and phone viewport changes retain one composer, draft and model surface', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 }); await page.goto('/design');
  const input = page.getByRole('textbox', { name: '메시지 (32 KiB)', exact: true });
  await expect(input).toBeEnabled(); await input.fill('화면 전환 초안');
  await page.setViewportSize({ width: 390, height: 844 }); await expect(input).toHaveValue('화면 전환 초안');
  await expect(page.getByRole('button', { name: /프로젝트 선택/ })).toBeVisible();
  await expect(page.getByRole('button', { name: '파일 첨부', exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: '보내기 (Ctrl+Enter)', exact: true })).toBeVisible();
});
