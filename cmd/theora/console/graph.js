const key = t => (t.project?t.project+'/':'')+t.goal+'/'+t.id;
const address = (t,id) => (t.project?t.project+'/':'')+(id.includes('/')?id:t.goal+'/'+id);
const order = (a,b) => a.seq-b.seq || key(a).localeCompare(key(b));
export const card = {width:200,height:96};
const pathText = points => points.map((p,i)=>`${i?'L':'M'} ${p[0]} ${p[1]}`).join(' ');
const segments = points => points.slice(1).map((p,i)=>[points[i],p]);
function overlap(a,b,c,d) {
 const axis=a[1]===b[1]?0:1, fixed=1-axis;
 return a[fixed]===b[fixed] && c[fixed]===d[fixed] && a[fixed]===c[fixed] &&
  Math.min(Math.max(a[axis],b[axis]),Math.max(c[axis],d[axis]))>Math.max(Math.min(a[axis],b[axis]),Math.min(c[axis],d[axis]));
}
function unrelatedOverlap(edges) {
 return edges.some((e,i)=>edges.slice(i+1).some(f=>e.source!==f.source && e.target!==f.target &&
  segments(e.points).some(([a,b])=>segments(f.points).some(([c,d])=>overlap(a,b,c,d)))));
}
function elkInput(nodes,edges,split) {
 const fan=new Map(nodes.map(n=>[n.id,new Set(edges.filter(e=>e.source===n.id).map(e=>e.target)).size]));
 const input=e=>e.target+':in'+(split && fan.get(e.source)>1?':'+e.source:'');
 return {id:'root',layoutOptions:{'elk.algorithm':'layered','elk.direction':'RIGHT','elk.edgeRouting':'ORTHOGONAL',
  'elk.spacing.nodeNode':'24','elk.layered.spacing.nodeNodeBetweenLayers':'48','elk.spacing.edgeEdge':'10',
  'elk.layered.spacing.edgeEdgeBetweenLayers':'10','elk.padding':'[top=16,left=32,bottom=16,right=32]','elk.randomSeed':'1'},
  children:nodes.map(n=>({id:n.id,...card,layoutOptions:{'elk.portConstraints':'FIXED_POS'},
   ports:[{id:n.id+':out',x:card.width,y:card.height/2,layoutOptions:{'elk.port.side':'EAST'}},
    ...[...new Set([n.id+':in',...edges.filter(e=>e.target===n.id).map(input)])].map(id=>({id,x:0,y:card.height/2,layoutOptions:{'elk.port.side':'WEST'}}))]})),
  edges:edges.map(e=>({id:e.id,sources:[e.source+':out'],targets:[input(e)]}))};
}
function geometry(result,edges) {
 const positions=new Map(result.children.map(n=>[n.id,{x:n.x,y:n.y}]));
 const routes=edges.map(e=>{
  const sections=result.edges.find(r=>r.id===e.id)?.sections;
  if(sections?.length!==1)throw new Error('ELK edge has no single section');
  const s=sections[0];
  return {...e,points:[s.startPoint,...(s.bendPoints||[]),s.endPoint].map(p=>[p.x,p.y])};
 });
 return {positions,routes,width:result.width,height:result.height};
}
function enters(a,b,p) {
 return a[1]===b[1]?
  a[1]>p.y && a[1]<p.y+card.height && Math.max(a[0],b[0])>p.x && Math.min(a[0],b[0])<p.x+card.width:
  a[0]>p.x && a[0]<p.x+card.width && Math.max(a[1],b[1])>p.y && Math.min(a[1],b[1])<p.y+card.height;
}
function validate(layout) {
 for(const e of layout.routes) {
  const s=layout.positions.get(e.source), t=layout.positions.get(e.target), first=e.points[0], end=e.points.at(-1), prev=e.points.at(-2);
  if(first[0]!==s.x+card.width || first[1]!==s.y+card.height/2 || end[0]!==t.x || end[1]!==t.y+card.height/2 || prev[1]!==end[1] || end[0]-prev[0]<=3)throw new Error('ELK central port or arrow approach invalid');
  for(const [a,b] of segments(e.points)) {
   if(a[0]!==b[0] && a[1]!==b[1])throw new Error('ELK edge is not orthogonal');
   if([...layout.positions.values()].some(p=>enters(a,b,p)))throw new Error('ELK edge enters a card');
  }
 }
 if(unrelatedOverlap(layout.routes))throw new Error('ELK unrelated edges share a segment');
 return layout;
}
let elkLoad;
function loadELK() {
 if(globalThis.ELK)return Promise.resolve();
 if(!elkLoad)elkLoad=new Promise((resolve,reject)=>{
  const script=document.createElement('script');
  script.src='/static/elk.bundled.js'+new URL(import.meta.url).search;
  const failed=()=>{script.remove();reject(new Error('ELK local asset unavailable'));};
  script.onload=()=>globalThis.ELK?resolve():failed();
  script.onerror=failed;
  document.head.append(script);
 }).catch(error=>{elkLoad=null;throw error;});
 return elkLoad;
}
async function calculate(nodes,edges) {
 await loadELK();
 const elk=new globalThis.ELK();
 let layout=geometry(await elk.layout(elkInput(nodes,edges,false)),edges);
 if(unrelatedOverlap(layout.routes))layout=geometry(await elk.layout(elkInput(nodes,edges,true)),edges);
 return validate(layout);
}
export async function graphLayout(nodes,g,cache=new Map()) {
 const rows=[...nodes].sort(order), ids=new Set(rows.map(key)), edges=[];
 for(const t of rows)for(const kind of ['links','waits'])for(const id of [...new Set(t[kind]||[])].sort()) {
  const source=address(t,id);
  if(ids.has(source))edges.push({source,target:key(t),wait:kind==='waits',id:JSON.stringify([source,key(t),kind])});
 }
 const input=rows.map(t=>({id:key(t)})), topology=JSON.stringify([input,edges]), group=(g.project?g.project+'/':'')+g.id;
 if(cache.get(group)?.topology!==topology)cache.set(group,{topology,promise:calculate(input,edges)});
 const entry=cache.get(group);
 let layout;
 try {layout=await entry.promise;}
 catch(error){if(cache.get(group)===entry)cache.delete(group);throw error;}
 const byID=new Map(rows.map(t=>[key(t),t]));
 return {...layout,positions:new Map([...layout.positions].map(([id,p])=>[id,{...p,t:byID.get(id),outside:byID.get(id).goal!==g.id}]))};
}
export function graphRoutes(layout) {
 return layout.routes.map(e=>{
  const source=layout.positions.get(e.source), target=layout.positions.get(e.target);
  const points=e.points.map(p=>[...p]);points.at(-1)[0]-=3;
  const end=points.at(-1), prev=points.at(-2), cross=source.t.goal!==target.t.goal;
  const done=!e.wait && source.t.status==='done' && target.t.status==='done', tone=done?'done':cross?'cross':'normal';
  return {...e,source,target,points,d:pathText(points),tail:pathText([[Math.max(prev[0],end[0]-14),end[1]],end]),cross,done,tone};
 });
}
