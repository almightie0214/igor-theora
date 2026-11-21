import { expect, test } from './test';

const taskPath = '/task/theora-uicheck-board/board-states';

test('opens fixture Task log and expands real tool output and model usage with keyboard and click', async ({ page }) => {
  await page.goto(taskPath);
  const detail = page.getByRole('region', { name: 'Task 상세', exact: true });
  await expect(detail.getByRole('tab', { name: '로그', exact: true })).toHaveAttribute('aria-selected', 'true');
  const log = detail.getByRole('region', { name: '로그', exact: true });
  await expect(log).toContainText('구현자');
  await expect(log).toContainText('검토자');
  const read = log.getByRole('button', { name: /읽기.*cmd\/theora\/console\.css/ });
  await expect(read).toHaveAttribute('aria-expanded', 'false');
  await read.focus(); await page.keyboard.press('Enter');
  await expect(read).toHaveAttribute('aria-expanded', 'true');
  const body = log.getByText(/\.task-table td/);
  await expect(body).toBeVisible(); await body.click();
  await expect(read).toHaveAttribute('aria-expanded', 'true');
  await read.focus(); await page.keyboard.press('Space');
  await expect(read).toHaveAttribute('aria-expanded', 'false');
  await log.getByRole('button', { name: /모델.*입력 18k/ }).click();
  await expect(log.getByText(/캐시 읽기 12,000/)).toBeVisible();
  const raw = detail.getByRole('button', { name: '원본 보기', exact: true });
  await raw.click(); await expect(raw).toHaveAttribute('aria-pressed', 'true');
  await expect(log).toContainText('implement');
  await raw.click(); await expect(raw).toHaveAttribute('aria-pressed', 'false');
  await expect(read).toBeVisible();
});

test('run address overrides tab and expands the selected fixture run', async ({ page }) => {
  await page.goto(taskPath);
  const log = page.getByRole('region', { name: '로그', exact: true });
  const section = log.locator('section[data-run]').first();
  await expect(section).toBeVisible();
  const run = await section.getAttribute('data-run');
  if (!run) throw new Error('Fixture did not return a run');
  await page.goto(`${taskPath}?run=${run}&tab=task`);
  await expect(page.getByRole('tab', { name: '로그', exact: true })).toHaveAttribute('aria-selected', 'true');
  const target = log.locator(`section[data-run="${run}"]`);
  await expect(target.getByRole('button', { name: /읽기.*cmd\/theora\/console\.css/ })).toHaveAttribute('aria-expanded', 'true');
  await expect(target.getByText(/\.task-table td/)).toBeVisible();
});
