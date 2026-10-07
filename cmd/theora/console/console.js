import * as V from '/static/views.js';
const $ = id => document.getElementById(id);
const state = {snapshot:null,quotas:[],page:1,usage:'goal',selected:'',after:0,logBusy:false,serial:0,detailSerial:0,logSerial:0,settings:null,quota:'codex'};
const route = location.pathname;
const screen = route.startsWith('/settings')?'settings':({'/done':'done','/projects':'projects','/usage-view':'usage'}[route]||'tasks');
const titles={tasks:'Task 보드',done:'완료',projects:'프로젝트',usage:'사용량',settings:'설정'};
$('title').textContent=titles[screen];
$('goal-filter').hidden=screen!=='tasks';
$('search').hidden=!['tasks','done'].includes(screen);
try { document.documentElement.dataset.theme=localStorage.getItem('theme')||'light'; state.quota=localStorage.getItem('quota')||'codex'; } catch {}
const remember=(key,value)=>{try{localStorage.setItem(key,value);}catch{}};
$('theme').onclick=()=>{const t=document.documentElement.dataset.theme==='dark'?'light':'dark';document.documentElement.dataset.theme=t;remember('theme',t);};
$('collapse').onclick=()=>document.body.classList.toggle('collapsed');
$('bell').onclick=()=>{ $('inbox').hidden=!$('inbox').hidden; $('bell').setAttribute('aria-expanded',String(!$('inbox').hidden)); };
$('close-detail').onclick=()=>{state.selected='';state.detailSerial++;state.logSerial++;$('detail').hidden=true;};
$('expand').onclick=()=>$('detail').classList.toggle('expanded');
$('raw').onchange=()=>{state.logSerial++;state.logBusy=false;state.after=0;$('detail-log').replaceChildren();loadLog();};
for (const button of document.querySelectorAll('[data-detail-tab]')) button.onclick=()=>{
 $('detail-log').hidden=button.dataset.detailTab!=='log';$('detail-overview').hidden=button.dataset.detailTab!=='overview';
};
async function get(path) {
 const response=await fetch(path,{cache:'no-store'});
 if (!response.ok) throw new Error(`${response.status}: ${await response.text()}`);
 return response.json();
}
function fail(error) { $('notice').textContent=error.message; }
function header(d) {
 $('project-list').innerHTML=`<small>프로젝트</small><a href="/projects"><span class="avatar">${V.esc(d.project.name[0])}</span> ${V.esc(d.project.name)}<small>${V.esc(d.project.branch)}</small></a>`;
 $('counts').innerHTML=['blocked','running','ready','pending'].map(k=>`${k[0].toUpperCase()+k.slice(1)} ${d.counts[k]}`).join(' · ')+` · <a href="/done">완료 ${d.counts.done} →</a>`;
 const e=d.engine;
 $('engine').innerHTML=`<span title="revision ${V.esc(e.revision)} · UI ${V.esc(e.ui_revision)} · restarts ${e.restarts} · last exit ${e.last_exit}">${e.restarting?'재시작 중':e.state} · pid ${e.pid||'—'}</span> ${V.pendingButton(e.state==='running'?'엔진 정지':'엔진 시작','UI를 띄운 터미널의 Ctrl+C는 엔진에도 전달됩니다.')}${e.next_ready?' 새 버전 있음 '+V.pendingButton('UI 재시작'):''}`;
 const selected=$('goal-filter').value;
 const options='<option value="">모든 Goal</option>'+d.goals.filter(g=>!['closed','done'].includes(g.status)).map(g=>`<option value="${V.esc(g.id)}">${V.esc(g.title)} · ${V.esc(g.id)}</option>`).join('');
 if ($('goal-filter').innerHTML!==options) { $('goal-filter').innerHTML=options; $('goal-filter').value=selected; }
 $('inbox-count').textContent=d.inbox.length;
 $('inbox').innerHTML='<h2>받은편지함</h2>'+(d.inbox.map(n=>{
  const text=`<strong>${V.esc(n.title)}</strong> ${V.badge(n.kind)}<p>${V.esc(n.text)}</p><small>${V.relative(n.at)}</small>`;
  if (n.task) return `<button class="inbox-item" data-task="${V.esc(n.goal+'/'+n.task)}">${text}</button>`;
  if (n.kind==='auth_paused') return `<a class="inbox-item" href="/settings/accounts">${text}</a>`;
  if (n.url && /^https?:\/\//i.test(n.url)) return `<a class="inbox-item" href="${V.esc(n.url)}" target="_blank" rel="noopener noreferrer">${text}</a>`;
  return `<div class="inbox-item">${text}</div>`;
 }).join('')||V.empty('확인할 알림이 없습니다.'));
}
function quotas() {
 const q=state.quotas.find(q=>q.provider===state.quota)||state.quotas[0];
 if (!q) return;
 const top=[...(q.windows||[])].sort((a,b)=>b.used_percent-a.used_percent)[0];
 const open=$('quota-menu')?.open;
 $('quota-card').innerHTML=`<details id="quota-menu" ${open?'open':''}><summary>${V.esc(q.provider)} · ${V.esc(q.account.slice(0,10)||'계정')}<small>${top?V.esc(top.label)+' · '+top.used_percent+'%':'한도 정보 없음'}</small></summary><div id="quota-list"><h3>Provider 한도</h3>${V.pendingButton('새로고침',state.snapshot.engine.state==='stopped'?'엔진이 꺼져 있음':'다음 단계에서 연결할 쓰기 동작')}${state.quotas.map(p=>`<button data-quota="${p.provider}">${V.esc(p.provider)} 선택</button>${V.quotaDetails(p)}`).join('')}</div></details>`;
}
function board() {
 if (!$('board')) $('content').innerHTML='<div id="board"></div>';
 const q=$('search').value.toLowerCase(), goal=$('goal-filter').value;
 const rows=state.snapshot.tasks.filter(t=>(!goal||t.goal===goal)&&`${t.id} ${t.title} ${t.spec}`.toLowerCase().includes(q));
 for (const status of ['blocked','running','ready','pending']) {
  let group=$('group-'+status);
  if (!group) { group=document.createElement('details');group.id='group-'+status;group.className='group';group.open=true;group.innerHTML=`<summary></summary><table><thead><tr>${['Goal','Task id','제목','상태','attempt','touches','갱신'].map(x=>`<th>${x}</th>`).join('')}</tr></thead><tbody></tbody></table><div class="empty" hidden>Task가 없습니다.</div>`;$('board').append(group); }
  const tasks=rows.filter(t=>t.status===status);
  group.querySelector('summary').textContent=`${status[0].toUpperCase()+status.slice(1)} ${tasks.length}`;
  group.querySelector('.empty').hidden=tasks.length>0;
  const body=group.querySelector('tbody'), existing=new Map([...body.children].map(tr=>[tr.dataset.task,tr]));
  for (const t of tasks) {
   const key=V.taskKey(t), row=existing.get(key)||document.createElement('tr'), html=V.taskRow(t);
   row.dataset.task=key;row.tabIndex=0;row.setAttribute('role','button');
   if (row.innerHTML!==html) row.innerHTML=html;
   body.append(row);existing.delete(key);
  }
  for (const row of existing.values()) row.remove();
 }
}
async function view(serial) {
 if (screen==='tasks') {board();return;}
 if (screen==='projects') {$('content').innerHTML=V.projects(state.snapshot);return;}
 if (screen==='done') {
  const data=await get(`/api/done?q=${encodeURIComponent($('search').value)}&page=${state.page}`);
  if (serial!==state.serial) return;
  $('content').innerHTML=V.doneTable(data);
  $('prev').onclick=()=>{state.page--;refresh();};$('next').onclick=()=>{state.page++;refresh();};return;
 }
 if (screen==='usage') {
  const data=await get('/api/usage?by='+(state.usage==='account'?'goal':state.usage));
  if (serial!==state.serial) return;
  $('content').innerHTML=`<nav class="tabs">${[['goal','Goal별'],['stage','역할별'],['account','계정별']].map(([k,v])=>`<button data-usage="${k}" class="${state.usage===k?'active':''}">${v}</button>`).join('')}</nav>`+(state.usage==='account'?V.usageSummary(data.total)+state.quotas.map(V.quotaDetails).join(''):V.usage(data));return;
 }
 if (!state.settings || route==='/settings' || route==='/settings/accounts') {
  const data=await get('/api/settings');
  if (serial!==state.serial) return;
  state.settings=data;
  $('content').innerHTML=V.settings(data,route.split('/')[2]||'accounts');
  for (const card of document.querySelectorAll('.role')) {
   card.querySelector('[name=provider]').onchange=()=>roleEffort(card);
   roleEffort(card);
  }
 }
}
function roleEffort(card) {
 const provider=card.querySelector('[name=provider]').value, range=card.querySelector('[name=effort]');
 const levels={codex:['low','medium','high','xhigh'],claude:['low','medium','high'],xai:['low','high']}[provider];
 if (!levels.includes(range.dataset.current)) levels.push(range.dataset.current);
 range.max=levels.length-1;range.value=levels.indexOf(range.dataset.current);
 range.oninput=()=>{range.dataset.current=levels[range.value];card.querySelector('output').textContent=range.dataset.current;};
 const fast=card.querySelector('[name=fast]');fast.disabled=provider!=='codex';if(fast.disabled)fast.checked=false;
 const list=card.querySelector('datalist');list.innerHTML=(state.settings.models[provider]||[]).map(m=>`<option value="${V.esc(m)}">`).join('');
}
async function refresh() {
 const serial=++state.serial;
 try {
  const [snapshot,limits]=await Promise.all([get('/api/snapshot'),get('/api/quotas')]);
  if (serial!==state.serial) return;
  state.snapshot=snapshot;state.quotas=limits;$('notice').textContent='';header(snapshot);quotas();await view(serial);if(serial!==state.serial)return;if(state.selected){await refreshTask(serial);await loadLog();}
 } catch(error) {if(serial===state.serial)fail(error);}
}
async function openTask(key) {
 const serial=++state.detailSerial;state.logSerial++;state.selected=key;state.after=0;state.logBusy=false;$('detail').hidden=false;$('detail-log').replaceChildren();$('detail-heading').replaceChildren();$('detail-overview').replaceChildren();
 try {
  const task=await get('/api/task/'+key);
  if(serial!==state.detailSerial)return;
  $('detail-heading').innerHTML='<div id="detail-facts"></div><textarea id="task-message" placeholder="답변 · 지시" hidden></textarea>';
  $('detail-overview').innerHTML=V.taskOverview(task);taskFacts(task);await loadLog();
 } catch(error) {if(serial===state.detailSerial)fail(error);}
}
function taskFacts(task) {
 const actions=task.status==='blocked'?V.pendingButton('재시도')+(task.blocked_reason.startsWith('needs_input:')?V.pendingButton('답변'):''):task.status==='running'?V.pendingButton('지시'):'';
 $('detail-facts').innerHTML=`<small>${V.esc(V.taskKey(task))}</small><h2>${V.esc(task.title)}</h2>${V.badge(task.status)} · attempt ${task.attempt}<p>${actions}</p>`;
 // Keep the same input node and its draft even when a wake changes Task status.
 $('task-message').hidden=!actions&&!$('task-message').value;
}
async function refreshTask(snapshotSerial) {
 const key=state.selected, serial=state.detailSerial;
 const task=await get('/api/task/'+key);
 if(serial!==state.detailSerial||snapshotSerial!==state.serial||!$('detail-facts'))return;
 taskFacts(task);
 const data=$('overview-data'), html=V.taskOverviewData(task);
 if(data.innerHTML!==html){const open=data.querySelector('details')?.open;data.innerHTML=html;data.querySelector('details').open=open;}
}
async function loadLog() {
 if(!state.selected)return;
 if(state.logBusy){state.logDirty=true;return;}
 state.logBusy=true;state.logDirty=false;
 const serial=state.logSerial,key=state.selected,raw=$('raw').checked;
 const box=$('detail-log'),bottom=box.scrollHeight-box.scrollTop-box.clientHeight<40;
 try {
  if(raw) {
   const response=await fetch('/log/'+key,{cache:'no-store'});if(!response.ok)throw new Error(await response.text());
   const text=await response.text();if(serial===state.logSerial&&$('raw').checked){box.textContent=text;box.classList.add('raw');}
  } else {
   const runs=await get('/api/log/'+key+'?after='+state.after);
   if(serial!==state.logSerial||$('raw').checked)return;
   box.classList.remove('raw');
   for(const run of runs) {
    let section=$('log-run-'+run.run);
    if(!section){section=document.createElement('section');section.id='log-run-'+run.run;section.innerHTML='<div class="run-heading"></div>';box.append(section);}
    section.firstChild.textContent=run.header;
    for(const e of run.events){const line=document.createElement('div');line.className='event';line.innerHTML=`<time title="${V.esc(stampTime(e.at))}">${new Date(e.at).toLocaleTimeString()}</time><span>${V.badge(e.label)}</span><span>${V.esc(e.text)}</span>`;section.append(line);state.after=Math.max(state.after,e.seq);}
   }
   if(!runs.length&&!box.children.length)box.innerHTML=V.empty('아직 로그가 없습니다.');
  }
  if(bottom)box.scrollTop=box.scrollHeight;
 }catch(error){if(serial===state.logSerial)fail(error);}finally{if(serial===state.logSerial){state.logBusy=false;if(state.logDirty)loadLog();}}
}
const stampTime=V.stamp;
document.addEventListener('click',event=>{
 const task=event.target.closest('[data-task]');if(task){openTask(task.dataset.task);return;}
 const quota=event.target.closest('[data-quota]');if(quota){state.quota=quota.dataset.quota;remember('quota',state.quota);quotas();return;}
 const tab=event.target.closest('[data-usage]');if(tab){state.usage=tab.dataset.usage;refresh();}
});
document.addEventListener('keydown',event=>{if(event.key==='Enter'&&event.target.matches('tr[data-task]'))openTask(event.target.dataset.task);});
$('search').oninput=()=>{state.page=1;if(screen==='tasks')board();else refresh();};$('goal-filter').onchange=board;
let fallback;
const events=new EventSource('/events');
events.onopen=()=>{clearInterval(fallback);fallback=null;};
events.addEventListener('changed',refresh);events.addEventListener('engine',refresh);
events.onerror=()=>{if(!fallback)fallback=setInterval(refresh,60000);};
for(const link of document.querySelectorAll('#sidebar nav a'))if(link.textContent.includes(titles[screen]))link.classList.add('active');
refresh();
