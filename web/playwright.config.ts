import { createServer } from 'node:net';
import type { AddressInfo } from 'node:net';
import { defineConfig } from '@playwright/test';
import { chromiumExecutable } from './e2e/chromium.ts';
import { loopback } from './fixture-proxy.ts';

function reservePort(): Promise<number> {
  const server = createServer();
  return new Promise<number>((resolve, reject) => {
    server.once('error', reject);
    server.listen(0, loopback, () => resolve((server.address() as AddressInfo).port));
  }).finally(() => server.close());
}

// Worker processes must connect to the parent's server, not allocate a new port.
async function testPort(): Promise<number> {
  const fixture = Number(process.env.THEORA_E2E_FIXTURE_PORT);
  if (Number.isInteger(fixture) && fixture > 0 && fixture <= 65535) return fixture;
  const port = await reservePort();
  process.env.THEORA_E2E_FIXTURE_PORT = String(port);
  return port;
}

const executablePath = chromiumExecutable();
const fixture = await testPort();
const baseURL = `http://${loopback}:${fixture}`;

export default defineConfig({
  testDir: './e2e',
  reporter: [
    ['list'],
    ['junit', { outputFile: 'test-results/junit/e2e.xml' }],
    ['./scripts/gate.mjs', { junitFile: 'test-results/junit/e2e.xml' }],
  ],
  timeout: 0,
  expect: { timeout: 0 },
  globalSetup: './e2e/global-setup.ts',
  use: {
    baseURL,
    browserName: 'chromium',
    launchOptions: { executablePath, timeout: 0 },
    screenshot: 'only-on-failure',
    trace: 'retain-on-failure',
  },
});
