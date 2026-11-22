import type { Page } from '@playwright/test';
import { cpus, platform, release } from 'node:os';
import { writeFile } from 'node:fs/promises';
import { expect, test } from './test';

const tasks = Array.from({ length: 200 }, (_, index) => ({ id: 'task-' + index, goal: 'measure', seq: index + 1,
  goal_seq: 1, goal_title: 'Measurement Goal', title: 'Task ' + index, project: 'measure',
  status: index === 0 ? 'running' : index === 1 ? 'paused' : 'ready', execution: { active: index === 0 } }));
const snapshot = { project: { id: 'measure', name: 'Measurement', prefix: 'ME' }, tasks, graph_tasks: [], goals: [],
  execution: { available: false, generation: 1 } };

async function measure(page: Page, origin: string, legacy: boolean) {
  page.on('pageerror', error => console.error(error.message));
  page.on('console', message => { if (message.type() === 'error') console.error(message.text()); });
  const cdp = await page.context().newCDPSession(page);
  await cdp.send('Emulation.setCPUThrottlingRate', { rate: 4 });
  let send!: (index: number) => void;
  let packet = new Promise<number>(resolve => { send = resolve; });
  let connections = 0;
  const seed = await (await page.request.get(`${origin}/api/snapshot`)).json() as Record<string, unknown>;
  const boardSnapshot = { ...seed, ...snapshot };
  await page.route('**/api/projects', route => route.fulfill({ json: { projects: [{ id: 'measure', name: 'Measurement' }] } }));
  await page.route('**/events*', async route => {
    if (++connections === 1) {
      await route.fulfill({ contentType: 'text/event-stream', body: `retry: 20\nevent: base\ndata: ${JSON.stringify({ sources: [{ project: 'measure', current: true, after: 1, snapshot: boardSnapshot }] })}\n\n` });
      return;
    }
    const index = await packet;
    packet = new Promise<number>(resolve => { send = resolve; });
    await route.fulfill({ contentType: 'text/event-stream', body: `retry: 20\nevent: rows\ndata: ${JSON.stringify({ source: 'measure', tasks: [{ ...tasks[199], title: 'Measured update ' + index }] })}\n\n` });
  });
  await page.addInitScript(() => {
    const Native = window.EventSource;
    window.EventSource = class extends Native {
      constructor(url: string | URL, options?: EventSourceInit) {
        super(url, options); this.addEventListener('rows', () => performance.mark('parity-rows-start'));
      }
    };
  });
  await page.goto(`${origin}/tasks?view=status`);
  await expect(page.locator(legacy ? 'tr[data-task]' : '[data-board-key]')).toHaveCount(200);
  const samples: number[] = [];
  for (let index = 0; index < 5; index++) {
    const measured = await page.evaluateHandle(({ index, legacy }) => ({ done: new Promise<number>(resolve => {
      const root = document.querySelector(legacy ? '#content' : '.board-content')!;
      const observer = new MutationObserver(() => {
        if (!root.textContent?.includes('Measured update ' + index)) return;
        observer.disconnect(); requestAnimationFrame(() => {
          const entry = performance.measure('parity-rows-frame', 'parity-rows-start');
          resolve(entry.duration);
        });
      });
      observer.observe(root, { subtree: true, childList: true, characterData: true });
    }) }), { index, legacy });
    send(index);
    samples.push(await measured.evaluate(value => value.done));
    await measured.dispose();
  }
  await cdp.detach();
  return { samplesMs: samples, medianMs: [...samples].sort((a, b) => a - b)[2] };
}

test('compares native rows rendering for 200 Tasks on legacy and React under identical mobile 4x CPU conditions', async ({ browser, baseURL }, info) => {
  test.setTimeout(120000);
  const fixturePort = Number(process.env.THEORA_E2E_FIXTURE_PORT);
  if (!fixturePort) throw new Error('Missing isolated fixture port');
  const context = await browser.newContext({ viewport: { width: 390, height: 844 }, hasTouch: true });
  try {
    const legacyPage = await context.newPage();
    const legacy = await measure(legacyPage, `http://127.0.0.1:${fixturePort}`, true);
    await legacyPage.close();
    const reactPage = await context.newPage();
    const react = await measure(reactPage, baseURL!, false);
    const ratio = react.medianMs / legacy.medianMs;
    const report = { legacy, react, ratio, tasks: 200, changed: 1, cpuThrottle: 4, viewport: '390x844', hasTouch: true,
      browser: browser.version(), platform: platform(), release: release(), cpu: cpus()[0].model,
      boundary: 'native rows dispatch to next animation frame after committed DOM mutation; five identical title changes; median' };
    console.log('PARITY_PERFORMANCE ' + JSON.stringify(report));
    const path = info.outputPath('parity-performance.json');
    await writeFile(path, JSON.stringify(report, null, 2));
    await info.attach('parity-performance', { path, contentType: 'application/json' });
    expect(ratio).toBeLessThanOrEqual(2);
  } finally { await context.close(); }
});
