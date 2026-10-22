// Execute the shipped controller in the isolated DOM/API fixture, not a layout test.
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {document,run,flush,dispatch,move,V,boot,baseFor,apiOverrides} from './console_project_route_test.mjs';
const $=id=>document.getElementById(id);
const providerRows=[{id:'codex',name:'Codex',login:true,key:false,connected:true},{id:'claude',name:'Claude',login:true,key:true,connected:true},{id:'xai',name:'xAI',login:true,key:false,connected:true},{id:'coral',name:'Coral',login:false,key:true,connected:true}];
run('state.snapshot.providers='+JSON.stringify(providerRows));
const T=await import('./console/table.js');
// table.js runs in this process; point it at the fixture's own storage so both sides read one value.
globalThis.localStorage={getItem:key=>run(`localStorage.getItem(${JSON.stringify(key)})`),setItem:(key,value)=>run(`localStorage.setItem(${JSON.stringify(key)},${JSON.stringify(value)})`)};
const css=await readFile(new URL('./console/console.css',import.meta.url),'utf8');
const cssRule=selector=>css.slice(css.indexOf(selector+'{')).split('}')[0];
assert.ok(!/--(?:tick|fill)\b/.test(css),'obsolete effort track variables');
assert.ok(cssRule('.effort-control input').includes('background:radial-gradient(circle at 2px 50%,var(--line-strong) 2px,transparent 2px) 4px 50%/calc((100% - 12px) / var(--gaps,1)) 4px repeat-x,linear-gradient(to right,var(--accent) calc(6px + (100% - 12px) * var(--at,0) / var(--gaps,1)),var(--line) 0)'));
assert.match(cssRule('.effort-control input[max="0"]'),/background-repeat:no-repeat/);
assert.match(cssRule('.save-status'),/position:absolute;top:4px;right:0;[^}]*font-size:11px;line-height:16px;[^}]*color:var\(--muted\)/);
for(const selector of ['.settings-section','.provider-table .account-actions'])assert.match(cssRule(selector),/position:relative/);
for(const selector of ['.settings-section','.provider-table .account-actions'])assert.match(cssRule(selector),/padding(?:-top)?:24px/);
assert.match(cssRule('.role-table .role-group .group-head'),/display:flex;align-items:center/);
assert.doesNotMatch(cssRule('.role-table .role-group>td'),/display:/,'the role group cell stopped being a table cell');
assert.match(cssRule('.save-status svg[data-icon=spinner]'),/animation:log-spin/);
// A spanning group cell must stay a table cell; its parts are laid out in the wrapper inside it (§5.2).
assert.doesNotMatch(cssRule('.model-table .provider-group>td'),/display:/,'the group cell stopped being a table cell');
assert.match(cssRule('.model-table .provider-group .group-head'),/display:flex;align-items:center/);
assert.match(cssRule('.model-table .provider-group .menu-note'),/margin-left:auto/,'the note did not sit next to the count');
const proto=Object.getPrototypeOf(document.createElement('div'));
Object.defineProperties(proto,{
 parentElement:{get(){return this.parent;}},tagName:{get(){return this.tag.toUpperCase();}},
 nextElementSibling:{get(){return this.parent?.children[this.parent.children.indexOf(this)+1]||null;}},
 previousElementSibling:{get(){return this.parent?.children[this.parent.children.indexOf(this)-1]||null;}}
});
// Supply browser primitives needed by settings; keep this local to this fixture.
const htmlProperty=Object.getOwnPropertyDescriptor(proto,'innerHTML'), baseMatch=proto.matches;
const unquote=text=>String(text).replace(/&(?:amp|lt|gt|quot|#39);/g,s=>({'&amp;':'&','&lt;':'<','&gt;':'>','&quot;':'"','&#39;':"'"}[s]));
const decodeTree=node=>{node._text=unquote(node._text);for(const [k,v] of Object.entries(node.attrs)){node.attrs[k]=unquote(v);if(k.startsWith('data-'))node.dataset[k.slice(5).replace(/-([a-z])/g,(_,c)=>c.toUpperCase())]=unquote(v);}for(const c of node.children)decodeTree(c);};
Object.defineProperties(proto,{
 innerHTML:{get:htmlProperty.get,set(text){htmlProperty.set.call(this,text);decodeTree(this);}},
 outerHTML:{set(text){const box=document.createElement('div');box.innerHTML=text;for(const n of [...box.children])this.before(n);this.remove();}},
 disabled:{get(){return this.hasAttribute('disabled');},set(on){on?this.setAttribute('disabled',''):this.removeAttribute('disabled');}},
 checked:{get(){return this.hasAttribute('checked');},set(on){on?this.setAttribute('checked',''):this.removeAttribute('checked');}},
 validity:{get(){const n=Number(this.value),min=Number(this.getAttribute('min')??-Infinity),max=Number(this.getAttribute('max')??Infinity);return {badInput:this.badInput===true,valid:this.badInput!==true&&(!this.required||this.value!=='')&&Number.isFinite(n)&&n>=min&&n<=max&&Number.isInteger(n)};}},
 // A browser keeps a caret inside a text field; the shown list must not lose it across a repaint.
 selectionStart:{get(){return this.caretStart??0;},set(v){this.caretStart=v;this.caretEnd=v;}},
 selectionEnd:{get(){return this.caretEnd??0;},set(v){this.caretEnd=v;}},
 selectionDirection:{get(){return this.caretDirection??'none';}},
 setSelectionRange:{value(start,end=start,direction='none'){this.caretStart=start;this.caretEnd=end;this.caretDirection=direction;}}
});
proto.matches=function(selector){return selector.split(',').some(part=>{
 const s=part.trim(),chain=s.split(/\s+/);if(chain.length>1){const last=chain.pop();return this.matches(last)&&!!this.parent?.closest(chain.join(' '));}
 const last=s.endsWith(':last-child');if(last&&this.parent?.children.at(-1)!==this)return false;
 if(s.includes(':not(:disabled)')&&this.disabled)return false;
 if(s.includes(':not([hidden])')&&this.hidden)return false;
 if(s.includes(':checked')&&!this.checked)return false;
 return baseMatch.call(this,s.replace(/:last-child|:not\(:disabled\)|:not\(\[hidden\]\)|:checked/g,'').replace(/\[([\w-]+)=([^"\]]+)\]/g,'[$1="$2"]'));
});};
proto.insertBefore=function(node,next){node.remove();node.parent=this;this.children.splice(next?this.children.indexOf(next):this.children.length,0,node);};
proto.showModal=function(){this.open=true;};proto.close=function(value=''){this.open=false;this.returnValue=value;this.onclose?.();for(const fn of this.handlers.close||[])fn();};
proto.setPointerCapture=function(id){this.capture=id;};proto.hasPointerCapture=function(id){return this.capture===id;};proto.releasePointerCapture=function(){this.capture=null;};
const oldBounds=proto.getBoundingClientRect;
proto.getBoundingClientRect=function(){
 const body=this.matches('tbody[data-provider]')?this:this.closest('tbody[data-provider]');
 if(!body){
  const list=this.matches('tbody[data-role]')?this:this.closest('tbody[data-role]');
  if(!list)return oldBounds.call(this);
  // The group head row is not draggable, so the rows' own order sets their positions.
  const rows=list.children.filter(n=>n.matches('tr[data-role-row]')), top=100, index=rows.indexOf(this);
  if(this===list)return {left:0,right:900,top,bottom:top+rows.length*50,width:900,height:rows.length*50};
  return {left:0,right:900,top:top+index*50,bottom:top+(index+1)*50,width:900,height:50};
 }
 const top={codex:100,claude:300,xai:700}[body.dataset.provider];
 const y=top+(this===body?0:body.children.indexOf(this)*50);
 return {left:0,right:900,top:y,bottom:y+(this===body?body.children.length*50:50),width:900,height:this===body?body.children.length*50:50};
};
run(`
 globalThis.CSS={escape:value=>value};globalThis.requestAnimationFrame=fn=>fn();window.innerWidth=1440;window.innerHeight=900;
 window.open=()=>({close(){}});
 const accountPosts=[];let accountPostError=false;
 const accountRows=[
  {provider:'codex',key:'codex',rank:1,name:'Codex user',plan:'Pro',account_id:'codex-id'},
  {provider:'claude',key:'claude',rank:1,name:'Claude first',plan:'Max',account_id:'claude-id'},
  {provider:'claude',key:'claude-2',rank:2,name:'Claude second',plan:'Pro'},
  {provider:'claude',key:'claude-3',rank:3,name:'API key',plan:'API 크레딧',kind:'api_key'},
  {provider:'coral',key:'coral',rank:1,name:'API 키 …1234',kind:'api_key'}
 ].map(a=>({...a,connected:true,expires_at:'2030-01-01T00:00:00Z',subscription_until:'2020-01-01T00:00:00Z'}));
 const accountLimits=accountRows.map(a=>({...a,credits:a.key==='codex'?'12.34':'',credit_state:['codex','claude'].includes(a.key)?'usable':a.key==='claude-2'?'':'none',windows:[{label:'5h',used_percent:100,resets_at:'2030-02-01T00:00:00Z'},{label:'1주',used_percent:10,resets_at:'2030-02-02T00:00:00Z'}]}));
 const accountSettings={accounts:accountRows,credits:{codex:true},roles:{},models:{},telegram:{},login_error:{provider:'claude',message:'login failed',at:'2026-01-01T00:00:00Z'}};
 const accountFetch=fetch;
 fetch=async(path,options={})=>{
  const url=new URL(path,location),reply=data=>({ok:true,status:200,json:async()=>data,text:async()=>JSON.stringify(data)});
  if(options.method==='POST'){accountPosts.push({path:url.pathname,body:JSON.parse(options.body)});return accountPostError?{ok:false,status:400,text:async()=>JSON.stringify({error:'test failure'})}:reply({});}
  if(url.pathname==='/api/quotas')return reply(accountLimits);
  if(url.pathname==='/api/settings')return reply(accountSettings);
  return accountFetch(path,options);
 };
`);
await move('/settings/accounts');await run('refresh(true)');await flush();
const table=()=>document.querySelector('table.provider-table');
const row=key=>table().querySelectorAll('tr[data-account]').find(r=>r.dataset.account===key);
const band=()=>table().querySelector('tbody[data-provider="claude"]');
const keys=()=>band().querySelectorAll('tr[data-account]').map(r=>r.dataset.account);
const posts=()=>JSON.parse(run('JSON.stringify(accountPosts)'));
const clear=()=>run('accountPosts.length=0');
assert.equal(document.querySelectorAll('table.provider-table').length,1);
assert.equal(table().querySelectorAll('thead').length,1);
assert.deepEqual(table().querySelectorAll('th').map(n=>n.textContent),['계정','사용량','상세','동작']);
assert.deepEqual(table().querySelectorAll('.column-size').map(n=>n.dataset.size),['account','usage','detail']);
assert.deepEqual(table().querySelectorAll('colgroup col').map(n=>n.dataset.col),['account','usage','detail','accountActions']);
assert.deepEqual(table().querySelectorAll('tbody[data-provider]').map(n=>n.dataset.provider),['codex','claude','coral']);
for(const group of table().querySelectorAll('.provider-group'))assert.equal(group.querySelectorAll('button,input').length,0);
for(const key of ['codex','claude','claude-2']){
 const r=row(key),use=r.querySelector('.quota-use'),detail=r.querySelector('.account-detail');
 // One line per window: period, bar, percent, chips, values and the reset text.
 const lines=use.querySelectorAll('.quota-line');
 assert.equal(lines.length,2);
 assert.deepEqual(use.children.map(n=>n.className.split(' ')[0]),['quota-line','quota-line']);
 assert.equal(use.querySelectorAll('.reset-line').length,0);
 assert.ok(lines[0].textContent.includes(V.resetText('2030-02-01T00:00:00Z')));
 assert.ok(lines[1].textContent.includes(V.resetText('2030-02-02T00:00:00Z')));
 assert.match(detail.textContent,/플랜.*구독 만료/);assert.ok(detail.querySelector('.warning'));
 assert.doesNotMatch(detail.textContent,/토큰 만료|codex-id|claude-id/);
 assert.match(r.children[0].getAttribute('title'),/토큰 만료/);
}
assert.match(row('codex').children[0].getAttribute('title'),/codex-id/);
assert.match(row('codex').querySelector('.account-detail').textContent,/크레딧 12.34/);
assert.match(row('claude').querySelector('.account-detail').textContent,/크레딧 있음/);
assert.doesNotMatch(row('claude-2').querySelector('.account-detail').textContent,/크레딧/);
assert.equal(table().querySelectorAll('[data-credits]').length,3);
assert.equal(row('claude-3').querySelector('[data-credits]'),null);
assert.match(row('coral').textContent,/API 키/);assert.match(row('coral').querySelector('.quota-use').textContent,/API 크레딧/);assert.equal(row('coral').querySelector('[data-action="provider-disconnect"]').getAttribute('aria-label'),'키 삭제');
assert.match(row('codex').querySelector('.quota-use').textContent,/크레딧/);
assert.match(row('claude').querySelector('.quota-use').textContent,/건너뜀/);
// A long period name keeps its whole name in a focusable tooltip on the fixed period cell.
run(`accountLimits[0].windows.push({label:'1주 · claude-opus-5-5',used_percent:40,resets_at:'2030-02-03T00:00:00Z'});accountQuotas();`);
const longLabel=()=>row('codex').querySelectorAll('.quota-line')[2].querySelector('.quota-label');
assert.equal(longLabel().getAttribute('tabindex'),'0');assert.equal(longLabel().dataset.tip,'1주 · claude-opus-5-5');
assert.equal(longLabel().textContent,'1주 · claude-opus-5-5');
// Window lines are five fixed cells so the bar keeps one start and end (styles are not measured here).
const fixedCells=row('codex').querySelectorAll('.quota-line')[0];
assert.deepEqual(fixedCells.children.map(n=>n.tag),['span','progress','strong','small','span']);
assert.deepEqual(fixedCells.children.map(n=>n.className.split(' ')[0]),['chip','','','quota-reset','quota-mark']);
assert.equal(row('claude').querySelector('.quota-line .quota-mark').querySelector('.quota-skip').className,'chip quota-skip');
assert.equal(row('claude').querySelector('.quota-line .quota-mark').textContent,'건너뜀');
// A stored width larger than the area is fitted by the paint, never by the colgroup markup.
const colWidth=key=>Number(table().querySelector(`col[data-col="${key}"]`).getAttribute('width'));
const fitted=T.fitWidths('accounts',1168,{account:1000});
run(`localStorage.setItem('theora.table.accounts',JSON.stringify({account:1000}))`);
await run('refresh(true)');await flush();
// The fixture's ResizeObserver never calls the layout on observe, so only paintSettings can fit.
assert.equal(colWidth('account'),fitted.account);assert.ok(fitted.account<1000);
assert.ok(colWidth('usage')>=430);
assert.equal(run(`localStorage.getItem('theora.table.accounts')`),JSON.stringify({account:1000}));
const markup=document.createElement('div');markup.innerHTML=V.settings(run('state.settings'),'accounts');
assert.equal(markup.querySelector('col[data-col="account"]').getAttribute('width'),'1000');
// A settings read during the gesture keeps the table and handle; the end redraws it.
run(`localStorage.setItem('theora.table.accounts',JSON.stringify({account:200}))`);
await run('refresh(true)');await flush();
assert.equal(colWidth('account'),200);
const gestureTable=table(),gestureHandle=gestureTable.querySelector('[data-size="account"]');
gestureTable.querySelector('th[data-col="account"]').getBoundingClientRect=()=>({width:colWidth('account')});
dispatch('keydown',{target:gestureHandle,key:'ArrowRight'});
assert.equal(run('tableSizing.active'),true);
await run('refresh(true)');await flush();
assert.equal(table(),gestureTable,'a settings read replaced the table mid-gesture');
assert.equal(table().querySelector('[data-size="account"]'),gestureHandle);
assert.equal(colWidth('account'),210,'the gesture width was not drawn');
dispatch('keyup',{target:gestureHandle,key:'ArrowRight'});await flush();
assert.notEqual(table(),gestureTable);assert.notEqual(table().querySelector('[data-size="account"]'),gestureHandle);
assert.equal(T.readWidths('accounts').account,210,'the gesture was not saved');
assert.equal(run('state.tablePending'),false);assert.equal(run('state.settingsDirty'),false);
assert.equal(run(`localStorage.getItem('theora.table.accounts')`),JSON.stringify({account:210}),'a fitted width overwrote the stored width');
const add=document.querySelector('[data-action="account-add"]');assert.equal(table().contains(add),false);
add.click();assert.equal($('account-dialog').open,true);
assert.deepEqual($('account-choices').querySelectorAll('button').map(n=>n.textContent),['Codex 로그인','Claude 로그인','Claude API 키','xAI 로그인','Coral API 키']);
clear();$('account-dialog').querySelector('[data-provider="claude"]').click();await flush();
assert.deepEqual(posts(),[{path:'/provider/connect',body:{provider:'claude'}}]);assert.ok(!$('account-dialog'));
document.querySelector('[data-action="account-add"]').click();$('account-dialog').querySelector('[data-action="provider-key-open"]').click();
assert.equal($('key-workspace').hidden,false);assert.equal($('account-choices').hidden,true);assert.equal($('claude-key-form').hidden,false);assert.equal(document.activeElement,$('claude-key-input'));
$('claude-key-input').value='test-key';$('claude-workspace-input').value=' wrkspc_test ';clear();$('account-dialog').querySelector('[data-action="provider-key"]').click();await flush();
assert.deepEqual(posts(),[{path:'/provider/key',body:{provider:'claude',key:'test-key',workspace_id:'wrkspc_test'}}]);assert.ok(!$('account-dialog'));
document.querySelector('[data-action="account-add"]').click();
$('account-dialog').querySelector('[data-action="provider-key-open"][data-provider="coral"]').click();
assert.equal($('key-workspace').hidden,true);assert.equal($('claude-key-form').hidden,false);
$('claude-key-input').value='coral-test-key';$('claude-workspace-input').value='wrkspc_old';clear();$('account-dialog').querySelector('[data-action="provider-key"]').click();await flush();
assert.deepEqual(posts(),[{path:'/provider/key',body:{provider:'coral',key:'coral-test-key'}}]);
// Empty workspace remains explicit in the key request, and the accepted input is cleared.
document.querySelector('[data-action="account-add"]').click();$('account-dialog').querySelector('[data-action="provider-key-open"]').click();
const savedKey=$('claude-key-input');savedKey.value='key-without-workspace';clear();$('account-dialog').querySelector('[data-action="provider-key"]').click();await flush();
assert.deepEqual(posts(),[{path:'/provider/key',body:{provider:'claude',key:'key-without-workspace',workspace_id:''}}]);assert.equal(savedKey.value,'');
// Rejected registration keeps both fields in the still-open confirmation form.
document.querySelector('[data-action="account-add"]').click();$('account-dialog').querySelector('[data-action="provider-key-open"]').click();
$('claude-key-input').value='rejected-key';$('claude-workspace-input').value='wrkspc_keep';
run('accountPostError=true');clear();$('account-dialog').querySelector('[data-action="provider-key"]').click();await flush();
assert.deepEqual(posts(),[{path:'/provider/key',body:{provider:'claude',key:'rejected-key',workspace_id:'wrkspc_keep'}}]);
assert.equal($('account-dialog').open,true);assert.equal($('claude-key-input').value,'rejected-key');assert.equal($('claude-workspace-input').value,'wrkspc_keep');
run('accountPostError=false');$('account-dialog').querySelector('[data-action="account-cancel"]').click();await flush();
// Keyboard boundaries cannot include the group/error rows or another provider.
clear();dispatch('keydown',{target:row('claude'),altKey:true,key:'ArrowUp'});await flush();assert.deepEqual(posts(),[]);
dispatch('keydown',{target:row('claude'),altKey:true,key:'ArrowDown'});await flush();
assert.deepEqual(posts(),[{path:'/provider/order',body:{provider:'claude',accounts:['claude-2','claude','claude-3']}}]);
assert.deepEqual(keys(),['claude','claude-2','claude-3']); // settings read restores authoritative fixture
function point(type,target,x,y){dispatch(type,{target,button:0,pointerId:1,clientX:x,clientY:y});}
async function dragTo(target,cancel=false){
 clear();const source=row('claude'),r=source.getBoundingClientRect(),to=target.getBoundingClientRect();
 point('pointerdown',source,20,r.top+10);point('pointermove',source,20,to.top+35);
 if(cancel)dispatch('keydown',{target:source,key:'Escape'});else point('pointerup',source,20,to.top+35);
 await flush();assert.equal(run('state.dragging'),null);assert.equal(run('dragPointer'),null);
}
for(const target of [()=>band().querySelector('.provider-group'),()=>band().querySelector('.provider-error'),()=>row('codex'),()=>row('claude')]){
 await dragTo(target());assert.deepEqual(posts(),[]);assert.deepEqual(keys(),['claude','claude-2','claude-3']);
}
await dragTo(row('claude-2'),true);assert.deepEqual(posts(),[]);
await dragTo(row('claude-2'));assert.deepEqual(posts(),[{path:'/provider/order',body:{provider:'claude',accounts:['claude-2','claude','claude-3']}}]);
// A previously valid move followed by an invalid final drop also cancels.
clear();let source=row('claude');point('pointerdown',source,20,410);point('pointermove',source,20,485);point('pointerup',source,20,320);await flush();assert.deepEqual(posts(),[]);
// Sorting is presentation, never account priority; quota notices re-order live cells (§18.9).
run(`const orderLimits=JSON.stringify(accountLimits);
 accountRows.push({...accountRows[0],key:'codex-2',rank:2,name:'Codex second'});
 accountLimits.push({...accountLimits[0],key:'codex-2',rank:2});
 for(const q of accountLimits)q.windows=[{used_percent:5,label:'5h'},{used_percent:({codex:85,'codex-2':25,claude:90,'claude-2':30,'claude-3':60,coral:10})[q.key],label:'week'}];`);
await run('refresh(true)');await flush();clear();
const usageHead=()=>table().querySelector('th[data-col="usage"]');
usageHead().querySelector('button').click();
assert.deepEqual(keys(),['claude-2','claude-3','claude']);
assert.deepEqual(table().querySelector('tbody[data-provider="codex"]').querySelectorAll('tr[data-account]').map(r=>r.dataset.account),['codex-2','codex']);
for(const body of table().querySelectorAll('tbody[data-provider]'))assert.equal(body.children[0].className,'provider-group group');
assert.equal(usageHead().getAttribute('aria-sort'),'ascending');
assert.equal(row('claude').getAttribute('aria-roledescription'),'기본 순서에서만 순서를 바꿀 수 있습니다');
const sortedTable=table();
run(`accountLimits.find(q=>q.key==='claude').windows[1].used_percent=20;accountLimits.find(q=>q.key==='claude-2').windows[1].used_percent=95;`);
await run('events.handlers.tables({data:JSON.stringify({project:currentProject(),tables:["quotas"]})})');await flush();
assert.equal(table(),sortedTable,'quota notice replaced the table instead of updating its cells');
assert.deepEqual(keys(),['claude','claude-3','claude-2']);
assert.equal(usageHead().getAttribute('aria-sort'),'ascending');assert.deepEqual(posts(),[]);
for(const key of ['ArrowUp','ArrowDown'])dispatch('keydown',{target:row('claude'),altKey:true,key});
await flush();assert.deepEqual(posts(),[]);assert.deepEqual(keys(),['claude','claude-3','claude-2']);
await dragTo(row('claude-2'));assert.deepEqual(keys(),['claude','claude-3','claude-2']);assert.deepEqual(posts(),[]);
await run('refresh(true)');await flush();assert.deepEqual(keys(),['claude','claude-3','claude-2']);
assert.equal(usageHead().getAttribute('aria-sort'),'ascending','settings redraw lost the chosen order');
usageHead().querySelector('button').click();assert.equal(usageHead().getAttribute('aria-sort'),'descending');
assert.deepEqual(keys(),['claude-2','claude-3','claude']);
usageHead().querySelector('button').click();assert.equal(usageHead().getAttribute('aria-sort'),'none');
assert.deepEqual(keys(),['claude','claude-2','claude-3']);
assert.match(row('claude').getAttribute('aria-roledescription'),/드래그.*Alt/);
// A quota notice rewrites cells and re-applies the order; a reader's focus inside a row survives
// both an unchanged order and a flipped one (§18.4, UI/UX 원칙 11).
run(`for(const q of accountLimits)q.windows=[{used_percent:({claude:90,'claude-2':30,'claude-3':60})[q.key]??5,label:'week'}];`);
await run('refresh(true)');await flush();
usageHead().querySelector('button').click();
assert.deepEqual(keys(),['claude-2','claude-3','claude']);
const keptFocus=row('claude').querySelector('[data-credits]');
keptFocus.focus();assert.equal(document.activeElement,keptFocus);
run('document.drops=0');
run('accountQuotas()');
assert.deepEqual(keys(),['claude-2','claude-3','claude'],'an unchanged usage order still reordered rows');
assert.equal(run('document.drops'),0,'a quota update that kept the order removed and re-inserted the focused row');
assert.equal(document.activeElement,keptFocus,'a quota update that kept the order dropped the row focus');
run(`accountLimits.find(q=>q.key==='claude').windows[0].used_percent=20;accountLimits.find(q=>q.key==='claude-2').windows[0].used_percent=95;accountQuotas();`);
assert.deepEqual(keys(),['claude','claude-3','claude-2'],'the flipped usage did not reorder the band');
assert.ok(run('document.drops')>0,'the reordered band never moved the focused row');
assert.equal(document.activeElement,keptFocus,'a reordering quota update dropped the row focus');
assert.equal(usageHead().getAttribute('aria-sort'),'ascending');
for(let n=0;n<2;n++)usageHead().querySelector('button').click();
assert.deepEqual(keys(),['claude','claude-2','claude-3']);
clear();dispatch('keydown',{target:row('claude'),altKey:true,key:'ArrowDown'});await flush();
assert.deepEqual(posts(),[{path:'/provider/order',body:{provider:'claude',accounts:['claude-2','claude','claude-3']}}]);
run(`accountRows.pop();accountLimits.splice(0,accountLimits.length,...JSON.parse(orderLimits));`);
await run('refresh(true)');await flush();
console.log('PASS account sorting: per-provider maximum window usage, fixed group rows, live quota notice swaps rows without priority writes, redraw keeps sort, sorted keyboard/drag blocked, default restores priority editing');
// Credit and disconnect buttons cannot initiate dragging; credit changes use the account key.
for(const target of [row('claude').querySelector('[data-credits]'),row('claude').querySelector('[data-action="provider-disconnect"]')]){
 point('pointerdown',target,20,410);assert.equal(run('dragPointer'),null);
}
clear();const input=row('claude-2').querySelector('[data-credits]');
dispatch('click',{target:input});assert.equal(input.getAttribute('aria-pressed'),'true');assert.deepEqual(posts(),[]);
await run('leaveSettings()');await flush();
assert.deepEqual(posts(),[{path:'/provider/credits',body:{account:'claude-2',allow:true}}]);
assert.match(row('claude-2').querySelector('.quota-use').textContent,/크레딧/);
assert.match(row('claude').querySelector('.quota-use').textContent,/건너뜀/);
// Failed writes keep the selected value and do not change another account's chip.
run('accountPostError=true');dispatch('click',{target:input});await run('leaveSettings()');await flush();
assert.equal(input.getAttribute('aria-pressed'),'false');assert.equal(run('state.settings.credits["claude-2"]'),false);
assert.match(row('claude-2').querySelector('.model-error').textContent,/test failure/);
assert.match(row('claude-2').querySelector('.quota-use').textContent,/크레딧/);
assert.match(row('claude').querySelector('.quota-use').textContent,/건너뜀/);
run('accountPostError=false');
row('claude-2').querySelector('[data-action="settings-retry"]').click();await flush();
assert.deepEqual(posts().at(-1),{path:'/provider/credits',body:{account:'claude-2',allow:false}});
assert.equal(run('state.saveDrafts.size'),0);
assert.equal(V.accountDetail({credits:'0'}),'<p>크레딧 0</p>');
assert.equal(V.accountDetail({credits:'  ',credit_state:'usable'}),'<p>크레딧 있음</p>');
assert.equal(V.accountDetail({credits:'',credit_state:'none'}),'');
assert.equal(V.accountDetail({credits:'',credit_state:''}),'');
assert.equal(V.accountDetail({credits:null}),'');
// Navigation flushes the queued write and waits for its reply before leaving.
run(`const departureFetch=fetch;let departureRelease;fetch=async(path,options)=>{if(new URL(path,location).pathname==='/provider/credits')await new Promise(r=>departureRelease=r);return departureFetch(path,options);};`);
dispatch('click',{target:row('claude-2').querySelector('[data-credits]')});
const departure=run("navigate('/tasks')");await flush();assert.equal(run('route'),'/settings/accounts');assert.equal(run('typeof departureRelease'),'function');
run('departureRelease()');await departure;await flush();assert.equal(run('route'),'/tasks');run('fetch=departureFetch');
// Active subscription with an expired token is informational only.
{
 const a={...run('accountRows[0]'),subscription_until:'2999-01-01T00:00:00Z',expires_at:'2000-01-01T00:00:00Z',account_id:'"<img src=x onerror=bad()> javascript:bad() &'};
 const root=document.createElement('div');root.innerHTML=V.accountRow(a);
 const r=root.querySelector('tr');assert.match(r.children[0].getAttribute('title'),/토큰 만료됨/);
 assert.ok(r.children[0].getAttribute('title').includes(a.account_id));assert.equal(r.querySelector('img,a,[onerror]'),null);
 assert.doesNotMatch(r.textContent,/토큰 만료/);assert.equal(r.querySelector('.warning'),null);
}
// Use the actual pointer drag state, then attempt route departure.
await move('/settings/accounts');
{
 const source=row('claude'),r=source.getBoundingClientRect();
 point('pointerdown',source,20,r.top+10);point('pointermove',source,20,r.top+70);
 assert.ok(run('state.dragging'));
 await move('/tasks');assert.equal(run('route'),'/settings/accounts');assert.equal(table().contains(source),true);
 dispatch('keydown',{target:source,key:'Escape'});await flush();
 await move('/tasks');assert.equal(run('route'),'/tasks');
}
console.log('PASS expired token only in escaped account title, no warning for active subscription; drag prevents route departure until cancelled');
console.log('PASS account table: single header/three bodies, one usage line per window, metadata titles, minimal details, external add dialog/login/key, account credits, keyboard boundaries and pointer invalid/same/cancel/valid drops');

// The preceding navigation checks finish on the board; re-enter accounts for settings checks.
await move('/settings/accounts');
// Escape tests use the very same account/login/plan output paths, not generic esc().
const hostile=`<img src=x onerror="bad()"> ' javascript:bad()`, box=document.createElement('div');
function safe(root,text){
 assert.ok(root.textContent.includes(text),root.textContent);
 assert.equal(root.querySelectorAll('img,script,[onerror],[onclick]').length,0);
 assert.equal(root.querySelectorAll('a').filter(a=>/^(javascript|data):/.test(a.getAttribute('href')||'')).length,0);
}
run(`accountRows[0].error=${JSON.stringify(hostile)};accountRows[0].plan=${JSON.stringify(hostile)};accountRows[0].state='active';accountRows[1].state='exhausted';accountRows[1].until='2099-01-01T00:00:00Z';accountRows[2].state='rejected';accountRows[2].reason='denied first\\nnot displayed';accountRows[3].state='exhausted';accountRows[3].reason='credit: low';accountRows[3].windows=[{label:'should-not-render',used_percent:100,resets_at:'2099-01-01'}];accountRows[0].expires_at='2020-01-01T00:00:00Z';accountRows[1].expires_at='0001-01-01T00:00:00Z';accountSettings.login_error.message=${JSON.stringify(hostile)};accountLimits[0].plan=${JSON.stringify(hostile)};`);
await run('refresh(true)');await flush();
safe(row('codex').querySelector('.error-text'),hostile);safe(row('codex').querySelector('.account-detail'),hostile);
safe(band().querySelector('[role="alert"]'),hostile);
for(const [key,label] of [['codex','사용 중'],['claude','한도 소진'],['claude-2','거부됨 · denied first'],['claude-3','크레딧 소진']]){
 assert.ok(row(key).querySelector('strong').textContent.startsWith(run(`accountRows.find(a=>a.key==='${key}').rank`)+'. '));
 assert.match(row(key).getAttribute('aria-roledescription'),/드래그.*Alt/);
 assert.ok(row(key).querySelector('.badge').textContent.includes(label));
}
assert.doesNotMatch(row('claude-2').textContent,/not displayed/);
assert.match(row('codex').children[0].getAttribute('title'),/토큰 만료됨 · 다음 사용 때 갱신/);
assert.doesNotMatch(row('claude').children[0].getAttribute('title'),/0001/);
assert.match(row('claude-3').textContent,/API 크레딧/);assert.equal(row('claude-3').querySelector('.quota-line'),null);
box.innerHTML=V.quotaDetails(run('accountRows[3]'),'claude-3');assert.equal(box.querySelector('.quota-window'),null);
assert.equal(row('claude-3').querySelector('[data-action="provider-disconnect"]').getAttribute('aria-label'),'키 삭제');
assert.equal(row('claude').querySelector('[data-action="provider-disconnect"]').getAttribute('aria-label'),'연결 해제');
clear();row('claude-3').querySelector('[data-action="provider-disconnect"]').click();await flush();
$('settings-confirm').querySelector('[data-action="settings-confirm-ok"]').click();await flush();
assert.deepEqual(posts().at(-1),{path:'/provider/disconnect',body:{provider:'claude',account:'claude-3'}});
document.querySelector('[data-action="account-add"]').click();document.querySelector('[data-action="provider-key-open"]').click();
assert.equal($('claude-key-input').getAttribute('type'),'password');$('account-dialog').close();
box.innerHTML=V.accountRow({provider:hostile,key:hostile,name:hostile,error:hostile,account_id:hostile,kind:'',rank:1,state:'idle',plan:hostile});safe(box,hostile);
assert.equal(box.querySelector('tr').dataset.account,hostile);assert.equal(box.querySelector('tr').dataset.provider,hostile);assert.equal(box.querySelector('[data-action="provider-disconnect"]').dataset.name,hostile);assert.match(box.querySelector('.badge').textContent,/대기/);
box.innerHTML=V.accountRow({provider:'codex',key:hostile,name:'Alias',rank:1,kind:'oauth',state:'idle'},{});assert.equal(box.querySelector('[data-credits]').dataset.credits,hostile);assert.equal(box.querySelector('[data-credits]').getAttribute('aria-pressed'),'false');assert.equal(box.querySelectorAll('img,script,[onerror],[onclick]').length,0);
// Each chip belongs only to the exhausted, not-yet-reset window.
for(const percent of [99,100])for(const reset of ['2020-01-01','2099-01-01'])for(const allow of [false,true])for(const credit of ['none','usable']){
 box.innerHTML=V.quotaCells({key:'codex',connected:true,credit_state:credit,windows:[{label:'5h',used_percent:percent,resets_at:reset},{label:'week',used_percent:10,resets_at:'2099-01-01'}]},{codex:allow});
 const lines=box.querySelectorAll('.quota-line'),expected=percent===100&&reset==='2099-01-01';
 assert.equal(lines[0].querySelectorAll('.quota-credit,.quota-skip').length,Number(expected));
 if(expected)assert.ok(lines[0].querySelector(allow&&credit!=='none'?'.quota-credit':'.quota-skip'));
 assert.equal(lines[1].querySelectorAll('.quota-credit,.quota-skip').length,0);
}

// Settings tables use the real controller's sizing and delete paths (§18.9).
run(`const settingsTableFetch=fetch;
 accountSettings.assistant={mode:'sandbox',detect_threshold:0.65,rules:[
  {kind:'run',target:['last'],outside:false,action:'deny'},
  {kind:'run',target:['first'],outside:true,action:'ask'},
  {kind:'run',target:['middle'],outside:false,action:'allow'}]};
 const tableBudget={root:'fixture',limits:{core_lines:2000,core_package_lines:2000,cmd_theora_lines:2000,core_packages:20,sqlite_tables:20},measured:{core_lines:1200,core_package_lines:900,cmd_theora_lines:1000,core_packages:10,sqlite_tables:5}};
 const tableMCP={servers:[{name:'large',kind:'command',command:['large'],state:'connected',tool_count:1200,tools:['write']},{name:'small',kind:'url',url:'https://example.invalid',state:'error',error:'offline',tool_count:900}]};
 fetch=async(path,options={})=>{
  const url=new URL(path,location),reply=data=>({ok:true,status:200,json:async()=>data,text:async()=>JSON.stringify(data)});
  if(url.pathname==='/api/settings/budget')return reply(tableBudget);
  if(url.pathname==='/api/mcp')return reply(tableMCP);
  if(url.pathname==='/settings/assistant/rule'){
   const body=JSON.parse(options.body);accountPosts.push({path:url.pathname,body});
   accountSettings.assistant.rules=accountSettings.assistant.rules.filter(r=>JSON.stringify(r)!==JSON.stringify(body.rule));return reply({});
  }
  return settingsTableFetch(path,options);
 };`);
function settingsFrame(name,cols,boundary) {
 const table=document.querySelector(`[data-table="${name}"]`);assert.ok(table,name+' must use the shared frame');
 assert.deepEqual(table.querySelectorAll('th').map(n=>n.dataset.col),cols);
 assert.deepEqual(table.querySelectorAll('[data-sort]').map(n=>n.dataset.sort),cols);
 assert.equal(table.querySelectorAll('[data-size]').length,cols.length-1);
 // The fixture has no mutation delivery; perform the resize-observer layout explicitly.
 run('tableSizing.layout()');
 const widths=()=>table.querySelectorAll('col').map(n=>Number(n.getAttribute('width')));
 const target=table.querySelector(`[data-size="${boundary}"]`),index=cols.indexOf(boundary);
 target.closest('th').getBoundingClientRect=()=>({width:widths()[index]});
 const press=key=>{dispatch('keydown',{target,key});dispatch('keyup',{target,key});};
 press('ArrowLeft');const before=widths();press('ArrowRight');
 assert.deepEqual(widths(),before.map((n,i)=>n+(i===index?10:i===index+1?-10:0)),name+' neighbouring widths');
 assert.equal(widths().reduce((n,v)=>n+v,0),before.reduce((n,v)=>n+v,0),name+' total width');
 const saved=JSON.parse(run(`localStorage.getItem('theora.table.${name}')`));
 assert.equal(saved[cols[index+1]],widths()[index+1],name+' fixed widths must be stored locally');
 assert.equal(saved[boundary],undefined,name+' room width must not be stored');
 assert.ok(table.querySelectorAll('th').every(n=>n.getAttribute('aria-sort')==='none'));
 return table;
}
await move('/settings/execution');await flush();
const budgetTable=settingsFrame('budget',['item','limit','measured','rate'],'item');
budgetTable.querySelector('[data-sort="rate"]').click();
assert.deepEqual(budgetTable.querySelectorAll('tbody tr').map(r=>r.querySelector('[data-col="rate"]').getAttribute('data-sort-value')),['25','45','50','50','60']);
await move('/settings/mcp');await flush();
const mcpTable=settingsFrame('mcp',['name','kind','status','tools','actions'],'name');
mcpTable.querySelector('[data-sort="tools"]').click();
assert.deepEqual(mcpTable.querySelectorAll('[data-action="mcp-delete"]').map(n=>n.dataset.name),['small','large']);
await move('/settings/chat');await flush();
const rulesTable=settingsFrame('rules',['target','outside','action','delete'],'target');
rulesTable.querySelector('[data-sort="action"]').click();
const firstRule=$('assistant-rules').querySelector('tr');
assert.equal(firstRule.querySelector('[data-col="action"]').textContent,'매번 묻기');
assert.equal(firstRule.querySelector('button').dataset.index,'1');
clear();firstRule.querySelector('button').click();await flush();
assert.deepEqual(posts(),[{path:'/settings/assistant/rule',body:{op:'delete',rule:{kind:'run',target:['first'],outside:true,action:'ask'}}}]);
assert.equal($('assistant-rules').querySelector('tr [data-col="action"]').textContent,'바로 허락','the updated rule rows lost the chosen order');
assert.equal($('assistant-rules').querySelector('button').dataset.index,'1','updated rows must use the new saved array indices');
assert.equal(rulesTable.querySelector('th[data-col="action"]').getAttribute('aria-sort'),'ascending');
run('fetch=settingsTableFetch');await move('/settings/accounts');
console.log('PASS budget/MCP/rules: shared heads and adjacent +10/-10 sizing, raw numeric rate/tool order, sorted deletion sends original rule and updated rows retain sort with new indices');
// Shared scripted API and clock: all edits go through shipped event handlers.
run(`
 const settingsFetch=fetch, settingsPosts=[], settingsReplies=[], settingsReads=[], settingsTimers=new Map();let settingsTimerID=0,settingsTick=0;
 setTimeout=(fn,ms)=>{const id=++settingsTimerID;settingsTimers.set(id,{fn,at:settingsTick+ms});return id;};clearTimeout=id=>settingsTimers.delete(id);
 let settingsHold=false,settingsRelease,settingsStatus=200,settingsRoleError='roles.implementer[0]: invalid model',settingsRevision=0,modelsHold=true,modelsRelease,modelsReads=0,settingsReadHold=false,settingsReadRelease,cacheReads=[],cacheHold=false,cachePending=[],cacheFail=false,cacheFailFor=new Set(),cacheTag=0;
 let measureHold=false,measureRelease,measureReply={};
 const measure={reply:value=>measureReply=value,hold:on=>{measureHold=on;}};
 // Each read carries the tag current when it started, so a test can tell which
 // reply painted. Tag 0 is the default answer the earlier assertions expect.
 const cacheServer=tag=>({days:7,since:'2026-10-20T00:00:00Z',rows:[{provider:'claude',ttl:'1h',counts:{follows:4+tag,prefix:1,target:0,gap_5_60:0,gap_60:0,unknown:0,hit_5_60:3}},{provider:'claude',ttl:'5m',counts:{follows:2,prefix:0,target:0,gap_5_60:1,gap_60:0,unknown:0,hit_5_60:0}}]});
 // The month answers with a distinct row so a reply can be traced to its period.
 // A period listed in cacheEmptyFor has records but none inside it.
 let cacheEmptyFor=new Set();
 const cacheFor=(search,tag)=>cacheEmptyFor.has(search)?{days:1,since:'2026-09-01T00:00:00Z',rows:[]}:search==='?days=30'?{days:30,since:'2026-10-01T00:00:00Z',rows:[{provider:'claude',ttl:'1h',counts:{follows:9+tag,prefix:0}}]}:cacheServer(tag);
 const target=(provider,model)=>({provider,model,effort:'high',service_tier:'default'});
 const settingsObjects={};
 const settingsServer={...accountSettings,revision:'r0',limits:{max_parallel_tasks:2},cache:{claude_ttl:'1h'},judge:{key:false,enabled:true,url:'https://typesafe.invalid/'},models_shown:['codex:sol','claude:a','xai:x'],roles:{implementer:[target('codex','sol')],reviewer:[{...target('codex','retired'),service_tier:'priority'}],maestro:[target('codex','sol')],briefer:[target('codex','sol')],curator:[],retro:[]},roles_inherited:{maestro:'implementer',briefer:'maestro'}};
 const modelCatalog={codex:[{id:'sol',provider_tokens:100,context_tokens:100,listed:true,reasoning_efforts:['low','medium','high','xhigh','max'],service_tiers:[{id:'priority',name:'Fast'}]},{id:'extra',provider_tokens:100,context_tokens:100,listed:true,reasoning_efforts:['high','max'],service_tiers:[{id:'priority',name:'Fast',description:'extra'}]},{id:'unknown',provider_tokens:0,context_tokens:0,listed:true},{id:'tabled',provider_tokens:0,context_tokens:1000000,listed:true},{id:'retired',provider_tokens:0,context_tokens:0,listed:false}],claude:[{id:'a',provider_tokens:100,context_tokens:100,listed:true,reasoning_efforts:['low','medium','high','xhigh','max'],service_tiers:[]}],xai:[{id:'x',provider_tokens:100,context_tokens:100,listed:true,reasoning_efforts:['low','high']}],status:{codex:{ok:true},claude:{ok:false,error:'lookup failed'},xai:{ok:true}}};
 // /api/settings carries the saved selection and its stored capabilities, not the live lookup.
 settingsServer.models={codex:[{id:'sol',context_tokens:100,listed:true,reasoning_efforts:['low','medium','high','xhigh','max'],service_tiers:[{id:'priority',name:'Fast'}]},{id:'extra',context_tokens:100,listed:true,reasoning_efforts:['high','max'],service_tiers:[{id:'priority',name:'Fast',description:'extra'}]},{id:'tabled',context_tokens:0,listed:true}],claude:[{id:'a',context_tokens:100,listed:true,reasoning_efforts:['low','medium','high','xhigh','max'],service_tiers:[]},{id:'retained',context_tokens:234567,listed:true,reasoning_efforts:['high','max'],service_tiers:[]}],xai:[{id:'x',context_tokens:100,listed:true,reasoning_efforts:['low','high']}]};
 settingsServer.models_shown.push('claude:retained');
 modelCatalog.claude.push({id:'retained',provider_tokens:0,context_tokens:0,listed:true,capability_lookup_failed:true});
 fetch=async(path,options={})=>{
  const url=new URL(path,location),reply=data=>({ok:true,status:200,json:async()=>JSON.parse(JSON.stringify(data)),text:async()=>JSON.stringify(data)});
  if(options.method==='POST'){
   settingsPosts.push({path:url.pathname,body:JSON.parse(options.body),keepalive:options.keepalive});
   if(url.pathname==='/settings/models/measure'){
    if(measureHold)await new Promise(resolve=>measureRelease=resolve);
    return {ok:true,status:200,text:async()=>JSON.stringify(measureReply)};
   }
   if(settingsHold)await new Promise(resolve=>settingsRelease=resolve);
   const body=JSON.parse(options.body);let status=settingsStatus;
   if(status===200&&url.pathname==='/settings/cache'){settingsServer.cache={claude_ttl:body.claude_ttl};}
   if(status===200&&url.pathname==='/settings/roles'){
    if(JSON.stringify(body.before)!==JSON.stringify(settingsServer.roles[body.role]))status=409;
    else {
     const parent=settingsServer.roles_inherited[body.role];
     if(parent&&JSON.stringify(body.entries)!==JSON.stringify(settingsServer.roles[parent]))delete settingsServer.roles_inherited[body.role];
     delete settingsObjects[body.role];settingsServer.roles[body.role]=body.entries;
     for(const name of ['maestro','briefer','curator','retro']){
      if(settingsObjects[name])settingsServer.roles[name]=[{...settingsServer.roles[name==='maestro'?'implementer':'maestro'][0],...settingsObjects[name]}];
      else if(settingsServer.roles_inherited[name])settingsServer.roles[name]=settingsServer.roles[settingsServer.roles_inherited[name]];
     }
    }
   }
   settingsReplies.push(status);settingsServer.revision='r'+(++settingsRevision);
   return {ok:status===200,status,text:async()=>JSON.stringify(status===200?{revision:settingsServer.revision,roles:settingsServer.roles,roles_inherited:settingsServer.roles_inherited}:{error:url.pathname==='/settings/roles'?settingsRoleError:'test refusal'})};
  }
  if(url.pathname==='/api/settings'){settingsReads.push(url.pathname+url.search);if(settingsReadHold)await new Promise(resolve=>settingsReadRelease=resolve);return reply(settingsServer);}
  if(url.pathname==='/api/settings/models'){modelsReads++;if(modelsHold)await new Promise(resolve=>modelsRelease=resolve);return reply(modelCatalog);}
  if(url.pathname==='/api/settings/budget')return reply({error:'fixture budget unavailable'});
  if(url.pathname==='/api/settings/cache'){
   const request={search:url.search,tag:cacheTag};cacheReads.push(url.search);
   if(cacheHold){cachePending.push(request);await new Promise(resolve=>request.release=resolve);}
   if(cacheFail||cacheFailFor.has(url.search))throw new Error('cache rows unavailable');
   return reply(cacheFor(url.search,request.tag));
  }
  return settingsFetch(path,options);
 };
 state.settings=null;state.models=null;state.modelsRequested=false;
`);
const sent=()=>JSON.parse(run('JSON.stringify(settingsPosts)'));
const clearSent=()=>run('settingsPosts.length=0;settingsReplies.length=0');
const save=async()=>{await run('leaveSettings()');await flush();};
const advance=async(ms=500)=>{run(`settingsTick+=${ms}`);for(const [id,timer] of [...run('settingsTimers')])if(timer.at<=run('settingsTick')){run('settingsTimers').delete(id);timer.fn();}await flush();};
const role=name=>document.querySelector(`tbody[data-role="${name}"]`), entries=name=>role(name).querySelectorAll('tr[data-role-row]');
const first=()=>entries('implementer')[0], picks=entry=>entry.querySelectorAll('[data-pick]');
const pick=(entry,key)=>{const option=picks(entry).find(n=>n.dataset.pick===key);assert.ok(option,'missing '+key);option.click();};
await run('refresh(true)');await move('/settings/execution');assert.equal(run('modelsReads'),0);
assert.deepEqual(Array.from(run('settingsReads')),['/api/settings?profiles=1']);
const limit=$('max-parallel-tasks');assert.equal(limit.value,'2');assert.equal(limit.getAttribute('required'),'');assert.equal($('limits-section').querySelector('[data-save="limits"]').getAttribute('role'),'status');
limit.value='20';dispatch('input',{target:limit});await save();assert.deepEqual(sent(),[]);assert.match($('limits-section').querySelector('.model-error').textContent,/1~16/);
run('settingsStatus=400');limit.value='3';dispatch('input',{target:limit});await save();assert.equal(sent().at(-1).body.max_parallel_tasks,3);assert.match($('limits-section').querySelector('.model-error').textContent,/test refusal/);
run('state.saveDrafts.clear();state.saveQueue.clear();state.saveMarks.clear();settingsStatus=200');clearSent();
// The cache card shows the file's time and the period table read on this visit only (§18.9).
// A browser radio group unchecks its siblings; select one the same way here.
const chooseTtl=value=>{for(const input of document.querySelectorAll('#cache-section [data-cache]'))input.checked=input.value===value;dispatch('change',{target:document.querySelector(`#cache-section [data-cache][value="${value}"]`)});};
assert.equal(document.querySelector('#cache-section [data-cache]:checked').value,'1h');
assert.deepEqual(Array.from(run('cacheReads')),['?days=7']);
assert.deepEqual(Array.from(document.querySelectorAll('#cache-section [data-cache-report] tbody tr')).map(r=>r.dataset.cacheRow),['claude/1h','claude/5m']);
assert.match(document.querySelector('[data-cache-row="claude/1h"]').textContent,/Claude 1시간/);
const cells=row=>Array.from(document.querySelectorAll(`[data-cache-row="${row}"] td`)).map(n=>n.textContent);
assert.equal(cells('claude/1h').length,9);
assert.equal(cells('claude/1h')[0],'Claude 1시간');assert.equal(cells('claude/1h')[1],'4');assert.equal(cells('claude/1h')[2],'1 (25%)');
assert.equal(cells('claude/5m')[2],'1 (50%)');
const reasonCells=row=>cells(row).slice(3,8);
assert.deepEqual(reasonCells('claude/1h'),['1','0','0','0','0']);
assert.deepEqual(reasonCells('claude/5m'),['0','0','1','0','0']);
assert.match(document.querySelector('#cache-section [data-cache-report] small').textContent,/집계 시작/);
// A chosen time autosaves through the shared queue and clears the draft on success.
chooseTtl('5m');await save();
assert.equal(sent().at(-1).path,'/settings/cache');assert.equal(sent().at(-1).body.claude_ttl,'5m');
assert.equal(run('state.saveDrafts.has("cache")'),false);assert.equal(document.querySelector('#cache-section [data-cache]:checked').value,'5m');
// A refused save keeps the choice, shows the error on the card and offers a retry.
run('settingsStatus=400');chooseTtl('1h');await save();
assert.equal(document.querySelector('#cache-section [data-cache]:checked').value,'1h');assert.match(document.querySelector('#cache-section .model-error').textContent,/test refusal/);
run('settingsStatus=200');clearSent();
// Changing the period reads once for the new period and keeps rows for it.
const daysSelect=document.querySelector('[data-cache-days]');daysSelect.value='30';dispatch('change',{target:daysSelect});await flush();
assert.deepEqual(Array.from(run('cacheReads')),['?days=7','?days=30']);assert.equal(run('state.cacheDays'),'30');
assert.deepEqual(Array.from(document.querySelectorAll('[data-cache-days] option')).map(n=>[n.getAttribute('value'),n.hasAttribute('selected')]),[['1',false],['7',false],['30',true]]);
assert.equal(cells('claude/1h')[1],'9','the month reply did not paint');
// Leaving the tab forgets the visit so returning reads again instead of showing a stale table.
await move('/settings/accounts');await move('/settings/execution');await flush();
assert.deepEqual(Array.from(run('cacheReads')),['?days=7','?days=30','?days=30']);
// A failed read is an error on the card, never an empty zero table.
run(`cacheHold=true;cachePending.length=0`);daysSelect.value='1';dispatch('change',{target:daysSelect});await flush();
run('cacheFail=true');await run('cachePending[0].release()');await flush();
assert.match(document.querySelector('#cache-section [data-cache-report]').textContent,/cache rows unavailable/);assert.equal(document.querySelector('#cache-section [data-cache-report] table'),null);
run('cacheFail=false');
// A late failure from an abandoned period never replaces the newest table (§18.3).
run('cacheHold=true;cachePending.length=0;cacheFailFor.add("?days=1")');
daysSelect.value='1';dispatch('change',{target:daysSelect});await flush();
daysSelect.value='30';dispatch('change',{target:daysSelect});await flush();
run('cachePending.find(r=>r.search==="?days=30").release()');await flush();
assert.equal(cells('claude/1h')[1],'9','the newest period did not paint');
run('cachePending.find(r=>r.search==="?days=1").release()');await flush();
assert.equal(cells('claude/1h')[1],'9','a late failure replaced the newest table');
assert.doesNotMatch(document.querySelector('#cache-section [data-cache-report]').textContent,/cache rows unavailable/);
// The same in the other order: 7→30→7 keeps the second week read, not the first.
run('cachePending.length=0;cacheFailFor.clear();cacheTag=1');
daysSelect.value='7';dispatch('change',{target:daysSelect});await flush();
run('cacheTag=2');daysSelect.value='30';dispatch('change',{target:daysSelect});await flush();
run('cacheTag=3');daysSelect.value='7';dispatch('change',{target:daysSelect});await flush();
run('cachePending.filter(r=>r.search==="?days=7").at(-1).release()');await flush();
assert.equal(cells('claude/1h')[1],'7','the current week read did not paint');
run('cachePending.filter(r=>r.search==="?days=7").at(0).release()');await flush();
assert.equal(cells('claude/1h')[1],'7','an abandoned week read overwrote the current one');
run('cacheTag=0;cacheHold=false;for(const r of cachePending.splice(0))r.release()');await flush();
// A read still in flight when the tab is left never paints into the next visit (§18.3).
run('cacheHold=true;cachePending.length=0;cacheTag=5');
daysSelect.value='7';dispatch('change',{target:daysSelect});await flush();
assert.equal(run('cachePending.length'),1,'the first visit did not hold its read');
await move('/settings/accounts');
run('cacheTag=6');
await move('/settings/execution');await flush();
assert.equal(run('cachePending.length'),2,'re-entry did not read again');
run('cachePending.at(-1).release()');await flush();
assert.equal(cells('claude/1h')[1],'10','the re-entered visit did not paint its own reply');
// The first visit's read is still pending: its late success stays out of the table.
run('cachePending.at(0).release()');await flush();
assert.equal(cells('claude/1h')[1],'10','a previous visit reply overwrote the re-entered table');
// The same for a late failure: abandon a held read, paint the next visit, then fail it.
run('cachePending.length=0;cacheTag=7');
daysSelect.value='30';dispatch('change',{target:daysSelect});await flush();
assert.equal(run('cachePending.length'),1,'the abandoned month read did not start');
await move('/settings/accounts');
run('cacheTag=8');
await move('/settings/execution');await flush();
assert.equal(run('cachePending.length'),2,'the second re-entry did not hold both reads');
run('cachePending.at(-1).release()');await flush();
assert.equal(cells('claude/1h')[1],'17','the second re-entered visit did not paint its own reply');
run('cacheFailFor.add("?days=30");cachePending.at(0).release()');await flush();
assert.equal(cells('claude/1h')[1],'17','an abandoned visit failure replaced the re-entered table');
assert.doesNotMatch(document.querySelector('#cache-section [data-cache-report]').textContent,/cache rows unavailable/);
run('cacheFailFor.clear();cacheFail=false;cacheTag=0;cacheHold=false;for(const r of cachePending.splice(0))r.release()');await flush();
// A period with no rows still shows the collection start (§18.9).
run('cacheHold=true;cachePending.length=0;cacheTag=4');
run('cacheEmptyFor=new Set(["?days=1"])');daysSelect.value='1';dispatch('change',{target:daysSelect});await flush();
run('cachePending.at(-1).release()');await flush();
assert.equal(document.querySelector('#cache-section [data-cache-report] table'),null);
assert.match(document.querySelector('#cache-section [data-cache-report]').textContent,/이 기간에 기록이 없습니다/);
assert.match(document.querySelector('#cache-section [data-cache-report] small').textContent,/집계 시작/,'an empty period hid the collection start');
run('cacheEmptyFor.clear();cacheTag=0;cacheHold=false;for(const r of cachePending.splice(0))r.release()');await flush();
console.log('PASS execution cache card: file time selected, period read on tab open and change, reason counts with integer percent, autosave queue, refused save, failed read, empty period start and abandoned-period replies kept visible');
// Clear this block's kept draft and mark so later queue assertions count only their own kind.
run('state.saveDrafts.delete("cache");state.saveMarks.delete("cache");state.saveQueue.delete("cache")');
await move('/settings/roles');assert.equal(run('modelsReads'),1);await advance();assert.deepEqual(sent(),[]);
assert.equal(entries('reviewer')[0].querySelector('.toggle-state'),null);
const fastState=node=>[node.disabled,node.getAttribute('aria-hidden'),node.getAttribute('tabindex')];
assert.deepEqual(fastState(entries('reviewer')[0].querySelector('.fast-toggle')),[true,'true','-1'],'a model without Fast keeps its cell and is not operable');
assert.equal(run('readRoles().reviewer[0].service_tier'),'priority','an unavailable Fast cell changed the stored tier');
// A pending model read must not overwrite the edit or its unsent draft.
const fast=first().querySelector('.fast-toggle');assert.equal(fast.getAttribute('aria-label'),'빠른 모드');fast.click();assert.equal(fast.getAttribute('aria-pressed'),'true');
run('modelsHold=false;modelsRelease()');await flush();assert.equal(first().querySelector('.fast-toggle').getAttribute('aria-pressed'),'true');
await advance(499);assert.deepEqual(sent(),[]);await advance(1);assert.equal(sent().at(-1).body.entries[0].service_tier,'priority');
first().querySelector('.fast-toggle').click();await save();assert.equal(sent().at(-1).body.entries[0].service_tier,'default');
await run('refreshOnce()');assert.equal(run('modelsReads'),1);
// Only the six settings roles are displayed and saved; design uses room snapshots.
assert.equal(role('designer'),null);assert.deepEqual(Object.keys(sent().at(-1).body).sort(),['before','entries','role']);assert.equal(sent().at(-1).body.role,'implementer');
// Untouched children follow the accepted parent without their own POST or save marks.
for(const name of ['maestro','briefer']){assert.equal(entries(name)[0].dataset.model,first().dataset.model);assert.equal(role(name).querySelector('[data-save]').textContent,'');}
const nameButton=first().querySelector('.model-name'), menu=first().querySelector('.model-menu');
assert.equal(document.querySelector('.toggle-state'),null);
for(const body of document.querySelectorAll('tbody[data-role]')){
 const head=body.querySelector('.role-group'),group=head.querySelector('.group-head');
 assert.equal(head.querySelector('[data-action=role-add]').parent,group);assert.ok(group.querySelector('strong'));assert.equal(group.querySelectorAll('small').length,3);assert.ok(group.querySelector('.role-inherited'));
 for(const entry of body.querySelectorAll('tr[data-role-row]'))assert.equal(entry.querySelector('.model-name').querySelector('[data-icon=down]'),null);
}
assert.equal(nameButton.getAttribute('aria-haspopup'),'listbox');assert.equal(menu.getAttribute('role'),'listbox');assert.equal(menu.getAttribute('aria-label'),'모델');
assert.deepEqual(menu.querySelectorAll('[role="group"]').map(n=>n.getAttribute('aria-label')),['Codex','Claude','xAI','순서']);
assert.equal(role('implementer').querySelector('[data-save="role:implementer"]').getAttribute('role'),'status');for(const item of picks(first()))assert.equal(item.getAttribute('role'),'option');
assert.deepEqual(menu.querySelectorAll('.menu-head').map(n=>n.textContent),['Codex','Claude','xAI']);
assert.equal(picks(first()).find(n=>n.dataset.pick==='codex:sol').getAttribute('aria-selected'),'true');assert.ok(picks(first()).find(n=>n.dataset.pick==='codex:sol').querySelector('svg'));
assert.ok(picks(first()).some(n=>n.dataset.pick==='codex:retired'&&n.textContent.includes('(목록에 없음)')));
assert.ok(!picks(first()).some(n=>n.dataset.pick==='codex:extra'));assert.ok(picks(first()).some(n=>n.dataset.pick==='claude:a'));assert.doesNotMatch(menu.textContent,/\[object Object\]/);
assert.equal(nameButton.textContent,'sol','the trigger carries only the model name');assert.equal(first().querySelector('[data-col=provider]').textContent,'codex','the provider is its own column in the row');
nameButton.click();assert.equal(menu.hidden,false);assert.equal(nameButton.getAttribute('aria-expanded'),'true');
entries('reviewer')[0].querySelector('.model-name').click();assert.equal(menu.hidden,true);assert.equal(nameButton.getAttribute('aria-expanded'),'false');
document.body.click();assert.equal(entries('reviewer')[0].querySelector('.model-menu').hidden,true);
nameButton.click();dispatch('keydown',{target:document.activeElement,key:'ArrowDown'});assert.notEqual(document.activeElement.dataset.pick,'codex:sol');dispatch('keydown',{target:document.activeElement,key:'ArrowUp'});assert.equal(document.activeElement.dataset.pick,'codex:sol');
dispatch('keydown',{target:document.activeElement,key:'Escape'});assert.equal(menu.hidden,true);assert.equal(document.activeElement,nameButton);
dispatch('keydown',{target:picks(first()).find(n=>n.dataset.pick==='claude:a'),key:'Enter'});await save();assert.equal(first().querySelector('[data-col=provider]').textContent,'claude');assert.equal(first().querySelector('[name="effort"]').max,4);assert.equal(first().querySelector('.fast-toggle').disabled,true);assert.equal(sent().at(-1).body.entries[0].provider,'claude');assert.equal(picks(first()).find(n=>n.dataset.pick==='claude:a').getAttribute('aria-selected'),'true');assert.equal(picks(first()).find(n=>n.dataset.pick==='codex:sol').getAttribute('aria-selected'),'false');
pick(first(),'xai:x');await save();assert.equal(first().querySelector('[name="effort"]').max,1);
assert.deepEqual(fastState(first().querySelector('.fast-toggle')),[true,'true','-1']);assert.equal(first().querySelector('.toggle-state'),null);
pick(first(),'claude:a');await save();assert.equal(first().querySelector('[name="effort"]').max,4);
assert.deepEqual(fastState(first().querySelector('.fast-toggle')),[true,'true','-1']);assert.equal(first().querySelector('.toggle-state'),null);
// The row is drawn from the saved array, so a value put only on the DOM never reaches a save.
const rangeNow=()=>first().querySelector('[name="effort"]');
rangeNow().dataset.current='ultra';run('roleEffort(document.querySelector(\'tbody[data-role="implementer"] tr[data-role-row]\'))');
assert.match(first().querySelector('output').textContent,/ultra · 지원 목록에 없음/);assert.equal(rangeNow().disabled,false);
await save();assert.equal(sent().at(-1).body.entries[0].effort,'high','a DOM-only value reached the saved array');
// A value outside the support list that the saved array holds stays and a tier edit saves it unchanged.
run(`state.roleArrays.set('implementer',[{provider:'codex',model:'sol',effort:'ultra',service_tier:''}])`);
run('paintRole("implementer")');assert.match(first().querySelector('output').textContent,/ultra · 지원 목록에 없음/);
first().querySelector('.fast-toggle').click();await save();assert.equal(sent().at(-1).body.entries[0].effort,'ultra');assert.equal(sent().at(-1).body.entries[0].service_tier,'priority');
pick(first(),'claude:a');await save();
rangeNow().value='4';rangeNow().oninput();rangeNow().onchange();await save();assert.equal(sent().at(-1).body.entries[0].effort,'max');
// Drive the real role row with changing capability counts and selected indices.
const roleLevels=['low','medium','high','xhigh','max'];
for(const [levels,current,gaps,at] of [[roleLevels,'medium',4,1],[roleLevels.slice(0,4),'xhigh',3,3],[[],'max',1,0],[['high'],'high',1,0]]) {
 run(`state.settings.savedModels.claude.find(m=>m.id==='a').reasoning_efforts=${JSON.stringify(levels)}`);
 const range=rangeNow();range.dataset.current=current;run('roleEffort(document.querySelector(\'tbody[data-role="implementer"] tr[data-role-row]\'))');
 assert.equal(range.max,Math.max(0,levels.length-1));assert.equal(range.disabled,!levels.length);
 assert.equal(range.style.getPropertyValue('--gaps'),String(gaps));assert.equal(range.style.getPropertyValue('--at'),String(at));
 if(levels.length){range.value='0';range.oninput();assert.equal(range.style.getPropertyValue('--at'),'0');}
}
run(`state.settings.savedModels.claude.find(m=>m.id==='a').reasoning_efforts=${JSON.stringify(roleLevels)}`);
rangeNow().dataset.current='max';run('roleEffort(document.querySelector(\'tbody[data-role="implementer"] tr[data-role-row]\'))');
console.log('PASS role slider variables: five/index 1, four/index 3, zero and one level; input repaints index without changing disabled rules');
// A nil strength list shows the value and its note with no steps at all (§18.9, §5.9).
pick(first(),'codex:retired');await save();assert.equal(first().querySelector('[name="effort"]'),null,'a model with no strength list kept its slider');assert.match(first().querySelector('.effort-text').textContent,/max · 지원 미확인/);assert.deepEqual(fastState(first().querySelector('.fast-toggle')),[true,'true','-1']);
pick(first(),'xai:x');await save();
// Adding is not a save until a valid model has been selected; deletion never removes the last item.
clearSent();role('implementer').querySelector('[data-action="role-add"]').click();assert.equal(entries('implementer').at(-1).querySelector('.model-menu').hidden,false);await save();assert.deepEqual(sent(),[]);
pick(entries('implementer').at(-1),'codex:sol');await save();assert.equal(sent().at(-1).body.entries.length,2);
entries('implementer')[1].querySelector('[data-move="up"]').click();await save();assert.deepEqual(sent().at(-1).body.entries.map(r=>r.model),['sol','x']);
entries('implementer')[0].querySelector('[data-move="down"]').click();await save();assert.deepEqual(sent().at(-1).body.entries.map(r=>r.model),['x','sol']);
entries('implementer')[0].querySelector('[data-move="delete"]').click();await save();assert.deepEqual(sent().at(-1).body.entries.map(r=>r.model),['sol']);assert.equal(first().querySelector('[data-move="delete"]'),null);
// A field edit marks only its row; combined edits union rows; list edits mark this role only.
role('implementer').querySelector('[data-action="role-add"]').click();pick(entries('implementer').at(-1),'xai:x');await save();
role('reviewer').querySelector('[data-action="role-add"]').click();clearSent();
const pendingMarks=()=>document.querySelectorAll('[data-save]').filter(n=>n.querySelector('[data-icon=spinner]')).map(n=>n.dataset.save);
const savingMark=node=>{assert.equal(node.textContent,'');assert.equal(node.children.length,1);assert.equal(node.children[0].getAttribute('data-icon'),'spinner');assert.equal(node.getAttribute('aria-label'),'저장 중');assert.equal(node.title,'저장 중');};
let effort=first().querySelector('[name="effort"]');effort.value=0;effort.oninput();effort.onchange();
assert.deepEqual(pendingMarks(),['role:implementer']);savingMark(role('implementer').querySelector('[data-save]'));assert.equal(run('state.saveMarks.get("role:implementer").phase'),'pending');
const second=entries('implementer')[1].querySelector('[name="effort"]');second.value=0;second.oninput();second.onchange();
assert.deepEqual(pendingMarks(),['role:implementer']);run('settingsHold=true');await advance();
assert.equal(run('state.saveMarks.get("role:implementer").phase'),'saving');savingMark(role('implementer').querySelector('[data-save]'));
run('settingsHold=false;settingsRelease()');await flush();
const savedMark=role('implementer').querySelector('[data-save]');assert.equal(savedMark.textContent,'','a saved setting writes no label');assert.equal(savedMark.querySelector('[data-icon]'),null,'a saved setting shows no mark');assert.equal(savedMark.getAttribute('aria-label'),'');assert.equal(savedMark.title,'');
for(const entry of entries('implementer'))assert.equal(entry.querySelector('.model-name').querySelector('[data-icon=down]'),null);
assert.equal(sent().length,1);assert.equal(sent()[0].body.role,'implementer');assert.equal(sent()[0].body.entries.length,2);
entries('implementer')[1].querySelector('[data-move="up"]').click();assert.deepEqual(pendingMarks(),['role:implementer']);await save();
entries('implementer')[0].querySelector('[data-move="delete"]').click();await save();
assert.equal(entries('reviewer').length,2);pick(entries('reviewer')[1],'codex:sol');await save();assert.equal(sent().at(-1).body.role,'reviewer');assert.deepEqual(sent().at(-1).body.entries.map(r=>r.model),['retired','sol']);
// Shown selection is now the models table: its picked cell, provider group heads and refresh lock.
const modelsTable=()=>document.querySelector('[data-table="models"]');
assert.ok(modelsTable(),'the roles tab draws the models table');
const modelsCard=()=>$('models-card');
const mRow=key=>modelsCard().querySelector(`tr[data-key="${key}"]`);
const mBox=key=>mRow(key)?.querySelector(`[data-shown="${key}"]`);
assert.ok(modelsCard().parent.children.indexOf(modelsCard())<[...modelsCard().parent.children].findIndex(n=>n.querySelector('[data-table="roles"]')));
assert.equal(mBox('codex:sol').disabled,true);assert.match(modelsCard().textContent,/목록을 받지 못함 · 설정값만/);
assert.deepEqual(modelsTable().querySelectorAll('th').map(n=>n.dataset.col),['shown','model','window','efforts','fast','roles']);
assert.deepEqual(modelsTable().querySelectorAll('tbody').map(n=>n.dataset.provider),['codex','claude','xai','coral']);
let extra=mBox('codex:extra');extra.checked=true;extra.focus();dispatch('change',{target:extra});await save();assert.ok(sent().at(-1).body.shown.includes('codex:extra'));assert.deepEqual(sent().at(-1).body.capabilities['codex:extra'],{context_tokens:100,reasoning_efforts:['high','max'],service_tiers:[{id:'priority',name:'Fast',description:'extra'}]});assert.deepEqual(sent().at(-1).body.capabilities['xai:x'].reasoning_efforts,['low','high']);assert.equal(document.activeElement.dataset.shown,'codex:extra');assert.ok(picks(first()).some(n=>n.dataset.pick==='codex:extra'));
const savedCaps={context_tokens:234567,reasoning_efforts:['high','max'],service_tiers:[]};
assert.deepEqual(sent().at(-1).body.capabilities['claude:retained'],savedCaps,'a failed lookup erased saved capabilities during an unrelated model save');
run("state.settings.models.claude.find(m=>m.id==='retained').capability_lookup_failed=false");
assert.deepEqual(JSON.parse(run('JSON.stringify(settingsPayload("models").capabilities["claude:retained"])')),savedCaps,'provider failure alone must retain saved metadata');
run("state.settings.models.status.claude.ok=true;state.settings.models.claude.find(m=>m.id==='retained').capability_lookup_failed=true");
assert.deepEqual(JSON.parse(run('JSON.stringify(settingsPayload("models").capabilities["claude:retained"])')),savedCaps,'item failure alone must retain saved metadata');
run("state.settings.models.claude.find(m=>m.id==='retained').capability_lookup_failed=false");
assert.deepEqual(JSON.parse(run('JSON.stringify(settingsPayload("models").capabilities["claude:retained"])')),{context_tokens:234567,reasoning_efforts:['high','max'],service_tiers:null},'a successful response without a window keeps the saved window and its strengths, and drops old tier metadata');
run('state.settings.models.status.claude.ok=false;state.settings.models.status.codex.ok=false');
assert.deepEqual(JSON.parse(run('JSON.stringify(settingsPayload("models").capabilities["codex:extra"])')),sent().at(-1).body.capabilities['codex:extra'],'a later failure must retain the most recently saved metadata');
run('state.settings.models.status.codex.ok=true');
run(`modelCatalog.codex.push({id:'new-id',listed:true,context_tokens:100});modelCatalog.xai=[];modelCatalog.status.xai={ok:true};modelsHold=true;`);
const refreshButton=modelsCard().querySelector('[data-action="models-refresh"]');refreshButton.focus();refreshButton.click();await flush();
assert.equal(modelsCard().querySelector('[data-action="models-refresh"]').disabled,true);assert.match(modelsCard().querySelector('[data-action="models-refresh"]').getAttribute('aria-label'),/갱신 중/);
run('modelsHold=false;modelsRelease()');await flush();assert.equal(run('modelsReads'),2);assert.equal(document.activeElement.dataset.action,'models-refresh');assert.match(modelsCard().textContent,/새 모델|이 provider의 모델 없음/);
assert.match(mRow('codex:new-id').textContent,/새 모델/);assert.ok(!picks(first()).some(n=>n.dataset.pick==='codex:new-id'));
run('state.settings.models_shown=[];fillModelChoices()');assert.ok(picks(first()).some(n=>n.dataset.pick==='codex:new-id'));assert.ok(picks(first()).some(n=>n.dataset.pick==='codex:unknown'));
box.innerHTML=V.shownModelsCard({},[],{});assert.match(box.textContent,/목록 받는 중/);
// The models table is one searched list: the field narrows rows, a provider group it empties hides,
// the group head counts the picks, and a list with no match says so. 쓰는 모델만, on by default,
// keeps picked or role-used rows (§5.10, §18.9).
{
 const card=()=>$('models-card'), search=()=>card().querySelector('[data-models-search]');
 const hiddenAbove=node=>{for(let n=node;n;n=n.parentElement)if(n.hidden)return true;return false;};
 const shownKeys=()=>[...card().querySelectorAll('tr[data-key]')].filter(node=>!hiddenAbove(node)).map(node=>node.dataset.key);
 const groupLabels=()=>[...card().querySelectorAll('tbody[data-provider]')].filter(body=>!body.hidden).map(body=>body.querySelector('strong').textContent);
 const groupNote=provider=>card().querySelector(`tbody[data-provider="${provider}"] .menu-note`).textContent;
 const emptyNote=()=>{const node=card().querySelector('[data-models-empty]');return node&&!node.hidden?node:null;};
 const typeIn=async text=>{const field=search();field.focus();field.value=text;dispatch('input',{target:field});await flush();};
 const usedOnly=async on=>{const button=card().querySelector('[data-models-used]');if((button.getAttribute('aria-pressed')==='true')!==on)button.click();await flush();};
 run(`state.settings.models_shown=['codex:sol','claude:a'];state.modelsSearch='';state.modelsUsedOnly=true;fillModelChoices()`);
 assert.equal(search().getAttribute('aria-label'),'모델 찾기','the field names what it finds');
 assert.equal(card().querySelector('[data-models-used]').getAttribute('aria-pressed'),'true','쓰는 모델만 starts on');
 assert.equal(card().querySelector('[data-models-used]').textContent,'쓰는 모델만');
 assert.ok(shownKeys().includes('codex:sol')&&shownKeys().includes('claude:a'),'picked rows stay under 쓰는 모델만');
 assert.ok(!shownKeys().includes('codex:tabled'),'쓰는 모델만 hides an unpicked row');
 assert.equal(mRow('codex:sol').dataset.model,'sol','a row carries its model id');
 assert.match(mRow('codex:sol').querySelector('[data-col=model]').textContent,/사용 중/,'a model a role uses says so');
 assert.equal(mBox('codex:sol').disabled,true,'a role model stays chosen');
 assert.equal(mRow('codex:sol').querySelector('[data-col=roles]').textContent,'구현자 1 · 검토자 1 · 조율자 1 · 보고자 1','the roles cell names its users in role order');
 assert.equal(mRow('codex:sol').querySelector('strong').getAttribute('title'),'sol','a clipped model id keeps its whole name in the title');
 await usedOnly(false);
 assert.deepEqual(groupLabels(),['Codex','Claude','xAI','Coral'],'an empty search hides no group, so a provider still loading shows its note');
 assert.match(groupNote('claude'),/목록을 받지 못함 · 설정값만/,'a failed lookup says so beside the provider name');
 assert.match(card().querySelector('tbody[data-provider="codex"] .count').textContent,/\d+ \/ \d+/,'the group head counts its picks');
 // The head keeps one spanning cell and lays its name, note and count out inside it (§5.2).
 {
  const head=card().querySelector('tbody[data-provider="claude"] tr.provider-group td'), parts=[...head.querySelector('.group-head').children].map(node=>node.tagName.toLowerCase());
  assert.equal(head.getAttribute('colspan'),'6','the group head lost its spanning cell');
  assert.deepEqual(parts,['i','strong','small','span'],'the group head laid its parts out on the cell');
 }
 assert.ok(shownKeys().includes('codex:tabled'),'turning 쓰는 모델만 off shows the whole provider list');
 await typeIn('NEW');
 assert.deepEqual(shownKeys(),['codex:new-id'],'the search ignores letter case and keeps partial matches only');
 assert.deepEqual(groupLabels(),['Codex'],'a provider group the search empties hides with its head');
 await typeIn('nope');
 assert.deepEqual(shownKeys(),[]);
 assert.ok(emptyNote(),'a list with no match says so');
 assert.deepEqual(groupLabels(),[],'every provider group hides when no row matches');
 await typeIn('');
 assert.equal(emptyNote(),null,'clearing the search restores the whole list');
 assert.deepEqual(groupLabels(),['Codex','Claude','xAI','Coral']);
 await usedOnly(true);
}
// A repaint keeps the typed search, what it hid and the caret; the two memory states stay (§5.7).
{
 const card=()=>$('models-card'), search=()=>card().querySelector('[data-models-search]');
 const hiddenAbove=node=>{for(let n=node;n;n=n.parentElement)if(n.hidden)return true;return false;};
 const shownKeys=()=>[...card().querySelectorAll('tr[data-key]')].filter(node=>!hiddenAbove(node)).map(node=>node.dataset.key);
 card().querySelector('[data-models-used]').click();
 assert.equal(card().querySelector('[data-models-used]').getAttribute('aria-pressed'),'false');
 const field=search();field.focus();field.value='ne';dispatch('input',{target:field});
 // A real typist works mid-word; the caret and any selection must survive the repaint that follows.
 field.setSelectionRange(1,2,'backward');
 assert.deepEqual(shownKeys(),['codex:new-id','claude:retained'],'the search leaves one row per matching provider');
 run('fillModelChoices()');
 assert.equal(search().value,'ne','a repaint dropped the typed search');
 assert.deepEqual(shownKeys(),['codex:new-id','claude:retained'],'a repaint showed rows the search hides');
 assert.equal(document.activeElement,search(),'a repaint dropped the caret');
 assert.equal(search().selectionStart,1,'a repaint moved the caret');
 assert.equal(search().selectionEnd,2,'a repaint dropped the selected range');
 assert.equal(search().selectionDirection,'backward','a repaint dropped the selection direction');
 assert.equal(card().querySelector('[data-models-used]').getAttribute('aria-pressed'),'false','a repaint dropped 쓰는 모델만');
 run('state.modelsSearch="";state.modelsUsedOnly=true;state.settings.models_shown=["codex:new-id"];fillModelChoices()');
 assert.equal(search().value,'','the stored search cleared');
 assert.deepEqual(shownKeys(),['codex:sol','codex:retired','codex:new-id'],'the two memory states clear as stored');
}
// A window or strength list is edited in the model's own panel: only the parts this lookup did
// not give become edit buttons (§18.9).
run(`state.settings.models_shown=['codex:sol','codex:extra','claude:a','xai:x','claude:retained','codex:unknown','codex:tabled'];state.modelsSearch='';state.modelsUsedOnly=true;fillModelChoices()`);
const panel=()=>document.querySelector('.model-panel');
const closePanel=()=>{if(panel())document.body.click();};
const openPanel=async(key,part='window')=>{closePanel();const button=mRow(key)?.querySelector(`[data-model-edit="${key}"][data-edit-part="${part}"]`);assert.ok(button,key+' has no '+part+' edit button');button.click();await flush();assert.ok(panel(),'the edit panel did not open for '+key);return panel();};
const windowField=key=>panel()?.querySelector(`[data-window="${key}"]`);
const checkShown=async key=>{const node=mBox(key);node.checked=true;dispatch('change',{target:node});await save();};
const typeWindow=async (key,value)=>{const input=windowField(key);assert.ok(input,'missing window field for '+key);input.value=value;dispatch('input',{target:input});await save();};
// (a) A checked model whose lookup succeeded without a provider window gets the panel's window field.
clearSent();await checkShown('codex:unknown');
await openPanel('codex:unknown');
const unknownWindow=windowField('codex:unknown');assert.ok(unknownWindow);assert.equal(unknownWindow.value,'');assert.equal(unknownWindow.getAttribute('min'),'0');assert.equal(unknownWindow.getAttribute('aria-label'),'unknown 컨텍스트 창 (토큰)');
assert.ok(panel().querySelector('.model-efforts'),'a model with no strength list gets the level boxes');
await typeWindow('codex:unknown','300');
assert.equal(sent().at(-1).body.capabilities['codex:unknown'].context_tokens,300);
closePanel();run('document.activeElement=document.body;fillModelChoices()');
await openPanel('codex:unknown');
assert.equal(windowField('codex:unknown').value,'300','a saved edit is not shown as the stored window');
windowField('codex:unknown').focus();run('fillModelChoices()');
assert.equal(document.activeElement?.dataset?.window,'codex:unknown','a repaint dropped focus from the window field');
run('state.windowEdits.set("codex:unknown",321);paintModelPanel()');
assert.equal(windowField('codex:unknown').value,'321','an unsaved edit left the field');
run('state.windowEdits.delete("codex:unknown")');closePanel();
// Choosing strength boxes in the panel saves exactly the checked levels, like the window.
await openPanel('codex:unknown','efforts');
const levelBox=level=>panel().querySelector(`[data-effort][data-level="${level}"]`);
assert.equal(levelBox('high').checked,false);
for(const level of ['high','low'])levelBox(level).checked=true;dispatch('change',{target:levelBox('low')});await save();
assert.deepEqual(sent().at(-1).body.capabilities['codex:unknown'].reasoning_efforts,['low','high'],'the chosen strengths were not saved in their fixed order');
// A saved strength list outlives later unrelated models saves even though this lookup never gives one.
const otherBox=mBox('codex:extra');otherBox.checked=true;dispatch('change',{target:otherBox});await save();
assert.deepEqual(sent().at(-1).body.capabilities['codex:unknown'].reasoning_efforts,['low','high'],'an unrelated models save erased the saved strengths');
closePanel();await openPanel('codex:unknown','efforts');
assert.deepEqual(['low','medium','high','xhigh','max'].filter(level=>levelBox(level).checked),['low','high'],'the saved strengths left the boxes');
// 지우기 empties the stored strengths and the window this panel edits.
panel().querySelector('[data-action="models-clear"]').click();await save();
assert.deepEqual(sent().at(-1).body.capabilities['codex:unknown'].reasoning_efforts,[],'지우기 kept the stored strengths');
assert.equal(levelBox('low').checked,false,'지우기 left a level checked');
closePanel();
// An autosave repaint replaces the cell that opened the panel; Esc still returns to the same cell (§5.10).
await openPanel('codex:unknown');
windowField('codex:unknown').focus();
await typeWindow('codex:unknown','800');
assert.notEqual(mRow('codex:unknown'),null,'the repaint dropped the row');
dispatch('keydown',{target:windowField('codex:unknown')||panel(),key:'Escape'});await flush();
assert.equal(panel(),null,'Escape kept the panel open');
assert.equal(document.activeElement,mRow('codex:unknown').querySelector('[data-model-edit="codex:unknown"][data-edit-part="window"]'),'closing the panel after a repaint lost its cell');
run('state.windowEdits.delete("codex:unknown")');closePanel();
// (b) A table window is only a placeholder: leaving the field blank saves zero.
await openPanel('codex:tabled');
const tabled=windowField('codex:tabled');assert.ok(tabled);assert.equal(tabled.value,'');assert.equal(tabled.getAttribute('placeholder'),'1000000');
await typeWindow('codex:tabled','');
await checkShown('codex:new-id');
assert.equal(sent().at(-1).body.capabilities['codex:tabled'].context_tokens,0,'a table window became a stored window');
closePanel();
// (c) A window typed for a role model outside the saved list joins it.
await openPanel('codex:retired');
await typeWindow('codex:retired','555');
assert.ok(sent().at(-1).body.shown.includes('codex:retired'));
assert.equal(sent().at(-1).body.capabilities['codex:retired'].context_tokens,555);closePanel();
// (e) A provider window needs no field and is saved as given.
assert.equal(mRow('codex:extra').querySelector('[data-model-edit="codex:extra"][data-edit-part="window"]'),null);
assert.equal(sent().at(-1).body.capabilities['codex:extra'].context_tokens,100);
// (f) A failed lookup leaves both parts to a person but saves what was stored until they type.
run('document.activeElement=document.body;fillModelChoices()');
assert.ok(mRow('claude:retained').querySelector('[data-model-edit="claude:retained"][data-edit-part="window"]'),'a failed lookup leaves the window to a person');
assert.deepEqual(JSON.parse(run('JSON.stringify(settingsPayload("models").capabilities["claude:retained"])')),{context_tokens:234567,reasoning_efforts:['high','max'],service_tiers:[]},'a failed provider keeps its stored window and metadata');
// A window typed before the lookup fails is still the value sent, and stays stored afterwards.
run('settingsHold=true');await openPanel('codex:unknown');windowField('codex:unknown').value='640';dispatch('input',{target:windowField('codex:unknown')});await advance();
run('closeModelPanel();state.settings.models.status.codex.ok=false;settingsHold=false;settingsRelease()');await flush();
assert.equal(sent().at(-1).body.capabilities['codex:unknown'].context_tokens,640,'a lookup failure lost the typed window');
assert.equal(JSON.parse(run('JSON.stringify(settingsPayload("models").capabilities["codex:unknown"].context_tokens)')),640,'the saved edit left the stored window empty');
assert.deepEqual(JSON.parse(run('JSON.stringify(settingsPayload("models").capabilities["codex:tabled"])')),{context_tokens:0,reasoning_efforts:null,service_tiers:null},'a failed provider keeps its stored window without reviving metadata');
run('state.settings.models.status.codex.ok=true;fillModelChoices()');
// (g) A stored role entry carries only the target and its display settings.
clearSent();first().querySelector('.fast-toggle').click();await save();
assert.deepEqual(Object.keys(sent().at(-1).body.entries[0]).sort(),['effort','model','provider','service_tier']);
// (h) An explicit 0 or blank clears the stored window instead of restoring it.
clearSent();await openPanel('codex:retired');
await typeWindow('codex:retired','');
assert.equal(sent().at(-1).body.capabilities['codex:retired'].context_tokens,0,'a blank window kept the stored value');
assert.equal(windowField('codex:retired').value,'','the cleared window was drawn again');
assert.equal(JSON.parse(run('JSON.stringify(settingsPayload("models").capabilities["codex:retired"].context_tokens)')),0,'a cleared window came back from the stored value');
await typeWindow('codex:retired','777');assert.equal(sent().at(-1).body.capabilities['codex:retired'].context_tokens,777);
await typeWindow('codex:retired','0');
assert.equal(sent().at(-1).body.capabilities['codex:retired'].context_tokens,0,'a typed zero kept the stored value');
assert.equal(windowField('codex:retired').value,'','a typed zero was drawn as a stored window');closePanel();
// (i) A save already in flight keeps a newer selection and a newer window draft.
run(`for(const id of ['later','typed'])if(!state.settings.models.codex.some(m=>m.id===id))state.settings.models.codex.push({id,provider_tokens:0,context_tokens:0,listed:true});fillModelChoices();`);
clearSent();run('settingsHold=true');
const laterBox=mBox('codex:later');laterBox.checked=true;dispatch('change',{target:laterBox});await advance();
assert.equal(sent().length,1);assert.ok(!sent()[0].body.shown.includes('codex:typed'));
const typedDraft=mBox('codex:typed');typedDraft.checked=true;dispatch('change',{target:typedDraft});
await openPanel('codex:typed');
const typedField=windowField('codex:typed');assert.ok(typedField,'a newly checked model has no window field');
typedField.value='555';dispatch('input',{target:typedField});
run('settingsHold=false;settingsRelease()');await flush();
assert.ok(run('state.settings.models_shown').includes('codex:typed'),'an older reply dropped the newer selection');
assert.equal(mBox('codex:typed').checked,true,'an older reply drew the newer selection off');
assert.equal(windowField('codex:typed').value,'555','an older reply erased the newer window draft');
await advance();assert.equal(sent().length,2);
assert.ok(sent()[1].body.shown.includes('codex:typed'),'the newer draft lost its model');
assert.ok(sent()[1].body.shown.includes('codex:later'));
assert.equal(sent()[1].body.capabilities['codex:typed'].context_tokens,555,'the newer window draft was lost');
// (j) Typing a window confirms it without waiting for a later change event.
clearSent();run('settingsHold=true');
const laterOff=mBox('codex:later');laterOff.checked=false;dispatch('change',{target:laterOff});await advance();
assert.equal(sent().length,1);
const typedInput=windowField('codex:typed');assert.ok(typedInput,'a checked model has no window field');
typedInput.focus();typedInput.value='888';dispatch('input',{target:typedInput});
assert.equal(run('state.windowEdits.get("codex:typed")'),888,'typed text was not recorded as an edit');
run('settingsHold=false;settingsRelease()');await flush();
assert.equal(windowField('codex:typed').value,'888','a repaint erased the typed window');
assert.equal(document.activeElement?.dataset?.window,'codex:typed','a repaint dropped focus from the typed window');
await advance();assert.equal(sent().at(-1).body.capabilities['codex:typed'].context_tokens,888,'a typed window moved on to the next field unsaved');
assert.equal(run('state.windowEdits.size'),0,'the saved edit stayed pending');
closePanel();run('document.activeElement=document.body;fillModelChoices()');
await openPanel('codex:typed');
assert.equal(windowField('codex:typed').value,'888','the saved typed window was not the stored one');
// An unfinished number ("-", "1e") is not a blank: the stored window stays, not zero.
const halfInput=windowField('codex:typed');halfInput.focus();halfInput.value='';halfInput.badInput=true;dispatch('input',{target:halfInput});
assert.equal(run('state.windowEdits.size'),0,'an unfinished number became an edit');
assert.equal(JSON.parse(run('JSON.stringify(settingsPayload("models").capabilities["codex:typed"].context_tokens)')),888,'an unfinished number cleared the stored window');
// A negative keystroke is not an edit either.
const badInput=windowField('codex:typed');badInput.focus();badInput.value='-5';badInput.badInput=true;dispatch('input',{target:badInput});
assert.equal(run('state.windowEdits.size'),0,'a negative keystroke became an edit');
assert.equal(JSON.parse(run('JSON.stringify(settingsPayload("models").capabilities["codex:typed"].context_tokens)')),888,'a negative keystroke changed the stored window');
// Clearing it on purpose still clears the stored window.
halfInput.badInput=false;halfInput.value='';dispatch('input',{target:halfInput});await advance();
assert.equal(sent().at(-1).body.capabilities['codex:typed'].context_tokens,0,'a deliberate blank no longer cleared the stored window');
closePanel();
// 측정 fills the panel's missing parts like a person's own typing and then saves like one (§18.9).
{
 // Keep the fixture's saved selection and abilities: this block saves a selection of its own.
 const kept=run('JSON.stringify({shown:state.settings.models_shown,saved:state.settings.savedModels})');
 run(`measure.hold(true);measure.reply({context_tokens:4096,reasoning_efforts:['low','high']});state.modelsSearch='';state.modelsUsedOnly=false;fillModelChoices()`);
 await openPanel('codex:unknown');
 clearSent();
 const measureButton=part=>panel().querySelector(`[data-action="models-measure"][data-part="${part}"]`);
 assert.equal(measureButton('window').textContent,'창 측정');
 assert.equal(measureButton('efforts').textContent,'강도 측정');
 measureButton('window').click();
 await flush();
 const request=sent().find(entry=>entry.path==='/settings/models/measure');
 assert.ok(request,'창 측정 did not call the measure endpoint');
 assert.deepEqual(request.body,{provider:'codex',model:'unknown',window:true,efforts:false},'창 측정 asked for more than the window');
 assert.equal(measureButton('window').textContent,'측정 중…');
 assert.equal(measureButton('efforts').textContent,'강도 측정');
 assert.equal(windowField('codex:unknown').hasAttribute('disabled'),true,'the panel stayed editable while measuring');
 assert.equal(panel().querySelector('[data-effort][data-level="low"]').hasAttribute('disabled'),true);
 run('measureHold=false;measureRelease()');await flush();
 assert.equal(windowField('codex:unknown').value,'4096','the measured window did not fill the field');
 assert.equal(windowField('codex:unknown').hasAttribute('disabled'),false,'the panel stayed disabled after measuring');
 assert.equal(panel().querySelector('[data-effort][data-level="low"]').checked,false,'창 측정 filled the strengths');
 assert.equal(measureButton('window').textContent,'창 측정');
 measureButton('efforts').focus();run('paintModelPanel()');
 assert.equal(document.activeElement?.dataset?.part,'efforts','a repaint moved focus to the other 측정');
 clearSent();run('measure.hold(false)');
 measureButton('efforts').click();await flush();
 assert.deepEqual(sent().find(entry=>entry.path==='/settings/models/measure').body,{provider:'codex',model:'unknown',window:false,efforts:true},'강도 측정 measured the window again');
 assert.equal(panel().querySelector('[data-effort][data-level="low"]').checked,true);
 assert.equal(panel().querySelector('[data-effort][data-level="medium"]').checked,false,'a level outside the measured list was checked');
 await advance();
 const saved=sent().filter(entry=>entry.path==='/settings/models').at(-1);
 assert.equal(saved.body.capabilities['codex:unknown'].context_tokens,4096,'the measured window was not saved like a typed one');
 assert.deepEqual(saved.body.capabilities['codex:unknown'].reasoning_efforts,['low','high'],'the measured strengths were not saved like a typed one');
 assert.equal(run('state.windowEdits.size+state.effortEdits.size'),0,'a saved measurement stayed pending');
 // A failed part is shown in the panel and the input becomes editable again. The server answers a failed
 // part with a zero window beside its own error, so the stored window stays.
 run(`measure.reply({context_tokens:0,window_error:'창 실패'})`);
 measureButton('window').click();await flush();
 assert.deepEqual([...panel().querySelectorAll('.model-error')].map(node=>node.textContent),['측정 실패 (창 실패)'],'measured errors did not show in the panel');
 assert.equal(windowField('codex:unknown').hasAttribute('disabled'),false,'a failed measurement left the panel disabled');
 assert.equal(run('state.windowEdits.has("codex:unknown")'),false,'a failed window measurement became an edit');
 assert.equal(JSON.parse(run('JSON.stringify(settingsPayload("models").capabilities["codex:unknown"].context_tokens)')),4096,'a failed window measurement erased the stored window');
 run(`measure.reply({efforts_error:'강도 실패'})`);
 measureButton('efforts').click();await flush();
 assert.deepEqual([...panel().querySelectorAll('.model-error')].map(node=>node.textContent),['측정 실패 (강도 실패)'],'measured errors did not show in the panel');
 assert.deepEqual(JSON.parse(run('JSON.stringify(settingsPayload("models").capabilities["codex:unknown"].reasoning_efforts)')),['low','high'],'a failed strength measurement erased the stored strengths');
 // Closing the panel cancels a measurement that is still running.
 run('measure.hold(true)');
 measureButton('window').click();await flush();
 const running=run('state.editPanel.request');
 closePanel();await flush();
 assert.equal(panel(),null,'the panel stayed open');
 assert.equal(run('state.editPanel'),null,'closing the panel kept a running measurement');
 assert.equal(running.signal.aborted,true,'closing the panel did not cancel the measurement');
 run('measureHold=false;measureRelease()');await flush();
 run(`Object.assign(state.settings,${kept});fillModelChoices()`);
}
// §0 roles: a role row shows the same stored window and strengths the models table writes, so a
// measurement or typed value reaches the role row without leaving the tab (§18.9).
{
 const kept=run('JSON.stringify({shown:state.settings.models_shown,saved:state.settings.savedModels})');
 run(`settingsServer.roles.implementer=[target('codex','tabled')];state.roleArrays.clear();state.roleEdited.clear();
  state.settings.models_shown=['codex:tabled'];state.windowEdits.clear();state.effortEdits.clear();`);
 await run('refresh(true)');clearSent();
 assert.equal(first().querySelector('[name="effort"]'),null,'a model with no stored strengths kept a slider');
 assert.match(first().querySelector('.effort-text').textContent,/high · 지원 미확인/,'the role row did not say the strengths are unknown');
 assert.equal(first().querySelector('[data-col=window]').textContent,V.roleWindowText({window:0}),'the role row drew a window nobody stored');
 run(`measure.hold(true);measure.reply({context_tokens:2048,reasoning_efforts:['low','high']})`);
 await openPanel('codex:tabled');
 panel().querySelector('[data-action="models-measure"][data-part="window"]').click();await flush();
 run('measureHold=false;measureRelease()');await flush();
 panel().querySelector('[data-action="models-measure"][data-part="efforts"]').click();await flush();
 run('measureHold=false;measureRelease()');await flush();
 await advance();
 const measured=sent().filter(entry=>entry.path==='/settings/models').at(-1);
 assert.equal(measured.body.capabilities['codex:tabled'].context_tokens,2048,'the measured window was not saved');
 assert.deepEqual(measured.body.capabilities['codex:tabled'].reasoning_efforts,['low','high'],'the measured strengths were not saved');
 closePanel();
 const measuredRange=first().querySelector('[name="effort"]');
 assert.ok(measuredRange,'the role row kept its text after the measured strengths were stored');
 assert.equal(measuredRange.max,1,'the role row did not follow the measured strength list');
 assert.equal(first().querySelector('[data-col=window]').textContent,V.roleWindowText({window:2048}),'the role row did not follow the measured window');
 assert.equal(sent().filter(entry=>entry.path==='/settings/roles').length,0,'drawing the accepted abilities saved a role');
 // 지우기 empties the stored strengths and window, so the row goes back to text and a dash.
 await openPanel('codex:tabled');
 panel().querySelector('[data-action="models-clear"]').click();await advance();
 closePanel();
 assert.equal(first().querySelector('[name="effort"]'),null,'a cleared strength list kept its slider');
 assert.match(first().querySelector('.effort-text').textContent,/강도 미지원/,'the role row kept strengths 지우기 removed');
 assert.equal(first().querySelector('[data-col=window]').textContent,V.roleWindowText({window:0}),'the role row kept a window 지우기 removed');
 // Put the file and this page's stored abilities back for the checks that follow.
 run(`settingsServer.roles.implementer=[target('codex','sol')];Object.assign(state.settings,${kept});fillModelChoices()`);
 await run('refresh(true)');clearSent();
}
// Slider input is display-only, change queues a keepalive request; 400 stays at the matching entry.
clearSent();const range=()=>first().querySelector('[name="effort"]');range().value=0;range().oninput();await advance();assert.deepEqual(sent(),[]);assert.equal(range().getAttribute('aria-valuetext'),'low');
run('settingsStatus=400');range().onchange();await save();assert.equal(sent().at(-1).keepalive,true);assert.match(first().querySelector('.model-error').textContent,/roles.implementer\[0\]/);assert.equal(role('implementer').querySelector('[data-save]').innerHTML,'');assert.equal(role('implementer').querySelector('[data-save]').getAttribute('aria-label'),'');assert.equal(first().classList.contains('save-failed'),true);
run('settingsStatus=200');
// One POST in flight; a newer draft follows with the accepted list as its before.
clearSent();run('settingsHold=true');first().querySelector('.fast-toggle').click();await advance();assert.equal(sent().length,1);
first().querySelector('.fast-toggle').click();range().onchange();await advance();assert.equal(sent().length,1);
run('settingsHold=false;settingsRelease()');await flush();assert.equal(sent().length,2);assert.deepEqual(sent()[1].body.before,sent()[0].body.entries);assert.equal(run('state.saveDrafts.size'),0);assert.doesNotMatch($('toasts').textContent,/다른 곳에서 바뀌어/);
// Conflict discards queued changes and paints the server's file-shaped configuration.
clearSent();run('settingsReads.length=0;settingsHold=true;settingsStatus=409');first().querySelector('.fast-toggle').click();await advance();first().querySelector('.fast-toggle').click();
run('settingsHold=false;settingsRelease()');await flush();assert.equal(sent().length,1);assert.equal(first().dataset.model,'codex:sol');assert.equal(run('state.saveQueue.size'),0);assert.equal(run('state.saveDrafts.size'),0);assert.match($('toasts').textContent,/설정 파일이 다른 곳에서 바뀌어/);assert.deepEqual(Array.from(run('settingsReads')),['/api/settings?profiles=1']);run('settingsStatus=200');
// A conflict re-read must keep the file's stored capabilities out of the rows that carry provider lookups (§18.9).
// A window or strength list opens its edit panel only when the provider did not give it.
const windowEdit=key=>mRow(key)?.querySelector(`[data-model-edit="${key}"][data-edit-part="window"]`)||null;
run("state.settings.models=state.models=modelCatalog;settingsServer.models.codex.find(m=>m.id==='sol').context_tokens=50;document.activeElement=document.body;fillModelChoices()");
assert.ok(!windowEdit('codex:sol'),'the file window offered an edit cell while the provider gave one');
clearSent();run('settingsReads.length=0;settingsStatus=409');
const conflictBox=mBox('codex:new-id');conflictBox.checked=true;dispatch('change',{target:conflictBox});await save();
assert.equal(sent().at(-1).path,'/settings/models');assert.ok(Array.from(run('settingsReads')).includes('/api/settings?profiles=1'),'the conflict did not re-read the file');run('settingsStatus=200');
assert.ok(!windowEdit('codex:sol'),'a conflict re-read turned the file window into a provider lookup');
assert.equal(JSON.parse(run('JSON.stringify(settingsPayload("models").capabilities["codex:sol"].context_tokens)')),100,'a conflict re-read let the file window override the provider one');
console.log('PASS model conflict re-read: stored window 50 in the file, provider window 100 still hides the manual field and wins the next payload');
run("settingsServer.models.codex.find(m=>m.id==='sol').context_tokens=100");
// XSS payloads originate in the model API, including attribute and error-tooltip paths.
run(`modelCatalog.codex.push({id:${JSON.stringify(hostile)},listed:true,context_tokens:100});modelCatalog.status.claude.error=${JSON.stringify(hostile)};state.settings.models_shown=[];`);
$('models-card').querySelector('[data-action="models-refresh"]').click();await flush();
const evil=picks(first()).find(n=>n.dataset.pick==='codex:'+hostile);assert.ok(evil);safe(evil,hostile);safe($('models-card'),hostile);assert.ok($('models-card').querySelectorAll('small').some(n=>n.getAttribute('title')===hostile));
assert.ok($('models-card').querySelectorAll('[data-shown]').some(n=>n.dataset.shown==='codex:'+hostile));
evil.click();safe(first().querySelector('.model-name'),hostile);await save();assert.equal(sent().at(-1).body.entries[0].model,hostile);
box.innerHTML=V.settings(run('state.settings'),'roles');safe(box,hostile);assert.equal(box.querySelector('tbody[data-role="implementer"] tr[data-role-row]').dataset.model,'codex:'+hostile);
// Role pointer drag shares the real engine with accounts, including queued autosave.
pick(first(),'codex:sol');await save();role('implementer').querySelector('[data-action="role-add"]').click();pick(entries('implementer').at(-1),'codex:extra');await save();
clearSent();const dragCard=role('maestro');let dragEntry=entries('maestro')[0], line=dragEntry;
assert.equal(line.getAttribute('aria-roledescription'),'드래그로 순서 변경 · Alt+위/아래');
for(const target of [dragEntry.querySelector('[name="effort"]'),dragEntry.querySelector('[data-pick]')]){point('pointerdown',target,20,110);assert.equal(run('dragPointer'),null);}
point('pointerdown',line,20,110);point('pointermove',line,23,113);assert.equal(run('state.dragging'),null);point('pointerup',line,23,113);assert.deepEqual(sent(),[]);
// Start an ordinary debounce before dragging and let it expire mid-drag.
pick(entries('reviewer')[0],'codex:sol');await save();clearSent();
const reviewerEffort=entries('reviewer')[0].querySelector('[name="effort"]');reviewerEffort.dataset.current='low';reviewerEffort.onchange();dragEntry=entries('maestro')[0];line=dragEntry;point('pointerdown',line,20,110);point('pointermove',line,20,185);
assert.ok(run('state.dragging'));assert.equal(dragEntry.classList.contains('drag-placeholder'),true);
const ghost=document.querySelector('.drag-ghost'),position=ghost.style.transform;point('pointermove',line,30,190);assert.notEqual(ghost.style.transform,position);
await advance();assert.deepEqual(sent(),[]);point('pointerup',line,30,190);assert.equal(document.querySelector('.drag-ghost'),null);assert.equal(dragCard.dataset.edited,'true');
// The drop writes the role's array, so the rows are drawn again in the new order.
assert.deepEqual(Array.from(entries('maestro'),r=>r.dataset.model),['codex:extra','codex:sol']);
entries('maestro')[0].querySelector('.model-name').click();assert.equal(entries('maestro')[0].querySelector('.model-menu').hidden,true,'the click that ends a drag does not open the menu');await save();assert.equal(sent().length,2);assert.equal(sent()[0].body.role,'reviewer');assert.equal(sent()[1].body.role,'maestro');assert.deepEqual(sent()[1].body.entries.map(r=>r.model),['extra','sol']);
// Accepted explicit Maestro survives a cached tab round trip and later parent edits.
await move('/settings/accounts');await move('/settings/roles');first().querySelector('.fast-toggle').click();await save();
assert.equal(sent().at(-1).body.role,'implementer');assert.deepEqual(Array.from(entries('maestro'),r=>r.dataset.model),['codex:extra','codex:sol']);
assert.deepEqual(Array.from(entries('briefer'),r=>r.dataset.model),['codex:extra','codex:sol']);
// Explicit off replaces even a multi-entry optional list and serializes [] for file-key deletion.
for(const name of ['curator','retro']){
 pick(entries(name)[0],'codex:sol');await save();role(name).querySelector('[data-action="role-add"]').click();pick(entries(name).at(-1),'codex:extra');await save();
 pick(entries(name)[0],'');await save();assert.equal(role(name).dataset.off,'true');assert.deepEqual(sent().at(-1).body.entries,[]);assert.equal(entries(name).length,1);
}
// Unrelated controls without a change event must survive an in-flight role save.
for(const mode of ['tier','menu','slider']){
 run(`settingsServer.roles_inherited={maestro:'implementer',briefer:'maestro'};for(const name of Object.keys(settingsObjects))delete settingsObjects[name];
  for(const name of ['implementer','reviewer','maestro','briefer'])settingsServer.roles[name]=[target('codex','sol')];settingsServer.roles.curator=[];settingsServer.roles.retro=[];`);
 await run('refresh(true)');clearSent();run('settingsHold=true');
 const parentRange=first().querySelector('[name="effort"]');parentRange.value=0;parentRange.oninput();parentRange.onchange();await advance();
 const untouched=entries('reviewer')[0],tier=untouched.querySelector('.fast-toggle'),slider=untouched.querySelector('[name="effort"]'),modelMenu=untouched.querySelector('.model-menu');
 if(mode==='tier')tier.focus();
 if(mode==='menu')untouched.querySelector('.model-name').click();
 if(mode==='slider'){slider.focus();slider.value=0;slider.oninput();}
 const focused=document.activeElement;assert.equal(run('state.saveDrafts.has("role:reviewer")'),false);
 run('settingsHold=false;settingsRelease()');await flush();
 assert.ok(entries('reviewer')[0]===untouched,'unrelated role row replaced during '+mode);
 // The repaint may redraw the control inside the kept row; focus stays on that row's same control.
 const same=()=>document.activeElement===focused||(untouched.contains(document.activeElement)&&document.activeElement.className===focused.className&&document.activeElement.tagName===focused.tagName);
 assert.ok(mode==='menu'?untouched.contains(document.activeElement)&&document.activeElement.dataset.pick===focused.dataset.pick:same(),'focus lost during '+mode);
 if(mode==='tier'){assert.equal(tier.getAttribute('aria-pressed'),'false');untouched.querySelector('.fast-toggle').click();}
 if(mode==='menu'){assert.equal(modelMenu.hidden,false);pick(untouched,'claude:a');}
 if(mode==='slider'){assert.equal(slider.dataset.current,'low');untouched.querySelector('[name="effort"]').onchange();}
 await save();assert.equal(sent().length,2);assert.equal(sent()[1].body.role,'reviewer');assert.deepEqual(Array.from(run('settingsReplies')),[200,200]);
 if(mode==='tier')assert.equal(sent()[1].body.entries[0].service_tier,'priority');
 if(mode==='slider')assert.equal(sent()[1].body.entries[0].effort,'low');
}
// A parent accepted in this queue updates an inherited child's queued comparison baseline.
for(const [parent,child,partial] of [['implementer','maestro',false],['implementer','briefer',false],['maestro','briefer',false],['implementer','maestro',true],['maestro','curator',true],['maestro','retro',true]])for(const inFlight of [false,true]){
 run(`settingsServer.roles_inherited={maestro:'implementer',briefer:'maestro'};for(const name of Object.keys(settingsObjects))delete settingsObjects[name];
  for(const name of ['implementer','reviewer','maestro','briefer','curator','retro'])settingsServer.roles[name]=[target('codex','sol')];settingsReads.length=0;`);
 if(partial)run(`delete settingsServer.roles_inherited.${child};settingsObjects.${child}={};`);
 await run('refresh(true)');clearSent();run('settingsReads.length=0;settingsHold='+inFlight);
 const parentRange=entries(parent)[0].querySelector('[name="effort"]');parentRange.value=0;parentRange.oninput();parentRange.onchange();
 if(inFlight)await advance();
 const childRange=entries(child)[0].querySelector('[name="effort"]');childRange.value=4;childRange.oninput();childRange.onchange();
 if(inFlight){await advance();run('settingsHold=false;settingsRelease()');await flush();}
 await save();assert.equal(sent().length,2,parent+' -> '+child);assert.deepEqual(Array.from(run('settingsReplies')),[200,200]);assert.equal(sent()[1].body.role,child);assert.deepEqual(sent()[1].body.before,sent()[0].body.entries);
 assert.equal(run(`settingsServer.roles.${child}[0].effort`),'max');assert.equal(entries(child)[0].querySelector('[name="effort"]').dataset.current,'max');assert.equal(run('state.saveDrafts.size'),0);assert.equal(run('settingsReads.length'),0);
}
console.log('PASS role save overlap: untouched field focus/text, open model menu and active slider survive; full/partial inherited child drafts follow accepted parent baselines before dispatch and in flight');
// Server-resolved partial object inheritance updates every baseline, without replacing a pending role's controls.
run(`settingsServer.roles_inherited={briefer:'maestro'};settingsObjects.maestro={};settingsObjects.curator={effort:'high'};settingsObjects.retro={};
 settingsServer.roles.implementer=[target('codex','sol')];for(const name of ['maestro','briefer','curator','retro'])settingsServer.roles[name]=[target('codex','sol')];`);
await run('refresh(true)');clearSent();run('settingsHold=true');
const parentEffort=first().querySelector('[name="effort"]');parentEffort.dataset.current='low';parentEffort.onchange();await advance();
const draftSlider=entries('reviewer')[0].querySelector('[name="effort"]');draftSlider.dataset.current='max';draftSlider.onchange();
run('settingsHold=false;settingsRelease()');await flush();assert.equal(sent().length,1);assert.equal(entries('reviewer')[0].querySelector('[name="effort"]').dataset.current,'max');
for(const name of ['maestro','briefer','retro'])assert.equal(run(`state.settings.roles.${name}[0].effort`),'low');
assert.equal(run('state.settings.roles.curator[0].effort'),'high','its own partial object keeps its own field');
await advance();assert.equal(sent().length,2);assert.equal(sent()[1].body.role,'reviewer');assert.equal(run('state.saveDrafts.size'),0);
const curatorBefore=run('JSON.stringify(settingsServer.roles.curator)');
const curatorSlider=entries('curator')[0].querySelector('[name="effort"]');curatorSlider.dataset.current='medium';curatorSlider.onchange();await save();
assert.deepEqual(JSON.parse(curatorBefore)[0].provider,'codex');assert.equal(sent().at(-1).body.before[0].effort,'high');assert.equal(run('state.saveDrafts.size'),0);
// §0 확인 3 roles: the array is the authority, a sorted table refuses every reorder path, and a
// server index names the array that was sent (§18.9).
run(`settingsServer.roles_inherited={maestro:'implementer',briefer:'maestro'};for(const name of Object.keys(settingsObjects))delete settingsObjects[name];
 for(const name of ['reviewer','maestro','briefer','curator','retro'])settingsServer.roles[name]=[target('codex','sol')];
 settingsServer.roles.implementer=[target('codex','sol'),target('codex','extra'),target('codex','retired')];settingsRoleError='';`);
await run('refresh(true)');clearSent();
const rolesTable=()=>document.querySelector('[data-table="roles"]'),models=name=>Array.from(entries(name),r=>r.dataset.model);
const sortedRow=index=>entries('implementer').find(r=>r.dataset.roleRow===String(index));
assert.deepEqual(models('implementer'),['codex:sol','codex:extra','codex:retired']);
// (a) A sorted table shows another order, so no path moves a row.
rolesTable().querySelector('[data-sort="provider"]').click();
assert.equal(rolesTable().querySelector('th[data-col="provider"]').getAttribute('aria-sort'),'ascending');
assert.match(entries('implementer')[0].getAttribute('aria-roledescription'),/기본 순서에서만/,'a sorted row still offered dragging');
for(const key of ['ArrowUp','ArrowDown'])dispatch('keydown',{target:entries('implementer')[0],altKey:true,key});
await flush();assert.deepEqual(sent(),[],'a sorted table accepted Alt+arrow');
const sortedDrag=entries('implementer')[0];point('pointerdown',sortedDrag,20,110);assert.equal(run('dragPointer'),null,'a sorted table started a drag');
entries('implementer')[0].querySelector('.model-name').click();
const sortedMenu=entries('implementer')[0].querySelector('.model-menu');
assert.deepEqual(sortedMenu.querySelectorAll('[data-move="up"],[data-move="down"]').map(n=>n.disabled),[true,true],'a sorted menu offered a move');
sortedMenu.querySelector('[data-move="down"]').click();await flush();assert.deepEqual(sent(),[],'a sorted menu moved a row');
// Even when the sort happened while the menu was open, the action itself refuses the move.
run(`for(const n of document.querySelectorAll('[data-move="up"],[data-move="down"]'))n.disabled=false`);
sortedMenu.querySelector('[data-move="down"]').click();await flush();assert.deepEqual(sent(),[],'a sorted move reached the array');
entries('implementer')[0].querySelector('.model-name').click();await flush();assert.deepEqual(sent(),[]);
// (c) The server's index names an entry of the sent array; the mark stays on that row under a sort.
run(`settingsStatus=400;settingsRoleError='roles.implementer[1]: 창을 모른다. 사용 모델에서 창을 적어라'`);
sortedRow(0).querySelector('.fast-toggle').click();await save();
const named=()=>entries('implementer').find(r=>r.dataset.roleRow==='1');
assert.match(named().querySelector('.model-error').textContent,/roles\.implementer\[1\]/, 'the named row showed no error');
assert.equal(named().dataset.model,'codex:extra','the error named the wrong entry');
for(const other of entries('implementer'))if(other!==named())assert.equal(other.querySelector('.model-error').textContent,'','unrelated rows showed the error');
rolesTable().querySelector('[data-sort="order"]').click();
assert.deepEqual(models('implementer'),['codex:sol','codex:extra','codex:retired']);
assert.match(named().querySelector('.model-error').textContent,/roles\.implementer\[1\]/,'the mark left its row when the order changed');
run('settingsStatus=200;state.saveDrafts.clear();state.saveQueue.clear();state.saveMarks.clear()');clearSent();
// (b) Changing a strength and deleting two rows under a sort keeps the array order in the body.
rolesTable().querySelector('[data-sort="model"]').click();
assert.deepEqual(models('implementer'),['codex:extra','codex:retired','codex:sol'],'the model sort did not show another order');
const extraRow=sortedRow(1),extraSlider=extraRow.querySelector('[name="effort"]');
assert.equal(extraRow.dataset.model,'codex:extra');
extraSlider.value='1';extraSlider.oninput();extraSlider.onchange();await save();
assert.deepEqual(sent().at(-1).body.entries.map(r=>r.model),['sol','extra','retired'],'a sorted row saved its screen position');
assert.equal(sent().at(-1).body.entries[1].effort,'max','the strength edit missed its array entry');
assert.deepEqual(models('implementer'),['codex:extra','codex:retired','codex:sol'],'the strength edit dropped the shown order');
clearSent();
for(const model of ['codex:sol','codex:extra']){
 const target=Array.from(entries('implementer')).find(r=>r.dataset.model===model);
 target.querySelector('[data-move="delete"]').click();
}
await save();
assert.deepEqual(sent().at(-1).body.entries.map(r=>r.model),['retired'],'deletes under a sort lost the array order');
// (d) A late 400 for an array that has since changed stays on the role's save mark only.
run(`state.saveMarks.clear();state.saveDrafts.clear();state.saveQueue.clear();
 settingsServer.roles.implementer=[target('codex','sol'),target('codex','extra'),target('codex','retired')];
 settingsRoleError='roles.implementer[1]: 창을 모른다. 사용 모델에서 창을 적어라';settingsStatus=400;`);
await run('refresh(true)');clearSent();run('settingsHold=true');
entries('implementer')[0].querySelector('.fast-toggle').click();await advance();
assert.equal(sent().length,1,'the first role save was not sent');
assert.deepEqual(sent()[0].body.entries.map(r=>r.model),['sol','extra','retired']);
entries('implementer')[0].querySelector('[data-move="delete"]').click();await advance();
run('state.saveQueue.clear();state.saveDrafts.delete("role:implementer");clearTimeout(state.saveTimer);state.saveTimer=null;settingsHold=false;settingsRelease()');await flush();
assert.deepEqual(Array.from(run('settingsReplies')),[400]);
for(const row of entries('implementer'))assert.equal(row.querySelector('.model-error').textContent,'','the late error landed on a changed array row');
assert.match(role('implementer').querySelector('[data-save]').textContent,/roles\.implementer\[1\]/,'the role save mark did not carry the late error');
run('settingsStatus=200;state.saveMarks.clear();state.saveDrafts.clear()');
// (e) A stored value outside a one-item support list can still take that value.
run(`settingsServer.roles.implementer=[target('codex','sol')];
 settingsServer.models.claude.find(m=>m.id==='a').reasoning_efforts=['low'];
 settingsServer.roles.implementer[0]={provider:'claude',model:'a',effort:'high',service_tier:'default'};
 state.roleArrays.clear();state.roleEdited.clear();`);
await run('refresh(true)');clearSent();
assert.match(first().querySelector('output').textContent,/high · 지원 목록에 없음/);
const oneLevel=first().querySelector('[name="effort"]');assert.equal(oneLevel.max,0);assert.equal(oneLevel.disabled,false);
oneLevel.value='0';oneLevel.oninput();oneLevel.onchange();await save();
assert.equal(sent().at(-1).body.entries[0].effort,'low','a one-item list could not replace the stored value');
// (f) A role's rows never move into another role, and moving one role leaves the rest alone.
run(`settingsServer.roles_inherited={};settingsServer.roles.implementer=[target('codex','sol'),target('codex','extra')];settingsServer.roles.maestro=[target('codex','sol')];
 state.roleArrays.clear();state.roleEdited.clear();`);
await run('refresh(true)');clearSent();
const crossRow=entries('maestro')[0];point('pointerdown',crossRow,20,110);point('pointermove',crossRow,20,185);point('pointerup',crossRow,20,185);await flush();
assert.deepEqual(sent(),[],'a role row moved into another role');
assert.deepEqual(models('maestro'),['codex:sol']);assert.deepEqual(models('implementer'),['codex:sol','codex:extra']);
dispatch('keydown',{target:entries('implementer')[0],altKey:true,key:'ArrowDown'});await save();
assert.deepEqual(sent().at(-1).body.entries.map(r=>r.model),['extra','sol'],'Alt+arrow did not swap the role array');
assert.deepEqual(models('implementer'),['codex:extra','codex:sol']);
// (g) A role that gains its own array no longer claims it follows a parent.
run(`settingsServer.roles_inherited={maestro:'implementer'};for(const name of ['implementer','maestro'])settingsServer.roles[name]=[target('codex','sol')];
 state.roleArrays.clear();state.roleEdited.clear();`);
await run('refresh(true)');clearSent();
const inheritance=()=>role('maestro').querySelector('.role-inherited').textContent;
assert.equal(inheritance(),'구현자 설정을 따름');
const maestroSlider=entries('maestro')[0].querySelector('[name="effort"]');maestroSlider.dataset.current='low';maestroSlider.onchange();
assert.equal(inheritance(),'','an edited role still claimed to follow a parent');
await save();
assert.equal(run('settingsServer.roles_inherited.maestro'),undefined,'the server kept the inherited mark');
assert.equal(inheritance(),'','a saved role kept the parent note until the tab was reopened');
assert.deepEqual(models('maestro'),['codex:sol']);
console.log('PASS role inheritance note: a role with its own saved array stops claiming a parent, before and after the save reply');
console.log('PASS role table: sorted reorder refused on keyboard/drag/menu, sorted edit and deletes keep the substitute order, a server index names its sent array under a sort, a late error stays on the save mark, one-item list replaces a stored value, rows stay in their role');
// Aliases use the usage panel's quotaDetails path; malicious text is not markup.
box.innerHTML=V.quotaDetails({key:hostile,provider:'codex',rank:1,name:'Alias '+hostile,plan:'Plan '+hostile,error:'Error '+hostile,reason:'Reason '+hostile,connected:true,windows:[]},hostile);safe(box,hostile);assert.equal(box.querySelector('[data-quota]').dataset.quota,hostile);safe(box.querySelector('.quota-name'),hostile);
await move('/settings/accounts');
const judge=()=>$('judge-key');let keyInput=$('judge-key-input');
assert.equal(judge().querySelector('.toggle-state'),null);assert.equal(keyInput.getAttribute('type'),'password');assert.equal(keyInput.getAttribute('autocomplete'),'off');assert.match(judge().textContent,/키 없음/);
assert.equal(judge().querySelector('[data-action="judge-delete"]').disabled,true);
const link=judge().querySelector('a');assert.equal(link.getAttribute('rel'),'noopener noreferrer');assert.equal(link.href,'https://typesafe.invalid/');assert.equal(link.getAttribute('target'),'_blank');
box.innerHTML=V.judgeKeyCard({url:'https://typesafe.invalid/?q='+hostile});assert.equal(box.querySelectorAll('a').length,1);assert.equal(box.querySelector('a').getAttribute('href'),'https://typesafe.invalid/?q='+hostile);assert.equal(box.querySelectorAll('img,script,[onerror],[onclick]').length,0);
keyInput.value='test-secret';clearSent();judge().querySelector('[data-action="judge-key"]').click();await flush();assert.equal(keyInput.value,'');assert.deepEqual(sent()[0].body,{key:'test-secret'});
run('settingsServer.judge.key=true');await run('refresh(true)');await flush();assert.match(judge().textContent,/키 있음/);assert.equal(judge().querySelector('[data-action="judge-delete"]').disabled,false);
clearSent();let toggle=judge().querySelector('[data-judge-enabled]');assert.equal(toggle.getAttribute('aria-label'),'Jev 사용');toggle.click();await save();assert.equal(toggle.getAttribute('aria-pressed'),'false');assert.deepEqual(sent()[0].body,{enabled:false});assert.equal(sent()[0].path,'/judge/enabled');
run('settingsStatus=400');toggle.click();await save();assert.equal(toggle.getAttribute('aria-pressed'),'true');assert.match(judge().querySelector('.model-error').textContent,/test refusal/);run('settingsStatus=200');
// Account-order POSTs serialize and keep only the newest queued order.
run('state.saveDrafts.clear();state.saveMarks.clear();state.saveQueue.clear();settingsHold=true');clearSent();
dispatch('keydown',{target:row('claude'),altKey:true,key:'ArrowDown'});await flush();assert.equal(sent().length,1);
dispatch('keydown',{target:row('claude'),altKey:true,key:'ArrowDown'});dispatch('keydown',{target:row('claude-2'),altKey:true,key:'ArrowDown'});await flush();assert.equal(sent().length,1);const finalOrder=keys();
run('settingsHold=false;settingsRelease()');await flush();assert.equal(sent().length,2);assert.deepEqual(sent()[1].body.accounts,finalOrder);
// A settings read arriving during a drag cannot replace the rows under the pointer.
run('settingsReadHold=true');const readingSettings=run('refresh(true)');await flush();const beforeTable=table(),dragAccount=row('claude');
const from=dragAccount.getBoundingClientRect(),to=row('claude-2').getBoundingClientRect();point('pointerdown',dragAccount,20,from.top+10);point('pointermove',dragAccount,20,to.top+35);assert.ok(run('state.dragging'));
run('settingsReadHold=false;settingsReadRelease()');await readingSettings;await flush();assert.equal(table(),beforeTable);assert.equal(run('state.settingsDirty'),true);
dispatch('keydown',{target:dragAccount,key:'Escape'});await flush();assert.notEqual(table(),beforeTable);assert.equal(run('state.settingsDirty'),false);
console.log('PASS steady settings: heading save mark with spinner-only pending/saving and no saved label, cleared errors, centered add heading, no toggle-state/model chevrons; CSS positioning contract (layout not tested)');
console.log('PASS settings behavior: account states/escape, chip matrix, lazy model reads, menus/ARIA, inheritance, fast/window/effort, shown refresh/focus, limits errors, keepalive and serialized autosave/conflict, role pointer drag/off, judge key/toggle/errors, serialized account order and deferred drag redraw');

// The settings menu is a disclosure over the same form: opening, closing and picking a tab never
// rebuild the body or send a request, and only a real edit saves (§18.9, §4.2).
{
 await move('/settings/execution');await run('refresh(true)');await flush();
 const toggle=()=>document.querySelector('[data-settings-nav]'),links=()=>document.querySelector('.settings-links');
 assert.equal(toggle().getAttribute('aria-expanded'),'false','the menu opened by itself');
 assert.equal(links().querySelectorAll('a').length,7,'the menu must keep all seven tabs');
 assert.equal(toggle().textContent,V.esc('실행 설정'),'the collapsed menu must name the current tab');
 assert.equal(links().querySelector('a.active').getAttribute('href'),'/settings/execution');
 assert.equal(links().querySelector('a.active').getAttribute('aria-current'),'page');
 const form=$('limits-section'),field=$('max-parallel-tasks');
 clearSent();
 toggle().click();
 assert.equal(toggle().getAttribute('aria-expanded'),'true','opening the menu did not report it');
 assert.equal(document.querySelector('.settings-nav').classList.contains('nav-open'),true);
 toggle().click();
 assert.equal(toggle().getAttribute('aria-expanded'),'false');assert.equal(document.querySelector('.settings-nav').classList.contains('nav-open'),false);
 assert.equal($('limits-section'),form,'opening the menu rebuilt the form');assert.equal($('max-parallel-tasks'),field,'opening the menu replaced the input');
 // Escape closes the open menu and gives the trigger back, without touching the form.
 toggle().click();
 dispatch('keydown',{target:links().querySelector('a'),key:'Escape'});
 assert.equal(toggle().getAttribute('aria-expanded'),'false','Escape left the menu open');
 assert.equal(document.activeElement,toggle(),'closing the menu did not return to its trigger');
 assert.equal($('limits-section'),form);
 await save();assert.deepEqual(sent(),[],'menu operations sent a request');
 // A real change still saves through the same queue, and the menu stays closed while it does.
 field.value='5';dispatch('input',{target:field});
 toggle().click();toggle().click();
 assert.deepEqual(sent(),[],'opening the menu sent an unsent edit');
 await save();
 assert.deepEqual(sent().map(entry=>[entry.path,entry.body]),[['/settings/limits',{max_parallel_tasks:5}]]);
 assert.equal(toggle().getAttribute('aria-expanded'),'false');
 assert.equal($('max-parallel-tasks').value,'5','the accepted change left the field');
 run('settingsServer.limits={max_parallel_tasks:5}');
 // A late settings reply keeps the tab it lands on and the edit that tab is holding.
 await move('/settings/roles');await flush();
 const search=()=>$('models-card').querySelector('[data-models-search]');
 search().value='late';dispatch('input',{target:search()});await flush();
 clearSent();run('settingsReadHold=true');
 const late=run('refresh(true)');await flush();
 run('settingsReadHold=false;settingsReadRelease()');await late;await flush();
 assert.equal(run('location.pathname'),'/settings/roles','a late settings reply moved the tab');
 assert.ok(document.querySelector('[data-table="roles"]'),'a late settings reply dropped the painted tab');
 assert.equal(search().value,'late','a late settings reply erased the edit the tab holds');
 assert.deepEqual(sent(),[],'a settings read sent a write');
 run('state.modelsSearch="";fillModelChoices()');
 // Picking another tab from the open menu navigates, closes the menu and names the new tab.
 await move('/settings/execution');await flush();
 toggle().click();assert.equal(toggle().getAttribute('aria-expanded'),'true');
 document.querySelector('.settings-links a[href="/settings/chat"]').click();await flush();
 assert.equal(run('location.pathname'),'/settings/chat','the menu link did not move to its tab');
 assert.equal(toggle().getAttribute('aria-expanded'),'false','the picked menu stayed open');
 assert.equal(toggle().textContent.includes('대화'),true,'the collapsed menu did not name the picked tab');
 assert.equal(document.activeElement,toggle(),'the picked tab did not give the reading position back to the menu');
 assert.deepEqual(sent(),[],'picking a tab sent a request');
 // Leave the later checks on the accounts tab they expect.
 await move('/settings/accounts');await run('refresh(true)');await flush();
 console.log('PASS settings menu: collapse names the current tab with all seven links, opening and Escape touch only the nav and return to the trigger, menu hits send nothing while a real edit saves once, a late settings reply keeps the tab and its edit, and a picked tab navigates, closes and names itself');
}

// Comparison candidates are the saved settings list, not a live provider query.
Object.getPrototypeOf(document.createElement('dialog')).showModal=function(){this.open=true;};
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
console.log('PASS role and comparison capabilities: five Claude levels, confirmed Codex Fast only, unknown current value, unsupported value preserved and editable; comparison reads saved settings only');

const coralModels={codex:[{id:'sol'}],claude:[{id:'opus'}],xai:[{id:'grok'}],coral:[{id:'deepseek',listed:true,context_tokens:1048576,reasoning_efforts:['low','high','max']}]};
box.innerHTML=V.modelMenu('implementer','coral:deepseek',coralModels);
assert.deepEqual(box.querySelectorAll('[role="group"]').map(n=>n.getAttribute('aria-label')),['Codex','Claude','xAI','Coral','순서']);
assert.equal(box.querySelector('[data-pick="coral:deepseek"]').getAttribute('aria-selected'),'true');
box.innerHTML=V.shownModelsCard(coralModels,['coral:deepseek'],{});
assert.deepEqual(box.querySelectorAll('tbody[data-provider]').map(n=>n.querySelector('strong').textContent),['Codex','Claude','xAI','Coral']);
assert.equal(box.querySelector('[data-shown="coral:deepseek"]').checked,true);
// Each part is decided alone: a provider window leaves the strength cell editable and the other way round,
// and a provided strength list wins over a typed one (§18.9).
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
// The balance line keeps its last good balance and observation; the error is a separate element.
assert.equal(coralUse().querySelectorAll('.quota-balance').length,1);
assert.match(coralBalance().textContent,/잔액 \$34\.14/);assert.match(coralBalance().textContent,/관측/);
const coralErrors=coralUse().querySelectorAll('.stale');
assert.equal(coralErrors.length,1);assert.equal(coralErrors[0].getAttribute('data-tip'),'balance query failed');
assert.equal(coralBalance().contains(coralErrors[0]),false);
console.log('PASS Coral account table keeps last balance and observation/error after refresh failure');

// A new registered key-only provider needs no account or model view changes.
const extraProvider={id:'orca',name:'Orca',login:false,key:true,connected:true};
V.setProviderSource(()=>[...providerRows,extraProvider]);
box.innerHTML=V.accountDialog();
assert.equal(box.querySelector('[data-action="provider-connect"][data-provider="orca"]'),null);
assert.equal(box.querySelector('[data-action="provider-key-open"][data-provider="orca"]').textContent,'Orca API 키');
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
apiOverrides.set('/api/usage',{total:{uncached:0,input:0,output:0,runs:0},rows:[]});
apiOverrides.set('/api/quotas',[{provider:'orca',key:'orca',rank:1,name:'API key',kind:'api_key',connected:true,windows:[]}]);
boot('http://fixture.invalid/usage');await flush();
const usageBase=baseFor('A');usageBase.snapshot.providers=[extraProvider,...providerRows];
await run('screenBase('+JSON.stringify({sources:[usageBase]})+')');await flush();
assert.match($('quota-card').textContent,/Orca · API key/);
assert.deepEqual(Array.from(V.providerIDs()),['orca','codex','claude','xai','coral']);
await run('screenRows('+JSON.stringify({project:'A',providers:[{...extraProvider,name:'Ocean'},...providerRows]})+')');await flush();
assert.match($('quota-card').textContent,/Ocean · API key/);
console.log('PASS /usage direct entry: snapshot names are available without settings and follow later snapshots');
