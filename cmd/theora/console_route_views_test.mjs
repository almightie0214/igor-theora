import assert from 'node:assert/strict';
import {run,flush,move,$,document,counts,rows,goals,projects,row,push,V,location,visibleKeys} from './console_dom_fixture.mjs';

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
   assert.equal(run('state.snapshot.engine.state'),'stopped');assert.equal(run('state.snapshot.project.name'),'Alpha');assert.equal(run('state.snapshot.counts.ready'),1);assert.match($('run-mode').textContent,/Alpha/);assert.match($('quota-card').title,/Alpha/);
   for(const status of ['pending','blocked'])assert.equal(document.querySelector(`[data-count="${status}"] strong`).textContent,String(expected.filter(k=>V.taskStatus(rows.find(t=>V.taskKey(t)===k))===status).length));
   // A board spanning every project names each row's project; one project's board does not repeat it.
   for(const key of expected){
    const name=projects.find(p=>p.id===key.split('/')[0]).name, row=document.querySelector('#content tr[data-task="'+key+'"], #board-graph [data-task="'+key+'"]');
    if(view==='status')assert.equal(row.textContent.includes(name),!scope,`${view} scope=${scope} row ${key} project name`);
    else assert.equal($('content').textContent.includes(name),true,`${view} names the project in its heading`);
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
 goals[1].status='closed';rows[1].status='done';await move('/tasks?project=B&view=goals');
 document.querySelector('[data-goal-group="@finished"]').click();await flush();document.querySelector('[data-goal-group="B/g"]').click();await flush();
 assert.deepEqual(visibleKeys(),['B/g/t']);rows[1].title='Fresh closed Goal Task';await push();assert.match($('content').textContent,/Fresh closed Goal Task/);
 goals[1].status='open';rows[1].status='blocked';rows[1].title='Beta Task';
 await move('/tasks?view=status&goal=B/g');
 for(const view of ['status','goals','graph']) {
  document.querySelector(`[data-board-view="${view}"]`).click();await flush();assert.deepEqual(visibleKeys().sort(),['A/g/t','B/g/t']);assert.equal(location.searchParams.has('goal'),false);
 }
 console.log('PASS project views: same A/B Goal+Task IDs, project/Goal origin, filters, Goal/project search, counts, done rows and scope across view switches');
}
await checkViews();
