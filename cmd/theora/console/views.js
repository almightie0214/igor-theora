import {graphLayout,graphRoutes} from './graph.js';
import {tableFrame,columnCount} from './table.js';
export {columnCount};

export const esc = value => String(value ?? '').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
// Escape the complete input before any Markdown conversion; raw HTML stays text.
export function md(text) {
 const escaped = esc(text);
 return mdBlocks(escaped.replace(/\r\n?/g,'\n').split('\n'));
}
function mdInline(text) {
 return text.replace(/`([^`]+)`|\*\*([^*]+)\*\*|\[([^\]]+)\]\(([^)]+)\)/g, (match,code,bold,label,url)=>{
  if(code!==undefined)return `<code>${code}</code>`;
  if(bold!==undefined)return `<strong>${mdInline(bold)}</strong>`;
  const safe=/^https?:\/\//i.test(url) || !/^(?:[a-z][a-z\d+.-]*:|\/\/|\\)/i.test(url);
  // Browsers strip leading C0 controls when parsing URLs; never emit them.
  return safe && !/[\x00-\x1f\x7f\s\\]/.test(url)?`<a href="${url}" rel="noopener noreferrer">${mdInline(label)}</a>`:mdInline(label);
 });
}
const mdItem = line => /^( {0,4})(-|\d+\.) +(.*)$/.exec(line);
function mdList(lines, start, depth=0) {
 const first=mdItem(lines[start]), indent=first[1].length, tag=first[2]==='-'?'ul':'ol';
 let html=`<${tag}>`, i=start;
 while(i<lines.length) {
  const item=mdItem(lines[i]);
  if(!item || item[1].length!==indent || (item[2]==='-'?'ul':'ol')!==tag)break;
  const check=/^\[([ xX])\] +(.*)$/.exec(item[3]);
  html+='<li>'+(check?`<input type="checkbox" disabled${check[1]!==' '?' checked':''}> ${mdInline(check[2])}`:mdInline(item[3]));i++;
  if(depth===0 && mdItem(lines[i]||'')?.[1].length>indent) {
   const nested=mdList(lines,i,1);html+=nested.html;i=nested.end;
  }
  html+='</li>';
 }
 return {html:html+`</${tag}>`,end:i};
}
const mdCells = line => line.trim().replace(/^\||\|$/g,'').split('|').map(cell=>cell.trim());
function mdBlocks(lines) {
 let html='', i=0;
 while(i<lines.length) {
  const line=lines[i];
  if(!line.trim()){i++;continue;}
  if(/^```/.test(line)) {
   const code=[];i++;
   while(i<lines.length && !/^```\s*$/.test(lines[i]))code.push(lines[i++]);
   html+=`<pre><code>${code.join('\n')}</code></pre>`;if(i<lines.length)i++;continue;
  }
  const heading=/^(#{1,4}) +(.*)$/.exec(line);
  if(heading){html+=`<h${heading[1].length}>${mdInline(heading[2])}</h${heading[1].length}>`;i++;continue;}
  if(/^&gt; ?/.test(line)) {
   const quote=[];while(i<lines.length && /^&gt; ?/.test(lines[i]))quote.push(lines[i++].replace(/^&gt; ?/,''));
   html+=`<blockquote>${mdBlocks(quote)}</blockquote>`;continue;
  }
  if(line.includes('|') && i+1<lines.length && mdCells(lines[i+1]).every(cell=>/^:?-{3,}:?$/.test(cell))) {
   html+='<div class="md-table"><table><thead><tr>'+mdCells(line).map(cell=>`<th>${mdInline(cell)}</th>`).join('')+'</tr></thead><tbody>';i+=2;
   while(i<lines.length && lines[i].includes('|'))html+='<tr>'+mdCells(lines[i++]).map(cell=>`<td>${mdInline(cell)}</td>`).join('')+'</tr>';
   html+='</tbody></table></div>';continue;
  }
  if(mdItem(line)){const list=mdList(lines,i);html+=list.html;i=list.end;continue;}
  const paragraph=[line];i++;
  while(i<lines.length && lines[i].trim() && !/^(?:#{1,4} |```|&gt;)/.test(lines[i]) && !mdItem(lines[i])) {
   if(lines[i].includes('|') && lines[i+1] && mdCells(lines[i+1]).every(cell=>/^:?-{3,}:?$/.test(cell)))break;
   paragraph.push(lines[i++]);
  }
  html+=`<p>${mdInline(paragraph.join('\n'))}</p>`;
 }
 return html;
}
const icon = (body) => `<svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${body}</svg>`;
export const icons = {
 folder: icon('<path d="M2.2 4.2h3.6l1.3 1.4h6.7v7.2H2.2z"/>'),
 board: icon('<rect x="1.8" y="2.2" width="3.2" height="11.6" rx=".6"/><rect x="6.4" y="2.2" width="3.2" height="11.6" rx=".6"/><rect x="11" y="2.2" width="3.2" height="11.6" rx=".6"/>'),
 check: icon('<path d="M3.2 8.3 6.4 11.4 12.8 4.6"/>'),
 chat: icon('<path d="M2 2.5h12v8H7l-4 3v-3H2z"/>'),
 compare: icon('<path d="M8 2v12M3 4h10M5 14h6M3 4 1 9h4L3 4ZM13 4l-2 5h4l-2-5Z"/>'),
 chart: icon('<path d="M2.2 12.6 5.8 8.2 8.5 10.6 13.8 4.4"/>'),
 gear: icon('<circle cx="8" cy="8" r="2.2"/><path d="M8 1.8v2M8 12.2v2M1.8 8h2M12.2 8h2M3.5 3.5l1.4 1.4M11.1 11.1l1.4 1.4M12.5 3.5l-1.4 1.4M4.9 11.1 3.5 12.5"/>'),
 collapse: icon('<rect x="2" y="2.5" width="12" height="11" rx="1.2"/><path d="M6 2.5v11M10.2 6.2 8.2 8l2 1.8"/>'),
 moon: icon('<path d="M9.6 2.2a5.2 5.2 0 1 0 4.2 7.6A4.2 4.2 0 0 1 9.6 2.2z"/>'),
 bell: icon('<path d="M8 2.3a3.6 3.6 0 0 1 3.6 3.6v2.1l1.1 1.7H3.3l1.1-1.7V5.9A3.6 3.6 0 0 1 8 2.3z"/><path d="M6.6 12.2a1.4 1.4 0 0 0 2.8 0"/>'),
 expand: icon('<path d="M9.2 2.4h4.4V6.8M6.8 13.6H2.4V9.2M13.6 2.4 9.4 6.6M2.4 13.6l4.2-4.2"/>'),
 close: icon('<path d="M4 4l8 8M12 4 4 12"/>'),
 refresh: icon('<path d="M13 8.2A5 5 0 1 1 11.4 4"/><path d="M13 2.4V5.6H9.8"/>'),
};
export const empty = text => `<div class="empty">${esc(text)}</div>`;
export const badge = status => `<span class="badge ${esc(status)}">${esc(status)}</span>`;
export const pendingButton = (text, title='다음 단계에서 연결할 쓰기 동작') => `<button disabled title="${esc(title)}">${esc(text)}</button>`;
export const actionButton = (text, action, attrs='') => `<button data-action="${esc(action)}" ${attrs}>${esc(text)}</button>`;
export const relative = value => {
 const seconds = Math.floor((Date.now()-Date.parse(value))/1000);
 if (!Number.isFinite(seconds) || String(value).startsWith('0001')) return '관측 없음';
 const ahead = seconds < 0, abs = Math.abs(seconds), tail = ahead ? '후' : '전';
 if (abs < 60) return ahead ? '1m 이내' : '방금';
 if (abs < 3600) return `${Math.floor(abs/60)}m ${tail}`;
 if (abs < 86400) {
  const hours = Math.floor(abs/3600), minutes = Math.floor((abs%3600)/60);
  return (minutes ? `${hours}h ${minutes}m` : `${hours}h`) + ` ${tail}`;
 }
 return `${Math.floor(abs/86400)}일 ${tail}`;
};
const pad = value => String(value).padStart(2,'0');
function dateAt(at) {
 if (!at || String(at).startsWith('0001')) return null;
 const date=new Date(at);
 return Number.isFinite(date.getTime())?date:null;
}
const hourMinute = date => `${pad(date.getHours())}:${pad(date.getMinutes())}`;
export function clock(at) {
 const date=dateAt(at);
 return date?`${hourMinute(date)}:${pad(date.getSeconds())}`:'—';
}
export function stamp(at) {
 const date=dateAt(at);
 return date?`${String(date.getFullYear()).padStart(4,'0')}-${pad(date.getMonth()+1)}-${pad(date.getDate())} ${hourMinute(date)}`:'—';
}
export function doneTime(at,now=new Date()) {
 const date=dateAt(at);
 if(!date)return '—';
 return `${date.getFullYear()===now.getFullYear()?'':date.getFullYear()+'/'}${pad(date.getMonth()+1)}/${pad(date.getDate())} ${hourMinute(date)}`;
}
export function resetText(at) {
 const date=dateAt(at);
 if (!date) return '—';
 const absolute=`${pad(date.getMonth()+1)}/${pad(date.getDate())} ${hourMinute(date)}`;
 const seconds=(date.getTime()-Date.now())/1000;
 if (seconds<=0) return `리셋 지남 · ${absolute}`;
 const days=Math.floor(seconds/86400), hours=Math.floor(seconds%86400/3600), minutes=Math.floor(seconds%3600/60);
 let left='1분 이내';
 if (days) left=`${days}일`+(hours?` ${hours}시간`:'');
 else if (hours) left=`${hours}시간`+(minutes?` ${minutes}분`:'');
 else if (minutes) left=`${minutes}분`;
 return `${left} 후 · ${absolute}`;
}
export const goalKey = g => (g.project?g.project+'/':'')+(g.goal||g.id);
export const taskKey = t => `${t.project?t.project+'/':''}${t.goal}/${t.id}`;
export function taskLabel(task, withTitle=true) {
 const number = task.seq ? `T-${task.seq}` : task.id;
 return withTitle ? `${number} | ${task.title}` : number;
}
export function goalLabel(goal, withTitle=false) {
 const number = goal.seq ? `G-${goal.seq}` : goal.id;
 return withTitle ? `${number} | ${goal.title}` : number;
}
export const taskLink = (task, withTitle=true) => `<button data-task="${esc(taskKey(task))}" title="${esc(taskLabel(task))}">${esc(taskLabel(task,withTitle))}</button>`;
const clipped = (text, cls='') => `<span class="clip ${cls}" title="${esc(text)}"${cls==='full-title'?' tabindex="0"':''}>${esc(text)}</span>`;
function goalCell(t) {
 return `${clipped(t.goal_title,'full-title')}<small class="goal-number"><span class="mono clip" title="${esc(goalLabel({seq:t.goal_seq,id:t.goal}))}">${esc(goalLabel({seq:t.goal_seq,id:t.goal}))}</span>${t.closed?badge('closed'):''}</small>`;
}
export function boardTable() {
 return tableFrame('board','board')+'<div id="board-empty" class="empty" hidden>Task가 없습니다.</div>';
}
export function groupRow(status,count,collapsed,columns) {
 return `<td colspan="${columns}"><button data-group="${status}" aria-expanded="${!collapsed}"><span>${collapsed?'▸':'▾'}</span><i class="dot ${status}"></i><strong>${status[0].toUpperCase()+status.slice(1)}</strong><span class="count">${count}</span></button></td>`;
}
export const taskEnded = t => t.status==='done' || (t.status==='blocked' && (t.blocked_reason||'').startsWith('closed: '));
function heldRun(t,control,engine) {
 if(t.readonly)return false;
 t={...t,project:''};
 return t.status==='running' && (engine==='stopped' || !t.stage && (control.mode==='stopped' || control.mode==='until' && !(control.scope||[]).includes(taskKey(t))));
}
function untilButton(t,control,engine) {
 if(t.execution)return taskExecution(t);
 if(taskEnded(t))return '';
 if(t.readonly)return '';
 t={...t,project:''};
 const key=taskKey(t), pressed=control.target===key, name=taskLabel(t,false);
 const label=engine==='stopped' || ['stopped','draining'].includes(control.mode)?'여기까지 실행':control.mode==='until' && !(control.scope||[]).includes(key)?'여기까지로 변경':'여기까지만 실행';
 const title=pressed?'여기까지 실행 중':label==='여기까지 실행'?`${name}까지 실행`:label==='여기까지로 변경'?`실행 범위를 ${name}까지로 변경`:`${name}까지만 실행하고 멈춤`;
 const icon=t.status==='running' && !heldRun(t,control,engine)?'❚❚':'▶|';
 return `<button class="icon-btn until" data-action="run-until" data-target="${esc(key)}" data-seq="${t.seq}" aria-label="${label}" aria-pressed="${pressed}" title="${esc(title)}">${icon}</button>`;
}
export function taskExecution(t) {
 if(!t.execution || taskEnded(t) || t.closed || t.goal.startsWith('theora-'))return '';
 const x=t.execution, action=x.selected?'stop':'start';
 const label=x.stopping?'종료 중…':t.execution_pending?(t.execution_pending==='start'?'시작 요청 중…':'종료 확인 중…'):action==='stop'?'종료':'시작';
 const disabled=x.stopping || t.execution_busy || !t.execution_control?.available || t.status==='blocked' && !x.selected;
 const name=[t.project_name||t.project,t.goal_title||t.goal,taskLabel(t),label].filter(Boolean).join(' · ');
 return `<span class="task-execution"><button type="button" data-action="task-execution" data-execution-key="${esc(taskKey(t))}" data-execution-action="${action}" aria-label="${esc(name)}" title="${action==='start'?'이 Task와 필요한 미완료 선행 Task를 시작합니다. 상세 개요에서 범위를 확인하세요.':'이 Task만 종료합니다. 함께 시작한 선행 Task는 계속합니다.'}" ${disabled?'disabled':''} ${x.stopping||t.execution_pending?'aria-busy="true"':''}>${label}</button>${t.execution_error?`<small class="error-text" role="status">${esc(t.execution_error)}</small>`:''}</span>`;
}
export function bulkExecution(t,auto=false) {
 if(t?.execution_control?.contract!==1)return '';
 const scope=t.execution_scope, label=scope==='goal'?'Goal':'프로젝트';
 const attrs=`data-action="bulk-execution" data-execution-scope="${scope}" data-execution-source="${esc(t.project)}" data-target="${esc(t.goal||'')}"`;
 const button=(action,text,extra='')=>`<button type="button" ${attrs} data-execution-key="${esc(t.execution_key+'/'+action)}" data-execution-action="${action}" aria-label="${esc(t.execution_name+' · '+text)}" ${t.execution_busy||!t.execution_control.available?'disabled':''} ${t.execution_pending===action?'aria-busy="true"':''} ${extra}>${t.execution_pending===action?(action==='stop'?'종료 확인 중…':'요청 중…'):text}</button>`;
 return `<span class="bulk-execution" aria-label="${esc(t.execution_name)}">${button('start','전체 시작',`title="검색과 무관하게 요청 시점의 ${label} Task 전체와 필요한 미완료 선행을 시작합니다."`)}${button('stop','전체 종료',`title="이 ${label}의 Task 전체를 종료합니다.${scope==='project'?' 자동시작도 OFF로 바꿉니다.':''}"`)}${auto?button('auto','자동시작 '+(t.execution_control.auto_start?'ON':'OFF'),`aria-pressed="${!!t.execution_control.auto_start}"`)+'<small>기본 OFF · ON 이후 새 등록만 포함 (기존 작업 소급 시작 안 함)</small>':''}${t.execution_error?`<small class="error-text" role="status">${esc(t.execution_error)}</small>`:''}</span>`;
}
function executionHint(t,tasks=[]) {
 const x=t.execution;
 if(x.stopping)return '종료 중 · 중단·정리 확인 대기';
 if(x.active)return `${t.stage||'실행 중'} · r${t.round}`;
 if(t.status==='blocked')return (t.blocked_reason||'').replace(/^needs_input: /,'').split('\n')[0];
 const waiting=x.selected?'실행 대기':'시작 대기';
 const deps=(t.deps||[]).map(id=>refLabel(tasks.find(dep=>dep.project===t.project && dep.goal+'/'+dep.id===(id.includes('/')?id:t.goal+'/'+id)),t)||id).join(', ');
 return t.status==='paused'?'paused · '+waiting:waiting+(t.status==='pending'?' · 선행 대기: '+deps:'');
}
export function taskRow(t, tasks, control={}, engine='running') {
 const hint=taskHint(t,tasks,control,engine);
 return `<td data-col="goal">${goalCell(t)}</td><td data-col="id" class="mono muted">${clipped(taskLabel(t,false))}</td><td data-col="title" class="task-title">${clipped(t.title,'full-title')}${t.project_name?clipped(t.project_name,'subtext project-origin'):''}</td><td data-col="status"><span class="run-task-status"><span>${t.status==='blocked'?'<span class="blocked-mark">!</span>':''}${badge(t.status)}${clipped(hint,'subtext')}</span>${untilButton(t,control,engine)}</span></td><td data-col="attempt" class="mono">${t.attempt}</td><td data-col="touches" class="mono muted">${clipped((t.touches||[]).join(', '))}</td><td data-col="updated" class="muted" title="${esc(stamp(t.updated_at))}">${relative(t.updated_at)}</td>`;
}
function refLabel(dep, t) {
 if(!dep)return '';
 return dep.goal===t.goal?taskLabel(dep,false):`G-${dep.goal_seq} T-${dep.seq}`;
}
function taskHint(t, tasks, control={}, engine='running') {
 if(t.status==='done')return '';
 if(t.execution)return executionHint(t,tasks);
 if(t.goal_stopped && ['pending','ready'].includes(t.status))return 'Goal 종료됨 · Goal을 시작하면 진행';
 if(heldRun(t,control,engine))return '멈춤 · 시작하면 이어 감';
 let hint = '다음 선택 예정';
 if (t.status==='blocked') hint = (t.blocked_reason||'').replace(/^needs_input: /,'').split('\n')[0];
 if (t.status==='running') hint = `${t.stage || 'stage 대기'} · r${t.round}`;
 const refs=ids=>ids.map(id=>refLabel(tasks.find(dep=>dep.project===t.project && dep.goal+'/'+dep.id===(id.includes('/')?id:t.goal+'/'+id)),t)||id).join(', ');
 if (t.status==='pending') hint = '대기: '+refs(t.deps||[]);
 if (t.status==='ready' && t.waits?.length) hint = '파일 대기: '+refs(t.waits);
 return hint;
}
export function detailFacts(task) {
 const actions=taskExecution(task)+(!task.readonly && task.status==='blocked'?actionButton('재시도','retry'):'');
 const stage=task.status==='running' && task.stage?`<span class="chip mono">${esc(task.stage)} · r${esc(task.round)}</span>`:'';
 const done=task.status==='done'?`<span class="chip mono" title="${esc(task.merged_commit||'—')}">Commit ${esc((task.merged_commit||'').slice(0,12)||'—')}</span><span class="chip" title="${esc(stamp(task.updated_at))}">완료 ${esc(doneTime(task.updated_at))}</span>`:'';
 return `<div class="detail-context"><i class="dot ${esc(task.status)}"></i>${task.project_name?esc(task.project_name)+(task.readonly?(task.execution_control?.available?' · Task 실행 제어 · 기타 읽기 전용':' · 읽기 전용'):'')+' · ':''}<span class="mono">${esc(goalLabel({seq:task.goal_seq,id:task.goal}))}</span> · ${esc(task.goal_title)}</div><h2>${esc(taskLabel(task))}</h2><div class="row detail-state">${badge(task.status)}${stage}<span class="chip mono">attempt ${task.attempt??'—'}</span>${done}${task.execution?`<span class="chip">${esc(executionHint(task))}</span>`:''}<span class="detail-actions">${actions}</span></div>`;
}
export function goalBoardTable() {
 return tableFrame('goals','goal-board');
}
function goalWaitChips(waits,goals,dep='선행 G-',touches='파일 대기 G-') {
 return (waits||[]).map(w=>{const g=goals.find(g=>g.id===w.goal);return `<span class="chip goal-wait" title="${esc(g?goalLabel(g,true):`G-${w.seq}`)}">${esc(w.kind==='dep'?dep:touches)}${esc(w.seq)}</span>`;}).join('');
}
export function goalGroup(g,folded,goals=[],goalPending=null) {
 const chip=g.stopped?'<span class="chip">종료됨</span>':'';
 const pending=goalPending?.goal===g.id?goalPending.action:'', start=pending?pending==='goal-start':g.stopped;
 const label=pending?(start?'시작 중…':'종료 중…'):(start?'시작':'종료');
 const action=g.execution?.contract===1?(['done','closed'].includes(g.status)?'':bulkExecution(g.execution_ui)):g.readonly || ['done','closed'].includes(g.status)?'':`<button class="goal-stop ${start?'btn-accent':''}" data-action="goal-${start?'start':'stop'}" data-goal="${esc(g.id)}" ${pending?'disabled aria-busy="true"':''} title="${start?'이 Goal의 새 Task를 시작합니다.':'이 Goal의 새 Task를 시작하지 않습니다. 진행 중인 attempt는 끝까지 갑니다.'}">${label}</button>`;
 return `<tr class="group"><td colspan="${columnCount('goals')}"><div class="goal-group-actions"><button data-goal-group="${esc(goalKey(g))}" aria-expanded="${!folded}"><span>${folded?'▸':'▾'}</span><strong class="clip">${esc([g.project_name,goalLabel(g,true)].filter(Boolean).join(' · '))}</strong>${goalWaitChips(g.waits_for,goals.filter(peer=>peer.project===g.project),'선행 G-','파일 대기 G-')}${badge(g.status)}${chip}<span class="count">${g.done}/${g.total}</span></button>${action}</div></td></tr>`;
}
export function finishedGoals(count,folded) {
 return `<tr class="group"><td colspan="${columnCount('goals')}"><button data-goal-group="@finished" aria-expanded="${!folded}">${folded?'▸':'▾'} 끝난 Goal <span class="count">${count}개</span></button></td></tr>`;
}
export function goalTaskRow(t,tasks,control={},engine='running') {
 return `<tr data-task="${esc(taskKey(t))}" tabindex="0" role="button"><td data-col="id" class="mono muted">${clipped(taskLabel(t,false))}</td><td data-col="title" class="task-title">${clipped(t.title,'full-title')}</td><td data-col="status"><span class="run-task-status"><span>${t.status==='blocked'?'<span class="blocked-mark">!</span>':''}${badge(t.status)}${clipped(taskHint(t,tasks,control,engine),'subtext')}</span>${untilButton(t,control,engine)}</span></td></tr>`;
}
export function taskMatches(t,q) {
 return `${t.project_name||''} ${t.goal} ${t.goal_title||''} ${taskLabel(t)} ${t.id} ${t.spec||''}`.toLowerCase().includes(q);
}
const graphRef = (t,id) => (t.project?t.project+'/':'')+(id.includes('/')?id:t.goal+'/'+id);
export function graphNodes(all,goal,q='') {
 if(!goal && !q)return all;
 const goals=new Set(all.filter(t=>(!goal||t.goal===goal) && taskMatches(t,q)).map(t=>t.goal));
 const own=all.filter(t=>goals.has(t.goal));
 const refs=new Set(own.flatMap(t=>[...(t.links||[]),...(t.waits||[])].map(id=>graphRef(t,id))));
 return all.filter(t=>goals.has(t.goal) || refs.has(taskKey(t)));
}
export function graphGroups(nodes,goals,q='',goal='') {
 const byID=new Map(nodes.map(t=>[taskKey(t),t]));
 return goals.filter(g=>!['done','closed'].includes(g.status) && (!goal || g.id===goal)).flatMap(g=>{
  const own=nodes.filter(t=>t.goal===g.id && t.project===g.project);
  if(!own.length || q && !own.some(t=>taskMatches(t,q)))return [];
  const refs=new Set(own.flatMap(t=>[...(t.links||[]),...(t.waits||[])].map(id=>graphRef(t,id))));
  const external=[...refs].map(id=>byID.get(id)).filter(t=>t && t.goal!==g.id);
  // References are leaves, never a recursive expansion of another Goal.
  return [{g,rows:[...own,...external.map(t=>({...t,links:[],waits:[]}))]}];
 });
}
export async function boardGraph(nodes,goals,q='',goal='',cache=new Map()) {
 const groups=graphGroups(nodes,goals,q,goal);
 if(!groups.length)return empty(q?'일치하는 Task가 없습니다.':'열린 Goal이 없습니다.');
 return (await Promise.all(groups.map(({g,rows},index)=>graphGoal(rows,g,goals,q,index,cache)))).join('');
}
async function graphGoal(nodes,g,goals,q,index,cache) {
 const layout=await graphLayout(nodes,g,cache), {positions}=layout;
 const namespace=g.project?Array.from(g.project,c=>c.codePointAt(0).toString(16)).join('-')+'-':'';
 const routes=graphRoutes(layout), marker=`graph-arrow-${namespace}${index}`;
 const width=Math.max(layout.width,...routes.flatMap(e=>e.points.map(p=>p[0]+12)));
 const height=Math.max(layout.height,...routes.flatMap(e=>e.points.map(p=>p[1]+12)));
 let edges='', cards='';
 for(const e of routes) {
  if(e.wait) {
   edges+=`<path class="graph-edge wait" d="${e.d}" data-edge-source="${esc(taskKey(e.source.t))}"><title>파일 겹침</title></path>`;
   continue;
  }
  const edgeClass=`graph-edge${e.cross?' cross':''}${e.done?' done':''}`;
  // A solid final segment connects even a dashed cross-Goal line to its head.
  edges+=`<path class="${edgeClass}" d="${e.d}" data-edge-source="${esc(taskKey(e.source.t))}"/><path class="${edgeClass} tip" d="${e.tail}" data-edge-source="${esc(taskKey(e.source.t))}" marker-end="url(#${marker}-${e.tone})"/>`;
 }
 for(const p of positions.values()) {
  const t=p.t;
  const nodeClass=`class="graph-node${p.outside?' outside':''}${q && taskMatches(t,q)?' match':''}"`;
  const origin=goals.find(origin=>origin.id===t.goal);
  const label=p.outside?`G-${origin?.seq ?? t.goal_seq} · ${taskLabel(t,false)}`:taskLabel(t,false);
  const title=p.outside?`${origin?.title || t.goal_title || t.goal} · ${t.title}`:t.title;
  cards+=`<foreignObject x="${p.x}" y="${p.y}" width="180" height="52"><div ${nodeClass} data-task="${esc(taskKey(t))}" data-status="${esc(t.status)}" tabindex="0" role="button" aria-pressed="false" title="${esc(p.outside?label+' | '+title:taskLabel(t))}"><div class="graph-node-head"><span class="mono">${esc(label)}</span>${badge(t.status)}</div>${clipped(title)}</div></foreignObject>`;
 }
 const markers=['normal','cross','done','highlight'].map(tone=>`<marker id="${marker}-${tone}" markerUnits="userSpaceOnUse" markerWidth="8" markerHeight="8" refX="8" refY="4" orient="auto"><path class="graph-arrow ${tone}" d="M 0 0 L 8 4 L 0 8 Z"/></marker>`).join('');
 const label=[g.project_name,goalLabel(g,true)].filter(Boolean).join(' · ');
 const heading=`<div class="graph-label"><span class="clip" title="${esc(label)}">${esc(label)}</span>${g.stopped?'<span class="chip">종료됨</span>':''}${goalWaitChips(g.waits_for,goals)}${bulkExecution(g.execution_ui)}</div>`;
 return `<section class="graph-goal" data-graph-goal="${esc(goalKey(g))}">${heading}<div class="graph-scroll" data-graph-scroll="${esc(goalKey(g))}"><svg width="${width}" height="${height}" aria-label="${esc(label)} Task 의존 그래프"><defs>${markers}</defs>${edges}<g class="graph-overlay" data-marker="${marker}-highlight" aria-hidden="true"></g>${cards}</svg></div></section>`;
}
export function eventChip(e) {
 let tone='tool';
 if(e.kind==='stage_start')tone='start';
 if(['model_request','model_response'].includes(e.kind))tone='model';
 if(e.kind==='note')tone='note';
 if(e.kind==='tool_result'||e.kind==='tool_call'){
  if(['read_file','list_dir','search'].includes(e.label))tone='read';
  if(['edit_file','write_file','delete_file'].includes(e.label))tone='write';
  if(e.label==='run')tone='run';
  if(['submit','ask_user'].includes(e.label))tone='submit';
  if(e.tone==='error')tone='error';
 }
 else if(e.kind==='needs_input'||e.label==='needs_input'||e.label==='실패'||/fail|error/.test(e.kind)||/fail|error/.test(e.label))tone='error';
 return `<span class="kind-chip kind-${tone}" title="${esc(e.kind)}">${esc(e.label)}</span>`;
}
function quotaReset(at,now) {
 const date=dateAt(at), seconds=date?(date.getTime()-now)/1000:0;
 if(seconds<=0)return '<small class="quota-reset-time"><span>갱신 대기</span><span>—</span></small>';
 const days=Math.floor(seconds/86400), hours=Math.floor(seconds%86400/3600), minutes=Math.floor(seconds%3600/60);
 const left=days?`${days}일 ${hours}시간`:hours?`${hours}시간 ${minutes}분`:minutes?`${minutes}분`:'1분 이내';
 return `<small class="quota-reset-time" title="${esc(stamp(date))}"><span>${left} 후</span><span>${pad(date.getMonth()+1)}/${pad(date.getDate())} ${hourMinute(date)}</span></small>`;
}
export function quotaWindows(q,now=Date.now()) {
 if(q.kind==='api_key')return '';
 return (q.windows||[]).map(w=>`<div class="quota-window ${quotaTone(w)}"><div class="row"><span>${esc(w.label)}</span><strong>${Math.round(w.used_percent)}%</strong></div><progress max="100" value="${w.used_percent}"></progress>${quotaReset(w.resets_at,now)}</div>`).join('') || '<small>한도 정보 없음</small>';
}
export function accountBadge(a) {
 const text=a.state==='active'?'사용 중':a.state==='exhausted'?`${a.reason?.startsWith('credit:')?'크레딧 소진':'한도 소진'}${a.until?' · '+stamp(a.until)+'까지':''}`:a.state==='rejected'?`거부됨${a.reason?' · '+a.reason.split('\n')[0]:''}`:'대기';
 return `<span class="badge ${a.state==='exhausted'||a.state==='rejected'?'warning':''}">${esc(text)}</span>`;
}
export function quotaChoice(rows,choice) {
 const exact=rows.find(q=>q.key===choice);
 const accounts=rows.filter(q=>q.provider===choice);
 return exact || accounts.find(q=>q.connected && q.state==='active') || accounts[0] || rows[0];
}
export function quotaName(name,key) {
 if(key && name===key)return '';
 return String(name||'').replace(/([^\s@<>]+)@([^\s@<>]+)/g,(_,local,domain)=>Array.from(local).slice(0,Math.min(2,Array.from(local).length-1)).join('')+'***@'+domain);
}
export function quotaCredits(value) {
 if(value==null || String(value).trim()==='')return '—';
 const number=Number(value);
 return Number.isFinite(number)?Math.trunc(number).toLocaleString('en-US'):String(value);
}
export function quotaDetails(q,selected) {
 if(q.kind==='api_key')return `<div class="quota-account ${q.key===selected?'selected':''}" data-quota="${esc(q.key)}" tabindex="0" role="button" aria-pressed="${q.key===selected}"><strong>${q.rank}. ${esc(q.name)}</strong>${accountBadge(q)}<small>API 크레딧</small></div>`;
 const issue=['exhausted','rejected'].includes(q.state)?accountBadge({...q,reason:quotaName(q.reason)}):'';
 return `<div class="quota-account ${q.key===selected?'selected':''}" data-quota="${esc(q.key)}" tabindex="0" role="button" aria-pressed="${q.key===selected}"><strong class="quota-name">${q.rank}. ${esc(quotaName(q.name,q.key)||'계정 '+q.rank)}</strong>${issue}${!q.connected?'<small class="warning">연결 안 됨 · <a href="/settings/accounts">계정 연결 설정 →</a></small>':''}<small class="quota-meta">플랜 ${esc(quotaName(q.plan)||'—')}${q.provider==='codex'?' · credits '+esc(quotaCredits(q.credits)):''}</small>${quotaWindows(q)}<small class="quota-observed" title="${esc(stamp(q.observed_at))}">관측 ${relative(q.observed_at)}</small>${q.error?`<p class="warning" title="${esc(stamp(q.error_at))}">조회 오류 · ${esc(quotaName(q.error))}</p>`:''}</div>`;
}
export const providerName = provider => ({codex:'Codex',claude:'Claude',xai:'xAI'}[provider]||provider);
const quotaTone = w => w.used_percent>=80 || w.severity && w.severity!=='normal' ? 'warning':'';
const quotaValue = w => w.used != null && w.limit != null ? `${esc(w.used)} / ${esc(w.limit)}` : '';
// quotaSkipChip marks a judged window at 100% or more (§17.39-5): skipped, or
// kept by credits when the provider allows them and credits are not known absent.
const quotaSkipChip = (q,w,credits) => w.used_percent>=100 && Date.parse(w.resets_at)>Date.now() ? (credits?.[q.provider] && q.credit_state!=='none' ? '<span class="chip quota-credit">크레딧</span>' : '<span class="chip quota-skip">건너뜀</span>') : '';
export function quotaCells(q,credits) {
 if(q?.kind==='api_key')return ['<small>API 크레딧</small>','—'];
 const windows=q?.connected?q.windows||[]:[];
 return [windows.map(w=>`<div class="quota-line ${quotaTone(w)}"><span class="chip">${esc(w.label)}</span>${quotaSkipChip(q,w,credits)}<progress max="100" value="${w.used_percent}"></progress><strong>${Math.round(w.used_percent)}%</strong><small title="${quotaValue(w)}">${quotaValue(w)}</small></div>`).join('')||'<small>한도 정보 없음</small>',windows.map(w=>`<div class="reset-line" title="${esc(stamp(w.resets_at))}"><span class="chip">${esc(w.label)}</span> ${esc(resetText(w.resets_at))}</div>`).join('')||'—'];
}
const projectProgress = d => ({total:d.goals.reduce((n,g)=>n+g.total,0),done:d.goals.reduce((n,g)=>n+g.done,0)});
export function projects(d) {
 const rows=d.projects.map(p=>{
  const {done,total}=projectProgress({goals:d.goals.filter(g=>g.project===p.id)});
  return `<tr><td><a href="/tasks?project=${esc(p.id)}">${esc(p.name)}</a>${p.current?'<small>운영 대상</small>':p.execution_ui?.execution_control?.available?'<small>실행 제어 · 기타 읽기 전용</small>':'<small>읽기 전용</small>'}</td><td class="mono">${clipped(p.path)}${p.error?`<small>${esc(p.error)}</small>`:''}</td><td>${p.error?'—':`${done}/${total} <small>${total?Math.round(done/total*100):0}%</small>`}</td><td>${p.counts?.running??'—'}</td><td>${p.counts?p.counts.pending+p.counts.ready:'—'}</td><td><button data-project="${esc(p.id)}">Goal · 개요</button>${bulkExecution(p.execution_ui)}</td></tr>`;
 }).join('');
 const bulk=d.projects.some(p=>p.execution_ui?.execution_control?.contract===1);
 return `${bulk?'<div class="table-scroll" tabindex="0" aria-label="프로젝트 표 가로 스크롤">':''}<table class="project-table${bulk?' bulk-project-table':''}"><thead><tr><th>프로젝트</th><th>경로</th><th>진행</th><th>실행</th><th>대기</th><th>상세</th></tr></thead><tbody>${rows}</tbody></table>${bulk?'</div>':''}`;
}
export function projectPanel(d,tab='goals') {
 const {total,done}=projectProgress(d), p=d.project;
 const goals=d.goals.length?`<table class="goal-table"><thead><tr><th>Goal</th><th>상태</th><th>진행</th></tr></thead><tbody>${d.goals.map(g=>{
  const task=(d.goal_tasks||d.tasks||[]).find(t=>t.project===p.id && t.goal===g.id);
  return `<tr id="project-goal-${esc(g.id)}"><td><strong>${clipped(goalLabel(g,true))}</strong><small>${clipped(g.summary || g.id)}</small>${task?`<button data-goal-open="${esc(taskKey(task))}">Goal 설계</button>`:''}</td><td>${badge(g.status)}${goalIssueCard(g)}</td><td>${g.done}/${g.total}</td></tr>`;
 }).join('')}</tbody></table>`:empty('등록된 Goal이 없습니다.');
 return `<div class="detail-context"><i class="dot on"></i>${esc(p.name)}</div><h2>${esc(p.name)}</h2><div class="row detail-state">${badge(d.engine.restarting?'재시작 중':d.engine.state)}<span class="chip">${done}/${total}</span></div><nav class="panel-tabs"><button data-project-tab="goals" class="${tab==='goals'?'active':''}">목표</button><button data-project-tab="overview" class="${tab==='overview'?'active':''}">개요</button></nav>`+(tab==='goals'?goals:`<dl class="overview-values"><dt>경로</dt><dd class="mono">${esc(p.path)}</dd><dt>병합 브랜치</dt><dd class="mono">${esc(p.branch||'—')}</dd><dt>설정 파일</dt><dd class="mono">${esc(p.path)}/.theora/config/theora.json</dd></dl>`);
}
export function goalIssueCard(g) {
 const link=g.issue_url, issue=g.issue ? (link && /^https:\/\//.test(link)?`<a href="${esc(link)}" target="_blank" rel="noopener noreferrer">issue #${esc(g.issue)}</a>`:`issue #${esc(g.issue)}`):'';
 const text=g.issue_close_failed || (g.issue_wait?'issue 없음 — 대기':'');
 return `<small>${issue}</small>${text?`<small class="warning">${esc(text)}</small>`:''}`;
}
export function doneTable(data) {
 const start=data.rows.length?(data.page-1)*50+1:0, end=data.rows.length?start+data.rows.length-1:0;
 const row=t=>`<tr data-task="${esc(taskKey(t))}" tabindex="0" role="button"><td data-col="goal">${goalCell(t)}</td><td data-col="id" class="mono muted">${clipped(taskLabel(t,false))}</td><td data-col="title" class="task-title">${clipped(t.title,'full-title')}${badge('done')}${t.project_name?clipped(t.project_name,'subtext project-origin'):''}</td><td data-col="attempt" class="mono">${t.attempt??'—'}</td><td data-col="commit" class="mono" title="${esc(t.merged_commit||'—')}">${esc((t.merged_commit||'').slice(0,12)||'—')}</td><td data-col="completed" class="muted" title="${esc(stamp(t.updated_at))}">${esc(doneTime(t.updated_at))}</td></tr>`;
 const rows=data.groups?.length?data.groups.map(g=>`<tr class="group"><td colspan="${columnCount('done')}">${esc(g.project_name)} · ${esc(goalLabel({id:g.goal,seq:g.rows[0]?.goal_seq}))} · ${esc(g.goal_title)}</td></tr>`+g.rows.map(row).join('')).join(''):data.rows.map(row).join('');
 return `${data.rows.length?tableFrame('done','',rows):empty('완료한 Task가 없습니다.')}<div class="pager"><button id="prev" ${data.page===1?'disabled':''}>이전</button><span>${start}–${end} / ${data.total}</span><button id="next" ${data.page*50>=data.total?'disabled':''}>다음</button></div>`;
}
export function usageSummary(totals) {
 const cols=[['uncached','uncached 입력'],['input','전체 입력 (캐시 포함)'],['output','출력'],['responses' in totals?'responses':'runs','responses' in totals?'응답 수':'run 수']];
 return cols.map(([key,label])=>`${key==='runs'?'run':key==='responses'?'응답':label} ${totals[key].toLocaleString()}`).join(' · ');
}
export function usage(data,goals=[],by='goal') {
 const model='responses' in data.total;
 const jev=by==='goal' && 'jev' in data.total;
 const cols=[['uncached','uncached 입력'],['input','전체 입력 (캐시 포함)'],['output','출력'],[model?'responses':'runs',model?'응답 수':'run 수']];
 const max=Math.max(1,...data.rows.map(r=>r.uncached));
 const label=r=>by==='goal'?goalLabel(goals.find(g=>g.id===r.id)||{id:r.id,title:r.id},true):r.id;
 return data.rows.length?`<table class="usage-table"><thead><tr><th>${by==='goal'?'Goal':by==='stage'?'역할':'모델'}</th>${cols.map(([,label])=>`<th>${label}</th>`).join('')}${model?'':'<th>실패</th>'}${jev?'<th>Jev (추정)</th>':''}</tr></thead><tbody>${data.rows.map(r=>`<tr><td>${clipped(label(r))}</td><td>${r.uncached.toLocaleString()}<progress value="${r.uncached}" max="${max}"></progress></td><td>${r.input.toLocaleString()}</td><td>${r.output.toLocaleString()}</td><td>${model?r.responses:r.runs}</td>${model?'':`<td>${r.failed}</td>`}${jev?`<td>${esc(r.jev)}</td>`:''}</tr>`).join('')}</tbody></table>`:empty('사용량이 없습니다.');
}
// judgeUsage is the Jev (TypeSafe) table, apart from provider rows. No balance API exists.
export function judgeUsage(j) {
 if(!j)return '';
 const rows=[['today','오늘 (UTC)'],['month','이번 달 (UTC)'],['all','전체']].map(([k,label])=>`<tr><td>${label}</td><td>${j[k].requests.toLocaleString()}</td><td>${j[k].input.toLocaleString()}</td><td>${j[k].output.toLocaleString()}</td><td>${esc(j[k].cost)}</td></tr>`).join('');
 return `<section class="judge-usage" id="judge-usage"><h3>${esc(j.name)}</h3><table class="usage-table"><thead><tr><th>기간</th><th>요청</th><th>입력</th><th>출력</th><th>비용 (추정)</th></tr></thead><tbody>${rows}</tbody></table><small>${j.cap?`월 상한 ${esc(j.cap)} · ${j.percent}% · `:''}${esc(j.status)} · 잔액은 <a href="${esc(j.url)}" target="_blank" rel="noopener noreferrer">TypeSafe 콘솔</a>에서 확인</small></section>`;
}
// judgeLine is the sidebar Jev line: this month's estimate, cap, status and console link.
export function judgeLine(j) {
 if(!j)return '';
 const cap=j.cap?` / ${esc(j.cap)} · ${j.percent}%`:'';
 return `<div class="card" id="judge-line"><div class="row"><strong>Jev</strong><span class="badge ${j.status==='정상'?'':'warning'}">${esc(j.status)}</span></div><small>이번 달 ${esc(j.month.cost)} (추정)${cap}</small><a href="${esc(j.url)}" target="_blank" rel="noopener noreferrer">TypeSafe 콘솔 →</a></div>`;
}
export function goalOverview(g, selected, issueURL='') {
 const done=g.tasks.filter(t=>t.status==='done').length;
 const until=g.execution?.contract!==1 && !g.readonly && g.tasks.some(t=>!taskEnded(t)) && !['done','closed'].includes(g.status)?actionButton('이 Goal까지 실행','run-until',`data-target="${esc(g.id)}"`):'';
 const issue=g.issue?(/^https?:\/\//.test(issueURL)?`<a href="${esc(issueURL)}" target="_blank" rel="noopener noreferrer">issue #${esc(g.issue)}</a>`:`issue #${esc(g.issue)}`):'';
 return `<h2>${esc(goalLabel(g,true))}</h2><div class="markdown">${md(g.summary)}</div><div class="row">${badge(g.status)} ${issue} <span class="chip">${done}/${g.tasks.length}</span>${until}${!['done','closed'].includes(g.status)?bulkExecution(g.execution_ui):''}</div><ul class="goal-checklist">${g.tasks.map(t=>`<li data-task="${esc(taskKey({...t,goal:g.id,project:g.project}))}" class="${selected===taskKey({...t,goal:g.id,project:g.project})?'selected':''}"><button data-task="${esc(taskKey({...t,goal:g.id,project:g.project}))}"><span class="mono">${t.status==='done'?'[x]':'[ ]'}</span> ${esc(taskLabel(t))}</button>${badge(t.status)}</li>`).join('')}</ul><section class="markdown">${md(g.design || g.spec)}</section>`;
}
export function taskOverview(t, goal) {
 return `<div id="overview-data">${taskOverviewData(t,goal)}</div>`;
}
export function taskOverviewData(t, goal={}) {
 const links=ids=>ids.map(id=>{const [goal,taskID]=id.includes('/')?id.split('/'):[t.goal,id];const task=(t.related||[]).find(r=>r.goal===goal && r.id===taskID);return task?taskLink(task)+badge(task.status):esc(id);}).join(' ')||'없음';
 const brief=t.brief || {why:goal.summary || goal.title || t.goal_title,what:t.title,how:'spec 원문 참고'}, run=t.runs.at(-1);
 const who='implementer가 구현하고 reviewer가 검토한다'+(run?` · ${run.stage} · round ${run.round} · ${run.status}`:' · run 없음');
 const when=`선행 ${links(t.before)} 다음 · 후행 ${links(t.after)} 전 · ${badge(t.status)} · attempt ${esc(t.attempt)}`;
 const where=`<code>theora/${esc(t.goal+'/'+t.id)}/a${esc(t.attempt)}</code> → <code>goal/${esc(t.goal)}</code><br>touches: ${esc((t.touches||[]).join(', '))}<br>merged_commit: <code>${esc(t.merged_commit)||'—'}</code>`;
 const rows=[['왜',mdInline(esc(brief.why))],['무엇을',mdInline(esc(brief.what))],['어떻게',mdInline(esc(brief.how))],['누가',esc(who)],['언제',when],['어디서',where]];
 const range=t.execution?`<section class="execution-range"><h3>시작 범위</h3><p>이 Task와 필요한 미완료 선행 Task 전체를 시작합니다. 종료는 이 Task만 대상으로 합니다.</p>${(t.execution_before||[]).map(dep=>taskLink({...dep,project:t.project})+badge(dep.status)).join(' ')||'미완료 선행 없음'}</section>`:'';
 return range+`<table class="task-brief"><tbody>${rows.map(([label,text])=>`<tr><th scope="row">${label}</th><td class="markdown">${text}</td></tr>`).join('')}</tbody></table><details><summary>완료 조건 · 변경 허용 경로 · spec 원문</summary><div class="markdown">${md(t.spec)}</div></details><div class="run-table"><table><thead><tr>${['id','attempt','round','stage','status','failure','시작','종료','uncached 입력','출력'].map(x=>`<th>${x}</th>`).join('')}</tr></thead><tbody>${t.runs.map(r=>`<tr>${[r.id,r.attempt,r.round,r.stage,r.status,r.failure,stamp(r.started_at),stamp(r.finished_at),r.uncached,r.output].map(x=>`<td>${esc(x)}</td>`).join('')}</tr>`).join('')}</tbody></table></div>`;
}
export function roleEntryBadge(accounts,provider,now=Date.now()) {
 const rows=accounts.filter(a=>a.provider===provider && a.connected);
 if(!rows.length)return '';
 if(rows.every(a=>a.state==='rejected'))return '<span class="badge warning">거부됨</span>';
 if(rows.every(a=>a.state==='exhausted' && Date.parse(a.until)>now)) {
  const until=rows.reduce((first,a)=>Date.parse(a.until)<Date.parse(first)?a.until:first,rows[0].until);
  return `<span class="badge warning">한도 소진 · ${esc(stamp(until))}까지</span>`;
 }
 return '';
}
// Optional roles: an empty list turns them off (DESIGN 17.35-4).
export const offRoles=['curator','retro'];
export function configuredModels(roles) {
 return new Set(Object.values(roles).flat().map(r=>r.provider+':'+r.model));
}
export function modelWindow(models,value) {
 const colon=value.indexOf(':'), provider=value.slice(0,colon), id=value.slice(colon+1);
 return value?Number((models[provider]||[]).find(m=>m.id===id)?.context_tokens||0):0;
}
export function modelMenu(name,value,models,shown=[],configured=new Set(),index=0,count=1) {
 const option=(key,label)=>`<button type="button" role="option" data-pick="${esc(key)}" aria-selected="${value===key}">${value===key?'✓ ':''}${label}</button>`;
 const groups=['codex','claude','xai'].map(provider=>{
  const items=new Map((models[provider]||[]).map(m=>[m.id,m]));
  for(const key of [...configured,value])if(key.startsWith(provider+':') && !items.has(key.slice(provider.length+1)))items.set(key.slice(provider.length+1),{id:key.slice(provider.length+1),listed:false,context_tokens:0});
  const list=[...items.values()].sort((a,b)=>a.id.localeCompare(b.id)).filter(m=>!shown.length || shown.includes(provider+':'+m.id) || configured.has(provider+':'+m.id) || value===provider+':'+m.id);
  return list.length?`<div role="group" aria-label="${providerName(provider)}"><div class="menu-head">${providerName(provider)}</div>${list.map(m=>option(provider+':'+m.id,esc(m.id)+(m.listed?'':' (목록에 없음)'))).join('')}</div>`:'';
 }).join('');
 const move=(label,step,off)=>`<button type="button" role="option" data-move="${step}" ${off?'disabled':''}>${label}</button>`;
 return (offRoles.includes(name)?option('','끄기'):'')+groups+`<div class="menu-actions" role="group" aria-label="순서">${move('위로','up',index===0)}${move('아래로','down',index===count-1)}${count>1?move('삭제','delete',false):''}</div>`;
}
export function shownModelsCard(models,shown,roles,newModels=new Set(),busy=false) {
 const configured=configuredModels(roles);
 const groups=['codex','claude','xai'].map(provider=>{
  const items=models[provider]||[], status=models.status?.[provider];
  const note=!status?'목록 받는 중…':!status.ok?'목록을 받지 못함 · 설정값만':!items.length?'이 provider의 모델 없음':'';
  return `<div class="shown-group"><strong>${providerName(provider)}</strong> <small title="${esc(status?.error||'')}">${note}</small><div>${items.map(m=>{
   const key=provider+':'+m.id, used=configured.has(key);
   return `<label title="${used?'역할에 설정됨':''}"><input type="checkbox" data-shown="${esc(key)}" ${!shown.length||shown.includes(key)||used?'checked':''} ${used?'disabled':''}>${esc(m.id)}${newModels.has(key)?'<span class="badge">새 모델</span>':''}</label>`;
  }).join('')}</div></div>`;
 }).join('');
 return `<section class="shown-models" id="shown-models"><div class="row"><div class="shown-pick"><button type="button" class="shown-toggle" aria-haspopup="true" aria-expanded="false">사용 모델 · ${shown.length?shown.length+'개':'전부'} ▾</button><div class="shown-menu" role="group" aria-label="사용 모델" hidden>${groups}<div class="menu-actions">${actionButton(busy?'갱신 중…':'새 모델 갱신','models-refresh',busy?'disabled':'')}</div></div></div><small class="save-status"></small></div><p class="model-error"></p></section>`;
}
export function roleEntry(name,r,index,count,models,accounts,shown=[],configured=new Set()) {
 const value=r.provider?r.provider+':'+r.model:'', codex=r.provider==='codex', tokens=Number(r.context_tokens||0);
 const field=!!value && (modelWindow(models,value)===0 || tokens>0);
 return `<div class="role-entry" data-index="${index}" data-model="${esc(value)}"><div class="model-line" aria-roledescription="드래그로 순서 변경"><button type="button" class="fast-toggle" aria-pressed="${codex&&r.service_tier==='priority'}" aria-label="fast mode" title="${codex?'fast mode':'fast는 Codex만'}" ${codex?'':'disabled'}>⚡</button><div class="model-pick"><button type="button" class="model-name" aria-haspopup="listbox" aria-expanded="false"><strong>${esc(r.model)||'모델 선택'} ▾</strong><small>${esc(r.provider)}</small></button><div class="model-menu" role="listbox" aria-label="모델" hidden>${modelMenu(name,value,models,shown,configured,index,count)}</div></div><label class="effort-control"><output>${esc(r.effort)}</output><input name="effort" aria-label="effort" type="range" min="0" max="0" value="0" data-current="${esc(r.effort)}"></label><div class="entry-state">${roleEntryBadge(accounts,r.provider)}</div></div><label class="window-field" ${field?'':'hidden'}>컨텍스트 창 (토큰)<input name="context_tokens" type="number" min="0" value="${tokens}"></label><small class="window-note" hidden>이 모델의 컨텍스트 창을 모른다. 토큰 수를 적어야 엔진이 시작된다</small><p class="model-error"></p></div>`;
}
export function roleCards(roles,models,inherited={},accounts=[],shown=[]) {
 const descriptions={implementer:'Task worktree에서 구현',reviewer:'독립 diff 검토',maestro:'Goal 조정',designer:'설계 채팅에서 초안 작성',briefer:'Telegram 브리핑',curator:'교훈 갱신 · 모델의 끄기를 선택하면 끄기',retro:'운영 회고 · 모델의 끄기를 선택하면 끄기'};
 const configured=configuredModels(roles);
 const card=name=>`<section class="card role role-${name}" data-role="${name}" data-off="${offRoles.includes(name)&&!roles[name].length}"><div class="row"><h2>${name==='designer'?'Designer — 설계 채팅':name[0].toUpperCase()+name.slice(1)}</h2><small class="save-status"></small></div><small>${descriptions[name]}</small><small class="role-inherited">${inherited[name]?esc(inherited[name])+' 설정을 따름':''}</small><div class="role-entries">${(roles[name].length?roles[name]:[{provider:'',model:'',effort:'high'}]).map((r,i)=>roleEntry(name,r,i,roles[name].length,models,accounts,shown,configured)).join('')}</div>${actionButton('+ 모델 추가','role-add','class="text-btn role-add"')}</section>`;
 const size=name=>2+Math.max(1,roles[name].length), height=column=>column.reduce((n,name)=>n+size(name),0);
 const left=['implementer','maestro','designer'], right=['reviewer','briefer'];
 // ponytail: only the optional roles float, by estimated height (2 rows of title/add + model rows); measure the DOM if estimates miss.
 for(const name of offRoles)(height(left)<=height(right)?left:right).push(name);
 return `<div class="role-grid">${[left,right].map(column=>`<div class="role-col">${column.map(card).join('')}</div>`).join('')}</div>`;
}
export function telegramState(t) {
 return `<p>연결된 chat: ${esc(t.chat_title||'없음')}</p><p>연결 대기: ${esc(t.pending?.chat_title||'없음')}</p>${actionButton('이 chat 연결','telegram-bind',t.pending?'':'disabled')}${actionButton('테스트 메시지','telegram-test',t.chat_title?'':'disabled')}${actionButton('연결 해제','telegram-unbind',t.configured?'':'disabled')}<p class="warning">${esc(t.error)}</p>`;
}
export function accountRow(a) {
 const attrs=`data-provider="${esc(a.provider)}" data-account="${esc(a.key)}"`;
 const expired=Date.parse(a.subscription_until)<=Date.now();
 const tokenAt=String(a.expires_at??'');
 const tokenPast=tokenAt && !tokenAt.startsWith('0001') && Date.parse(tokenAt)<Date.now();
 const tokenText=tokenPast?`토큰 만료됨 · 다음 사용 때 갱신 (${esc(stamp(a.expires_at))})`:`토큰 만료 ${esc(stamp(a.expires_at))}`;
 return `<tr ${attrs} tabindex="0" aria-roledescription="드래그로 순서 변경 · Alt+↑↓"><td><strong>${a.rank}. ${esc(a.name||a.key)}</strong><small class="mono">${esc(a.key)}</small></td><td class="quota-use"></td><td class="quota-reset"></td><td>${accountBadge(a)}<small>${a.account_id?esc(a.account_id)+' · ':''}${a.connected?'● 연결됨':'○ 연결 안 됨'}</small>${a.plan?`<p>플랜 ${esc(a.plan)}${a.subscription_status?' · '+esc(a.subscription_status):''}</p>`:''}${a.kind==='api_key'?'':`<p>${tokenText}</p>`}${a.subscription_until?`<p class="${expired?'warning':''}">구독 만료 ${esc(stamp(a.subscription_until))}${a.provider==='codex'?'':' (시작일 기준 매월)'}</p>`:''}<p class="error-text">${esc(a.error)}</p></td><td class="account-actions">${actionButton('연결 해제','provider-disconnect',attrs+' class="btn-danger"')}</td></tr>`;
}
export function accountGroups(data) {
 return actionButton('계정 정보 새로고침','accounts-refresh')+'<div class="provider-scroll"><table class="provider-table provider-head"><thead><tr><th>계정</th><th>사용량</th><th>리셋</th><th>상세</th><th>동작</th></tr></thead></table>'+['codex','claude','xai'].map(provider=>{
  const accounts=data.accounts.filter(a=>a.provider===provider);
  const error=data.login_error?.provider===provider?data.login_error:null;
  return `<section data-provider="${provider}"><div class="provider-band"><i class="dot provider-${provider}"></i><strong>${providerName(provider)}</strong><span class="count">${accounts.length}</span><label class="credit-toggle"><input type="checkbox" data-credits="${provider}" ${data.credits?.[provider]?'checked':''}> 한도 뒤 크레딧 사용</label>${actionButton('계정 추가','provider-connect',`data-provider="${provider}" class="btn-accent"`)}${provider==='claude'?actionButton('API 키 추가','provider-key-open'):''}</div>${provider==='claude'?`<div id="claude-key-form" hidden><label>API 키<input id="claude-key-input" type="password" autocomplete="off"></label>${actionButton('저장','provider-key')}</div>`:''}${error?`<p class="error-text" role="alert">${esc(error.message)} · ${esc(stamp(error.at))}</p>`:''}<table class="provider-table"><thead><tr><th>계정</th><th>사용량</th><th>리셋</th><th>상세</th><th>동작</th></tr></thead><tbody>${accounts.map(accountRow).join('')||'<tr><td colspan="5" class="muted">연결 안 됨</td></tr>'}</tbody></table></section>`;
 }).join('')+'</div>';
}
// judgeKeyCard stores the Jev key like the Telegram bot token (§17.42) and holds
// the on/off toggle and key delete (§17.44); only key presence is shown.
export function judgeKeyCard(j) {
 return `<div class="card" id="judge-key"><div class="row"><h2>Jev (TypeSafe)</h2><label class="credit-toggle"><input type="checkbox" data-judge-enabled ${j?.enabled?'checked':''}> 사용</label></div><p>판정 모델 API 키를 확인한 뒤 저장합니다. 켜기·끄기와 키 저장·삭제는 실행 중인 엔진에 바로 적용되며, 꺼져 있거나 키가 없으면 Jev 없이 진행합니다.</p><label>API 키<input id="judge-key-input" type="password" autocomplete="off" placeholder="API key"></label>${actionButton('확인','judge-key')}${actionButton('키 삭제','judge-delete',j?.key?'':'disabled')}<p>키 ${j?.key?'저장됨':'없음'} · <a href="${esc(j?.url||'')}" target="_blank" rel="noopener noreferrer">TypeSafe 콘솔 →</a></p></div>`;
}
export function budgetCard(budget) {
 if (!budget || budget.error) return `<div class="card budget-card"><h2>코드 예산</h2><p class="error-text">${esc(budget?.error||'예산 정보를 읽지 못했습니다.')}</p></div>`;
 const items=[['core_lines','core 합계 줄'],['core_package_lines','최대 core 패키지 줄'],['cmd_theora_lines','cmd/theora 줄'],['core_packages','core 패키지 수'],['sqlite_tables','SQLite 테이블 수']];
 const rows=items.map(([key,title])=>{const limit=budget.limits[key], measured=budget.measured[key], rate=100*measured/limit;return `<tr class="${rate>=90?'warning':''}"><td>${title}${budget.next_step?.[key]!=null?` · 다음 단계 ${esc(budget.next_step[key])}`:''}</td><td>${esc(limit)}</td><td>${esc(measured)}</td><td>${rate.toFixed(1)}%</td></tr>`;}).join('');
 return `<div class="card budget-card"><h2>코드 예산</h2><p class="mono">${esc(budget.root)}</p><div class="budget-table"><table><thead><tr><th>항목</th><th>상한</th><th>측정</th><th>사용률</th></tr></thead><tbody>${rows}</tbody></table></div><small>보기 전용 · 상한은 저장소의 theora.budget.json에서 Goal을 거쳐 바뀝니다.</small></div>`;
}
export function retroStatus(retro) {
 if(!retro)return '';
 const last=retro.last;
 return `<p>${retro.configured?'역할 설정됨':'역할 미설정'} · 다음 실행 예정: ${retro.next?esc(stamp(retro.next)):'없음'}</p>${last?`<p>지난 run ${esc(last.id)} · ${esc(stamp(last.finished_at))} · ${esc(last.trigger)} · ${esc(last.status)} · 카드 ${esc(last.cards)}개${last.failure?' · '+esc(last.failure):''}</p>`:'<p>지난 실행 없음</p>'}${retro.running?'<p>실행 중</p>':''}`;
}
export function retroCard(retro) {
 if(!retro)return '';
 return `<div class="card" id="retro-card"><h2>자가개선</h2><p>빈도와 시각은 다음 tick부터 적용됩니다. 역할 미설정이면 빈도는 저장만 됩니다.</p><label>빈도<select data-retro="every">${['off','12h','1d','3d','7d'].map(value=>`<option value="${value}" ${retro.every===value?'selected':''}>${value}</option>`).join('')}</select></label><label>시각<input type="time" data-retro="at" value="${esc(retro.at)}" required></label><p class="save-status" role="status"></p><p class="model-error" role="alert"></p><div id="retro-status">${retroStatus(retro)}</div>${actionButton('지금 한 번 실행','retro-run')}</div>`;
}
export function retroMetrics(data,since) {
 const values=Object.entries(data.values||{}).sort(([a],[b])=>a.localeCompare(b));
 const groups=[['Task (상위 10)',/^(tasks_done|task_wall_h|implement_runs|review_rejected|gate_failed)/],['ready 대기',/^ready_wait/],['대기 구간',/^(human_wait|maestro_wait)/],['리뷰 반복',/^(review_rounds|reraises)/],['flake 후보',/^(gate_flaky|test_failed_goals)/],['병합',/^merge_/],['보조 run',/^(aux_failed|interrupted|tokens_m|cached_pct)/]];
 const tables=groups.map(([title,pattern])=>{
  const rows=values.filter(([key])=>pattern.test(key));
  const recorded=rows.some(([key,m])=>key.includes('@') || m.value!==0 || m.runs?.length);
  return `<section class="card"><h2>${title}</h2>${recorded?`<table><thead><tr><th>지표</th><th>값</th><th>Runs</th></tr></thead><tbody>${rows.map(([key,m])=>`<tr><td>${esc(key)}</td><td>${esc(m.value)}</td><td>${(m.runs||[]).map(id=>data.run_links?.[id]?`<a href="${esc(data.run_links[id])}">${esc(id)}</a>`:esc(id)).join(' · ')}</td></tr>`).join('')}</tbody></table>`:empty('기간 안 기록 없음')}</section>`;
 }).join('');
 return `<label>기간<select id="ops-since">${['1d','7d','30d'].map(value=>`<option value="${value}" ${since===value?'selected':''}>${value}</option>`).join('')}</select></label><p>${esc(stamp(data.since))} ~ ${esc(stamp(data.until))}</p>${tables}`;
}
const compareNumber = (value,digits=1) => value==null?'–':Number(value).toFixed(digits);
const compareArms = arms => arms.map(a=>`<span class="chip compare-arm-chip">${esc(a.name)} ${esc(a.provider)}/${esc(a.model)}</span>`).join(' ');
const compareProgress = tasks => `${esc(tasks.done)}/${esc(tasks.total)} ${tasks.running?badge('running')+' '+esc(tasks.running):''}`;
export function compareList(data) {
 const rows=data.compares||[];
 const tools=actionButton('비교 만들기','compare-new','class="btn-accent"');
 return tools+(rows.length?`<div class="run-table"><table><thead><tr>${['비교','arm','쌍','진행','결과'].map(x=>`<th>${x}</th>`).join('')}</tr></thead><tbody>${rows.map(c=>`<tr data-compare="${esc(c.id)}" tabindex="0"><td><strong>${esc(c.id)}</strong><br><small title="${esc(stamp(c.created_at))}">${relative(c.created_at)}</small></td><td>${compareArms(c.arms)}</td><td>${esc(c.pairs)}</td><td>${compareProgress(c.tasks)}</td><td>${c.summary.map(s=>`${esc(s.arm)} ${s.passed}/${s.n}`).join(' · ')}</td></tr>`).join('')}</tbody></table></div>`:empty('비교가 없습니다'));
}
export function compareReport(data,goalPending=null) {
 const pending=goalPending?.goal===data.goal?goalPending.action:'', start=pending?pending==='goal-start':data.stopped;
 const control=actionButton(pending?(start?'시작 중…':'종료 중…'):(start?'시작':'종료'),'goal-'+(start?'start':'stop'),`data-goal="${esc(data.goal)}" ${pending?'disabled aria-busy="true"':''}`);
 const head=`<div class="detail-context">비교 · ${esc(goalLabel({seq:data.goal_seq,id:data.goal}))}</div><h2>${esc(data.id)}</h2><div class="row detail-state">${compareArms(data.arms)}<span class="chip">쌍 ${data.pairs_total}</span>${compareProgress(data.tasks)}<small>${esc(stamp(data.created_at))}</small><a class="btn" href="/api/compare/report/${esc(data.id)}" target="_blank" rel="noopener noreferrer">JSON</a>${control}</div>`;
 const summary=data.summary.map(s=>`<tr>${[s.arm,s.n,s.passed,s.n?`${s.r1_passed}/${s.n} (${compareNumber(s.r1_pass_rate*100)}%)`:'–',compareNumber(s.rounds_mean),s.implement_uncached,s.implement_output,s.wall_mean_min==null?'–':compareNumber(s.wall_mean_min)+'m',s.findings].map(x=>`<td>${esc(x)}</td>`).join('')}</tr>`).join('');
 const columns=['arm','attempt','passed','r1 PASS','라운드 평균','impl uncached','impl output','wall 평균','findings'];
 const pairs=data.pairs.map(p=>{
  const label=p.source_seq?`${goalLabel({seq:p.source_seq.goal})}/${taskLabel({seq:p.source_seq.task,title:p.source_title})}`:p.source;
  return `<tr data-compare="${esc(data.id)}"><td>${p.pair}</td><td><button data-task="${esc(p.source)}" title="${esc(label)}">${esc(label)}</button></td>${data.arms.map(a=>`<td>${compareCell(data.goal,p.arms[a.name])}</td>`).join('')}</tr>`;
 }).join('');
 const rule=data.rule?data.arms.slice(1).map(a=>`${esc(a.name)}/${esc(data.arms[0].name)}: PASS율 차 ${compareNumber(data.rule.pass_gap_points[a.name])}p · implement 토큰 비율 ${compareNumber(data.rule.implement_token_ratio[a.name],3)}`).join(' · '):'아직 끝난 attempt가 없는 arm이 있습니다';
 return `<section>${head}<h3>arm 요약</h3><div class="run-table"><table><thead><tr>${columns.map(x=>`<th>${x}</th>`).join('')}</tr></thead><tbody>${summary}</tbody></table></div><h3>쌍 결과</h3><div class="run-table"><table><thead><tr><th>쌍</th><th>Task</th>${data.arms.map(a=>`<th>${esc(a.name)}</th>`).join('')}</tr></thead><tbody>${pairs}</tbody></table></div><p class="muted">사전 등록 룰(model-compare 2-6): 20쌍 이상 · r1 PASS율 차 15%p 이내 · 비용 절반 이하. 현재 쌍 ${data.pairs_total} · ${rule}</p></section>`;
}
function compareCell(goal,c) {
 if(!c)return '–';
 const result=c.finished?`${badge(c.outcome)} r${c.rounds} · ${compareNumber(c.implement_uncached/1000)}k/${compareNumber(c.implement_output/1000)}k · ${compareNumber(c.wall_min)}m`:badge(c.status);
 const execution=c.attempt>1||c.execution>1||!c.finished?` · attempt ${c.attempt} · 실행 ${c.execution}`:'';
 return `<button data-task="${esc(goal+'/'+c.task)}">${result}${execution}${c.questions>0?' · ❓'+c.questions:''}</button>`;
}
export function compareDialog(id) {
 return `<h2>비교 만들기</h2><form id="compare-form"><fieldset><label>id <input name="id" value="${esc(id)}" pattern="[a-z0-9-]{1,24}" maxlength="24" required></label><h3>arm</h3><div id="compare-arms"></div><button type="button" data-action="compare-arm-add">+ arm</button><h3>Task 선택 · <output id="compare-count">선택 0개</output></h3><input id="compare-search" aria-label="완료 Task 검색" placeholder="id · 제목 · spec 검색"><div id="compare-candidates"></div><button type="button" id="compare-more" data-action="compare-more" hidden>더 보기</button></fieldset><p id="compare-error" class="error-text" role="alert"></p><button type="submit" class="btn-accent">등록</button><button type="button" data-action="compare-cancel">취소</button></form>`;
}
export function compareArm(name,models={}) {
 return `<section class="card compare-arm" data-model=""><div class="row"><label>이름 <input name="arm" value="${esc(name)}" pattern="[a-z0-9]{1,12}" maxlength="12" required></label><div class="model-pick"><button type="button" class="model-name" aria-haspopup="listbox" aria-expanded="false">모델 선택 ▾</button><div class="model-menu" role="listbox" aria-label="모델" hidden>${modelMenu('compare','',models)}</div></div><label>effort <select name="effort">${['low','medium','high'].map(e=>`<option ${e==='high'?'selected':''}>${e}</option>`).join('')}</select></label><button type="button" class="fast-toggle" aria-pressed="false" aria-label="fast mode" disabled>⚡</button><button type="button" data-action="compare-arm-delete">삭제</button></div></section>`;
}
export function compareCandidates(rows,selected) {
 return rows.map(t=>`<label class="row"><input type="checkbox" data-compare-source="${esc(taskKey(t))}" ${selected.has(taskKey(t))?'checked':''}><span>${esc(goalLabel({seq:t.goal_seq,id:t.goal}))}/${esc(taskLabel(t))} · touches ${t.touches}</span></label>`).join('')||empty('비교 가능한 완료 Task가 없습니다');
}
export function limitsCard(limits) {
 return `<div class="card"><h2>병렬 수</h2><p>저장하면 다음 admission부터 적용됩니다. 낮춰도 진행 중인 Task는 멈추지 않습니다.</p><div class="row"><label for="max-parallel-tasks">max_parallel_tasks</label><input id="max-parallel-tasks" type="number" min="1" max="16" step="1" required value="${esc(limits?.max_parallel_tasks)}">${actionButton('저장','settings-limits')}</div></div>`;
}
export function settings(data,tab) {
 let body='';
 if (tab==='accounts') body=accountGroups(data)+judgeKeyCard(data.judge);
 if (tab==='roles') body=shownModelsCard(data.models,data.models_shown||[],data.roles)+roleCards(data.roles,data.models,data.roles_inherited,data.accounts,data.models_shown);
 if (tab==='notify') body=`<div class="card"><h2>Telegram</h2><p>@BotFather의 토큰을 확인한 뒤 봇에게 개인 메시지를 보내세요.</p><label>봇 토큰<input id="telegram-token" type="password" autocomplete="off" placeholder="Bot token"></label>${actionButton('확인','telegram-token')}<div id="telegram-state">${telegramState(data.telegram)}</div></div>`+retroCard(data.retro);
 if (tab==='budget') body=limitsCard(data.limits)+budgetCard(data.budget);
 const menus=[['accounts','Provider 계정'],['roles','Role·모델'],['budget','병렬 수·코드 예산'],['notify','알림']];
 return `<div class="settings-layout"><nav class="settings-nav" aria-label="설정 메뉴">${menus.map(([key,title])=>`<a href="/settings/${key}" class="${tab===key?'active':''}">${title}</a>`).join('')}</nav><div class="settings-body"><div class="settings-heading"><div><h2>${menus.find(([key])=>key===tab)?.[1]||'Provider 계정'}</h2><small class="mono">.theora/config/theora.json</small>${tab==='roles'?'<p>저장하면 실행 중인 엔진이 다음 run부터 씁니다. 진행 중인 run은 원래 모델로 끝납니다.</p>':''}</div></div>${body}<div class="card settings-exit"><p>엔진 프로세스를 끕니다. 진행 중 run은 끊기고 다음 시작 때 이어 갑니다.</p>${actionButton('엔진 끄기','engine-stop')}${actionButton('UI 종료','ui-stop')}</div></div></div>`;
}
