import assert from 'node:assert/strict';
import {$,sent,clearSent,save,advance,openAccounts,installSettings} from './console_account_setup.mjs';
import {document,run,flush,dispatch,move,V} from './console_dom_fixture.mjs';

await openAccounts();await installSettings();
run('settingsServer.tools={run_idle_timeout:"30m"};settingsServer.limits.human_wait="20m"');
await run('refresh(true)');await flush();
const cap=()=>$('judge-monthly-cap'),rounds=()=>$('max-fix-rounds');
const edit=(node,value)=>{node.value=value;node.focus();dispatch('input',{target:node});};
const drain=()=>run('clearTimeout(state.saveTimer);state.saveTimer=null;flushSettings()');
const confirm=accepted=>$('settings-confirm').querySelector('[data-action="settings-confirm-'+(accepted?'ok':'cancel')+'"]').click();
assert.equal(cap().value,'5');assert.match($('judge-cap-note').textContent,/PC 전체.*UTC 월.*추정.*0은 무제한/);
for(const value of ['', '-1', 'Infinity']){
 clearSent();edit(cap(),value);await save();
 assert.deepEqual(sent(),[],'invalid money was sent: '+value);
 assert.equal(cap().value,value);assert.match($('judge-cap').textContent,/유한한 금액/);
}
clearSent();edit(cap(),'2.75');await advance(499);assert.deepEqual(sent(),[]);
await advance(1);await flush();
assert.equal(sent().length,1);assert.equal(sent()[0].path,'/judge/cap');
assert.deepEqual(sent()[0].body,{monthly_usd_cap:2.75,revision:'r0'});
await run('refresh(true)');await flush();assert.equal(cap().value,'2.75');

clearSent();edit(cap(),'8');const cancelled=drain();await flush();
assert.ok($('settings-confirm'));assert.match($('settings-confirm').textContent,/PC 전체.*\$2.75.*\$8/);
 const costConfirm=$('settings-confirm').querySelector('[data-action="settings-confirm-ok"]');assert.equal(costConfirm.variant,'brand');assert.equal(costConfirm.getAttribute('appearance'),'accent');
assert.deepEqual(sent(),[],'money was saved before confirmation');
confirm(false);await cancelled;await flush();
assert.deepEqual(sent(),[]);assert.equal(cap().value,'8');assert.equal(document.activeElement,cap());
await move('/settings/execution');await move('/settings/accounts');await flush();
assert.equal(cap().value,'8','tab movement discarded the cancelled money draft');
assert.equal(run('settingsServer.judge.monthly_usd_cap'),2.75);
edit(cap(),'0');const unlimited=drain();await flush();
assert.match($('settings-confirm').textContent,/무제한/);confirm(true);await unlimited;await flush();
assert.equal(sent().at(-1).body.monthly_usd_cap,0);
await run('refresh(true)');await flush();assert.equal(cap().value,'0');

clearSent();run('settingsJudgeReplyHold=true');edit(cap(),'3');const held=drain();await flush();
assert.equal(sent().at(-1).body.monthly_usd_cap,3);
edit(cap(),'2');const current=cap();
run('settingsJudgeReplyHold=false;settingsJudgeReplyRelease()');await held;await flush();
assert.equal(cap(),current);assert.equal(cap().value,'2');assert.equal(document.activeElement,cap());
await run('refresh(true)');await flush();assert.equal(cap().value,'2','a read erased the newer money draft');
const accepted=run('settingsServer.revision');await save();
assert.equal(sent().at(-1).body.revision,accepted);assert.equal(sent().at(-1).body.monthly_usd_cap,2);
assert.equal(run('settingsReplies.at(-1)'),200);

const mode=$('judge-mode');mode.value='local';dispatch('change',{target:mode});
$('judge-url').value='http://127.0.0.1:9000/systemone';$('judge-model').value='unsaved-model';
edit(cap(),'1.5');await save();
assert.equal($('judge-mode'),mode);assert.equal(mode.value,'local');assert.equal($('judge-model').value,'unsaved-model','cap save changed the method form');
const capRevision=run('settingsServer.revision');
$('judge-settings').querySelector('[data-action="judge-settings-save"]').click();await save();
assert.equal(sent().at(-1).path,'/judge/settings');assert.equal(sent().at(-1).body.revision,capRevision);
assert.equal(run('settingsServer.judge.monthly_usd_cap'),1.5,'method save overwrote the cap');
mode.value='jev';dispatch('change',{target:mode});
$('judge-settings').querySelector('[data-action="judge-settings-save"]').click();await save();
edit(cap(),'');
$('judge-settings').querySelector('[data-action="judge-settings-cancel"]').click();await flush();
assert.equal(cap().value,'','method cancel erased an independent invalid money draft');
run('settingsServer.revision="external-cap";settingsServer.judge.monthly_usd_cap=1');edit(cap(),'0.75');await save();
assert.equal(run('settingsReplies.at(-1)'),409);assert.equal(cap().value,'1');assert.equal(run('state.saveDrafts.has("judge-cap")'),false);
clearSent();edit(cap(),'4');const afterConflict=drain();await flush();
assert.ok($('settings-confirm'),'an increase after conflict reload skipped cost confirmation');
assert.match($('settings-confirm').textContent,/PC 전체.*\$1.*\$4/);assert.deepEqual(sent(),[]);
confirm(false);await afterConflict;await flush();assert.deepEqual(sent(),[]);assert.equal(cap().value,'4');
edit(cap(),'0.5');await save();assert.equal($('settings-confirm'),null);
assert.equal(sent().at(-1).path,'/judge/cap');assert.equal(sent().at(-1).body.monthly_usd_cap,0.5);assert.equal(run('settingsReplies.at(-1)'),200);
console.log('PASS monthly cap: finite decimal/zero, delayed save, cost confirmation/cancel, tab draft, late response, method isolation, revision chain and conflict reload');

await move('/settings/execution');await flush();
assert.equal(rounds().value,'2');assert.match($('max-fix-rounds-note').textContent,/다음 round 판정/);
for(const value of ['', '0', '1.5']){
 clearSent();edit(rounds(),value);await save();assert.deepEqual(sent(),[]);
 assert.equal(rounds().value,value);assert.match($('limits-section').textContent,/양의 정수/);
}
clearSent();edit(rounds(),'1000');await advance(500);await flush();
assert.equal(sent().at(-1).body.max_fix_rounds,1000,'fix rounds had an arbitrary maximum');
await run('refresh(true)');await flush();assert.equal(rounds().value,'1000');
run('settingsHold=true');edit(rounds(),'6');const fixing=drain();await flush();
edit(rounds(),'7');const field=rounds();run('settingsHold=false;settingsRelease()');await fixing;await flush();
assert.equal(rounds(),field);assert.equal(rounds().value,'7');assert.equal(document.activeElement,field);
await run('refresh(true)');await flush();assert.equal(rounds().value,'7');await save();
await move('/settings/accounts');await move('/settings/execution');await flush();assert.equal(rounds().value,'7');
console.log('PASS fix rounds: positive integers, no artificial maximum, serialized autosave, reload and late response draft/focus');

const box=document.createElement('div'),period={requests:1,input:100,output:10,cost:'$0.0100'};
const usage={name:'Jev (TypeSafe)',today:period,month:period,all:period,pc_month_cost:'$4.2000',cap:'$5',percent:84,status:'정상',url:'https://typesafe.invalid/'};
box.innerHTML=V.judgeUsage(usage);
assert.match(box.textContent,/프로젝트 감사 사용량/);assert.match(box.textContent,/\$0.0100/);
assert.match(box.textContent,/PC 전체.*UTC.*\$4.2000.*84%/);
box.innerHTML=V.judgeLine({...usage,pc_month_cost:null,percent:null});
assert.match(box.textContent,/PC 전체.*미확인/);assert.doesNotMatch(box.textContent,/84%|\$0.0100|\$0.0000/);
console.log('PASS Jev usage scope: project audit and PC-wide UTC estimated budget differ; unavailable total is not zero');
