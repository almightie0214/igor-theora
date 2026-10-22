import assert from 'node:assert/strict';
import {$,posts,clear,first,openAccounts} from './console_account_setup.mjs';
import {document,run,flush,dispatch,move} from './console_dom_fixture.mjs';

await openAccounts();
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
