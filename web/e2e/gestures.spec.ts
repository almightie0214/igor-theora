import { expect, test } from './test';
import type { Locator, Page } from '@playwright/test';

async function draw(page: Page, target: Locator) {
  const box = await target.boundingBox();
  if (!box) throw new Error('gesture target is not visible');
  const x = box.x + 24, y = box.y + 12;
  await page.mouse.move(x, y); await page.mouse.down({ button: 'right' });
  await page.mouse.move(x, y + 32, { steps: 4 }); await page.mouse.move(x + 32, y + 32, { steps: 4 });
}

test('gesture settings records while OFF, confirms a mapping and executes it through the global mouse owner', async ({ page }) => {
  await page.goto('/settings/gestures');
  const toggle = page.getByRole('button', { name: '마우스 제스처', exact: true, pressed: true });
  await expect(toggle).toBeVisible(); await toggle.click();
  await page.getByRole('button', { name: '매핑 추가', exact: true }).click();
  const area = page.getByRole('group', { name: '제스처 그리기' });
  await expect(area).toBeFocused();
  await draw(page, area); await page.mouse.up({ button: 'right' });
  await expect(page.getByRole('status', { name: '방향 조합' })).toHaveText('↓→');
  await page.getByRole('button', { name: /기능/ }).click();
  await page.getByRole('option', { name: '사용량', exact: true }).click();
  await page.getByRole('button', { name: '확정', exact: true }).click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(page.getByRole('button', { name: '매핑 추가', exact: true })).toBeFocused();
  await page.getByRole('button', { name: '마우스 제스처', exact: true, pressed: false }).click();
  await draw(page, page.getByRole('heading', { name: '조합', exact: true }));
  await expect(page.getByRole('status').filter({ hasText: '↓→ · 놓으면: 사용량' })).toBeAttached();
  await expect(page).toHaveURL(/\/settings\/gestures$/);
  await page.mouse.up({ button: 'right' }); await expect(page).toHaveURL(url => url.pathname === '/usage');
  await page.goto('/settings/gestures');
  await expect(page.getByRole('button', { name: '매핑 편집 ↓→', exact: true })).toBeAttached();
  await page.getByRole('button', { name: '삭제 ↓→', exact: true }).click();
  await page.getByRole('dialog').getByRole('button', { name: '삭제', exact: true }).click();
  await expect(page.getByRole('button', { name: '매핑 추가', exact: true })).toBeFocused();
});
