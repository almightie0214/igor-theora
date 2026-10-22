import assert from 'node:assert/strict';
import {boot,run,flush,move,$,document,html,Element,response,requests,rows,goals,push,V,storage,context,location} from './console_dom_fixture.mjs';

async function checkDetail() {
 const prior=structuredClone(rows[0]),g=structuredClone(goals[0]);
 const hostile='<script>bad</script> " onmouseover="bad';
 Object.assign(rows[0],{brief:{why:hostile,what:hostile,how:hostile},before:['before'],after:['after'],related:[{...rows[0],id:'before',seq:8},{...rows[0],id:'after',seq:9}]});
 run("detailTab('log');$('raw').setAttribute('aria-pressed','false')");goals[0].design='';goals[0].spec='**Goal spec fallback**';goals[0].tasks=[{...rows[0],status:'done'},{...rows[0],id:'later',seq:2,status:'ready'}];
 await move('/task/g/t');
 const input=$('task-message');input.value='draft untouched';input.selectionStart=2;input.selectionEnd=7;input.focus();
 rows[0].status='running';rows[0].stage='goal_review';
 await run('refreshTask(state.serial)');
 assert.equal($('task-message'),input);assert.equal(input.value,'draft untouched');assert.equal(input.selectionStart,2);assert.equal(input.selectionEnd,7);
 assert.equal(document.querySelector('#task-compose [data-action="tell"]').hidden,true);
 // The stage is represented in the run table (detailFacts deliberately shows status only).
 rows[0].runs=[{id:99,stage:'goal_review',status:'running',round:1}];await run('refreshTask(state.serial)');
 const taskTab=document.querySelector('[data-detail-tab="task"]');taskTab.click();await flush();
 assert.equal(storage.get('detailTab'),'task');assert.equal(taskTab.getAttribute('aria-selected'),'true');assert.equal($('raw').hidden,true);
 const overview=$('overview-data');assert.deepEqual(overview.querySelectorAll('.task-brief tbody th').map(n=>n.textContent),['왜','무엇을','어떻게','누가','언제','어디서']);
 for(const cell of overview.querySelectorAll('.task-brief td').slice(0,3)){assert.equal(cell.textContent,hostile);assert.equal(cell.querySelector('script'),null);assert.equal(cell.querySelector('[onmouseover]'),null);}
 assert.match(overview.textContent,/theora\/g\/t\/a0/);assert.match(overview.textContent,/Goal 리뷰/);
 assert.deepEqual(overview.querySelectorAll('[data-task]').map(n=>n.dataset.task),['A/g/before','A/g/after']);
 assert.equal(overview.querySelector('[data-action="goal-close"]'),null);
 for(const goal of [{summary:'Summary fallback'},{title:'Title fallback'},{}]) {
  const root=new Element();root.innerHTML=V.taskOverviewData({...rows[0],brief:null},goal);
  assert.equal(root.querySelectorAll('.task-brief td')[0].textContent,goal.summary||goal.title||rows[0].goal_title);
  assert.equal(root.querySelectorAll('.task-brief td')[1].textContent,rows[0].title);
  assert.equal(root.querySelectorAll('.task-brief td')[2].textContent,'spec 원문 참고');
 }
 // Escaping on detail slugs, related links, Goal checklist/issue URL and done rows.
 const escaped=new Element(),odd={...rows[0],id:hostile,goal:hostile,title:hostile,goal_title:hostile,spec:hostile,touches:[hostile],merged_commit:hostile,before:[hostile],after:[],related:[]};
 for(const markup of [V.taskOverviewData(odd,{}),V.detailFacts(odd),V.taskRow(odd,[odd]),V.goalTaskRow(odd,[odd]),V.doneTable({view:'tasks',rows:[odd],groups:[],page:1,total:1})]) {
  escaped.innerHTML=markup;assert.equal(escaped.querySelector('script'),null);assert.equal(escaped.querySelector('[onmouseover]'),null);assert.ok(escaped.textContent.includes(hostile));
 }
 for(const url of ['https://example.invalid/?q=" onmouseover="bad','javascript:bad','data:text/html,bad']) {
  escaped.innerHTML=V.goalOverview({...goals[0],title:hostile,summary:hostile,issue:1,tasks:[odd]},'',url);
  assert.equal(escaped.querySelector('script'),null);assert.equal(escaped.querySelector('[onmouseover]'),null);
  const link=escaped.querySelector('a');assert.equal(!!link,url.startsWith('https:'));if(link){assert.equal(link.getAttribute('href'),url);assert.equal(link.getAttribute('rel'),'noopener noreferrer');}
 }
 escaped.innerHTML=V.doneTable({view:'tasks',rows:[odd],groups:[],page:1,total:1});assert.equal(escaped.querySelector('tr[data-task]').getAttribute('role'),'button');
 escaped.innerHTML=V.taskOverviewData({...rows[0],brief:Object.fromEntries(['why','what','how'].map(key=>[key,hostile+' [unsafe](javascript:bad)']))},{});
 for(const cell of escaped.querySelectorAll('.task-brief td').slice(0,3)){assert.equal(cell.querySelector('a'),null);assert.equal(cell.querySelector('script'),null);assert.ok(cell.textContent.includes(hostile));}
 const start=requests.filter(p=>p.startsWith('/api/goal/g?')).length;
 document.querySelector('[data-detail-tab="goal"]').click();await flush();
 const goalTab=$('detail-goal');assert.ok(goalTab.querySelector('[data-action="goal-close"]'));assert.match(goalTab.textContent,/\[x\].*\[ \]/);assert.match(goalTab.textContent,/Goal spec fallback/);
 assert.equal(goalTab.querySelector('li.selected').dataset.task,'A/g/t');
 document.querySelector('[data-detail-tab="task"]').click();document.querySelector('[data-detail-tab="goal"]').click();await flush();
 assert.equal(requests.filter(p=>p.startsWith('/api/goal/g?')).length,start+1);
 await $('log-copy').onclick();assert.equal(context.copied,goalTab.textContent);
 document.querySelector('[data-detail-tab="log"]').click();assert.equal($('raw').hidden,false);assert.equal($('raw').getAttribute('aria-label'),'원본 보기');
 $('raw').click();await flush();assert.equal($('raw').getAttribute('aria-pressed'),'true');$('raw').click();await flush();assert.equal($('raw').getAttribute('aria-pressed'),'false');
 boot(location.href);await flush();assert.equal(run('state.detailTab'),'log');
 // Contract 0 stopped Goal controls, chips and pending labels remain observable.
 goals[0].stopped=true;rows[0].status='ready';rows[0].goal_stopped=true;
 await move('/tasks?project=A&view=goals');assert.match($('goal-board').textContent,/종료됨/);
 const fold=document.querySelector('[data-goal-group="A/g"]');assert.equal(fold.getAttribute('aria-expanded'),'true');fold.click();assert.equal(document.querySelector('[data-goal-group="A/g"]').getAttribute('aria-expanded'),'false');
 const group=document.querySelector('[data-goal-group="A/g"]');group.click();
 assert.equal(document.querySelector('[aria-label="보드 보기"]').getAttribute('aria-label'),'보드 보기');
 const original=context.fetch;let release;
 context.fetch=async(path,options)=>new URL(path,location).pathname==='/run/goal'?new Promise(resolve=>{release=()=>resolve(response({}));}):original(path,options);
 for(const [action,label,stopped] of [['goal-start','시작 중…',true],['goal-stop','종료 중…',false]]) {
  goals[0].stopped=stopped;await push();document.querySelector('[data-action="'+action+'"]').click();await flush();
  let pending=document.querySelector('[data-action="'+action+'"]');assert.equal(pending.getAttribute('aria-busy'),'true');assert.ok(pending.hasAttribute('disabled'));assert.equal(pending.dataset.appLabel,label);
  await run('goalBoard()');assert.equal(document.querySelector('[data-action="'+action+'"]').getAttribute('aria-busy'),'true');release();await flush();assert.equal(run('state.goalPending'),null);
 }
 context.fetch=original;goals[0].stopped=true;await push();
 const root=new Element();root.innerHTML=V.taskRow(rows[0],rows);assert.match(root.textContent,/Goal 종료됨 · Goal을 시작하면 진행/);
 await move('/tasks?project=A&view=graph');assert.match(document.querySelector('.graph-label').textContent,/종료됨/);
 const node=document.querySelector('.graph-node');assert.equal(node.getAttribute('role'),'button');assert.equal(node.getAttribute('aria-pressed'),'false');
 node.click();await flush();assert.equal(node.getAttribute('aria-pressed'),'true');
 for(const key of Object.keys(rows[0]))delete rows[0][key];Object.assign(rows[0],prior);for(const key of Object.keys(goals[0]))delete goals[0][key];Object.assign(goals[0],g);storage.set('detailTab','log');
 console.log('PASS detail: tab storage/ARIA, Goal single read/checklist/spec, brief escaping/fallback/order/links, copy/raw toggle, stable draft, review tell hidden; contract 0 stopped/pending/fold/graph states');
}
await checkDetail();
