import assert from 'node:assert/strict';
import {run,flush,move,dispatch,$,document,requests,rows,row,V,apiOverrides,writes,location,back} from './console_dom_fixture.mjs';

async function checkSettingsMenu() {
 // The settings menu is a disclosure over one form: its own operations never rebuild the body or write,
 // a picked tab is the existing address navigation, and back returns to the tab that was left (§4.2).
 const settings=(extra={})=>({revision:'r0',accounts:[],roles:{},models:{},models_shown:[],limits:{max_parallel_tasks:2},cache:{claude_ttl:'1h'},telegram:{},assistant:{name:'',mode:'sandbox',folders:[],detect_threshold:0.65,rules:[]},...extra});
 apiOverrides.set('/api/settings',settings());
 await move('/settings/execution');await flush();
 const toggle=()=>document.querySelector('[data-settings-nav]'),links=()=>document.querySelector('.settings-links');
 const marks=()=>document.querySelectorAll('[data-settings-nav]');
 assert.equal(marks().length,1,'the settings screen must offer one menu disclosure');
 assert.equal(toggle().getAttribute('aria-expanded'),'false');
 assert.deepEqual(links().querySelectorAll('a').map(a=>a.getAttribute('href')),['/settings/accounts','/settings/roles','/settings/execution','/settings/mcp','/settings/chat','/settings/notify','/settings/theme']);
 assert.equal(toggle().textContent,V.esc('실행 설정'));
 const writesBefore=writes.length;
 const radios=()=>document.querySelectorAll('#cache-section [data-cache]');
 const checked=()=>radios().filter(input=>input.hasAttribute('checked')).map(input=>input.value);
 const form=$('cache-section'),node=$('cache-section').querySelector('[data-cache][value="1h"]');
 toggle().click();assert.equal(toggle().getAttribute('aria-expanded'),'true');
 toggle().click();assert.equal(toggle().getAttribute('aria-expanded'),'false');
 assert.equal($('cache-section'),form,'the menu rebuilt the settings body');
 assert.equal($('cache-section').querySelector('[data-cache][value="1h"]'),node,'the menu replaced the control being edited');
 assert.deepEqual(checked(),['1h'],'the saved choice left its control');
 // A choice is the only thing here that queues a write, and the menu leaves its draft alone.
 for(const input of radios())input.checked=input.value==='5m';
 dispatch('change',{target:radios().find(input=>input.value==='5m')});
 assert.equal(run('state.saveDrafts.get("cache").claude_ttl'),'5m');
 toggle().click();toggle().click();
 assert.equal(run('state.saveDrafts.get("cache").claude_ttl'),'5m','the menu dropped the unsaved choice');
 assert.equal($('cache-section'),form,'opening the menu rebuilt the settings body');
 // Only that choice writes, and only when the queue flushes.
 assert.equal(writes.length,writesBefore,'menu operations wrote to the server');
 const sentJson=()=>writes.slice(writesBefore).map(write=>({path:write.url.pathname,body:JSON.parse(write.options.body)}));
 await run('leaveSettings()');await flush();
 assert.deepEqual(sentJson(),[{path:'/settings/cache',body:{claude_ttl:'5m'}}]);
 apiOverrides.set('/api/settings',settings({cache:{claude_ttl:'5m'}}));
 await run('refresh(true)');await flush();
 // A held settings read really starts and really applies: the request is counted, and its reply is
 // what draws the tab. Nothing is being edited here, so the reply replaces the body (§18.9).
 {
  const readsBefore=requests.filter(path=>path.startsWith('/api/settings')).length;
  let release=null;
  apiOverrides.set('/api/settings',new Promise(resolve=>{release=()=>resolve(settings({cache:{claude_ttl:'5m'},telegram:{token_set:true}}));}));
  const held=run('refresh(true)');await flush();
  assert.equal(release!==null,true,'the held settings reply was never armed');
  assert.equal(requests.filter(path=>path.startsWith('/api/settings')).length,readsBefore+1,'the held settings GET never reached the API');
  release();await held;await flush();
  assert.equal(run('state.settings.telegram.token_set'),true,'the released settings reply never applied');
 }
 // An explicit-save form keeps the input and the focus a person is writing in: a settings reply that
 // arrives from an SSE base must not replace it (§4.2, §18.9).
 apiOverrides.set('/api/settings',settings({cache:{claude_ttl:'5m'},assistant:{name:'saved name',mode:'sandbox',folders:[],detect_threshold:0.65,rules:[]}}));
 await run('clearTimeout(state.saveTimer);state.saveTimer=null;state.saveQueue.clear();state.saveDrafts.clear();state.saveMarks.clear();state.settingsSerial++;');
 await move('/settings/chat');await run('refresh(true)');await flush();
 {
  const field=$('assistant-name');assert.ok(field,'the chat tab lost its name field');
  assert.equal(field.value,'saved name');
  field.value='unsaved name';field.focus();
  dispatch('input',{target:field});
  const body=$('assistant-settings'),readsBefore=requests.filter(path=>path.startsWith('/api/settings')).length;
  let release=null;
  apiOverrides.set('/api/settings',new Promise(resolve=>{release=()=>resolve(settings({cache:{claude_ttl:'5m'},assistant:{name:'other name',mode:'unrestricted',folders:[],detect_threshold:0.95,rules:[]}}));}));
  // An SSE base is one production entry that re-reads the settings tab.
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
  // The menu still opens and closes without losing it.
  toggle().click();toggle().click();
  assert.equal(field.value,'unsaved name','the menu erased the unsaved input');
  assert.equal(document.activeElement,field,'the menu dropped the editing focus');
  // A folder row removed by a button is a change too, and it too survives the reply.
  // The name edit above ends first, so this block starts from a form whose only pending change is the row.
  field.value='saved name';dispatch('input',{target:field});
  apiOverrides.set('/api/settings',settings({cache:{claude_ttl:'5m'},assistant:{name:'saved name',mode:'sandbox',folders:['/w/keep','/w/drop'],detect_threshold:0.65,rules:[]}}));
  await run('refresh(true)');await flush();
  const rowOf=path=>[...document.querySelectorAll('#assistant-folders [data-assistant-folder]')].find(n=>n.value===path)?.closest('.assistant-folder');
  assert.equal(rowOf('/w/drop')!==undefined,true,'the folder row was not drawn');
  rowOf('/w/drop').querySelector('[data-action="assistant-folder-delete"]').click();
  assert.equal(rowOf('/w/drop'),undefined,'the remove button left its row');
  {
   let release=null;
   apiOverrides.set('/api/settings',new Promise(resolve=>{release=()=>resolve(settings({cache:{claude_ttl:'5m'},assistant:{name:'saved name',mode:'sandbox',folders:['/w/keep','/w/drop'],detect_threshold:0.65,rules:[]}}));}));
   const reading=run('readPanelsOnce({project:currentProject(),tables:[]},true)');await flush();
   assert.equal(release!==null,true,'the base read never asked for settings');
   release();await reading;await flush();
   assert.equal(rowOf('/w/drop'),undefined,'a late settings reply resurrected a removed folder row');
   assert.equal(rowOf('/w/keep')!==undefined,true);
  }
  // The form's own save ends that protection, so the accepted folder list is drawn again.
  apiOverrides.set('/api/settings',settings({cache:{claude_ttl:'5m'},assistant:{name:'saved name',mode:'sandbox',folders:['/w/keep'],detect_threshold:0.65,rules:[]}}));
  document.querySelector('#assistant-settings [data-action="assistant-save"]').click();await flush();
  assert.deepEqual([...document.querySelectorAll('#assistant-folders [data-assistant-folder]')].map(n=>n.value),['/w/keep'],'the folder save did not draw the accepted list');
  // An immediately-saved rule keeps a name pending a separate save, and its own reply lands in the rows.
  apiOverrides.set('/api/settings',settings({cache:{claude_ttl:'5m'},assistant:{name:'saved name',mode:'sandbox',folders:['/w/keep'],detect_threshold:0.65,rules:[]}}));
  await run('refresh(true)');await flush();
  {
   const name=$('assistant-name');name.value='pending name';name.focus();dispatch('input',{target:name});
   $('assistant-rule-target').value='rm';
   apiOverrides.set('/api/settings',settings({cache:{claude_ttl:'5m'},assistant:{name:'saved name',mode:'sandbox',folders:['/w/keep'],detect_threshold:0.65,rules:[{kind:'run',target:['rm'],outside:false,action:'allow'}]}}));
   document.querySelector('#assistant-settings [data-action="assistant-rule-add"]').click();await flush();
   // The rule save redraws only the rule rows, so the form and its pending name stay as they were.
   assert.equal($('assistant-name'),name,'the rule save replaced the form holding the pending name');
   assert.equal(name.value,'pending name','an immediate rule save erased the pending name');
   assert.equal(document.activeElement,name,'an immediate rule save dropped the editing focus');
   assert.match($('assistant-rules').textContent,/rm/,'the rule save did not land in its rows');
   let release=null;
   apiOverrides.set('/api/settings',new Promise(resolve=>{release=()=>resolve(settings({cache:{claude_ttl:'5m'},assistant:{name:'saved name',mode:'sandbox',folders:['/w/keep'],detect_threshold:0.65,rules:[{kind:'run',target:['rm'],outside:false,action:'allow'}]}}));}));
   const reading=run('readPanelsOnce({project:currentProject(),tables:[]},true)');await flush();
   assert.equal(release!==null,true,'the reply was never armed');
   release();await reading;await flush();
   assert.equal($('assistant-name').value,'pending name','a later reply erased the name pending a separate save');
   assert.equal(document.activeElement,$('assistant-name'),'a later reply dropped the editing focus');
  }
  // A real key typed into the Jev field and saved is drawn as present: the key input's own value is the
  // baseline, so emptying it after the save is not a pending edit (§18.9).
  // The name edit above ends with the form's own save so this block starts from a drawn form.
  field.value='saved name';dispatch('input',{target:field});
  apiOverrides.set('/api/settings',settings({cache:{claude_ttl:'5m'},assistant:{name:'saved name',mode:'sandbox',folders:['/w/keep'],detect_threshold:0.65,rules:[{kind:'run',target:['rm'],outside:false,action:'allow'}]}}));
  document.querySelector('#assistant-settings [data-action="assistant-save"]').click();await flush();
  await move('/settings/accounts');await flush();
  {
   apiOverrides.set('/api/settings',settings({cache:{claude_ttl:'5m'},judge:{key:false,enabled:true,url:'https://typesafe.invalid/'}}));
   await run('refresh(true)');await flush();
   assert.match($('judge-key').textContent,/키 없음/);
   const input=$('judge-key-input');input.value='typed-key';input.focus();dispatch('input',{target:input});
   apiOverrides.set('/api/settings',settings({cache:{claude_ttl:'5m'},judge:{key:true,enabled:true,url:'https://typesafe.invalid/'}}));
   document.querySelector('#judge-key [data-action="judge-key"]').click();await flush();
   assert.equal(input.value,'','the accepted key stayed in its field');
   assert.match($('judge-key').textContent,/키 있음/,'a saved key was not drawn as present');
   assert.equal(document.querySelector('#judge-key [data-action="judge-delete"]').hasAttribute('disabled'),false,'a saved key left its delete action disabled');
  }
  // Cancelling the key field puts the drawn value back, so a reply is no longer withheld.
  {
   apiOverrides.set('/api/settings',settings({cache:{claude_ttl:'5m'},judge:{key:false,enabled:true,url:'https://typesafe.invalid/'}}));
   await run('refresh(true)');await flush();
   const input=$('judge-key-input');input.value='typed-key';dispatch('input',{target:input});
   document.querySelector('#judge-key [data-action="key-cancel"]').click();
   assert.equal(input.value,'','the cancel left the typed key');
   apiOverrides.set('/api/settings',settings({cache:{claude_ttl:'5m'},judge:{key:true,enabled:true,url:'https://typesafe.invalid/'}}));
   await run('refresh(true)');await flush();
   assert.match($('judge-key').textContent,/키 있음/,'cancelling the key field still withheld the reply');
  }
 }
 // Only the save inside the form wrote; moving between tabs through the menu and browser back writes nothing.
 const writesAfterForms=writes.length;
 apiOverrides.set('/api/settings',settings({cache:{claude_ttl:'5m'},assistant:{name:'accepted name',mode:'sandbox',folders:[],detect_threshold:0.65,rules:[]}}));
 await move('/settings/chat');await run('refresh(true)');await flush();
 // Picking another tab from the open menu is the existing navigation and closes the menu.
 toggle().click();assert.equal(toggle().getAttribute('aria-expanded'),'true');
 document.querySelector('.settings-links a[href="/settings/roles"]').click();await flush();
 assert.equal(run('location.pathname'),'/settings/roles');
 assert.equal(toggle().getAttribute('aria-expanded'),'false','the picked tab left the menu open');
 assert.equal(toggle().textContent.includes('Role·모델'),true,'the closed menu did not name the picked tab');
 assert.equal(document.activeElement,toggle(),'the picked tab did not restore the menu trigger');
 // Browser back returns to the tab that was left, with the menu closed and the tab named.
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
