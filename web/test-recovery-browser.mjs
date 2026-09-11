import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';

export async function testRecoveryBrowser(evaluate, command, scratch) {
  const wait = async expression => {
    for (let n=0;n<150;n++) { if (await evaluate(expression)) return; await new Promise(r=>setTimeout(r,20)); }
    assert.fail(expression);
  };
  const setup = async (policy, lost = false) => evaluate(`(async()=>{
    const { mountShell } = await import('/shell.js');
    const { mountProjectSettings } = await import('/project-settings.js');
    window.recoveryShell = mountShell(document.querySelector('#app'));
    recoveryShell.navigate('settings'); recoveryShell.settings('execution');
    window.recoveryPolicy = ${JSON.stringify(policy)}; window.recoveryCalls = [];
    window.recoveryAPI = async (route,body) => {
      if (route === '/api/settings/query') return {Project:'recovery',Principal:'operator',AuthorityRevision:'a',Mutations:true,Defaults:{Concurrency:1,Budget:{WallMilliseconds:3600000}},CrewCeiling:{Concurrency:4,Budget:{}},ProjectCeiling:{Concurrency:4,Budget:{}}};
      if (route === '/api/flow/policy/query') return structuredClone(recoveryPolicy);
      if (route === '/api/studio/profiles/query') return [];
      recoveryCalls.push(structuredClone(body));
      if (body.CommandID !== recoveryPolicy.CommandID) recoveryPolicy = {...structuredClone(body),Revision:body.ExpectedRevision+1,Digest:Array(32).fill(1)};
      if (${lost}) throw Error('lost after commit');
      return structuredClone(recoveryPolicy);
    };
    window.recoveryView = mountProjectSettings(recoveryShell);
    recoveryView.connect('recovery',recoveryAPI); await recoveryView.refresh();
  })()`);
  await setup({Project:'recovery',Revision:0});
  await evaluate('recoveryShell.openDetail(document.querySelector("h1")); recoveryShell.navigate("settings"); recoveryShell.settings("execution")');
  for (let n=0;n<2;n++) {
    await command('Page.reload');
    await wait('!!document.querySelector("[data-page]") && !window.recoveryView');
    assert.equal(await evaluate('document.querySelector("[data-settings-tab=execution]").getAttribute("aria-current")'),'page');
    assert.equal(await evaluate('Object.entries(sessionStorage).filter(([k])=>k.includes("navigation")).map(([,v])=>JSON.parse(v))[0].detailOpen'),true,'consecutive reload retains detail visibility');
  }
  await setup({Project:'recovery',Revision:0});
  await evaluate(`document.querySelector('#policy-concurrency').value='3';document.querySelector('#policy-concurrency').dispatchEvent(new Event('input',{bubbles:true}));`);
  await command('Page.reload');
  await wait('!!document.querySelector("[data-page]") && !window.recoveryView');
  assert.equal(await evaluate('document.querySelector(".app-shell").dataset.pageCurrent'),'settings');
  await setup({Project:'recovery',Revision:1,CommandID:'someone-else',Limits:{Concurrency:2,Budget:{WallMilliseconds:3600000}},Reason:'elsewhere',Digest:Array(32).fill(1)},true);
  assert.equal(await evaluate('document.querySelector("#policy-concurrency").value'),'3');
  assert.equal(await evaluate('document.querySelector("[data-policy-save]").disabled'),true);
  assert.match(await evaluate('document.querySelector("[data-policy-compare]").textContent'),/최신:.*2.*내 변경:.*3/);
  assert.equal(await evaluate('recoveryCalls.length'),0,'refresh never auto-saves a conflict');
  await evaluate('document.querySelector("[data-policy-reapply]").click()');
  assert.equal(await evaluate('recoveryCalls.length'),0,'reapply prepares a draft; save is separate');
  await evaluate('document.querySelector("[data-policy-form]").requestSubmit()');
  await wait('!document.querySelector("[data-settings-retry]").hidden');
  const original = await evaluate('recoveryCalls[0]');
  const committed = await evaluate('structuredClone(recoveryPolicy)');
  await command('Page.reload');
  await wait('!!document.querySelector("[data-page]") && !window.recoveryView');
  await setup(committed);
  assert.equal(await evaluate('document.querySelector("[data-policy-save]").disabled'),true);
  await evaluate('document.querySelector("[data-settings-retry]").click()');
  await wait('document.querySelector("[data-settings-command]").textContent.includes("저장됨")');
  assert.deepEqual(await evaluate('recoveryCalls'),[original],'reload replays only the same command');
  assert.equal(await evaluate('recoveryPolicy.Revision'),committed.Revision,'no duplicate revision');
  await command('Emulation.setDeviceMetricsOverride',{width:320,height:900,deviceScaleFactor:1,mobile:false});
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'),true);
  const shot = await command('Page.captureScreenshot',{captureBeyondViewport:true});
  await writeFile(path.join(scratch,'recovery-320.png'),Buffer.from(shot.data,'base64'));
  // Another project gets a distinct blank draft while the prior draft remains.
  await evaluate(`(async()=>{ const {mountProjectSettings}=await import('/project-settings.js'); window.otherView=mountProjectSettings(recoveryShell); otherView.connect('other',recoveryAPI); })()`);
  assert.notEqual(await evaluate('document.querySelector("#policy-concurrency").value'),'3');
  console.log('PASS: actual page reload, draft/position restore, latest-vs-mine conflict, explicit reapply, exact result recovery and 320px');
}
