import assert from 'node:assert/strict';
import {boot,run,flush,move,dispatch,$,document,requests,apiOverrides,writes,location,eventStream,back,Element,rows as taskRows,goals,snapshot,sourceInboxes,push} from './console_dom_fixture.mjs';
const make=(seq,extra={})=>({seq:String(seq),project:'A',goal:'g',task:'t',goal_title:'Goal 전문',task_title:'Task 전문',situation:'상황 '+seq,choice:'선택 '+seq,verdict:'ok',at:'2026-10-15T12:00:00Z',run_id:'1',attempt:1,round:1,reason:'D 전문 '+seq,paths:[],advice:[],responses:[],questions:[],response_status:'unrecorded',question_status:'unlinked',...extra});
let all=[make('9007199254740993'),make('9007199254740992'),...Array.from({length:50},(_,i)=>make(100-i,{verdict:i%2?'redirect':'ok',responseText:i===0?'응답에만 있는 말':''})),make(48,{goal:'other',responseText:'응답에만 있는 말'})];
const listReads=()=>requests.filter(p=>p.startsWith('/api/decisions?')&&!new URL(p,location).searchParams.has('task'));
const rows=()=>document.querySelectorAll('[data-decision-row]');
const ids=()=>rows().map(r=>r.dataset.decisionRow);
const row=id=>rows().find(r=>r.dataset.decisionRow===String(id));
const filter=name=>document.querySelector(`[data-decision-filter="${name}"]`);
const sort=name=>document.querySelector(`#decision-list [data-sort="${name}"]`);
const refresh=()=>document.querySelector('[data-decisions-refresh]');
const change=(node,value)=>{node.value=value;node.dispatchEvent({type:'change',bubbles:true});};
const key=(node,value)=>{node.focus();node.dispatchEvent({type:'keydown',key:value,bubbles:true,preventDefault(){this.defaultPrevented=true;},stopPropagation(){this.stopped=true;}});};
const tables=project=>eventStream.handlers.tables({data:JSON.stringify({project,tables:['events','runs','task_inputs','design_chats','design_turns']})});
const held=()=>{let resolve,reject;const promise=new Promise((yes,no)=>{resolve=yes;reject=no;});return {promise,resolve,reject};};
function page(url) {
 const q=url.searchParams,project=q.get('project'),search=(q.get('q')||'').toLowerCase(),number=Number(q.get('page')||1);
 let entries=project==='B'?[make(8,{project:'B',choice:'외부 선택'})]:all;
 entries=entries.filter(r=>(!q.get('goal')||r.goal===q.get('goal'))&&(!q.get('verdict')||r.verdict===q.get('verdict'))&&(!search||[r.situation,r.choice,r.responseText].join('\n').toLowerCase().includes(search)));
 return {project,rows:entries.slice((number-1)*50,number*50),page:number,total:entries.length,goal_options:['g','other']};
}
const live={then(resolve,reject){const url=new URL(requests.at(-1),location);if(url.searchParams.get('project')==='missing')reject(new Error('등록 출처 없음'));else resolve(page(url));}};
apiOverrides.set('/api/decisions',live);
apiOverrides.set('/api/decision/51',make(51,{source_decision:'52',task_chat:'7'}));apiOverrides.set('/api/decision/52',make(52));
apiOverrides.set('/api/decision/55',make(55,{task:'other'}));apiOverrides.set('/api/decision/100',make(100));
await move('/tasks?project=');
const nav=document.querySelector('#sidebar nav a[href="/decisions"]');assert.ok(nav);
assert.ok(document.querySelector('#bottom-menu a[href="/decisions"]'));
nav.click();await flush();
assert.equal(run('screen'),'decisions');assert.equal($('project-filter').value,'A');
assert.ok(!$('project-filter').options.some(o=>o.getAttribute('value')===''),'single source list offered all projects');
assert.equal(rows().length,50);assert.equal(new URL(listReads().at(-1),location).searchParams.get('project'),'A');
assert.ok(nav.classList.contains('active'));
// Full decimal D identities and a three-state sort affect only the received page.
const original=ids();sort('seq').focus();sort('seq').click();await flush();
assert.equal(ids().at(-1),'9007199254740993');assert.equal(ids().at(-2),'9007199254740992');
assert.equal(document.querySelector('#decision-list th[data-col="seq"]').getAttribute('aria-sort'),'ascending');
assert.equal(document.activeElement.dataset.sort,'seq');
sort('seq').click();await flush();assert.equal(ids()[0],'9007199254740993');
sort('seq').click();await flush();assert.deepEqual(ids(),original);assert.equal(document.querySelector('#decision-list th[data-col="seq"]').getAttribute('aria-sort'),'none');
assert.match($('content').textContent,/현재 페이지/);
change(filter('goal'),'g');await flush();change(filter('verdict'),'ok');await flush();
$('search').value='응답에만 있는 말';$('search').oninput();await flush();
assert.deepEqual(ids(),['100']);
let query=new URL(listReads().at(-1),location).searchParams;
assert.equal(query.get('goal'),'g');assert.equal(query.get('verdict'),'ok');assert.equal(query.get('q'),'응답에만 있는 말');assert.equal(query.get('page'),'1');
key(row('100'),' ');await flush();$('detail-back').click();await flush();assert.equal($('search').value,'응답에만 있는 말');assert.equal(filter('goal').value,'g');assert.equal(filter('verdict').value,'ok');assert.equal(document.activeElement.dataset.decisionRow,'100');
change(filter('verdict'),'redirect');await flush();assert.equal(rows().length,0);assert.match($('content').textContent,/일치하는 결정이 없습니다/);
document.querySelector('[data-clear-filter]').click();await flush();assert.equal(rows().length,50);assert.equal(filter('goal').value,'');assert.equal(filter('verdict').value,'');assert.equal($('search').value,'');
// Page, filters, sort, exact D focus and both list scroll owners survive close and history back.
change(filter('goal'),'g');await flush();document.querySelector('[data-decisions-page="2"]').click();await flush();
assert.deepEqual(ids(),['52','51']);
sort('seq').click();await flush();assert.deepEqual(ids(),['51','52']);
const wrap=$('content-wrap');wrap.scrollTop=173;document.querySelector('.table-scroll').scrollLeft=119;document.querySelector('.table-scroll').dispatchEvent({type:'scroll'});
row('51').focus();key(row('51'),'Enter');await flush();
assert.equal(location.pathname,'/task/g/t');query=new URL(location).searchParams;
assert.equal(query.get('from'),'decisions');assert.equal(query.get('decision'),'51');assert.equal(query.get('page'),'2');
assert.equal(run('state.detailTab'),'decision');assert.equal(document.querySelector('[data-decision-seq="51"]').getAttribute('aria-expanded'),'true');
document.querySelector('[data-decision-focus="51:source"]').click();await flush();assert.equal(run('screen'),'decisions');assert.equal(new URL(location).searchParams.get('decision'),'52');assert.equal(new URL(location).searchParams.get('page'),'2');
await back(-1);await flush();document.querySelector('[data-decision-focus="51:chat"]').click();await flush();assert.equal(run('screen'),'design');await back(-1);await flush();assert.equal(run('screen'),'decisions');assert.equal(new URL(location).searchParams.get('decision'),'51');
$('close-detail').click();await flush();assert.equal(location.pathname,'/decisions');assert.equal(document.activeElement.dataset.decisionRow,'51');assert.equal(wrap.scrollTop,173);assert.equal(document.querySelector('.table-scroll').scrollLeft,119);
row('51').click();await flush();await back(-1);await flush();
assert.equal(location.pathname,'/decisions');assert.equal(filter('goal').value,'g');assert.deepEqual(ids(),['51','52']);assert.equal(document.activeElement.dataset.decisionRow,'51');assert.equal(wrap.scrollTop,173);assert.equal(document.querySelector('.table-scroll').scrollLeft,119);
// CSS-hidden list boxes have no measurable offsets, independently of document visibility.
const oldStyle=document.computedStyle,offsets=['scrollTop','scrollLeft'].map(name=>[name,Object.getOwnPropertyDescriptor(Element.prototype,name)]);
let occludedReads=0;
document.computedStyle=node=>({...oldStyle?.(node),...(node.id==='content-wrap'&&!$('detail').hidden&&$('detail').classList.contains('expanded')?{display:'none'}:{})});
for(const [name,descriptor] of offsets)Object.defineProperty(Element.prototype,name,{...descriptor,
 get(){if((this.id==='content-wrap'||this.closest('#content'))&&!this.checkVisibility()){occludedReads++;return 0;}return descriptor.get.call(this);},
 set(value){if(this.checkVisibility())descriptor.set.call(this,value);}
});
try {
 for(const action of ['update','failure','source','chat']) {
  await move('/decisions?project=A&page=2');await flush();row('51').click();await flush();
  wrap.scrollTop=193;document.querySelector('.table-scroll').scrollLeft=137;
  const kept=document.querySelector('#decision-list');$('expand').click();await flush();
  if(action==='update'||action==='failure') {
   if(action==='failure')apiOverrides.set('/api/decisions',{then(_yes,no){no(new Error('Expanded refresh failed'));}});
   all=all.map(r=>r.seq==='51'?{...r,choice:'Expanded update'}:r);await tables('A');await flush();
   assert.ok(document.querySelector('#decision-list')===kept,'occluded refresh replaced list DOM');
   $('expand').click();await flush();assert.match(row('51').textContent,/Expanded update/);
   if(action==='failure')assert.match($('content').textContent,/Expanded refresh failed/);
   apiOverrides.set('/api/decisions',live);
  }else if(action==='source') {
   document.querySelector('[data-decision-focus="51:source"]').click();await flush();assert.ok(document.querySelector('#decision-list')===kept,'occluded D navigation replaced list DOM');await back(-1);await flush();
  }else {
   document.querySelector('[data-decision-focus="51:chat"]').click();await flush();await back(-1);await flush();
  }
  assert.equal(occludedReads,0,action+' read offsets from CSS-hidden list');$('close-detail').click();await flush();
  assert.equal(wrap.scrollTop,193,action+' lost list vertical position');assert.equal(document.querySelector('.table-scroll').scrollLeft,137,action+' lost table horizontal position');assert.equal(document.activeElement.dataset.decisionRow,'51');
 }
}finally{document.computedStyle=oldStyle;for(const [name,descriptor] of offsets)Object.defineProperty(Element.prototype,name,descriptor);}
console.log('PASS expanded list: update/failure, source D and chat round-trips keep reading DOM and both offsets without hidden measurements');
// Direct URLs need no first-page membership; a foreign Task D is never auto-followed.
await move('/task/g/t?source=A&project=A&from=decisions&decision=51');await flush();assert.match($('detail-decisions').textContent,/D 전문 51/);
await move('/task/g/t?source=A&project=A&from=decisions&decision=55');await flush();assert.match($('detail-decisions').textContent,/다른 Task의 결정입니다/);assert.equal(run('state.taskRef'),'g/t');
await move('/decisions?project=A');await flush();
// A changed refresh keeps the focused row and its reading position; errors retain data and observation.
row('100').focus();wrap.scrollTop=211;document.querySelector('.table-scroll').scrollLeft=88;document.querySelector('.table-scroll').dispatchEvent({type:'scroll'});
all=all.map(r=>r.seq==='100'?{...r,choice:'바뀐 선택'}:r);
await tables('A');await flush();assert.match(row('100').textContent,/바뀐 선택/);assert.equal(document.activeElement.dataset.decisionRow,'100');assert.equal(wrap.scrollTop,211);assert.equal(document.querySelector('.table-scroll').scrollLeft,88);
const failure={then(_yes,no){no(new Error('목록 fixture 실패'));}};
apiOverrides.set('/api/decisions',failure);refresh().click();await flush();assert.match($('content').textContent,/결정을 불러오지 못했습니다/);assert.match($('content').textContent,/마지막 확인/);assert.ok(row('100'));
apiOverrides.set('/api/decisions',live);refresh().click();await flush();assert.equal($('content').querySelector('[role="alert"]'),null);
// External source selection resets filters/search/page/selection; late success and error cannot cross it.
for(const rejected of [false,true]) {
 const pending=held();apiOverrides.set('/api/decisions',pending.promise);refresh().click();await flush();
 apiOverrides.set('/api/decisions',live);change($('project-filter'),'B');await flush();
 if(rejected)pending.reject(new Error('늦은 A 실패'));else pending.resolve({project:'A',rows:[make(999)],total:1,goal_options:['g']});
 await flush();assert.deepEqual(ids(),['8']);assert.equal(filter('goal').value,'');assert.equal(filter('verdict').value,'');assert.equal($('search').value,'');assert.equal(run('state.page'),1);assert.ok(!$('content').textContent.includes('늦은 A'));
 change($('project-filter'),'A');await flush();
}
await move('/tasks?project=B');document.querySelector('#sidebar nav a[href="/decisions"]').click();await flush();assert.equal(run('state.project'),'B');
const cancelled=held();apiOverrides.set('/api/decisions',cancelled.promise);$('search').value='외부';$('search').oninput();await flush();assert.equal(rows().length,0,'old condition rows shown under new query');
apiOverrides.set('/api/decisions',live);await move('/settings/gestures');await back(-1);await flush();assert.deepEqual(ids(),['8'],'cancelled first read did not restart on return');cancelled.resolve({project:'B',rows:[make(777)],total:1,goal_options:[]});await flush();assert.deepEqual(ids(),['8']);
$('search').value='';$('search').oninput();await flush();
const sameAddress=held();apiOverrides.set('/api/decisions',sameAddress.promise);refresh().click();await flush();apiOverrides.set('/api/decisions',live);await move(location.pathname+location.search);sameAddress.resolve({project:'B',rows:[make(778)],total:1,goal_options:[]});await flush();assert.deepEqual(ids(),['8'],'old serial overwrote same-address re-entry');
// Hidden documents do not measure or replace list DOM; visibility uses the selected external source.
const savedOffsets=['scrollTop','scrollLeft'].map(name=>[name,Object.getOwnPropertyDescriptor(Element.prototype,name)]);let hiddenReads=0;
for(const [name,descriptor] of savedOffsets)Object.defineProperty(Element.prototype,name,{...descriptor,get(){if(document.hidden&&this.closest('#content')){hiddenReads++;return 0;}return descriptor.get.call(this);}});
try {
 const pending=held();apiOverrides.set('/api/decisions',pending.promise);refresh().click();await flush();const oldRow=row('8');
 document.hidden=true;pending.resolve({project:'B',rows:[make(8,{project:'B',choice:'숨김 응답'})],total:1,goal_options:['g']});await flush();assert.ok(row('8')===oldRow,'hidden response replaced list DOM');assert.equal(hiddenReads,0);
 apiOverrides.set('/api/decisions',live);document.hidden=false;dispatch('visibilitychange',{});await flush();assert.deepEqual(ids(),['8']);assert.equal(new URL(listReads().at(-1),location).searchParams.get('project'),'B');
}finally{document.hidden=false;for(const [name,descriptor] of savedOffsets)Object.defineProperty(Element.prototype,name,descriptor);}
const twice=held();apiOverrides.set('/api/decisions',twice.promise);const reading=tables('B');await flush();const before=listReads().length;const again=tables('B');apiOverrides.set('/api/decisions',live);twice.resolve({project:'B',rows:[],total:0,goal_options:[]});await Promise.all([reading,again]);await flush();assert.ok(listReads().length>before);assert.deepEqual(ids(),['8']);
apiOverrides.set('/api/decisions',live);await move('/decisions?project=missing');await flush();assert.match($('content').textContent,/결정을 불러오지 못했습니다/);assert.ok(!$('content').textContent.includes('결정 기록이 없습니다'));assert.equal($('project-filter').value,'missing');assert.equal(new URL(listReads().at(-1),location).searchParams.get('project'),'missing');
const otherA={...taskRows[0],id:'u',title:'Another Task',seq:2,related:[]},otherB={...taskRows[1],id:'u',title:'External Task',seq:2,related:[]};
taskRows.push(otherA,otherB);taskRows[0].before=['u'];taskRows[0].related=[otherA];
for(const [i,task] of [otherA,otherB].entries())goals[i].tasks.push({...task,project:undefined});
snapshot.inbox=[{kind:'blocked',key:'other-A',goal:'g',task:'u',at:make(1).at}];sourceInboxes.set('B',[{kind:'blocked',key:'other-B',goal:'g',task:'u',at:make(1).at}]);
apiOverrides.set('/api/decision/51?project=B',make(51,{project:'B',task:'u',choice:'Unrelated external D'}));
const detailReads=()=>requests.filter(path=>path.startsWith('/api/decision/')).length;
for(const source of ['A','B']) {
 await move('/task/g/t?source=A&project=A&from=decisions&decision=51');await flush();document.querySelector('[data-detail-tab="log"]').click();await flush();$('close-detail').click();await flush();await push();
 const before=detailReads();$('bell').click();const target=$('inbox').querySelector(`[data-task="g/u"][data-source="${source}"]`);assert.ok(target);target.click();await flush();
 assert.equal(run('state.selected'),source+'/g/u');assert.equal(new URL(location).searchParams.has('decision'),false,'inbox inherited the last list D');assert.equal(run('state.detailTab'),'log');assert.equal(detailReads(),before,'ordinary Task read an unrelated D');$('close-detail').click();await flush();
}
for(const tab of ['task','goal']) {
 await move('/task/g/t?source=A&project=A&from=decisions&decision=51');await flush();document.querySelector(`[data-detail-tab="${tab}"]`).click();await flush();
 const before=detailReads(),panel=$(tab==='task'?'detail-overview':'detail-goal'),target=panel.querySelector('button[data-task="A/g/u"]');assert.ok(target);target.click();await flush();
 assert.equal(run('state.selected'),'A/g/u');assert.equal(new URL(location).searchParams.has('decision'),false,tab+' inherited the last list D');assert.equal(run('state.detailTab'),tab);assert.equal(detailReads(),before);$('close-detail').click();await flush();
}
console.log('PASS explicit D intent: inbox Tasks in A/B, overview and Goal checklist omit old D and keep the chosen tab without decision-detail reads');
apiOverrides.set('/api/decisions',live);await move('/decisions?project=A');await flush();all=[];await tables('A');await flush();assert.match($('content').textContent,/결정 기록이 없습니다/);
boot('http://fixture.invalid/decisions');await flush();assert.equal(run('screen'),'decisions');assert.equal(run('state.project'),'A');assert.equal(writes.length,0);
console.log('PASS ConsoleDecisionList: menu/direct URL, single source, Goal/verdict/response search intersection and clear, page-local three-state decimal sorting, off-page D and foreign Task, close/back focus+scroll, external source/late replies, changed tables/hidden return, first/update failure and empty, zero writes');
console.log(`Environment: ${process.version} ${process.platform}/${process.arch}; shipped console assets with isolated DOM/API; browser layout, touch and IME not tested`);
