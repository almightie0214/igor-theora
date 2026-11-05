import assert from 'node:assert/strict';
import {openAccounts,row,posts,clear} from './console_account_setup.mjs';
import {run,flush,eventStream} from './console_dom_fixture.mjs';

run(`
 state.snapshot.providers.push({id:'hive',name:'Hive',login:false,key:true,connected:true});
 accountRows.push(...[
  {provider:'hive',key:'hive',rank:1,name:'Hive first',kind:'api_key',connected:true,portal:false},
  {provider:'hive',key:'hive-2',rank:2,name:'Hive second',kind:'api_key',connected:true,portal:true},
  {provider:'claude',key:'claude-4',rank:4,name:'Claude portal key',kind:'api_key',connected:true,portal:true},
  {provider:'codex',key:'codex-2',rank:2,name:'Codex first key',kind:'api_key',connected:true,portal:false},
  {provider:'codex',key:'codex-3',rank:3,name:'Codex second key',kind:'api_key',connected:true,portal:true}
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
for(const key of ['coral','codex','claude','claude-2'])assert.equal(button(key),null);
const cases=[
 ['hive','hive','hive-2','Hive에 로그인되지 않았습니다 <다시 시도>'],
 ['claude','claude-3','claude-4','Claude 키 조직에 로그인되지 않았습니다'],
 ['codex','codex-2','codex-3','Codex 포털에 연결하지 못함']
];
for(const [provider,key,other] of cases){
 assert.equal(button(key).textContent,'포털 로그인');assert.equal(button(other).textContent,'다시 로그인');
 for(const account of [key,other])assert.deepEqual(row(account).querySelector('.account-buttons').children.map(n=>n.dataset.action),['provider-portal','provider-disconnect']);
 clear();button(key).click();await flush();
 assert.deepEqual(posts().filter(p=>p.path==='/provider/portal'),[{path:'/provider/portal',body:{provider,key}}]);
 assert.equal(button(key).textContent,'브라우저에서 로그인 중…');assert.equal(button(key).hasAttribute('disabled'),true);
 assert.equal(button(other).textContent,'다시 로그인');assert.equal(button(other).hasAttribute('disabled'),false);
 assert.equal(run('state.loginPending'),null);assert.equal(run('portalPopups'),0);
}
for(const [,key] of cases)assert.equal(button(key).textContent,'브라우저에서 로그인 중…');
const notify=async()=>{await eventStream.handlers.tables({data:JSON.stringify({project:run('currentProject()'),tables:['login']})});await flush();};
for(const [,key,other,error] of cases){
 run(`accountRows.find(a=>a.key===${JSON.stringify(key)}).portal=true;accountSettings.portal_logins[${JSON.stringify(key)}]={pending:false,error:''};`);
 await notify();
 assert.equal(button(key).textContent,'다시 로그인');assert.equal(button(key).hasAttribute('disabled'),false);
 run(`accountSettings.portal_logins[${JSON.stringify(key)}]={pending:false,error:${JSON.stringify(error)}};`);
 await notify();
 assert.equal(row(key).querySelector('[data-col="account"] [role="alert"]').textContent,error);
 assert.equal(row(other).querySelector('[data-col="account"] [role="alert"]'),null);
}
for(const [,key,,error] of cases)assert.equal(row(key).querySelector('[data-col="account"] [role="alert"]').textContent,error);
clear();button('codex-2').click();await flush();
assert.deepEqual(posts(),[{path:'/provider/portal',body:{provider:'codex',key:'codex-2'}}]);
assert.equal(button('codex-2').textContent,'브라우저에서 로그인 중…');
assert.equal(button('codex-2').hasAttribute('disabled'),true);
console.log('PASS Hive, Claude and Codex portal account actions: login/relogin, keyed pending/error, same POST, login signal refresh, OAuth rows without portal buttons, no OAuth completion wait or popup');
