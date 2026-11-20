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
const artifacts = resolve(root, 'test-results/chat-models');
let server: ViteDevServer, browser: Browser, context: BrowserContext, page: Page;
let origin = '', consoleMessages: string[] = [];

// Real rendered controls and overflowing content. Only media and server data are
// injected; native layout, top layer, focus, scroll anchoring and Aria are not replaced.
const entry = `
import React, {useLayoutEffect, useRef, useState} from 'react';
import {createRoot} from 'react-dom/client';
import {ChatModelPicker, useChatModelState} from '/src/screens/chat-models/index';
import {ConsoleDataProvider} from '/src/data/context';
import {ConsoleStore} from '/src/data/store';
import {ApiClient} from '/src/data/api';
import {useViewport} from '/src/shell/environment';
import {applyLanguage} from '/src/app/language';
import '/src/styles/tokens.css';
import '/src/parts/controls/controls.css';
applyLanguage({langCode:'ko',languages:[],t:(id,...args)=>id.replace(/\\{(\\d+)\\}/g,(_,n)=>String(args[Number(n)]))});
let touch=false; const media=new EventTarget(), realMedia=window.matchMedia.bind(window);
Object.defineProperty(media,'matches',{get:()=>touch});
window.matchMedia=query=>query.includes('pointer: coarse')?media:realMedia(query);
window.modelFixture={mode(value){touch=value;media.dispatchEvent(new Event('change'))},requests:[]};
const selected={provider:'codex',model:'Beta',effort:'high'};
function settings(levels=['low','high'], failure='') {
  return {roles:{reviewer:[selected]},models:{
    codex:Array.from({length:80},(_,i)=>({id:i?'model-'+String(i).padStart(2,'0'):'Beta',reasoning_efforts:levels,
      service_tiers:[{id:'priority'}],context_tokens:12000,capability_lookup_failed:failure==='lookup'})),
    status:failure==='status'?{codex:{ok:false}}:undefined}};
}
const store=new ConsoleStore(new ApiClient(async(path,init)=>{
  const body=JSON.parse(init.body);window.modelFixture.requests.push({path,body});
  return new Response(JSON.stringify({model:body.model}));
}));
function Fixture(){
  useViewport();const [config,setConfig]=useState(()=>settings());
  const inputRef=useRef(null),composeRef=useRef(null),conversationRef=useRef(null);
  const state=useChatModelState({chat:7,source:'A',settings:config,room:{model:selected}});
  useLayoutEffect(()=>{window.modelFixture.capability=(levels,failure)=>setConfig(settings(levels,failure))},[]);
  return <div className="console-shell"><div ref={conversationRef} className="fixture-conversation">
    <button>바깥</button><div ref={composeRef} className="fixture-compose"><textarea ref={inputRef} aria-label="작성" defaultValue="미전송 초안"/>
      <ChatModelPicker state={state} settings={config} providers={[{id:'codex',name:'OpenAI',connected:true}]} scope="A/7" visible
        composeRef={composeRef} inputRef={inputRef} conversationRef={conversationRef}/>
    </div></div><nav className="shell-bottom-nav">탐색</nav></div>;
}
createRoot(document.getElementById('root')).render(<ConsoleDataProvider store={store}><Fixture/></ConsoleDataProvider>);
`;
const style = `body{margin:0;background:var(--bg);color:var(--text);font:13px system-ui}
.console-shell{height:100dvh;display:flex;flex-direction:column}.fixture-conversation{position:relative;flex:1;min-height:0;margin:40px 16px 0}
.fixture-compose{position:absolute;bottom:0;left:20px;right:20px;border:1px solid var(--line-strong);padding:8px;display:flex;align-items:end;gap:8px;box-sizing:border-box;overflow:auto}
textarea{flex:1;min-width:0}.shell-bottom-nav{height:56px;flex:none}`;

beforeAll(async () => {
  server = await createServer({ root, configFile: false, cacheDir: resolve(root, 'test-results/model-vite'),
    server: { host: '127.0.0.1', port: 0 }, plugins: [react(), {
      name: 'model-continuity-fixture',
      resolveId: id => id === '/model-entry.tsx' ? id : undefined,
      load: id => id === '/model-entry.tsx' ? entry : undefined,
      configureServer(vite) {
        vite.middlewares.use('/favicon.ico', (_req, res) => { res.statusCode = 204; res.end(); });
        vite.middlewares.use('/model-fixture', async (_req, res) => {
          res.setHeader('Content-Type', 'text/html');
          res.end(await vite.transformIndexHtml('/model-fixture', `<html><head><meta name="viewport" content="width=device-width,initial-scale=1"><style>${style}</style></head>
            <body><div id="root"></div><script type="module" src="/model-entry.tsx"></script></body></html>`));
        });
      },
    }] });
  await server.listen();
  origin = server.resolvedUrls!.local[0];
  browser = await chromium.launch({ executablePath: chromiumExecutable(), headless: true });
}, 30000);
beforeEach(async () => {
  consoleMessages = [];
  context = await browser.newContext({ viewport: { width: 1200, height: 900 } });
  await context.tracing.start({ screenshots: true, snapshots: true });
  page = await context.newPage();
  page.on('console', message => consoleMessages.push(`${message.type()}: ${message.text()}`));
  page.on('pageerror', error => consoleMessages.push(`pageerror: ${error.message}`));
  await page.goto(new URL('model-fixture', origin).href);
  await page.locator('.chat-model-trigger').click();
  await page.locator('.chat-model-name-trigger').click();
  await page.getByRole('option', { name: 'codex / model-79', exact: true }).waitFor();
});
afterEach(async test => {
  const failed = test.task.result?.state === 'fail';
  const name = test.task.id.replace(/[^a-z0-9-]/gi, '-');
  if (failed) {
    await mkdir(artifacts, { recursive: true });
    await page.screenshot({ path: resolve(artifacts, `${name}.png`) });
    await writeFile(resolve(artifacts, `${name}.log`), consoleMessages.join('\n'));
  }
  await context?.tracing.stop(failed ? { path: resolve(artifacts, `${name}.zip`) } : {});
  await context?.close();
});
afterAll(async () => { await browser?.close(); await server?.close(); });

async function docked(value: boolean) {
  await page.evaluate(touch => {
    (window as unknown as { modelFixture: { mode: (value: boolean) => void } }).modelFixture.mode(touch);
  }, value);
}
function readableMode(touch: boolean) {
  const surface = document.querySelector<HTMLElement>('.chat-model-surface');
  if (!surface) return false;
  const pc = !touch && !matchMedia('(width < 689px)').matches;
  if (surface.hasAttribute('data-docked') !== touch || surface.hasAttribute('data-pc') !== pc) return false;
  const rows = [...surface.querySelectorAll<HTMLElement>('[role=option]')];
  const scrollOwner = () => {
    let owner = rows[0]?.parentElement;
    while (owner) {
      if (['auto', 'scroll'].includes(getComputedStyle(owner).overflowY) && owner.scrollHeight > owner.clientHeight) return owner;
      owner = owner.parentElement;
    }
    return null;
  };
  const owner = scrollOwner();
  if (!owner) return false;
  const viewport = owner.getBoundingClientRect();
  const row = rows.find(node => {
    const rect = node.getBoundingClientRect();
    if (rect.top < viewport.top || rect.bottom > viewport.bottom) return false;
    const x = rect.x + rect.width / 2;
    return node.contains(document.elementFromPoint(x, rect.top + 1))
      && node.contains(document.elementFromPoint(x, rect.bottom - 1));
  });
  const header = row?.closest('[role=group]')?.querySelector<HTMLElement>('.chat-model-provider');
  if (!row || !header) return false;
  return { owner, id: row.getAttribute('aria-label'), offset: row.getBoundingClientRect().top - header.getBoundingClientRect().bottom };
}
async function reading(scroll?: number, touch = false) {
  const ready = await page.waitForFunction(readableMode, touch, { timeout: 2000 });
  try {
    if (scroll !== undefined) await ready.evaluate((state, top) => {
      if (!state || !state.owner.isConnected) throw new Error('Ready model scroll owner was detached');
      state.owner.scrollTop = top;
    }, scroll);
  } finally { await ready.dispose(); }
  const observed = await page.waitForFunction(readableMode, touch, { timeout: 2000 });
  try {
    return await observed.evaluate(state => {
      if (!state) throw new Error('No readable model row after surface preparation');
      return { id: state.id, offset: state.offset };
    });
  } finally { await observed.dispose(); }
}

async function expectNoSideEffects() {
  const errors = consoleMessages.filter(message => message.startsWith('pageerror:') || message.startsWith('error:'));
  expect(errors).toEqual([]);
  expect(await page.evaluate(() => (window as unknown as { modelFixture: { requests: unknown[] } }).modelFixture.requests.length)).toBe(0);
}

it.each([1200, 550])('overflow 목록의 정밀 포인터 %s → 터치 → 정밀 포인터 읽기 위치를 양방향 인계한다', async width => {
  await page.setViewportSize({ width, height: 900 });
  const before = await reading(600);
  expect(before.id).not.toBe('codex / Beta');
  await docked(true);
  const touch = await reading(undefined, true);
  expect(touch.id).toBe(before.id);
  expect(Math.abs(touch.offset - before.offset)).toBeLessThan(1);
  const next = await reading(1050, true);
  await docked(false);
  const after = await reading();
  expect(after.id).toBe(next.id);
  expect(Math.abs(after.offset - next.offset)).toBeLessThan(1);
  expect(await page.getByRole('textbox', { name: '작성' }).inputValue()).toBe('미전송 초안');
  await expectNoSideEffects();
});

it.each(['range', 'fast'])('능력 조회 실패가 포커스된 %s를 제거해도 실제 브라우저 포커스를 모델명으로 인계한다', async control => {
  const focused = control === 'range' ? page.getByRole('slider') : page.locator('.chat-model-fast');
  await focused.focus();
  await page.evaluate(() => {
    (window as unknown as { modelFixture: { capability: (levels: string[], failure: string) => void } }).modelFixture.capability([], 'status');
  });
  await focused.waitFor({ state: 'detached' });
  expect(await page.locator('.chat-model-name-trigger').evaluate(node => node === document.activeElement)).toBe(true);
  await page.keyboard.press('Escape');
  await page.waitForFunction(() => document.activeElement?.classList.contains('chat-model-trigger'));
  await expectNoSideEffects();
});
