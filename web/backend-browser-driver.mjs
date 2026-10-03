import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { readFile, mkdtemp } from 'node:fs/promises';
import path from 'node:path';

// Standalone component fixture for backend approval acceptance. The operating
// settings page no longer mounts development-session controls.
export async function mountDevelopmentFixture(evaluate, input) {
  await evaluate(`(async () => {
    const { mountDevelopmentSession } = await import('/development-session.js');
    const { createAPI } = await import('/tasks-model.js');
    document.querySelector('[data-page=settings]').click();
    const fixture = document.createElement('div');
    document.querySelector('[data-view=settings]').append(fixture);
    window.developmentFixture = mountDevelopmentSession(fixture);
    developmentFixture.connect(${JSON.stringify(input.project || 'project')}, createAPI(${JSON.stringify(input.token)}));
    await developmentFixture.refresh();
  })()`);
}

// No transport interception: this driver only controls a native browser. The
// caller supplies the real loopback origin and keeps credentials off disk/argv.
export async function withBackendBrowser(input, test) {
  assert.ok(process.env.BROWSER_PATH);
  assert.ok(process.env.TASK_TMP);
  const profile = await mkdtemp(path.join(process.env.TASK_TMP, 'backend-browser-'));
  const browser = spawn(process.env.BROWSER_PATH, ['--headless=new', '--disable-gpu', '--no-first-run', '--no-default-browser-check', '--remote-debugging-port=0', `--user-data-dir=${profile}`, 'about:blank'], { stdio: 'ignore' });
  const exited = once(browser, 'exit');
  // Bound the owned browser lifetime even if CDP/browser shutdown stops responding.
  const watchdog = setTimeout(() => browser.kill(), 90000);
  let ws, id = 0;
  const pending = new Map(), errors = [];
  const command = (method, params = {}) => new Promise((resolve, reject) => {
    const key = ++id;
    const timer = setTimeout(() => { pending.delete(key); reject(Error(`CDP timeout: ${method}`)); }, 15000);
    pending.set(key, { resolve, reject, timer });
    ws.send(JSON.stringify({ id: key, method, params }));
  });
  const evaluate = async expression => {
    const value = await command('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true });
    // Do not dump CDP exceptions: expressions can contain session credentials.
    assert.ok(!value.exceptionDetails, 'browser expression failed');
    return value.result.value;
  };
  const wait = async expression => {
    for (let n = 0; n < 200; n++) {
      if (await evaluate(expression)) return;
      await new Promise(resolve => setTimeout(resolve, 25));
    }
    assert.fail(`UI condition timed out: ${expression}`);
  };
  try {
    let port;
    for (let n = 0; n < 100; n++) {
      try { port = (await readFile(path.join(profile, 'DevToolsActivePort'), 'utf8')).split('\n')[0]; break; }
      catch { await new Promise(resolve => setTimeout(resolve, 100)); }
    }
    assert.ok(port, 'browser endpoint did not start');
    const targets = await (await fetch(`http://127.0.0.1:${port}/json/list`)).json();
    ws = new WebSocket(targets.find(target => target.type === 'page').webSocketDebuggerUrl);
    await once(ws, 'open');
    ws.addEventListener('message', event => {
      const message = JSON.parse(event.data);
      if (message.method === 'Runtime.exceptionThrown') errors.push('runtime exception');
      const request = pending.get(message.id);
      if (!request) return;
      pending.delete(message.id); clearTimeout(request.timer);
      if (message.error) request.reject(Error('CDP command failed'));
      else request.resolve(message.result);
    });
    await command('Runtime.enable'); await command('Page.enable');
    await command('Emulation.setDeviceMetricsOverride', { width: 1440, height: 1000, deviceScaleFactor: 1, mobile: false });
    await command('Page.navigate', { url: input.origin });
    if (!input.componentOnly) {
    await wait('!!document.querySelector("[data-connect]")');
    if (input.localBypass) await wait(`document.querySelector('[data-project]').textContent === ${JSON.stringify(input.displayName || input.project)}`);
    else await evaluate(`document.querySelector('#task-project').value = 'project'; document.querySelector('#task-bearer').value = ${JSON.stringify(input.token)}; document.querySelector('[data-connect]').requestSubmit()`);
    await wait('document.querySelector("[data-list-status]").textContent.includes("목표")');
    assert.equal(await evaluate('document.querySelector("#task-bearer").value'), '');
    } else await wait('!!document.querySelector("[data-open-authoring]")');
    const result = await test({ evaluate, wait, command });
    assert.deepEqual(errors, []);
    assert.equal(await evaluate('(Object.keys(localStorage).filter(key => key !== "theora.display").length + Object.keys(sessionStorage).filter(key => !key.startsWith("theora.recovery:") && !key.startsWith("theora.goal-draft:")).length)'), 0);
    if (input.token) {
      assert.equal(await evaluate(`document.body.textContent.includes(${JSON.stringify(input.token)})`), false);
      assert.equal(await evaluate(`Object.values(sessionStorage).join('').includes(${JSON.stringify(input.token)}) || Object.values(localStorage).join('').includes(${JSON.stringify(input.token)})`), false);
    }
    return result;
  } finally {
    if (ws?.readyState === WebSocket.OPEN) {
      await command('Browser.close').catch(() => browser.kill()); ws.close();
    } else browser.kill();
    await exited;
    clearTimeout(watchdog);
    for (const request of pending.values()) clearTimeout(request.timer);
  }
}
