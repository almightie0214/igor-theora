import { createServer } from 'node:net';
import type { AddressInfo } from 'node:net';
import { defineConfig } from '@playwright/test';
import { chromiumExecutable } from './e2e/chromium';
import { loopback } from './fixture-proxy.ts';

function reservePorts(): Promise<[number, number]> {
  const servers = [createServer(), createServer()];
  return Promise.all(servers.map(server => new Promise<number>((resolve, reject) => {
    server.once('error', reject);
    server.listen(0, loopback, () => resolve((server.address() as AddressInfo).port));
  }))).then(([fixture, preview]): [number, number] => [fixture, preview])
    .finally(() => servers.forEach(server => server.close()));
}

// Worker processes must connect to the parent's servers, not allocate new ports.
async function testPorts(): Promise<[number, number]> {
  const fixture = Number(process.env.THEORA_E2E_FIXTURE_PORT);
  const preview = Number(process.env.THEORA_E2E_PREVIEW_PORT);
  if ([fixture, preview].every(port => Number.isInteger(port) && port > 0 && port <= 65535)) return [fixture, preview];
  const ports = await reservePorts();
  process.env.THEORA_E2E_FIXTURE_PORT = String(ports[0]);
  process.env.THEORA_E2E_PREVIEW_PORT = String(ports[1]);
  return ports;
}

const executablePath = chromiumExecutable();
const [fixture, preview] = await testPorts();
const baseURL = `http://${loopback}:${preview}`;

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
  webServer: [
    {
      command: `go -C .. run ./cmd/theora uicheck --serve ${fixture}`,
      url: `http://${loopback}:${fixture}/static/lang.js`,
      timeout: 180_000,
      reuseExistingServer: false,
    },
    {
      command: `npm run preview -- --port ${preview}`,
      url: baseURL,
      env: { THEORA_FIXTURE_PORT: String(fixture) },
      reuseExistingServer: false,
    },
  ],
});
