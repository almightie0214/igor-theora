import assert from 'node:assert/strict';
import {run,flush,move,dispatch,$,document,requests,rows,row,V,apiOverrides,writes,location,back,snapshot,mediaChange} from './console_dom_fixture.mjs';

async function checkSettingsMenu() {
 snapshot.providers=[{id:'codex',name:'Codex'},{id:'claude',name:'Claude'},{id:'xai',name:'xAI'},{id:'coral',name:'Coral'},{id:'hive',name:'Hive'}];
 const settings=(extra={})=>({revision:'r0',accounts:[],roles:{},models:{},models_shown:[],limits:{max_parallel_tasks:2},cache:{chat_minutes:10},assistant:{name:'',mode:'sandbox',folders:[],detect_threshold:0.65,rules:[]},...extra});
 apiOverrides.set('/api/settings',settings());
 apiOverrides.set('/api/settings/cache',{days:7,since:'2026-01-01T00:00:00Z',rows:[{provider:'claude',model:'opus',effect:null,counts:{input:100,cached:50,write:0,follows:4,compaction:2,prefix:1,reinput:6000}}]});
 // Both screens ask for one portal balance round when entered from another screen.
 const quotaPosts=()=>writes.filter(write=>write.url.pathname==='/quota/refresh').length;
 apiOverrides.set('/api/usage',{available:true,home_available:true,from:'2026-01-01T00:00:00Z',to:'2026-01-02T00:00:00Z',zone:'UTC',bucket:'day',by:'provider',filters:{},facets:{},total:{coverage:{total:0}},rows:[],series:[],quotas:[],observations:[],relations:[]});
 apiOverrides.set('/api/usage?by=goal',{judge:null});
 snapshot.engine.state='running';
 for(const [path,label] of [['/settings/accounts','settings'],['/usage','usage']]) {
  await move('/tasks');await flush();
  const before=quotaPosts();
  await move(path);await flush();
  assert.equal(quotaPosts(),before+1,'entering '+label+' from another screen did not ask for one quota refresh');
  const entered=quotaPosts();
  await run('refresh(true)');await flush();
  assert.equal(quotaPosts(),entered,'redrawing '+label+' asked for another quota refresh');
 }
 await move('/settings/accounts');
 {
  const before=quotaPosts();
  await move('/settings/roles');await flush();
  assert.equal(quotaPosts(),before,'a settings tab change asked for another quota refresh');
 }
 await move('/tasks');snapshot.engine.state='stopped';
 await move('/settings/execution');await flush();
 const cacheRow=document.querySelector('[data-cache-row="claude/opus"]');
 assert.ok(cacheRow,'the model statistics row was not drawn');
 const cacheCells=cacheRow.querySelectorAll('td').map(cell=>cell.textContent);
 assert.deepEqual(cacheCells.slice(0,4),['opus','—','3','2,000'],'compression must count toward breaks and the reinput average');
 assert.match(cacheCells[4],/압축 2/,'compression must retain its own reason chip');
 assert.match(cacheCells[4],/앞부분 변경 1/);
 mediaChange('(width < 689px)',true);
 const modelName=cacheRow.querySelector('[data-col="model"] [aria-expanded]');
 assert.ok(modelName,'cache model has no touch reading path');
 modelName.click();assert.equal(modelName.getAttribute('aria-expanded'),'true');
 dispatch('keydown',{target:modelName,key:' ',stopPropagation(){}});assert.equal(modelName.getAttribute('aria-expanded'),'false');
 mediaChange('(width < 689px)',false);
 apiOverrides.delete('/api/settings/cache');
 const toggle=()=>document.querySelector('[data-settings-nav]'),links=()=>document.querySelector('.settings-links');
 const marks=()=>document.querySelectorAll('[data-settings-nav]');
 assert.equal(marks().length,1,'the settings screen must offer one menu disclosure');
 assert.equal(toggle().getAttribute('aria-expanded'),'false');
 assert.deepEqual(links().querySelectorAll('a').map(a=>a.getAttribute('href')),['/settings/accounts','/settings/roles','/settings/execution','/settings/mcp','/settings/chat','/settings/notify','/settings/theme','/settings/gestures']);
 assert.equal(toggle().textContent,V.esc('실행 설정'));
 const writesBefore=writes.length;
 const form=$('cache-section'),node=$('chat-minutes');
 toggle().click();assert.equal(toggle().getAttribute('aria-expanded'),'true');
 toggle().click();assert.equal(toggle().getAttribute('aria-expanded'),'false');
 assert.equal($('cache-section'),form,'the menu rebuilt the settings body');
 assert.equal($('chat-minutes'),node,'the menu replaced the control being edited');
 assert.equal(node.value,'10','the saved choice left its control');
 node.value='12';node.validity={valid:true};dispatch('input',{target:node});
 assert.equal(run('state.saveDrafts.get("cache").chat_minutes'),12);
 toggle().click();toggle().click();
 assert.equal(run('state.saveDrafts.get("cache").chat_minutes'),12,'the menu dropped the unsaved choice');
 assert.equal($('cache-section'),form,'opening the menu rebuilt the settings body');
 assert.equal(writes.length,writesBefore,'menu operations wrote to the server');
 const sentJson=()=>writes.slice(writesBefore).map(write=>({path:write.url.pathname,body:JSON.parse(write.options.body)}));
 await run('leaveSettings()');await flush();
 assert.deepEqual(sentJson(),[{path:'/settings/cache',body:{chat_minutes:12,revision:'r0'}}]);
 apiOverrides.set('/api/settings',settings({cache:{chat_minutes:12}}));
 await run('refresh(true)');await flush();
 {
  const readsBefore=requests.filter(path=>path.startsWith('/api/settings')).length;
  let release=null;
  apiOverrides.set('/api/settings',new Promise(resolve=>{release=()=>resolve(settings({cache:{chat_minutes:12},retro:{running:true}}));}));
  const held=run('refresh(true)');await flush();
  assert.equal(release!==null,true,'the held settings reply was never armed');
  assert.equal(requests.filter(path=>path.startsWith('/api/settings')).length,readsBefore+1,'the held settings GET never reached the API');
  release();await held;await flush();
  assert.equal(run('state.settings.retro.running'),true,'the released settings reply never applied');
 }
 apiOverrides.set('/api/settings',settings({cache:{chat_minutes:12},assistant:{name:'saved name',mode:'sandbox',folders:[],detect_threshold:0.65,rules:[]}}));
 await run('clearTimeout(state.saveTimer);state.saveTimer=null;state.saveQueue.clear();state.saveDrafts.clear();state.saveMarks.clear();state.settingsSerial++;');
 await move('/settings/chat');await run('refresh(true)');await flush();
 {
  const field=$('assistant-name');assert.ok(field,'the chat tab lost its name field');
  assert.equal(field.value,'saved name');
  field.value='unsaved name';field.focus();
  dispatch('input',{target:field});
  const body=$('assistant-settings'),readsBefore=requests.filter(path=>path.startsWith('/api/settings')).length;
  let release=null;
  apiOverrides.set('/api/settings',new Promise(resolve=>{release=()=>resolve(settings({cache:{chat_minutes:12},assistant:{name:'other name',mode:'unrestricted',folders:[],detect_threshold:0.95,rules:[]}}));}));
  const reading=run('readPanelsOnce({project:currentProject(),tables:[]},true)');
  await flush();
  assert.equal(release!==null,true,'the base read never asked for settings');
  assert.equal(requests.filter(path=>path.startsWith('/api/settings')).length,readsBefore+1,'the base read never reached the settings API');
  release();await reading;await flush();
  assert.equal(run('location.pathname'),'/settings/chat','a late settings reply moved the tab');
  assert.equal(run('state.settings.assistant.name'),'other name','the reply never landed in the settings state');
  assert.equal($('assistant-settings'),body,'a late settings reply rebuilt the form being edited');
  assert.equal($('assistant-name'),field,'a late settings reply replaced the input being edited');
  assert.equal(field.value,'unsaved name','a late settings reply erased the unsaved input');
  assert.equal(document.activeElement,field,'a late settings reply dropped the editing focus');
  assert.equal(document.querySelector('[name="assistant-mode"]:checked').getAttribute('value'),'sandbox','a late settings reply changed the edited mode underneath');
  toggle().click();toggle().click();
  assert.equal(field.value,'unsaved name','the menu erased the unsaved input');
  assert.equal(document.activeElement,field,'the menu dropped the editing focus');
  field.value='saved name';dispatch('input',{target:field});
  apiOverrides.set('/api/settings',settings({cache:{chat_minutes:12},assistant:{name:'saved name',mode:'sandbox',folders:['/w/keep','/w/drop'],detect_threshold:0.65,rules:[]}}));
  await run('refresh(true)');await flush();
  const rowOf=path=>[...document.querySelectorAll('#assistant-folders [data-assistant-folder]')].find(n=>n.value===path)?.closest('.assistant-folder');
  assert.equal(rowOf('/w/drop')!==undefined,true,'the folder row was not drawn');
  rowOf('/w/drop').querySelector('[data-action="assistant-folder-delete"]').click();
  assert.equal(rowOf('/w/drop'),undefined,'the remove button left its row');
  {
   let release=null;
   apiOverrides.set('/api/settings',new Promise(resolve=>{release=()=>resolve(settings({cache:{chat_minutes:12},assistant:{name:'saved name',mode:'sandbox',folders:['/w/keep','/w/drop'],detect_threshold:0.65,rules:[]}}));}));
   const reading=run('readPanelsOnce({project:currentProject(),tables:[]},true)');await flush();
   assert.equal(release!==null,true,'the base read never asked for settings');
   release();await reading;await flush();
   assert.equal(rowOf('/w/drop'),undefined,'a late settings reply resurrected a removed folder row');
   assert.equal(rowOf('/w/keep')!==undefined,true);
  }
  apiOverrides.set('/api/settings',settings({cache:{chat_minutes:12},assistant:{name:'saved name',mode:'sandbox',folders:['/w/keep'],detect_threshold:0.65,rules:[]}}));
  document.querySelector('#assistant-settings [data-action="assistant-save"]').click();await flush();
  assert.deepEqual([...document.querySelectorAll('#assistant-folders [data-assistant-folder]')].map(n=>n.value),['/w/keep'],'the folder save did not draw the accepted list');
  apiOverrides.set('/api/settings',settings({cache:{chat_minutes:12},assistant:{name:'saved name',mode:'sandbox',folders:['/w/keep'],detect_threshold:0.65,rules:[]}}));
  await run('refresh(true)');await flush();
  {
   const name=$('assistant-name');name.value='pending name';name.focus();dispatch('input',{target:name});
   $('assistant-rule-target').value='rm';
   apiOverrides.set('/api/settings',settings({cache:{chat_minutes:12},assistant:{name:'saved name',mode:'sandbox',folders:['/w/keep'],detect_threshold:0.65,rules:[{kind:'run',target:['rm'],outside:false,action:'allow'}]}}));
   document.querySelector('#assistant-settings [data-action="assistant-rule-add"]').click();await flush();
   assert.equal($('assistant-name'),name,'the rule save replaced the form holding the pending name');
   assert.equal(name.value,'pending name','an immediate rule save erased the pending name');
   assert.equal(document.activeElement,name,'an immediate rule save dropped the editing focus');
   assert.match($('assistant-rules').textContent,/rm/,'the rule save did not land in its rows');
   mediaChange('(width < 689px)',true);
   const ruleName=$('assistant-rules').querySelector('[data-col="target"] [aria-expanded]'),beforeRead=writes.length;
   assert.ok(ruleName,'rule target has no touch reading path');
   ruleName.click();assert.equal(ruleName.getAttribute('aria-expanded'),'true');
   dispatch('keydown',{target:ruleName,key:'Enter',stopPropagation(){}});assert.equal(ruleName.getAttribute('aria-expanded'),'false');
   assert.equal(writes.length,beforeRead,'reading a rule wrote settings');
   assert.equal($('assistant-name'),name);assert.equal(name.value,'pending name');
   mediaChange('(width < 689px)',false);
   let release=null;
   apiOverrides.set('/api/settings',new Promise(resolve=>{release=()=>resolve(settings({cache:{chat_minutes:12},assistant:{name:'saved name',mode:'sandbox',folders:['/w/keep'],detect_threshold:0.65,rules:[{kind:'run',target:['rm'],outside:false,action:'allow'}]}}));}));
   const reading=run('readPanelsOnce({project:currentProject(),tables:[]},true)');await flush();
   assert.equal(release!==null,true,'the reply was never armed');
   release();await reading;await flush();
   assert.equal($('assistant-name').value,'pending name','a later reply erased the name pending a separate save');
   assert.equal(document.activeElement,$('assistant-name'),'a later reply dropped the editing focus');
  }
  field.value='saved name';dispatch('input',{target:field});
  apiOverrides.set('/api/settings',settings({cache:{chat_minutes:12},assistant:{name:'saved name',mode:'sandbox',folders:['/w/keep'],detect_threshold:0.65,rules:[{kind:'run',target:['rm'],outside:false,action:'allow'}]}}));
  document.querySelector('#assistant-settings [data-action="assistant-save"]').click();await flush();
  await move('/settings/accounts');await flush();
  {
   apiOverrides.set('/api/settings',settings({cache:{chat_minutes:12},judge:{key:false,enabled:true,url:'https://typesafe.invalid/'}}));
   await run('refresh(true)');await flush();
   assert.match($('judge-key').textContent,/키 없음/);
   const input=$('judge-key-input');input.value='typed-key';input.focus();dispatch('input',{target:input});
   apiOverrides.set('/api/settings',settings({cache:{chat_minutes:12},judge:{key:true,enabled:true,url:'https://typesafe.invalid/'}}));
   document.querySelector('#judge-key [data-action="judge-key"]').click();await flush();
   assert.equal(input.value,'','the accepted key stayed in its field');
   assert.match($('judge-key').textContent,/키 있음/,'a saved key was not drawn as present');
   assert.equal(document.querySelector('#judge-key [data-action="judge-delete"]').hasAttribute('disabled'),false,'a saved key left its delete action disabled');
  }
  {
   apiOverrides.set('/api/settings',settings({cache:{chat_minutes:12},judge:{key:false,enabled:true,url:'https://typesafe.invalid/'}}));
   await run('refresh(true)');await flush();
   const input=$('judge-key-input');input.value='typed-key';dispatch('input',{target:input});
   document.querySelector('#judge-key [data-action="key-cancel"]').click();
   assert.equal(input.value,'','the cancel left the typed key');
   apiOverrides.set('/api/settings',settings({cache:{chat_minutes:12},judge:{key:true,enabled:true,url:'https://typesafe.invalid/'}}));
   await run('refresh(true)');await flush();
   assert.match($('judge-key').textContent,/키 있음/,'cancelling the key field still withheld the reply');
  }
 }
 const writesAfterForms=writes.length;
 apiOverrides.set('/api/settings',settings({cache:{chat_minutes:12},assistant:{name:'accepted name',mode:'sandbox',folders:[],detect_threshold:0.65,rules:[]}}));
 await move('/settings/chat');await run('refresh(true)');await flush();
 toggle().click();assert.equal(toggle().getAttribute('aria-expanded'),'true');
 document.querySelector('.settings-links a[href="/settings/roles"]').click();await flush();
 assert.equal(run('location.pathname'),'/settings/roles');
 assert.equal(toggle().getAttribute('aria-expanded'),'false','the picked tab left the menu open');
 assert.equal(toggle().textContent.includes('Role·모델'),true,'the closed menu did not name the picked tab');
 assert.equal(document.activeElement,toggle(),'the picked tab did not restore the menu trigger');
 await back(-1);await flush();
 assert.equal(run('location.pathname'),'/settings/chat','browser back did not return to the previous tab');
 assert.equal(toggle().getAttribute('aria-expanded'),'false');
 assert.equal(toggle().textContent.includes('대화'),true);
 assert.equal(links().querySelector('a.active').getAttribute('href'),'/settings/chat');
 assert.equal(writes.length,writesAfterForms,'settings menu navigation wrote to the server');
 apiOverrides.delete('/api/settings');
 console.log('PASS settings menu: one disclosure naming the current tab over all seven links, open/close and Escape keep the body and its unsaved value without a write, a late settings reply stays on its tab, a picked tab and browser back move between tabs and restore the trigger');
}
await checkSettingsMenu();
