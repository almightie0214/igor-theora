import assert from 'node:assert/strict';
import {boot,flush,run,$,document,body,storage,windowHandlers} from './console_dom_fixture.mjs';

const commands=[],listeners=new Map();
const webview={postMessage:message=>commands.push(message),addEventListener:(name,fn)=>listeners.set(name,fn)};
const state=data=>listeners.get('message')({data});
boot('http://fixture.invalid/tasks',undefined,false,null,webview);await flush();
assert.deepEqual(commands,['titlebar']);
assert.equal($('window-controls').hidden,true);
state('unknown');assert.equal($('window-controls').hidden,true);
const collapse=$('collapse');collapse.focus();
state('restored');await flush();
for(const id of ['minimize','maximize','close'])assert.equal($('window-'+id).checkVisibility(),true);
assert.equal(document.activeElement,collapse,'entering the window must retain sidebar button focus');
for(const id of ['minimize','maximize','close'])$('window-'+id).click();
assert.deepEqual(commands,['titlebar','minimize','maximize','close']);
for(const [message,label,icon] of [['maximized','이전 크기로 복원','restore'],['restored','최대화','maximize']]) {
 state(message);
 const button=$('window-maximize');
 assert.equal(button.getAttribute('aria-label'),label);assert.equal(button.dataset.tip,label);
 assert.equal(button.querySelector('wa-icon').getAttribute('name'),icon);
}
collapse.click();
assert.equal(body.classList.contains('collapsed'),true);
assert.equal(storage.get('sidebarFold'),'true');
assert.equal(collapse.getAttribute('aria-expanded'),'false');
collapse.click();
assert.equal(body.classList.contains('collapsed'),false);
assert.equal(storage.get('sidebarFold'),'false');
assert.equal(collapse.getAttribute('aria-expanded'),'true');
storage.set('sidebarFold','true');
boot('http://fixture.invalid/tasks',undefined,false,null,webview);await flush();state('maximized');
assert.equal(body.classList.contains('collapsed'),true);
assert.equal($('collapse').getAttribute('aria-expanded'),'false');
$('collapse').click();
console.log('PASS window: host confirmation enables controls, sends window commands, updates state names/icons/tooltips and retains sidebar focus/actions/storage');

boot('http://fixture.invalid/tasks');await flush();
windowHandlers.message?.({data:'restored'});
assert.equal($('window-controls').hidden,true);
console.log('PASS window: browser message events cannot enable host controls');

for(const hosted of [false,true]) {
 boot('http://fixture.invalid/tasks',undefined,false,null,hosted?webview:null);await flush();
 if(hosted)state('restored');
 // Computed backgrounds are browser inputs, not assertions about CSS values.
 Object.defineProperty($('filters'),'computedStyle',{get(){return {backgroundColor:document.documentElement.style['--bg']||(document.documentElement.dataset.scheme==='dark'?'rgb(20, 21, 22)':'rgb(240, 241, 242)')};}});
 const meta=document.querySelector('meta[name="theme-color"]');
 const synced=()=>assert.equal(meta.getAttribute('content'),run('getComputedStyle($("filters")).backgroundColor'));
 run('selectTheme(V.themes.find(theme=>theme.scheme==="dark").id)');synced();
 $('theme').click();
 const card=$('theme-menu').querySelectorAll('.theme-card').find(card=>card.dataset.scheme==='light');
 assert.ok(card);$('theme-menu').dispatchEvent({type:'pointerover',target:card});synced();
 $('theme-menu').dispatchEvent({type:'pointerleave'});synced();
 run('Th.apply({base:"custom",scheme:"dark",vars:{"--bg":"rgb(35, 36, 37)"}})');synced();
}
console.log('PASS window: theme-color follows computed header background on apply, preview, restoration and editing');
