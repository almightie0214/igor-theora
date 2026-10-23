import assert from 'node:assert/strict';
import {$,openAccounts,installSettings} from './console_account_setup.mjs';
import {document,run,flush,move} from './console_dom_fixture.mjs';

await openAccounts();
await installSettings();
await move('/settings/roles');
run('modelsHold=false;modelsRelease()');
await flush();
assert.equal(document.querySelector('tbody[data-role="implementer"] tr[data-role-row] [data-col="window"]').textContent,'100','initial role window');
assert.equal(document.querySelector('tbody[data-role="reviewer"] tr[data-role-row] [data-col="window"]').textContent,'—','initial unknown role window');

const key='codex:ability', fast=[{id:'priority',name:'Fast'}];
const cases=[
 {name:'provider success',live:{provider_tokens:9000,reasoning_efforts:['high','max'],service_tiers:fast},status:{ok:true},
  stored:{context_tokens:5000,reasoning_efforts:['low'],service_tiers:[]},windowEdit:7000,effortEdit:['medium'],
  window:'9,000',windowNote:false,efforts:'high · max',effortNote:false,fast:true,windowPart:false,effortPart:false,
  payload:{context_tokens:9000,reasoning_efforts:['high','max'],service_tiers:fast}},
 {name:'item lookup failed',live:{capability_lookup_failed:true,provider_tokens:9000,reasoning_efforts:['high','max'],service_tiers:fast},status:{ok:true},
  stored:{context_tokens:5000,reasoning_efforts:['low']},
  window:'5,000',windowNote:true,efforts:'low',effortNote:true,fast:false,windowPart:true,effortPart:true,input:'5000',checked:['low'],
  payload:{context_tokens:5000,reasoning_efforts:['low'],service_tiers:null}},
 {name:'provider status failed',live:{provider_tokens:9000,reasoning_efforts:['max'],service_tiers:[]},status:{ok:false,error:'lookup failed'},
  stored:{context_tokens:6000,reasoning_efforts:['high'],service_tiers:fast},
  window:'6,000',windowNote:true,efforts:'high',effortNote:true,fast:true,windowPart:true,effortPart:true,input:'6000',checked:['high'],
  payload:{context_tokens:6000,reasoning_efforts:['high'],service_tiers:fast}},
 {name:'provider window zero',live:{provider_tokens:0,reasoning_efforts:['medium','high']},status:{ok:true},
  stored:{context_tokens:5000,reasoning_efforts:['low'],service_tiers:fast},
  window:'5,000',windowNote:true,efforts:'medium · high',effortNote:false,fast:false,windowPart:true,effortPart:false,input:'5000',checked:[],
  payload:{context_tokens:5000,reasoning_efforts:['medium','high'],service_tiers:null}},
 {name:'explicit zero and empty list',live:{capability_lookup_failed:true,provider_tokens:9000,reasoning_efforts:['max'],service_tiers:fast},status:{ok:true},
  stored:{context_tokens:5000,reasoning_efforts:['low']},windowEdit:0,effortEdit:[],
  window:'—',roleWindow:'5,000',windowNote:false,efforts:'미지원',effortNote:true,fast:false,windowPart:true,effortPart:true,input:'',checked:[],
  payload:{context_tokens:0,reasoning_efforts:[],service_tiers:null}},
 {name:'no saved value',live:{capability_lookup_failed:true,provider_tokens:9000,reasoning_efforts:['max'],service_tiers:fast},status:{ok:true},
  window:'—',windowNote:false,efforts:'미확인',effortNote:false,fast:false,windowPart:true,effortPart:true,input:'',checked:[]}
];
for(const test of cases){
 run(`closeModelPanel(false);document.activeElement=document.body;
  state.settings.models={codex:[{id:'ability',listed:true,context_tokens:12345,...${JSON.stringify(test.live)}}],status:{codex:${JSON.stringify(test.status)}}};
  state.settings.savedModels={codex:${JSON.stringify(test.stored?[{id:'ability',...test.stored}]:[])}};
  state.settings.models_shown=['${key}'];state.modelsOpen=true;state.modelsSearch='';state.modelsUsedOnly=true;
  state.windowEdits.clear();state.effortEdits.clear();
  ${test.windowEdit!==undefined?`state.windowEdits.set('${key}',${test.windowEdit});`:''}
  ${test.effortEdit!==undefined?`state.effortEdits.set('${key}',${JSON.stringify(test.effortEdit)});`:''}
  state.roleArrays.set('implementer',[{provider:'codex',model:'ability',effort:'high',service_tier:'default'}]);
  paintRole('implementer');paintShownModels();`);
 await flush();
 const row=$('models-card').querySelector(`tr[data-key="${key}"]`);
 assert.ok(row?.isConnected,test.name+' row is not connected');
 assert.equal(row.hidden,false,test.name+' row is hidden');
 // A single-role repaint does not pass pending model edits.
 assert.equal(document.querySelector('tbody[data-role="implementer"] tr[data-role-row] [data-col="window"]').textContent,test.roleWindow??test.window,test.name+' role window');
 for(const [column,text,note] of [['window',test.window,test.windowNote],['efforts',test.efforts,test.effortNote]]){
  const cell=row.querySelector(`[data-col="${column}"]`);
  assert.equal(cell.textContent,text+(note?'설정값':''),test.name+' '+column);
  assert.deepEqual(cell.querySelectorAll('small').map(node=>node.textContent),note?['설정값']:[],test.name+' '+column+' note');
 }
 assert.equal(!!row.querySelector('[data-col="fast"] [data-icon="zap"]'),test.fast,test.name+' Fast');
 const windowButton=row.querySelector('[data-edit-part="window"]'),effortButton=row.querySelector('[data-edit-part="efforts"]');
 assert.equal(!!windowButton,test.windowPart,test.name+' window button');
 assert.equal(!!effortButton,test.effortPart,test.name+' efforts button');
 if(windowButton||effortButton){
  (windowButton||effortButton).click();await flush();
  const panel=document.querySelector('.model-panel');
  assert.ok(panel?.isConnected,test.name+' popover is not connected');
  assert.equal(panel.matches(':popover-open'),true,test.name+' popover is closed');
  const input=panel.querySelector(`[data-window="${key}"]`);
  assert.equal(!!input,test.windowPart,test.name+' window control');
  if(input)assert.equal(input.value,test.input,test.name+' popover window');
  assert.equal(!!panel.querySelector('.model-efforts'),test.effortPart,test.name+' effort controls');
  assert.deepEqual(panel.querySelectorAll('[data-effort]').filter(node=>node.checked).map(node=>node.dataset.level),test.checked,test.name+' popover efforts');
 }else assert.equal(document.querySelector('.model-panel'),null,test.name+' has an edit popover');
 const capabilities=JSON.parse(run('JSON.stringify(settingsPayload("models").capabilities)'));
 assert.equal(Object.hasOwn(capabilities,key),test.payload!==undefined,test.name+' capability inclusion');
 assert.deepEqual(capabilities[key],test.payload,test.name+' saved capabilities');
 console.log('PASS model ability: '+test.name+' table, editing and saved capabilities');
}
