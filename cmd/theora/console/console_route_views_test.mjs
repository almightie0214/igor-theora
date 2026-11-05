import assert from 'node:assert/strict';
import {run,flush,move,dispatch,$,document,counts,rows,goals,projects,row,push,V,location,visibleKeys,apiOverrides} from './console_dom_fixture.mjs';

async function checkViews() {
 const labels=rows.map((t,i)=>[t.title,t.goal_title,goals[i].title]);
 for(const [i,t] of rows.entries()){t.title='Identical Task';t.goal_title='Identical Goal';goals[i].title='Identical Goal';}
 for(const [scope,q,expected] of [['','',['A/g/t','B/g/t']],['A','',['A/g/t']],['B','',['B/g/t']],['','Beta',['B/g/t']],['','absent',[]]]) {
  await move('/tasks?'+new URLSearchParams({project:scope,q,view:'status'}));
  for(const view of ['status','goals','graph']) {
   document.querySelector(`[data-board-view="${view}"]`).click();await flush();
   assert.deepEqual(visibleKeys().sort(),[...expected].sort(),`${view} scope=${scope} q=${q}`);
   assert.equal(location.searchParams.get('project'),scope);assert.equal(location.searchParams.get('q'),q);
   assert.equal($('project-filter').value,scope);assert.equal($('search').value,q);
   assert.equal(run('state.snapshot.engine.state'),'stopped');assert.equal(run('state.snapshot.project.name'),'Alpha');assert.equal(run('state.snapshot.counts.ready'),1);assert.equal($('quota-card').title,'사용현황');
   for(const status of ['pending','blocked'])assert.equal(document.querySelector(`[data-count="${status}"] strong`).textContent,String(expected.filter(k=>V.taskStatus(rows.find(t=>V.taskKey(t)===k))===status).length));
   for(const key of expected){
    const name=projects.find(p=>p.id===key.split('/')[0]).name, row=document.querySelector('#content tr[data-task="'+key+'"], #board-graph [data-task="'+key+'"]');
    if(view==='status')assert.equal(row.querySelector('[data-col="goal"] .mono').dataset.tip,name,`${view} scope=${scope} row ${key} project name`);
    else if(view==='goals') {
     const heading=document.querySelector(`[data-goal-group="${key.split('/').slice(0,2).join('/')}"]`);
     assert.ok(heading.getAttribute('aria-label').includes(name),'Goal ID access name identifies its project');
     assert.ok(heading.dataset.tip.includes(name),'Goal ID tooltip identifies its project');
    } else assert.equal($('content').textContent.includes(name),true,`${view} names the project in its heading`);
   }
  }
 }
 for(const [i,t] of rows.entries())[t.title,t.goal_title,goals[i].title]=labels[i];
 rows[1].goal_title='Unique Goalword';rows[1].project_name='OutsideName';
 for(const q of ['Goalword','OutsideName'])for(const view of ['status','goals','graph']) {
  await move('/tasks?'+new URLSearchParams({q,view}));assert.deepEqual(visibleKeys(),['B/g/t'],`${view} must use server Goal/project search semantics`);
 }
 rows[1].goal_title='Beta Goal';rows[1].project_name='Beta';
 rows.push({...rows[1],id:'finished',title:'Completed in open Goal',status:'done',seq:2});
 for(const view of ['goals','graph']) {
  await move('/tasks?project=B&view='+view);assert.ok(visibleKeys().includes('B/g/finished'),'done row in open Goal comes from read projection');
 }
 rows.pop();
 goals[1].status='closed';goals[1].tasks=[rows[1]];rows[1].status='done';await move('/tasks?project=B&view=goals');
 document.querySelector('[data-goal-group="@finished"]').click();await flush();document.querySelector('[data-goal-group="B/g"]').click();await flush();
 assert.deepEqual(visibleKeys(),['B/g/t']);rows[1].title='Fresh closed Goal Task';await push();await run('readPanels({project:"B",tables:["tasks"]})');await flush();assert.match($('content').textContent,/Fresh closed Goal Task/);
 goals[1].status='open';rows[1].status='blocked';rows[1].title='Beta Task';
 await move('/tasks?view=status&goal=B/g');
 for(const view of ['status','goals','graph']) {
  document.querySelector(`[data-board-view="${view}"]`).click();await flush();assert.deepEqual(visibleKeys().sort(),['A/g/t','B/g/t']);assert.equal(location.searchParams.has('goal'),false);
 }
 const measure=n=>({recorded:n,confirmed:n,confirmed_n:1});
 const aggregate={tokens:Object.fromEntries(['input','uncached','cached','output','write','write_5m','write_1h','input_output'].map(k=>[k,measure(20)])),hit:.5,reuse:.2,hit_input:20,hit_cached:10,reuse_sum:.2,coverage:{total:1,hit_n:1,hit_m:1,reuse_n:1,reuse_m:1}};
 const usage={available:true,home_available:true,as_of:'2026-01-01T00:00:00Z',from:'2026-01-01T00:00:00Z',to:'2026-01-02T00:00:00Z',zone:'UTC',by:'goal',facets:{},filters:{},quotas:[],series:[],relations:[],total:aggregate,rows:[{...aggregate,tokens:{...aggregate.tokens},key:'A/g'}]};
 apiOverrides.set('/api/usage',usage);await move('/usage');
 const usageTable=()=>document.querySelector('[data-table="usage-analysis"]');
 const widths=table=>table.querySelectorAll('col').map(col=>Number(col.getAttribute('width')));
 const original=usageTable(),handle=original.querySelector('.column-size'),initial=widths(original);
 const oldScroll=original.closest('.table-scroll');oldScroll.scrollLeft=120;
 dispatch('scroll',{target:oldScroll});
 dispatch('pointerdown',{target:handle,button:0,pointerId:27,clientX:100});
 assert.equal(document.documentElement.hasPointerCapture(27),true);assert.equal(handle.hasPointerCapture(27),false);
 dispatch('pointermove',{target:document.documentElement,pointerId:27,clientX:110});
 const working=widths(original);assert.equal(working[0],initial[0]+10);
 usage.rows[0].tokens.output=measure(40);
 await run('readPanels({project:currentProject(),tables:["usage"]})');await flush();
 const replacement=usageTable();
 assert.notEqual(replacement,original);assert.equal(handle.isConnected,false);
 assert.equal(oldScroll.isConnected,false);assert.equal(oldScroll.scrollLeft,0,'a removed scroll box cannot supply the previous scroll offset');
 assert.deepEqual(widths(replacement),working,'the observer must adopt working widths before the next pointer move');
 assert.equal(replacement.dataset.sizing,'true');assert.equal(replacement.closest('.table-scroll').scrollLeft,120);
 assert.equal(replacement.querySelector('td[data-col="output"] summary').textContent,'40');
 dispatch('pointermove',{target:document.documentElement,pointerId:27,clientX:125});
 assert.equal(widths(replacement)[0],initial[0]+25,'a detached handle must not end the drag');
 const committed=widths(replacement);
 dispatch('pointerup',{target:document.documentElement,pointerId:27,clientX:125});await flush();
 assert.equal(document.documentElement.hasPointerCapture(27),false);assert.equal(replacement.hasAttribute('data-sizing'),false);
 usage.rows[0].tokens.output=measure(50);
 await run('readPanels({project:currentProject(),tables:["usage"]})');await flush();
 assert.notEqual(usageTable(),replacement);assert.deepEqual(widths(usageTable()),committed,'the next live redraw must keep every committed column width');
 assert.equal(usageTable().closest('.table-scroll').scrollLeft,120);
 assert.equal(usageTable().querySelector('td[data-col="output"] summary').textContent,'50');
 apiOverrides.delete('/api/usage');await move('/tasks?view=status');
 console.log('PASS project views: same A/B Goal+Task IDs, project/Goal origin, filters, Goal/project search, counts, done rows and scope across view switches; /usage table replacement during pointer sizing retains working widths, scroll and root capture, subsequent move/up and committed redraw widths');
}
await checkViews();
