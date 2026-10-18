// Reuse the existing isolated project DOM/API, but execute shipped controller handlers.
import assert from 'node:assert/strict';
import {document,run,flush,dispatch,move,rows,goals,projects,requests,V} from './console_project_route_test.mjs';
const base={...rows[0]},goalBase={...goals[0]};
rows.splice(0);goals.splice(0);
for(const project of ['A','B']){
 for(const [id,links,goal] of [['a',[],'g'],['b',['a'],'g'],['c',['a'],'g'],['d',['b'],'g'],['ref',['g/a'],'h']])rows.push({...base,project,project_name:project,goal,id,seq:id.charCodeAt(0),title:project+' '+goal+'/'+id,goal_title:goal,status:'pending',links,waits:id==='c'?['a']:[]});
 for(const id of ['g','h'])goals.push({...goalBase,project,project_name:project,id,title:project+' '+id,status:'open'});
}
await move('/tasks?view=graph');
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
assert.ok(originals('A/g').some(e=>e.dataset.edgeSource==='A/g/b'),'fixture has indirect output that must not be copied');
node('A/g','A/g/a').click();await flush();assert.equal(sources('A/g').length,0);assert.equal(document.querySelectorAll('.graph-node.selected').length,0);assert.equal(run('state.selected'),'A/g/a');
node('A/g','A/g/a').click();node('A/g','A/g/b').click();await flush();assertPick('A/g','A/g/b');
dispatch('keydown',{target:node('A/g','A/g/b'),key:'Enter'});await flush();assert.equal(sources('A/g').length,0);assert.equal(run('state.selected'),'A/g/b');
dispatch('keydown',{target:node('A/g','A/g/a'),key:' '});assertPick('A/g','A/g/a');
dispatch('keydown',{target:node('A/g','A/g/a'),key:'Escape'});assert.equal(sources('A/g').length,0);
node('A/g','A/g/a').click();group('A/g').querySelector('.graph-scroll').click();assert.equal(sources('A/g').length,0);
node('A/g','A/g/d').click();await flush();assertPick('A/g','A/g/d');assert.equal(sources('A/g').length,2,'leaf highlights its incoming body and tip');
node('A/h','A/g/a').click();await flush();assertPick('A/h','A/g/a');assert.equal(sources('A/g').length,0,'same reference Task isolated by display Goal');
node('B/g','B/g/a').click();await flush();assertPick('B/g','B/g/a');assert.equal(sources('A/h').length,0);assert.equal(run('state.selected'),'B/g/a');
assert.deepEqual(originals('A/g').map(e=>({...e.attrs})),originalsBefore,'original paths and markers untouched');
const scrollA=group('A/g').querySelector('.graph-scroll'),scrollB=group('B/g').querySelector('.graph-scroll');
scrollA.scrollLeft=41;scrollB.scrollLeft=87;node('B/g','B/g/a').focus();
const oldRoot=group('B/g');await run('view(++state.serial)');assert.equal(group('B/g'),oldRoot,'identical HTML retains DOM identity');assertPick('B/g','B/g/a');
for(const t of rows)if(t.project==='B') {t.status='done';t.title='Fresh '+t.title;}
await run('view(++state.serial)');assert.notEqual(group('B/g'),oldRoot);assertPick('B/g','B/g/a');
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
 const fourth=run('view(++state.serial)');await waitJobs(4);assert.equal(jobs.length,4);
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

// Operator: node cmd/theora/console_graph_interaction_test.mjs --serve
// Open the printed random localhost URL in an isolated browser profile.
if(process.argv.includes('--serve')){
 for(const project of ['A','B'])for(const [i,id] of ['e','f','x','y','z'].entries())rows.push({...rows.find(t=>t.project===project&&t.id==='d'),id,seq:200+i,title:project+' long '+id,links:[i?['e','f','x','y','z'][i-1]:'d']});
 const {createServer}=await import('node:http'),{readFile}=await import('node:fs/promises');
 const clients=new Set(),counts={ready:0,blocked:0,pending:rows.length,running:0,done:0};
 const server=createServer(async(req,res)=>{
  const url=new URL(req.url,'http://localhost'),path=url.pathname;
  const json=value=>{res.setHeader('Content-Type','application/json');res.end(JSON.stringify(value));};
  if(path==='/events'){res.writeHead(200,{'Content-Type':'text/event-stream'});res.write(': fixture\n\n');clients.add(res);req.on('close',()=>clients.delete(res));return;}
  if(path==='/fixture/update' && req.method==='POST'){
   if(url.searchParams.has('change'))for(const t of rows){t.status='done';t.title='Updated '+t.title;}
   for(const client of clients)client.write('event: changed\ndata: {}\n\n');json({ok:true});return;
  }
  if(req.method!=='GET'){res.writeHead(403);res.end('fixture has no operational writes');return;}
  const project=url.searchParams.get('project'),own=rows.filter(t=>!project||t.project===project);
  if(path==='/api/projects'){json({projects});return;}
  if(path==='/api/quotas' || path.startsWith('/api/log/')){json([]);return;}
  if(path==='/api/snapshot'){json({project:{name:'Isolated A',path:'/isolated/A'},engine:{state:'stopped',revision:'fixture',ui_revision:'fixture'},control:{mode:'stopped',scope:[]},counts,tasks:rows.filter(t=>t.project==='A'),graph_tasks:[],goals:goals.filter(g=>g.project==='A'),inbox:[]});return;}
  if(path==='/api/project-board'){json({projects,counts,goals:goals.filter(g=>!project||g.project===project),tasks:own.filter(t=>t.status!=='done'),goal_tasks:own,graph_sources:projects.filter(p=>!project||p.id===project).map(p=>({project:p.id,tasks:own.filter(t=>t.project===p.id&&t.status!=='done'),graph_tasks:own.filter(t=>t.project===p.id&&t.status==='done')}))});return;}
  if(path.startsWith('/api/task/')){json(rows.find(t=>t.project===project&&path==='/api/task/'+t.goal+'/'+t.id));return;}
  if(path.startsWith('/api/goal/')){json({...goals.find(g=>g.project===project&&path==='/api/goal/'+g.id),tasks:own});return;}
  let file,media='text/html; charset=utf-8';
  if(path==='/'){file='console_graph_fixture.html';}
  else if(path==='/tasks' || path.startsWith('/task/')){file='console/index.html';res.setHeader('Content-Security-Policy',"default-src 'self'");}
  else if(/^\/static\/(console\.js|views\.js|graph\.js|table\.js|design\.js|elk\.bundled\.js|console\.css|elk-license\.txt)$/.test(path)){
   file='console/'+path.slice(8);media=path.endsWith('.css')?'text/css':path.endsWith('.txt')?'text/plain':'text/javascript';
  }else{res.writeHead(404);res.end();return;}
  try{res.setHeader('Content-Type',media);res.end(await readFile(new URL(file,import.meta.url)));}catch(error){res.writeHead(500);res.end(error.message);}
 });
 server.listen(0,'127.0.0.1',()=>console.log('BROWSER FIXTURE http://127.0.0.1:'+server.address().port+'/ (only synthetic data, random port, read-only console)'));
}
