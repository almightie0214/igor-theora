import type { Page } from '@playwright/test';
import { expect, test } from './test';
import {
  activeElementSummary,
  installReturnObserver,
  preparePendingBoardReturn,
  readReturnObservation,
  resetReturnObservation,
  setupControlledBoardSse,
} from './detail-return-helpers';

test.describe('real fixture server smoke (no route interception)', () => {
  test('board → workspace Task detail → board restores exact Task row on close and browser Back', async ({ page }) => {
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

    await openerRow.click();
    const detail = page.getByRole('region', { name: 'Task 상세', exact: true });
    await expect(detail).toBeVisible();
    await resetReturnObservation(page, boardKey);

    await detail.getByRole('button', { name: '닫기', exact: true }).click();
    await expect(table).toBeVisible();
    await expect.poll(async () => (await activeElementSummary(page)).boardKey).toBe(boardKey);

    const closeObs = await readReturnObservation(page);
    const start = closeObs.events.find(event => event.kind === 'return:start');
    const end = closeObs.events.find(event => event.kind === 'return:end');
    expect(start).toBeDefined();
    expect(end).toBeDefined();
    expect(start!.seq).toBeLessThan(end!.seq);
    expect(start!.rowCount).toBe(0);
    expect(end!.rowCount).toBeGreaterThan(0);
    expect(end!.targetRowPresent).toBe(true);
    expect(closeObs.pending).toBe(false);
    expect(await page.evaluate(() => Boolean((window as Window & { __smokeRow?: HTMLElement }).__smokeRow?.isConnected))).toBe(false);

    // Repeat via keyboard Enter and browser Back (popstate).
    await page.keyboard.press('Enter');
    await expect(detail).toBeVisible();
    await resetReturnObservation(page, boardKey);
    await page.goBack();
    await expect(table).toBeVisible();
    await expect.poll(async () => (await activeElementSummary(page)).boardKey).toBe(boardKey);

    const backObs = await readReturnObservation(page);
    expect(backObs.pending).toBe(false);
    expect(backObs.events.some(event => event.kind === 'return:start' && event.rowCount === 0)).toBe(true);
    expect(backObs.events.some(event => event.kind === 'return:end' && event.targetRowPresent)).toBe(true);
  });
});

const pendingDestinations = [
  {
    name: 'header control',
    target: (page: Page) => page.getByRole('banner').getByRole('button', { name: '사용량', exact: true }),
    label: '사용량',
  },
  {
    name: 'visible board view control',
    target: (page: Page) => page.getByRole('radio', { name: 'Goal별', exact: true }),
    label: 'Goal별',
  },
] as const;

test.describe('pending collection publication boundary (controlled search arrival on real fixture)', () => {
  for (const destination of pendingDestinations) {
    test(`focus-only movement to ${destination.name} cancels pending return before late publication`, async ({ page }) => {
      const ctx = await preparePendingBoardReturn(page);
      expect(ctx.scrollBeforeLeave.scrollTop).toBeGreaterThan(0);

      // Verify return attempt has started and is genuinely pending before any collection publication.
      const beforeFocus = await readReturnObservation(page);
      expect(beforeFocus.pending).toBe(true);
      expect(beforeFocus.pointerdownDuringPending).toBe(0);
      expect(beforeFocus.keydownDuringPending).toBe(0);
      expect(beforeFocus.focusinDuringPending).toBe(0);
      expect(beforeFocus.events.map(event => event.kind)).toEqual(['return:start']);
      expect(beforeFocus.events[0].tableVisible).toBe(false);
      expect(beforeFocus.events[0].rowCount).toBe(0);
      const pendingActive = await activeElementSummary(page);
      expect(pendingActive.boardKey).toBeNull();
      expect(pendingActive.isTableScroll).toBe(false);

      // Focus-only movement: triggers focusin with zero pointerdown and zero keydown events.
      const control = destination.target(page);
      await expect(control).toBeVisible();
      await control.focus();
      await expect(control).toBeFocused();

      const afterFocus = await readReturnObservation(page);
      expect(afterFocus.pending).toBe(false);
      expect(afterFocus.pointerdownDuringPending).toBe(0);
      expect(afterFocus.keydownDuringPending).toBe(0);
      expect(afterFocus.focusinDuringPending).toBe(1);
      expect(afterFocus.events.map(event => event.kind)).toEqual(['return:start', 'pending:focusin', 'return:end']);
      expect(afterFocus.events[2].tableVisible).toBe(false);
      expect(afterFocus.events[2].rowCount).toBe(0);

      // Release real fixture search response so StatusBoard reveals and publishes its collection late.
      ctx.releaseSearch();
      const restoredRow = ctx.table.getByRole('row').filter({ has: page.locator(`[data-board-key='${ctx.boardKey}']`) });
      await expect(restoredRow).toBeVisible();
      await expect.poll(async () => (await readReturnObservation(page)).events.some(e => e.kind === 'table:published')).toBe(true);

      const finalObs = await readReturnObservation(page);
      const startEvent = finalObs.events.find(event => event.kind === 'return:start')!;
      const focusEvent = finalObs.events.find(event => event.kind === 'pending:focusin')!;
      const endEvent = finalObs.events.find(event => event.kind === 'return:end')!;
      const publishedEvent = finalObs.events.find(event => event.kind === 'table:published')!;
      expect(startEvent.seq).toBeLessThan(focusEvent.seq);
      expect(focusEvent.seq).toBeLessThan(endEvent.seq);
      expect(endEvent.seq).toBeLessThan(publishedEvent.seq);
      expect(publishedEvent.tableVisible).toBe(true);
      expect(publishedEvent.targetRowPresent).toBe(true);
      expect(finalObs.pointerdownDuringPending).toBe(0);
      expect(finalObs.keydownDuringPending).toBe(0);
      expect(finalObs.focusinDuringPending).toBe(1);
      expect(finalObs.boardFocusAfterEnd).toBe(0);
      expect(await ctx.boardScrollTop()).toBe(0);

      await expect(control).toBeFocused();
      const active = await activeElementSummary(page);
      expect(active.boardKey).toBeNull();
      expect(active.isTableScroll).toBe(false);
      expect(active.label || active.text).toContain(destination.label);
    });
  }

  test('positive control: without focus movement, late collection publication restores exact Task row and scroll', async ({ page }) => {
    const ctx = await preparePendingBoardReturn(page);
    expect(ctx.scrollBeforeLeave.maxScroll).toBeGreaterThan(0);
    expect(ctx.scrollBeforeLeave.scrollTop).toBeGreaterThan(0);

    const whilePending = await readReturnObservation(page);
    expect(whilePending.pending).toBe(true);
    expect(whilePending.events.map(event => event.kind)).toEqual(['return:start']);
    expect(whilePending.events[0].tableVisible).toBe(false);
    expect(whilePending.events[0].rowCount).toBe(0);
    expect((await activeElementSummary(page)).boardKey).toBeNull();
    expect((await activeElementSummary(page)).isTableScroll).toBe(false);

    // Do not move focus; release search so late collection publication completes the pending attempt.
    ctx.releaseSearch();
    const restoredRow = ctx.table.getByRole('row').filter({ has: page.locator(`[data-board-key='${ctx.boardKey}']`) });
    await expect(restoredRow).toBeVisible();
    await expect.poll(async () => (await activeElementSummary(page)).boardKey).toBe(ctx.boardKey);

    const afterPublish = await readReturnObservation(page);
    const startEvent = afterPublish.events.find(event => event.kind === 'return:start')!;
    const endEvent = afterPublish.events.find(event => event.kind === 'return:end')!;
    expect(startEvent.seq).toBeLessThan(endEvent.seq);
    expect(startEvent.tableVisible).toBe(false);
    expect(endEvent.tableVisible).toBe(true);
    expect(endEvent.targetRowPresent).toBe(true);
    expect(afterPublish.pending).toBe(false);
    expect(await ctx.oldRowConnected()).toBe(false);
    expect(await ctx.boardScrollTop()).toBe(ctx.scrollBeforeLeave.scrollTop);
  });
});

test.describe('separate fallback and post-completion SSE boundaries (controlled SSE rows)', () => {
  for (const mode of ['removed', 'empty'] as const) {
    test(`confirmed fallback: SSE ${mode} rows on return focuses the table scroll container`, async ({ page }) => {
      const sse = await setupControlledBoardSse(page);
      await page.goto('/tasks?view=status');

      const table = page.getByRole('grid', { name: 'Task 보드' });
      const firstRow = table.getByRole('row').filter({ has: page.locator('[data-board-key]') }).first();
      await expect(firstRow).toBeVisible();
      const boardKey = await firstRow.locator('[data-board-key]').getAttribute('data-board-key');
      if (!boardKey) throw new Error('Missing boardKey');

      await firstRow.click();
      const detail = page.getByRole('region', { name: 'Task 상세', exact: true });
      await expect(detail).toBeVisible();

      await sse.pushRows(source => ({
        source,
        removed: {
          tasks: (mode === 'empty' ? sse.tasks : [sse.tasks[0]]).map(task => ({ goal: task.goal, id: task.id })),
        },
      }));

      await resetReturnObservation(page, boardKey);
      await detail.getByRole('button', { name: '닫기', exact: true }).click();
      await expect(table).toBeVisible();
      await expect.poll(async () => (await activeElementSummary(page)).isTableScroll).toBe(true);

      if (mode === 'empty') {
        await expect(table.locator('[data-board-key]')).toHaveCount(0);
      } else {
        await expect(table.locator(`[data-board-key='${boardKey}']`)).toHaveCount(0);
        await expect(table.locator('[data-board-key]')).toHaveCount(2);
      }
      const obs = await readReturnObservation(page);
      expect(obs.pending).toBe(false);
      expect(obs.events.some(event => event.kind === 'return:end')).toBe(true);
    });
  }

  test('post-completion protection: late SSE rows after successful return do not reclaim header focus', async ({ page }) => {
    const sse = await setupControlledBoardSse(page);
    await page.goto('/tasks?view=status');

    const table = page.getByRole('grid', { name: 'Task 보드' });
    const firstRow = table.getByRole('row').filter({ has: page.locator('[data-board-key]') }).first();
    await expect(firstRow).toBeVisible();
    const boardKey = await firstRow.locator('[data-board-key]').getAttribute('data-board-key');
    if (!boardKey) throw new Error('Missing boardKey');

    await firstRow.click();
    const detail = page.getByRole('region', { name: 'Task 상세', exact: true });
    await expect(detail).toBeVisible();
    await resetReturnObservation(page, boardKey);

    await detail.getByRole('button', { name: '닫기', exact: true }).click();
    await expect(table).toBeVisible();
    await expect.poll(async () => (await activeElementSummary(page)).boardKey).toBe(boardKey);

    const beforeLateSse = await readReturnObservation(page);
    expect(beforeLateSse.pending).toBe(false);
    expect(beforeLateSse.boardFocusAfterEnd).toBe(1);

    const headerBtn = page.getByRole('banner').getByRole('button', { name: '사용량', exact: true });
    await headerBtn.focus();
    await expect(headerBtn).toBeFocused();

    await sse.pushRows(source => ({
      source,
      tasks: [{ ...sse.tasks[1], title: 'Late SSE updated task' }],
    }));
    await expect(table.getByRole('link', { name: 'Late SSE updated task', exact: true })).toBeVisible();
    await expect(headerBtn).toBeFocused();

    const afterLateSse = await readReturnObservation(page);
    expect(afterLateSse.pending).toBe(false);
    expect(afterLateSse.boardFocusAfterEnd).toBe(1);
  });
});
