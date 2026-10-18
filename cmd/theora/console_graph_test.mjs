// Offline, actual fixed ELK bytes and shipped ESM. No copied placement/routing.
import assert from 'node:assert/strict';
import test from 'node:test';
import {readFile} from 'node:fs/promises';
import {createRequire} from 'node:module';
import {createHash} from 'node:crypto';
const asset=name=>readFile(new URL('./console/'+name,import.meta.url),'utf8');
const bundle=await readFile(new URL('./console/elk.bundled.js',import.meta.url));
assert.equal(bundle.length,1609707);
assert.equal(createHash('sha256').update(bundle).digest('hex'),'1222e44f953ce7746af23801e723708f8e6f436b8b377a6a5fc7552f34a307b3');
const ELK=createRequire(import.meta.url)('./console/elk.bundled.js');globalThis.ELK=ELK;
const url=text=>'data:text/javascript;base64,'+Buffer.from(text).toString('base64');
const geometryURL=url(await asset('graph.js'));
const {graphLayout,graphRoutes}=await import(geometryURL);
const {boardGraph,graphNodes,graphGroups}=await import(url((await asset('views.js')).replace("'./graph.js'",JSON.stringify(geometryURL)).replace("'./table.js'",JSON.stringify(url(await asset('table.js'))))));
const task=(id,links=[],extra={})=>({goal:'g',id:String(id),title:String(id),seq:Number(id)||String(id).charCodeAt(0),status:'pending',links:links.map(String),...extra});
const goals=[{id:'g',seq:1,title:'Main',status:'open'},{id:'h',seq:2,title:'Other',status:'done'}];
const chain=(count,extra={})=>Array.from({length:count},(_,i)=>task(i,i?[i-1]:[],extra));
const topology=(goal,first,last,refs)=>Array.from({length:last-first+1},(_,i)=>task(i+first,refs[i+first]||[],{goal}));
const approved={
 G176:topology('g',477,491,{477:['h/476'],478:[477],479:[478],480:[479],481:[480],482:[478],483:[477],484:[483],485:[481,484,482],486:[485],487:[485],488:[486,487],489:[488],490:[489],491:[490]}).concat(task(476,[],{goal:'h'})),
 G175:topology('g',467,476,Object.fromEntries(Array.from({length:9},(_,i)=>[i+468,[i+467]]))),
 G169:topology('g',440,459,{442:[441],443:[442],444:[443],445:[443],446:[445,444],447:[440,446],449:[448],451:[449,450,444],452:[451],453:[447,452],454:[453],455:[453],456:[453],457:[456],458:[457,454,455],459:[458]})
};
const scenarios={...approved,chain:chain(8),branch:[task('a'),task('b',['a']),task('c',['a']),task('d',['b','c'])],
 long:[task('a'),task('b',['a']),task('c',['a','b']),task('d',['a','c'])],
 dense:[task('a'),task('b',['a']),task('c',['a','b']),task('d',['a','c']),task('e',['a','d']),task('f',['a','e'])],
 full:[task('a'),task('b'),task('c',['a','b']),task('d',['a','b'])],
 partial:[task('a'),task('b'),task('c',['a','b']),task('d',['a'])],
 mixed:[task('a',[],{waits:['b','c','absent']}),task('b'),task('c',['a','missing','h/x']),task('x',[],{goal:'h'}),task('y',['x'],{goal:'h'})],
 sameLayer:[task('a',[],{depth:0,waits:['b']}),task('b',[],{depth:0})],
 reverse:[task('a',['b'],{depth:0}),task('b',[],{depth:9,waits:['c']}),task('c',[],{depth:2})]};
const key=t=>(t.project?t.project+'/':'')+t.goal+'/'+t.id;
const coords=l=>[...l.positions].map(([k,p])=>[k,p.x,p.y]);
const segments=e=>e.points.slice(1).map((p,i)=>[e.points[i],p]);
function overlap(a,b,c,d){
 for(const axis of [0,1]){const fixed=1-axis;
  if(a[fixed]===b[fixed] && c[fixed]===d[fixed] && a[fixed]===c[fixed] && Math.min(Math.max(a[axis],b[axis]),Math.max(c[axis],d[axis]))>Math.max(Math.min(a[axis],b[axis]),Math.min(c[axis],d[axis])))return true;
 }return false;
}
const shares=(e,f)=>segments(e).some(([a,b])=>segments(f).some(([c,d])=>overlap(a,b,c,d)));
function enters(a,b,p){
 if(a[1]===b[1])return a[1]>p.y && a[1]<p.y+96 && Math.max(a[0],b[0])>p.x && Math.min(a[0],b[0])<p.x+200;
 assert.equal(a[0],b[0]);return a[0]>p.x && a[0]<p.x+200 && Math.max(a[1],b[1])>p.y && Math.min(a[1],b[1])<p.y+96;
}
async function check(nodes,ownGoals=goals){
 const group=graphGroups(nodes,ownGoals)[0], cache=new Map();
 const layout=await graphLayout(group.rows,group.g,cache), routes=graphRoutes(layout), html=await boardGraph(nodes,ownGoals,'',cache);
 const cards=[...layout.positions.values()];
 const paths=[...html.matchAll(/<path class="(graph-edge[^"]*)" d="([^"]*)"([^>]*)>/g)];let path=0;
 const actualCount=group.rows.reduce((n,t)=>n+['links','waits'].reduce((n,k)=>n+(t[k]||[]).filter(id=>group.rows.some(s=>key(s)===(t.project?t.project+'/':'')+(id.includes('/')?id:t.goal+'/'+id))).length,0),0);
 assert.equal(routes.length,actualCount,'no invented or dropped relationship');
 const edgeY=layout.routes.flatMap(e=>e.points.map(p=>p[1]));
 assert.equal(Math.min(...cards.map(p=>p.y),...edgeY),16);assert.equal(Math.max(...cards.map(p=>p.y+96),...edgeY),layout.height-16);
 for(let i=0;i<cards.length;i++)for(let j=i+1;j<cards.length;j++){
  const a=cards[i],b=cards[j];assert.ok(a.x+200<=b.x || b.x+200<=a.x || a.y+96<=b.y || b.y+96<=a.y,'cards overlap');
 }
 for(const e of routes){
  const body=paths[path++];assert.equal(body[2],e.d,'renderer consumes computed path');assert.ok(body[3].includes(`data-edge-source="${key(e.source.t)}"`));assert.ok(body[3].includes(`data-edge-target="${key(e.target.t)}"`));
  assert.deepEqual(e.points[0],[e.source.x+200,e.source.y+48]);assert.deepEqual(e.points.at(-1),[e.target.x-3,e.target.y+48]);
  const end=e.points.at(-1),prev=e.points.at(-2);assert.equal(prev[1],end[1]);assert.ok(end[0]>prev[0]);
  for(const [a,b] of segments(e))for(const p of cards)assert.ok(!enters(a,b,p),`${key(e.source.t)} -> ${key(e.target.t)} enters ${key(p.t)}`);
  for(const [x,y] of e.points)assert.ok(x>=0 && y>=0 && x+8<=layout.width && y+8<=layout.height,'bounds');
  if(e.wait){assert.equal(body[1],'graph-edge wait');assert.ok(!body[3].includes('marker-end'));}
  else {const tip=paths[path++];assert.equal(tip[2],e.tail);assert.ok(tip[1].endsWith(' tip'));assert.ok(tip[3].includes(`-${e.tone})`));assert.ok(!body[3].includes('marker-end'));}
 }
 assert.equal(paths.length,path);
 for(let i=0;i<routes.length;i++)for(const f of routes.slice(i+1)){
  const e=routes[i];if(key(e.source.t)!==key(f.source.t) && key(e.target.t)!==key(f.target.t))assert.ok(!shares(e,f),'unrelated positive-length overlap');
 }
 for(const p of cards)assert.ok(html.includes(`x="${p.x}" y="${p.y}" width="200" height="96"`));
 const changed=group.rows.map(t=>({...t,status:'done',title:'Updated '+t.id,links:[...(t.links||[])].reverse()})).reverse();
 const again=await graphLayout(changed,group.g,cache);
 assert.deepEqual(coords(again),coords(layout));assert.deepEqual(graphRoutes(again).map(e=>e.points),routes.map(e=>e.points));
 const fresh=await graphLayout(changed,group.g);assert.deepEqual(coords(fresh),coords(layout));assert.deepEqual(graphRoutes(fresh).map(e=>e.points),routes.map(e=>e.points),'uncached permutation stable');
 return {layout,routes,html};
}
for(const [name,nodes] of Object.entries(scenarios))test(name+' actual ELK: central ports, no card/edge overlap, bounds and stable status/order',async()=>{await check(nodes);});
test('approved shared branches and merges are retained',async()=>{
 const {routes}=await check(approved.G169), edge=(s,t)=>routes.find(e=>e.source.t.id===String(s) && e.target.t.id===String(t));
 assert.ok(shares(edge(449,451),edge(450,451)),'single-target sources merge');
 for(const target of [455,456])assert.ok(shares(edge(453,454),edge(453,target)),'same-source trunk branches');
});
test('actual Promise geometry reused without stale state or HTML',async()=>{
 let calls=0;globalThis.ELK=class extends ELK{layout(input){calls++;return super.layout(input);}};
 try {
  const nodes=scenarios.full,cache=new Map(),first=graphLayout(nodes,goals[0],cache),second=graphLayout([...nodes].reverse(),goals[0],cache);
  await Promise.all([first,second]);assert.equal(calls,2,'2x2 must take the one permitted split-port calculation');const before=calls;
  const html=await boardGraph(nodes.map(t=>({...t,status:'done',title:'fresh'})),goals,'',cache);
  assert.equal(calls,before);assert.ok(html.includes('graph-edge done'));assert.ok(html.includes('fresh'));assert.ok(!html.includes('data-status="pending"'));
  assert.deepEqual(Object.keys(cache.values().next().value).sort(),['promise','topology']);
 }finally{globalThis.ELK=ELK;}
});
test('local asset absence and second calculation failure are terminal, without fallback',async()=>{
 let calls=0;
 try {
  globalThis.ELK=undefined;await assert.rejects(graphLayout(scenarios.chain,goals[0]),/ELK local asset unavailable/);
  globalThis.ELK=class extends ELK{layout(input){if(++calls===2)return Promise.reject(new Error('second ELK calculation failed'));return super.layout(input);}};
  const cache=new Map();await assert.rejects(graphLayout(scenarios.full,goals[0],cache),/second ELK calculation failed/);
  await assert.rejects(graphLayout(scenarios.full,goals[0],cache),/second ELK calculation failed/);assert.equal(calls,2,'failed topology does not retry forever');
 }finally{globalThis.ELK=ELK;}
});
test('same Goal/Task IDs and marker names isolated across projects, direct references only',async()=>{
 const cache=new Map(),parts=[];
 for(const project of ['A','B','A-42']){
  const gs=goals.map(g=>({...g,project,project_name:'Project '+project}));
  const nodes=[task('a',[],{project}),task('b',['a','h/x'],{project}),task('x',['missing/ancestor'],{project,goal:'h'}),task('z',[],{project,goal:'h'})];
  await check(nodes,gs);
  const selected=graphNodes(nodes,'b'),html=await boardGraph(selected,gs,'b',cache);parts.push(html);
  assert.ok(html.includes('Project '+project));assert.deepEqual(new Set([...html.matchAll(/data-task="([^"]+)"/g)].map(m=>m[1])),new Set([project+'/g/a',project+'/g/b',project+'/h/x']));
  assert.ok(!html.includes('missing/ancestor'));assert.ok(!html.includes(`data-graph-goal="${project}/h"`));
 }
 assert.equal(cache.size,3);const ids=[...parts.join('').matchAll(/<marker id="([^"]+)"/g)].map(m=>m[1]);assert.equal(ids.length,12);assert.equal(new Set(ids).size,12);
});
test('Goal-local widths, escaping, search and status tones',async()=>{
 const gs=[...goals,{id:'short',seq:3,title:'Short',status:'open'}];
 const html=await boardGraph([...chain(8),task('only',[],{goal:'short'})],gs);
 const sections=[...html.matchAll(/<section.*?<\/section>/g)].map(m=>m[0]);assert.equal(sections.length,2);
 const widths=sections.map(s=>Number(s.match(/<svg width="([\d.]+)"/)[1]));assert.ok(widths[0]>1500 && widths[1]<300);
 for(const s of sections)assert.ok(s.indexOf('graph-label')<s.indexOf('graph-scroll'));
 const hostile=await boardGraph([task('x"<&',[],{title:'<script>bad</script>'})],goals);assert.ok(!hostile.includes('<script>'));assert.ok(hostile.includes('x&quot;&lt;&amp;'));
 assert.ok((await boardGraph([],goals)).includes('열린 Goal이 없습니다.'));
 assert.ok((await boardGraph(scenarios.chain,goals,'absent')).includes('일치하는 Task가 없습니다.'));
 for(const a of ['done','pending'])for(const b of ['done','running']){
  const nodes=[task('a',[],{goal:'h',status:a}),task('b',['h/a'],{status:b,waits:['h/a']})];
  const {routes,html}=await check(nodes),e=routes.find(e=>!e.wait);assert.equal(e.tone,a==='done'&&b==='done'?'done':'cross');assert.ok(html.includes(`-${e.tone})`));
 }
 const css=await asset('console.css');for(const text of ['.graph-edge{fill:none;stroke:var(--line-strong);stroke-width:1}','.graph-arrow{fill:var(--line-strong)}','.graph-edge.tip{stroke-dasharray:none}','.graph-node:focus-visible{','.graph-node.selected{','.graph-node.match{'])assert.ok(css.includes(text));
});
console.log(`Actual elkjs 0.12.0 SHA256 verified; ${process.version} ${process.platform}/${process.arch}; offline shipped assets, no DB/config/accounts/ports`);

test('cross and file-wait edges remain distinct, external origin labels',async()=>{
 const html=await boardGraph([task('a',['h/x'],{waits:['h/x']}),task('x',[],{goal:'h',seq:71})],goals);
 assert.match(html,/class="graph-edge cross/);assert.match(html,/class="graph-edge wait/);
 assert.match(html,/G-2 · T-71/);assert.match(html,/title="Other · x"/);
});
