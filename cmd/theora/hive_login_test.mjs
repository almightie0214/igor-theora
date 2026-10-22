import assert from 'node:assert/strict';
import {openAccounts,row,posts,clear} from './console_account_setup.mjs';
import {run,flush,eventStream} from './console_dom_fixture.mjs';

run(`
 state.snapshot.providers.push({id:'hive',name:'Hive',login:false,key:true,connected:true});
 accountRows.push(...[
  {provider:'hive',key:'hive',rank:1,name:'Hive first',kind:'api_key',connected:true,portal:false},
  {provider:'hive',key:'hive-2',rank:2,name:'Hive second',kind:'api_key',connected:true,portal:true},
  {provider:'claude',key:'claude-4',rank:4,name:'Claude portal key',kind:'api_key',connected:true,portal:true}
 ]);
 accountRows.find(a=>a.key==='claude-3').portal=false;
 accountSettings.portal_logins={};
 const portalFetch=fetch;
 let portalPopups=0;
 window.open=()=>{portalPopups++;throw new Error('portal login must not open an OAuth popup');};
 fetch=async(path,options={})=>{
  const url=new URL(path,location);
  if(url.pathname==='/provider/portal' && options.method==='POST'){
   const body=JSON.parse(options.body);
   accountSettings.portal_logins[body.key]={pending:true,error:''};
  }
  return portalFetch(path,options);
 };
`);
await openAccounts();
const button=key=>row(key).querySelector('[data-action="provider-portal"]');
assert.equal(button('hive').textContent,'포털 로그인');
assert.equal(button('hive-2').textContent,'다시 로그인');
assert.equal(row('coral').querySelector('[data-action="provider-portal"]'),null);
assert.equal(row('codex').querySelector('[data-action="provider-portal"]'),null);
assert.equal(button('claude-3').textContent,'포털 로그인');
assert.equal(button('claude-4').textContent,'다시 로그인');
assert.equal(button('claude'),null);
assert.equal(button('claude-2'),null);
clear();button('hive').click();await flush();
assert.deepEqual(posts().filter(p=>p.path==='/provider/portal'),[{path:'/provider/portal',body:{provider:'hive',key:'hive'}}]);
assert.equal(button('hive').textContent,'브라우저에서 로그인 중…');
assert.equal(button('hive').hasAttribute('disabled'),true);
assert.equal(button('hive-2').textContent,'다시 로그인');
assert.equal(button('hive-2').hasAttribute('disabled'),false);
assert.equal(run('state.loginPending'),null);
assert.equal(run('portalPopups'),0);
clear();button('claude-3').click();await flush();
assert.deepEqual(posts().filter(p=>p.path==='/provider/portal'),[{path:'/provider/portal',body:{provider:'claude',key:'claude-3'}}]);
assert.equal(button('claude-3').textContent,'브라우저에서 로그인 중…');
assert.equal(button('claude-3').hasAttribute('disabled'),true);
assert.equal(button('claude-4').textContent,'다시 로그인');
assert.equal(button('claude-4').hasAttribute('disabled'),false);
assert.equal(button('hive').textContent,'브라우저에서 로그인 중…');
assert.equal(run('state.loginPending'),null);
assert.equal(run('portalPopups'),0);

const notify=async()=>{await eventStream.handlers.tables({data:JSON.stringify({project:run('currentProject()'),tables:['login']})});await flush();};
run(`accountRows.find(a=>a.key==='hive').portal=true;accountSettings.portal_logins.hive={pending:false,error:''};`);
await notify();
assert.equal(button('hive').textContent,'다시 로그인');
assert.equal(button('hive').hasAttribute('disabled'),false);
run(`accountSettings.portal_logins.hive={pending:false,error:'Hive에 로그인되지 않았습니다 <다시 시도>'};`);
await notify();
assert.equal(row('hive').querySelector('[data-col="account"] [role="alert"]').textContent,'Hive에 로그인되지 않았습니다 <다시 시도>');
assert.equal(row('hive-2').querySelector('[data-col="account"] [role="alert"]'),null);
assert.equal(button('claude-3').textContent,'브라우저에서 로그인 중…');
run(`accountRows.find(a=>a.key==='claude-3').portal=true;accountSettings.portal_logins['claude-3']={pending:false,error:''};`);
await notify();
assert.equal(button('claude-3').textContent,'다시 로그인');
assert.equal(button('claude-3').hasAttribute('disabled'),false);
run(`accountSettings.portal_logins['claude-3']={pending:false,error:'Claude 키 조직에 로그인되지 않았습니다'};`);
await notify();
assert.equal(row('claude-3').querySelector('[data-col="account"] [role="alert"]').textContent,'Claude 키 조직에 로그인되지 않았습니다');
assert.equal(row('claude-4').querySelector('[data-col="account"] [role="alert"]'),null);
assert.equal(row('hive').querySelector('[data-col="account"] [role="alert"]').textContent,'Hive에 로그인되지 않았습니다 <다시 시도>');
console.log('PASS Hive and Claude portal account actions: login/relogin, keyed pending/error, click payload, login signal refresh, OAuth rows without portal buttons, no OAuth completion wait or popup');
