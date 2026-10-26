import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {$,T,table,row,band,keys,posts,clear,point,dragTo,hostile,box,safe,role,first,openAccounts} from './console_account_setup.mjs';
import {document,run,flush,dispatch,move,V,mediaChange} from './console_dom_fixture.mjs';

const css=await readFile(new URL('./console/console.css',import.meta.url),'utf8');
const partColors=new Map([...css.matchAll(/(--p-[\w-]+)\s*:\s*([^;{}]+);/g)].map(([,name,value])=>[name,value.trim()]));
const cssRule=selector=>css.slice(css.indexOf(selector+'{')).split('}')[0].replace(/var\((--p-[\w-]+)\)/g,(_,name)=>partColors.get(name));
assert.ok(!/--(?:tick|fill)\b/.test(css),'obsolete effort track variables');
assert.ok(cssRule('.effort-control input').includes('background:radial-gradient(circle at 2px 50%,var(--line-strong) 2px,transparent 2px) 4px 50%/calc((100% - 12px) / var(--gaps,1)) 4px repeat-x,linear-gradient(to right,var(--accent) calc(6px + (100% - 12px) * var(--at,0) / var(--gaps,1)),var(--line) 0)'));
assert.match(cssRule('.effort-control input[max="0"]'),/background-repeat:no-repeat/);
assert.match(cssRule('.save-status'),/position:absolute;top:4px;right:0;[^}]*font-size:11px;line-height:16px;[^}]*color:var\(--muted\)/);
for(const selector of ['.settings-section','.provider-table .account-actions'])assert.match(cssRule(selector),/position:relative/);
for(const selector of ['.settings-section','.provider-table .account-actions'])assert.match(cssRule(selector),/padding(?:-top)?:24px/);
assert.match(cssRule('.role-table .role-group .group-head'),/display:flex;align-items:center/);
assert.doesNotMatch(cssRule('.role-table .role-group>td'),/display:/,'the role group cell stopped being a table cell');
assert.match(cssRule('.save-status svg[data-icon=spinner]'),/animation:log-spin/);
// A spanning group cell must stay a table cell; its parts are laid out in the wrapper inside it (UI 표준 §5.2).
assert.doesNotMatch(cssRule('.model-table .provider-group>td'),/display:/,'the group cell stopped being a table cell');
assert.match(cssRule('.model-table .provider-group .group-head'),/display:flex;align-items:center/);
assert.match(cssRule('.model-table .provider-group .menu-note'),/margin-left:auto/,'the note did not sit next to the count');
await openAccounts();
assert.equal(document.querySelectorAll('table.provider-table').length,1);
assert.equal(table().querySelectorAll('thead').length,1);
assert.deepEqual(table().querySelectorAll('th').map(n=>n.textContent),['계정','사용량','상세','동작']);
assert.deepEqual(table().querySelectorAll('.column-size').map(n=>n.dataset.size),['account','usage','detail']);
assert.deepEqual(table().querySelectorAll('colgroup col').map(n=>n.dataset.col),['account','usage','detail','accountActions']);
assert.deepEqual(table().querySelectorAll('tbody[data-provider]').map(n=>n.dataset.provider),['codex','claude','coral']);
for(const group of table().querySelectorAll('.provider-group'))assert.equal(group.querySelectorAll('button,input').length,0);
for(const key of ['codex','claude','claude-2']){
 const r=row(key),use=r.querySelector('.quota-use'),detail=r.querySelector('.account-detail');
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
run(`accountLimits[0].windows.push({label:'1주 · Fable',used_percent:40,resets_at:'2030-02-03T00:00:00Z'});accountQuotas();`);
const longLabel=()=>row('codex').querySelectorAll('.quota-line')[2].querySelector('.quota-label');
assert.equal(longLabel().getAttribute('tabindex'),'0');assert.equal(longLabel().dataset.tip,'1주 · Fable');
assert.equal(longLabel().textContent,'1주 · Fable');longLabel().focus();assert.equal(document.activeElement,longLabel());
longLabel().click();assert.equal(longLabel().getAttribute('aria-expanded'),'false','wide label keeps its tooltip');
mediaChange('(width < 689px)',true);
longLabel().click();assert.equal(longLabel().getAttribute('aria-expanded'),'true');
longLabel().click();assert.equal(longLabel().getAttribute('aria-expanded'),'false');
for(const key of ['Enter',' ']) {
 dispatch('keydown',{target:longLabel(),key,stopPropagation(){},preventDefault(){}});
 assert.equal(longLabel().getAttribute('aria-expanded'),String(key==='Enter'));
}
// The usage panel renders the same bar, inside an independently selectable account.
{
 const root=document.createElement('div');document.body.append(root);
 root.innerHTML=V.quotaDetails({key:'reading-account',rank:1,windows:[{label:'사용현황 전체 라벨',used_percent:20}]},'');
 const label=root.querySelector('.quota-label'),before=run('state.quota');
 label.click();assert.equal(label.getAttribute('aria-expanded'),'true');assert.equal(run('state.quota'),before);
 label.click();assert.equal(label.getAttribute('aria-expanded'),'false');root.remove();
}
mediaChange('(width < 689px)',false);
console.log('PASS phone quota label click/Enter/Space toggles in account table and usage panel without account selection; wide tooltip unchanged');
for(const line of table().querySelectorAll('.quota-line')){
 assert.deepEqual(line.children.map(n=>n.className.split(' ')[0]),['quota-bar','quota-mark']);
 const bar=line.children[0];
 assert.deepEqual(bar.children.map(n=>n.className.split(' ')[0]),['quota-label','quota-reset','quota-percent']);
 assert.equal(bar.style.getPropertyValue('--used'),bar.dataset.used);
}
assert.equal(row('claude').querySelector('.quota-line .quota-mark').querySelector('.quota-skip').className,'chip quota-skip');
assert.equal(row('claude').querySelector('.quota-line .quota-mark').textContent,'건너뜀');
for(const [percent,tone] of [[74,''],[75,'warning'],[89,'warning'],[90,'critical'],[100,'critical']]){
 box.innerHTML=V.quotaCells({connected:true,windows:[{label:'5h',used_percent:percent,severity:'normal'}]});
 assert.equal(box.querySelector('.quota-bar').className.trim(),('quota-bar '+tone).trim());
}
// User widths do not shrink to fit; the controller, not HTML, owns the colgroup.
const colWidth=key=>Number(table().querySelector(`col[data-col="${key}"]`).getAttribute('width'));
const fitted=T.fitWidths('accounts',1168,{account:1000});
run(`localStorage.setItem('theora.table.accounts',JSON.stringify({account:1000}))`);
await run('refresh(true)');await flush();
// The paint and mutation callback use the same current user widths.
assert.equal(colWidth('account'),fitted.account);assert.equal(fitted.account,1000);
assert.ok(colWidth('usage')>=430);
assert.equal(run(`localStorage.getItem('theora.table.accounts')`),JSON.stringify({account:1000}));
const markup=document.createElement('div');markup.innerHTML=V.settings(run('state.settings'),'accounts');
assert.equal(markup.querySelector('col[data-col="account"]').getAttribute('width'),null);
run(`localStorage.setItem('theora.table.accounts',JSON.stringify({account:200}))`);
await run('refresh(true)');await flush();
assert.equal(colWidth('account'),200);
const gestureTable=table(),gestureHandle=gestureTable.querySelector('[data-size="account"]');
gestureTable.querySelector('th[data-col="account"]').getBoundingClientRect=()=>({width:colWidth('account')});
dispatch('pointerdown',{target:gestureHandle,button:0,pointerId:77,clientX:0});
dispatch('pointermove',{target:document.documentElement,pointerId:77,clientX:10});
assert.equal(run('tableSizing.active'),true);
await run('refresh(true)');await flush();
assert.notEqual(table(),gestureTable,'a settings read must redraw during a column gesture');
assert.notEqual(table().querySelector('[data-size="account"]'),gestureHandle);
assert.equal(colWidth('account'),210,'the gesture width was not drawn');
dispatch('pointerup',{target:document.documentElement,pointerId:77,clientX:10});await flush();
assert.notEqual(table(),gestureTable);assert.notEqual(table().querySelector('[data-size="account"]'),gestureHandle);
assert.equal(T.readWidths('accounts').account,210,'the gesture was not saved');
assert.equal(run('state.settingsDirty'),false);
assert.deepEqual(JSON.parse(run(`localStorage.getItem('theora.table.accounts')`)),{account:210,detail:colWidth('detail'),accountActions:colWidth('accountActions')},'commit remembers every saved column');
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
document.querySelector('[data-action="account-add"]').click();$('account-dialog').querySelector('[data-action="provider-key-open"]').click();
const savedKey=$('claude-key-input');savedKey.value='key-without-workspace';clear();$('account-dialog').querySelector('[data-action="provider-key"]').click();await flush();
assert.deepEqual(posts(),[{path:'/provider/key',body:{provider:'claude',key:'key-without-workspace',workspace_id:''}}]);assert.equal(savedKey.value,'');
document.querySelector('[data-action="account-add"]').click();$('account-dialog').querySelector('[data-action="provider-key-open"]').click();
$('claude-key-input').value='rejected-key';$('claude-workspace-input').value='wrkspc_keep';
run('accountPostError=true');clear();$('account-dialog').querySelector('[data-action="provider-key"]').click();await flush();
assert.deepEqual(posts(),[{path:'/provider/key',body:{provider:'claude',key:'rejected-key',workspace_id:'wrkspc_keep'}}]);
assert.equal($('account-dialog').open,true);assert.equal($('claude-key-input').value,'rejected-key');assert.equal($('claude-workspace-input').value,'wrkspc_keep');
run('accountPostError=false');$('account-dialog').querySelector('[data-action="account-cancel"]').click();await flush();
clear();dispatch('keydown',{target:row('claude'),altKey:true,key:'ArrowUp'});await flush();assert.deepEqual(posts(),[]);
dispatch('keydown',{target:row('claude'),altKey:true,key:'ArrowDown'});await flush();
assert.deepEqual(posts(),[{path:'/provider/order',body:{provider:'claude',accounts:['claude-2','claude','claude-3']}}]);
assert.deepEqual(keys(),['claude','claude-2','claude-3']); // settings read restores authoritative fixture
for(const target of [()=>band().querySelector('.provider-group'),()=>band().querySelector('.provider-error'),()=>row('codex'),()=>row('claude')]){
 await dragTo(target());assert.deepEqual(posts(),[]);assert.deepEqual(keys(),['claude','claude-2','claude-3']);
}
await dragTo(row('claude-2'),true);assert.deepEqual(posts(),[]);
await dragTo(row('claude-2'));assert.deepEqual(posts(),[{path:'/provider/order',body:{provider:'claude',accounts:['claude-2','claude','claude-3']}}]);
clear();let source=row('claude');point('pointerdown',source,20,410);point('pointermove',source,20,485);point('pointerup',source,20,320);await flush();assert.deepEqual(posts(),[]);
// Sorting is presentation, never account priority (§18.9).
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
for(const target of [row('claude').querySelector('[data-credits]'),row('claude').querySelector('[data-action="provider-disconnect"]')]){
 point('pointerdown',target,20,410);assert.equal(run('dragPointer'),null);
}
clear();const input=row('claude-2').querySelector('[data-credits]');
dispatch('click',{target:input});assert.equal(input.getAttribute('aria-pressed'),'true');assert.deepEqual(posts(),[]);
await run('leaveSettings()');await flush();
assert.deepEqual(posts(),[{path:'/provider/credits',body:{account:'claude-2',allow:true}}]);
assert.match(row('claude-2').querySelector('.quota-use').textContent,/크레딧/);
assert.match(row('claude').querySelector('.quota-use').textContent,/건너뜀/);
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
run(`const departureFetch=fetch;let departureRelease;fetch=async(path,options)=>{if(new URL(path,location).pathname==='/provider/credits')await new Promise(r=>departureRelease=r);return departureFetch(path,options);};`);
dispatch('click',{target:row('claude-2').querySelector('[data-credits]')});
const departure=run("navigate('/tasks')");await flush();assert.equal(run('route'),'/settings/accounts');assert.equal(run('typeof departureRelease'),'function');
run('departureRelease()');await departure;await flush();assert.equal(run('route'),'/tasks');run('fetch=departureFetch');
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
box.innerHTML=V.quotaDetails(run('accountRows[3]'),'claude-3');assert.equal(box.querySelector('.quota-bar'),null);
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
for(const percent of [99,100])for(const reset of ['2020-01-01','2099-01-01'])for(const allow of [false,true])for(const credit of ['none','usable']){
 box.innerHTML=V.quotaCells({key:'codex',connected:true,credit_state:credit,windows:[{label:'5h',used_percent:percent,resets_at:reset},{label:'week',used_percent:10,resets_at:'2099-01-01'}]},{codex:allow});
 const lines=box.querySelectorAll('.quota-line'),expected=percent===100&&reset==='2099-01-01';
 assert.equal(lines[0].querySelectorAll('.quota-credit,.quota-skip').length,Number(expected));
 if(expected)assert.ok(lines[0].querySelector('.quota-mark').querySelector(allow&&credit!=='none'?'.quota-credit':'.quota-skip'));
 assert.equal(lines[1].querySelectorAll('.quota-credit,.quota-skip').length,0);
}
