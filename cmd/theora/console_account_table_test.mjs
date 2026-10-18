// Execute the shipped controller in the isolated DOM/API fixture, not a layout test.
import assert from 'node:assert/strict';
import {document,run,flush,dispatch,move,V} from './console_project_route_test.mjs';
const $=id=>document.getElementById(id);
const proto=Object.getPrototypeOf(document.createElement('div'));
Object.defineProperties(proto,{
 parentElement:{get(){return this.parent;}},tagName:{get(){return this.tag.toUpperCase();}},
 nextElementSibling:{get(){return this.parent?.children[this.parent.children.indexOf(this)+1]||null;}},
 previousElementSibling:{get(){return this.parent?.children[this.parent.children.indexOf(this)-1]||null;}}
});
proto.insertBefore=function(node,next){node.remove();node.parent=this;this.children.splice(next?this.children.indexOf(next):this.children.length,0,node);};
proto.showModal=function(){this.open=true;};proto.close=function(){this.open=false;this.onclose?.();};
proto.setPointerCapture=function(id){this.capture=id;};proto.hasPointerCapture=function(id){return this.capture===id;};proto.releasePointerCapture=function(){this.capture=null;};
const oldBounds=proto.getBoundingClientRect;
proto.getBoundingClientRect=function(){
 const body=this.matches('tbody[data-provider]')?this:this.closest('tbody[data-provider]');
 if(!body)return oldBounds.call(this);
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
  {provider:'claude',key:'claude-3',rank:3,name:'API key',plan:'API 크레딧',kind:'api_key'}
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
assert.deepEqual(table().querySelectorAll('tbody[data-provider]').map(n=>n.dataset.provider),['codex','claude','xai']);
for(const group of table().querySelectorAll('.provider-group'))assert.equal(group.querySelectorAll('button,input').length,0);
for(const key of ['codex','claude','claude-2']){
 const r=row(key),use=r.querySelector('.quota-use'),detail=r.querySelector('.account-detail');
 assert.deepEqual(use.children.map(n=>n.className.split(' ')[0]),['quota-line','reset-line','quota-line','reset-line']);
 for(const line of use.querySelectorAll('.quota-line'))assert.equal(line.nextElementSibling.className,'reset-line');
 assert.ok(use.querySelector('.reset-line').textContent.includes(V.resetText('2030-02-01T00:00:00Z')));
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
assert.match(row('codex').querySelector('.quota-use').textContent,/크레딧/);
assert.match(row('claude').querySelector('.quota-use').textContent,/건너뜀/);
const add=document.querySelector('[data-action="account-add"]');assert.equal(table().contains(add),false);
add.click();assert.equal($('account-dialog').open,true);
assert.deepEqual($('account-choices').querySelectorAll('button').map(n=>n.textContent),['Codex 로그인','Claude 로그인','Claude API 키','xAI 로그인']);
clear();$('account-dialog').querySelector('[data-provider="claude"]').click();await flush();
assert.deepEqual(posts(),[{path:'/provider/connect',body:{provider:'claude'}}]);assert.ok(!$('account-dialog'));
document.querySelector('[data-action="account-add"]').click();$('account-dialog').querySelector('[data-action="provider-key-open"]').click();
assert.equal($('account-choices').hidden,true);assert.equal($('claude-key-form').hidden,false);assert.equal(document.activeElement,$('claude-key-input'));
$('claude-key-input').value='test-key';$('claude-workspace-input').value=' wrkspc_test ';clear();$('account-dialog').querySelector('[data-action="provider-key"]').click();await flush();
assert.deepEqual(posts(),[{path:'/provider/key',body:{provider:'claude',key:'test-key',workspace_id:'wrkspc_test'}}]);assert.ok(!$('account-dialog'));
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
console.log('PASS account table: single header/three bodies, reset siblings, metadata titles, minimal details, external add dialog/login/key, account credits, keyboard boundaries and pointer invalid/same/cancel/valid drops');
