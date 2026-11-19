import { expect, test } from './test';
import type { Page, TestInfo } from '@playwright/test';

async function recordProjects(page: Page, info: TestInfo, phase: string) {
  const options = await page.getByRole('option').evaluateAll(nodes => nodes.map(node => ({
    key: node.getAttribute('data-key'), name: node.textContent, focused: node === document.activeElement,
  })));
  const body = JSON.stringify(options);
  console.info(phase, body);
  await info.attach(phase, { body, contentType: 'application/json' });
}
async function endProject(page: Page, info: TestInfo, phase: string) {
  const options = page.getByRole('option');
  // The registry arrives after the initial "all projects" option. Wait for its
  // fixture project and opening focus before exercising End, not for a timer.
  await expect(options.nth(1)).toBeVisible();
  await expect(page.getByRole('option', { selected: true })).toBeFocused();
  await recordProjects(page, info, `${phase}-before-End`);
  await page.keyboard.press('End');
  await expect(options.last()).toBeFocused();
  const name = await options.last().textContent(); expect(name).toBeTruthy();
  await recordProjects(page, info, `${phase}-before-resize`);
  return page.getByRole('option', { name: name!, exact: true });
}

test('header language menu supports keyboard navigation, dismissal and folded focus return', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 }); await page.goto('/tasks');
  const language = page.getByRole('button', { name: '언어', exact: true });
  await language.focus(); await page.keyboard.press('Enter');
  await expect(page.getByRole('menuitemradio', { name: '한국어' })).toBeFocused();
  await page.keyboard.press('End'); await expect(page.getByRole('menuitemradio', { name: '繁體中文' })).toBeFocused();
  await page.keyboard.press('Escape'); await expect(language).toBeFocused();
  await expect(page.getByRole('menu', { name: '언어', exact: true })).toHaveCount(0);
  await language.click(); await page.keyboard.press('End'); await page.setViewportSize({ width: 1000, height: 900 });
  await expect(page.getByRole('menuitemradio', { name: '繁體中文' })).toBeFocused();
  await page.keyboard.press('Escape'); await expect(language).toBeFocused();
  const tools = page.getByRole('dialog', { name: '도구 더 보기' }); await expect(tools).toBeVisible();
  await page.keyboard.press('Escape'); await page.keyboard.press('Escape');
  await expect(page.getByRole('button', { name: '도구 더 보기' })).toBeFocused();
  await page.setViewportSize({ width: 390, height: 844 });
  await page.getByRole('button', { name: '도구 더 보기' }).click();
  await language.click(); await page.keyboard.press('Home'); await expect(page.getByRole('menuitemradio', { name: '한국어' })).toBeFocused();
  await page.keyboard.press('Escape'); await expect(language).toBeFocused(); await expect(tools).toBeVisible();
});
test('header keeps project options and returns focus when phone host moves to the 770px tablet bar', async ({ page }, info) => {
  await page.setViewportSize({ width: 390, height: 844 }); await page.goto('/tasks');
  await page.getByRole('button', { name: '도구 더 보기' }).click();
  const project = page.getByRole('button', { name: /프로젝트$/ });
  await project.click();
  const phoneChoice = await endProject(page, info, 'phone');
  await page.setViewportSize({ width: 770, height: 900 });
  await recordProjects(page, info, 'phone-to-tablet-after-resize');
  await expect(phoneChoice).toBeFocused();
  await page.keyboard.press('Escape'); await expect(project).toBeFocused();
  await expect(page.getByRole('dialog', { name: '도구 더 보기' })).toHaveCount(0);
  await project.click();
  const tabletChoice = await endProject(page, info, 'tablet');
  await page.setViewportSize({ width: 390, height: 844 });
  await recordProjects(page, info, 'tablet-to-phone-after-resize');
  await expect(tabletChoice).toBeFocused(); await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog', { name: '도구 더 보기' })).toBeVisible(); await expect(project).toBeFocused();
  await page.keyboard.press('Escape'); await expect(page.getByRole('button', { name: '도구 더 보기' })).toBeFocused();
});
