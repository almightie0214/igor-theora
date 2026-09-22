import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';

// Mount production controls with the real createAPI/refresh path. Only the owner
// transport is a fixture; no live execution is requested.
export async function testExecutionWakeBrowser(evaluate, command, scratch) {
  const wait = async expression => {
    for (let i = 0; i < 100; i++) {
      if (await evaluate(expression)) return;
      await new Promise(resolve => setTimeout(resolve, 20));
    }
    assert.fail(expression + ' ' + JSON.stringify(await evaluate('wakeFixture.controls()')));
  };
  await command('Emulation.setDeviceMetricsOverride', { width: 1440, height: 946, deviceScaleFactor: 1, mobile: false });
  try {
    await evaluate(`(async () => {
      const { mountRunDetail } = await import('/run-detail.js');
      const { createAPI } = await import('/tasks-model.js');
      const { recoveryStore } = await import('/recovery-store.js');
      sessionStorage.clear();
      const container = document.createElement('main');
      document.querySelector('#app').replaceChildren(container);
      const task = { ID: 'wake-task', Description: '중단한 작업의 실행 요청과 원 응답 확인', Graph: { Revision: { ID: 'wake-graph', Revision: 3, Digest: [1, 2, 3] } } };
      const bundle = { Project: 'wake-project', ID: 'wake-goal', Graph: { ID: 'goal-graph', Revision: 1 }, Tasks: [task] };
      const f = window.wakeFixture = { container, calls: [], posts: [], queries: 0, ordinal: 1, token: 'fixture-auth' };
      f.journal = recoveryStore('execution-wake', JSON.stringify([bundle.Project, bundle.ID, task.ID]));
      const originalRead = Storage.prototype.getItem, originalWrite = Storage.prototype.setItem;
      f.restoreStorage = () => { Storage.prototype.getItem = originalRead; Storage.prototype.setItem = originalWrite; };
      f.failCleanup = kind => {
        const journalKey = 'theora.recovery:' + JSON.stringify(['execution-wake', JSON.stringify([bundle.Project, bundle.ID, task.ID])]);
        f.storageFailures = 0;
        if (kind === 'read') Storage.prototype.getItem = function(key) {
          if (this === sessionStorage && key === journalKey) { f.storageFailures++; throw Error('cleanup read unavailable'); }
          return originalRead.call(this, key);
        };
        else Storage.prototype.setItem = function(key, value) {
          if (this === sessionStorage && key === journalKey && JSON.parse(value).pending === null) { f.storageFailures++; throw Error('cleanup write unavailable'); }
          return originalWrite.call(this, key, value);
        };
      };
      const reply = (body, status = 200) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
      const transport = async (route, options) => {
        const payload = JSON.parse(options.body);
        f.calls.push({ route, payload, authorization: options.headers.Authorization });
        if (options.method !== 'POST' || options.headers.Authorization !== 'Bearer ' + f.token) throw Error('fixture authentication mismatch');
        if (route === '/api/execution/query') {
          f.queries++;
          const runs = Array.from({ length: f.ordinal }, (_, index) => ({ Run: 'run-' + index, Task: task.ID, Node: 'gate', Ordinal: 1, Round: 1,
            AttemptReference: 'workflow-attempt:wake' + (index + 1), AttemptState: index + 1 === f.ordinal ? 'current' : 'historical' }));
          return reply({ Flow: { Status: 'ok', Data: { Runtime: { Snapshot: { Bundle: bundle } }, Runs: runs,
            Scope: { Revision: 4 }, Control: { Revision: 2, Paused: false } } }, Studio: { Status: 'ok', Data: { Runs: [] } } });
        }
        if (route !== '/api/development/wake') throw Error('unexpected fixture route ' + route);
        return new Promise((resolve, reject) => f.posts.push({ payload, resolve, reject }));
      };
      f.accept = (index, ordinal) => {
        const p = f.posts[index].payload;
        f.ordinal = ordinal;
        f.posts[index].resolve(reply({ Kind: 'execution_wake', Project: p.Project, Goal: p.Goal, Task: p.Task,
          CommandID: p.CommandID, Revision: p.ExpectedRevision, ScopeRevision: p.ExpectedScopeRevision,
          ControlRevision: p.ExpectedControlRevision, Sources: [{ Run: 'stopped', ResultDigest: [8, 9] }] }));
      };
      f.deny = (index, status) => f.posts[index].resolve(reply({ Error: 'fixture_refusal' }, status));
      f.controls = () => {
        const get = selector => container.querySelector(selector);
        return { wakeDisabled: get('[data-execution-wake]').disabled, resumeDisabled: get('[data-execution-resume]').disabled,
          retryDisabled: get('[data-execution-wake-retry]').disabled, retryHidden: get('[data-execution-wake-retry]').hidden,
          status: get('[data-execution-wake-status]').textContent, runStatus: get('[data-run-status]').textContent,
          attempts: [...get('[data-run]').options].map(option => option.value), queries: f.queries };
      };
      f.mount = () => {
        f.dispose?.();
        container.replaceChildren();
        f.dispose = mountRunDetail(container, { Bundle: bundle }, task, createAPI(f.token, transport));
      };
      f.mount();
    })()`);
    await wait('!wakeFixture.controls().resumeDisabled');
    assert.equal(await evaluate('wakeFixture.posts.length'), 0, 'mounting only reads owner state');
    assert.equal(await evaluate('wakeFixture.controls().retryHidden'), true);

    await evaluate('wakeFixture.container.querySelector("[data-execution-resume]").click()');
    await wait('wakeFixture.posts.length === 1');
    const pending = await evaluate('wakeFixture.controls()');
    assert.equal(pending.wakeDisabled, true);
    assert.equal(pending.resumeDisabled, true);
    assert.equal(pending.retryDisabled, true);
    assert.equal(pending.retryHidden, false);
    assert.match(pending.status, /응답을 확인/);
    const a = await evaluate('wakeFixture.posts[0].payload');
    assert.equal(a.ResumeStopped, true);
    const shot = await command('Page.captureScreenshot', { captureBeyondViewport: true });
    await writeFile(path.join(scratch, 'wake-controls-pending.png'), Buffer.from(shot.data, 'base64'));

    // Remount before A answers, then reject only its replay with HTTP 401.
    await evaluate('wakeFixture.mount()');
    await wait('wakeFixture.controls().runStatus === ""');
    assert.equal(await evaluate('wakeFixture.controls().resumeDisabled'), true);
    assert.equal(await evaluate('wakeFixture.controls().retryHidden'), false);
    await evaluate('wakeFixture.container.querySelector("[data-execution-wake-retry]").click()');
    await wait('wakeFixture.posts.length === 2');
    assert.equal(await evaluate('wakeFixture.controls().retryDisabled'), true);
    const beforeDenial = await evaluate('wakeFixture.queries');
    await evaluate('wakeFixture.deny(1, 401)');
    await wait('!wakeFixture.controls().retryDisabled && wakeFixture.queries > ' + beforeDenial);
    assert.deepEqual(await evaluate('wakeFixture.journal.read().pending.payload'), a);
    assert.equal(await evaluate('wakeFixture.journal.read().pending.unresolved'), true);
    assert.match(await evaluate('wakeFixture.controls().status'), /원본 응답 미확인/);
    assert.equal(await evaluate('wakeFixture.controls().resumeDisabled'), true);

    await evaluate('wakeFixture.token = "renewed-fixture-auth"; wakeFixture.mount()');
    await wait('wakeFixture.controls().runStatus === ""');
    const beforeRetry = await evaluate('wakeFixture.queries');
    await evaluate('wakeFixture.container.querySelector("[data-execution-wake-retry]").click()');
    await wait('wakeFixture.posts.length === 3');
    assert.deepEqual(await evaluate('wakeFixture.posts.slice(0, 3).map(post => post.payload)'), [a, a, a]);
    assert.equal(await evaluate('wakeFixture.calls.at(-1).authorization'), 'Bearer renewed-fixture-auth');
    assert.equal(await evaluate('wakeFixture.queries'), beforeRetry, 'retry performs no new preflight');
    await evaluate('wakeFixture.accept(2, 2)');
    await wait('wakeFixture.controls().attempts.includes("attempt:workflow-attempt:wake2") && !wakeFixture.controls().resumeDisabled');
    assert.equal(await evaluate('wakeFixture.queries'), beforeRetry + 1, 'matching receipt triggers the real refresh');
    assert.equal(await evaluate('wakeFixture.controls().retryHidden'), true);
    assert.equal(await evaluate('wakeFixture.controls().wakeDisabled'), false);
    assert.match(await evaluate('wakeFixture.controls().status'), /실행 요청을 기록/);

    // A's disposed original response arrives while B owns the mounted controls.
    await evaluate('wakeFixture.container.querySelector("[data-execution-resume]").click()');
    await wait('wakeFixture.posts.length === 4');
    const b = await evaluate('wakeFixture.posts[3].payload');
    assert.notEqual(b.CommandID, a.CommandID);
    const beforeOld = await evaluate('wakeFixture.controls()');
    await evaluate('wakeFixture.accept(0, 2)');
    assert.deepEqual(await evaluate('wakeFixture.journal.read().pending.payload'), b);
    assert.deepEqual(await evaluate('wakeFixture.controls()'), beforeOld, 'disposed A has no DOM or refresh callbacks');
    await evaluate('wakeFixture.posts[3].reject(Error("B response lost"))');
    await wait('!wakeFixture.controls().retryDisabled');
    await evaluate('wakeFixture.mount()');
    await wait('wakeFixture.controls().runStatus === ""');
    assert.deepEqual(await evaluate('wakeFixture.journal.read().pending.payload'), b);
    await evaluate('wakeFixture.container.querySelector("[data-execution-wake-retry]").click()');
    await wait('wakeFixture.posts.length === 5');
    assert.deepEqual(await evaluate('wakeFixture.posts[4].payload'), b);
    await evaluate('wakeFixture.accept(4, 3)');
    await wait('wakeFixture.controls().attempts.includes("attempt:workflow-attempt:wake3") && !wakeFixture.controls().resumeDisabled');

    await evaluate('wakeFixture.container.querySelector("[data-execution-resume]").click()');
    await wait('wakeFixture.posts.length === 6');
    const beforeFreshRefusal = await evaluate('wakeFixture.queries');
    await evaluate('wakeFixture.deny(5, 409)');
    await wait('!wakeFixture.controls().resumeDisabled && wakeFixture.queries > ' + beforeFreshRefusal);
    assert.match(await evaluate('wakeFixture.controls().status'), /수락되지/);
    assert.equal(await evaluate('wakeFixture.controls().retryHidden'), true);
    assert.equal(await evaluate('wakeFixture.journal.read().pending'), null, 'first definitive refusal clears a brand-new request');

    const cleanupChecks = [];
    for (const failure of ['read', 'clear write']) {
      const index = await evaluate('wakeFixture.posts.length');
      await evaluate('wakeFixture.container.querySelector("[data-execution-resume]").click()');
      await wait('wakeFixture.posts.length === ' + (index + 1));
      const rejected = await evaluate(`wakeFixture.posts[${index}].payload`);
      const beforeFailure = await evaluate('wakeFixture.queries');
      await evaluate(`wakeFixture.failCleanup(${JSON.stringify(failure)}); wakeFixture.deny(${index}, 409)`);
      await wait('!wakeFixture.controls().retryDisabled && wakeFixture.controls().status.includes("저장 실패") && wakeFixture.queries > ' + beforeFailure);
      const failedControls = await evaluate('wakeFixture.controls()');
      assert.equal(await evaluate('wakeFixture.storageFailures'), 1);
      assert.equal(failedControls.resumeDisabled, true);
      assert.equal(failedControls.wakeDisabled, true);
      assert.equal(failedControls.retryHidden, false);
      assert.match(failedControls.status, /수락되지.*저장 실패/);
      assert.doesNotMatch(failedControls.status, /원본 응답 미확인/);
      await evaluate('wakeFixture.restoreStorage()');
      assert.deepEqual(await evaluate('wakeFixture.journal.read().pending.payload'), rejected);
      const beforeCleanup = await evaluate('wakeFixture.queries');
      await evaluate('wakeFixture.container.querySelector("[data-execution-wake-retry]").click()');
      await wait('wakeFixture.posts.length === ' + (index + 2));
      assert.deepEqual(await evaluate(`wakeFixture.posts[${index + 1}].payload`), rejected);
      assert.equal(await evaluate('wakeFixture.controls().retryDisabled'), true);
      await evaluate(`wakeFixture.deny(${index + 1}, 409)`);
      await wait('!wakeFixture.controls().resumeDisabled && wakeFixture.queries > ' + beforeCleanup);
      const resolvedControls = await evaluate('wakeFixture.controls()');
      assert.equal(resolvedControls.wakeDisabled, false);
      assert.equal(resolvedControls.retryHidden, true);
      assert.match(resolvedControls.status, /수락되지/);
      assert.doesNotMatch(resolvedControls.status, /저장 실패|원본 응답 미확인/);
      assert.equal(await evaluate('wakeFixture.journal.read().pending'), null);
      await evaluate('wakeFixture.container.querySelector("[data-execution-resume]").click()');
      await wait('wakeFixture.posts.length === ' + (index + 3));
      const fresh = await evaluate(`wakeFixture.posts[${index + 2}].payload`);
      assert.notEqual(fresh.CommandID, rejected.CommandID);
      await evaluate(`wakeFixture.accept(${index + 2}, wakeFixture.ordinal + 1)`);
      await wait('!wakeFixture.controls().resumeDisabled && wakeFixture.controls().retryHidden');
      cleanupChecks.push({ failure, rejected, fresh, failedControls, resolvedControls });
    }

    const trace = await evaluate('({ calls: wakeFixture.calls, controls: wakeFixture.controls() })');
    trace.journalCleanup = cleanupChecks;
    await writeFile(path.join(scratch, 'wake-controls-trace.json'), JSON.stringify(trace, null, 2) + '\n');
    console.log('PASS: mounted wake resume/retry clicks, pending disabled/status/visibility, reload-before-response, HTTP 401/re-auth exact replay, late A/B journal preservation, first 409 refusal and real post-wake refresh (fixture owner transport)');
    console.log('PASS: mounted first-409 journal read/clear-write failures retain rejection visibility; healthy explicit retry clears the old intent and enables a fresh resume');
  } finally {
    await evaluate('window.wakeFixture?.restoreStorage?.(); window.wakeFixture?.dispose?.(); window.wakeFixture?.container.remove(); delete window.wakeFixture');
  }
}
