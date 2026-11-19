// @vitest-environment node
import { afterAll, afterEach, beforeAll, beforeEach, expect, it } from 'vitest';
import { mkdir, writeFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import { resolve } from 'node:path';
import { createServer } from 'vite';
import type { ViteDevServer } from 'vite';
import react from '@vitejs/plugin-react';
import { chromium } from 'playwright-core';
import type { Browser, BrowserContext, Page } from 'playwright-core';
import { chromiumExecutable } from '../../../e2e/chromium';

const root = fileURLToPath(new URL('../../../', import.meta.url));
const artifacts = resolve(root, 'test-results/role-reorder');
let server: ViteDevServer, browser: Browser, context: BrowserContext, page: Page;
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
  browser = await chromium.launch({ executablePath: chromiumExecutable(), headless: true });
}, 30000);
beforeEach(async () => {
  messages = [];
  context = await browser.newContext({ viewport: { width: 1440, height: 900 }, hasTouch: true });
  // Keep mouse a precise input; touch events still exercise the handle-only start rule.
  await context.addInitScript(() => {
    const media = window.matchMedia.bind(window);
    window.matchMedia = query => query.includes('pointer: coarse') || query.includes('hover: none') ? media('(min-width: 99999px)') : media(query);
  });
  await context.tracing.start({ screenshots: true, snapshots: true }); page = await context.newPage();
  page.on('console', message => messages.push(`${message.type()}: ${message.text()}`));
  page.on('pageerror', error => messages.push(`pageerror: ${error.message}`));
  await page.goto(new URL('role-fixture', origin).href);
  await page.getByRole('button', { name: 'one 모델', exact: true }).waitFor();
});
afterEach(async test => {
  const failed = test.task.result?.state === 'fail', name = test.task.id.replace(/[^a-z0-9-]/gi, '-');
  if (failed) {
    await mkdir(artifacts, { recursive: true });
    await page.screenshot({ path: resolve(artifacts, `${name}.png`) });
    await writeFile(resolve(artifacts, `${name}.log`), messages.join('\n'));
  }
  await context?.tracing.stop(failed ? { path: resolve(artifacts, `${name}.zip`) } : {}); await context?.close();
});
afterAll(async () => { await browser?.close(); await server?.close(); });

type Point = { x: number; y: number };
const row = (key: string) => page.locator(`#roles-card tr[data-key="${key}"]`);
async function point(key: string, part = 'provider'): Promise<Point> {
  const box = await row(key).locator(part === 'handle' ? '[data-role-order]' : `td[data-column="${part}"]`).boundingBox();
  return { x: box!.x + box!.width / 2, y: box!.y + box!.height / 2 };
}
async function drag(from: Point, path: Point[], touch = false) {
  if (touch) {
    const cdp = await context.newCDPSession(page);
    await cdp.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [from] });
    for (const point of path) await cdp.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: [point] });
    await cdp.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] }); await cdp.detach();
  } else {
    await page.mouse.move(from.x, from.y); await page.mouse.down();
    for (const point of path) await page.mouse.move(point.x, point.y, { steps: 3 });
    await page.mouse.up();
  }
  await page.evaluate('window.rolesFixture.flush()');
}
async function savedModels() { return page.evaluate<string[][]>('window.rolesFixture.requests.map(request=>request.body.entries.map(entry=>entry.model))'); }
async function noWrites() {
  expect(await savedModels()).toEqual([]);
  expect(messages.filter(message => /^(error|pageerror):/.test(message))).toEqual([]);
}
it.each(['order', 'provider'])('precise pointer can start on the non-control %s cell of a role row', async part => {
  await drag(await point('implementer:0', part), [await point('implementer:1', part)]);
  expect(await savedModels()).toEqual([['two', 'one']]);
});
it.each(['other-role', 'outside-x', 'outside-y'])('a handle passing a valid row then ending at %s cancels instead of saving its last valid target', async destination => {
  const from = await point('implementer:0', 'handle'), valid = await point('implementer:1', 'handle');
  const end = destination === 'other-role' ? await point('reviewer:0', 'handle')
    : destination === 'outside-x' ? { x: 1, y: valid.y } : { x: valid.x, y: 890 };
  await drag(from, [valid, end]); await noWrites();
  await page.getByRole('button', { name: 'one 모델', exact: true }).click();
  await page.getByRole('listbox').waitFor(); await page.keyboard.press('Escape');
});
it('controls cannot start a row drag and sorted rows reject both body and handle drags', async () => {
  const button = await row('implementer:0').getByRole('button', { name: 'one 모델' }).boundingBox();
  await drag({ x: button!.x + button!.width / 2, y: button!.y + button!.height / 2 }, [await point('implementer:1')]);
  await page.keyboard.press('Escape'); await noWrites();
  await page.getByRole('grid', { name: '역할별 모델' }).getByRole('button', { name: '모델', exact: true }).click();
  await drag(await point('implementer:0'), [await point('implementer:1')]);
  await drag(await point('implementer:0', 'handle'), [await point('implementer:1', 'handle')]); await noWrites();
});
it('a gesture on the effort track may edit effort but never changes chain order', async () => {
  const track = await row('implementer:0').locator('.control-slider-track').boundingBox();
  await drag({ x: track!.x + track!.width / 2, y: track!.y + track!.height / 2 }, [await point('implementer:1')]);
  for (const chain of await savedModels()) expect(chain).toEqual(['one', 'two']);
});
it('Escape cancels an active pointer reorder and leaves the next gesture usable', async () => {
  const from = await point('implementer:0', 'handle'), to = await point('implementer:1', 'handle');
  await page.mouse.move(from.x, from.y); await page.mouse.down(); await page.mouse.move(to.x, to.y);
  await page.keyboard.press('Escape'); await page.mouse.up(); await page.evaluate('window.rolesFixture.flush()'); await noWrites();
  await drag(from, [to]); expect(await savedModels()).toEqual([['two', 'one']]);
});
it('touch scroll on a row never reorders it, while the touch handle can reorder', async () => {
  await drag(await point('implementer:0'), [await point('implementer:1')], true); await noWrites();
  await drag(await point('implementer:0', 'handle'), [await point('implementer:1', 'handle')], true);
  expect(await savedModels()).toEqual([['two', 'one']]);
});
