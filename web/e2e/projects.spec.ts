import { expect, test } from './test';

for (const width of [1440, 390]) {
  test(`projects opens its panel and row edit dialog with focus return at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: width === 390 ? 844 : 900 });
    await page.goto('/projects');
    const grid = page.getByRole('grid', { name: '프로젝트', exact: true });
    const row = grid.getByRole('row').filter({ has: page.getByRole('button', { name: 'Goal · 개요', exact: true }) }).first();
    const name = await row.getByRole('link').first().textContent();
    const open = row.getByRole('button', { name: 'Goal · 개요', exact: true });
    await open.click();
    await expect(page.getByRole('tab', { name: '목표', exact: true })).toBeVisible();
    await page.getByRole('tab', { name: '개요', exact: true }).click();
    await expect(page.getByText(/[/\\]\.theora\/config\/theora\.json$/)).toBeVisible();
    const back = page.getByRole('button', { name: width === 390 ? '뒤로' : '닫기', exact: true });
    await back.click(); await expect(open).toBeFocused();
    const menu = row.getByRole('button', { name: '프로젝트 메뉴', exact: true });
    await menu.focus(); await page.keyboard.press('Enter');
    await expect(page.getByRole('menuitem', { name: '이름 수정', exact: true })).toBeFocused();
    await page.keyboard.press('Enter');
    const dialog = page.getByRole('dialog', { name: '이름 수정', exact: true });
    await expect(dialog.getByRole('textbox', { name: '이름', exact: true })).toHaveValue(name!);
    await dialog.getByRole('textbox', { name: '이름', exact: true }).fill('Unsubmitted project name');
    await page.keyboard.press('Escape');
    await expect(dialog).toHaveCount(0); await expect(menu).toBeFocused();
    await expect(row.getByRole('link').first()).toHaveText(name!);
  });
}
