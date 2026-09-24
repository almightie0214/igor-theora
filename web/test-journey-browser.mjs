import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';

// Actual production origin and owner commands; no fetch interception or DOM remount.
export async function testJourneyBrowser({ evaluate, wait, command }) {
  const click = selector => evaluate(`document.querySelector(${JSON.stringify(selector)}).click()`);
  const shot = async name => {
    await evaluate('new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)))');
    const result = await command('Page.captureScreenshot', { captureBeyondViewport: false });
    await writeFile(path.join(process.env.TASK_TMP, `journey-${name}.png`), Buffer.from(result.data, 'base64'));
  };
  await click('[data-page=settings]'); await click('[data-settings-tab=execution]');
  await wait('!document.querySelector("[data-policy-fields]").disabled');
  assert.equal(await evaluate('document.querySelector("#policy-concurrency").value'), '1');
  await evaluate('document.querySelector("[data-policy-form]").requestSubmit()');
  await wait('document.querySelector("[data-settings-command]").textContent.includes("저장됨") && !document.querySelector("[data-policy-fields]").disabled');
  await shot('defaults');
  await click('[data-page=work]'); await click('[data-open-authoring]');
  await wait('document.querySelector("#goal-template").options.length > 0');
  await evaluate(`(() => {
    const input = (field, value) => { const el = document.querySelector('[data-field="'+field+'"]'); el.value=value; el.dispatchEvent(new Event('input')); };
    input('Title', '핵심 사용자 흐름 검증'); input('Description', '독립 작업과 공통 선행 관계를 확인합니다.');
    for (let i=0;i<3;i++) document.querySelector('[data-add-task]').click();
    ['A 조사', 'B 구현', 'C 검증', 'D 통합'].forEach((title,i) => { input('Tasks.'+i+'.Title',title); input('Tasks.'+i+'.Content',title+'의 결과를 확인하세요.'); });
    for (const check of document.querySelectorAll('[data-dependencies="3"] input')) check.click();
    document.querySelector('[data-goal-authoring]').requestSubmit();
  })()`);
  await wait('!document.querySelector("[data-authoring-review]").hidden');
  assert.match(await evaluate('document.querySelector("[data-review-content]").textContent'), /먼저 완료: A 조사, B 구현, C 검증/);
  await shot('registration-preview');
  assert.equal(await evaluate('document.querySelectorAll("[data-task]").length'), 0);
  await click('[data-publish-goal]');
  await wait('document.querySelectorAll("[data-task]").length === 4');
  await evaluate('if (document.querySelector("dialog[open]")) document.querySelector("[data-close-authoring]").click()');
  assert.match(await evaluate('document.querySelector("[data-active-summary]").textContent'), /미승인|승인된 범위와 실행 상태/);
  await click('[data-mode=list]');
  // B and D overlap: D automatically includes A/B/C, B must occur only once.
  await evaluate(`for (const row of document.querySelectorAll('[data-task]')) if (['B 구현','D 통합'].includes(row.querySelector('.task-row-name').textContent)) row.querySelector('[data-endpoint-check]').click()`);
  assert.equal(await evaluate('document.querySelectorAll("[data-endpoint-check]:checked").length'), 2);
  await click('[data-mode=graph]'); await click('[data-mode=list]');
  assert.equal(await evaluate('document.querySelectorAll("[data-endpoint-check]:checked").length'), 2);
  await click('[data-scope-preview]');
  await wait('!document.querySelector("[data-scope-approve]").disabled');
  assert.match(await evaluate('document.querySelector("[data-scope-approve]").textContent'), /미완료 4개 · 자동 선행 2개/);
  assert.equal(await evaluate('document.querySelector("[data-preview-reasons]").open'), false);
  assert.doesNotMatch(await evaluate('document.querySelector("[data-scope-preview-evidence]").innerText'), /진행 중|중단 · 확인 필요/);
  assert.equal(await evaluate('document.querySelectorAll("[data-preview-reasons] p").length'), 4);
  assert.equal(await evaluate(`[...document.querySelectorAll('[data-preview-reasons] p')].every(p => p.textContent.split('선행 작업의 완료를 기다리세요.').length <= 2)`), true);
  await shot('scope-preview');
  await click('[data-scope-approve]');
  await wait('document.querySelector("[data-scope-command]").textContent.includes("저장됨") && !document.querySelector("[data-scope-refresh]").disabled');
  await click('[data-task-detail]');
  await wait('!!document.querySelector("[data-current-summary]")');
  await shot('detail');
  await click('[data-close-detail]');
  const accessibility = [];
  for (const [width, scale] of [[1440,1],[720,2],[320,1]]) {
    // 720 CSS pixels models reflow at 200% of a 1440px browser; not a claim
    // that the browser's native zoom menu or an assistive reader was exercised.
    await command('Emulation.setDeviceMetricsOverride', {width,height:1000,deviceScaleFactor:scale,mobile:false});
    for (const page of ['work','settings']) {
      await click(`[data-page=${page}]`);
      if (page === 'settings') await click('[data-settings-tab=roles]');
      assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true, `${page} ${width}px overflow`);
      const tree = await command('Accessibility.getFullAXTree');
      const unnamed = tree.nodes.filter(n => !n.ignored && ['button','checkbox','combobox','textbox'].includes(n.role?.value) && !n.name?.value?.trim());
      assert.deepEqual(unnamed.map(n => n.role.value), [], `${page} ${width}px unnamed controls`);
      accessibility.push({page,width,scale,controls:tree.nodes.filter(n=>!n.ignored).length});
      await shot(`${page}-${width}`);
    }
  }
  await writeFile(path.join(process.env.TASK_TMP,'journey-accessibility.json'), JSON.stringify(accessibility,null,2));
  await click('[data-page=work]');
  await evaluate('document.querySelector("[data-endpoint-check]:checked").scrollIntoView({block:"center"})');
  const target = await evaluate(`(() => {
    const check=document.querySelector('[data-endpoint-check]:checked');
    check.dataset.journeyTouch=''; const r=check.getBoundingClientRect();
    return {x:r.x+r.width/2,y:r.y+r.height/2};
  })()`);
  await command('Input.dispatchTouchEvent', {type:'touchStart',touchPoints:[{...target,id:1}]});
  await command('Input.dispatchTouchEvent', {type:'touchEnd',touchPoints:[]});
  await wait('document.querySelectorAll("[data-endpoint-check]:checked").length === 1');
  await evaluate('document.querySelector("[data-journey-touch]").focus()');
  await command('Input.dispatchKeyEvent', {type:'keyDown',key:' ',code:'Space',windowsVirtualKeyCode:32});
  await command('Input.dispatchKeyEvent', {type:'keyUp',key:' ',code:'Space',windowsVirtualKeyCode:32});
  await wait('document.querySelectorAll("[data-endpoint-check]:checked").length === 2');
  assert.equal(await evaluate('document.querySelector(".detail-area").hidden'), true);
  await shot('touch-keyboard-320');
  return {};
}
