import assert from 'node:assert/strict';
import {$,openAccounts,row,posts,clear} from './console_account_setup.mjs';
import {document,run,flush,dispatch,mediaChange,eventStream} from './console_dom_fixture.mjs';

run(`
 const reloginFetch=fetch;
 let reloginHoldRead=false,reloginReadRelease,reloginPostRelease,reloginFast=false,reloginSeq=10;
 accountSettings.login={seq:reloginSeq,active:false};accountSettings.login_error=null;
 accountRows[0].credits='7920.8270090000';accountLimits[0].credits='7920.8270090000';
 accountRows[1].state='rejected';accountRows[1].reason='invalid_grant\\nFull rejection <safe>';accountRows[1].name='Long account name '.repeat(12);
 fetch=async(path,options={})=>{
  const url=new URL(path,location),reply=data=>({ok:true,status:200,json:async()=>data,text:async()=>JSON.stringify(data)});
  if(url.pathname==='/provider/connect' && options.method==='POST'){
   accountPosts.push({path:url.pathname,body:JSON.parse(options.body)});
   const seq=++reloginSeq;accountSettings.login={seq,active:!reloginFast};
   await new Promise(resolve=>reloginPostRelease=resolve);
   return reply({seq,url:'https://login.invalid/relogin'});
  }
  if(url.pathname==='/api/settings'){
   const data=JSON.parse(JSON.stringify(accountSettings));
   if(reloginHoldRead){reloginHoldRead=false;await new Promise(resolve=>reloginReadRelease=resolve);}
   return reply(data);
  }
  return reloginFetch(path,options);
 };
`);
await openAccounts();
const connect=()=>row('claude').querySelector('[data-action="provider-connect"]');
const notify=async()=>{await eventStream.handlers.tables({data:JSON.stringify({project:run('currentProject()'),tables:['login']})});await flush();};
const pending=()=>run('state.loginPending');

for(const key of ['codex','claude','claude-2']){
 const r=row(key),button=r.querySelector('[data-action="provider-connect"]'),group=r.querySelector('.account-buttons');
 assert.equal(button.textContent,'다시 로그인');assert.equal(button.dataset.account,key);
 assert.equal(button.dataset.provider,run(`accountRows.find(a=>a.key===${JSON.stringify(key)}).provider`));
 assert.deepEqual(group.children.map(n=>n.dataset.action||'credits'),['provider-connect','credits','provider-disconnect']);
 assert.equal(group.parentElement,r.querySelector('.account-action-group'));
 assert.equal(r.querySelector('.settings-read').parentElement,r.querySelector('.badge').parentElement);
}
assert.match(row('codex').querySelector('.account-detail').textContent,/크레딧 7,920\.83/);
for(const key of ['claude','claude-3','coral']){
 const r=row(key),disconnect=r.querySelector('[data-action="provider-disconnect"]');
 assert.equal(disconnect.getAttribute('aria-label'),'연결 해제');assert.equal(disconnect.querySelector('wa-icon').getAttribute('name'),'x');assert.equal(disconnect.variant,'danger');
 const before=structuredClone(posts());disconnect.focus();disconnect.click();await flush();assert.match($('settings-confirm').textContent,/연결을 해제할까요/);assert.doesNotMatch($('settings-confirm').textContent,/삭제/);
 assert.deepEqual(posts(),before,'first danger press must only ask');
 const confirm=$('settings-confirm').querySelector('[data-action="settings-confirm-ok"]');assert.equal(confirm.tag,'wa-button');assert.equal(confirm.variant,'danger');assert.equal(confirm.getAttribute('appearance'),'accent');
 $('settings-confirm').querySelector('[data-action="settings-confirm-cancel"]').click();await flush();
 assert.deepEqual(posts(),before,'cancelling must not disconnect');assert.equal(document.activeElement,disconnect);
 if(key!=='claude'){
  assert.equal(r.querySelector('[data-action="provider-connect"]'),null);
  assert.doesNotMatch(r.querySelector('.account-detail').textContent,/플랜/);
  assert.deepEqual(r.querySelector('.account-action-group').querySelectorAll('button,wa-button').map(n=>n.dataset.action),['provider-disconnect']);
 }
}
for(const phone of [false,true])for(const [state,reason,until,label] of [
 ['rejected','invalid_grant\nFull rejection <safe>','','거부됨'],['rejected','','','거부됨'],
 ['exhausted','credit: low','2099-01-01T00:00:00Z','크레딧 소진'],['exhausted','','2099-01-01T00:00:00Z','한도 소진'],
 ['exhausted','credit: low','','크레딧 소진'],['exhausted','','','한도 소진'],['active','','','사용 중'],['idle','','','대기']
]){
 run(`Object.assign(accountRows[1],${JSON.stringify({state,reason,until})})`);await run('refresh(true)');await flush();
 mediaChange('(width < 689px)',phone);
 const badge=row('claude').querySelector('.badge'),detail=badge.querySelector('.account-status-detail');
 assert.equal(badge.querySelector('.account-status-name').textContent,label);
 if(state!=='rejected'&&!until){assert.equal(detail,null);assert.equal(badge.getAttribute('aria-expanded'),null);assert.equal(badge.textContent,label);continue;}
 assert.equal(badge.getAttribute('role'),'button');assert.equal(badge.getAttribute('tabindex'),'0');
 assert.equal(badge.getAttribute('aria-expanded'),'false');
 assert.deepEqual(badge.children.map(n=>n.className),['account-status-name','account-status-detail'],'all extra text belongs to the expandable detail');
 badge.querySelector('.account-status-name').click();assert.equal(badge.getAttribute('aria-expanded'),'true');
 if(state==='rejected')assert.equal(detail.textContent,'다시 로그인 필요'+(reason?'\n'+reason:''));
 else {assert.equal(detail.querySelector('time').getAttribute('datetime'),new Date(until).toISOString());assert.match(detail.textContent,/까지/);}
 assert.equal(badge.querySelector('safe'),null);
 dispatch('keydown',{target:badge,key:' ',preventDefault(){},stopPropagation(){}});assert.equal(badge.getAttribute('aria-expanded'),'false');
 dispatch('keydown',{target:badge,key:'Enter',preventDefault(){},stopPropagation(){}});assert.equal(badge.getAttribute('aria-expanded'),'true');
 badge.click();assert.equal(badge.getAttribute('aria-expanded'),'false');
 if(phone){
  const name=row('claude').querySelector('.settings-read');name.click();assert.equal(name.getAttribute('aria-expanded'),'true');
  assert.equal(name.textContent,'1. '+'Long account name '.repeat(12));name.click();assert.equal(name.getAttribute('aria-expanded'),'false');
 }
}
mediaChange('(width < 689px)',false);

for(const failure of [false,true])for(const fast of [false,true]){
 clear();run('reloginFast='+fast);
 // This settings request started before login. Its inactive seq must never complete the new login.
 run('reloginHoldRead=true');const stale=run('refresh(true)');await flush();
 assert.equal(run('typeof reloginReadRelease'),'function');
 connect().click();await flush();assert.ok(pending());assert.equal(pending().seq,null);
 assert.deepEqual(posts(),[{path:'/provider/connect',body:{provider:'claude',account:'claude'}}]);
 run('reloginReadRelease()');await stale;await flush();assert.ok(pending());assert.equal(pending().seq,null);
 // Even the current run's inactive response cannot complete until POST has supplied its identity.
 run('accountSettings.login.active=false');await run('refresh(true)');await flush();assert.ok(pending());assert.equal(pending().seq,null);
 run('accountSettings.login.active=!reloginFast');
 if(failure)run(`accountSettings.login_error={provider:'claude',message:'relogin denied '+reloginSeq,at:String(reloginSeq)}`);
 else run('accountSettings.login_error=null');
 run('reloginPostRelease()');await flush();
 if(!fast){
  assert.ok(pending());assert.equal(pending().seq,run('reloginSeq'));
  // Refresh/UA writes change file metadata, not the login execution.
  run(`accountRows[1].expires_at='2031-02-03T00:00:00Z';accountRows[1].name+=' changed';`);await notify();
  assert.ok(pending());connect().click();await flush();assert.equal(posts().length,1);
  run('accountSettings.login={seq:reloginSeq-1,active:false}');await notify();assert.ok(pending());
  run('accountSettings.login={seq:reloginSeq,active:false}');await notify();
 }
 assert.equal(pending(),null);assert.equal(run('state.writeBusy'),false);
 if(failure)assert.match(document.querySelector('.provider-error').textContent,/relogin denied/);
 assert.equal(run('accountRows.length'),5,'same-key completion must not need an added account');
}

// Adding an account uses exactly the same sequenced completion, even without a new key in the read.
clear();run('reloginFast=true;accountSettings.login_error=null');
document.querySelector('[data-action="account-add"]').click();
$('account-dialog').querySelector('[data-action="provider-connect"][data-provider="codex"]').click();await flush();
assert.equal(pending().seq,null);run('reloginPostRelease()');await flush();
assert.deepEqual(posts(),[{path:'/provider/connect',body:{provider:'codex'}}]);assert.equal(pending(),null);
console.log('PASS account relogin: same key, seq before/after POST, stale reads, file changes, active/fast success and failure, retries and adding; grouped actions, shared disconnect, credit precision, reason expansion');
