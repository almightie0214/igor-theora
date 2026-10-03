import { testTaskInputBrowser } from './test-task-input-browser.mjs';
import { testPollingBrowser } from './test-polling-browser.mjs';
import { testUICleanupBrowser } from './test-ui-cleanup-browser.mjs';
import { testMarkdownBrowser } from './test-markdown-browser.mjs';
import { testLogLayoutBrowser } from './test-log-layout-browser.mjs';
import { testLogPresentationBrowser } from './test-log-presentation-browser.mjs';
import { testRecoveryBrowser } from './test-recovery-browser.mjs';
import { testGoalAuthoringBrowser } from './test-goal-authoring-browser.mjs';
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { readFile, mkdir, mkdtemp, writeFile } from 'node:fs/promises';
import http from 'node:http';
import path from 'node:path';
import { testTaskBrowser } from './test-task-browser.mjs';
import { testGraphBrowser } from './test-graph-browser.mjs';
import { testScopeBrowser } from './test-scope-browser.mjs';
import { testRunBrowser } from './test-run-browser.mjs';
import { testRunReaderBrowser } from './test-run-reader-browser.mjs';
import { testLaneMessagesBrowser } from './test-lane-messages-browser.mjs';
import { testSettingsBrowser } from './test-settings-browser.mjs';
import { testRoleSettingsBrowser } from './test-role-settings-browser.mjs';
import { testAccountSettingsBrowser } from './test-account-settings-browser.mjs';
import { testRotationSettingsBrowser } from './test-rotation-settings-browser.mjs';
import { testWorkspaceBrowser } from './test-workspace-browser.mjs';
import { testLayoutBrowser } from './test-layout-browser.mjs';
import { testActivityBrowser } from './test-activity-browser.mjs';
import { testStatusBrowser } from './test-status-browser.mjs';
import { testGraphVisual } from './test-graph-visual.mjs';
import { testPanelsBrowser } from './test-panels-browser.mjs';

// Native browser acceptance without an npm/browser download. All runtime files
// go to the caller's task scratch directory, never into the source tree.
assert.ok(process.env.BROWSER_PATH, 'Set BROWSER_PATH to Chromium/Edge');
assert.ok(process.env.TASK_TMP, 'Set TASK_TMP to the task scratch directory');
const sliceFlags = ['TASK_INPUT_ONLY','POLLING_ONLY','RECOVERY_ONLY','UI_CLEANUP_ONLY','SHELL_BOOTSTRAP_ONLY','LOG_PRESENTATION_ONLY','LOG_LAYOUT_ONLY','TASK_LIST_ONLY','GRAPH_ONLY','WORKSPACE_ONLY','GOAL_AUTHORING_ONLY','SCOPE_UX_ONLY','RUN_READER_ONLY','RUN_DETAIL_ONLY','RUN_UI_ONLY','STATUS_ONLY','ACTIVITY_ONLY','MARKDOWN_ONLY','EXECUTION_UX_ONLY','ROLE_SETTINGS_ONLY','ACCOUNT_LOGIN_ONLY','ROTATION_SETTINGS_ONLY','GRAPH_VISUAL_ONLY'].filter(name => process.env[name]);
assert.ok(sliceFlags.length <= 1, `Set only one focused browser selector: ${sliceFlags.join(', ')}`);
const scratch = process.env.TASK_TMP;
await mkdir(scratch, { recursive: true });
const profile = await mkdtemp(path.join(scratch, 'shell-browser-'));
const allowed = new Set(['project-changes.js','project-connections.js','recovery-store.js', 'display-preferences.js', 'panel-resize.js', 'panels.css', 'index.html', 'main.js', 'shell.js', 'themes.css', 'shell.css', 'tasks.js', 'task-list.js', 'tasks-model.js', 'task-graph.js', 'task-graph-model.js', 'graph-viewport.js', 'graph-fullscreen.js', 'scope.js', 'scope-model.js', 'projection-status.js', 'run-evidence.js', 'run-progress.js', 'run-overview.js', 'run-log-stream.js', 'run-detail.js', 'run-detail-model.js', 'lane-messages.js', 'lane-messages-model.js', 'task-input.js', 'task-input-model.js', 'task-requirements.js', 'role-settings.js', 'role-settings-model.js', 'account-settings.js', 'account-settings-model.js', 'rotation-settings.js', 'rotation-settings-model.js']);
for (const asset of ['account-summary.js', 'task-problems.js', 'log-details.js', 'log-call-details.js', 'ui-controls.css', 'marked.js', 'MARKED-LICENSE.txt', 'log-text.js', 'log-presentation.js', 'goal-authoring.js', 'goal-authoring-model.js', 'authoring-case-model.js', 'authoring-evidence.js', 'goal-authoring.css', 'role-model-picker.js', 'development-session.js', 'lucide.js', 'settings-view.js', 'settings-summaries.js', 'settings.css', 'activity-view.js']) allowed.add(asset);
let requests = [];
const server = http.createServer(async (req, res) => {
  requests.push(req.url);
  const name = req.url === '/' ? 'index.html' : req.url.slice(1);
  if (name === 'reference.html' && process.env.THEORA_UI_REFERENCE) {
    res.setHeader('Content-Type', 'text/html; charset=utf-8');
    res.end(await readFile(process.env.THEORA_UI_REFERENCE)); return;
  }
  if (!allowed.has(name)) { res.writeHead(404).end(); return; }
  res.setHeader('Content-Security-Policy', "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'");
  res.setHeader('Content-Type', name.endsWith('.js') ? 'text/javascript' : name.endsWith('.css') ? 'text/css' : 'text/html');
  res.end(await readFile(new URL(name, import.meta.url)));
});
server.listen(0, '127.0.0.1');
await once(server, 'listening');
const origin = `http://127.0.0.1:${server.address().port}`;
const browser = spawn(process.env.BROWSER_PATH, ['--headless=new', '--disable-gpu', '--no-first-run', '--no-default-browser-check', '--remote-debugging-port=0', `--user-data-dir=${profile}`, 'about:blank'], { stdio: 'ignore' });
const exited = once(browser, 'exit');
console.log(`Browser fixture started: pid=${browser.pid} profile=${profile}`);
let ws;
let nextId = 0;
const pending = new Map();
const errors = [];
function command(method, params = {}) {
  const id = ++nextId;
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => { pending.delete(id); reject(new Error(`CDP timeout: ${method}`)); }, 15000);
    pending.set(id, { resolve, reject, timer });
    ws.send(JSON.stringify({ id, method, params }));
  });
}
async function evaluate(expression) {
  const out = await command('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true });
  assert.ok(!out.exceptionDetails, JSON.stringify(out.exceptionDetails));
  return out.result.value;
}
try {
  let port;
  for (let i = 0; i < 300; i++) {
    try { port = (await readFile(path.join(profile, 'DevToolsActivePort'), 'utf8')).split('\n')[0]; break; }
    catch { await new Promise(resolve => setTimeout(resolve, 100)); }
  }
  assert.ok(port, 'Browser debugging endpoint must start');
  const targets = await (await fetch(`http://127.0.0.1:${port}/json/list`)).json();
  ws = new WebSocket(targets.find(target => target.type === 'page').webSocketDebuggerUrl);
  await once(ws, 'open');
  ws.addEventListener('message', event => {
    const message = JSON.parse(event.data);
    if (message.method === 'Runtime.exceptionThrown') errors.push(message.params);
    const request = pending.get(message.id);
    if (!request) return;
    pending.delete(message.id);
    clearTimeout(request.timer);
    if (message.error) request.reject(new Error(JSON.stringify(message.error)));
    else request.resolve(message.result);
  });
  await command('Runtime.enable');
  await command('Page.enable');
  if (process.env.POLLING_ONLY) {
    await command('Page.navigate', {url:origin});
    for(let i=0;i<100;i++){if(await evaluate('!!document.querySelector("[data-page]")'))break;await new Promise(r=>setTimeout(r,50));}
    await testPollingBrowser(evaluate,command,scratch);
    assert.deepEqual(errors,[]);
  } else if (process.env.RECOVERY_ONLY) {
    await command('Page.navigate', {url:origin});
    for(let i=0;i<100;i++){if(await evaluate('!!document.querySelector("[data-page]")'))break;await new Promise(r=>setTimeout(r,50));}
    await testRecoveryBrowser(evaluate,command,scratch);
    assert.deepEqual(errors,[]);
  } else if (process.env.UI_CLEANUP_ONLY) {
    await command('Page.navigate', { url: origin });
    for (let i = 0; i < 100; i++) { if (await evaluate('!!document.querySelector("[data-page]")')) break; await new Promise(resolve => setTimeout(resolve, 50)); }
    await testUICleanupBrowser(evaluate, command, scratch);
    assert.deepEqual(errors, []);
  } else if (process.env.SHELL_BOOTSTRAP_ONLY) {
    await command('Page.navigate', { url: origin });
    for (let i = 0; i < 100; i++) { if (await evaluate('!!document.querySelector("[data-page]")')) break; await new Promise(resolve => setTimeout(resolve, 50)); }
    assert.equal(await evaluate('document.querySelector("[aria-current=page]").dataset.page'), 'work');
    assert.equal(await evaluate('document.querySelector("[data-scope-start]")'), null);
    assert.match(await evaluate('document.querySelector(".freshness").textContent'), /미연결/);
    assert.deepEqual(errors, []);
  } else if (process.env.LOG_PRESENTATION_ONLY) {
    await command('Page.navigate', { url: origin });
    for (let i = 0; i < 100; i++) { if (await evaluate('!!document.querySelector("[data-page]")')) break; await new Promise(resolve => setTimeout(resolve, 50)); }
    await testLogPresentationBrowser(evaluate, command, scratch);
    assert.deepEqual(errors, []);
  } else if (process.env.LOG_LAYOUT_ONLY) {
    await command('Page.navigate', {url:origin});
    for(let i=0;i<100;i++){if(await evaluate('!!document.querySelector("[data-page]")'))break;await new Promise(r=>setTimeout(r,50));}
    await testPanelsBrowser(evaluate, command, scratch);
    await testLogLayoutBrowser(evaluate, command, scratch);
    assert.deepEqual(errors,[]);
  } else if (process.env.TASK_LIST_ONLY) {
    await command('Page.navigate', { url: origin });
    for (let i = 0; i < 100; i++) { if (await evaluate('!!document.querySelector("[data-page]")')) break; await new Promise(resolve => setTimeout(resolve, 50)); }
    await testTaskBrowser(evaluate, command);
    assert.deepEqual(errors, []);
  } else if (process.env.GRAPH_ONLY) {
    await command('Page.navigate', { url: origin });
    for (let i = 0; i < 100; i++) { if (await evaluate('!!document.querySelector("[data-page]")')) break; await new Promise(resolve => setTimeout(resolve, 50)); }
    await testGraphBrowser(evaluate, command, scratch);
    assert.deepEqual(errors, []);
  } else if (process.env.WORKSPACE_ONLY) {
    await command('Page.navigate', { url: origin });
    for (let i = 0; i < 100; i++) { if (await evaluate('!!document.querySelector("[data-page]")')) break; await new Promise(resolve => setTimeout(resolve, 50)); }
    await testWorkspaceBrowser(evaluate, command, scratch);
    assert.deepEqual(errors, []);
  } else if (process.env.GOAL_AUTHORING_ONLY) {
    await command('Page.navigate', { url: origin });
    for (let i = 0; i < 100; i++) { if (await evaluate('!!document.querySelector("[data-page]")')) break; await new Promise(resolve => setTimeout(resolve, 50)); }
    await testGoalAuthoringBrowser(evaluate, command, scratch);
    assert.deepEqual(errors, []);
  } else if (process.env.SCOPE_UX_ONLY) {
    await command('Page.navigate', { url: origin });
    for (let i = 0; i < 100; i++) { if (await evaluate('!!document.querySelector("[data-page]")')) break; await new Promise(resolve => setTimeout(resolve, 50)); }
    await evaluate('window.originalFetch = window.fetch');
    await testScopeBrowser(evaluate, command, scratch);
    assert.deepEqual(errors, []);
  } else if (process.env.TASK_INPUT_ONLY) {
    await command('Page.navigate', { url: origin });
    for (let i = 0; i < 100; i++) { if (await evaluate('!!document.querySelector("[data-page]")')) break; await new Promise(resolve => setTimeout(resolve, 50)); }
    await testTaskInputBrowser(evaluate, command);
    assert.deepEqual(errors, []);
  } else if (process.env.RUN_READER_ONLY) {
    await command('Page.navigate', { url: origin });
    for (let i = 0; i < 100; i++) { if (await evaluate('!!document.querySelector("[data-page]")')) break; await new Promise(resolve => setTimeout(resolve, 50)); }
    await testRunReaderBrowser(evaluate, command, scratch);
    assert.deepEqual(errors, []);
  } else if (process.env.RUN_DETAIL_ONLY) {
    await command('Page.navigate', { url: origin });
    for (let i = 0; i < 100; i++) { if (await evaluate('!!document.querySelector("[data-page]")')) break; await new Promise(resolve => setTimeout(resolve, 50)); }
    await testRunBrowser(evaluate, command);
    assert.deepEqual(errors, []);
  } else if (process.env.STATUS_ONLY || process.env.ACTIVITY_ONLY || process.env.MARKDOWN_ONLY) {
    await command('Page.navigate', { url: origin });
    for (let i = 0; i < 100; i++) { if (await evaluate('!!document.querySelector("[data-page]")')) break; await new Promise(resolve => setTimeout(resolve, 50)); }
    if (process.env.STATUS_ONLY) await testStatusBrowser(evaluate, command, scratch);
    else if (process.env.ACTIVITY_ONLY) await testActivityBrowser(evaluate);
    else await testMarkdownBrowser(evaluate, command, scratch);
    assert.deepEqual(errors, []);
  } else if (process.env.RUN_UI_ONLY) {
    await command('Page.navigate', { url: origin });
    for (let i = 0; i < 100; i++) { if (await evaluate('!!document.querySelector("[data-page]")')) break; await new Promise(resolve => setTimeout(resolve, 50)); }
    await testRunBrowser(evaluate, command);
    await testRunReaderBrowser(evaluate, command, scratch);
    await testLogPresentationBrowser(evaluate, command, scratch);
    await testMarkdownBrowser(evaluate, command, scratch);
    await testLogLayoutBrowser(evaluate, command, scratch);
    await evaluate('sessionStorage.clear()');
    await testLaneMessagesBrowser(evaluate);
    await evaluate('sessionStorage.clear()');
    await testRotationSettingsBrowser(evaluate, command);
    await evaluate('sessionStorage.clear()');
    await testStatusBrowser(evaluate, command, scratch);
    assert.deepEqual(errors, []);
  } else if (process.env.EXECUTION_UX_ONLY) {
    await command('Page.navigate', { url: origin });
    for (let i = 0; i < 100; i++) { if (await evaluate('!!document.querySelector("[data-page]")')) break; await new Promise(resolve => setTimeout(resolve, 50)); }
    await testSettingsBrowser(evaluate, command, scratch);
    await evaluate('sessionStorage.clear()');
    await testRecoveryBrowser(evaluate, command, scratch);
    assert.deepEqual(errors, []);
  } else if (process.env.ROLE_SETTINGS_ONLY) {
    await command('Page.navigate', { url: origin });
    for (let i = 0; i < 100; i++) { if (await evaluate('!!document.querySelector("[data-page]")')) break; await new Promise(resolve => setTimeout(resolve, 50)); }
    await evaluate('window.originalFetch = window.fetch');
    await testRoleSettingsBrowser(evaluate, command, scratch);
    assert.deepEqual(errors, []);
  } else if (process.env.ACCOUNT_LOGIN_ONLY) {
    await command('Page.navigate', { url: origin });
    for (let i = 0; i < 100; i++) { if (await evaluate('!!document.querySelector("[data-account-login]")')) break; await new Promise(resolve => setTimeout(resolve, 50)); }
    await command('Emulation.setDeviceMetricsOverride', { width: 1440, height: 1000, deviceScaleFactor: 1, mobile: false });
    await evaluate('window.originalFetch = window.fetch');
    await testAccountSettingsBrowser(evaluate, command);
    await testRoleSettingsBrowser(evaluate, command);
  } else if (process.env.ROTATION_SETTINGS_ONLY) {
    await command('Page.navigate', { url: origin });
    for (let i = 0; i < 100; i++) { if (await evaluate('!!document.querySelector("[data-page]")')) break; await new Promise(resolve => setTimeout(resolve, 50)); }
    await testRotationSettingsBrowser(evaluate, command);
    assert.deepEqual(errors, []);
  } else if (process.env.GRAPH_VISUAL_ONLY) {
    await testGraphVisual(evaluate, command, scratch, origin);
  } else {
  await command('Emulation.setDeviceMetricsOverride', { width: 1440, height: 1000, deviceScaleFactor: 1, mobile: false });
  await command('Page.navigate', { url: origin });
  for (let i = 0; i < 100; i++) {
    if (await evaluate('!!document.querySelector("[data-page]")')) break;
    await new Promise(resolve => setTimeout(resolve, 50));
  }
  assert.equal(await evaluate('document.querySelector("[aria-current=page]").dataset.page'), 'work');
  assert.equal(await evaluate('document.querySelector("[data-scope-start]")'), null);
  assert.match(await evaluate('document.querySelector(".freshness").textContent'), /미연결/);
  // Real keyboard events: skip link, native navigation activation, focused title.
  await command('Input.dispatchKeyEvent', { type: 'keyDown', key: 'Tab', code: 'Tab', windowsVirtualKeyCode: 9 });
  await command('Input.dispatchKeyEvent', { type: 'keyUp', key: 'Tab', code: 'Tab', windowsVirtualKeyCode: 9 });
  assert.equal(await evaluate('document.activeElement.className'), 'skip-link');
  await evaluate('document.querySelector("[data-page=settings]").focus()');
  await command('Input.dispatchKeyEvent', { type: 'keyDown', key: 'Enter', code: 'Enter', windowsVirtualKeyCode: 13, text: '\r' });
  await command('Input.dispatchKeyEvent', { type: 'keyUp', key: 'Enter', code: 'Enter', windowsVirtualKeyCode: 13 });
  assert.equal(await evaluate('document.activeElement.tagName'), 'H1');
  assert.equal(await evaluate('document.querySelector("[data-view=settings]").hidden'), false);
  // Check every theme's actual computed text contrast, including selected nav.
  const contrast = await evaluate(`(() => {
    const luminance = color => {
      const rgb = color.match(/\\d+/g).slice(0, 3).map(n => { const v = Number(n) / 255; return v <= .04045 ? v / 12.92 : ((v + .055) / 1.055) ** 2.4; });
      return rgb[0] * .2126 + rgb[1] * .7152 + rgb[2] * .0722;
    };
    const ratio = (a, b) => { const x = luminance(a), y = luminance(b); return (Math.max(x,y)+.05)/(Math.min(x,y)+.05); };
    const results = [];
    for (const option of document.querySelector('#theme-choice').options) {
      document.documentElement.dataset.theme = option.value;
      const style = getComputedStyle(document.documentElement);
      const rgb = token => { const el = document.createElement('span'); el.style.color = style.getPropertyValue(token); document.body.append(el); const c = getComputedStyle(el).color; el.remove(); return c; };
      for (const foreground of ['--text', '--muted']) for (const background of ['--bg', '--surface', '--selected']) results.push([option.value, foreground, background, ratio(rgb(foreground), rgb(background))]);
    }
    return results;
  })()`);
  for (const [theme, fg, bg, ratio] of contrast) assert.ok(ratio >= 4.5, `${theme} ${fg}/${bg}: ${ratio}`);
  await evaluate('document.documentElement.dataset.theme = "paper"');
  // Test consumer slots with fixture-only content; no production fake Task data.
  await evaluate(`(async () => {
    const { mountShell } = await import('/shell.js');
    window.testShell = mountShell(document.querySelector('#app'));
    testShell.setProject('<unsafe project>');
    testShell.slot('tasks').innerHTML = '<button id="fixture-task">Fixture task selected</button>';
    document.querySelector('#fixture-task').onclick = event => testShell.openDetail(event.target);
    testShell.slot('detail').textContent = 'Fixture detail';
    document.querySelector('#fixture-task').click();
  })()`);
  assert.equal(await evaluate('document.querySelector("[data-project]").textContent'), '<unsafe project>');
  await command('Emulation.setDeviceMetricsOverride', { width: 320, height: 740, deviceScaleFactor: 1, mobile: false });
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true, 'No narrow viewport overflow');
  assert.equal(await evaluate('document.activeElement.id'), 'detail-heading');
  await command('Input.dispatchKeyEvent', { type: 'keyDown', key: 'Escape', code: 'Escape', windowsVirtualKeyCode: 27 });
  await command('Input.dispatchKeyEvent', { type: 'keyUp', key: 'Escape', code: 'Escape', windowsVirtualKeyCode: 27 });
  assert.equal(await evaluate('document.querySelector(".detail-area").hidden'), true);
  assert.equal(await evaluate('document.activeElement.id'), 'fixture-task');
  await evaluate('testShell.navigate("settings"); testShell.settings("theme"); document.querySelector("#theme-choice").value="ocean"; document.querySelector("#theme-choice").dispatchEvent(new Event("change"))');
  assert.equal(await evaluate('document.documentElement.dataset.theme'), 'ocean');
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true);
  await evaluate('testShell.navigate("work")');
  assert.equal(await evaluate('document.querySelector("#fixture-task").textContent'), 'Fixture task selected');
  for (const state of ['loading', 'stale', 'error', 'disconnected']) {
    await evaluate(`testShell.setFreshness('${state}', 'Owner reason')`);
    assert.equal(await evaluate('document.querySelector(".freshness").hidden'), false);
    assert.equal(await evaluate('document.querySelector("[data-freshness-reason]").textContent'), 'Owner reason');
  }
  await evaluate('testShell.setFreshness("current")');
  assert.equal(await evaluate('document.querySelector(".freshness").hidden'), true);
  assert.equal(requests.some(url => url.startsWith('/api/') && url !== '/api/local-session'), false, 'Shell bootstrap must never dispatch owner commands');
  assert.equal(await evaluate('(Object.keys(localStorage).filter(key => key !== "theora.display").length + Object.keys(sessionStorage).filter(key => !key.startsWith("theora.recovery:")).length)'), 0);
  await evaluate('sessionStorage.clear()');
  await testWorkspaceBrowser(evaluate, command, scratch);
  await evaluate('sessionStorage.clear()');
  await testTaskBrowser(evaluate, command);

  await evaluate('sessionStorage.clear()');
  await testGraphBrowser(evaluate, command, scratch);
  await evaluate('sessionStorage.clear()');
  await testScopeBrowser(evaluate, command);
  await evaluate('sessionStorage.clear()');
  await testRunBrowser(evaluate, command);
  await testRunReaderBrowser(evaluate, command, scratch);
  await testTaskInputBrowser(evaluate, command);
    await testLogPresentationBrowser(evaluate, command, scratch);
    await testMarkdownBrowser(evaluate, command, scratch);
  await evaluate('sessionStorage.clear()');
  await testLaneMessagesBrowser(evaluate);
  await evaluate('sessionStorage.clear()');
  await testSettingsBrowser(evaluate, command);
  await evaluate('sessionStorage.clear()');
  await testRoleSettingsBrowser(evaluate, command);
  await evaluate('sessionStorage.clear()');
  await testAccountSettingsBrowser(evaluate, command);
  assert.equal(await evaluate('document.querySelector("[data-settings-tab=rotation]") !== null'), true);
  await evaluate('sessionStorage.clear()');
  await testRotationSettingsBrowser(evaluate, command);
  await evaluate('sessionStorage.clear()');
  await testActivityBrowser(evaluate);
  await evaluate('sessionStorage.clear()');
  await testStatusBrowser(evaluate, command, scratch);
  await evaluate('sessionStorage.clear()');
  await testLayoutBrowser(evaluate, command, scratch, origin, !!process.env.THEORA_UI_REFERENCE);
  await evaluate('sessionStorage.clear()');
  await testPanelsBrowser(evaluate, command, scratch);
  await evaluate('sessionStorage.clear()');
  await testGoalAuthoringBrowser(evaluate, command, scratch);
  await evaluate('sessionStorage.clear()');
  await testRecoveryBrowser(evaluate, command, scratch);
  assert.deepEqual(errors, []);
  // Capture clean product surfaces, not the consumer fixture.
  await command('Page.reload');
  for (let i = 0; i < 100; i++) {
    if (await evaluate('!!document.querySelector("[data-page]") && !document.querySelector("#fixture-task")')) break;
    await new Promise(resolve => setTimeout(resolve, 50));
  }
  for (const [width, surface] of [[320, 'work'], [320, 'settings'], [1440, 'work'], [1440, 'settings']]) {
    await command('Emulation.setDeviceMetricsOverride', { width, height: 1000, deviceScaleFactor: 1, mobile: false });
    await evaluate(`document.querySelector('[data-page=${surface}]').click()`);
    const screenshot = await command('Page.captureScreenshot', { captureBeyondViewport: true });
    await writeFile(path.join(scratch, `shell-${surface}-${width}.png`), Buffer.from(screenshot.data, 'base64'));
  }
  console.log('PASS: shell navigation, keyboard focus, detail retention, 320px layout, 10 theme contrasts, freshness, no dispatch/storage; 4 screenshots');
  }
} catch (error) {
  if (ws?.readyState === WebSocket.OPEN) {
    try {
      const image = await command('Page.captureScreenshot', { captureBeyondViewport: false });
      await writeFile(path.join(scratch, 'failure.png'), Buffer.from(image.data, 'base64'));
      await writeFile(path.join(scratch, 'failure.txt'), await evaluate('document.body.innerText'));
      await writeFile(path.join(scratch, 'browser-errors.json'), JSON.stringify(errors, null, 2));
    } catch { /* Preserve the original assertion when the browser is unavailable. */ }
  }
  throw error;
} finally {
  if (ws?.readyState === WebSocket.OPEN) {
    await command('Browser.close').catch(() => {});
    ws.close();
  } else browser.kill();
  const [code, signal] = await exited;
  console.log(`Browser fixture closed: pid=${browser.pid} code=${code} signal=${signal}`);
  for (const request of pending.values()) clearTimeout(request.timer);
  server.close();
  await once(server, 'close');
}
