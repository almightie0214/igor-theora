import assert from 'node:assert/strict';
import {withBackendBrowser} from './backend-browser-driver.mjs';

// Read the existing local server; no fixture server or project registration.
await withBackendBrowser({origin:process.env.THEORA_TEST_ORIGIN,project:process.env.THEORA_TEST_PROJECT,displayName:process.env.THEORA_TEST_NAME,localBypass:true},async({evaluate,wait,command})=>{
  await evaluate('document.querySelector("[data-open-connect]").click()');
  await wait('document.querySelector(".project-picker").open && document.querySelector("[data-project-recent] button") !== null');
  assert.equal(await evaluate('document.querySelector("[data-project-advanced]")'),null);
  assert.equal(await evaluate('document.querySelector(".project-picker").textContent.includes("서버 인증")'),false);
  await evaluate('document.querySelector("[data-project-pick]").click()');
  await wait('!document.querySelector("[data-folder-browser]").hidden && !document.querySelector("[data-folder-select]").disabled');
  assert.equal(await evaluate('document.querySelector("[data-folder-path]").value.length > 0'),true);
  await evaluate('document.querySelector("[data-folder-cancel]").click()');
  await evaluate('document.querySelector("[data-project-status]").textContent="이전 연결 실패"; document.querySelector("[data-project-close]").click(); document.querySelector("[data-open-connect]").click()');
  await wait('document.querySelector("[data-project-pick]").disabled === false');
  assert.equal(await evaluate('document.querySelector("[data-project-status]").textContent'),'','reopening clears an old failure');
  await evaluate('document.querySelector("[data-project-recent] button").click()');
  await wait('!document.querySelector(".project-picker").open');
  assert.equal(await evaluate('document.querySelector("[data-project-status]").textContent'),'');
  await evaluate(`(async()=>{const response=await fetch('/api/crew/current',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({Project:${JSON.stringify(process.env.THEORA_TEST_PROJECT)}})}); const current=await response.json(); sessionStorage.setItem('theora.recovery:["role-drafts",${JSON.stringify(process.env.THEORA_TEST_PROJECT)}]',JSON.stringify({drafts:[['fixer',{route:{Role:'fixer',Provider:'',Protocol:'',Model:'',Effort:'',Tier:'',RequiredCapabilities:[]},revision:current.Revision,dirty:true}]]}));})()`);
  await command('Page.reload');
  await wait(`document.querySelector('[data-project]')?.textContent === ${JSON.stringify(process.env.THEORA_TEST_NAME)} && document.querySelector('[data-list-status]')?.textContent.includes('목표')`);
  await evaluate('document.querySelector("[data-page=settings]").click(); document.querySelector("[data-settings-tab=roles]").click()');
  await wait('!document.querySelector("[data-role-refresh]").disabled');
  assert.equal(await evaluate('document.querySelector("[data-role-card=fixer] [data-role-state]").textContent'),'미저장 변경');
  assert.equal(await evaluate(`JSON.parse(sessionStorage.getItem('theora.recovery:["role-drafts",${JSON.stringify(process.env.THEORA_TEST_PROJECT)}]')).drafts.some(([id,draft])=>id==='fixer'&&draft.dirty&&draft.route.Model==='')`),true,'reconnect retains the actual draft');
});
console.log('PASS: visible directory browser, cancel, recent-project open and reload with retained role draft');
