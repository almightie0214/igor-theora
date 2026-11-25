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
const artifacts = resolve(root, 'test-results/chat-reading');
let server: ViteDevServer, browser: Browser, context: BrowserContext, page: Page;
let origin = '', messages: string[] = [];
const entry = `
import React,{useLayoutEffect,useState} from 'react';
import {createRoot} from 'react-dom/client';
import {ChatReading} from '/src/screens/chat/ChatReading';
import '/src/screens/chat/chat.css';
import '/src/styles/tokens.css';
function Fixture(){
 const [count,setCount]=useState(80),[hidden,setHidden]=useState(false),[owner,setOwner]=useState('A');
 useLayoutEffect(()=>{window.fixture={append(){setCount(n=>n+1)},hide:setHidden,owner:setOwner}},[]);
 return <main className="chat-pane">
  <div hidden={hidden} inert={hidden} className="fixture-pane">
   <ChatReading owner={owner} active={!hidden}>
    {Array.from({length:count},(_,i)=><p key={i} data-reading-key={String(i)}>{owner} item {i} · {('readable text ').repeat(20)}</p>)}
   </ChatReading>
  </div><textarea aria-label="Compose" defaultValue="unsent draft"/>
 </main>;
}
createRoot(document.getElementById('root')).render(<Fixture/>);
`;
beforeAll(async () => {
  server = await createServer({ root, configFile: false, cacheDir: resolve(root, 'test-results/chat-vite'),
    server: { host: '127.0.0.1', port: 0 }, plugins: [react(), {
      name: 'chat-reading-fixture', resolveId: id => id === '/reading-entry.tsx' ? id : undefined,
      load: id => id === '/reading-entry.tsx' ? entry : undefined,
      configureServer(vite) {
        vite.middlewares.use('/favicon.ico', (_req, res) => { res.statusCode = 204; res.end(); });
        vite.middlewares.use('/reading-fixture', async (_req, res) => {
          res.setHeader('Content-Type', 'text/html');
          res.end(await vite.transformIndexHtml('/reading-fixture', `<html><head><meta name="viewport" content="width=device-width,initial-scale=1"><style>
          body{margin:0}.chat-pane{height:100dvh}.fixture-pane{flex:1;min-height:0;display:flex;flex-direction:column}.fixture-pane[hidden]{display:none}textarea{flex:none}
          </style></head><body><div id="root"></div><script type="module" src="/reading-entry.tsx"></script></body></html>`));
        });
      },
    }] });
  await server.listen(); origin = server.resolvedUrls!.local[0];
  browser = await chromium.launch({ executablePath: chromiumExecutable(), headless: true, timeout: 0 });
});
beforeEach(async () => {
  messages = []; context = await browser.newContext({ viewport: { width: 1000, height: 768 } });
  context.setDefaultTimeout(0); context.setDefaultNavigationTimeout(0);
  await context.tracing.start({ screenshots: true, snapshots: true }); page = await context.newPage();
  page.on('pageerror', error => messages.push(String(error))); page.on('console', message => { if (message.type() === 'error') messages.push(message.text()); });
  await page.goto(new URL('reading-fixture', origin).href); await page.getByRole('region', { name: '내용' }).waitFor();
});
afterEach(async test => {
  const failed = test.task.result?.state === 'fail', name = test.task.id.replace(/[^a-z0-9-]/gi, '-');
  if (failed) {
    await mkdir(artifacts, { recursive: true }); await page.screenshot({ path: resolve(artifacts, `${name}.png`) });
    await writeFile(resolve(artifacts, `${name}.log`), messages.join('\n'));
  }
  await context?.tracing.stop(failed ? { path: resolve(artifacts, `${name}.zip`) } : {}); await context?.close();
});
afterAll(async () => { await browser?.close(); await server?.close(); });
type Fixture = { append(): void; hide(value: boolean): void; owner(value: string): void };
async function change(action: 'append' | 'hide' | 'owner', value?: boolean | string) {
  await page.evaluate(({ action, value }) => {
    const f = (window as unknown as { fixture: Fixture }).fixture;
    if (action === 'append') f.append(); else if (action === 'hide') f.hide(Boolean(value)); else f.owner(String(value));
  }, { action, value });
}
async function reading() {
  return page.getByRole('region', { name: '내용' }).evaluate(node => {
    const top = node.getBoundingClientRect().top;
    const anchor = [...node.querySelectorAll<HTMLElement>('[data-reading-key]')].find(child => child.getBoundingClientRect().bottom > top);
    return { key: anchor?.dataset.readingKey, offset: anchor ? anchor.getBoundingClientRect().top - top : 0 };
  });
}
it('preserves the readable anchor across updates, hiding, resize and target return; only followers move to the new bottom', async () => {
  const thread = page.getByRole('region', { name: '내용' });
  await thread.evaluate(node => { node.scrollTop = 1000; });
  await page.getByRole('button', { name: '새 응답으로 이동' }).waitFor();
  const before = await reading(); expect(Number(before.key)).toBeGreaterThan(0);
  const input = page.getByRole('textbox'); await input.focus();
  await input.evaluate(node => (node as HTMLTextAreaElement).setSelectionRange(2, 6));
  await change('append'); expect(await reading()).toEqual(before);
  await change('hide', true); await change('append'); await change('hide', false);
  expect(await reading()).toEqual(before);
  await page.setViewportSize({ width: 390, height: 470 });
  await page.waitForFunction(key => {
    const node = document.querySelector<HTMLElement>('[data-reading-key="'+key+'"]');
    const thread = document.querySelector('.chat-thread');
    return !!node && !!thread && node.getBoundingClientRect().bottom > thread.getBoundingClientRect().top;
  }, before.key);
  const narrow = await reading(); expect(narrow.key).toBe(before.key); expect(Math.abs(narrow.offset - before.offset)).toBeLessThan(1);
  await change('owner', 'B'); await change('owner', 'A'); expect(await reading()).toEqual(narrow);
  expect(await input.inputValue()).toBe('unsent draft'); expect(await input.evaluate(node => [node === document.activeElement, (node as HTMLTextAreaElement).selectionStart, (node as HTMLTextAreaElement).selectionEnd])).toEqual([true, 2, 6]);
  await page.getByRole('button', { name: '새 응답으로 이동' }).click();
  await change('append');
  await page.waitForFunction(() => { const node = document.querySelector('.chat-thread')!; return node.scrollHeight - node.scrollTop - node.clientHeight < 2; });
  expect(messages).toEqual([]);
});
