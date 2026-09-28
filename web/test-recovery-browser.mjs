import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';

// Real page reload plus the surviving scoped-control UI and its write-ahead
// journal. Removing the budget page must not remove exact-command recovery.
export async function testRecoveryBrowser(evaluate, command, scratch) {
  const wait = async expression => { for (let n=0;n<150;n++) { if (await evaluate(expression)) return; await new Promise(r=>setTimeout(r,20)); } assert.fail(expression); };
  const setup = async (receipt = null, lost = false) => evaluate(`(async()=>{
    const { mountShell } = await import('/shell.js');
    const { mountScope } = await import('/scope.js');
    window.recoveryShell = mountShell(document.querySelector('#app'));
    recoveryShell.setProject('recovery'); recoveryShell.navigate('work');
    window.recoveryReceipt=${JSON.stringify(receipt)}; window.recoveryCalls=[];
    const api=async(route,body)=>{
      if(route==='/api/execution/control/query') return {Project:'recovery',ScopeRevision:1,Pause:{Project:'recovery',Revision:0,Paused:false},Targets:[{Target:{Kind:'project'},Action:recoveryReceipt?'start':'stop',Reason:recoveryReceipt?'self_stopped':'execution_enabled',Intent:{State:recoveryReceipt?'stopped':'started',Generation:recoveryReceipt?.Generation||0}}]};
      recoveryCalls.push(structuredClone(body));
      if(route!=='/api/execution/control/stop') throw Error('unexpected mutation');
      recoveryReceipt ??= {CommandID:body.CommandID,Target:{Kind:'project'},Active:true,Generation:body.ExpectedGeneration+1};
      if(${lost}) throw Error('response lost after accepted stop');
      return structuredClone(recoveryReceipt);
    };
    window.recoveryView=mountScope(recoveryShell);recoveryView.connect('recovery',api);await recoveryView.refresh();
  })()`);
  await setup(null,true);
  await evaluate('document.querySelector("[data-scope-stop]").click()');
  await wait('!!document.querySelector("[data-scope-retry]")');
  const original=await evaluate('structuredClone(recoveryCalls[0])');
  const accepted=await evaluate('structuredClone(recoveryReceipt)');
  await evaluate('recoveryShell.openDetail(document.querySelector("h1"));recoveryShell.navigate("settings");recoveryShell.settings("roles");document.querySelector("[data-open-theme]").click();document.querySelector("#theme-popover [data-theme-choice=ocean]").click()');
  for (let n=0;n<2;n++) {
    await command('Page.reload');
    await wait('!!document.querySelector("[data-page]") && !window.recoveryView');
    assert.equal(await evaluate('document.querySelector("[data-settings-tab=roles]").getAttribute("aria-current")'),'page');
    assert.equal(await evaluate('document.documentElement.dataset.theme'),'ocean');
    assert.equal(await evaluate('Object.entries(sessionStorage).filter(([k])=>k.includes("navigation")).map(([,v])=>JSON.parse(v))[0].detailOpen'),true);
  }
  await setup(accepted);
  assert.equal(await evaluate('recoveryCalls.length'),0,'opening or reconnecting never replays a write');
  assert.equal(await evaluate('!!document.querySelector("[data-scope-retry]")'),true);
  await evaluate('document.querySelector("[data-scope-retry]").click()');
  await wait('!!document.querySelector("[data-scope-start]") && !document.querySelector("[data-scope-retry]")');
  assert.deepEqual(await evaluate('recoveryCalls'),[original],'explicit retry reuses the exact command after reload');
  assert.deepEqual(await evaluate('recoveryReceipt'),accepted,'replay does not create another stop generation');
  assert.equal(await evaluate('(async()=>{const {ScopeController}=await import("/scope-model.js");return new ScopeController("other",()=>{},()=>{}).command.state;})()'),'idle','pending commands are project isolated');
  assert.equal(await evaluate('document.querySelector("[data-settings-tab=execution], [data-policy-form]")'),null);
  await command('Emulation.setDeviceMetricsOverride',{width:320,height:900,deviceScaleFactor:1,mobile:false});
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'),true);
  const shot=await command('Page.captureScreenshot',{captureBeyondViewport:false});
  await writeFile(path.join(scratch,'recovery-320.png'),Buffer.from(shot.data,'base64'));
  console.log('PASS: real reload, navigation/detail/theme restore, explicit exact stop recovery, project isolation and 320px');
}
