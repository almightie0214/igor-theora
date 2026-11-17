import assert from 'node:assert/strict';
import {run,flush,move,$,document,rows,goals,V,apiOverrides,location,back,mediaChange,push} from './console_dom_fixture.mjs';

assert.notEqual(V.taskKey(rows[0]),V.taskKey(rows[1]));assert.notEqual(V.goalKey(goals[0]),V.goalKey(goals[1]));
{
 mediaChange('(width < 689px)',true);document.defaultView.innerWidth=390;
 await move('/tasks?view=status&project=B&q=Beta&page=2');
 const stage=$('stage');stage.bounds={width:390,height:800,bottom:0};
 run('sizePanels()');
 const boardRow=()=>document.querySelector('#board tr[data-task="B/g/t"]');
 const row=boardRow();assert.ok(row,'the narrow board lost its row');
 row.click();await flush();
 assert.equal($('detail').hidden,false);assert.equal($('content-wrap').inert,true,'a covering detail left the hidden list operable');
 assert.equal(run('state.selected'),'B/g/t');
 assert.equal(location.searchParams.get('project'),'B');assert.equal(location.searchParams.get('q'),'Beta');assert.equal(location.searchParams.get('page'),'2');
 assert.equal($('detail-back').getAttribute('aria-label'),'뒤로');
 const title=()=>document.querySelector('#detail .detail-title');
 assert.equal(title().getAttribute('aria-expanded'),'false');
 title().click();assert.equal(title().getAttribute('aria-expanded'),'true');
 title().click();assert.equal(title().getAttribute('aria-expanded'),'false');
 title().focus();
 for(const key of ['Enter',' ']) {
  title().dispatchEvent({type:'keydown',key,preventDefault(){},stopPropagation(){}});
  assert.equal(title().getAttribute('aria-expanded'),key==='Enter'?'true':'false');
 }
 title().click();title().focus();
 const previous=rows[1].title;rows[1].title='Updated full Task title';await push();
 assert.equal(title().textContent,rows[1].title);
 assert.equal(title().getAttribute('aria-expanded'),'true','a refresh folded the title being read');
 assert.equal(document.activeElement,title(),'a refresh lost title focus');
 rows[1].title=previous;
 $('detail-back').click();await flush();
 assert.equal($('detail').hidden,true);assert.equal($('content-wrap').inert,false);
 assert.equal(run('state.selected'),'');
 assert.equal(location.pathname,'/tasks');assert.equal(location.searchParams.get('project'),'B');assert.equal(location.searchParams.get('q'),'Beta');assert.equal(location.searchParams.get('view'),'status');assert.equal(location.searchParams.get('page'),'2');
 assert.equal($('project-filter').value,'B');assert.equal($('search').value,'Beta');
 assert.equal(document.activeElement,boardRow(),'the returned list did not take the opener back');
 boardRow().click();await flush();await back(-1);await flush();
 assert.equal($('detail').hidden,true);assert.equal(location.searchParams.get('q'),'Beta');
 assert.equal(document.activeElement.dataset.task,'B/g/t','browser back lost the list opener');
 boardRow().click();await flush();assert.equal($('content-wrap').inert,true);
 run('board()');await flush();assert.equal($('content-wrap').inert,true,'a list repaint under a covering detail made it operable');
 $('close-detail').onclick();await flush();assert.equal($('content-wrap').inert,false);assert.equal(run('state.selected'),'');
 assert.equal(document.activeElement.dataset.task,'B/g/t');
 mediaChange('(width < 689px)',false);document.defaultView.innerWidth=1440;
 stage.bounds={width:1440,height:900,bottom:0};run('sizePanels()');
 boardRow().click();await flush();
 const expandIcon=()=>$('expand').querySelector('wa-icon');
 assert.equal(expandIcon().getAttribute('name'),'expand');assert.equal(expandIcon().getAttribute('label'),'확대');
 $('expand').click();assert.equal($('detail').classList.contains('expanded'),true);assert.equal($('content-wrap').inert,true);
 assert.equal(expandIcon().getAttribute('name'),'collapse');assert.equal(expandIcon().getAttribute('label'),'축소');
 $('expand').click();assert.equal($('detail').classList.contains('expanded'),false);assert.equal($('content-wrap').inert,false);
 assert.equal(expandIcon().getAttribute('name'),'expand');assert.equal(expandIcon().getAttribute('label'),'확대');
 const tabs=document.querySelectorAll('wa-tab[data-detail-tab]');assert.equal(tabs.length,4);
 tabs[0].focus();
 // The fixture models public selection; real tab keys run in browser_test.go.
 for(const name of ['log','goal','log','goal','decision','log']) {
  $('detail-tabs').active=name;
  const selected=tabs.find(tab=>tab.dataset.detailTab===name);
  selected.focus();assert.equal(document.activeElement,selected,'selected tab is focusable');
  assert.equal(run('state.detailTab'),name);assert.equal(selected.getAttribute('aria-selected'),'true');
  assert.equal(selected.tabIndex,0);assert.equal(tabs.filter(tab=>tab.getAttribute('aria-selected')==='true').length,1);
  for(const tab of tabs.filter(tab=>tab!==selected))assert.equal(tab.tabIndex,-1);
  await flush();
 }
 $('close-detail').click();await flush();assert.equal($('detail').hidden,true);assert.equal(document.activeElement,boardRow());
 delete stage.bounds;run('sizePanels()');
 console.log('PASS narrow detail: title click/Enter/Space and refresh retain expanded reading and focus; wide expand/close retain focus; the covered list is inert to the repaint, the back button and browser back return the same scope/search/view/page with selection cleared and focus on the opener');
}
{
 const compare=(id,arms)=>({id,created_at:'2026-10-15T12:00:00Z',arms:arms.map(name=>({name,provider:'codex',model:'fixture'})),pairs:2,tasks:{total:2,done:1,running:0},summary:arms.map(name=>({arm:name,passed:1,n:2}))});
 apiOverrides.set('/api/compare',{compares:[compare('one',['a','b']),compare('two',['a','b'])]});
 apiOverrides.set('/api/compare/report/two',{id:'two',goal:'g',goal_seq:1,stopped:false,tasks:{total:2,done:1,running:0},arms:[{name:'a',provider:'codex',model:'fixture'},{name:'b',provider:'codex',model:'fixture'}],pairs_total:2,pairs:[],summary:[{arm:'a',n:0,passed:0,r1_pass_rate:null,rounds_mean:null,implement_uncached:null,implement_output:null,wall_mean_min:null,findings:null},{arm:'b',n:0,passed:0,r1_pass_rate:null,rounds_mean:null,implement_uncached:null,implement_output:null,wall_mean_min:null,findings:null}],created_at:'2026-10-15T12:00:00Z'});
 await move('/compare');
 const listed=document.querySelectorAll('tr[data-compare]');assert.equal(listed.length,2);
 const opener=listed[1];opener.click();await flush();
 assert.equal(location.pathname,'/compare/report/two');assert.match($('content').textContent,/arm 요약/);
 await back(-1);await flush();
 assert.equal(location.pathname,'/compare');assert.equal(document.querySelectorAll('tr[data-compare]').length,2);
 assert.equal(document.activeElement.dataset.compare,'two','the returned comparison list lost its opener');
 apiOverrides.delete('/api/compare');apiOverrides.delete('/api/compare/report/one');
 console.log('PASS compare detail: the report returns to its list through browser back and focus lands on the row that opened it');
}
