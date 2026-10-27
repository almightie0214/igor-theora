import assert from 'node:assert/strict';
import {document,run,flush,move,dispatch,mediaChange} from './console_dom_fixture.mjs';
const $=id=>document.getElementById(id), section=()=>$('mcp-section');
const proto=Object.getPrototypeOf(document.createElement('div'));
Object.defineProperty(proto,'disabled',{get(){return this.hasAttribute('disabled');},set(on){on?this.setAttribute('disabled',''):this.removeAttribute('disabled');}});
proto.showModal=function(){this.open=true;};
proto.close=function(value=''){this.open=false;this.returnValue=value;for(const fn of this.handlers.close||[])fn();};
const calls=[],responses=[];
run('globalThis').mcpNetwork=async(path,options={})=>{
 const url=new URL(path,process.argv[2]);
 calls.push({path:url.pathname,method:options.method||'GET',...(options.body?{body:JSON.parse(options.body)}:{})});
 const reply=await fetch(url,{...options,headers:{...options.headers,Origin:'http://localhost:1234'}});
 const text=await reply.text();responses.push(text);
 return {ok:reply.ok,status:reply.status,text:async()=>text,json:async()=>JSON.parse(text)};
};
run(`
 const mcpBaseFetch=fetch;
 fetch=async(path,options={})=>{
  const url=new URL(path,location);
  if(url.pathname==='/api/mcp'||url.pathname.startsWith('/mcp/'))return mcpNetwork(url.pathname,options);
  if(url.pathname==='/api/settings')return {ok:true,status:200,json:async()=>({accounts:[],roles:{},models:{},telegram:{},judge:{}})};
  return mcpBaseFetch(path,options);
 };
`);
async function waitFor(check){
 const until=Date.now()+5000;
 while(!check()&&Date.now()<until){await flush();await new Promise(r=>setTimeout(r,10));}
 assert.ok(check(),'MCP interaction did not complete');
}
const row=name=>section().querySelectorAll('tbody tr').find(r=>r.children[0].textContent.startsWith(name));
const preset=name=>section().querySelector('[data-preset="'+name+'"]');
function noSecrets(){
 const exposed=JSON.stringify({text:document.body.textContent,attrs:document.body.querySelectorAll('*').map(n=>n.attrs),responses});
 for(const secret of ['saved-pat-unique','saved-env-unique','typed-pat-unique','direct-token-unique'])assert.equal(exposed.includes(secret),false,'credentials in public response, DOM or errors');
}
await move('/settings/accounts');
assert.equal(section(),null);assert.equal($('assistant-settings'),null);
const originalBody=document.body;document.querySelector('.settings-nav a[href="/settings/mcp"]').click();
await waitFor(()=>run('location.pathname')==='/settings/mcp'&&!!section());assert.equal(document.body,originalBody);
await waitFor(()=>!!preset('fetch'));
assert.equal(section().querySelector('h2').textContent,'MCP');
assert.deepEqual(['fetch','search','github'].map(n=>preset(n).textContent),['웹 페이지 읽기','웹 검색','GitHub']);
assert.equal($('mcp-pat').getAttribute('type'),'password');
assert.equal($('mcp-token').getAttribute('type'),'password');
assert.match(row('online').textContent,/연결됨/);assert.equal(row('online').children[3]._text,'7');
assert.match(row('broken').textContent,/오류.*connection failed.*\[redacted\]/);assert.equal(row('broken').children[3]._text,'0');
assert.match(row('waiting').textContent,/대기/);assert.equal(row('waiting').children[3]._text,'—');
assert.match(row('online').textContent,/env 설정됨/);assert.match(row('broken').textContent,/토큰 설정됨/);
assert.equal(section().querySelector('img,script,[onerror]'),null);
assert.ok(calls.some(c=>c.path==='/api/mcp'&&c.method==='GET'));noSecrets();
mediaChange('(width < 689px)',true);
const serverName=row('online').querySelector('[data-col="name"] [aria-expanded]'),beforeRead=calls.length;
assert.ok(serverName,'MCP name and command have no touch reading path');
serverName.click();assert.equal(serverName.getAttribute('aria-expanded'),'true');
dispatch('keydown',{target:serverName,key:' ',stopPropagation(){}});assert.equal(serverName.getAttribute('aria-expanded'),'false');
assert.equal(calls.length,beforeRead,'reading MCP details made a request');
mediaChange('(width < 689px)',false);
async function add(button,body,name){
 const start=calls.length;
 button.click();
 await waitFor(()=>!!row(name)&&!run('state.writeBusy'));
 assert.deepEqual(calls.slice(start),[{path:'/mcp/add',method:'POST',body},{path:'/api/mcp',method:'GET'}]);
 assert.match($('mcp-notice').textContent,/다음 설계 턴부터 적용/);noSecrets();
}
await add(preset('fetch'),{preset:'fetch'},'fetch');
await add(preset('search'),{preset:'search'},'search');
preset('github').click();await waitFor(()=>!!$('mcp-error').textContent&&!run('state.writeBusy'));
assert.match($('mcp-error').textContent,/PAT/);assert.equal(row('github'),undefined);noSecrets();
$('mcp-pat').value='typed-pat-unique';
await add(preset('github'),{preset:'github',token:'typed-pat-unique'},'github');
assert.equal($('mcp-pat').value,'');assert.match(row('github').textContent,/토큰 설정됨/);
preset('fetch').click();await waitFor(()=>!!$('mcp-error').textContent&&!run('state.writeBusy'));
assert.match($('mcp-error').textContent,/같은 이름/);assert.ok(row('github'));noSecrets();
section().querySelector('summary').click();
$('mcp-name').value='manual';$('mcp-command').value='runner --flag';$('mcp-url').value='';$('mcp-token').value='direct-token-unique';
await add(section().querySelectorAll('[data-action="mcp-add"]').at(-1),{name:'manual',command:'runner --flag',url:'',token:'direct-token-unique',tools:''},'manual');
assert.match(row('manual').textContent,/runner --flag/);assert.equal($('mcp-token').value,'');
let count=calls.length;
row('manual').querySelector('[data-action="mcp-delete"]').click();await flush();
assert.equal($('settings-confirm').open,true);assert.match($('settings-confirm').textContent,/manual MCP 서버.*다음 설계 턴/);
$('settings-confirm').querySelector('[data-action="settings-confirm-cancel"]').click();await flush();assert.equal(calls.length,count);assert.ok(row('manual'));
row('manual').querySelector('[data-action="mcp-delete"]').click();await flush();
$('settings-confirm').querySelector('[data-action="settings-confirm-ok"]').click();
await waitFor(()=>!row('manual')&&!run('state.writeBusy'));
assert.deepEqual(calls.slice(count),[{path:'/mcp/delete',method:'POST',body:{name:'manual'}},{path:'/api/mcp',method:'GET'}]);
assert.ok(row('github'));assert.ok(row('online'));assert.match($('mcp-notice').textContent,/다음 설계 턴부터 적용/);noSecrets();
count=calls.length;await move('/tasks');await move('/settings/mcp');
await waitFor(()=>calls.length>count&&!!preset('github'));
assert.ok(calls.slice(count).some(c=>c.path==='/api/mcp'));noSecrets();
console.log('PASS MCP DOM: section, three presets, password PAT, states/counts, real GET/add/delete, refresh, inline errors and no stored secrets');
