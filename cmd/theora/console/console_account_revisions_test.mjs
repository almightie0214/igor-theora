import assert from 'node:assert/strict';
import {$,sent,clearSent,save,first,pick,openAccounts,installSettings} from './console_account_setup.mjs';
import {run,flush,dispatch,move} from './console_dom_fixture.mjs';
await openAccounts();await installSettings();
run('settingsServer.tools={run_idle_timeout:"30m"};settingsServer.limits.human_wait="20m";settingsServer.assistant={...settingsServer.assistant,name:"",folders:[]};settingsServer.models_shown.push("codex:extra");modelsHold=false');
const cap=()=>$('judge-monthly-cap');
const edit=(node,value)=>{node.value=value;dispatch('input',{target:node});};
const confirm=accepted=>$('settings-confirm').querySelector('[data-action="settings-confirm-'+(accepted?'ok':'cancel')+'"]').click();
async function seedDraft(failed=false){
 run('settingsServer.judge={...settingsServer.judge,mode:"jev",provider:"typesafe",model:"jev-preview",url:"",monthly_usd_cap:5};state.settingsDirty=true');
 await move('/settings/accounts');await run('refresh(true)');await flush();clearSent();
 if(failed){run('settingsStatus=400');edit(cap(),'4');await save();run('settingsStatus=200');assert.equal(run('state.saveMarks.get("judge-cap").phase'),'error');}
 else{edit(cap(),'8');const saving=run('clearTimeout(state.saveTimer);state.saveTimer=null;flushSettings()');await flush();confirm(false);await saving;}
 assert.ok(run('state.saveDrafts.has("judge-cap")'));
}
for(const [kind,failed] of [['limits',false],['cache',true],['assistant',false],['rule',true]]){
 await seedDraft(failed);
 const before=run('settingsServer.revision'),draft=run('state.saveDrafts.get("judge-cap").revision');assert.equal(draft,before);
 if(['limits','cache'].includes(kind)){
  await move('/settings/execution');edit($(kind==='limits'?'max-parallel-tasks':'chat-minutes'),kind==='limits'?'12':'13');await save();
 }else{
  await move('/settings/chat');
  if(kind==='assistant'){$('assistant-name').value='saved name';$('assistant-settings').querySelector('[data-action="assistant-save"]').click();}
  else{$('assistant-rule-target').value='git show';$('assistant-settings').querySelector('[data-action="assistant-rule-add"]').click();}
  await flush();
 }
 const published=run('settingsServer.revision');assert.notEqual(published,before,kind+' did not save');
 assert.equal(run('settingsReplies.at(-1)'),200,kind+' save was rejected');
 assert.equal(run('state.saveDrafts.get("judge-cap").revision'),published,kind+' left the preserved draft on its old revision');
 await move('/settings/accounts');await flush();assert.equal(cap().value,failed?'4':'8');
 edit(cap(),'2');await save();
 assert.equal(sent().at(-1).path,'/judge/cap');assert.equal(sent().at(-1).body.revision,published);
 assert.equal(run('settingsReplies.at(-1)'),200,kind+' caused a self-conflict');assert.equal(run('settingsServer.judge.monthly_usd_cap'),2);
 assert.equal(run('state.saveDrafts.has("judge-cap")'),false);
}
console.log('PASS revision chains: cancelled/failed cap draft survives limits, cache, assistant profile and rule saves across tabs');

await seedDraft();const old=run('state.saveDrafts.get("judge-cap").revision');
await move('/settings/roles');await flush();
run('settingsServer.revision="external-before-role";settingsServer.judge.monthly_usd_cap=3');
first().querySelector('.model-name').click();await flush();pick(first(),'codex:extra');await save();assert.equal(run('settingsReplies.at(-1)'),200,'role-local before comparison must still allow an unrelated external edit');
assert.equal(run('state.saveDrafts.get("judge-cap").revision'),old,'role save linked a revision it never read');
await move('/settings/accounts');edit(cap(),'2');await save();
assert.equal(run('settingsReplies.at(-1)'),409);assert.equal(run('settingsServer.judge.monthly_usd_cap'),3);
console.log('PASS external-before-role: role-local success does not rebase an older cap draft over an external edit');

await seedDraft();const beforeCancel=run('state.saveDrafts.get("judge-cap").revision');
run('settingsServer.revision="external-before-cancel";settingsServer.judge.monthly_usd_cap=3');
$('judge-settings').querySelector('[data-action="judge-settings-cancel"]').click();await flush();
assert.equal(cap().value,'8');assert.equal(run('state.saveDrafts.get("judge-cap").revision'),beforeCancel);
edit(cap(),'2');await save();assert.equal(run('settingsReplies.at(-1)'),409);assert.equal(run('settingsServer.judge.monthly_usd_cap'),3);
console.log('PASS method cancel read: independent cap draft keeps its own baseline across an accepted external snapshot');

for(const kind of ['method','role']){
 await seedDraft();
 run('settingsAfterWrite=()=>{settingsAfterWrite=null;settingsServer.revision="external-after-write";settingsServer.judge.monthly_usd_cap=3;}');
 if(kind==='method'){
  const mode=$('judge-mode');mode.value='local';dispatch('change',{target:mode});$('judge-url').value='http://127.0.0.1:9000/systemone';$('judge-model').value='local';
  $('judge-settings').querySelector('[data-action="judge-settings-save"]').click();await save();
 }else{await move('/settings/roles');await flush();first().querySelector('.model-name').click();await flush();pick(first(),'codex:sol');await save();}
 assert.equal(run('settingsReplies.at(-1)'),200);
 assert.notEqual(run('state.saveDrafts.get("judge-cap").revision'),'external-after-write','snapshot read became the published revision');
 await move('/settings/accounts');
 if(kind==='method'){$('judge-mode').value='jev';dispatch('change',{target:$('judge-mode')});}
 edit(cap(),'2');await save();
 assert.equal(run('settingsReplies.at(-1)'),409);assert.equal(run('settingsServer.judge.monthly_usd_cap'),3);
}
console.log('PASS post-write snapshot: method and role replies distinguish published revision from a later external settings snapshot');

await seedDraft();edit(cap(),'4.5');
run('settingsJudgeReplyHold=true;settingsAfterWrite=()=>{settingsAfterWrite=null;settingsServer.revision="external-after-cap";settingsServer.judge.monthly_usd_cap=3;}');
const saving=run('clearTimeout(state.saveTimer);state.saveTimer=null;flushSettings()');await flush();
edit(cap(),'4');run('settingsJudgeReplyHold=false;settingsJudgeReplyRelease()');await saving;await flush();await save();
assert.equal(run('settingsReplies.at(-1)'),409);assert.equal(run('settingsServer.judge.monthly_usd_cap'),3);
assert.notEqual(sent().at(-1).body.revision,'external-after-cap');
console.log('PASS cap successor: a later snapshot cannot authorize overwriting an external cap edit');

await move('/settings/execution');const queuedRevision=run('state.settings.revision');
edit($('max-parallel-tasks'),String(Number($('max-parallel-tasks').value)+1));
run('settingsServer.revision="external-queued-limit";settingsServer.limits.human_wait="35m"');await run('refresh(true)');await flush();await save();
assert.equal(sent().at(-1).body.revision,queuedRevision);assert.equal(run('settingsReplies.at(-1)'),409);assert.equal(run('settingsServer.limits.human_wait'),'35m');
console.log('PASS queued limit: a read during the autosave delay cannot authorize an older input snapshot over an external edit');
