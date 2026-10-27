import assert from 'node:assert/strict';
import {$,sent,clearSent,save,openAccounts,installSettings} from './console_account_setup.mjs';
import {document,run,flush,dispatch,move} from './console_dom_fixture.mjs';

await openAccounts();await installSettings();
run(`settingsServer.tools={run_idle_timeout:'30m'};
 const commandFetch=fetch;
 fetch=async(path,options={})=>{
  const result=await commandFetch(path,options);
  if(path==='/settings/limits'&&result.status===200){
   const body=JSON.parse(options.body);
   settingsServer.limits={max_parallel_tasks:body.max_parallel_tasks,compaction_percent:body.compaction_percent};
   settingsServer.tools={run_idle_timeout:body.run_idle_timeout};
  }
  return result;
 };`);
await run('refresh(true)');await move('/settings/execution');await flush();
const input=()=>$('run-idle-timeout');
assert.equal(input().value,'30m');
assert.equal(document.querySelector('label[for="run-idle-timeout"]').textContent,'명령 무출력 한도');
input().value='1h15m';dispatch('input',{target:input()});await save();
assert.deepEqual(sent().at(-1).body,{max_parallel_tasks:2,compaction_percent:50,run_idle_timeout:'1h15m'});
await run('refresh(true)');await flush();assert.equal(input().value,'1h15m');
clearSent();
input().focus();input().value='2h';dispatch('input',{target:input()});
run('settingsHold=true');const pending=run('clearTimeout(state.saveTimer);state.saveTimer=null;flushSettings()');await flush();
input().value='3h';dispatch('input',{target:input()});
run('settingsHold=false;settingsRelease()');await pending;await flush();
assert.equal(input().value,'3h');assert.equal(run('state.settings.tools.run_idle_timeout'),'3h');
await run('refresh(true)');await flush();assert.equal(input().value,'3h');assert.equal(document.activeElement,input());
await save();assert.equal(sent().at(-1).body.run_idle_timeout,'3h');
run('settingsStatus=400');input().value='invalid';dispatch('input',{target:input()});await save();
assert.equal(input().value,'invalid');assert.match($('limits-section').querySelector('.model-error').textContent,/test refusal/);
run('settingsStatus=409;settingsServer.tools.run_idle_timeout="4h"');input().value='5h';dispatch('input',{target:input()});await save();
assert.equal(input().value,'4h');assert.equal(run('state.saveDrafts.has("limits")'),false);
console.log('PASS command idle timeout settings: read, autosave, newer draft, error and conflict');
