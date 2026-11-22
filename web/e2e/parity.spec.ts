import type { Page } from '@playwright/test';
import { expect, test, settingsTest } from './test';
import { fixturePost, prepareChatModel, readDetail } from './parity-fixture';

function deferred() {
  let resolve!: () => void;
  const promise = new Promise<void>(done => { resolve = done; });
  return { promise, resolve };
}

async function loseAcceptedReply(page: Page, path: string) {
  const arrived = deferred(), release = deferred();
  let first = true;
  const writes: Record<string, unknown>[] = [];
  await page.route(`**${path}*`, async route => {
    writes.push(route.request().postDataJSON() as Record<string, unknown>);
    const reply = await route.fetch();
    expect(reply.status(), await reply.text()).toBe(200);
    if (first) {
      first = false;
      arrived.resolve();
      await release.promise;
      await route.abort('failed');
    } else await route.fulfill({ response: reply });
  });
  return { writes, arrived: arrived.promise, release: release.resolve };
}

settingsTest('real fixture chat saves queued edits and cancellation, recovers lost accepted sends with the same request_id and preserves newer drafts', async ({ page, playwright, baseURL }) => {
  const origin = baseURL!;
  const request = await playwright.request.newContext({ baseURL });
  const prepared = await prepareChatModel(request, origin).catch(async error => { await request.dispose(); throw error; });
  let chat = 0;
  try {
    const seeded = await fixturePost(request, origin, '/design/send', { text: '독립 통합 대기 메시지', mode: 'queue',
      model: prepared.model, request_id: crypto.randomUUID() });
    chat = Number(seeded.chat);
    await fixturePost(request, origin, '/design/send', { chat, text: '수정할 대기 메시지', mode: 'queue',
      model: prepared.model, request_id: crypto.randomUUID() });
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(`/design/${chat}`);
    const thread = page.getByRole('region', { name: '내용', exact: true });
    const input = page.getByRole('textbox', { name: '메시지 (32 KiB)', exact: true });
    await expect(input).toBeEnabled();
    const initial = (await readDetail(request, chat)).turns.find(turn => turn.delivery === 'queued')!;
    expect(initial).toBeDefined();
    await thread.getByRole('button', { name: '수정', exact: true }).click();
    await input.fill('영속 저장된 수정 본문');
    await page.locator('.chat-compose-seat input[type=file]').setInputFiles({ name: 'edit.txt', mimeType: 'text/plain', buffer: Buffer.from('edited bytes') });
    const edit = page.waitForResponse(response => new URL(response.url()).pathname === '/design/queue/edit');
    await input.press('Control+Enter');
    const editedReply = await edit;
    expect(editedReply.status()).toBe(200);
    expect(editedReply.request().postDataJSON()).toMatchObject({ chat, turn: initial.id, edit_version: initial.edit_version,
      text: '영속 저장된 수정 본문', attachments: [{ name: 'edit.txt', mime: 'text/plain', data: Buffer.from('edited bytes').toString('base64') }] });
    await expect(input).toHaveValue('');
    await expect(thread).toContainText('영속 저장된 수정 본문');
    await page.reload();
    const updated = (await readDetail(request, chat)).turns.find(turn => turn.id === initial.id)!;
    expect(updated.text).toBe('영속 저장된 수정 본문');
    expect(updated.edit_version).toBe(initial.edit_version + 1);
    const bytes = await request.get(`/api/design/attachment/${updated.attachments[0].id}`);
    expect(await bytes.text()).toBe('edited bytes');
    const cancel = page.waitForResponse(response => new URL(response.url()).pathname === '/design/queue/cancel');
    await thread.getByRole('button', { name: '취소', exact: true }).click();
    expect((await cancel).request().postDataJSON()).toEqual({ chat, turn: initial.id, edit_version: updated.edit_version });
    await expect(thread).not.toContainText('영속 저장된 수정 본문');
    expect((await readDetail(request, chat)).turns.find(turn => turn.id === initial.id)?.delivery).toBe('cancelled');
    await recoverSend(page, request, chat);
  } finally {
    try { if (chat) await fixturePost(request, origin, '/design/delete', { chat }); }
    finally { try { await prepared.restore(); } finally { await request.dispose(); } }
  }
});

async function recoverSend(page: Page, request: Parameters<typeof readDetail>[0], chat: number) {
  const input = page.getByRole('textbox', { name: '메시지 (32 KiB)', exact: true });
  const loss = await loseAcceptedReply(page, '/design/send');
  const reads = deferred();
  // Keep committed server reads pending until the explicit retry; never substitute a success or snapshot.
  await page.route(`**/api/design/${chat}*`, async route => { await reads.promise; await route.continue(); });
  await page.route(`**/api/design/stream/${chat}*`, async route => { await reads.promise; await route.continue(); });
  const before = (await readDetail(request, chat)).turns.length;
  await input.fill('응답 유실 본문');
  await page.locator('.chat-compose-seat input[type=file]').setInputFiles({ name: 'retry.txt', mimeType: 'text/plain', buffer: Buffer.from('retained bytes') });
  await input.press('Control+Enter');
  await loss.arrived;
  loss.release();
  const retry = page.getByRole('button', { name: '전송 결과 미확인 · 눌러서 다시 확인', exact: true });
  await expect(retry).toBeVisible();
  await input.fill('더 새 초안');
  await input.press('Control+Enter');
  expect(loss.writes).toHaveLength(1);
  const accepted = (await readDetail(request, chat)).turns;
  expect(accepted).toHaveLength(before + 1);
  await retry.click();
  await expect.poll(() => loss.writes.length).toBe(2);
  expect(loss.writes[1]).toEqual(loss.writes[0]);
  expect(loss.writes[0]).toMatchObject({ chat, text: '응답 유실 본문', request_id: expect.any(String),
    attachments: [{ name: 'retry.txt', mime: 'text/plain', data: Buffer.from('retained bytes').toString('base64') }] });
  reads.resolve();
  await expect(retry).toHaveCount(0);
  await expect(input).toHaveValue('더 새 초안');
  const persisted = await readDetail(request, chat);
  expect(persisted.turns).toHaveLength(before + 1);
  const turn = persisted.turns.find(turn => turn.request_id === loss.writes[0].request_id)!;
  expect(turn.text).toBe('응답 유실 본문');
  expect(await (await request.get(`/api/design/attachment/${turn.attachments[0].id}`)).text()).toBe('retained bytes');
  await page.reload();
  await expect(input).toHaveValue('더 새 초안');
  await expect(page.getByRole('region', { name: '내용', exact: true })).toContainText('응답 유실 본문');
}

test('fixture integration copies the owned body, hands a queued draft back to compose, and opens Goal progress from chat', async ({ page, request }) => {
  await page.context().grantPermissions(['clipboard-read', 'clipboard-write']);
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/design/1');
  const detail = await readDetail(request, 1);
  const thread = page.getByRole('region', { name: '내용', exact: true });
  await thread.locator('[data-thread-turn]').first().getByRole('button', { name: '복사', exact: true }).first().click();
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(detail.turns[0].text);
  const input = page.getByRole('textbox', { name: '메시지 (32 KiB)', exact: true });
  await thread.getByRole('button', { name: '수정', exact: true }).first().click();
  const draft = detail.turns.find(turn => turn.delivery === 'queued')!;
  await expect(input).toHaveValue(draft.text);
  await page.getByRole('button', { name: '수정 닫기', exact: true }).click();
  await expect(input).toHaveValue(draft.text);
  await expect(page.getByRole('button', { name: '수정 닫기', exact: true })).toHaveCount(0);
  await page.getByRole('region', { name: 'Goal 목록', exact: true }).getByRole('button', { name: /실행 중과 대기와 실패가 섞인 보드 화면 판정 fixture/ }).click();
  const progress = page.getByRole('region', { name: 'Goal 진행', exact: true });
  await expect(page.getByRole('region', { name: 'Goal 대화', exact: true })).toBeVisible();
  await progress.getByRole('button', { name: '보드에 실행 중 행과 상태 점 라벨을 함께 보여 주는 첫 번째 Task 제목', exact: true }).click();
  await expect(progress.getByRole('region', { name: '최근 로그' })).toBeVisible();
});

test('board integration switches status, Goal and graph views through Task detail tabs and returns to Goal workspace', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/tasks?view=status');
  const grid = page.getByRole('grid', { name: 'Task 보드', exact: true });
  await grid.getByRole('link', { name: /보드에 실행 중 행과 상태 점 라벨을 함께 보여 주는 첫 번째 Task 제목/ }).click();
  const detail = page.getByRole('region', { name: 'Task 상세', exact: true });
  for (const tab of ['개요', '결정', 'Goal', '로그']) {
    await detail.getByRole('tab', { name: tab, exact: true }).click();
    await expect(detail.getByRole('tabpanel', { name: tab, exact: true })).toBeVisible();
  }
  await detail.getByRole('button', { name: '닫기', exact: true }).click();
  await expect(grid).toBeVisible();
  const switcher = page.getByRole('radiogroup', { name: '보드 보기' });
  await switcher.getByText('Goal별', { exact: true }).click();
  await expect(page.getByRole('grid', { name: 'Goal별', exact: true })).toBeVisible();
  await switcher.getByText('그래프', { exact: true }).click();
  await expect(page.getByRole('img', { name: /Task 의존 그래프/ }).first()).toBeVisible();
  await switcher.getByText('상태별', { exact: true }).click();
  await expect(grid).toBeVisible();
  await grid.getByRole('link', { name: /실행 중과 대기와 실패가 섞인 보드 화면 판정 fixture/ }).first().click();
  await expect(page.getByRole('region', { name: 'Goal 진행', exact: true })).toBeVisible();
  await expect(page.getByRole('region', { name: 'Goal 대화', exact: true })).toBeVisible();
});
