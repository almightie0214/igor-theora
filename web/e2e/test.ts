import { test as base } from '@playwright/test';
import type { Page } from '@playwright/test';

export const test = base.extend<{ browserConsole: void }>({
  browserConsole: [async ({ context }, use, info) => {
    const lines: string[] = [];
    const observe = (page: Page) => {
      page.on('console', message => lines.push(`[${message.type()}] ${message.text()}`));
      page.on('pageerror', error => lines.push(error.stack ?? error.message));
    };
    context.on('page', observe);
    for (const page of context.pages()) observe(page);
    await use();
    if (info.status !== info.expectedStatus) {
      const body = lines.join('\n');
      console.error(body || '(no browser console output)');
      await info.attach('browser-console', { body, contentType: 'text/plain' });
    }
    context.off('page', observe);
  }, { auto: true }],
});

export { expect } from '@playwright/test';
