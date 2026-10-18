// Execute the shipped controller/views against the real settings HTTP handlers.
import assert from 'node:assert/strict';
import {document,run,flush,move} from './console_project_route_test.mjs';
const $=id=>document.getElementById(id), section=()=>$('assistant-settings');
const proto=Object.getPrototypeOf(document.createElement('div'));
proto.replaceWith=function(node){this.before(node);this.remove();};
proto.showModal=function(){this.open=true;};
proto.close=function(value=''){this.open=false;this.returnValue=value;for(const fn of this.handlers.close||[])fn();};
Object.defineProperty(proto,'disabled',{get(){return this.hasAttribute('disabled');},set(on){on?this.setAttribute('disabled',''):this.removeAttribute('disabled');}});
// Model native select initialization, which the shared minimal DOM does not provide.
Object.defineProperty(proto,'value',{configurable:true,get(){return this._value??(this.tag==='select'?(this.querySelector('[selected]')||this.querySelector('option'))?.getAttribute('value')||'':'');},set(value){this._value=value;}});
// Elements constructed by the shared fixture carry an empty own value property.
function nativeSelects(){for(const s of section()?.querySelectorAll('select')||[]){if(Object.hasOwn(s,'value'))delete s.value;if(!s.value)s.value=(s.querySelector('[selected]')||s.querySelector('option'))?.getAttribute('value')||'';}}
const calls=[];
run('globalThis').assistantSettingsNetwork=async(path,options={})=>{
 const url=new URL(path,process.argv[2]);
 calls.push({path:url.pathname,method:options.method||'GET',...(options.body?{body:JSON.parse(options.body)}:{})});
 const reply=await fetch(url,{...options,headers:{...options.headers,Origin:'http://localhost:1234'}});
 const text=await reply.text();
 return {ok:reply.ok,status:reply.status,text:async()=>text,json:async()=>JSON.parse(text)};
};
run(`
 const settingsBaseFetch=fetch;
 fetch=async(path,options={})=>{
  const url=new URL(path,location);
  if(url.pathname==='/api/settings'||url.pathname.startsWith('/settings/assistant'))return assistantSettingsNetwork(url.pathname,options);
  return settingsBaseFetch(path,options);
 };
`);
async function waitFor(check){
 const until=Date.now()+5000;
 while(!check()&&Date.now()<until){await flush();await new Promise(r=>setTimeout(r,10));}
 assert.ok(check(),'assistant settings interaction did not complete');nativeSelects();
}
const button=action=>section().querySelector(`[data-action="assistant-${action}"]`);
async function click(action){button(action).click();await waitFor(()=>!run('state.writeBusy'));}
const posts=()=>calls.filter(c=>c.method==='POST');
await move('/settings/accounts');
await waitFor(()=>!!section());
assert.equal(section().querySelector('h2').textContent,'비서');
assert.equal(button('toggle').getAttribute('aria-pressed'),'false');
await click('toggle');
assert.deepEqual(posts().at(-1),{path:'/settings/assistant',method:'POST',body:{enabled:true,mode:'sandbox',folders:[],detect_threshold:0.8}});
assert.equal(button('toggle').getAttribute('aria-pressed'),'true');
assert.equal($('assistant-mode').value,'sandbox');assert.equal($('assistant-threshold').value,'0.8');
assert.match(section().textContent,/명령은 지정 폴더와 원래 Low인 곳에만 쓴다/);
assert.match(section().textContent,/제한 없음.*승인 규칙/);
assert.equal($('assistant-rules').querySelectorAll('tr').length,2);
assert.deepEqual($('assistant-rules').querySelector('tr').children.slice(0,4).map(n=>n.textContent),['명령','["theora","status"]','예','허용']);
const folder=process.argv[3];
$('assistant-folder-new').value=folder;await click('folder-add');
assert.equal($('assistant-folders').querySelector('[data-assistant-folder]').value,folder);
$('assistant-threshold').value='0.65';await click('save');
assert.deepEqual(posts().at(-1).body,{enabled:true,mode:'sandbox',folders:[folder],detect_threshold:0.65});
assert.equal($('assistant-threshold').value,'0.65');assert.match($('assistant-settings-notice').textContent,/저장됨.*다음 비서 턴/);
// Rule writes must not erase unsaved mode/threshold edits.
$('assistant-mode').value='unrestricted';$('assistant-threshold').value='0.55';
$('assistant-rule-kind').value='send';$('assistant-rule-target').value='["mail.<send>"]';$('assistant-rule-action').value='deny';$('assistant-rule-outside').value='false';
await click('rule-add');
const rule={kind:'send',target:['mail.<send>'],outside:false,action:'deny'};
assert.deepEqual(posts().at(-1),{path:'/settings/assistant/rule',method:'POST',body:{op:'add',rule}});
assert.equal($('assistant-rules').querySelectorAll('tr').length,3);
assert.deepEqual($('assistant-rules').querySelectorAll('tr').at(-1).children.slice(0,4).map(n=>n.textContent),['MCP 쓰기','["mail.<send>"]','아니오','거부']);
assert.equal($('assistant-rules').querySelector('send'),null);
assert.equal($('assistant-mode').value,'unrestricted');assert.equal($('assistant-threshold').value,'0.55');
await click('save');
assert.deepEqual(posts().at(-1).body,{enabled:true,mode:'unrestricted',folders:[folder],detect_threshold:0.55});
assert.equal($('assistant-mode').value,'unrestricted');assert.equal($('assistant-rules').querySelectorAll('tr').length,3);
$('assistant-rules').querySelectorAll('tr').at(-1).querySelector('button').click();await waitFor(()=>!run('state.writeBusy'));
assert.deepEqual(posts().at(-1),{path:'/settings/assistant/rule',method:'POST',body:{op:'delete',rule}});
assert.equal($('assistant-rules').querySelectorAll('tr').length,2);
// Invalid folder and rule responses stay inline with draft inputs intact.
$('assistant-folder-new').value='not-an-absolute-folder';await click('folder-add');await click('save');
assert.match($('assistant-settings-error').textContent,/existing absolute directory/);
assert.equal($('assistant-folders').querySelectorAll('[data-assistant-folder]').length,2);
$('assistant-folders').querySelectorAll('button').at(-1).click();await flush();
$('assistant-rule-kind').value='send';$('assistant-rule-outside').value='true';$('assistant-rule-target').value='["mail"]';await click('rule-add');
assert.match($('assistant-settings-error').textContent,/outside/);
assert.equal($('assistant-rule-target').value,'["mail"]');assert.equal($('assistant-rules').querySelectorAll('tr').length,2);
$('assistant-folders').querySelector('button').click();await flush();await click('save');
assert.deepEqual(posts().at(-1).body.folders,[]);assert.equal($('assistant-folders').children.length,0);
// Disable explicitly warns about rule deletion; cancellation makes no write.
let count=posts().length;
button('toggle').click();await flush();assert.equal($('settings-confirm').open,true);
assert.match($('settings-confirm').textContent,/모든 승인 규칙도 삭제/);
$('settings-confirm').querySelector('[data-action="settings-confirm-cancel"]').click();await flush();
assert.equal(posts().length,count);assert.equal(button('toggle').getAttribute('aria-pressed'),'true');
button('toggle').click();await flush();$('settings-confirm').querySelector('[data-action="settings-confirm-ok"]').click();await waitFor(()=>button('toggle').getAttribute('aria-pressed')==='false'&&!run('state.writeBusy')&&!$('settings-confirm'));
assert.deepEqual(posts().at(-1).body,{enabled:false,mode:'sandbox',folders:[],detect_threshold:0.8});
assert.equal(button('toggle').getAttribute('aria-pressed'),'false');assert.equal($('assistant-rules'),null);
console.log('PASS assistant settings DOM/API: enable defaults, modes, folders, threshold, rule add/delete, request bodies, refreshed DOM, invalid drafts and disable confirmation');
console.log(`Assistant settings environment: ${process.version} ${process.platform}/${process.arch}; shipped console.js/views.js; real loopback HTTP handlers with isolated temporary config and fake Low labels; layout and live accounts NOT tested`);
