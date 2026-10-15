// Run by TestConsoleProjectViews; operator may also run node --test on this file.
// No packages, DOM stubs, or copied layout algorithm. Load the shipped ESM bytes
// via data URLs so this also works without a package.json / on older Node ESM.
import assert from 'node:assert/strict';
import test from 'node:test';
import {readFile} from 'node:fs/promises';
const asset = name => readFile(new URL('./console/'+name,import.meta.url),'utf8');
const moduleURL = source => 'data:text/javascript;base64,'+Buffer.from(source).toString('base64');
const geometryURL=moduleURL(await asset('graph.js'));
const {graphLayout,graphRoutes,card}=await import(geometryURL);
const {boardGraph,graphNodes,graphGroups}=await import(moduleURL((await asset('views.js')).replace("'./graph.js'",JSON.stringify(geometryURL))));
function checkProjectGraphs() {
 const projects=['A','B','A-42'];
 const groups=projects.map(project=>({project,project_name:'Project '+project,goals:goals.map(g=>({...g,project,project_name:'Project '+project})),nodes:[
  task('a',0,1,[],{project,status:'done'}),task('b',1,2,['a','h/x'],{project}),task('x',0,3,[],{project,goal:'h'})
 ]}));
 const markup=groups.map(s=>boardGraph(graphNodes(s.nodes,'g','b'),s.goals,'b','g')).join('');
 const sections=[...markup.matchAll(/data-graph-goal="([^"]*)"/g)].map(m=>m[1]);
 assert.deepEqual(sections,projects.map(p=>p+'/g'));
 const ids=[...markup.matchAll(/<marker id="([^"]+)"/g)].map(m=>m[1]);assert.equal(ids.length,9);assert.equal(new Set(ids).size,9);
 for(const source of groups) {
  const selected=graphNodes(source.nodes,'g','b'), group=graphGroups(selected,source.goals,'b','g')[0];
  assert.deepEqual(new Set(group.rows.map(t=>t.project)),new Set([source.project]));
  const layout=graphLayout(group.rows,[group.g],true), routes=graphRoutes(layout.positions);
  assert.equal(routes.length,2,'same-project own and cross-Goal dependencies both stay connected');
  for(const e of routes)assert.equal(e.source.t.project,e.target.t.project);
  const html=boardGraph(selected,source.goals,'b','g');
  assert.ok(html.includes('Project '+source.project));
  assert.deepEqual(new Set([...html.matchAll(/data-task="([^"]+)"/g)].map(m=>m[1])),new Set([source.project+'/g/a',source.project+'/g/b',source.project+'/h/x']));
  assert.deepEqual(coords(layout),coords(graphLayout(graphGroups(selected.map(t=>({...t,status:'running'})),source.goals,'b','g')[0].rows,[group.g],true)));
 }
}
const css=await asset('console.css');
const task=(id,depth,seq,links=[],extra={})=>({goal:'g',id,title:id,spec:'',depth,seq,links,status:'pending',...extra});
const goals=[{id:'g',seq:1,title:'Main',status:'open'},{id:'h',seq:2,title:'Other',status:'done'}];
export const scenarios={
 chain:[task('a',0,1),task('b',1,2,['a']),task('c',2,3,['b'])],
 offsetChain:[task('idle',0,1),task('a',0,2),task('b',1,3,['a']),task('c',2,4,['b'])],
 branch:[task('a',0,1),task('b',0,2),task('c',1,3,['b']),task('d',1,4,['a']),task('e',2,5,['c','d'])],
 long:[task('a',0,1),task('b',1,2,['a']),task('c',2,3,['a','b']),task('d',3,4,['a','c'])],
 denseLong:[task('a',0,1),task('b',1,2,['a']),task('c',2,3,['a','b']),task('d',3,4,['a','c']),task('e',4,5,['a','d']),task('f',5,6,['a','e'])],
 mixed:[task('a',0,1,[],{waits:['b','c','absent']}),task('b',0,2),task('c',2,3,['a','missing','h/x']),task('x',0,4,[],{goal:'h'}),task('y',1,5,['x'],{goal:'h'})]
};
// Operator fixture: render scrollHTML inside #board-graph using the shipped CSS,
// or supply these rows/goals as a snapshot to the real console graph view.
// At desktop and 390px, in light/dark: compare each .graph-scroll's scrollWidth
// and clientWidth, set the first two scrollLeft to different offsets, confirm the
// short Goal/title/document do not move. Focus the long-b reference to long-a/a2,
// select it (all copies highlight), then publish scrollChanged. Each scrollLeft
// and that exact display-Goal+Task focus must remain. Republishing identical
// rows must retain DOM identity. Check click/Enter opens the original Task.
// Record main hash, observations and captures under the design's evidence path.
const chain=(goal,count)=>Array.from({length:count},(_,i)=>task('a'+i,i+1,i+1,i?['a'+(i-1)]:[],{goal,goal_seq:goal==='long-a'?10:11}));
export const scrollFixture={
 goals:[{id:'long-a',seq:10,title:'Long A',status:'open'},{id:'long-b',seq:11,title:'Long B',status:'open'},{id:'short',seq:12,title:'Short',status:'open'},{id:'finished',seq:13,title:'Finished source',status:'done'}],
 nodes:[...chain('long-a',8),...chain('long-b',6),task('only',40,1,[],{goal:'short'}),task('ref',0,1,['missing/ancestor'],{goal:'finished',status:'done'})]
};
scrollFixture.nodes[0].links=['finished/ref'];
scrollFixture.nodes[1].waits=['finished/ref','missing/task'];
scrollFixture.nodes[8].links=['long-a/a2'];
scrollFixture.nodes[9].waits=['long-a/a2'];
export const scrollChanged=scrollFixture.nodes.map(t=>({...t,status:t.goal==='finished'?'done':'running'}));
export const scrollHTML=boardGraph(scrollFixture.nodes,scrollFixture.goals);
const key=t=>t.goal+'/'+t.id;
const coords=layout=>[...layout.positions].map(([id,p])=>[id,p.x,p.y]);
const decode=d=>[...d.matchAll(/[ML] ([\d.e+-]+) ([\d.e+-]+)/g)].map(m=>[Number(m[1]),Number(m[2])]);

// Independent segment/rectangle intersection, applied to the *computed* path
// (including endpoints' own cards) rather than inspecting implementation text.
function enters(a,b,p) {
 if(a[1]===b[1])return a[1]>p.y && a[1]<p.y+52 && Math.max(a[0],b[0])>p.x && Math.min(a[0],b[0])<p.x+180;
 assert.equal(a[0],b[0],'route segment is neither horizontal nor vertical');
 return a[0]>p.x && a[0]<p.x+180 && Math.max(a[1],b[1])>p.y && Math.min(a[1],b[1])<p.y+52;
}
const localLayout=nodes=>graphLayout(graphGroups(nodes,goals)[0].rows,[goals[0]],true);
function checkGeometry(nodes) {
 const layout=localLayout(nodes), routes=graphRoutes(layout.positions);
 const cards=[...layout.positions.values()];
 for(let i=0;i<cards.length;i++)for(let j=i+1;j<cards.length;j++) {
  const a=cards[i], b=cards[j];
  assert.ok(a.x+180<=b.x || b.x+180<=a.x || a.y+52<=b.y || b.y+52<=a.y,'cards overlap');
 }
 const html=boardGraph(nodes,goals);
 const svg=html.match(/<svg width="([\d.]+)" height="([\d.]+)"/);
 assert.ok(svg);
 const paths=[...html.matchAll(/<path class="(graph-edge[^\"]*)" d="([^\"]*)"([^>]*)>/g)];
 let index=0;
 for(const e of routes) {
  const body=paths[index++];
  assert.deepEqual(decode(body[2]),e.points,'renderer must consume the actual route');
  const points=decode(body[2]);
  for(let i=1;i<points.length;i++)for(const p of layout.positions.values())assert.ok(!enters(points[i-1],points[i],p),`${key(e.source.t)} -> ${key(e.target.t)} enters ${key(p.t)}`);
  for(const [x,y] of points)assert.ok(x>=0 && y>=0 && x+8<=Number(svg[1]) && y+8<=Number(svg[2]),'route clipped by SVG');
  assert.equal(points[0][0],e.source.x+180);
  assert.ok(points[0][1]>e.source.y && points[0][1]<e.source.y+52);
  const end=points.at(-1), previous=points.at(-2);
  assert.equal(end[0],e.target.x-3,'arrow tip outside target');
  assert.equal(end[1],previous[1],'final direction must be horizontal');
  assert.ok(end[0]>previous[0],'arrow must point into target, not away');
  if(e.wait) {
   assert.equal(body[1],'graph-edge wait');assert.ok(!body[3].includes('marker-end'));
  } else {
   const tip=paths[index++];
   assert.deepEqual(decode(tip[2]),[[end[0]-14,end[1]],end]);
   assert.ok(end[0]-previous[0]>=14,'solid tail must lie on final approach');
   assert.ok(tip[1].endsWith(' tip'));
   assert.ok(tip[3].includes(`marker-end="url(#graph-arrow-0-${e.tone})"`));
   assert.ok(!body[3].includes('marker-end'));
  }
 }
 assert.equal(index,paths.length,'unexpected edge or missing-reference output');
 for(const p of layout.positions.values())assert.ok(html.includes(`x="${p.x}" y="${p.y}" width="180" height="52"`),'rendered card uses computed coordinates');
 return {layout,routes,html};
}

for(const [name,nodes] of Object.entries(scenarios))test(name+' computed and rendered routes avoid every card',()=>{
 const {layout,routes}=checkGeometry(nodes);
 const changed=nodes.map(t=>({...t,status:t.seq%2?'done':'running'}));
 assert.deepEqual(coords(localLayout(changed)),coords(layout),'status must not move cards');
 assert.deepEqual(graphRoutes(localLayout(changed).positions).map(e=>e.points),routes.map(e=>e.points),'status must not move edges');
 assert.deepEqual(coords(localLayout([...nodes].reverse())),coords(layout),'input ordering must not change layout');
});

test('simple chain is horizontal without detours',()=>{
 const {layout,routes}=checkGeometry(scenarios.chain);
 assert.equal(new Set([...layout.positions.values()].map(p=>p.y)).size,1);
 for(const e of routes)assert.equal(e.points.length,2);
 const offset=checkGeometry(scenarios.offsetChain);
 assert.equal(new Set(['a','b','c'].map(id=>offset.layout.positions.get('g/'+id).y)).size,1,'unrelated root must not pull the chain to another row');
 for(const e of offset.routes)assert.equal(e.points.length,2);
});

test('branch ordering reduces the seq-order inversion before routing',()=>{
 const {layout}=checkGeometry(scenarios.branch), p=id=>layout.positions.get('g/'+id);
 const crosses=(a,b,c,d)=>(a-b)*(c-d)<0?1:0;
 const seqCross=crosses(0,1,1,0);
 const actual=crosses(p('a').y,p('b').y,p('d').y,p('c').y);
 assert.equal(seqCross,1);assert.ok(actual<seqCross,'connected rows should remove the inversion');
 const merge=layout.positions.get('g/e');
 assert.ok(merge.y>=Math.min(p('c').y,p('d').y) && merge.y<=Math.max(p('c').y,p('d').y));
});

test('long edge really encounters an intervening card and takes a short local gap',()=>{
 const {layout,routes}=checkGeometry(scenarios.long);
 const e=routes.find(e=>e.source.t.id==='a' && e.target.t.id==='c');
 const straightStart=[e.source.x+180,e.source.y+26], straightEnd=[e.target.x-3,e.source.y+26];
 assert.ok([...layout.positions.values()].some(p=>enters(straightStart,straightEnd,p)),'fixture must obstruct a naive direct route');
 assert.ok(e.points.length>2);
 const low=Math.min(e.source.y,e.target.y)-12, high=Math.max(e.source.y,e.target.y)+64;
 assert.ok(e.points.every(p=>p[1]>=low && p[1]<=high),'must not route around the whole graph perimeter');
});

test('long connections use separate channels and target ports',()=>{
 const {routes}=checkGeometry(scenarios.long);
 const long=routes.filter(e=>e.target.x-e.source.x>card.column);
 assert.ok(long.length>=2);
 const segments=e=>e.points.slice(1).map((p,i)=>[e.points[i],p]);
 for(let i=0;i<long.length;i++)for(let j=i+1;j<long.length;j++) {
  for(const [a,b] of segments(long[i]))for(const [c,d] of segments(long[j])) {
   for(const axis of [0,1]) {
    const fixed=1-axis;
    if(a[fixed]!==b[fixed] || c[fixed]!==d[fixed] || a[fixed]!==c[fixed])continue;
    const overlap=Math.min(Math.max(a[axis],b[axis]),Math.max(c[axis],d[axis]))-Math.max(Math.min(a[axis],b[axis]),Math.min(c[axis],d[axis]));
    assert.ok(overlap<=8,'unrelated long edges appear merged');
   }
  }
 }
 const incoming=routes.filter(e=>e.target.t.id==='c');
 assert.equal(new Set(incoming.map(e=>e.points.at(-1)[1])).size,incoming.length);
});

test('dense long connections leave visible space between parallel SVG strokes',()=>{
 const {layout,routes}=checkGeometry(scenarios.denseLong);
 assert.equal(new Set([...layout.positions.values()].map(p=>p.y)).size,1,'fixture must keep the intervening cards on one row');
 const long=routes.filter(e=>e.source.t.id==='a' && e.target.x-e.source.x>card.column);
 assert.equal(long.length,4,'exercise four competing detours from the same source');
 const stroke=Number(css.match(/\.graph-edge\{[^}]*stroke-width:([\d.]+)/)[1]);
 assert.ok(stroke>0);
 // checkGeometry has already compared these coordinates to the rendered paths.
 const segments=long.map(e=>e.points.slice(1).map((p,i)=>[e.points[i],p]).filter(([a,b])=>a[1]===b[1]));
 let sameSide=0;
 const centre=long[0].source.y+26;
 for(let i=0;i<segments.length;i++)for(let j=i+1;j<segments.length;j++) {
  for(const [a,b] of segments[i])for(const [c,d] of segments[j]) {
   const overlap=Math.min(Math.max(a[0],b[0]),Math.max(c[0],d[0]))-Math.max(Math.min(a[0],b[0]),Math.min(c[0],d[0]));
   if(overlap<=32)continue; // Short shared port approaches are not long bodies.
   if((a[1]-centre)*(c[1]-centre)>0)sameSide++;
   const distance=Math.abs(a[1]-c[1]);
   assert.ok(distance>=4 && distance-stroke>=2,`parallel bodies overlap for ${overlap}px: centres ${distance}px apart with ${stroke}px strokes`);
  }
 }
 assert.ok(sameSide>0,'fixture must compare long overlapping projections on the same side of the row');
});

test('mixed edges include cross-Goal, same-column and backwards waits, and omit missing references',()=>{
 const {routes}=checkGeometry(scenarios.mixed);
 assert.equal(routes.length,4); // h/y is not recursively expanded from the h/x reference.
 assert.ok(routes.some(e=>e.cross && !e.wait));
 assert.ok(routes.some(e=>e.wait && e.source.x===e.target.x));
 assert.ok(routes.some(e=>e.wait && e.source.x>e.target.x));
});

test('only two done endpoints color both dependency body and head; wait never completes',()=>{
 for(const cross of [false,true])for(const a of ['done','pending','closed'])for(const b of ['done','ready','closed']) {
  const nodes=[task('a',0,1,[],{status:a,goal:cross?'h':'g'}),task('b',1,2,[cross?'h/a':'a'],{status:b,waits:[cross?'h/a':'a']})];
  const {routes,html}=checkGeometry(nodes), dep=routes.find(e=>!e.wait), wait=routes.find(e=>e.wait);
  const done=a==='done' && b==='done', tone=done?'done':cross?'cross':'normal';
  assert.equal(dep.done,done);assert.equal(dep.tone,tone);assert.equal(wait.done,false);
  const bodyClass=`graph-edge${cross?' cross':''}${done?' done':''}`;
  assert.ok(html.includes(`class="${bodyClass}"`));
  assert.ok(html.includes(`class="${bodyClass} tip"`));
  assert.ok(html.includes(`url(#graph-arrow-0-${tone})`));
 }
 for(const [selector,token] of [['.graph-edge','--muted'],['.graph-edge.cross','--accent'],['.graph-edge.done','--done'],['.graph-arrow','--muted'],['.graph-arrow.cross','--accent'],['.graph-arrow.done','--done']]) {
  const block=css.slice(css.indexOf(selector+'{')).split('}')[0];
  assert.ok(block.includes(`var(${token})`),selector+' must use matching theme token');
 }
 assert.match(css,/\.graph-edge\.cross\{[^}]*stroke-dasharray:5 4/);
 assert.match(css,/\.graph-edge\.tip\{stroke-dasharray:none\}/);
});

test('each Goal renders only its own width and direct, deduplicated reference cards',()=>{
 const {nodes,goals}=scrollFixture, groups=graphGroups(nodes,goals);
 assert.deepEqual(groups.map(p=>p.g.id),['long-a','long-b','short']);
 const sections=[...scrollHTML.matchAll(/<section class="graph-goal" data-graph-goal="([^"]*)">(.*?)<\/section>/g)];
 assert.equal(sections.length,3);
 const widths=sections.map(section=>Number(section[2].match(/<svg width="([\d.]+)"/)[1]));
 assert.ok(widths[0]>1500 && widths[1]>1000);
 assert.ok(widths[2]<300,'short Goal must not inherit global depth or long Goal width');
 for(const [i,section] of sections.entries()) {
  assert.ok(section[2].indexOf('class="graph-label"')<section[2].indexOf('class="graph-scroll"'),'title outside scrolling region');
  assert.ok(section[2].includes(`data-graph-scroll="${section[1]}"`));
  const keys=[...section[2].matchAll(/data-task="([^"]*)"/g)].map(m=>m[1]);
  assert.equal(new Set(keys).size,keys.length,'one copy of a Task per display Goal');
  assert.deepEqual(new Set(keys),new Set(groups[i].rows.map(key)));
  const layout=graphLayout(groups[i].rows,[groups[i].g],true);
  const paths=[...section[2].matchAll(/<path class="graph-edge[^\"]*" d="([^\"]*)"/g)];
  for(const path of paths) {
   const points=decode(path[1]);
   for(let j=1;j<points.length;j++)for(const p of layout.positions.values())assert.ok(!enters(points[j-1],points[j],p));
  }
 }
 assert.match(sections[0][2],/G-13 · T-1/);
 assert.match(sections[0][2],/Finished source · ref/);
 assert.match(sections[1][2],/G-10 · T-3/);
 assert.match(sections[1][2],/Long A · a2/);
 assert.ok(!sections[1][2].includes('data-task="long-a/a1"'),'reference prerequisites must not expand');
 assert.ok(!scrollHTML.includes('data-task="missing/'));
 const ids=[...scrollHTML.matchAll(/<marker id="([^"]+)"/g)].map(m=>m[1]);
 assert.equal(ids.length,9);assert.equal(new Set(ids).size,9);
 for(const m of scrollHTML.matchAll(/marker-end="url\(#([^)]*)\)"/g))assert.ok(ids.includes(m[1]));
 const changed=graphGroups(scrollChanged,goals);
 for(let i=0;i<groups.length;i++)assert.deepEqual(coords(graphLayout(changed[i].rows,[groups[i].g],true)),coords(graphLayout(groups[i].rows,[groups[i].g],true)),'status-only refresh keeps all local coordinates');
 assert.equal(boardGraph(nodes,goals),scrollHTML,'unchanged snapshot produces identical HTML');
});

test('Goal filter and search retain references without creating external or finished sections',()=>{
 const {nodes,goals}=scrollFixture;
 const filtered=boardGraph(graphNodes(nodes,'long-b','a4'),goals,'a4','long-b');
 assert.equal((filtered.match(/<section /g)||[]).length,1);
 assert.ok(filtered.includes('data-graph-goal="long-b"'));
 assert.ok(filtered.includes('data-task="long-a/a2"'));
 assert.ok(!filtered.includes('data-graph-goal="long-a"'));
 assert.ok(!filtered.includes('data-graph-goal="finished"'));
 const done=boardGraph(graphNodes(nodes,'long-a','a0'),goals,'a0','long-a');
 assert.ok(done.includes('data-task="finished/ref"'));
 assert.ok(!done.includes('data-graph-goal="finished"'));
 assert.ok(boardGraph(graphNodes(nodes,'','ref'),goals,'ref').includes('일치하는 Task가 없습니다.'));
 const hostileGoal={id:'x"<&',seq:20,title:'<img onerror="bad"> & source',status:'open'};
 const hostile=task('x"<&',0,1,[],{goal:hostileGoal.id,title:'<script>bad</script>'});
 const escaped=boardGraph([hostile],[hostileGoal]);
 assert.ok(escaped.includes('data-graph-goal="x&quot;&lt;&amp;"'));
 assert.ok(!escaped.includes('<img') && !escaped.includes('<script>'));
});

test('SVG marker tip and neutral cards retain search, selection and focus',()=>{
 const html=boardGraph(scenarios.chain,goals,'b');
 assert.match(html,/refX="8" refY="4" orient="auto"/);
 assert.match(html,/class="graph-arrow normal" d="M 0 0 L 8 4 L 0 8 Z"/);
 assert.match(html,/class="graph-node match" data-task="g\/b" data-status="pending" tabindex="0" role="button"/);
 const base=css.slice(css.indexOf('.graph-node{')).split('}')[0];
 assert.ok(base.includes('border:1px solid var(--line)'));assert.ok(!base.includes('border-left'));
 assert.ok(!css.includes('.graph-node[data-status='));
 for(const selector of ['.graph-node.match{','.graph-node.selected{','.graph-node:focus-visible{'])assert.ok(css.includes(selector));
 const nodes=graphNodes(scenarios.mixed,'g','c');
 assert.ok(nodes.some(t=>t.goal==='h' && t.id==='x'),'direct external prerequisite stays visible in search');
 assert.ok(!nodes.some(t=>t.goal==='h' && t.id==='y'),'unrelated external task stays hidden');
 const selected=checkGeometry(nodes);
 assert.ok(selected.html.includes('data-task="h/x"'));
 assert.equal(graphNodes(scenarios.mixed,'g','not-found').length,0);
 assert.ok(boardGraph([],goals).includes('열린 Goal이 없습니다.'));
});
test('project-local rendering keeps same Goal/Task IDs, references and markers separate',checkProjectGraphs);
