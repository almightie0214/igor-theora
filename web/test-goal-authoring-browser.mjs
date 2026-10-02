import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';

export async function testGoalAuthoringBrowser(evaluate, command, scratch) {
  await command('Emulation.setDeviceMetricsOverride', { width: 1280, height: 1000, deviceScaleFactor: 1, mobile: false });
  await evaluate(`(async () => {
    const { mountShell } = await import('/shell.js');
    const { mountTasks } = await import('/tasks.js');
    sessionStorage.clear(); window.authorCalls = []; window.authorLost = true;
    window.fetch = async (route, options) => {
      if (route === '/api/project/changes/stream') return new Response(new ReadableStream({ start(c) { c.enqueue(new TextEncoder().encode('event: ready\\ndata: {}\\n\\n')); options.signal.addEventListener('abort', () => c.close(), { once: true }); } }), { headers: { 'Content-Type': 'text/event-stream' } });
      const body = JSON.parse(options.body); authorCalls.push([route, body]);
      let out = { Project: 'author-project', Goals: [] };
      if (route.endsWith('/templates')) out = { RegistrationKey: 'ab'.repeat(32), Templates: [{ ID: 'development', Label: '개발 작업', Description: '구현 → 검사 → 리뷰. 실행은 별도로 승인합니다.', TaskContentTemplate: '## 목표\\n\\n[결과]\\n\\n## 완료 조건\\n\\n- [조건]\\n\\n## 검증\\n\\n- 명령 또는 시나리오:' }] };
      if (route.endsWith('/preview')) out = { RegistrationKey: body.RegistrationKey, Errors: body.Tasks[0].Predecessors.length ? [{ Field: 'Tasks.0.Predecessors', Message: '서로를 기다리는 순환 관계입니다.' }] : [] };
      if (route.endsWith('/publish')) { if (authorLost) throw Error('lost'); out = { RegistrationKey: body.RegistrationKey, Receipt: { GoalID: 'goal', Graph: { ID: 'graph' } } }; }
      return { ok: true, json: async () => out };
    };
    const app = mountTasks(mountShell(document.querySelector('#app')));
    await app.connectLocal('author-project');
    document.querySelector('[data-open-authoring]').click();
  })()`);
  const wait = async expr => {
    for (let i = 0; i < 100; i++) { if (await evaluate(expr)) return; await new Promise(r => setTimeout(r, 20)); }
    assert.fail(expr);
  };
  await wait('document.querySelector("[data-authoring-body]").open && document.activeElement.id === "authoring-heading"');
  await wait('document.querySelector("#goal-template").options.length === 1');
  assert.match(await evaluate('document.querySelector(\'[data-field="Tasks.0.Content"]\').value'), /## 완료 조건/);
  await evaluate(`(() => {
    window.authorInput = (field, value) => { const el = document.querySelector('[data-field="'+field+'"]'); el.value = value; el.dispatchEvent(new Event('input')); };
    authorInput('Title', '새 제품 출시'); authorInput('Description', '네 작업을 연결합니다.');
    for (let i = 0; i < 3; i++) document.querySelector('[data-add-task]').click();
    ['A 조사', 'B 구현', 'C 검증', 'D 통합'].forEach((title, i) => { authorInput('Tasks.'+i+'.Title', title); authorInput('Tasks.'+i+'.Content', title+'의 완료 조건을 확인하세요.'); });
    for (const input of document.querySelectorAll('[data-dependencies="3"] input')) input.click();
    document.querySelector('[data-dependencies="0"] input:last-of-type')?.click();
    // Pick D specifically (one checkbox in each label).
    const first = [...document.querySelectorAll('[data-dependencies="0"] input')];
    for (const check of first) if (check.checked) check.click();
    first[2].click();
    document.querySelector('[data-goal-authoring]').requestSubmit();
  })()`);
  await wait('document.querySelector("[data-error=\\"Tasks.0.Predecessors\\"]").textContent.includes("순환")');
  assert.equal(await evaluate('authorCalls.some(([r]) => r.endsWith("/publish"))'), false);
  await evaluate(`document.querySelectorAll('[data-dependencies="0"] input')[2].click(); document.querySelector('[data-goal-authoring]').requestSubmit();`);
  await wait('!document.querySelector("[data-authoring-review]").hidden');
  assert.match(await evaluate('document.querySelector("[data-review-content]").textContent'), /먼저 완료: A 조사, B 구현, C 검증/);
  let shot = await command('Page.captureScreenshot');
  await writeFile(path.join(scratch, 'goal-authoring-review-1280.png'), Buffer.from(shot.data, 'base64'));
  await command('Emulation.setDeviceMetricsOverride', { width: 320, height: 740, deviceScaleFactor: 1, mobile: false });
  assert.equal(await evaluate('document.querySelector("dialog").scrollWidth <= document.querySelector("dialog").clientWidth'), true);
  await evaluate('document.querySelector("[data-publish-goal]").click()');
  await wait('document.querySelector("[data-authoring-status]").textContent.includes("미확정")');
  assert.equal(await evaluate('document.querySelector("[data-draft-fields]").disabled'), true);
  await evaluate('document.querySelector("[data-close-authoring]").click(); document.querySelector("[data-open-authoring]").click()');
  assert.equal(await evaluate('document.querySelector("#goal-title").value'), '새 제품 출시');
  await evaluate('authorLost = false; document.querySelector("[data-reconcile-goal]").click()');
  await wait('document.querySelector("[data-authoring-status]").textContent.includes("등록했습니다")');
  const published = await evaluate('authorCalls.filter(([r]) => r.endsWith("/publish"))');
  assert.equal(published.length, 2); assert.deepEqual(published[0][1], published[1][1]);
  assert.equal(await evaluate('authorCalls.some(([r]) => /approve|wake/.test(r))'), false);
  shot = await command('Page.captureScreenshot');
  await writeFile(path.join(scratch, 'goal-authoring-result-320.png'), Buffer.from(shot.data, 'base64'));
  await evaluate('document.querySelector("[data-close-authoring]").click(); window.fetch = window.originalFetch; sessionStorage.clear();');
  console.log('PASS: Goal authoring A/B/C → D, field-linked errors, preview, 320px, lost reply/retry, no execution; 2 screenshots');
}
