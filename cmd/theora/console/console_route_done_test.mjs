import assert from 'node:assert/strict';
import {boot,run,flush,move,dispatch,$,document,counts,requests,rows,goals,projects,row,push,storage,tick,location,back,setDoneRows,getDoneRows,setSlow} from './console_dom_fixture.mjs';

async function checkDoneViews() {
 setDoneRows(projects.flatMap(p=>[
  ...Array.from({length:60},(_,i)=>({...row(p),id:'t'+String(i).padStart(2,'0'),seq:i+1,goal:i<55?'g':'z',goal_seq:i<55?2:10,status:'done',title:p.name+' finished '+i,spec:'needle keep',attempt:i%4,merged_commit:'0123456789abcdef',updated_at:new Date(2026,0,1,0,i+(p.id==='B'?100:0)).toISOString()})),
  ...Array.from({length:53},(_,i)=>({...row(p),goal:'extra'+i,goal_seq:20+i,id:'x',seq:100+i,status:'done',title:'extra '+i,spec:'needle',updated_at:'2025-01-01T00:00:00Z'}))
 ]),projects.flatMap(p=>[
  {project:p.id,goal:'g',goal_status:'open',goal_done:55,goal_total:56,completed_at:'',activity_at:new Date(2026,0,1,0,54+(p.id==='B'?100:0)).toISOString()},
  {project:p.id,goal:'z',goal_status:'done',goal_done:5,goal_total:5,completed_at:new Date(2026,0,1,0,59+(p.id==='B'?100:0)).toISOString(),activity_at:new Date(2026,0,1,0,59+(p.id==='B'?100:0)).toISOString()},
  ...Array.from({length:53},(_,i)=>({project:p.id,goal:'extra'+i,goal_status:'done',goal_done:1,goal_total:1,completed_at:'2025-01-01T00:00:00Z',activity_at:'2025-01-01T00:00:00Z'}))
 ]));
 const keys=()=>document.querySelectorAll('.done-table tr[data-task]').map(t=>t.dataset.task);
 const groups=()=>document.querySelectorAll('[data-done-goal]');
 const goal=key=>groups().find(g=>g.dataset.doneGoal===key);
 const sort=col=>document.querySelector('[data-sort="'+col+'"]');
 const keypress=(key,target)=>{let prevented=false;dispatch('keydown',{target,key,preventDefault(){prevented=true;}});return prevented;};
 await move('/done');assert.equal(run('state.doneView'),'goals');assert.equal(keys().length,0);assert.equal(groups().length,50);
 assert.ok(groups().every(g=>g.getAttribute('aria-expanded')==='false'));
 assert.deepEqual(document.querySelectorAll('[data-done-view]').map(b=>b.textContent),['Goal별','Task별']);
 assert.equal(document.querySelector('[data-done-view="goals"]').getAttribute('aria-pressed'),'true');
 assert.ok($('content').textContent.includes('1–50 / 110 Goal'));
 goal('B/z').click();goal('B/g').click();assert.equal(keys().length,60);assert.equal($('detail').hidden,true);
 const body=goal('B/z').parent;
 for(const key of ['B/z','B/g']){const n=body.children.indexOf(goal(key));assert.equal(body.children[n+1].dataset.task.split('/').slice(0,2).join('/'),key);}
 assert.deepEqual(document.querySelectorAll('.done-table th').map(h=>h.querySelector('.column-label').textContent),['ID','제목','시도','Commit','완료']);
 assert.equal(goal('B/g').querySelector('[data-col="goal"]').textContent,'BE-2');
 assert.equal(goal('B/g').querySelector('[data-col="goal"] [title]').getAttribute('title'),'Beta');
 assert.equal(document.querySelector('[data-column-filter="goal"]').getAttribute('aria-label'),'ID 필터');
 assert.equal(goal('B/g').querySelector('[data-col="task"]').textContent,'Beta Goal');
 assert.equal(goal('B/g').querySelector('[data-col="completed"]').textContent,'55/56');
 assert.equal(document.querySelector('.done-table tr[data-task] td[data-col="goal"]').textContent,'T-60');
 assert.equal(document.querySelector('.done-table tr[data-task] td[data-col="task"]').textContent,'Beta finished 59');
 goal('B/z').click();assert.equal(keys().length,55);assert.equal(goal('B/g').getAttribute('aria-expanded'),'true');
 const title=()=>goal('B/z').querySelector('.full-title');
 assert.equal(title().getAttribute('tabindex'),'0');assert.ok(title().getAttribute('title'));
 title().focus();assert.equal(keypress('Enter',title()),true);assert.equal(keys().length,60);assert.equal(document.activeElement,goal('B/z'));
 title().focus();assert.equal(keypress(' ',title()),true);assert.equal(keys().length,55);assert.equal(document.activeElement,goal('B/z'));
 title().focus();title().click();assert.equal(keys().length,60);assert.equal(document.activeElement,goal('B/z'));
 keypress('Enter',document.activeElement);assert.equal(keys().length,55);assert.equal(document.activeElement,goal('B/z'));
 keypress(' ',document.activeElement);assert.equal(keys().length,60);keypress('Enter',document.activeElement);assert.equal(keys().length,55);
 goal('B/z').focus();assert.equal(keypress('Enter',goal('B/z')),true);assert.equal(document.activeElement,goal('B/z'));assert.equal(keys().length,60);
 keypress('Enter',goal('B/z'));assert.equal(document.activeElement,goal('B/z'));assert.equal(keys().length,55);
 assert.equal(keypress(' ',goal('B/z')),true);assert.equal(keys().length,60);
 {
  const query=()=>new URL(requests.at(-1),location).searchParams;
  const mark=column=>sort(column).closest('th').getAttribute('aria-sort');
  sort('attempt').click();await flush();assert.equal(query().get('sort'),'attempt');assert.equal(query().get('dir'),'desc');assert.equal(mark('attempt'),'descending');
  sort('attempt').click();await flush();assert.equal(query().get('dir'),'asc');assert.equal(mark('attempt'),'ascending');
  sort('attempt').click();await flush();assert.equal(query().get('sort'),'completed');assert.equal(query().get('dir'),'desc','the third attempt press must return to the default order');
  assert.equal(mark('attempt'),'none');assert.equal(mark('completed'),'descending','the default order marks its default column');
  sort('completed').click();await flush();assert.equal(query().get('sort'),'completed');assert.equal(query().get('dir'),'desc');assert.equal(mark('completed'),'descending');
  sort('completed').click();await flush();assert.equal(query().get('dir'),'asc');assert.equal(mark('completed'),'ascending');
  sort('completed').click();await flush();assert.equal(query().get('dir'),'desc');assert.equal(mark('completed'),'descending');
  sort('completed').click();await flush();assert.equal(query().get('dir'),'desc','the fourth completed press starts descending again');
  sort('completed').click();await flush();assert.equal(query().get('dir'),'asc','the fifth completed press reverses');
 }
 sort('goal').focus();sort('goal').click();await flush();assert.equal(location.searchParams.get('sort'),null);assert.equal(location.searchParams.get('dir'),null);assert.match(requests.at(-1),/sort=goal&dir=asc/);
 assert.equal(sort('goal').closest('th').getAttribute('aria-sort'),'ascending');assert.equal(document.activeElement,sort('goal'));
 assert.deepEqual(groups().slice(0,4).map(g=>g.dataset.doneGoal),['A/g','B/g','A/z','B/z']);
 assert.deepEqual(keys().slice(0,3),['B/g/t54','B/g/t53','B/g/t52']);
 sort('goal').click();await flush();assert.equal(run('state.tableOrders.done.dir'),'desc');assert.equal(location.searchParams.get('dir'),null);assert.equal(sort('goal').closest('th').getAttribute('aria-sort'),'descending');assert.equal(document.activeElement,sort('goal'));
 sort('attempt').click();await flush();assert.equal(run('state.tableOrders.done.dir'),'desc');assert.equal(location.searchParams.get('dir'),null);
 sort('task').click();await flush();assert.equal(run('state.tableOrders.done.dir'),'asc');assert.equal(location.searchParams.get('dir'),null);
 sort('completed').click();await flush();assert.equal(run('state.tableOrders.done.dir'),'desc');assert.equal(location.searchParams.get('dir'),null);
 const before=location.href;const handle=document.querySelector('[data-size="goal"]');handle.getBoundingClientRect=()=>({width:240});
 keypress('ArrowRight',handle);dispatch('keyup',{target:handle,key:'ArrowRight'});assert.equal(location.href,before);
 document.querySelector('[data-done-view="tasks"]').click();await flush();assert.equal(groups().length,0);assert.equal(keys().length,50);assert.equal(keys()[0],'B/z/t59');
 assert.deepEqual(document.querySelectorAll('.done-table th').map(h=>h.querySelector('.column-label').textContent),['Goal','ID','제목','시도','Commit','완료']);
 assert.equal(document.querySelector('.done-table tr[data-task] td[data-col="id"]').textContent,'T-60');
 assert.equal(document.querySelector('.done-table tr[data-task] td[data-col="goal"]').textContent,'BE-10Beta Goal');
 assert.ok(storage.has('theora.table.done-goals'));assert.equal(storage.has('theora.table.done'),false);
 assert.equal(location.searchParams.get('view'),'tasks');assert.equal(location.searchParams.get('page'),'1');assert.equal(location.searchParams.get('sort'),null);assert.equal(run('state.tableOrders.done.sort'),'completed');
 sort('goal').click();await flush();assert.equal(keys()[0],'A/g/t00');
 document.querySelector('[data-done-view="goals"]').click();await flush();assert.equal(goal('B/g').getAttribute('aria-expanded'),'true');
 $('next').onclick();await flush();$('prev').onclick();await flush();assert.equal(goal('B/g').getAttribute('aria-expanded'),'true');assert.equal(run('state.tableOrders.done.sort'),'goal');assert.match(requests.at(-1),/sort=goal&dir=asc/);
 $('search').value='keep';$('search').oninput();await flush();assert.equal(goal('B/g').getAttribute('aria-expanded'),'true');
 $('project-filter').value='B';$('project-filter').onchange();await flush();assert.equal(goal('B/g').getAttribute('aria-expanded'),'true');assert.equal(run('state.tableOrders.done.sort'),'');assert.equal(run('state.tableOrders.done.dir'),'','a scope change returns the table to its default order');
 getDoneRows().find(t=>t.project==='B'&&t.id==='t00').title='Changed during refresh';goal('B/g').querySelector('.full-title').focus();await tick();assert.equal(goal('B/g').getAttribute('aria-expanded'),'true');assert.equal(document.activeElement,goal('B/g'));
 const old={sort:'task'};setSlow(old);sort('task').click();await flush();assert.equal(typeof old.release,'function');sort('attempt').click();await flush();old.release();await flush();assert.equal(location.searchParams.get('sort'),null);assert.equal(run('state.tableOrders.done.sort'),'attempt');assert.equal(sort('attempt').closest('th').getAttribute('aria-sort'),'descending');
 const el=document.querySelector('[data-size="goal"]'),oldTable=el.closest('table');
 const widths=table=>table.querySelectorAll('col').map(col=>Number(col.getAttribute('width')));
 const initial=widths(oldTable);
 dispatch('pointerdown',{target:el,button:0,pointerId:1,clientX:0});
 dispatch('pointermove',{target:document.documentElement,pointerId:1,clientX:10});
 const working=widths(oldTable);assert.equal(working[0],initial[0]+10);
 getDoneRows().find(t=>t.project==='B'&&t.id==='t00').title='Changed while sizing history';
 await push();const nextTable=document.querySelector('.done-table');
 assert.notEqual(nextTable,oldTable,'history must redraw changed data during column sizing');
 assert.ok(nextTable.textContent.includes('Changed while sizing history'));
 assert.deepEqual(widths(nextTable),working,'history redraw must keep the in-progress widths');
 assert.equal(nextTable.dataset.sizing,'true');assert.equal(document.documentElement.hasPointerCapture(1),true);
 dispatch('pointerup',{target:document.documentElement,pointerId:1,clientX:10});await flush();
 assert.equal(nextTable.hasAttribute('data-sizing'),false);assert.equal(document.documentElement.hasPointerCapture(1),false);
 assert.equal(goal('B/g').getAttribute('aria-expanded'),'true');assert.equal(sort('attempt').closest('th').getAttribute('aria-sort'),'descending');
 await move('/done?q=keep&view=tasks&page=2');
 assert.equal(document.querySelectorAll('[data-column-filter]').length,1);
 dispatch('pointerdown',{target:document.querySelector('[data-column-filter="goal"]'),button:0});
 document.querySelector('[data-column-filter="goal"]').click();
 let input=document.querySelector('.column-menu input');assert.equal(document.activeElement,input);
 assert.equal(input.getAttribute('role'),'combobox');assert.equal(input.getAttribute('aria-autocomplete'),'list');
 assert.equal(document.querySelector('.column-menu [role="listbox"]').getAttribute('aria-multiselectable'),'true');
 assert.equal(run('state.columnMenu.options.length'),4);
 assert.equal(document.querySelector('[data-column-value="B/g"] small').textContent,'55');
 input.value='bEtA';dispatch('input',{target:input});assert.equal(run('state.columnMenu.options.length'),2);
 keypress('ArrowDown',input);keypress('Enter',input);await flush();
 assert.equal(run('state.page'),1);assert.equal(run('state.browse.total'),55);assert.equal(keys().length,50);
 assert.ok(keys().every(k=>k.startsWith('B/g/')));assert.equal(document.activeElement,input);
 assert.equal(document.querySelector('[data-column-filter]').getAttribute('aria-expanded'),'true');
 assert.match(document.querySelector('[data-column-filter]').getAttribute('aria-label'),/1개 선택/);
 assert.equal(document.querySelector('[data-column-filter]').getAttribute('aria-pressed'),'true');
 assert.deepEqual(new URL(requests.at(-1),location).searchParams.getAll('goal'),['B/g']);assert.equal(location.searchParams.has('goal'),false);
 input.value='Alpha';dispatch('input',{target:input});keypress('ArrowDown',input);keypress(' ',input);await flush();
 assert.equal(run('state.browse.total'),110);assert.match(document.querySelector('[data-column-filter]').getAttribute('aria-label'),/2개 선택/);
 assert.deepEqual(new URL(requests.at(-1),location).searchParams.getAll('goal'),['B/g','A/g']);
 keypress('Escape',input);assert.equal(document.querySelector('.column-menu'),null);assert.equal(document.activeElement,document.querySelector('[data-column-filter]'));
 $('next').onclick();await flush();assert.equal(run('state.page'),2);assert.equal(run('state.browse.total'),110);
 sort('goal').click();await flush();assert.equal(run('state.page'),1);assert.equal(keys()[0],'A/g/t00');
 document.querySelector('.done-table tr[data-task]').click();await flush();$('close-detail').onclick();await flush();assert.equal(run('state.tableOrders.done.filters.goal.size'),2);
 document.querySelector('[data-done-view="goals"]').click();await flush();assert.equal(groups().length,2);assert.equal(run('state.browse.total'),2);
 document.querySelector('[data-column-filter]').click();input=document.querySelector('.column-menu input');
 assert.equal(document.querySelector('[data-column-value="A/g"] small').textContent,'55');
 const removed=getDoneRows().filter(t=>t.project==='B'&&t.goal==='g');setDoneRows(getDoneRows().filter(t=>!removed.includes(t)));
 await tick();assert.equal(document.activeElement,input);assert.equal(groups().length,1);
 assert.equal(document.querySelector('[data-column-value="B/g"]').getAttribute('aria-selected'),'true');
 assert.equal(document.querySelector('[data-column-value="B/g"] small').textContent,'0');
 assert.equal(document.querySelector('[data-column-value="B/g"]').classList.contains('zero'),true);
 document.querySelector('[data-column-clear]').click();await flush();assert.equal(run('state.tableOrders.done.filters.goal.size'),0);assert.equal(groups().length,3);
 assert.equal(document.querySelector('[data-column-filter]').getAttribute('aria-pressed'),'false');
 document.body.click();assert.equal(document.querySelector('.column-menu'),null);assert.equal(document.activeElement,document.querySelector('[data-column-filter]'));
 getDoneRows().push(...removed);
 document.querySelector('[data-column-filter]').click();document.querySelector('[data-column-value="A/g"]').click();await flush();
 document.querySelector('[data-done-view="tasks"]').click();await flush();assert.equal(run('state.browse.total'),55);
 $('search').value='no match';$('search').oninput();await flush();assert.ok($('content').textContent.includes('일치하는 Task가 없습니다.'));
 document.querySelector('[data-column-filter]').click();assert.equal(document.querySelector('[data-column-value="A/g"] small').textContent,'0');
 keypress('Escape',document.activeElement);assert.equal(document.activeElement,document.querySelector('[data-column-filter]'));
 document.querySelector('[data-clear-filter]').click();await flush();assert.equal(run('state.query'),'');assert.equal(run('state.tableOrders.done.filters.goal.size'),0);assert.equal(run('state.browse.total'),226);
 document.querySelector('[data-column-filter]').click();document.querySelector('[data-column-value="B/g"]').click();await flush();
 $('project-filter').value='B';$('project-filter').onchange();await flush();assert.equal(run('state.tableOrders.done.filters.goal.size'),0);
 assert.equal(run('state.tableOrders.done.sort'),'');assert.equal(run('state.tableOrders.done.dir'),'');
 document.querySelector('[data-column-filter]').click();document.querySelector('[data-column-value="B/g"]').click();await flush();
 boot(location.href+'&goal=B%2Fg&sort=goal&dir=asc');await flush();assert.equal(run('state.tableOrders.done.filters.goal.size'),0);assert.equal(run('state.tableOrders.done.sort'),'');assert.equal(run('state.tableOrders.done.dir'),'');assert.equal(location.searchParams.has('goal'),false);
 assert.ok([...storage.keys()].every(key=>!/(sort|filter)/i.test(key)));
 console.log('PASS done Goal filter: whole-set counts, case-insensitive narrowing, multiple source/Goal keys, keyboard/mouse/clear/Esc/outside, empty results, page reset, memory across page/sort/view/detail/SSE, missing selected values and reset on scope/reload; API only, no URL/storage');
 for(const view of ['tasks','goals']) {
  const path='/done?project=A&q=keep&view='+view+'&page=2';
  await move(path);const address=run('taskAddress("B/g/t00")');boot('http://fixture.invalid'+address+'&sort=attempt&dir=asc');await flush();assert.equal(run('state.tableOrders.done.sort'),'');assert.equal(run('state.tableOrders.done.dir'),'');assert.equal(location.searchParams.get('sort'),null);assert.equal(location.searchParams.get('dir'),null);
  assert.equal(run('state.selected'),'B/g/t00');assert.equal(location.searchParams.get('source'),'B');assert.equal(run('state.doneView'),view);
  assert.match($('detail-facts').textContent,/완료.*시도 0.*Commit 0123456789ab.*완료/);
  if(view==='goals'){assert.equal(goal('B/g'),undefined);assert.equal(run('state.doneOpen.has("B/g")'),true);}
  $('expand').onclick();assert.match($('detail-facts').textContent,/Commit 0123456789ab/);
  $('close-detail').onclick();for(const [key,value] of new URL('http://fixture.invalid'+path).searchParams)assert.equal(location.searchParams.get(key),value);
 }
 const direct='/task/g/t00?source=B&from=done&project=B&q=keep&view=goals&sort=goal&dir=asc&page=1';
 boot('http://fixture.invalid'+direct);await flush();assert.equal(goal('B/g').getAttribute('aria-expanded'),'true');
 goal('B/g').click();assert.equal($('detail').hidden,false);assert.equal(goal('B/g').getAttribute('aria-expanded'),'false');await tick();assert.equal(goal('B/g').getAttribute('aria-expanded'),'false');
 $('close-detail').onclick();await move('/done?view=tasks');await back(-1);assert.equal(run('state.doneView'),'goals');await back(1);assert.equal(run('state.doneView'),'tasks');
 await move('/done?view=done');assert.equal(run('state.doneView'),'tasks');assert.equal(location.searchParams.get('view'),'tasks');
 await move('/tasks?view=graph');await move('/done');assert.equal(run('state.doneView'),'goals');assert.equal(keys().length,0);
 await move('/done?view=unknown');assert.equal(run('state.doneView'),'goals');
 setDoneRows(null);
 console.log('PASS done-views: collapsed Goal pages, multiple independent folds and child adjacency, row/title Enter/Space, title click then consecutive keys and changed-refresh Goal focus; all header directions/aria/numeric order; Task view; page/search/scope/poll persistence; stale sort and changed history redraw while sizing; direct/off-page detail, source and full list URL through reload/close/history; old view alias; board preference independence');
}
await checkDoneViews();
