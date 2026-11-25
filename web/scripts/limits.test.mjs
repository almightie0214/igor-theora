import assert from 'node:assert/strict';
import test from 'node:test';
import { resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { createVitest } from 'vitest/node';

const webDir = resolve(fileURLToPath(new URL('..', import.meta.url)));

test('vitest disables test and hook timeouts', async () => {
  const vitest = await createVitest('test', { root: webDir }, { configLoader: 'native' });
  try {
    assert.equal(vitest.config.testTimeout, 0);
    assert.equal(vitest.config.hookTimeout, 0);
  } finally {
    await vitest.close();
  }
});

test('playwright disables test, expect, action, navigation and global timeouts', async () => {
  const { default: config } = await import(new URL('../playwright.config.ts', import.meta.url).href);
  assert.equal(config.timeout, 0);
  assert.equal(config.expect?.timeout, 0);
  assert.ok(config.globalTimeout === undefined || config.globalTimeout === 0);
  assert.ok(config.use?.actionTimeout === undefined || config.use.actionTimeout === 0);
  assert.ok(config.use?.navigationTimeout === undefined || config.use.navigationTimeout === 0);
  assert.equal(config.use?.launchOptions?.timeout, 0);
  assert.equal(config.webServer, undefined);
});
