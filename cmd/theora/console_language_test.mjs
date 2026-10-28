import assert from 'node:assert/strict';
import {File} from 'node:buffer';
import {readFile} from 'node:fs/promises';
import * as F from './console_dom_fixture.mjs';
const {boot,run,flush,move,$,document,apiOverrides,writes}=F;
const moduleText=await readFile(new URL('./console/lang.js',import.meta.url),'utf8');
const L=await import('data:text/javascript;base64,'+Buffer.from(moduleText).toString('base64'));
assert.equal(L.langCode,'ko');assert.equal(L.t('언어'),'언어');assert.equal(L.t('toString'),'toString');
assert.equal(L.t('Count {1}: {0} / {0}',3,'items'),'Count items: 3 / 3');
const english=await readFile(new URL('./console/lang-en.js',import.meta.url),'utf8');
const en=await import('data:text/javascript;base64,'+Buffer.from(english).toString('base64'));
assert.equal(en.langCode,'en');assert.equal(en.t('언어'),'Language');
const languageWrites=()=>writes.filter(w=>w.url.pathname==='/settings/language');
let reloads=0;
function trackReload(){F.location.reload=()=>reloads++;}
async function pick(code='en') {
 $('language').click();
 assert.equal($('language-menu').matches(':popover-open'),true);
 $('language-menu').querySelector(`[data-language="${code}"] .menu-label`).click();await flush();
}
const menu=$('language-menu');$('language').click();
assert.deepEqual(menu.querySelectorAll('[data-language]').map(n=>[n.dataset.language,n.textContent]),L.languages.map(({code,name})=>[code,name]));
assert.equal(menu.querySelector('[data-language="de"]').textContent,'Extra & <Language>');
assert.equal(menu.querySelector('[aria-checked="true"]').dataset.language,'ko');
assert.equal(document.activeElement,menu.querySelector('[data-language="ko"]'));
function key(value){document.activeElement.dispatchEvent({type:'keydown',key:value,bubbles:true,preventDefault(){this.defaultPrevented=true;},stopPropagation(){this.stopped=true;}});}
key('End');assert.equal(document.activeElement.dataset.language,L.languages.at(-1).code);
key('Home');assert.equal(document.activeElement.dataset.language,'ko');key('Escape');
assert.equal(menu.matches(':popover-open'),false);assert.equal(document.activeElement,$('language'));
run('window.innerWidth=390');
for(const id of ['filters','toolbar-left','toolbar-right','language','theme'])$(id).bounds={width:id==='filters'?390:28,bottom:60};
const resized=run('new Promise(resolve=>{const timer=setTimeout;setTimeout=(fn,delay)=>timer(()=>{fn();if(delay===0){setTimeout=timer;resolve();}},delay).ref();})');
$('filters').resize();await resized;await flush();
assert.equal($('language').checkVisibility(),false);assert.equal($('toolbar-more').checkVisibility(),true);
$('toolbar-more').click();await flush();assert.equal($('language').checkVisibility(),true);
$('language').querySelector('[data-icon]').click();await flush();
assert.equal($('toolbar-menu').matches(':popover-open'),true);assert.equal(menu.matches(':popover-open'),true);assert.equal($('language').checkVisibility(),true);
assert.equal(document.activeElement,menu.querySelector('[aria-checked="true"]'));
const currentLanguage=L.languages.findIndex(({code})=>code===L.langCode);
key('ArrowDown');assert.equal(document.activeElement.dataset.language,L.languages[(currentLanguage+1)%L.languages.length].code);
key('ArrowUp');assert.equal(document.activeElement.dataset.language,L.langCode);
key('Escape');await flush();assert.equal(menu.matches(':popover-open'),false);assert.equal($('toolbar-menu').matches(':popover-open'),true);assert.equal(document.activeElement,$('language'));
$('language').click();await flush();assert.equal(menu.matches(':popover-open'),true);
$('language').click();await flush();assert.equal(menu.matches(':popover-open'),false);assert.equal($('toolbar-menu').matches(':popover-open'),true);
await pick('ko');assert.equal(languageWrites().length,0);
boot('http://fixture.invalid/tasks');await flush();trackReload();
await pick('de');assert.equal(reloads,1);assert.deepEqual(JSON.parse(languageWrites().at(-1).options.body),{language:'de'});
await pick();assert.equal(reloads,2);assert.equal($('language-confirm'),null);
assert.deepEqual(JSON.parse(languageWrites().at(-1).options.body),{language:'en'});

$('content').innerHTML='<textarea id="draft"></textarea>';$('draft').value='unsent';
const before=languageWrites().length;
await pick();assert.equal(document.body.inert,true);assert.ok($('language-confirm').open);
$('language-confirm').querySelector('[data-action="dialog-cancel"]').click();await flush();
assert.equal(document.body.inert,false);assert.equal($('draft').value,'unsent');assert.equal(languageWrites().length,before);
await pick();$('language-confirm').querySelector('[data-action="dialog-confirm"]').click();await flush();assert.equal(reloads,3);
run(`const languageFetch=fetch;fetch=async(path,options)=>path==='/settings/language'?{ok:false,status:500,text:async()=>JSON.stringify({error:'language disk full'})}:languageFetch(path,options);`);
await pick();$('language-confirm').querySelector('[data-action="dialog-confirm"]').click();await flush();
assert.equal(reloads,3);assert.equal(document.body.inert,false);assert.equal($('draft').value,'unsent');assert.match($('toasts').textContent,/language disk full/);

boot('http://fixture.invalid/tasks');await flush();trackReload();
$('content').innerHTML='<input id="max-parallel-tasks" value="2"><input id="compaction-percent" value="80" data-current="80"><input id="run-idle-timeout" value="30m"><input id="human-wait" value="20m">';
run('state.settings={limits:{max_parallel_tasks:2,compaction_percent:80,human_wait:"20m"}}');
$('max-parallel-tasks').validity={valid:true};$('max-parallel-tasks').value='3';
$('max-parallel-tasks').dispatchEvent({type:'input',bubbles:true});
let finishSettings;apiOverrides.set('/settings/limits',new Promise(resolve=>finishSettings=resolve));
apiOverrides.set('/api/settings',{revision:'saved'});
const beforeSettings=languageWrites().length;
await pick();assert.equal(languageWrites().length,beforeSettings);assert.equal(document.body.inert,true);assert.equal($('language-confirm'),null);
assert.equal(writes.at(-1).url.pathname,'/settings/limits');
finishSettings({});await flush();assert.ok($('language-confirm'));
$('language-confirm').querySelector('[data-action="dialog-cancel"]').click();await flush();assert.equal($('max-parallel-tasks').value,'3');
apiOverrides.delete('/settings/limits');

for(const edit of ['remove','add']){
 const savedFolders=edit==='remove'?['/saved-folder']:[];
 apiOverrides.set('/api/settings',{roles:Object.fromEntries(F.V.roleTableOrder.map(role=>[role,[]])),models:{},models_shown:[],accounts:[],assistant:{mode:'sandbox',folders:savedFolders,detect_threshold:0.65,rules:[]}});
 apiOverrides.set('/api/mcp',{servers:[]});
 boot('http://fixture.invalid/settings/chat');await flush();trackReload();
 assert.ok($('assistant-settings'));assert.equal($('assistant-threshold').dataset.current,'0.65');assert.equal(run('languageDirty()'),false);
 if(edit==='remove')$('assistant-folders').querySelector('[data-action="assistant-folder-delete"]').click();
 else {$('assistant-folder-new').value='/new-folder';$('assistant-settings').querySelector('[data-action="assistant-folder-add"]').click();}
 await flush();const folders=()=>$('assistant-folders').querySelectorAll('[data-assistant-folder]').map(node=>node.value);
 const changed=edit==='remove'?[]:['/new-folder'];assert.deepEqual(folders(),changed);assert.equal(run('state.saveDrafts.size'),0);
 const beforeEditWrites=languageWrites().length,beforeEditReloads=reloads;
 await pick();assert.ok($('language-confirm')?.open,edit+' folder must ask before reloading');assert.equal(languageWrites().length,beforeEditWrites);assert.equal(reloads,beforeEditReloads);
 $('language-confirm').querySelector('[data-action="dialog-cancel"]').click();await flush();
 assert.equal(document.body.inert,false);assert.deepEqual(folders(),changed);assert.equal(languageWrites().length,beforeEditWrites);assert.equal(reloads,beforeEditReloads);
}
console.log('PASS language switch: unsaved folder addition/removal asks and cancel keeps the actual settings form');

// Real composer operations remain owned by the module after navigation removes its DOM.
globalThis.document=document;globalThis.designViews=F.V;globalThis.File=File;
Object.defineProperty(globalThis,'location',{configurable:true,get:()=>F.location});
globalThis.window={matchMedia:()=>({matches:false}),addEventListener(){}};globalThis.localStorage={getItem:()=>null,setItem(){}};
globalThis.ResizeObserver=class{observe(){}disconnect(){}};globalThis.MutationObserver=class{observe(){}disconnect(){}};
const records=new Map(),held=[];let holdWrites=false;
const database={createObjectStore(){},transaction(_store,mode){
 const tx={objectStore(){return {get:key=>operation('get',key),put:(value,key)=>operation('put',key,value),delete:key=>operation('delete',key)};}};
 const operation=(kind,key,value)=>{
  const request={},finish=()=>{if(kind==='get')request.result=records.get(key);if(kind==='put')records.set(key,value);if(kind==='delete')records.delete(key);tx.oncomplete?.();};
  setImmediate(()=>{if(holdWrites&&mode==='readwrite')held.push(finish);else finish();});return request;
 };return tx;
}};
globalThis.indexedDB={open(){const req={result:database};setImmediate(()=>req.onsuccess?.());return req;}};
const source=(await readFile(new URL('./console/design.js',import.meta.url),'utf8')).replace("import * as V from '/static/views.js';",'const V=globalThis.designViews;');
const D=await import('data:text/javascript;base64,'+Buffer.from(source).toString('base64'));
const model={provider:'codex',model:'test',effort:'high'};
F.snapshot.providers=[{id:'codex',name:'Codex',connected:true}];
apiOverrides.set('/api/settings',{roles:{reviewer:[model]},models:{codex:[]}});
apiOverrides.set('/api/design',{chats:[{id:1,title:'chat',project:'A'}]});
apiOverrides.set('/api/design/1?project=A',{chat:{id:1,model},turns:[],drafts:[]});
async function start(){boot('http://fixture.invalid/design/1?source=A',undefined,false,D);await flush();trackReload();assert.ok($('design-text'));}
await start();
let finishFile;
class WaitingFile extends File {arrayBuffer(){return new Promise(resolve=>finishFile=()=>super.arrayBuffer().then(resolve));}}
$('design-file-input').dispatchEvent({type:'change',target:{files:[new WaitingFile(['attached bytes'],'draft.txt',{type:'text/plain'})],value:''}});await flush();
await move('/tasks');trackReload();const startWrites=languageWrites().length,startReloads=reloads;
await pick();assert.equal(document.body.inert,true);assert.equal(languageWrites().length,startWrites);assert.equal($('language-confirm'),null);assert.equal(reloads,startReloads);
finishFile();await flush();
if($('language-confirm')){$('language-confirm').querySelector('[data-action="dialog-confirm"]').click();await flush();}
assert.equal(reloads,startReloads+1,JSON.stringify({toasts:$('toasts').textContent,dialog:!!$('language-confirm'),busy:run('state.languageBusy'),saved:[...records.keys()]}));assert.equal(await records.get(1).files[0].blob.text(),'attached bytes');
await start();assert.match($('design-files').textContent,/draft.txt/);
const beforeAttachmentCancel=languageWrites().length;
await pick();assert.ok($('language-confirm'));
$('language-confirm').querySelector('[data-action="dialog-cancel"]').click();await flush();
assert.match($('design-files').textContent,/draft.txt/);assert.equal(languageWrites().length,beforeAttachmentCancel);
$('design-files').querySelector('[data-remove-file]').click();await flush();
$('design-text').value='draft after leaving';holdWrites=true;$('design-text').dispatchEvent({type:'input'});await flush();assert.equal(held.length,1);
await move('/tasks');trackReload();const savedReloads=reloads,savedWrites=languageWrites().length;
await pick();assert.equal(document.body.inert,true);assert.equal(languageWrites().length,savedWrites);assert.equal($('language-confirm'),null);assert.equal(reloads,savedReloads);
holdWrites=false;held.splice(0).forEach(finish=>finish());await flush();
assert.ok($('language-confirm'));$('language-confirm').querySelector('[data-action="dialog-confirm"]').click();await flush();assert.equal(reloads,savedReloads+1);
await start();assert.equal($('design-text').value,'draft after leaving');
console.log('PASS language menu choices/current/keyboard/folding, idle reload, dirty cancel/confirm/error, in-flight attachment and navigated composer draft persistence');
console.log('Environment: '+process.version+' '+process.platform+'/'+process.arch+'; shipped console.js/design.js with isolated DOM/API/IndexedDB; browser layout not exercised');
