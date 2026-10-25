export const empty = (text,next='') => {
 const links={
  projects:`<a href="/projects">${t('프로젝트 보기')}</a>`,
  filter:`<button type="button" data-clear-filter>${t('필터 지우기')}</button>`,
  'compare-new':`<button type="button" data-action="compare-new">${t('비교 만들기')}</button>`,
  'goal-add':`<button type="button" data-action="goal-add">${t('Goal 추가')}</button>`
 };
 return `<div class="empty">${esc(text)} ${links[next]||''}</div>`;
};
export const skeleton = () => `<div class="skeleton" aria-label="${t('불러오는 중')}">`+ '<div></div>'.repeat(3)+'</div>';
export function stale(at,error) {
 const known=!!at && !String(at).startsWith('0001') && Number.isFinite(Date.parse(at));
 const minutes=known?Math.max(0,Math.floor((Date.now()-Date.parse(at))/60000)):NaN;
 return `<span class="stale" tabindex="0" data-tip="${esc(String(error).split('\n')[0])}">${icons.alert}${known?t('마지막 확인 {0}분 전',minutes):t('관측 없음')}</span>`;
}
export function readExpansion(node,event) {
 if(event.key && !['Enter',' '].includes(event.key))return false;
 const control=event.target.closest?.('a,button,input,select,textarea');
 if(control && control!==node)return false;
 if(event.key)event.preventDefault();
 event.stopPropagation();
 node.setAttribute('aria-expanded',String(node.getAttribute('aria-expanded')!=='true'));
 return true;
}
export const taskStatus = t => {
 if(t.execution?.active)return 'running';
 if(t.execution && t.status==='running' && !t.execution.stopping)return 'pending';
 return t.status==='ready'?'pending':t.status;
};
export const badge = (status,label) => {
 status=taskStatus({status});
 return `<span class="badge ${esc(status)}">${esc(label??statusName(status))}</span>`;
};
export const pendingButton = (text, title=t('다음 단계에서 연결할 쓰기 동작')) => `<button disabled title="${esc(title)}">${esc(text)}</button>`;
// Touch reorder starts here; the row body stays a scroll so a swipe is not a priority write (§18.9).
const orderHandle = () => `<button type="button" class="icon-btn order-handle" aria-label="${t('순서 이동')}" data-tip="${t('순서 이동')}">${icons.grip}</button>`;
export const actionButton = (text, action, attrs='',kind='') => {
 text=t(text);
 const all=`data-action="${esc(action)}" ${attrs}`;
 const icon=action==='provider-disconnect'?(kind==='api_key'?'trash':'x'):action==='judge-delete'?'trash':action==='role-add'?'plus':action==='accounts-refresh'||action==='models-refresh'?'refresh':'';
 if(icon)return `<button type="button" class="icon-btn" aria-label="${esc(text)}" data-tip="${esc(text)}" ${all.replace(/class="[^"]*"/g,'')}>${icons[icon]}</button>`;
 return attrs.includes('role="menuitem"')||['account-cancel','approve-command','goal-close','judge-delete','provider-disconnect','telegram-unbind','provider-key','judge-key','telegram-token'].includes(action)?`<button ${all}>${esc(text)}</button>`:smallButton(text,all);
};
export const relative = (value,now=Date.now()) => {
 const seconds = Math.floor((now-Date.parse(value))/1000);
 if (!Number.isFinite(seconds) || String(value).startsWith('0001')) return t('관측 없음');
 const ahead = seconds < 0, abs = Math.abs(seconds);
 if (abs < 60) return ahead ? t('1분 이내 후') : t('방금');
 if (abs < 3600) return ahead?t('{0}분 후',Math.floor(abs/60)):t('{0}분 전',Math.floor(abs/60));
 if (abs < 86400) {
  const hours = Math.floor(abs/3600), minutes = Math.floor((abs%3600)/60);
  if(minutes)return ahead?t('{0}시간 {1}분 후',hours,minutes):t('{0}시간 {1}분 전',hours,minutes);
  return ahead?t('{0}시간 후',hours):t('{0}시간 전',hours);
 }
 const days = Math.floor(abs/86400), hours = Math.floor((abs%86400)/3600);
 if(hours)return ahead?t('{0}일 {1}시간 후',days,hours):t('{0}일 {1}시간 전',days,hours);
 return ahead?t('{0}일 후',days):t('{0}일 전',days);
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
 if(!date)return '—';
 const kst=new Date(date.getTime()+9*3600000);
 return `${String(kst.getUTCFullYear()).padStart(4,'0')}-${pad(kst.getUTCMonth()+1)}-${pad(kst.getUTCDate())} ${pad(kst.getUTCHours())}:${pad(kst.getUTCMinutes())} KST`;
}
export const doneTime=(at,now=new Date())=>dateAt(at)?relative(at,Number(now)):'—';
export function timeTag(at,now=Date.now(),text) {
 const date=dateAt(at);
 return date?`<time datetime="${esc(date.toISOString())}" tabindex="0" data-tip="${esc(stamp(at))}">${esc(text??relative(at,now))}</time>`:'—';
}
export const resetText=(at,now=Date.now())=>dateAt(at)?Date.parse(at)<=now?t('리셋 지남'):relative(at,now):'—';
export const goalKey = g => (g.project?g.project+'/':'')+(g.goal||g.id);
export const taskKey = t => `${t.project?t.project+'/':''}${t.goal}/${t.id}`;
export function taskLabel(task, withTitle=true) {
 const number = task.seq ? `T-${task.seq}` : task.id;
 return withTitle ? `${number} | ${task.title}` : number;
}
let projectSource = () => [];
export const setProjectSource = fn => { projectSource = fn; };
export function goalLabel(goal, withTitle=false) {
 const prefix=projectSource()?.find(p=>p.id===goal.project)?.prefix||'G';
 const number = goal.seq ? `${prefix}-${goal.seq}` : goal.id;
 return withTitle ? `${number} | ${goal.title}` : number;
}
export const taskLink = (task, withTitle=true) => `<button data-user data-task="${esc(taskKey(task))}" title="${esc(taskLabel(task))}">${esc(taskLabel(task,withTitle))}</button>`;
const clipped = (text, cls='',user=true) => `<span ${user?'data-user ':''} class="clip ${cls}" title="${esc(text)}" data-tip="${esc(text)}"${cls==='full-title'?' tabindex="0"':''}>${esc(text)}</span>`;
function goalCell(t) {
 const project=t.project_name||projectSource()?.find(p=>p.id===t.project)?.name||t.project||'';
 return `<span class="goal-number"><span class="mono muted" tabindex="0" data-tip="${esc(project)}" title="${esc(project)}">${esc(goalLabel({project:t.project,seq:t.goal_seq,id:t.goal}))}</span>${clipped(t.goal_title,'full-title')}${t.closed?badge('closed'):''}</span>`;
}
function taskID(t) {
 return `<td data-col="id" class="mono muted">${esc(taskLabel(t,false))}</td>`;
}
function taskCell(t) {
 return clipped(t.title,'full-title');
}
