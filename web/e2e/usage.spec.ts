import { expect, test } from './test';

test('usage folds its grouping controls into one menu on a phone without losing the screen title', async ({ page }) => {
  for (const width of [375, 390]) {
    await page.setViewportSize({ width, height: 844 });
    await page.goto('/usage-view');
    const heading = page.getByRole('banner').getByRole('heading', { name: '사용량', exact: true });
    await expect(heading).toBeVisible();
    expect((await heading.boundingBox())!.width).toBeGreaterThan(0);
    // Both grouping lists live behind one trigger here instead of sharing the phone header row.
    await expect(page.getByRole('button', { name: '집계 기준', exact: true })).toBeHidden();
    const trigger = page.getByRole('button', { name: /^집계 기준 · / });
    await trigger.click();
    const menu = page.getByRole('menu');
    await expect(menu.getByText('집계 기준', { exact: true })).toBeVisible();
    await expect(menu.getByText('집계 단위', { exact: true })).toBeVisible();
    await menu.getByRole('menuitemradio', { name: '모델' }).click();
    await expect.poll(() => new URL(page.url()).searchParams.get('by')).toBe('model');
  }
});

test('usage opens fixture analysis and explicitly moves to a chart bucket then restores the period', async ({ page }) => {
  await page.goto('/usage-view');
  const chart = page.locator('[data-usage-chart="tokens"]');
  const mark = chart.locator('svg [data-usage-pick]').first();
  await expect(mark).toBeVisible();
  const before = new URL(page.url()).searchParams;
  await mark.focus(); await page.keyboard.press('Enter');
  await expect(page.getByRole('heading', { name: '선택 상세' })).toBeVisible();
  expect(new URL(page.url()).searchParams.get('from')).toBe(before.get('from'));
  const narrowed = page.waitForResponse(response => new URL(response.url()).pathname === '/api/usage'
    && new URL(response.url()).searchParams.get('from') !== before.get('from'));
  await page.getByRole('button', { name: '선택 조건으로 좁히기' }).click();
  expect((await narrowed).status()).toBe(200);
  await expect(page.getByRole('button', { name: '기간 되돌리기' })).toBeVisible();
  await page.getByRole('button', { name: '기간 되돌리기' }).click();
  await expect.poll(() => new URL(page.url()).searchParams.get('from')).toBe(before.get('from'));
  expect(new URL(page.url()).searchParams.get('to')).toBe(before.get('to'));
});
