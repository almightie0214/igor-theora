// Geometry only: status is deliberately absent from placement and routing.
const key = t => t.goal+'/'+t.id;
const address = (t,id) => id.includes('/')?id:t.goal+'/'+id;
const order = (a,b) => a.seq-b.seq || (key(a)<key(b)?-1:key(a)>key(b)?1:0);
export const card = {width:180,height:52,column:228,row:64};

function arrange(rows) {
 const columns=new Map(), rank=new Map(), peers=new Map(rows.map(t=>[key(t),[]]));
 for(const t of rows) {
  if(!columns.has(t.depth))columns.set(t.depth,[]);
  columns.get(t.depth).push(t);
  for(const id of t.links||[]) {
   const other=address(t,id);
   if(!peers.has(other))continue;
   peers.get(key(t)).push(other);peers.get(other).push(key(t));
  }
 }
 const depths=[...columns.keys()].sort((a,b)=>a-b);
 for(const col of columns.values())col.sort(order).forEach((t,i)=>rank.set(key(t),i));
 // Alternating barycentres untangle seq inversions without changing depth.
 for(const forward of [true,false,true]) {
  for(const depth of forward?depths:[...depths].reverse()) {
   const score=t=>{
    const near=peers.get(key(t)).filter(id=>{
     const other=rows.find(n=>key(n)===id);
     return forward?other.depth<depth:other.depth>depth;
    });
    return near.length?near.reduce((n,id)=>n+rank.get(id),0)/near.length:rank.get(key(t));
   };
   const sorted=columns.get(depth).map(t=>({t,score:score(t)})).sort((a,b)=>a.score-b.score || order(a.t,b.t));
   let previous=-1;
   for(const {t,score} of sorted) {
    const row=Math.max(previous+1,Math.floor(score));
    rank.set(key(t),row);previous=row;
   }
  }
 }
 return rank;
}

// Reserve local row gutters for connections that may need to pass a card.
// Adjacent chains keep the original spacing; status never affects this budget.
function rowGaps(rows,rank,nodes) {
 const byID=new Map(nodes.map(t=>[key(t),t])), counts=new Map();
 for(const t of nodes)for(const kind of ['links','waits'])for(const id of t[kind]||[]) {
  const source=byID.get(address(t,id));
  if(!source)continue;
  if(kind==='links' && source.goal===t.goal && Math.abs(source.depth-t.depth)<=1)continue;
  const own=new Set([source,t].filter(n=>rank.has(key(n))).map(n=>rank.get(key(n))));
  for(const row of own)counts.set(row,(counts.get(row)||0)+1);
 }
 return row=>Math.max(12,4*((counts.get(row)||0)+1));
}

export function graphLayout(nodes,goals,local=false) {
 const positions=new Map(), lanes=[];
 const minimum=Math.min(...nodes.map(t=>t.depth));
 let y=16;
 for(const g of goals) {
  const rows=(local?[...nodes]:nodes.filter(t=>t.goal===g.id)).sort(order);
  if(!rows.length)continue;
  const rank=arrange(rows), gap=rowGaps(rows,rank,nodes), levels=new Map();
  let height=28+gap(0);
  for(let row=0;row<=Math.max(...rank.values());row++) {
   const above=row?Math.max(gap(row-1),gap(row)):gap(0), below=Math.max(gap(row),gap(row+1));
   levels.set(row,{y:y+height,above,below});height+=card.height+below;
  }
  for(const t of rows)positions.set(key(t),{t,x:32+(t.depth-minimum)*card.column,...levels.get(rank.get(key(t))),outside:t.goal!==g.id || ['done','closed'].includes(g.status)});
  lanes.push({g,y,height});y+=height+12;
 }
 return {positions,lanes,width:Math.max(64,...[...positions.values()].map(p=>p.x+card.width+32),...(local?[]:goals.map(g=>220+(g.waits_for||[]).length*140))),height:y+4};
}

// All segments are axis aligned; ports touch only their own card boundary.
function clear(a,b,boxes) {
 return boxes.every(p=>a[1]===b[1]?
  !(a[1]>p.y && a[1]<p.y+card.height && Math.max(a[0],b[0])>p.x && Math.min(a[0],b[0])<p.x+card.width):
  !(a[0]>p.x && a[0]<p.x+card.width && Math.max(a[1],b[1])>p.y && Math.min(a[1],b[1])<p.y+card.height));
}
const length = points => points.slice(1).reduce((n,p,i)=>n+Math.abs(p[0]-points[i][0])+Math.abs(p[1]-points[i][1]),0);
const pathText = points => points.map((p,i)=>`${i?'L':'M'} ${p[0]} ${p[1]}`).join(' ');
// 4px centre spacing leaves a visible gap between the 1.5px strokes.
function parallelSpan(a,b,c,d) {
 const axis=a[1]===b[1]?0:1, fixed=1-axis;
 if(c[fixed]!==d[fixed] || Math.abs(a[fixed]-c[fixed])>=4)return 0;
 return Math.max(0,Math.min(Math.max(a[axis],b[axis]),Math.max(c[axis],d[axis]))-Math.max(Math.min(a[axis],b[axis]),Math.min(c[axis],d[axis])));
}
function channelLevels(p) {
 const levels=[];
 for(let offset=4;offset<p.above;offset+=4)levels.push(p.y-offset);
 for(let offset=4;offset<p.below;offset+=4)levels.push(p.y+card.height+offset);
 return levels;
}

export function graphRoutes(positions) {
 const boxes=[...positions.values()], edges=[];
 for(const target of boxes) {
  for(const kind of ['links','waits'])for(const id of target.t[kind]||[]) {
   const source=positions.get(address(target.t,id));
   if(source)edges.push({source,target,wait:kind==='waits'});
  }
 }
 const ports=new Map();
 for(const e of edges)for(const [side,p] of [['out',e.source],['in',e.target]]) {
  const id=side+key(p.t);
  if(!ports.has(id))ports.set(id,[]);
  ports.get(id).push(e);
 }
 const used=[];
 return edges.map((e,index)=>{
  const {source:s,target:t}=e;
  const port=(side,p)=>{
   const group=ports.get(side+key(p.t)), i=group.indexOf(e);
   const fraction=(index+1)/(edges.length+1);
   return {y:p.y+26+(i-(group.length-1)/2)*Math.min(8,32/group.length),gap:side==='in'?18+6*fraction:10+8*fraction};
  };
  const out=port('out',s), into=port('in',t);
  const start=[s.x+card.width,out.y], end=[t.x-3,into.y];
  const a=[start[0]+out.gap,start[1]], b=[t.x-into.gap,end[1]];
  const candidates=[];
  if(end[0]>start[0]) {
   candidates.push([start,end]);
   const mid=a[0]+(b[0]-a[0])*(index+1)/(edges.length+1);
   candidates.push([start,[mid,start[1]],[mid,end[1]],end]);
  }
  // Prefer nearby row gaps; use real 4px channels, not fractional jitter.
  const levels=new Set([start[1],end[1],...boxes.flatMap(channelLevels)]);
  for(const level of levels)candidates.push([start,a,[a[0],level],[b[0],level],b,end]);
  const valid=candidates.filter(points=>points.slice(1).every((p,i)=>
   (p[0]===points[i][0] || p[1]===points[i][1]) && clear(points[i],p,boxes) &&
   (p[1]!==points[i][1] || used.every(([a,b])=>parallelSpan(points[i],p,a,b)<=32))));
  // Short port approaches may be close; long horizontal bodies must be separate.
  const overlap=points=>points.slice(1).reduce((n,p,i)=>n+used.reduce((sum,[a,b])=>sum+parallelSpan(points[i],p,a,b),0),0);
  valid.sort((a,b)=>length(a)+overlap(a)*2-length(b)-overlap(b)*2);
  if(!valid.length)throw new Error('No card-free graph route');
  const points=valid[0].filter((p,i,all)=>!i || p[0]!==all[i-1][0] || p[1]!==all[i-1][1]);
  points.slice(1).forEach((p,i)=>used.push([points[i],p]));
  const cross=s.t.goal!==t.t.goal, done=!e.wait && s.t.status==='done' && t.t.status==='done';
  const tone=done?'done':cross?'cross':'normal';
  return {...e,points,d:pathText(points),tail:pathText([[end[0]-14,end[1]],end]),cross,done,tone};
 });
}
