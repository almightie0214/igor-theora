import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import * as V from './console/views.js';
import * as dom from './restart_dom.mjs';
// This is the module views.js loads, so both consumers share its page memory.
const source=await readFile(new URL('./console/table.js',import.meta.url),'utf8');
const T=await import('data:text/javascript;base64,'+Buffer.from(source).toString('base64'));
const proto=Object.getPrototypeOf(dom.document.createElement('div'));
Object.defineProperty(proto,'checkVisibility',{value(){for(let node=this;node;node=node.parent)if(node.hidden||node.style?.display==='none')return false;return this.isConnected;}});
const html=Object.getOwnPropertyDescriptor(proto,'innerHTML');
Object.defineProperty(proto,'innerHTML',{get:html.get,set(value){html.set.call(this,value.replace(/<col\b[^>]*>/g,tag=>tag.replace(/\/?>$/,'/>')));}});
Object.defineProperty(proto,'closest',{value:function closest(selector){for(let node=this;node;node=node.parent)if(node.matches?.(selector))return node;return null;}});
Object.defineProperty(proto,'scrollLeft',{get(){return this.isConnected?(this._scrollLeft??0):0;},set(value){if(this.isConnected)this._scrollLeft=Number(value);}});
globalThis.ResizeObserver.prototype.unobserve=function(node){this.nodes=this.nodes.filter(n=>n!==node);};
const stored=new Map(),writes=[];
globalThis.localStorage={getItem:key=>stored.get(key)??null,setItem:(key,value)=>{stored.set(key,value);writes.push(key);}};
T.bindSizing(dom.root,()=>{});
const watch=globalThis.MutationObserver.all[0];
function adopt() {
 for(const box of dom.root.querySelectorAll('.table-scroll'))box.clientWidth=1600;
 watch.check();
}
function draw(markup,name) {
 const removed=dom.root.querySelectorAll('.table-scroll');
 dom.root.innerHTML=markup;
 for(const box of removed){
  assert.equal(box.scrollLeft,0,'a removed region has no CSS scroll offset');
  dom.root.fire('scroll',{target:box}); // A queued scroll event after removal must not erase the connected snapshot.
 }
 adopt();
 const table=dom.root.querySelector(`[data-table="${name}"]`);
 assert.ok(table,`${name} is not rendered with the shared table frame`);
 return table;
}
const PAGE_TABLES=['usage','compare-pairs','markdown'];
const rows=table=>table.querySelectorAll('tbody tr');
const heads=table=>table.querySelector('thead').querySelectorAll('th');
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
 assert.deepEqual(heads(table).map(head=>head.dataset.col),cols,name+' heads');
 assert.deepEqual(table.querySelectorAll('[data-sort]').map(button=>button.dataset.sort),cols,name+' sortable heads');
 assert.equal(table.querySelectorAll('.column-size').length,cols.length-1,name+' boundary count');
 // A dynamic table has no static definition, so its name must still answer or a head click falls through to the address sort.
 assert.equal(T.tableDef(name)?.dom,true,name+' tells the console it owns the sort');
 press(table,boundary,'ArrowLeft');
 const before=widths(table),index=cols.indexOf(boundary);
 press(table,boundary,'ArrowRight');
 const expected=before.map((width,n)=>width+(n===index?10:n===index+1?-10:0));
 assert.deepEqual(widths(table),expected,name+' must change only the two neighbouring columns');
 assert.equal(widths(table).reduce((n,v)=>n+v,0),before.reduce((n,v)=>n+v,0),name+' total');
 assert.ok(heads(table).every(head=>head.getAttribute('aria-sort')==='none'),'sizing must not sort');
 if(PAGE_TABLES.includes(name))assert.ok(!writes.includes('theora.table.'+name),name+' must keep its widths on the page only');
 else assert.ok(writes.includes('theora.table.'+name),name+' must store fixed-column widths locally');
}
const projects=[{id:'p1',name:'First',path:'/first',current:true,counts:{running:1200,pending:1,ready:2}},{id:'p2',name:'Second',path:'/second',counts:{running:900,pending:3,ready:4}}];
const goals=[{id:'g1',project:'p1',seq:1,title:'Done',status:'done',total:10,done:1},{id:'g2',project:'p2',seq:2,title:'Pending',status:'pending',total:2,done:2}];
let table=draw(V.projects({projects,goals}),'projects');
frame(table,['project','path','progress','engine','running','pending','detail'],'path');
assert.deepEqual(table.querySelectorAll('th').map(head=>head.textContent),['프로젝트','경로','진행','엔진','실행','대기','상세']);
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
const configs=[['goal',true,false],['goal',false,false],['stage',false,false],['model',false,true]];
const usageData=([by,jev,model])=>({total:{uncached:2100,input:5800,output:2100,[model?'responses':'runs']:2100,...(jev?{jev:2100}:{})},rows:[
 {id:by==='stage'?'implementer':'high',uncached:1200,input:4000,output:1200,runs:1200,responses:1200,failed:1200,jev:'$1200.0000'},
 {id:by==='stage'?'reviewer':'low',uncached:900,input:1800,output:900,runs:900,responses:900,failed:900,jev:'$900.0000'}
]});
const cacheRaw=['',''];
const rawOf=key=>key==='jev'?['1200.0000','900.0000']:key==='cache'?cacheRaw:key==='input'?['4000','1800']:['1200','900'];
const usageView=config=>V.usage(usageData(config),[],config[0]);
const pageWrites=writes.length,remembered=[];
for(const [n,config] of configs.entries()) {
 const [by,jev,model]=config,cols=[by,'uncached','input','cache','output',model?'responses':'runs',...(model?[]:['failed']),...(jev?['jev']:[])];
 table=draw(usageView(config),'usage');
 frame(table,cols,by);
 assert.deepEqual(table.querySelectorAll('th').map(head=>head.textContent),[by==='goal'?'Goal':by==='stage'?'역할':'모델','uncached 입력','전체 입력 (캐시 포함)','캐시 히트','출력',model?'응답 수':'run 수',...(model?[]:['실패']),...(jev?['Jev (추정)']:[])]);
 const original=values(table,by);
 for(const key of cols.slice(1)) {
  assert.deepEqual(rows(table).map(row=>row.querySelector(`[data-col="${key}"]`).getAttribute('data-sort-value')),rawOf(key),by+' '+key+' raw numeric values');
  click(table,key);assert.deepEqual(values(table,by),key==='cache'?original:[original[1],original[0]],by+' '+key+' ascending');assert.equal(mark(table,key),'ascending');
  click(table,key);assert.deepEqual(values(table,by),original,by+' '+key+' descending');
  click(table,key);assert.deepEqual(values(table,by),original,by+' '+key+' default');assert.equal(mark(table,key),'none');
 }
 for(let move=0;move<=n;move++)press(table,by,'ArrowLeft');
 remembered.push(widths(table));
}
for(const [n,config] of configs.entries()) {
 table=draw(usageView(config),'usage');
 assert.deepEqual(widths(table),remembered[n],'usage configuration lost its own page widths: '+config.join('/'));
}
assert.equal(writes.length,pageWrites,'usage widths or sorting wrote to localStorage');
console.log('PASS usage: goal with/without Jev, stage runs and model responses have shared heads/boundaries; recorded numeric tokens sort by raw numbers, unavailable cache rates keep response order; each configuration keeps isolated page widths');
const cacheData={total:{uncached:80,input:1010,output:501,responses:4},rows:[
 {id:'high',uncached:70,input:1000,output:500,responses:2},
 {id:'none',uncached:0,input:0,output:0,responses:1},
 {id:'zero',uncached:10,input:10,output:1,responses:1}
]};
table=draw(V.usage(cacheData,[],'goal'),'usage');
frame(table,['goal','uncached','input','cache','output','responses'],'goal');
assert.deepEqual(table.querySelectorAll('th').map(head=>head.textContent),['Goal','uncached 입력','전체 입력 (캐시 포함)','캐시 히트','출력','응답 수'],'cache 히트 sits right after 전체 입력');
assert.deepEqual(values(table,'cache'),['—','—','—'],'positive, absent and zero aggregate ratios all lack per-field evidence');
assert.deepEqual(rows(table).map(row=>row.querySelector('[data-col="cache"]').getAttribute('data-sort-value')),['','',''],'unverified ratios cannot sort as confirmed numeric values');
for(const row of rows(table)) {
 const note=row.querySelector('[data-col="cache"] [data-tip]');
 assert.equal(note.dataset.tip,'수치별 제공 여부 미확인');assert.equal(note.getAttribute('tabindex'),'0');
}
assert.deepEqual(values(table,'input'),['1,000','0','10'],'recorded tokens remain visible');
assert.deepEqual(rows(table).map(row=>row.querySelector('[data-col="input"]').getAttribute('data-sort-value')),['1000','0','10']);
const cacheOrder=values(table,'goal');
click(table,'cache');assert.deepEqual(values(table,'goal'),cacheOrder,'equal unavailable values retain response order');assert.equal(mark(table,'cache'),'ascending');
click(table,'cache');click(table,'cache');
assert.match(V.usageSummary(cacheData.total),/전체 입력 \(캐시 포함\) 1,010 · 캐시 히트 — \(수치별 제공 여부 미확인\) · 출력 501/);
assert.match(V.usageSummary({uncached:0,input:0,output:0,responses:0}),/캐시 히트 — \(수치별 제공 여부 미확인\)/);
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
const now=Date.now;
Date.now=()=>Date.parse('2025-06-10T02:00:00Z');
const task={goal:'detail',id:'one',title:'Task title',status:'done',attempt:1,round:1,before:[],after:[],touches:['file.go'],spec:'original spec',brief:{why:'Why',what:'What',how:'How'},runs:[
 {id:1200,attempt:12,round:12,stage:'implement',status:'passed',failure:'',started_at:'2025-06-10T10:00:00+09:00',finished_at:'2025-06-10T10:02:00+09:00',uncached:1200,output:1200},
 {id:900,attempt:9,round:9,stage:'review',status:'passed',failure:'',started_at:'2025-06-10T01:50:00Z',finished_at:'2025-06-10T01:52:00Z',uncached:900,output:900}
]};
table=draw(V.taskOverviewData(task),'overview');
frame(table,['item','content'],'item');
assert.deepEqual(heads(table).map(head=>head.textContent),['항목','내용']);
const overviewOrder=['왜','무엇을','어떻게','누가','언제','어디서'];
assert.deepEqual(values(table,'item'),overviewOrder);
assert.ok(rows(table).every(row=>row.querySelector('th').getAttribute('scope')==='row'),'overview item cells remain row headings');
click(table,'item');assert.deepEqual(values(table,'item'),['누가','무엇을','어디서','어떻게','언제','왜']);assert.equal(mark(table,'item'),'ascending');
click(table,'item');assert.deepEqual(values(table,'item'),['왜','언제','어떻게','어디서','무엇을','누가']);assert.equal(mark(table,'item'),'descending');
click(table,'item');assert.deepEqual(values(table,'item'),overviewOrder);assert.equal(mark(table,'item'),'none');
table=draw(V.taskOverviewData(task),'runs');
frame(table,['id','attempt','round','stage','status','failure','started','finished','uncached','output'],'failure');
for(const key of ['id','attempt','round','uncached','output']) {
 assert.deepEqual(rows(table).map(row=>Number(row.querySelector(`[data-col="${key}"]`).getAttribute('data-sort-value'))),task.runs.map(run=>run[key]),'run '+key+' raw numbers');
 click(table,key);assert.deepEqual(values(table,'id'),['900','1200']);click(table,key);click(table,key);
}
for(const key of ['started','finished']) {
 assert.deepEqual(rows(table).map(row=>Number(row.querySelector(`[data-col="${key}"]`).getAttribute('data-sort-value'))),task.runs.map(run=>Date.parse(run[key+'_at'])),'run '+key+' raw timestamps');
 click(table,key);assert.deepEqual(values(table,'id'),['1200','900'],'run '+key+' chronological rather than relative text or ISO text order');assert.equal(mark(table,key),'ascending');
 click(table,key);assert.deepEqual(values(table,'id'),['900','1200']);click(table,key);
}
Date.now=now;
console.log('PASS overview and runs: shared frames/boundaries, item row headers, Korean ascending/descending/default order and raw numeric/chronological run sorting');
const arms=names=>names.map(name=>({name,provider:'codex',model:'model'}));
const comparisons={compares:[
 {id:'z-last',created_at:'2025-01-01T00:00:00Z',arms:arms(['alpha','beta']),pairs:1200,tasks:{total:1200,done:900,running:0},summary:[]},
 {id:'a-first',created_at:'2025-01-02T00:00:00Z',arms:arms(['alpha','beta']),pairs:900,tasks:{total:900,done:800,running:0},summary:[]}
]};
table=draw(V.compareList(comparisons),'compare-list');
frame(table,['compare','arms','pairs','progress','result'],'arms');
click(table,'compare');assert.deepEqual(rows(table).map(row=>row.dataset.compare),['a-first','z-last']);
assert.ok(rows(table).every(row=>row.tabIndex===0 || row.getAttribute('tabindex')==='0'),'comparison row activation retained');
click(table,'progress');assert.deepEqual(rows(table).map(row=>row.dataset.compare),['z-last','a-first'],'comparison progress sorts by ratio');
click(table,'pairs');assert.deepEqual(rows(table).map(row=>row.dataset.compare),['a-first','z-last'],'comparison pair counts sort numerically');
const report={id:'report',goal:'compare-goal',goal_seq:7,created_at:'2025-01-01T00:00:00Z',stopped:true,arms:arms(['alpha','beta']),pairs_total:2,tasks:{total:4,done:4,running:0},summary:[
 {arm:'alpha',n:1200,passed:900,r1_passed:900,r1_pass_rate:0.75,rounds_mean:12.5,implement_uncached:1200,implement_output:1200,wall_mean_min:12.5,findings:1200},
 {arm:'beta',n:900,passed:800,r1_passed:800,r1_pass_rate:800/900,rounds_mean:9.5,implement_uncached:900,implement_output:900,wall_mean_min:9.5,findings:900}
],pairs:[
 {pair:2,source:'source/two',source_seq:{goal:2,task:2},source_title:'Second',arms:{alpha:{task:'two-alpha',finished:true,outcome:'passed',attempt:1,rounds:2,implement_uncached:1200,implement_output:900,wall_min:9,execution:1},beta:{task:'two-beta',finished:false,status:'running',attempt:2,rounds:1,execution:2}}},
 {pair:1,source:'source/one',source_seq:{goal:1,task:1},source_title:'First',arms:{alpha:{task:'one-alpha',finished:true,outcome:'passed',attempt:1,rounds:1,implement_uncached:900,implement_output:900,wall_min:2,execution:1}}}
]};
table=draw(V.compareReport(report),'compare-summary');
frame(table,['arm','n','passed','grade_passed','grade_blocking','r1_passed','rounds_mean','questions','outcomes','findings','cause'],'arm');
for(const key of ['n','passed','r1_passed','rounds_mean','findings']) {
 assert.ok(rows(table).every(row=>{const value=row.querySelector(`[data-col="${key}"]`).getAttribute('data-sort-value');return value!==null && Number.isFinite(Number(value));}),'summary '+key+' has raw numeric values');
 click(table,key);assert.deepEqual(values(table,'arm'),['beta','alpha'],'summary '+key+' numeric order');assert.equal(mark(table,key),'ascending');
 click(table,key);click(table,key);assert.deepEqual(values(table,'arm'),['alpha','beta']);
}
table=draw(V.compareReport(report),'compare-cost');
for(const key of ['implement_uncached','implement_output','wall_mean_min']) {
 assert.ok(rows(table).every(row=>{const value=row.querySelector(`[data-col="${key}"]`).getAttribute('data-sort-value');return value!==null && Number.isFinite(Number(value));}),'cost '+key+' has raw numeric values');
 click(table,key);assert.deepEqual(values(table,'arm'),['beta','alpha'],'cost '+key+' numeric order');assert.equal(mark(table,key),'ascending');
 click(table,key);click(table,key);assert.deepEqual(values(table,'arm'),['alpha','beta']);
}
console.log('PASS comparison list/summary: shared frames/boundaries, original comparison row targets, numeric progress/counts and summary ratios/means');
const pairWrites=writes.length,pairWidths=[];
const reports=[report,{...report,arms:arms(['gamma','delta'])},{...report,arms:arms(['alpha','beta','gamma'])}];
for(const [index,data] of reports.entries()) {
 table=draw(V.compareReport(data),'compare-pairs');
 const cols=['pair','task',...data.arms.map(arm=>'arm-'+arm.name)];
 frame(table,cols,'task');
 assert.equal(heads(table).length-2,data.arms.length,'one pair result column per arm');
 for(let move=0;move<=index;move++)press(table,'task','ArrowLeft');
 pairWidths.push(widths(table));
 click(table,'pair');assert.deepEqual(values(table,'pair'),['1','2']);
 assert.deepEqual(rows(table).map(row=>row.querySelector('[data-col="task"] button').dataset.task),['source/one','source/two'],'sorted source Task buttons retain their targets');
 if(index===0) {
  assert.deepEqual(rows(table).map(row=>row.querySelector('[data-col="arm-alpha"] button').dataset.task),['compare-goal/one-alpha','compare-goal/two-alpha'],'sorted arm Task buttons retain their targets');
  assert.equal(rows(table)[1].querySelector('[data-col="arm-beta"] button').dataset.task,'compare-goal/two-beta');
 }
 click(table,'pair');click(table,'pair');
}
for(const [index,data] of reports.entries()) {
 table=draw(V.compareReport(data),'compare-pairs');
 assert.deepEqual(widths(table),pairWidths[index],'pair arm configuration keeps independent page widths');
}
assert.equal(writes.length,pairWrites,'dynamic pair widths and sorting must not write localStorage');
console.log('PASS compare-pairs: shared frame/boundary, dynamic arm count and sorted Task targets, renamed/sized arm configurations keep independent page widths without localStorage');

const mdWrites=writes.length;
const mdHead='| 이름 | **강조** | [링크](/doc/x) |\n| --- | --- | --- |\n| b | 2 | z |\n| c | 3 | x |\n| a | 1 | y |';
const headMarkup=key=>table.querySelector(`th[data-col="${key}"] .column-sort`).innerHTML;
table=draw(V.md(mdHead),'markdown');
assert.match(headMarkup('1'),/<strong>강조<\/strong>/,'the head keeps its emphasis');
frame(table,['0','1','2'],'1');
assert.match(headMarkup('2'),/<a href="\/doc\/x" rel="noopener noreferrer">링크<\/a>/,'the head keeps its link');
const mdWidths=widths(table);
click(table,'1');assert.deepEqual(values(table,'1'),['1','2','3']);assert.equal(mark(table,'1'),'ascending');
assert.match(headMarkup('1'),/<strong>강조<\/strong>/,'the sorted head keeps its emphasis');
click(table,'1');assert.deepEqual(values(table,'1'),['3','2','1']);assert.equal(mark(table,'1'),'descending');
assert.match(headMarkup('1'),/<strong>강조<\/strong>/,'the descending head keeps its emphasis');
click(table,'1');assert.deepEqual(values(table,'1'),['2','3','1'],'the third press restores the written order');assert.equal(mark(table,'1'),'none');
assert.match(headMarkup('1'),/<strong>강조<\/strong>/,'the restored head keeps its emphasis');
click(table,'1');
table=draw(V.md(mdHead),'markdown');
assert.deepEqual(widths(table),mdWidths,'the same head keeps its widths');
assert.equal(mark(table,'1'),'ascending','the same head keeps its sort');
assert.match(headMarkup('1'),/<strong>강조<\/strong>/,'a redrawn head keeps its emphasis');
assert.match(headMarkup('2'),/<a href="\/doc\/x"/,'a redrawn head keeps its link');
table=draw(V.md(mdHead.replace('| 이름 |','| 다른 이름 |')),'markdown');
assert.equal(widths(table)[1],64,'a different head starts at its own default width');
assert.ok(heads(table).every(head=>head.getAttribute('aria-sort')==='none'),'a different head starts unsorted');
assert.equal(writes.length,mdWrites,'Markdown widths and sorting stay on the page');
assert.ok(!writes.includes('theora.table.markdown'));
const hostile='| a "b" | x & y | <script> |\n| --- | --- | --- |\n| 1 | 2 | 3 |';
table=draw(V.md(hostile),'markdown');
assert.equal(table.querySelector('th[data-col="0"] .column-size').getAttribute('aria-label'),'a "b" 열 너비');
assert.deepEqual(Object.keys(table.querySelector('th[data-col="0"]').attrs).sort(),['aria-sort','data-col','scope']);
assert.equal(table.querySelectorAll('thead script,thead img,thead iframe').length,0,'head text is never parsed into elements');
assert.ok(table.querySelector('th[data-col="1"]').textContent.includes('x & y'));
assert.ok(table.querySelector('th[data-col="2"]').textContent.includes('<script>'));
const chevron=key=>table.querySelector(`th[data-col="${key}"] .column-sort`).querySelector('.chevron');
const aimed=key=>!!chevron(key)?.querySelector('svg');
table=draw(V.md('| 방향 | 값 |\n| --- | --- |\n| b | 2 |\n| a | 1 |'),'markdown');
assert.equal(chevron('0'),null,'the Markdown default state shows no chevron');
click(table,'0');assert.ok(aimed('0'),'the sorted Markdown head shows its direction arrow');
click(table,'0');assert.ok(aimed('0'),'the descending Markdown head shows its direction arrow');
click(table,'0');assert.equal(chevron('0'),null,'the restored Markdown head clears its chevron');
table=draw(V.md(mdHead),'markdown');
click(table,'2');
assert.equal(mark(table,'2'),'ascending');
const link=table.querySelector('th[data-col="2"] .column-sort').querySelector('a');
assert.equal(link.getAttribute('href'),'/doc/x','the head link keeps its target');
let swallowed=false;
dom.root.fire('click',{target:link,preventDefault(){swallowed=true;},stopPropagation(){swallowed=true;},stopImmediatePropagation(){swallowed=true;}});
assert.equal(swallowed,false,'a Markdown head link keeps its click');
assert.equal(mark(table,'2'),'ascending','a head link does not sort');
table=draw(V.md('| 이름 |\n| --- |\n| m |\n| z |\n| a |'),'markdown');
assert.equal(table.querySelectorAll('.column-size').length,0,'a one-column table has no boundary');
click(table,'0');assert.deepEqual(values(table,'0'),['a','m','z'],'a one-column Markdown table sorts ascending');
click(table,'0');assert.deepEqual(values(table,'0'),['z','m','a'],'then descending');
click(table,'0');assert.deepEqual(values(table,'0'),['m','z','a'],'then back to the written order');
console.log('PASS markdown: written-order three-column frame with 2 boundaries and 3 sort buttons, inline head markup across all three states and a redraw, page-only widths/sort keyed by the head, a quoted/&/tag head naming its column and boundary as escaped text without adding elements or attributes, a visible direction chevron, a head link that keeps its click, and a one-column table that sorts');

const mdA='| Name | Value |\n| --- | --- |\n| A | 1 |',mdB=mdA.replace('| A | 1 |','| B | 2 |'),mdC=mdA.replace('| A | 1 |','| C | 3 |');
const mdAB=mdA+'\n\n'+mdB;
draw(V.md(mdAB,'s'),'markdown');
let mdTables=dom.root.querySelectorAll('[data-table="markdown"]');
const mdIDs=mdTables.map(node=>node.id);
assert.ok(mdIDs.every(Boolean),'unique Markdown tables have identities');
assert.notEqual(mdIDs[0],mdIDs[1],'row source distinguishes tables with the same head');
mdTables[0].closest('.table-scroll').scrollLeft=120;
for(const node of mdTables)dom.root.fire('scroll',{target:node.closest('.table-scroll')});
draw(V.md(mdAB,'s'),'markdown');
mdTables=dom.root.querySelectorAll('[data-table="markdown"]');
assert.deepEqual(mdTables.map(node=>node.id),mdIDs,'redrawing the same source keeps table identities');
assert.deepEqual(mdTables.map(node=>node.closest('.table-scroll').scrollLeft),[120,0]);
draw(V.md(mdC+'\n\n'+mdAB,'s'),'markdown');
mdTables=dom.root.querySelectorAll('[data-table="markdown"]');
assert.deepEqual(mdTables.slice(1).map(node=>node.id),mdIDs,'inserting a different table does not shift existing identities');
assert.deepEqual(mdTables.map(node=>node.closest('.table-scroll').scrollLeft),[0,120,0],'new C starts at zero while A and B keep their own scroll');
draw(V.md(mdA.replace('| A | 1 |','| A changed | 1 |')+'\n\n'+mdB,'s'),'markdown');
mdTables=dom.root.querySelectorAll('[data-table="markdown"]');
assert.notEqual(mdTables[0].id,mdIDs[0],'changing a row gives the table a new identity');
assert.deepEqual(mdTables.map(node=>node.closest('.table-scroll').scrollLeft),[0,0],'a changed table does not inherit old scroll');
const uniqueScroll=draw(V.md(mdA,'s'),'markdown').closest('.table-scroll');uniqueScroll.scrollLeft=120;
dom.root.fire('scroll',{target:uniqueScroll});
for(let repeat=0;repeat<2;repeat++) {
 draw(V.md(mdA+'\n\n'+mdA,'s'),'markdown');
 mdTables=dom.root.querySelectorAll('[data-table="markdown"]');
 assert.ok(mdTables.every(node=>!node.id),'identical table sources have no identity, including a formerly unique table');
 assert.deepEqual(mdTables.map(node=>node.closest('.table-scroll').scrollLeft),[0,0],'ambiguous tables start at zero after replacement');
 mdTables[0].closest('.table-scroll').scrollLeft=120;
 dom.root.fire('scroll',{target:mdTables[0].closest('.table-scroll')});
}
draw(V.md(mdA,'a')+V.md(mdA,'b'),'markdown');
mdTables=dom.root.querySelectorAll('[data-table="markdown"]');
assert.notEqual(mdTables[0].id,mdTables[1].id,'different text owners have separate scopes');
mdTables[0].closest('.table-scroll').scrollLeft=120;
for(const node of mdTables)dom.root.fire('scroll',{target:node.closest('.table-scroll')});
draw(V.md(mdA,'c')+V.md(mdA,'a')+V.md(mdA,'b'),'markdown');
assert.deepEqual(dom.root.querySelectorAll('[data-table="markdown"]').map(node=>node.closest('.table-scroll').scrollLeft),[0,120,0],'same source in separate scopes keeps independent scroll');
const overviewMD=V.goalOverview({id:'g',project:'p',status:'done',tasks:[],summary:mdA,design:mdA},'');
draw(overviewMD+V.taskOverviewData({...task,project:'p',spec:mdA}),'markdown');
const overviewIDs=dom.root.querySelectorAll('[data-table="markdown"]').map(node=>node.id);
assert.ok(overviewIDs.every(Boolean),'Goal summary, Goal spec and Task spec supply Markdown scopes');
assert.equal(new Set(overviewIDs).size,3,'summary and spec callers do not share identities');
console.log('PASS Markdown identity: scoped raw-table hashes keep A/B scroll across inserted C, changed source resets scroll, duplicate sources have no identity and reset, and Goal/Task callers scope their text');

const graphURL='data:text/javascript;base64,'+Buffer.from(await readFile(new URL('./console/graph.js',import.meta.url),'utf8')).toString('base64');
const viewsURL='data:text/javascript;base64,'+Buffer.from((await readFile(new URL('./console/views.js',import.meta.url),'utf8')).replace("'./graph.js'",JSON.stringify(graphURL)).replace("'./table.js'",JSON.stringify('data:text/javascript;base64,'+Buffer.from(source).toString('base64')))).toString('base64');
const languageURL='data:text/javascript;base64,'+Buffer.from(await readFile(new URL('./console/lang.js',import.meta.url),'utf8')).toString('base64');
const loadView=async(name,extra)=>import('data:text/javascript;base64,'+Buffer.from((await readFile(new URL('./console/'+name,import.meta.url),'utf8')).replace("'/static/views.js'",JSON.stringify(viewsURL)).replaceAll("'/static/lang.js'",JSON.stringify(languageURL))+extra).toString('base64'));
const design=await loadView('design.js','\nexport {draftPanel,thread};');
const current={id:'d1',revision:1,ready:false,body:{design:'설계 본문',tasks:[{id:'t2',title:'둘째',deps:['t1'],touches:['b.go']},{id:'t1',title:'첫째',deps:[],touches:['a.go']}]}};
table=draw(design.draftPanel([{id:'d1',title:'초안'}],'tasks',current),'design-tasks');
frame(table,['id','title','deps','touches'],'id');
assert.deepEqual(table.querySelectorAll('th').map(head=>head.textContent),['id','제목','deps','touches']);
assert.deepEqual(values(table,'title'),['둘째','첫째']);
click(table,'title');assert.deepEqual(values(table,'title'),['둘째','첫째']);assert.equal(mark(table,'title'),'ascending');
click(table,'title');assert.deepEqual(values(table,'title'),['첫째','둘째']);assert.equal(mark(table,'title'),'descending');
click(table,'title');assert.deepEqual(values(table,'title'),['둘째','첫째'],'the third press restores the draft order');
assert.equal(table.querySelectorAll('th .column-sort')[0].querySelector('.chevron'),null,'the default draft order shows no chevron');
click(table,'title');assert.ok(table.querySelector('th[data-col="title"] .column-sort').querySelector('.chevron').querySelector('svg'),'a sorted draft head shows its direction arrow');
console.log('PASS design tasks: the draft Task tab renders the shared design-tasks frame with its head, boundary, three-state order and direction chevron');
const designMD=design.draftPanel([],'design',{...current,body:{design:mdA}});
const threadMD=design.thread({chat:{id:7},drafts:[],turns:[{id:71,text:'one',answer:mdA},{id:72,text:'two',answer:mdA}]},null,null,'A').messages;
const otherThreadMD=design.thread({chat:{id:7},drafts:[],turns:[{id:71,text:'one',answer:mdA}]},null,null,'B').messages;
draw(designMD+threadMD+otherThreadMD,'markdown');
const designIDs=dom.root.querySelectorAll('[data-table="markdown"]').map(node=>node.id);
assert.ok(designIDs.every(Boolean),'draft and conversation answers supply Markdown scopes');
assert.equal(new Set(designIDs).size,4,'each design text owner, including the same turn ID in another project, has an independent scope');
const theme=await loadView('theme.js','\nexport {sample};');
table=draw(theme.sample(),'theme-sample');
frame(table,['task','status'],'task');
assert.deepEqual(table.querySelectorAll('th').map(head=>head.textContent),['작업','상태']);
const hasClass=(node,name)=>node.className.split(' ').includes(name);
assert.equal(hasClass(rows(table)[0],'group'),true,'the sample opens with its group row');
click(table,'task');assert.equal(hasClass(rows(table)[0],'group'),true,'sorting keeps the sample group row in place');
assert.ok(table.querySelector('th[data-col="task"] .column-sort').querySelector('.chevron').querySelector('svg'),'the sorted sample head shows its direction arrow');
const sampleTask=n=>rows(table)[n].querySelector('[data-col="task"]').textContent;
assert.deepEqual([1,2,3,4].map(sampleTask),['선택 행','실행 중 행','일반 행','hover 행'],'only the four data rows sort, in Korean order');
assert.equal(rows(table).length,5);
assert.equal(hasClass(rows(table)[1],'theme-selected'),true,'the sorted sample keeps its selected row');
click(table,'task');assert.deepEqual([1,2,3,4].map(sampleTask),['hover 행','일반 행','실행 중 행','선택 행'],'sample descending order');
click(table,'task');assert.deepEqual([1,2,3,4].map(sampleTask),['실행 중 행','hover 행','선택 행','일반 행'],'sample default order');
assert.equal(hasClass(rows(table)[0],'group'),true);
console.log('PASS theme sample: the settings sample renders the shared theme-sample frame, its group row stays in place through three-state sorting of four data rows, and its head shows the direction chevron');
console.log(`Environment: ${process.version} ${process.platform}/${process.arch}; shipped views.js/table.js/design.js/theme.js, restart_dom fixture; browser layout NOT tested`);
