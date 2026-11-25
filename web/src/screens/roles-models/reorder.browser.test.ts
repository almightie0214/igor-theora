// @vitest-environment node
import { afterAll, afterEach, beforeAll, expect, it } from 'vitest';
import { mkdir, writeFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import { resolve } from 'node:path';
import { createServer } from 'vite';
import type { ViteDevServer } from 'vite';
import react from '@vitejs/plugin-react';
import { chromium } from 'playwright-core';
import type { Browser, BrowserContext, CDPSession, Page } from 'playwright-core';
import { chromiumExecutable } from '../../../e2e/chromium';

const root = fileURLToPath(new URL('../../../', import.meta.url));
const artifacts = resolve(root, 'test-results/role-reorder');
let server: ViteDevServer, browser: Browser, context: BrowserContext, page: Page, cdp: CDPSession;
let origin = '', messages: string[] = [];
const entry = `
import React, {useSyncExternalStore} from 'react';
import {createRoot} from 'react-dom/client';
import {ConsoleDataProvider, ConsoleStore, ApiClient} from '/src/data';
import {SettingsController} from '/src/screens/settings/SettingsController';
import {SettingsContext} from '/src/screens/settings/contract';
import section from '/src/screens/roles-models/settings';
import {TablePreferences, TablePreferencesProvider} from '/src/parts/table';
import {applyLanguage} from '/src/app/language';
import '/src/styles/tokens.css';
import '/src/screens/settings/settings.css';
applyLanguage({langCode:'ko',languages:[],t:(id,...args)=>id.replace(/\\{(\\d+)\\}/g,(_,n)=>String(args[Number(n)]))});
const role=model=>({provider:'codex',model,effort:'high',service_tier:''});
let data={revision:'r0',roles:{implementer:[role('one'),role('two')],reviewer:[role('three'),role('four')],retro:[],checker:[],librarian:[]},models:{codex:['one','two','three','four'].map(id=>({id,context_tokens:100,reasoning_efforts:['low','high']}))},accounts:[]};
const requests=[];
const api=new ApiClient(async(path,init)=>{
  if(path==='/api/quotas')return Response.json([]);
  if(path==='/api/settings/models')return Response.json({codex:['one','two','three','four'].map(id=>({id,listed:true,provider_tokens:100,reasoning_efforts:['low','high']})),status:{codex:{ok:true}}});
  if(init.method!=='POST')return Response.json(data);
  const body=JSON.parse(init.body); requests.push({path,body});
  const before=data.revision;data={...data,revision:before+'x',roles:{...data.roles,[body.role]:body.entries}};
  return Response.json({previous_revision:before,revision:data.revision,snapshot_revision:data.revision,roles:data.roles});
});
const controller=new SettingsController(api); await controller.refresh();
const store=new ConsoleStore(api);store.base({sources:[{project:'A',current:true,after:0,snapshot:{providers:[{id:'codex',name:'Codex',connected:true}]}}]});store.setVisible(true);
window.rolesFixture={requests,flush:()=>controller.flush(),roles:()=>data.roles};
function Fixture(){const snapshot=useSyncExternalStore(controller.subscribe,controller.getSnapshot);
return <SettingsContext value={{controller,snapshot}}><section.Component/></SettingsContext>}
createRoot(document.getElementById('root')).render(<ConsoleDataProvider store={store}><TablePreferencesProvider preferences={new TablePreferences()}><Fixture/></TablePreferencesProvider></ConsoleDataProvider>);
`;
beforeAll(async () => {
  server = await createServer({ root, configFile: false, cacheDir: resolve(root, 'test-results/role-reorder-vite'),
    server: { host: '127.0.0.1', port: 0 }, plugins: [react(), {
      name: 'role-reorder-fixture', resolveId: id => id === '/role-entry.tsx' ? id : undefined,
      load: id => id === '/role-entry.tsx' ? entry : undefined,
      configureServer(vite) {
        vite.middlewares.use('/favicon.ico', (_req, res) => { res.statusCode = 204; res.end(); });
        vite.middlewares.use('/role-fixture', async (_req, res) => {
          res.setHeader('Content-Type', 'text/html');
          res.end(await vite.transformIndexHtml('/role-fixture', '<html><head><meta name="viewport" content="width=device-width,initial-scale=1"></head><body><div id="root"></div><script type="module" src="/role-entry.tsx"></script></body></html>'));
        });
      },
    }] });
  await server.listen(); origin = server.resolvedUrls!.local[0];
  browser = await chromium.launch({ executablePath: chromiumExecutable(), headless: true, timeout: 0 });
  context = await browser.newContext({ viewport: { width: 1440, height: 900 } });
  context.setDefaultTimeout(0);
  context.setDefaultNavigationTimeout(0);
  page = await context.newPage();
  await context.tracing.start({ screenshots: true, snapshots: true });
  page.on('console', message => messages.push(`${message.type()}: ${message.text()}`));
  page.on('pageerror', error => messages.push(`pageerror: ${error.message}`));
  cdp = await context.newCDPSession(page);
});
// Touch emulation switches this one page between the precise and the coarse pointer layouts.
async function open(coarse: boolean) {
  messages = [];
  await cdp.send('Emulation.setTouchEmulationEnabled', { enabled: coarse, maxTouchPoints: 1 });
  await page.goto(new URL('role-fixture', origin).href);
  await page.getByRole('button', { name: 'one 모델', exact: true }).waitFor();
  expect(await page.evaluate(() => matchMedia('(pointer: coarse)').matches)).toBe(coarse);
}
afterEach(async test => {
  if (test.task.result?.state !== 'fail') return;
  const name = test.task.id.replace(/[^a-z0-9-]/gi, '-');
  await mkdir(artifacts, { recursive: true });
  await page.screenshot({ path: resolve(artifacts, `${name}.png`) });
  await writeFile(resolve(artifacts, `${name}.log`), messages.join('\n'));
});
afterAll(async () => {
  await context?.tracing.stop({ path: resolve(artifacts, 'trace.zip') }).catch(() => undefined);
  await context?.close(); await browser?.close(); await server?.close();
});

type Point = { x: number; y: number };
const row = (key: string) => page.locator(`#roles-card tr[data-key="${key}"]`);
const handles = () => page.locator('#roles-card [data-role-order]');
async function point(key: string, part = 'provider'): Promise<Point> {
  const box = await row(key).locator(part === 'handle' ? '[data-role-order]' : `td[data-column="${part}"]`).boundingBox();
  return { x: box!.x + box!.width / 2, y: box!.y + box!.height / 2 };
}
async function drag(from: Point, path: Point[], coarse = false) {
  if (coarse) {
    await cdp.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [from] });
    for (const point of path) await cdp.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: [point] });
    await cdp.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
  } else {
    await page.mouse.move(from.x, from.y); await page.mouse.down();
    for (const point of path) await page.mouse.move(point.x, point.y, { steps: 3 });
    await page.mouse.up();
  }
  await page.evaluate('window.rolesFixture.flush()');
}
async function savedModels() { return page.evaluate<string[][]>('window.rolesFixture.requests.filter(request=>request.path==="/settings/roles").map(request=>request.body.entries.map(entry=>entry.model))'); }
async function roleWrites() { return page.evaluate<number>('window.rolesFixture.requests.filter(request=>request.path==="/settings/roles").length'); }
const visible = (locator: import('playwright-core').Locator) => locator.evaluate(node => getComputedStyle(node).display !== 'none' && node.getBoundingClientRect().width > 0);
async function noWrites() {
  expect(await savedModels()).toEqual([]);
  expect(messages.filter(message => /^(error|pageerror):/.test(message))).toEqual([]);
}
it('shows no order handle and no handle tab stop on a precise pointer while body drag still reorders', async () => {
  await open(false);
  expect(await visible(handles().first())).toBe(false);
  expect(await page.getByRole('button', { name: '순서 이동' }).count()).toBe(0);
  await drag(await point('implementer:0', 'order'), [await point('implementer:1', 'order')]);
  expect(await savedModels()).toEqual([['two', 'one']]);
});
it('a precise pointer drag starting on the non-control provider cell reorders the chain', async () => {
  await open(false);
  await drag(await point('implementer:0'), [await point('implementer:1')]);
  expect(await savedModels()).toEqual([['two', 'one']]);
});
it.each([
  { name: 'another role', end: async () => point('reviewer:0') },
  { name: 'left of the table', end: async (valid: Point) => ({ x: 1, y: valid.y }) },
  { name: 'below the viewport', end: async (valid: Point) => ({ x: valid.x, y: 890 }) },
])('a precise pointer gesture passing a valid row then ending at $name writes nothing', async ({ end }) => {
  await open(false);
  const from = await point('implementer:0'), valid = await point('implementer:1');
  await drag(from, [valid, await end(valid)]); await noWrites();
  await page.getByRole('button', { name: 'one 모델', exact: true }).click();
  await page.getByRole('listbox').waitFor(); await page.keyboard.press('Escape');
});
it('Escape cancels an active precise pointer reorder and keeps the next gesture usable', async () => {
  await open(false);
  const from = await point('implementer:0'), valid = await point('implementer:1');
  await page.mouse.move(from.x, from.y); await page.mouse.down(); await page.mouse.move(valid.x, valid.y);
  await page.keyboard.press('Escape'); await page.mouse.up(); await page.evaluate('window.rolesFixture.flush()'); await noWrites();
  await drag(from, [valid]); expect(await savedModels()).toEqual([['two', 'one']]);
});
it.each([
  { name: 'model trigger', target: () => row('implementer:0').getByRole('button', { name: 'one 모델' }) },
  { name: 'effort track', target: () => row('implementer:0').locator('.control-slider-track') },
])('a precise pointer drag on the $name never changes the chain', async ({ target }) => {
  await open(false);
  const box = (await target().boundingBox())!;
  await drag({ x: box.x + box.width / 2, y: box.y + box.height / 2 }, [await point('implementer:1')]);
  await page.keyboard.press('Escape');
  for (const chain of await savedModels()) expect(chain).toEqual(['one', 'two']);
});
it('a sorted table rejects precise pointer row drags', async () => {
  await open(false);
  await page.getByRole('grid', { name: '역할별 모델' }).getByRole('button', { name: '모델', exact: true }).click();
  const before = await roleWrites();
  await drag(await point('implementer:0'), [await point('implementer:1')]);
  expect(await roleWrites()).toBe(before);
  expect(messages.filter(message => /^(error|pageerror):/.test(message))).toEqual([]);
});
it('shows a 44px order handle on a touch pointer', async () => {
  await open(true);
  const handle = handles().first();
  expect(await visible(handle)).toBe(true);
  const box = (await handle.boundingBox())!;
  expect([box.width, box.height]).toEqual([44, 44]);
});
it('touch scroll on a row never reorders it, while the touch handle reorders and cancels outside the role', async () => {
  await open(true);
  await drag(await point('implementer:0'), [await point('implementer:1')], true); await noWrites();
  const from = await point('implementer:0', 'handle'), valid = await point('implementer:1', 'handle');
  await drag(from, [valid, await point('reviewer:0', 'handle')], true); await noWrites();
  await drag(from, [valid], true);
  expect(await savedModels()).toEqual([['two', 'one']]);
});
