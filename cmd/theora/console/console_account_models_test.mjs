import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {$,providerRows,table,row,box,role,pick,openAccounts,installSettings} from './console_account_setup.mjs';
import {document,run,flush,V,apiOverrides,boot,baseFor,dispatch,viewport,viewportEvent} from './console_dom_fixture.mjs';

await openAccounts();
await installSettings();

// Comparison candidates are the saved settings list, not a live provider query.
Object.getPrototypeOf(document.createElement('dialog')).showModal=function(){this.open=true;this.setAttribute('open','');};
run(`const compareFetch=fetch;fetch=async(path,options={})=>{
 const url=new URL(path,location);
 if(url.pathname==='/api/settings'){if(url.search)throw new Error('comparison requested profile refresh');return {ok:true,status:200,json:async()=>({models:{codex:[{id:'saved-only',listed:true,reasoning_efforts:['none','low','medium','high','xhigh','max'],service_tiers:[{id:'priority',name:'Fast'}]}],claude:[{id:'opus',reasoning_efforts:['low','medium','high','xhigh','max'],service_tiers:[]},{id:'unknown'}],xai:[]}})};}
 if(url.pathname==='/api/compare/candidates')return {ok:true,status:200,json:async()=>({rows:[],total:0})};
 return compareFetch(path,options);
};`);
const modelReads=run('modelsReads');await run('compareDialog()');await flush();
for(const arm of document.querySelectorAll('.compare-arm')){assert.equal(arm.querySelector('.model-name').querySelector('[data-icon=down]'),null);assert.deepEqual(arm.querySelectorAll('[data-pick]').map(n=>n.dataset.pick),['codex:saved-only','claude:opus','claude:unknown']);}
assert.equal(run('modelsReads'),modelReads);
const arm=document.querySelector('.compare-arm'),chooseArm=key=>arm.querySelectorAll('[data-pick]').find(n=>n.dataset.pick===key).click();
chooseArm('claude:opus');assert.deepEqual(arm.querySelector('[name="effort"]').children.map(n=>n.getAttribute('value')),['low','medium','high','xhigh','max']);assert.equal(arm.querySelector('.fast-toggle').hidden,true);
chooseArm('codex:saved-only');assert.equal(arm.querySelector('.fast-toggle').hidden,false);assert.equal(arm.querySelector('.model-name').querySelector('[data-icon=down]'),null);
assert.deepEqual(arm.querySelector('[name="effort"]').children.map(n=>n.getAttribute('value')),['none','low','medium','high','xhigh','max']);
arm.querySelector('[name="effort"]').value='none';chooseArm('claude:opus');assert.equal(arm.querySelector('[name="effort"]').value,'none');assert.match(arm.textContent,/none · 지원 목록에 없음/);
chooseArm('claude:unknown');assert.equal(arm.querySelector('[name="effort"]').children.length,1);assert.equal(arm.querySelector('[name="effort"]').value,'none');assert.match(arm.textContent,/지원 미확인/);assert.equal(arm.querySelector('.fast-toggle').hidden,true);
{
 const dialog=$('compare-dialog'),trigger=arm.querySelector('.model-name');
 trigger.click();await flush();
 const inner=arm.querySelector('.model-menu'),choice=document.activeElement;
 viewport.height=410;viewport.offsetTop=40;viewportEvent('resize');viewportEvent('scroll');
 assert.equal(inner.matches(':popover-open'),true);assert.equal(document.activeElement===choice,true);
 const escape={target:choice,key:'Escape',defaultPrevented:false,preventDefault(){this.defaultPrevented=true;},stopPropagation(){}};
 dispatch('keydown',escape);await flush();
 assert.equal(inner.matches(':popover-open'),false);assert.equal(dialog.open,true,'inner Escape canceled the comparison form');assert.equal(document.activeElement===trigger,true);
 choice.focus();assert.equal(document.activeElement===trigger,true,'closed inner menu accepted focus');
 const id=dialog.querySelector('[name="id"]'),effort=arm.querySelector('[name="effort"]');id.value='draft-comparison';
 trigger.click();await flush();
 // Tab's native default moves to the next field; this fixture supplies that focus transfer.
 dispatch('keydown',{target:document.activeElement,key:'Tab'});effort.focus();
 assert.equal(inner.matches(':popover-open'),true);assert.equal(document.activeElement===effort,true);
 const outsideEscape={target:effort,key:'Escape',defaultPrevented:false,preventDefault(){this.defaultPrevented=true;},stopPropagation(){}};
 dispatch('keydown',outsideEscape);await flush();
 assert.equal(inner.matches(':popover-open'),false,'Tab out left the inner menu without Escape ownership');
 assert.equal(outsideEscape.defaultPrevented,true);assert.equal(dialog.open,true);assert.equal($('compare-dialog')===dialog,true);
 assert.equal(dialog.querySelector('[name="id"]')===id,true);assert.equal(id.value,'draft-comparison');assert.equal(effort.value,'none');assert.equal(document.activeElement===trigger,true);
 const cancel=dialog.querySelector('[data-action="compare-cancel"]');cancel.click();await flush();assert.equal(dialog.isConnected,false);
}
console.log('PASS role and comparison capabilities: five Claude levels, confirmed Codex Fast only, unknown current value, unsupported value preserved and editable; comparison reads saved settings only');

const coralModels={codex:[{id:'sol'}],claude:[{id:'opus'}],xai:[{id:'grok'}],coral:[{id:'deepseek',listed:true,context_tokens:1048576,reasoning_efforts:['low','high','max']}]};
box.innerHTML=V.modelMenu('implementer','coral:deepseek',coralModels);
assert.deepEqual(box.querySelectorAll('[role="group"]').map(n=>n.getAttribute('aria-label')),['Codex','Claude','xAI','Coral','순서']);
assert.equal(box.querySelector('[data-pick="coral:deepseek"]').getAttribute('aria-selected'),'true');
box.innerHTML=V.shownModelsCard(coralModels,['coral:deepseek'],{});
assert.deepEqual(box.querySelectorAll('tbody[data-provider]').map(n=>n.querySelector('strong').textContent),['Codex','Claude','xAI','Coral']);
assert.equal(box.querySelector('[data-shown="coral:deepseek"]').checked,true);
{
 const part=(key,name)=>box.querySelector(`[data-model-edit="${key}"][data-edit-part="${name}"]`);
 box.innerHTML=V.shownModelsCard({codex:[{id:'half',provider_tokens:200,reasoning_efforts:null}]},['codex:half'],{});
 assert.equal(part('codex:half','window'),null,'a provider window offered an edit button');
 assert.ok(part('codex:half','efforts'),'an unknown strength list offered no edit button');
 assert.equal(box.querySelector('td[data-col=window]').textContent,'200','the provider window is not shown in its thousands');
 box.innerHTML=V.shownModelsCard({codex:[{id:'half',provider_tokens:0,reasoning_efforts:['low','max']}]},['codex:half'],{});
 assert.ok(part('codex:half','window'),'a missing provider window offered no edit button');
 assert.equal(part('codex:half','efforts'),null,'a provided strength list offered an edit button');
 box.innerHTML=V.shownModelsCard({codex:[{id:'half',provider_tokens:0,reasoning_efforts:['low','max']}]},['codex:half'],{},{},{'codex:half':['low']});
 assert.equal(box.querySelector('td[data-col=efforts]').textContent,'low · max','a provided list lost to the typed one');
 assert.equal(box.querySelector('td[data-col=window]').textContent,'—','an unset window did not draw its empty mark');
}
console.log('PASS models table: provider groups after existing providers, 쓰는 모델만 and search narrowing, roles cell, edit panel typing, 측정 fill and cancel, measured values saved');
run(`Object.assign(accountLimits.find(q=>q.key==='coral'),{credits:'$34.14',observed_at:'2026-10-20T12:00:00Z'});accountQuotas();`);
const coralUse=()=>row('coral').querySelector('.quota-use');
const coralBalance=()=>coralUse().querySelector('.quota-balance');
assert.equal(coralUse().querySelectorAll('.quota-balance').length,1);
assert.match(coralBalance().textContent,/잔액 \$34\.14/);assert.match(coralBalance().textContent,/관측/);
assert.doesNotMatch(row('coral').querySelector('.account-detail').textContent,/\$34\.14/);
run(`Object.assign(accountLimits.find(q=>q.key==='coral'),{error:'balance query failed',error_at:'2026-10-20T12:01:00Z'});accountQuotas();`);
assert.equal(coralUse().querySelectorAll('.quota-balance').length,1);
assert.match(coralBalance().textContent,/잔액 \$34\.14/);assert.match(coralBalance().textContent,/관측/);
const coralErrors=coralUse().querySelectorAll('.stale');
assert.equal(coralErrors.length,1);assert.equal(coralErrors[0].getAttribute('data-tip'),'balance query failed');
assert.equal(coralBalance().contains(coralErrors[0]),false);
console.log('PASS Coral account table keeps last balance and observation/error after refresh failure');

const extraProvider={id:'orca',name:'Orca',login:false,key:true,connected:true};
V.setProviderSource(()=>[...providerRows,extraProvider]);
box.innerHTML=V.accountDialog();
assert.equal(box.querySelector('[data-action="provider-connect"][data-provider="orca"]'),null);
assert.equal(box.querySelector('[data-action="provider-key-open"][data-provider="orca"]').querySelector('.button-label').textContent,'API');
assert.equal(box.querySelector('[data-action="provider-key-open"][data-provider="orca"]').getAttribute('aria-label'),'Orca API 키');
for(const [login,key] of [[true,true],[true,false],[false,true]]){
 const renamed={...extraProvider,name:'Ocean & <Blue>',login,key};
 V.setProviderSource(()=>[renamed,...providerRows]);
 document.querySelector('[data-action="account-add"]').click();const dialog=$('account-dialog');
 const choice=dialog.querySelector('#account-choices'),connect=choice.querySelector('[data-action="provider-connect"][data-provider="orca"]'),api=choice.querySelector('[data-action="provider-key-open"][data-provider="orca"]');
 assert.equal(choice.querySelector('strong').textContent,renamed.name);
 assert.equal(!!connect,login);assert.equal(!!api,key);
 if(connect)assert.equal(connect.getAttribute('aria-label'),renamed.name+' 로그인');
 if(api){
  assert.equal(api.getAttribute('aria-label'),renamed.name+' API 키');api.click();
  assert.equal($('account-title').textContent,renamed.name+' API 키');assert.equal($('key-workspace').hidden,true);
  assert.equal($('claude-key-form').dataset.provider,'orca');assert.equal(document.activeElement,$('claude-key-input'));
 }
 dialog.close();await flush();
}
V.setProviderSource(()=>[...providerRows,extraProvider]);
box.innerHTML=V.accountGroups({accounts:[{provider:'orca',key:'orca',rank:1,name:'API key',kind:'api_key',connected:true}],credits:{}});
assert.equal(box.querySelector('tbody[data-provider="orca"] strong').textContent,'Orca');
assert.ok(box.querySelector('tr[data-account="orca"]'));
V.setProviderSource(()=>[...providerRows,{...extraProvider,connected:false}]);
assert.equal(V.providerIDs().includes('orca'),false);
box.innerHTML=V.accountGroups({accounts:[],credits:{}});
assert.equal(box.querySelector('tbody[data-provider="orca"]'),null);
for(const asset of ['views.js','console.js','design.js'])assert.doesNotMatch(await readFile(new URL('./console/'+asset,import.meta.url),'utf8'),/(['"])coral\1/,'provider IDs must come from the snapshot');
console.log('PASS registered provider: key-only Orca dialog and account group; no Coral ID literals in UI');

// A fresh controller on /usage must bind the source before it receives its base.
apiOverrides.set('/api/usage',{available:true,home_available:true,from:'2026-01-01T00:00:00Z',to:'2026-01-02T00:00:00Z',zone:'UTC',bucket:'day',by:'provider',filters:{},facets:{},total:{coverage:{total:0}},rows:[],series:[],quotas:[],observations:[],relations:[]});
apiOverrides.set('/api/quotas',[{provider:'orca',key:'orca',rank:1,name:'API key',kind:'api_key',connected:true,windows:[]}]);
boot('http://fixture.invalid/usage');await flush();
const usageBase=baseFor('A');usageBase.snapshot.providers=[extraProvider,...providerRows];
await run('screenBase('+JSON.stringify({sources:[usageBase]})+')');await flush();
assert.match($('quota-card').textContent,/Orca · API key/);
assert.deepEqual(Array.from(V.providerIDs()),['orca','codex','claude','xai','coral']);
await run('screenRows('+JSON.stringify({source:'A',providers:[{...extraProvider,name:'Ocean'},...providerRows]})+')');await flush();
assert.match($('quota-card').textContent,/Ocean · API key/);
console.log('PASS /usage direct entry: snapshot names are available without settings and follow later snapshots');
