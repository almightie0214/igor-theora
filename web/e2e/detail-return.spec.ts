import { expect, test } from './test';
import {
  activeElementSummary,
  installReturnObserver,
  readReturnObservation,
  resetReturnObservation,
} from './detail-return-helpers';

test.describe('real fixture server smoke (no route interception)', () => {
  test('board → workspace Goal → board restores exact Task row on browser Back and side detail keeps row mounted', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await installReturnObserver(page);
    await page.goto('/tasks?view=status');

    const table = page.getByRole('grid', { name: 'Task 보드' });
    const openerRow = table.getByRole('row').filter({ has: page.locator('[data-board-key]') }).first();
    await expect(openerRow).toBeVisible();
    const boardKey = await openerRow.locator('[data-board-key]').getAttribute('data-board-key');
    if (!boardKey) throw new Error('Expected board row key');

    await page.evaluate(() => {
      const row = document.querySelector<HTMLElement>('.table-scroll[aria-label*="Task 보드"] tbody tr[data-key]');
      if (!row) throw new Error('Missing initial row');
      (window as Window & { __smokeRow?: HTMLElement }).__smokeRow = row;
    });

    // Side Task detail stays inside BoardScreen without detaching rows.
    await openerRow.click();
    const detail = page.getByRole('region', { name: 'Task 상세', exact: true });
    await expect(detail).toBeVisible();
    await expect(table).toBeVisible();
    await detail.getByRole('button', { name: '닫기', exact: true }).click();
    await expect(detail).toBeHidden();
    await expect.poll(async () => (await activeElementSummary(page)).boardKey).toBe(boardKey);
    expect(await page.evaluate(() => Boolean((window as Window & { __smokeRow?: HTMLElement }).__smokeRow?.isConnected))).toBe(true);

    // Leaving BoardScreen to workspace Goal hides the Activity and restores the exact row on browser Back.
    await openerRow.locator('.board-goal a').click();
    const progress = page.getByRole('region', { name: 'Goal 진행', exact: true });
    await expect(progress).toBeVisible();
    await resetReturnObservation(page, boardKey);

    await page.goBack();
    await expect(table).toBeVisible();
    await expect.poll(async () => (await activeElementSummary(page)).boardKey).toBe(boardKey);

    const backObs = await readReturnObservation(page);
    const start = backObs.events.find(event => event.kind === 'return:start');
    const end = backObs.events.find(event => event.kind === 'return:end');
    expect(start).toBeDefined();
    expect(end).toBeDefined();
    expect(start!.seq).toBeLessThan(end!.seq);
    expect(start!.rowCount).toBe(0);
    expect(end!.rowCount).toBeGreaterThan(0);
    expect(end!.targetRowPresent).toBe(true);
    expect(backObs.pending).toBe(false);
    expect(await page.evaluate(() => Boolean((window as Window & { __smokeRow?: HTMLElement }).__smokeRow?.isConnected))).toBe(false);
  });
});
