// List-table behavior through the shipped views and their shared table module (DESIGN §18.4, §18.8).
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import * as V from './console/views.js';
import * as dom from './restart_dom.mjs';
// consoleModuleDir puts this exact module URL in views.js: both consumers must share its page memory.
const source=await readFile(new URL('./console/table.js',import.meta.url),'utf8');
const T=await import('data:text/javascript;base64,'+Buffer.from(source).toString('base64'));
const proto=Object.getPrototypeOf(dom.document.createElement('div'));
const html=Object.getOwnPropertyDescriptor(proto,'innerHTML');
Object.defineProperty(proto,'innerHTML',{get:html.get,set(value){html.set.call(this,value.replace(/<col\b[^>]*>/g,tag=>tag.replace(/\/?>$/,'/>')));}});
Object.defineProperty(proto,'closest',{value:function closest(selector){for(let node=this;node;node=node.parent)if(node.matches?.(selector))return node;return null;}});
globalThis.ResizeObserver.prototype.unobserve=function(node){this.nodes=this.nodes.filter(n=>n!==node);};
const stored=new Map(),writes=[];
globalThis.localStorage={getItem:key=>stored.get(key)??null,setItem:(key,value)=>{stored.set(key,value);writes.push(key);}};
T.bindSizing(dom.root,()=>{});
function draw(markup,name) {
 dom.root.innerHTML=markup;
 for(const box of dom.root.querySelectorAll('.table-scroll'))box.clientWidth=1600;
 globalThis.MutationObserver.all.at(-1).check();
 const table=dom.root.querySelector(`[data-table="${name}"]`);
 assert.ok(table,`${name} is not rendered with the shared table frame`);
 return table;
}
const rows=table=>table.querySelectorAll('tbody tr');
const values=(table,key)=>rows(table).map(row=>row.querySelector(`[data-col="${key}"]`).textContent);
const mark=(table,key)=>table.querySelector(`th[data-col="${key}"]`).getAttribute('aria-sort');
function click(table,key) {
 const target=table.querySelector(`[data-sort="${key}"]`);assert.ok(target,`${key} has no sort button`);
 dom.root.fire('click',{target,preventDefault(){},stopPropagation(){},stopImmediatePropagation(){}});
}
const widths=table=>table.querySelectorAll('col').map(col=>Number(col.getAttribute('width')));
function press(table,key,arrow) {
 const target=table.querySelector(`[data-size="${key}"]`);
 target.closest('th').getBoundingClientRect=()=>({width:Number(table.querySelector(`col[data-col="${key}"]`).getAttribute('width'))});
 dom.root.fire('keydown',{target,key:arrow,preventDefault(){}});
 dom.root.fire('keyup',{target,key:arrow,preventDefault(){}});
}
function frame(table,cols,boundary) {
 const name=table.dataset.table;
 assert.deepEqual(table.querySelectorAll('col').map(col=>col.dataset.col),cols,name+' columns');
 assert.deepEqual(table.querySelectorAll('th').map(head=>head.dataset.col),cols,name+' heads');
 assert.deepEqual(table.querySelectorAll('[data-sort]').map(button=>button.dataset.sort),cols,name+' sortable heads');
 assert.equal(table.querySelectorAll('.column-size').length,cols.length-1,name+' boundary count');
 // The room column can give its neighbour 10px before trading it back to the right.
 press(table,boundary,'ArrowLeft');
 const before=widths(table),index=cols.indexOf(boundary);
 press(table,boundary,'ArrowRight');
 const expected=before.map((width,n)=>width+(n===index?10:n===index+1?-10:0));
 assert.deepEqual(widths(table),expected,name+' must change only the two neighbouring columns');
 assert.equal(widths(table).reduce((n,v)=>n+v,0),before.reduce((n,v)=>n+v,0),name+' total');
 assert.ok(table.querySelectorAll('th').every(head=>head.getAttribute('aria-sort')==='none'),'sizing must not sort');
 if(name!=='usage')assert.ok(writes.includes('theora.table.'+name),name+' must store fixed-column widths locally');
}
const projects=[{id:'p1',name:'First',path:'/first',current:true,counts:{running:1200,pending:1,ready:2}},{id:'p2',name:'Second',path:'/second',counts:{running:900,pending:3,ready:4}}];
const goals=[{id:'g1',project:'p1',seq:1,title:'Done',status:'done',total:10,done:1},{id:'g2',project:'p2',seq:2,title:'Pending',status:'pending',total:2,done:2}];
let table=draw(V.projects({projects,goals}),'projects');
frame(table,['project','path','progress','running','pending','detail'],'path');
assert.deepEqual(table.querySelectorAll('th').map(head=>head.textContent),['프로젝트','경로','진행','실행','대기','상세']);
assert.deepEqual(table.querySelectorAll('a').map(a=>a.getAttribute('href')),['/tasks?project=p1','/tasks?project=p2']);
assert.deepEqual(table.querySelectorAll('[data-project]').map(button=>button.dataset.project),['p1','p2']);
click(table,'running');assert.deepEqual(values(table,'running'),['900','1200']);
click(table,'progress');assert.match(values(table,'project')[0],/First/);
click(table,'progress');assert.match(values(table,'project')[0],/Second/);
assert.ok(rows(table).every(row=>Number.isFinite(Number(row.querySelector('[data-col="progress"]').getAttribute('data-sort-value')))));
const panelGoals=goals.map(g=>({...g,project:'p1'}));
const panel=()=>V.projectPanel({project:projects[0],goals:panelGoals,goal_tasks:[{project:'p1',goal:'g1',id:'t1'}],engine:{state:'stopped'}});
table=draw(panel(),'project-goals');
frame(table,['goal','status','progress'],'goal');
assert.deepEqual(table.querySelectorAll('th').map(head=>head.textContent),['Goal','상태','진행']);
assert.equal(table.querySelector('[data-goal-open]').dataset.goalOpen,'p1/g1/t1');
click(table,'status');
assert.deepEqual(rows(table).map(row=>row.id),['project-goal-g2','project-goal-g1']);assert.equal(mark(table,'status'),'ascending');
panelGoals.push({id:'g3',project:'p1',seq:3,title:'Running',status:'running',total:5,done:2});
table=draw(panel(),'project-goals');
assert.deepEqual(rows(table).map(row=>row.id),['project-goal-g2','project-goal-g3','project-goal-g1']);assert.equal(mark(table,'status'),'ascending');
click(table,'status');assert.deepEqual(rows(table).map(row=>row.id),['project-goal-g1','project-goal-g3','project-goal-g2']);assert.equal(mark(table,'status'),'descending');
click(table,'status');assert.deepEqual(rows(table).map(row=>row.id),['project-goal-g1','project-goal-g2','project-goal-g3']);
assert.ok(table.querySelectorAll('th').every(head=>head.getAttribute('aria-sort')==='none'));
console.log('PASS projects and project-goals: shared columns/boundaries, numeric progress/running order, links/actions, status sort survives an added Goal and third press restores response order');
// Each configuration changes a visible column: goal Jev, goal without Jev, role, model responses.
const configs=[['goal',true,false],['goal',false,false],['stage',false,false],['model',false,true]];
const usageData=([by,jev,model])=>({total:{uncached:2100,input:2100,output:2100,[model?'responses':'runs']:2100,...(jev?{jev:2100}:{})},rows:[
 {id:by==='stage'?'implementer':'high',uncached:1200,input:1200,output:1200,runs:1200,responses:1200,failed:1200,jev:'$1200.0000'},
 {id:by==='stage'?'reviewer':'low',uncached:900,input:900,output:900,runs:900,responses:900,failed:900,jev:'$900.0000'}
]});
const usageView=config=>V.usage(usageData(config),[],config[0]);
const pageWrites=writes.length,remembered=[];
for(const [n,config] of configs.entries()) {
 const [by,jev,model]=config,cols=[by,'uncached','input','output',model?'responses':'runs',...(model?[]:['failed']),...(jev?['jev']:[])];
 table=draw(usageView(config),'usage');
 frame(table,cols,by);
 assert.deepEqual(table.querySelectorAll('th').map(head=>head.textContent),[by==='goal'?'Goal':by==='stage'?'역할':'모델','uncached 입력','전체 입력 (캐시 포함)','출력',model?'응답 수':'run 수',...(model?[]:['실패']),...(jev?['Jev (추정)']:[])]);
 const original=values(table,by);
 for(const key of cols.slice(1)) {
  assert.deepEqual(rows(table).map(row=>row.querySelector(`[data-col="${key}"]`).getAttribute('data-sort-value')),key==='jev'?['1200.0000','900.0000']:['1200','900'],by+' '+key+' raw numeric values');
  click(table,key);assert.deepEqual(values(table,by),[original[1],original[0]],by+' '+key+' ascending');assert.equal(mark(table,key),'ascending');
  click(table,key);assert.deepEqual(values(table,by),original,by+' '+key+' descending');
  click(table,key);assert.deepEqual(values(table,by),original,by+' '+key+' default');assert.equal(mark(table,key),'none');
 }
 // Different saved widths make an accidental shared key observable on return to each configuration.
 for(let move=0;move<=n;move++)press(table,by,'ArrowLeft');
 remembered.push(widths(table));
}
for(const [n,config] of configs.entries()) {
 table=draw(usageView(config),'usage');
 assert.deepEqual(widths(table),remembered[n],'usage configuration lost its own page widths: '+config.join('/'));
}
assert.equal(writes.length,pageWrites,'usage widths or sorting wrote to localStorage');
console.log('PASS usage: goal with/without Jev, stage runs and model responses have shared heads/boundaries; formatted numbers and progress sort by raw numbers; each column configuration keeps isolated page widths without localStorage writes');
const judge={name:'Jev',status:'정상',url:'https://typesafe.example/',today:{requests:1200,input:1200,output:1200,cost:'$12.0000'},month:{requests:900,input:900,output:900,cost:'$9.0000'},all:{requests:2000,input:2000,output:2000,cost:'$20.0000'}};
table=draw(V.judgeUsage(judge),'jev-usage');
frame(table,['period','requests','input','output','cost'],'period');
assert.deepEqual(table.querySelectorAll('th').map(head=>head.textContent),['기간','요청','입력','출력','비용 (추정)']);
const periods=['오늘 (UTC)','이번 달 (UTC)','전체'];
assert.deepEqual(values(table,'period'),periods);
click(table,'requests');assert.deepEqual(values(table,'period'),[periods[1],periods[0],periods[2]]);assert.equal(mark(table,'requests'),'ascending');
click(table,'requests');assert.deepEqual(values(table,'period'),[periods[2],periods[0],periods[1]]);assert.equal(mark(table,'requests'),'descending');
click(table,'requests');assert.deepEqual(values(table,'period'),periods);assert.equal(mark(table,'requests'),'none');
click(table,'cost');assert.deepEqual(values(table,'period'),[periods[1],periods[0],periods[2]],'currency prefixes must not cause text order');
assert.equal(dom.root.querySelector('a').getAttribute('href'),judge.url);
console.log('PASS Jev usage: shared columns/boundaries, numeric requests/currency and three-state order return to today/month/all; TypeSafe link remains');
console.log(`Environment: ${process.version} ${process.platform}/${process.arch}; shipped views.js and table.js, restart_dom fixture; browser layout NOT tested`);
