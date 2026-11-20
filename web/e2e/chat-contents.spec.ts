import { expect, test } from './test';

test('opens chat menu, validates scope against fixture server, restores focus, and moves reading into phone menu', async ({ page }) => {
  await page.setViewportSize({ width: 1200, height: 800 });
  await page.goto('/design/1');

  const conversation = page.getByRole('region', { name: 'Goal 대화', exact: true });
  await expect(conversation).toBeVisible();
  await expect(conversation).toContainText('누적 사용량');

  // Keyboard open + Escape restores focus to the chat menu trigger.
  const menuButton = conversation.getByRole('button', { name: '대화 메뉴', exact: true });
  await menuButton.focus();
  await page.keyboard.press('Enter');
  const menu = page.getByRole('menu', { name: '대화 메뉴', exact: true });
  await expect(menu).toBeVisible();
  await expect(menu.getByRole('menuitem')).toHaveText(['설정', '압축', '초기화', '삭제']);
  await page.keyboard.press('Escape');
  await expect(menu).toBeHidden();
  await expect(menuButton).toBeFocused();

  // Scope dialog submits to the real fixture server, retains rejected input on 400, and restores focus on cancel.
  await menuButton.click();
  await page.getByRole('menuitem', { name: '설정', exact: true }).click();
  const scopeDialog = page.getByRole('dialog', { name: '대화 설정', exact: true });
  await expect(scopeDialog).toBeVisible();
  const folders = scopeDialog.getByRole('textbox', { name: '작업 폴더 (한 줄에 하나)', exact: true });
  await expect(folders).not.toHaveValue('');
  await folders.fill('relative/invalid-folder');
  await scopeDialog.getByRole('button', { name: '저장', exact: true }).click();
  await expect(scopeDialog.getByRole('alert')).toBeVisible();
  await expect(folders).toHaveValue('relative/invalid-folder');
  await scopeDialog.getByRole('button', { name: '취소', exact: true }).click();
  await expect(scopeDialog).toBeHidden();
  await expect(menuButton).toBeFocused();

  // Reset confirmation dialog opens and cancels cleanly via Escape.
  await menuButton.click();
  await page.getByRole('menuitem', { name: '초기화', exact: true }).click();
  const resetDialog = page.getByRole('dialog', { name: '대화 초기화', exact: true });
  await expect(resetDialog).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(resetDialog).toBeHidden();
  await expect(menuButton).toBeFocused();

  // Phone layout moves cumulative usage from the header bar into the chat menu reading block.
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(conversation).not.toContainText('누적 사용량');
  await menuButton.click();
  await expect(page.getByText(/누적 사용량 · 입력/)).toBeVisible();
  await page.keyboard.press('Escape');
});

test('reads drafts across Design/Task/JSON tabs, sorts design-tasks table, and links registered Goals', async ({ page }) => {
  await page.route('**/api/design/1*', async route => {
    const response = await route.fetch();
    const data = await response.json() as Record<string, unknown>;
    data.drafts = [
      {
        id: 'registered-draft',
        title: '이미 등록된 초안',
        revision: 1,
        ready: false,
        goal_id: 'theora-uicheck-board',
        body: { summary: '숨겨야 할 요약', design: '숨김' },
      },
      {
        id: 'active-draft',
        title: '대화 내용 읽기 초안',
        revision: 3,
        ready: true,
        body: {
          summary: '초안 요약 확인용 문구',
          design: '## 설계 개요\n\n초안 설계 본문입니다.',
          tasks: [
            { id: 'task-b', title: '둘째 작업', deps: ['task-a'], touches: ['web/b.ts'], spec: '둘째 작업 명세' },
            { id: 'task-a', title: '첫째 작업', deps: [], touches: ['web/a.ts'], spec: '첫째 작업 명세' },
          ],
        },
      },
    ];
    await route.fulfill({ response, json: data });
  });

  await page.setViewportSize({ width: 1200, height: 800 });
  await page.goto('/design/1');

  const conversation = page.getByRole('region', { name: 'Goal 대화', exact: true });
  const goalLink = conversation.getByRole('link', { name: 'Goal theora-uicheck-board 확인', exact: true });
  await expect(goalLink).toBeVisible();
  await expect(goalLink).toHaveAttribute('href', /\/goal\/theora-uicheck-board/);

  const draftPane = page.getByRole('region', { name: '초안', exact: true });
  await expect(draftPane).toContainText('초안 요약 확인용 문구');
  await expect(draftPane).not.toContainText('숨겨야 할 요약');

  await draftPane.getByRole('button', { name: '초안 전체 보기', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: '초안 전체 보기', exact: true });
  await expect(dialog).toBeVisible();
  await expect(dialog).toContainText('초안 설계 본문입니다.');

  await dialog.getByRole('tab', { name: 'Task', exact: true }).click();
  const grid = dialog.getByRole('grid', { name: '설계 초안 Task', exact: true });
  await expect(grid).toBeVisible();
  await grid.getByRole('button', { name: 'id', exact: true }).click();
  await expect(grid.getByRole('row').nth(1)).toContainText('task-a');
  await dialog.locator('summary', { hasText: 'task-a · 첫째 작업' }).click();
  await expect(dialog).toContainText('첫째 작업 명세');

  await dialog.getByRole('tab', { name: 'JSON', exact: true }).click();
  await expect(dialog.getByRole('tabpanel', { name: 'JSON', exact: true }).locator('pre')).toContainText('"summary": "초안 요약 확인용 문구"');

  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
});
