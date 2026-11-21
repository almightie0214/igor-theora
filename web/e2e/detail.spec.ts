import type { Page } from '@playwright/test';
import { expect, test } from './test';
import { installReturnObserver, readReturnObservation, resetReturnObservation } from './detail-return-helpers';

const goal = 'theora-uicheck-board';
const goalTitle = '실행 중과 대기와 실패가 섞인 보드 화면 판정 fixture';
const taskTitle = '보드에 실행 중 행과 상태 점 라벨을 함께 보여 주는 첫 번째 Task 제목';
const taskPath = `/task/${goal}/board-states`;
const progress = (page: Page) => page.getByRole('region', { name: 'Goal 진행', exact: true });
const detail = (page: Page) => page.getByRole('region', { name: 'Task 상세', exact: true });

// Pending publication, fallback and post-completion focus protection live in detail-return.spec.ts.
test('opens Goal progress detail in place, synchronizes keyboard tabs and raw, and closes to the exact opener', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(`/goal/${goal}`);
  const area = progress(page);
  await expect(area.getByRole('heading', { name: goalTitle, exact: true })).toBeVisible();
  const opener = area.getByRole('link', { name: 'T-4', exact: true });
  await opener.click();
  const frame = detail(page);
  await expect(frame.getByRole('heading', { name: taskTitle, exact: true })).toBeVisible();
  expect(new URL(page.url()).pathname).toBe(taskPath);
  await expect(area.getByRole('heading', { name: goalTitle, exact: true })).toBeHidden();
  await expect(page.getByRole('region', { name: 'Goal 목록', exact: true })).toBeVisible();

  const log = frame.getByRole('tab', { name: '로그', exact: true });
  await expect(log).toHaveAttribute('aria-selected', 'true');
  await frame.getByRole('button', { name: '원본 보기', exact: true }).click();
  await expect(frame.getByRole('button', { name: '원본 보기', exact: true })).toHaveAttribute('aria-pressed', 'true');
  await log.focus(); await page.keyboard.press('ArrowRight');
  await expect(frame.getByRole('tab', { name: '개요', exact: true })).toHaveAttribute('aria-selected', 'true');
  expect(new URL(page.url()).searchParams.get('tab')).toBe('task');
  expect(new URL(page.url()).searchParams.get('raw')).toBe('1');
  await expect(frame.getByRole('grid', { name: 'Task 개요', exact: true })).toBeVisible();
  await expect(frame.getByRole('button', { name: '원본 보기', exact: true })).toHaveCount(0);
  await page.keyboard.press('End');
  await expect(frame.getByRole('tab', { name: 'Goal', exact: true })).toHaveAttribute('aria-selected', 'true');
  expect(new URL(page.url()).searchParams.get('tab')).toBe('goal');
  await expect(frame.getByRole('tabpanel', { name: 'Goal', exact: true })).toContainText('uicheck fixture board');
  await page.keyboard.press('Home');
  await expect(log).toHaveAttribute('aria-selected', 'true');
  expect(new URL(page.url()).searchParams.get('tab')).toBe('log');
  expect(new URL(page.url()).searchParams.get('raw')).toBe('1');
  await expect(frame.getByRole('button', { name: '원본 보기', exact: true })).toHaveAttribute('aria-pressed', 'true');

  await frame.getByRole('button', { name: '닫기', exact: true }).click();
  await expect(area.getByRole('heading', { name: goalTitle, exact: true })).toBeVisible();
  expect(new URL(page.url()).pathname).toBe(`/goal/${goal}`);
  await expect(opener).toBeFocused();
  await expect(frame).toBeHidden();
});

test('opens the ordered log link and keeps its compose draft and selection across tabs without rereading the Task', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(`/goal/${goal}`);
  const area = progress(page);
  await area.getByRole('button', { name: taskTitle, exact: true }).click();
  const reads: string[] = [];
  page.on('request', request => { if (request.method() === 'GET') reads.push(new URL(request.url()).pathname); });
  await area.getByRole('link', { name: '로그 전체', exact: true }).click();
  const frame = detail(page);
  await expect(frame.getByRole('heading', { name: taskTitle, exact: true })).toBeVisible();
  await expect(frame.getByRole('tab', { name: '로그', exact: true })).toHaveAttribute('aria-selected', 'true');
  await frame.getByRole('button', { name: '답변 · 지시', exact: true }).click();
  const compose = frame.getByRole('textbox', { name: '답변 · 지시', exact: true });
  await compose.fill('상세 초안');
  await compose.evaluate(node => (node as HTMLTextAreaElement).setSelectionRange(2, 4));
  const owner = await compose.elementHandle();
  const before = reads.filter(path => path.startsWith('/api/task/')).length;
  await frame.getByRole('tab', { name: '개요', exact: true }).click();
  await expect(frame.getByRole('grid', { name: 'Task 개요', exact: true })).toBeVisible();
  await frame.getByRole('tab', { name: '로그', exact: true }).click();
  await expect(compose).toHaveValue('상세 초안');
  expect(await owner!.evaluate(node => node.isConnected)).toBe(true);
  expect(await compose.evaluate(node => {
    const input = node as HTMLTextAreaElement;
    return [input.selectionStart, input.selectionEnd];
  })).toEqual([2, 4]);
  expect(reads.filter(path => path.startsWith('/api/task/')).length).toBe(before);
  await frame.getByRole('button', { name: '닫기', exact: true }).click();
  await expect(area.getByRole('heading', { name: goalTitle, exact: true })).toBeVisible();
});

test('keeps Goal progress DOM, expansion and scroll through browser back and forward from a real Task link', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 620 });
  await page.goto(`/goal/${goal}`);
  const area = progress(page);
  await expect(area.getByRole('heading', { name: goalTitle, exact: true })).toBeVisible();
  const row = area.getByRole('button', { name: taskTitle, exact: true });
  await row.click(); await expect(area.getByRole('region', { name: '최근 로그' })).toBeVisible();
  await area.locator('summary:visible').filter({ hasText: '지시 보내기' }).click();
  const compose = area.getByRole('textbox', { name: '답변 · 지시', exact: true });
  await compose.fill('진행에서 쓰던 초안');
  const scroll = page.locator('.workspace-detail-progress:visible');
  const owner = await scroll.elementHandle();
  if (!owner) throw new Error('Missing progress scroll owner');
  await scroll.evaluate(node => { node.scrollTop = Math.min(40, node.scrollHeight - node.clientHeight); });
  const before = await scroll.evaluate(node => node.scrollTop);
  expect(before).toBeGreaterThan(0);
  const opener = area.getByRole('link', { name: 'T-4', exact: true });
  await opener.click();
  await expect(detail(page).getByRole('heading', { name: taskTitle, exact: true })).toBeVisible();
  await page.goBack();
  await expect(area.getByRole('heading', { name: goalTitle, exact: true })).toBeVisible();
  expect(new URL(page.url()).pathname).toBe(`/goal/${goal}`);
  expect(await owner.evaluate(node => node.isConnected && node.checkVisibility())).toBe(true);
  expect(await owner.evaluate(node => (node as HTMLElement).scrollTop)).toBe(before);
  await expect(row).toHaveAttribute('aria-expanded', 'true');
  await expect(compose).toHaveValue('진행에서 쓰던 초안');
  await expect(opener).toBeFocused();
  await page.goForward();
  await expect(detail(page).getByRole('heading', { name: taskTitle, exact: true })).toBeVisible();
  expect(new URL(page.url()).pathname).toBe(taskPath);
});

// This is the pre-start boundary; the pending and completed return boundaries are tested separately.
test('does not start reclaiming focus after close when the reader already moved to the header', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await installReturnObserver(page);
  await page.addInitScript(() => {
    const log: string[] = [];
    Object.assign(window, { detailFocusOrder: log });
    document.addEventListener('focusin', event => {
      const node = event.target as HTMLElement | null;
      log.push(node?.closest('.table-scroll') ? 'table'
        : node?.closest('[aria-label^="엔진 상태"]') ? 'header' : 'other');
    }, true);
  });
  await page.goto('/tasks?view=status');
  const table = page.getByRole('grid', { name: 'Task 보드', exact: true });
  const key = await table.locator('[data-board-key]').first().getAttribute('data-board-key');
  if (!key) throw new Error('Missing Task opener key');
  await table.locator('[data-board-key] a').first().click();
  const frame = detail(page);
  await expect(frame.getByRole('heading', { name: taskTitle, exact: true })).toBeVisible();
  await resetReturnObservation(page, key);
  // Move before React commits the returning screen, not after its publication has completed.
  await page.evaluate(() => {
    document.querySelector<HTMLElement>('.detail-frame button.detail-close')
      ?.dispatchEvent(new MouseEvent('click', { bubbles: true }));
    document.querySelector<HTMLElement>('[aria-label^="엔진 상태"]')?.focus();
  });
  await expect(table).toBeVisible();
  await expect.poll(async () => (await readReturnObservation(page)).events.some(event => event.kind === 'table:published')).toBe(true);
  const returned = await readReturnObservation(page);
  expect(returned.pending).toBe(false);
  expect(returned.events.some(event => event.kind === 'return:start')).toBe(false);
  await expect(page.getByRole('button', { name: /^엔진 상태/ })).toBeFocused();
  const order = await page.evaluate(() => (window as unknown as { detailFocusOrder: string[] }).detailFocusOrder);
  expect(order.lastIndexOf('header')).toBeGreaterThan(-1);
  expect(order.slice(order.lastIndexOf('header') + 1)).toEqual([]);
  // The same path restores focus if the reader stays put.
  await table.locator('[data-board-key] a').first().click();
  await expect(frame.getByRole('heading', { name: taskTitle, exact: true })).toBeVisible();
  await frame.getByRole('button', { name: '닫기', exact: true }).click();
  await expect(table).toBeVisible();
  await expect.poll(() => page.evaluate(() => Boolean(document.activeElement?.closest('.table-scroll')))).toBe(true);
});

test.describe('phone detail', () => {
  test.use({ hasTouch: true });
  test('opens a direct Task, keeps its draft across tabs and returns by the visible Back control', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(taskPath);
    const frame = detail(page);
    await expect(frame.getByRole('heading', { name: taskTitle, exact: true })).toBeVisible();
    await expect(progress(page).getByRole('heading', { name: goalTitle, exact: true })).toBeHidden();
    await frame.getByRole('button', { name: '답변 · 지시', exact: true }).tap();
    const compose = frame.getByRole('textbox', { name: '답변 · 지시', exact: true });
    await compose.fill('휴대폰 초안');
    await frame.getByRole('tab', { name: '개요', exact: true }).tap();
    await expect(frame.getByRole('grid', { name: 'Task 개요', exact: true })).toBeVisible();
    await frame.getByRole('tab', { name: '로그', exact: true }).tap();
    await expect(compose).toHaveValue('휴대폰 초안');
    await frame.getByRole('button', { name: '뒤로', exact: true }).tap();
    await expect(progress(page).getByRole('heading', { name: goalTitle, exact: true })).toBeVisible();
    await expect(page.getByRole('tab', { name: '진행', exact: true })).toBeVisible();
    await expect(page.getByRole('tab', { name: '대화', exact: true })).toBeVisible();
  });
});

test('preserves detail draft, open disclosure and scroll through pane arrows and a chat-selected phone transition', async ({ page }) => {
  await page.setViewportSize({ width: 900, height: 900 });
  await page.goto(`/goal/${goal}`);
  const area = progress(page);
  await expect(area.getByRole('heading', { name: goalTitle, exact: true })).toBeVisible();
  const progressTab = page.getByRole('tab', { name: '진행', exact: true });
  const chatTab = page.getByRole('tab', { name: '대화', exact: true });
  await progressTab.focus(); await page.keyboard.press('ArrowRight');
  await expect(chatTab).toBeFocused();
  await expect(chatTab).toHaveAttribute('aria-selected', 'true');
  await expect(page.getByRole('tabpanel', { name: '대화', exact: true })).toBeVisible();
  await expect(area.getByRole('heading', { name: goalTitle, exact: true })).toBeHidden();
  await page.keyboard.press('ArrowLeft');
  await expect(progressTab).toBeFocused();
  await area.getByRole('link', { name: 'T-4', exact: true }).click();
  const frame = detail(page);
  await expect(frame.getByRole('heading', { name: taskTitle, exact: true })).toBeVisible();
  await frame.getByRole('button', { name: '답변 · 지시', exact: true }).click();
  const compose = frame.getByRole('textbox', { name: '답변 · 지시', exact: true });
  await compose.fill('화살표 초안');
  await frame.getByRole('tab', { name: '개요', exact: true }).click();
  const summary = frame.locator('summary').filter({ hasText: '완료 조건 · 변경 허용 경로 · spec 원문' });
  await summary.click();
  const panel = frame.getByRole('tabpanel', { name: '개요', exact: true });
  await panel.evaluate(node => { node.scrollTop = 40; });
  const before = await panel.evaluate(node => node.scrollTop);
  expect(before).toBeGreaterThan(0);
  await progressTab.focus(); await page.keyboard.press('ArrowRight');
  await expect(chatTab).toBeFocused(); await expect(frame).toBeHidden();
  await page.keyboard.press('ArrowLeft');
  await expect(progressTab).toBeFocused();
  await expect(compose).toHaveValue('화살표 초안');
  expect(await panel.evaluate(node => node.scrollTop)).toBe(before);
  expect(await summary.evaluate(node => (node.parentElement as HTMLDetailsElement).open)).toBe(true);
  await chatTab.click(); await expect(frame).toBeHidden();
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(page.getByRole('tabpanel', { name: '대화', exact: true })).toBeVisible();
  await progressTab.click();
  await expect(frame.getByRole('heading', { name: taskTitle, exact: true })).toBeVisible();
  await expect(compose).toHaveValue('화살표 초안');
  expect(await panel.evaluate(node => node.scrollTop)).toBe(before);
  expect(await summary.evaluate(node => (node.parentElement as HTMLDetailsElement).open)).toBe(true);
  await frame.getByRole('button', { name: '뒤로', exact: true }).click();
  await expect(area.getByRole('heading', { name: goalTitle, exact: true })).toBeVisible();
  await page.getByRole('button', { name: '뒤로', exact: true }).click();
  await expect(page.getByRole('region', { name: 'Goal 목록', exact: true })).toBeVisible();
});
