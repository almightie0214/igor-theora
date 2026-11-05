// Reuse the existing isolated project DOM/API, but execute shipped controller handlers.
import assert from 'node:assert/strict';
import {document,run,flush,dispatch,move,rows,goals,projects,requests,V,push,back,mediaChange} from './console_dom_fixture.mjs';
import * as F from './console_dom_fixture.mjs';
assert.equal(globalThis.ELK,undefined,'status boot must not install ELK');
assert.equal(F.elkScripts.length,0,'status boot must not append ELK');
assert.equal(document.querySelectorAll('script[src="/static/elk.bundled.js"]').length,0);
F.setAutomaticELK(false);
const base={...rows[0]},goalBase={...goals[0]};
rows.splice(0);goals.splice(0);
for(const project of ['A','B']){
 for(const [id,links,goal] of [['a',[],'g'],['b',['a'],'g'],['c',['a'],'g'],['d',['b'],'g'],['ref',['g/a'],'h']])rows.push({...base,project,project_name:project,goal,id,seq:id.charCodeAt(0),title:project+' '+goal+'/'+id,goal_title:goal,status:'pending',links,waits:id==='c'?['a']:[]});
 for(const id of ['g','h'])goals.push({...goalBase,project,project_name:project,id,title:project+' '+id,status:'open'});
}
await push();
const firstGraph=run('navigate("/tasks?view=graph")');await flush(false);
assert.equal(F.elkScripts.length,1,'concurrent Goal layouts share one script read');
assert.equal(new URL(F.elkScripts[0].src).pathname,'/static/elk.bundled.js');
assert.equal(new URL(F.elkScripts[0].src).search,'?v=fixture-page','ELK inherits the graph module version');
assert.equal(document.querySelector('.graph-node'),null,'layout waits for the script load');
const graphCache=run('state.graphCache'),topologies=[...graphCache].map(([id,entry])=>[id,entry.topology]);
F.completeELK(F.elkScripts[0],false);await firstGraph;
assert.match(document.getElementById('toasts').textContent,/ELK local asset unavailable/);
assert.equal(graphCache.size,0,'failed layout promises must not survive');
const retryGraph=run('view(++state.serial)');await flush(false);
assert.equal(run('state.graphCache'),graphCache,'retry uses the same graph cache');
assert.deepEqual([...graphCache].map(([id,entry])=>[id,entry.topology]),topologies,'retry uses the same topology');
assert.equal(F.elkScripts.length,2,'same graph retries a failed script read');
F.completeELK(F.elkScripts[1]);await retryGraph;await flush();
assert.ok(document.querySelector('.graph-node'),'load completion draws the graph');
await run('view(++state.serial)');await flush();
assert.equal(F.elkScripts.length,2,'redraw does not read ELK again');
F.setAutomaticELK(true);
console.log('PASS status boot without ELK; concurrent graph layouts share versioned script load, failure shows error, same-cache/topology retry succeeds and redraw reuses ELK');
const group=id=>document.querySelector(`[data-graph-goal="${id}"]`);
const node=(g,id)=>group(g).querySelector(`[data-task="${id}"]`);
const overlay=g=>group(g).querySelector('.graph-overlay');
const sources=g=>overlay(g).children.map(e=>e.getAttribute('d'));
const originals=g=>group(g).querySelectorAll('[data-edge-source]');
const originalsBefore=originals('A/g').map(e=>({...e.attrs}));
const assertPick=(g,id)=>{
 assert.equal(node(g,id).getAttribute('aria-pressed'),'true');
 assert.deepEqual(document.querySelectorAll('.graph-node.selected'),[node(g,id)],'only the pressed node has the selection ring');
 const paths=originals(g).filter(e=>(e.dataset.edgeSource===id || e.dataset.edgeTarget===id));
 assert.deepEqual(sources(g),paths.map(e=>e.getAttribute('d')),'only incident bodies and tips copied');
 for(const [i,e] of overlay(g).children.entries()){
  assert.ok(e.classList.contains('graph-highlight'));assert.equal(e.hasAttribute('marker-end'),paths[i].hasAttribute('marker-end'));
  assert.equal(e.classList.contains('wait'),paths[i].classList.contains('wait'));
  assert.equal(e.classList.contains('cross'),paths[i].classList.contains('cross')&&!paths[i].classList.contains('tip'));
  if(e.hasAttribute('marker-end'))assert.equal(e.getAttribute('marker-end'),`url(#${overlay(g).dataset.marker})`);
 }
 const svg=overlay(g).parent,layerIndex=svg.children.indexOf(overlay(g));
 assert.ok(svg.children.filter(e=>e.hasAttribute('data-edge-source')).every(e=>svg.children.indexOf(e)<layerIndex),'overlay above every original including shared lines');
 assert.ok(svg.children.filter(e=>e.tag==='foreignObject').every(e=>svg.children.indexOf(e)>layerIndex),'overlay below cards');
};
node('A/g','A/g/a').click();await flush();assertPick('A/g','A/g/a');
assert.equal(run('state.selected'),'A/g/a');assert.ok(requests.some(p=>p.startsWith('/api/task/g/a?project=A')));
assert.equal(sources('A/h').length,0);assert.equal(sources('B/g').length,0);assert.equal(sources('B/h').length,0);
mediaChange('(width < 689px)',true);
{
 const title=group('A/g').querySelector('.graph-label .clip');
 title.click();assert.equal(title.getAttribute('aria-expanded'),'true');assertPick('A/g','A/g/a');
 title.click();assert.equal(title.getAttribute('aria-expanded'),'false');assertPick('A/g','A/g/a');
 for(const key of ['Enter',' ']) {
  dispatch('keydown',{target:title,key,stopPropagation(){},preventDefault(){}});
  assert.equal(title.getAttribute('aria-expanded'),String(key==='Enter'));assertPick('A/g','A/g/a');
 }
 group('A/g').querySelector('.graph-scroll').click();assert.equal(run('state.graphPick'),null);
 dispatch('keydown',{target:node('A/g','A/g/a'),key:' '});assertPick('A/g','A/g/a');
}
mediaChange('(width < 689px)',false);
console.log('PASS phone Goal label click/Enter/Space toggles full reading without clearing selection; blank still clears');
assert.ok(originals('A/g').some(e=>e.dataset.edgeSource==='A/g/b'),'fixture has indirect output that must not be copied');
node('A/g','A/g/a').click();await flush();assert.equal(sources('A/g').length,0);assert.equal(document.querySelectorAll('.graph-node.selected').length,0);assert.equal(run('state.selected'),'');
assert.equal(document.getElementById('detail').hidden,true);assert.equal(run('state.graphPick'),null);assert.ok(document.querySelectorAll('.graph-node').every(n=>n.getAttribute('aria-pressed')==='false'));assert.equal(run('location.pathname'),'/tasks');
node('A/g','A/g/a').click();node('A/g','A/g/b').click();await flush();assertPick('A/g','A/g/b');
dispatch('keydown',{target:node('A/g','A/g/b'),key:'Enter'});await flush();assert.equal(sources('A/g').length,0);assert.equal(run('state.selected'),'');assert.equal(document.getElementById('detail').hidden,true);assert.equal(document.querySelectorAll('.graph-node.selected').length,0);
dispatch('keydown',{target:node('A/g','A/g/b'),key:'Enter'});await flush();assert.equal(run('state.selected'),'A/g/b');assert.equal(document.getElementById('detail').hidden,false);assertPick('A/g','A/g/b');
dispatch('keydown',{target:node('A/g','A/g/a'),key:' '});assertPick('A/g','A/g/a');assert.equal(run('state.selected'),'A/g/b');assert.equal(document.getElementById('detail').hidden,false);
dispatch('keydown',{target:node('A/g','A/g/a'),key:'Escape'});assert.equal(sources('A/g').length,0);
node('A/g','A/g/a').click();group('A/g').querySelector('.graph-scroll').click();assert.equal(sources('A/g').length,0);
node('A/g','A/g/d').click();await flush();assertPick('A/g','A/g/d');assert.equal(sources('A/g').length,2,'leaf highlights its incoming body and tip');
node('A/h','A/g/a').click();await flush();assertPick('A/h','A/g/a');assert.equal(sources('A/g').length,0,'same reference Task isolated by display Goal');
node('B/g','B/g/a').click();await flush();assertPick('B/g','B/g/a');assert.equal(sources('A/h').length,0);assert.equal(run('state.selected'),'B/g/a');
document.getElementById('close-detail').onclick();await flush();
assert.equal(document.getElementById('detail').hidden,true);assert.equal(run('state.selected'),'');
assertPick('B/g','B/g/a');assert.equal(document.activeElement.dataset.task,'B/g/a','the returned graph lost its node focus');
assert.equal(run('state.graphPick').task,'B/g/a');
const closedA=group('A/g').querySelector('.graph-scroll'), closedB=group('B/g').querySelector('.graph-scroll');
closedA.scrollLeft=41;closedB.scrollLeft=87;node('B/g','B/g/a').focus();
node('B/g','B/g/b').click();await flush();assert.equal(run('state.selected'),'B/g/b');
document.getElementById('close-detail').onclick();await flush();
assert.equal(group('A/g').querySelector('.graph-scroll'),closedA,'the returned graph rebuilt its boxes');
assert.equal(closedA.scrollLeft,41,'the returned graph lost one box position');assert.equal(closedB.scrollLeft,87);
group('A/g').querySelector('.graph-scroll').scrollLeft=41;group('B/g').querySelector('.graph-scroll').scrollLeft=87;
node('B/g','B/g/a').click();await flush();assert.equal(run('state.selected'),'B/g/a');
await back(-1);await flush();
assert.ok(group('B/g'),'browser back left the graph');
assert.equal(group('A/g').querySelector('.graph-scroll').scrollLeft,41,'browser back lost a graph box position');
assert.equal(group('B/g').querySelector('.graph-scroll').scrollLeft,87,'browser back lost another graph box position');
assert.equal(document.activeElement.dataset.task,'B/g/a','browser back lost the node focus');
assert.deepEqual(originals('A/g').map(e=>({...e.attrs})),originalsBefore,'original paths and markers untouched');
{
 group('A/g').querySelector('.graph-scroll').scrollLeft=41;group('B/g').querySelector('.graph-scroll').scrollLeft=87;
 node('B/g','B/g/a').click();await flush();assert.equal(run('state.selected'),'B/g/a');
 for(const t of rows)if(t.goal==='g')t.status='done';
 goals.find(g=>g.project==='A'&&g.id==='g').status='closed';
 await F.push();
 await back(-1);await flush();
 assert.equal(group('A/g'),null,'the closed Goal kept its graph');assert.ok(group('B/g'));
 assert.equal(group('B/g').querySelector('.graph-scroll').scrollLeft,87,'a surviving graph box took a gone Goal reading position');
 for(const t of rows)if(t.goal==='g')t.status='pending';
 goals.find(g=>g.project==='A'&&g.id==='g').status='open';
 await F.push();await move('/tasks?view=graph');await flush();
 assert.ok(group('A/g')&&group('B/g'));
}
{
 group('A/g').querySelector('.graph-scroll').scrollLeft=11;group('A/h').querySelector('.graph-scroll').scrollLeft=22;
 const reference=node('A/h','A/g/a');assert.ok(reference,'the reference node is missing');
 reference.click();await flush();assert.equal(run('state.selected'),'A/g/a');
 await back(-1);await flush();
 assert.equal(document.activeElement.dataset.task,'A/g/a');
 assert.equal(document.activeElement.closest('[data-graph-goal]').dataset.graphGoal,'A/h','the return went to the same Task in another display Goal');
 assert.equal(run('state.graphPick').goal,'A/h');
 assert.equal(group('A/g').querySelector('.graph-scroll').scrollLeft,11);assert.equal(group('A/h').querySelector('.graph-scroll').scrollLeft,22);
 console.log('PASS graph return identity: a Goal that finished mid-reading gives no reading position to a survivor, and a reference node returns to its own display Goal');
}
const scrollA=group('A/g').querySelector('.graph-scroll'),scrollB=group('B/g').querySelector('.graph-scroll');
scrollA.scrollLeft=41;scrollB.scrollLeft=87;node('B/g','B/g/a').focus();
dispatch('keydown',{target:node('B/g','B/g/a'),key:' '});assertPick('B/g','B/g/a');
const oldRoot=group('B/g');await push();await run('view(++state.serial)');assert.equal(group('B/g'),oldRoot,'identical HTML retains DOM identity');assertPick('B/g','B/g/a');
for(const t of rows)if(t.project==='B') {t.status='done';t.title='Fresh '+t.title;}
await push();await run('view(++state.serial)');assert.notEqual(group('B/g'),oldRoot);assertPick('B/g','B/g/a');
assert.equal(group('A/g').querySelector('.graph-scroll').scrollLeft,41);assert.equal(group('B/g').querySelector('.graph-scroll').scrollLeft,87);
assert.equal(document.activeElement.dataset.task,'B/g/a');assert.equal(document.activeElement.closest('[data-graph-goal]').dataset.graphGoal,'B/g');assert.equal(document.activeElement.focusOptions.preventScroll,true);
assert.ok(originals('B/g').filter(e=>!e.classList.contains('wait')).every(e=>e.classList.contains('done')),'fresh state colors, stable geometry');
await move('/tasks?view=graph&project=A');assert.equal(run('state.graphPick'),null);assert.deepEqual([...run('state.graphCache.keys()')].sort(),['A/g','A/h']);
console.log('PASS shipped controller selection: incident bodies/tips, waits, layer ordering, project/display-Goal isolation, click/toggle/switch/Enter/Space/Esc/blank/leaf, detail, unchanged DOM, fresh state, focus and independent scroll');

// Delay completed *real* ELK/view results, not invented geometry or markup.
const real=V.boardGraph,jobs=[],waiters=[];
const waitJobs=count=>jobs.length>=count?Promise.resolve():new Promise((resolve,reject)=>{
 const timer=setTimeout(()=>reject(new Error('layout completion not observed: '+count)),30000);
 waiters.push(()=>{if(jobs.length>=count){clearTimeout(timer);resolve();}});
});
V.boardGraph=async(...args)=>{
 const html=await real(...args);
 return new Promise((resolve,reject)=>{jobs.push({html,resolve:()=>resolve(html),reject});for(const wake of waiters)wake();});
};
try {
 const first=move('/tasks?view=graph&project=A');await waitJobs(1);assert.equal(jobs.length,1);
 const second=move('/tasks?view=graph&project=B');await waitJobs(2);assert.equal(jobs.length,2);
 jobs[1].resolve();await second;assert.ok(group('B/g'));assert.equal(group('A/g'),null);
 jobs[0].resolve();await first;assert.ok(group('B/g'));assert.equal(group('A/g'),null,'older project result discarded');
 const third=run('view(++state.serial)');await waitJobs(3);assert.equal(jobs.length,3);
 rows.find(t=>t.project==='B'&&t.id==='a').title='Latest generation';
 run('sourceViews.get("B").graph_tasks.find(t=>t.id==="a").title="Latest generation"');const fourth=run('view(++state.serial)');await waitJobs(4);assert.equal(jobs.length,4);
 jobs[3].resolve();await fourth;assert.ok(group('B/g').textContent.includes('Latest generation'));
 jobs[2].reject(new Error('late calculation failure'));await third;assert.ok(!document.getElementById('toasts').textContent.includes('late calculation failure'));
 assert.ok(group('B/g').textContent.includes('Latest generation'),'late failure cannot clear latest graph');
 const fifth=run('view(++state.serial)');await waitJobs(5);assert.equal(jobs.length,5);
 await move('/tasks?view=status&project=A');jobs[4].resolve();await fifth;assert.equal(document.getElementById('board-graph'),null);
 assert.equal(run('state.graphCache.size'),0,'leaving graph releases geometry');
 const failed=move('/tasks?view=graph&project=A');await waitJobs(6);assert.equal(jobs.length,6);jobs[5].reject(new Error('current ELK failure'));await failed;
 assert.ok(document.getElementById('toasts').querySelectorAll('[role="alert"]').some(n=>n.textContent.includes('current ELK failure')));
}finally{V.boardGraph=real;}
console.log(`PASS async reversal, same-root generation race, late failure, view/root guard, visible failure, bounded cache; ${process.version} ${process.platform}/${process.arch}; no operational resources`);

