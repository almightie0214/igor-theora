import assert from 'node:assert/strict';
import {boot,run,flush,move,$,document,response,counts,rows,storage,context,location} from './console_dom_fixture.mjs';

// One action name has one handler; a second registration is a programming error, not a silent override.
assert.throws(()=>run("onAction('fixture-action',()=>{});onAction('fixture-action',()=>{})"),/already registered/);
await move('/tasks');
assert.equal(run("actions.has('fixture-action')"),true);
{
 // A screen is one registration: its title, header tools, draw and intercepted addresses.
 run(`onScreen('fixture',{title:'시험 화면',pageTools:true,summary:false,counts:false,search:false,
  match:path=>path==='/fixture',paths:['/fixture'],draw(){$('content').textContent='등록 화면 그리기';}})`);
 assert.throws(()=>run("onScreen('fixture',{title:'다른 화면'})"),/already registered/);
 const link=document.createElement('a');link.setAttribute('href','/fixture');link.textContent='등록 화면';$('content').append(link);
 link.click();await flush();
 assert.equal(location.pathname,'/fixture');
 assert.equal($('title').textContent,'시험 화면');
 assert.equal($('page-tools').hidden,false);
 assert.equal($('page-summary').hidden,true);
 assert.equal($('search').hidden,true);
 assert.match($('content').textContent,/등록 화면 그리기/);
 assert.equal(run('screen'),'fixture');
 run("screens.splice(screens.findIndex(item=>item.name==='fixture'),1)");
 await move('/tasks');
 assert.equal($('title').textContent,'Task 보드');
}
// A stored quota choice survives boot: the module default cannot overwrite the restored value.
storage.set('quota','claude');boot('http://fixture.invalid/tasks');await flush();
assert.equal(run('state.quota'),'claude');
storage.delete('quota');storage.set('quota','codex');boot('http://fixture.invalid/tasks');await flush();
assert.equal(run('state.quota'),'codex');
// A screen registration draws only its own data: the done screen's browse state stays the
// done response (view/rows), never a board rebuild with tasks/graph_sources.
await move('/done?view=tasks');await flush();
const doneFetch=context.fetch;let releaseDone=null;
context.fetch=async(path,options)=>new URL(path,location).pathname==='/api/project-done'
 ?new Promise(resolve=>{releaseDone=()=>resolve(doneFetch(path,options));}):doneFetch(path,options);
run('state.browse=null');
const doneRepaint=run('view(state.serial)');
await flush();
assert.equal(typeof releaseDone,'function');
assert.equal(run('state.browse'),null,'the done draw rebuilt the board before its own read');
releaseDone();await doneRepaint;await flush();
context.fetch=doneFetch;
assert.equal(run('state.browse.view'),'tasks');
assert.equal(run('state.browse.tasks'),undefined,'the done screen rebuilt the board into its browse state');
console.log('PASS registry: one action name per handler, one registration per screen (title/tools/draw/intercepted link), done draw keeps its own data, stored quota survives boot defaults');
console.log(`Environment: ${process.version} ${process.platform}/${process.arch}; shipped console.js/views.js/graph.js/index.html; isolated API fixture, no operational DB/config/accounts or port; layout NOT tested`);
