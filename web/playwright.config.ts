import { createServer } from 'node:net';
import type { AddressInfo } from 'node:net';
import { defineConfig } from '@playwright/test';
import { chromiumExecutable } from './e2e/chromium';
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
  reporter: 'list',
  use: {
    baseURL,
    browserName: 'chromium',
    launchOptions: { executablePath },
    screenshot: 'only-on-failure',
    trace: 'retain-on-failure',
  },
  webServer: {
    command: `go -C .. run ./cmd/theora uicheck --serve ${fixture}`,
    url: `${baseURL}/static/lang.js`,
    timeout: 180_000,
    reuseExistingServer: false,
  },
});
