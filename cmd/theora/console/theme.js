import * as V from '/static/views.js';
import {t} from '/static/lang.js';

const states=[
 {key:'pending',name:'대기',more:'일시정지·닫힘·중지 뱃지, 로그 종류 태그 기본'},
 {key:'ready',name:'읽기·시작',more:'시작 칩, 읽기 로그의 근원'},
 {key:'running',name:'실행 중',more:'명령 로그의 근원'},
 {key:'blocked',name:'막힘',more:'지적 로그의 근원, 중단 진행 바탕'},
 {key:'done',name:'완료',more:'제출 로그·메모 칩의 근원, 고른 설계 선택지'},
 {key:'warn',name:'경고',more:'수정 로그의 근원'}
].map(s=>({...s,name:t(s.name),more:t(s.more)}));
const badgeName=state=>state.key==='ready'?t('열림'):state.name;
const tokens=[
 ['bg','기본 배경','화면의 기본 바탕','바탕'],
 ['bg-sub','보조 배경','사이드바, 표 머리, 실행 머리줄','바탕'],
 ['bg-group','그룹 행 바탕','표의 상태·Goal 묶음 행','바탕'],
 ['bg-hover','hover 바탕','포인터가 닿은 자리','바탕',['text',5,'transparent']],
 ['bg-active','누름 바탕','누름, 선택된 탭, 상태 태그 배경','바탕',['text',9,'transparent']],
 ['accent-soft','선택 바탕','켜짐, 선택 행 틴트','바탕',['accent',16,'transparent']],
 ['line','구분선','구분선, 일반 테두리','선'],
 ['line-strong','입력 선','입력칸 테두리','선'],
 ['accent-ring','선택 링','포커스 외곽선, 선택 행 안쪽 테두리','선'],
 ['text','본문','제목, 본문','글자'],
 ['text-sub','보조 글자','보조 본문, 아이콘 기본, 표·요약 안 상태 라벨, 로그 종류 태그 글자','글자'],
 ['muted','메타 글자','id, 시간, 메타 정보','글자'],
 ['accent-text','강조 글자','글자 링크, 강조색 작은 글자','글자'],
 ['danger-text','위험 글자','오류 문구, 위험 메뉴·버튼 글자','글자',['blocked','status-text','text']],
 ['add-text','추가 글자','변경량 +n','글자',['done','status-text','text']],
 ['del-text','삭제 글자','변경량 −n','글자',['blocked','status-text','text']],
 ['accent-fill','주 버튼','주 동작 채움','버튼'],
 ['on-accent','채움 위 글자','주 버튼·위험 버튼 위 글자와 아이콘','버튼'],
 ['danger-fill','위험 버튼','마지막 확인 버튼 채움','버튼'],
 ['accent','강조색','켜짐 아이콘, 슬라이더 채움','점·아이콘'],
 ...states.map(s=>[s.key,s.name,t('{0}, 같은 상태의 바탕·아이콘의 근원',s.key==='ready'?t('열림 뱃지 점'):t('상태 점')),'점·아이콘']),
 ...states.map(s=>[s.key+'-icon',t('{0} 아이콘',s.name),'라벨 없이 쓰는 단독 아이콘','점·아이콘',[s.key,'status-ink','text']]),
 ...states.flatMap(s=>[
  [s.key+'-bg',t('{0} 바탕',s.name),t('{0} 뱃지 바탕, {1}',badgeName(s),s.more),'뱃지',[s.key,'status-bg','transparent']],
  [s.key+'-label',t('{0} 글자',s.name),t('{0} 뱃지 글자',badgeName(s)),'뱃지']
 ]),
 ['log-read','읽기 로그','읽기 태그 배경','로그 태그',['ready-bg',100,'transparent']],
 ['log-edit','수정 로그','수정 태그 배경','로그 태그',['warn-bg',100,'transparent']],
 ['log-cmd','명령 로그','명령 태그 배경','로그 태그',['running-bg',100,'transparent']],
 ['log-submit','제출 로그','제출 태그 배경','로그 태그',['done-bg',100,'transparent']],
 ['log-flag','지적 로그','지적 태그 배경','로그 태그',['blocked-bg',100,'transparent']]
].map(([key,name,use,group,mix])=>({key:'--'+key,name:t(name),use:t(use),group:t(group),mix:mix||null}));
const parts=[
 ['base-bg','기본 배경',{bg:'--bg'}],['body','본문',{text:'--text'}],
 ['subtext','보조 글자',{text:'--text-sub'}],['meta','메타 글자',{text:'--muted'}],
 ['divider','구분선',{line:'--line'}],['hover-row','포인터가 닿은 자리',{bg:'--bg-hover'}],
 ['focus-ring','포커스 링',{line:'--accent-ring'}],
 ['side','사이드바','bg line'],['avatar','사진 자리','bg text'],
 ['nav-on','활성 메뉴','bg text line icon'],['quota','사용량 바','bg fill text'],
 ['quota-warn','사용량 바(주의)','fill'],['quota-crit','사용량 바(위험)','fill'],
 ['quota-reset','사용량 리셋 시각','text'],['engine-on','엔진 점(실행)','icon'],['engine-restart','엔진 점(재시작)','icon'],
 ['header','머리줄','bg line'],['segment','세그먼트 바탕','bg'],['segment-on','선택된 세그먼트','bg text line'],
 ['tab-on','선택된 탭','bg text'],['tab-accent','강조 탭 글자','text'],['trigger-open','열린 메뉴 버튼','bg'],
 ['icon-on','켜진 아이콘 버튼','bg icon'],['icon-accent','강조 아이콘 버튼','icon'],
 ['table-head','표 머리','bg line'],['table-head-meta','표 머리 글자','text'],
 ['group-row','그룹 행','bg'],['running-row','실행 중 행','bg'],['selected-row','선택 행','bg line'],
 ['scope-row','실행 범위 행','bg'],['column-size','열 경계','line'],['column-size-hover','열 경계 hover','line'],
 ['priority-on','고른 작업 순서','bg text'],['badge-plain','일반 뱃지','bg'],['badge-closed-table','표의 닫힘 뱃지 점','icon'],
 ...states.map(s=>['badge-'+s.key,t('{0} 뱃지',badgeName(s)),'bg text icon']),
 ...states.map(s=>['state-icon-'+s.key,t('{0} 아이콘',badgeName(s)),'icon']),
 ...states.filter(s=>['pending','running','blocked','done'].includes(s.key)).map(s=>['dot-'+s.key,t('{0} 점',badgeName(s)),'icon']),
 ['status-tag','상태 태그','bg'],
 ['log-start','시작 로그 태그','bg text'],['log-model','모델 로그 태그','bg text'],['log-note','메모 로그 태그','bg text'],
 ['log-read','읽기 로그 태그','bg text'],['log-edit','수정 로그 태그','bg text'],['log-run','명령 로그 태그','bg text'],
 ['log-submit','제출 로그 태그','bg text'],['log-flag','지적 로그 태그','bg text'],['log-other','기타 로그 태그','bg text'],
 ['ctx','컨텍스트 게이지','bg fill'],['ctx-warn','컨텍스트 게이지(주의)','fill'],['ctx-crit','컨텍스트 게이지(위험)','fill'],
 ['effort','추론 강도 슬라이더','bg fill tick'],['range','비율 슬라이더','fill'],
 ['usage','사용량 표 막대','bg fill'],['usage-warn','사용량 표 막대(주의)','fill'],['usage-crit','사용량 표 막대(위험)','fill'],
 ['halt','정지 길게 누르기','fill text line'],['primary','주 버튼','bg text'],['danger','위험 버튼','bg text'],
 ['danger-text','위험 글자 버튼','text line'],['button','보통 버튼','bg line'],['button-hover','버튼 hover','bg text'],
 ['link','링크','text'],['until','기간 버튼 글자','text'],['until-on','켜진 기간 버튼','bg line'],
 ['check','체크박스','bg icon line'],['check-off','빈 체크박스','bg'],
 ['input','입력칸','bg line'],['input-focus','포커스된 입력칸','line'],['input-error','입력 오류 테두리','line'],
 ...['codex','claude','coral','hive','xai'].map(p=>['provider-'+p,t('{0} 제공자 아이콘',p),'icon']),
 ['diff-add','추가 변경량','text'],['diff-del','삭제 변경량','text'],['diff-line','변경량 행 바탕','bg'],
 ['popover','팝오버 메뉴','bg text line'],['menu-hover','메뉴 항목 hover','bg'],['menu-head','메뉴 묶음 머리','bg'],['menu-on','고른 메뉴 항목','text icon'],
 ['dialog','대화상자','bg text'],['backdrop','대화상자 뒤 가림','bg'],['toast','토스트','bg text'],
 ['toast-error','오류 토스트 아이콘','icon'],['toast-warn','경고 토스트 아이콘','icon'],['toast-done','완료 토스트 아이콘','icon'],['toast-info','정보 토스트 아이콘','icon'],
 ['tooltip','툴팁','bg text'],['graph-edge','그래프 연결선','line'],['graph-highlight','고른 그래프 연결선','line'],
 ['graph-goal','그래프 Goal 바탕','bg line'],['graph-node','그래프 노드','bg line text'],['graph-stamp','그래프 완료 도장','text line'],
 ['graph-selected','그래프 노드 선택','bg line'],['graph-match','그래프 검색 일치','bg'],['chat-on','대화 목록 활성 행','bg line text'],
 ['choice-done','고른 설계 선택지','bg'],['choice','설계 선택지 바탕','bg'],
 ['quota-summary','사용량 요약','bg line'],['quota-account-on','고른 사용량 계정','bg line text'],
 ['chip','종류 칩','bg'],['unread','안 읽은 수','bg text'],['card','카드 바탕','bg line'],['detail','상세 패널','bg line'],
 ['log','로그 바탕','bg'],['log-new','새 로그 안내','bg'],['log-open','펼친 로그 행','bg'],
 ['log-ok','로그 성공 결과','text'],['log-error','로그 오류 결과','text'],['run-head','실행 머리줄','bg'],
 ['fast-on','켜진 Fast 아이콘','icon'],['drag','순서 이동 중인 행','bg'],['photo','대화 사진 자리','bg'],
 ['mode-on','고른 대화 방식','bg line'],['radio','선택 라디오','fill'],['credit','크레딧 글자','text'],['judge-link','Jev 링크','text'],
 ['assistant-request','도우미 요청','bg'],['draft','설계 초안 바탕','bg'],['chat-message','대화 메시지','bg'],['attachment','첨부','bg'],
 ['model-trigger','모델 버튼','bg'],['code','코드 바탕','bg'],['danger-hover','위험 아이콘 hover','icon'],['danger-dark-hover','다크 위험 아이콘 hover','icon'],
 ['label-on','켜진 라벨 버튼','bg text'],['danger-label','위험 라벨 테두리','line'],
 ['bottom-nav','하단 탐색 바탕','bg line'],['bottom-nav-on','활성 하단 탐색 선','line'],
 ['folder-on','고른 폴더','bg line'],['source','원문 상자','bg'],['callout-error','오류 안내 아이콘','icon']
].map(([id,name,roles])=>({id,name:t(name),roles:typeof roles==='string'?Object.fromEntries(roles.split(' ').map(role=>[role,`--p-${id}-${role}`])):roles,badgeText:id.startsWith('badge-')&&typeof roles==='string'&&roles.includes('text')}));
const ratios=[
 ['hover','hover 바탕 = 글자색을 바탕에 얹는 양','bg-hover',5],
 ['active','누름 바탕 = 글자색을 바탕에 얹는 양','bg-active',9],
 ['soft','선택 바탕 = 강조색을 바탕에 얹는 양','accent-soft',16],
 ['status-bg','상태 바탕 = 상태색을 바탕에 얹는 양','ready-bg',12],
 ['status-ink','단독 아이콘 = 글자색 쪽으로 섞는 양','blocked-icon',25],
 ['status-text','위험·변경량 글자 = 글자색 쪽으로 섞는 양','add-text',30]
].map(([key,description,result,amount])=>[key,t(description),result,amount]);
const rowModes=[['auto','자동'],['mix','섞기'],['direct','직접']],labelModes=[['auto','자동'],['black','검정'],['white','흰색']];
let edit, applied=[];
export function apply(theme) {
 const root=document.documentElement;
 for(const key of applied)root.style.removeProperty(key);
 root.dataset.theme=theme.base||theme.id;root.dataset.scheme=theme.scheme;
 applied=Object.keys(theme.vars||{});
 for(const key of applied)root.style.setProperty(key,theme.vars[key]);
 document.querySelector('meta[name="theme-color"]').setAttribute('content',getComputedStyle(document.getElementById('filters')).backgroundColor);
}
export function customThemes() {
 try {const list=JSON.parse(localStorage.getItem('customThemes')||'[]');return Array.isArray(list)?list.filter(t=>t&&typeof t.id==='string'&&typeof t.name==='string'&&V.themes.some(b=>b.id===t.base)&&['light','dark'].includes(t.scheme)&&t.vars&&typeof t.vars==='object'&&!Array.isArray(t.vars)&&Object.values(t.vars).every(value=>typeof value==='string')):[];}catch{return [];}
}
function saveCustom(theme) {
 const list=customThemes(),at=list.findIndex(t=>t.id===theme.id);
 if(at<0)list.push(theme);else list[at]=theme;
 localStorage.setItem('customThemes',JSON.stringify(list));
}
function deleteCustom(id) {localStorage.setItem('customThemes',JSON.stringify(customThemes().filter(t=>t.id!==id)));}
export function themeRules() {
 const rules=[];
 for(const sheet of Array.from(document.styleSheets||[])) {
  try {
   for(const rule of Array.from(sheet.cssRules)) {
    if(!rule.selectorText||!/(?:\[data-theme|\[data-scheme|:root)/.test(rule.selectorText))continue;
    const vars={};
    for(const key of Array.from(rule.style))if(key.startsWith('--')||key==='color-scheme')vars[key]=rule.style.getPropertyValue(key).trim();
    rules.push({selector:rule.selectorText.replace(/\s/g,'').replace(/\[data-(theme|scheme)=["']([^"']+)["']\]/g,'[data-$1=$2]'),vars});
   }
  }catch{/* A foreign stylesheet cannot contribute palette values. */}
 }
 return rules;
}
function declarations(base=edit.base,scheme=edit.scheme) {
 const rules=themeRules(),vars={};
 for(const selector of [':root',':root,[data-theme]',`[data-scheme=${scheme}]`,`[data-theme=${base}]`]) {
  for(const rule of rules)if(rule.selector.split(',').includes(selector)||rule.selector===selector)Object.assign(vars,rule.vars);
 }
 return vars;
}
function baseRules() {return Object.assign({},...themeRules().filter(r=>r.selector.split(',').includes(`[data-theme=${edit.base}]`)).map(r=>r.vars));}
function cyclic(map) {
 const vars={...declarations(),...map},seen=new Set(),active=new Set();
 const visit=key=>{
  if(active.has(key))return true;
  if(seen.has(key))return false;
  active.add(key);
  for(const [,ref] of String(vars[key]||'').matchAll(/var\(\s*(--[\w-]+)/g))if(visit(ref))return true;
  active.delete(key);seen.add(key);return false;
 };
 return Object.keys(vars).some(visit);
}
const mixValue=([from,amount,to])=>`color-mix(in srgb, var(${from}) ${amount}%, ${to==='transparent'?to:`var(${to})`})`;
function ruleMix(value) {
 const alias=value?.match(/^var\((--[\w-]+)\)$/);
 if(alias) {
  const source=tokens.some(t=>t.key===alias[1])?alias[1]:declarations()[alias[1]]?.match(/^var\((--[\w-]+)\)$/)?.[1];
  return source?[source,100,'transparent']:null;
 }
 const match=value?.match(/^color-mix\(in srgb,\s*var\((--[\w-]+)\)(?:\s+(\d+)%|\s+var\((--mix-[\w-]+)\))?,\s*(transparent|var\((--[\w-]+)\))(?:\s+(\d+)%|\s+var\((--mix-[\w-]+)\))?\)$/);
 if(!match)return null;
 const amount=(number,key)=>key?ratioAmount(key.slice(6)):Number(number);
 return [match[1],match[2]||match[3]?amount(match[2],match[3]):100-amount(match[6],match[7]),match[5]||'transparent'];
}
function sourceText(key,decl) {
 const nameOf=target=>tokens.find(t=>t.key===target)?.name||target,seen=new Set([key]);
 let current=key;
 for(;;) {
  const alias=(decl[current]||'').match(/^var\((--[\w-]+)\)$/);
  if(!alias)break;
  if(tokens.some(t=>t.key===alias[1]))return nameOf(alias[1]);
  if(seen.has(alias[1]))break;
  seen.add(alias[1]);current=alias[1];
 }
 const parts=ruleMix(decl[current]);
 if(parts)return `${nameOf(parts[0])} ${parts[1]}% · ${parts[2]==='transparent'?t('투명'):nameOf(parts[2])}`;
 return t('테마 값');
}
function hsvOf(hex) {
 const [r,g,b]=[1,3,5].map(at=>Number.parseInt(hex.slice(at,at+2),16)/255),max=Math.max(r,g,b),span=max-Math.min(r,g,b);
 const h=span===0?0:max===r?60*((g-b)/span):max===g?60*((b-r)/span)+120:60*((r-g)/span)+240;
 return {h:(h+360)%360,s:max===0?0:span/max,v:max};
}
function hexOf({h,s,v}) {
 const channel=n=>{
  const k=(n+h/60)%6,amount=Math.max(0,Math.min(k,4-k,1));
  return Math.round(255*(v-v*s*amount)).toString(16).padStart(2,'0');
 };
 return '#'+channel(5)+channel(3)+channel(1);
}
function mixParts(token) {
 const parsed=ruleMix(edit.vars[token.key]||declarations()[token.key]);
 if(parsed)return parsed;
 if(!token.mix)return [token.key==='--text'?'--bg':'--text',15,'transparent'];
 const [from,ratio,to]=token.mix;
 let amount=ratio;
 if(typeof ratio==='string')amount=ratioAmount(ratio);
 if(ratio==='status-ink')amount=100-amount;
 return ['--'+from,amount,to==='transparent'?to:'--'+to];
}
function ratioAmount(key) {
 const value=Number.parseFloat(edit.vars['--mix-'+key]||declarations()['--mix-'+key]);
 if(Number.isFinite(value))return value;
 if(edit.scheme==='dark'&&key==='status-bg')return 18;
 if(edit.scheme==='dark'&&key==='status-ink')return 0;
 return ratios.find(r=>r[0]===key)[3];
}
function mode(key) {return !edit.vars[key]?'auto':edit.vars[key].startsWith('color-mix(')?'mix':'direct';}
function labelMode(key) {const value=edit.vars[key];return !value?'auto':value.toLowerCase()==='#000000'?'black':'white';}
function rowMode(key) {return key.endsWith('-label')?labelMode(key):mode(key);}
function options(value,transparent=false) {
 return (transparent?['transparent',...tokens.map(t=>t.key)]:tokens.map(t=>t.key)).map(key=>`<option value="${key}"${key===value?' selected':''}>${key==='transparent'?t('투명(바탕에 얹기)'):V.esc(tokens.find(t=>t.key===key).name)}</option>`).join('');
}
function controls(token) {
 if(token.key.endsWith('-label'))return '';
 const value=edit.vars[token.key]||'',kind=mode(token.key);
 if(kind==='auto')return '';
 if(kind==='direct')return `<button type="button" data-palette="${token.key}">${t('색 고르기')}</button><code>${V.esc(value)}</code>`;
 const [from,amount,to]=mixParts(token);
 return `<label>${t('근원')}<select data-part="from">${options(from)}</select></label><label>${t('비율')}<input data-part="amount" type="number" min="0" max="100" step="1" value="${amount}"></label><label>${t('방향')}<select data-part="to">${options(to,true)}</select></label>`;
}
function row(token,decl) {
 const isLabel=token.key.endsWith('-label'),chosen=rowMode(token.key),swatch=`<i class="theme-swatch" data-swatch="${token.key}"></i>`,name=`<span>${V.esc(token.name)}<small>${V.esc(token.use)}</small></span>`;
 return `<div class="theme-color" data-token="${token.key}"><div class="theme-color-head">${isLabel?`<div class="theme-color-name">${swatch}${name}</div>`:`<button type="button" class="theme-color-name" data-palette="${token.key}">${swatch}${name}</button>`}<small class="theme-source" data-origin>${chosen==='auto'?V.esc(sourceText(token.key,decl)):''}</small><button type="button" class="small-label" data-locate aria-pressed="false">${t('쓰인 곳')}</button><nav class="segments" aria-label="${V.esc(t('{0} 모드',token.name))}">${(isLabel?labelModes:rowModes).map(([key,title])=>`<button type="button" data-mode="${key}" aria-pressed="${chosen===key}">${t(title)}</button>`).join('')}</nav></div><div class="theme-color-controls">${controls(token)}</div><small class="error-text" role="status" data-cycle></small></div>`;
}
function samplePart(id,markup) {
 const part=parts.find(part=>part.id===id);
 return markup.replace(/^<[^>]+>/,tag=>tag.replace(/\s(?:aria-label|tabindex)="[^"]*"/g,'').replace(/^(<[^ >]+)/,`$1 data-part="${id}" tabindex="0" aria-label="${V.esc(part.name)}"`));
}
function sampleItem(id,classes='',tag='span',content) {
 return samplePart(id,`<${tag} class="${classes}">${content??V.esc(parts.find(part=>part.id===id).name)}</${tag}>`);
}
function sampleTable() {
 const rows=samplePart('group-row',`<tr class="group"><td colspan="2">${sampleItem('dot-running','dot running','i','')}${t('실행 중')}<span class="count">4</span></td></tr>`)
  +samplePart('running-row',`<tr data-task="theme-running" data-status="running"><td data-col="task">${t('실행 중 행')}</td><td data-col="status">${V.badge('running')}</td></tr>`)
  +samplePart('hover-row',`<tr class="theme-row-hover"><td data-col="task">${t('hover 행')}</td><td data-col="status">—</td></tr>`)
  +samplePart('selected-row',`<tr class="selected theme-selected"><td data-col="task">${t('선택 행')}</td><td data-col="status">${t('선택됨')}</td></tr>`)
  +`<tr><td data-col="task">${t('일반 행')}</td><td data-col="status">${samplePart('badge-closed-table',V.badge('closed'))}</td></tr>`;
 return V.tableFrame('theme-sample','',rows,{arrow:V.icons.down}).replace('<thead>',samplePart('table-head','<thead>')).replace('<th ', '<th data-part="table-head-meta" tabindex="0" aria-label="'+V.esc(parts.find(p=>p.id==='table-head-meta').name)+'" ');
}
function sampleGauges() {
 const quota=['quota','quota-warn','quota-crit'].map((id,index)=>samplePart(id,`<div class="quota-bar ${['','warning','critical'][index]}" data-used="${[35,80,95][index]}"><span class="quota-label">${V.esc(parts.find(p=>p.id===id).name)}</span>${index===0?sampleItem('quota-reset','quota-reset','span','12:00'):''}<span class="quota-percent">${[35,80,95][index]}%</span></div>`)).join('');
 const context=['ctx','ctx-warn','ctx-crit'].map((id,index)=>samplePart(id,`<div class="context-meter ${['','warning','critical'][index]}" data-used="${[35,80,95][index]}"><div class="context-line"><span class="context-label">${V.esc(parts.find(p=>p.id===id).name)}</span><span class="context-value">${[35,80,95][index]} / 100</span>${index===0?sampleItem('subtext','context-percent','span','35%'):`<span class="context-percent">${[35,80,95][index]}%</span>`}</div><div class="context-track"><i class="context-fill"></i></div></div>`)).join('');
 const usage=['usage','usage-warn','usage-crit'].map((id,index)=>`<label class="${['','warning','critical'][index]}">${V.esc(parts.find(p=>p.id===id).name)}${samplePart(id,`<progress max="100" value="${[35,80,95][index]}"></progress>`)}</label>`).join('');
 return {quota,body:`<div class="row">${context}</div><div class="row">${samplePart('effort',`<label class="effort-control"><input type="range" min="0" max="3" value="2" step="1" aria-label="${t('추론 강도 슬라이더')}"><output>high</output></label>`)}${samplePart('range',`<input type="range" min="0" max="100" value="40" aria-label="${t('비율')}">`)}</div><div class="theme-sample-meters">${usage}</div>`};
}
function sampleSurfaces() {
 const menu=samplePart('popover',`<div class="theme-sample-popover">${sampleItem('menu-head','menu-head','div')}${sampleItem('menu-hover','menu-item theme-menu-hover','button')}${samplePart('menu-on',`<button class="menu-item" aria-selected="true"><span class="menu-check">${V.icons.check}</span><span class="menu-label">${t('선택됨')}</span></button>`)}</div>`);
 const dialog=samplePart('backdrop',`<div class="theme-sample-backdrop">${samplePart('dialog',`<div class="theme-sample-dialog"><h2>${t('대화상자')}</h2><p class="dialog-note">${t('변경 사항 확인')}</p><div class="dialog-actions"><button type="button">${t('닫기')}</button></div></div>`)}</div>`);
 const toasts=['error','warn','done','info'].map(kind=>`<div class="toast toast-${kind}">${samplePart('toast-'+kind,`<span class="toast-icon">${V.icons[kind==='done'?'check':kind==='error'?'x':'alert']}</span>`)}<span class="toast-copy"><strong class="toast-title">${V.esc(parts.find(p=>p.id==='toast-'+kind).name)}</strong></span><button type="button" class="icon-btn toast-close" aria-label="${t('닫기')}">${V.icons.x}</button></div>`).join('');
 return `<div class="theme-sample-surfaces">${menu}${dialog}${samplePart('toast',`<div class="theme-sample-toasts">${toasts}</div>`)}${sampleItem('tooltip','theme-sample-tooltip')}</div>`;
}
function sampleExtras() {
 return `<div class="theme-sample-extras">
 <div class="row">${sampleItem('quota-summary','theme-quota-summary','div')}${sampleItem('quota-account-on','theme-quota-account','button')}${sampleItem('chip','chip')}${sampleItem('unread','unread-count','span','3')}</div>
 ${sampleItem('scope-row','theme-scope-row','div')}
 <div class="row">${sampleItem('column-size','theme-column-line')}${sampleItem('column-size-hover','theme-column-hover')}${sampleItem('priority-on','theme-priority','button')}${sampleItem('badge-plain','badge')}${sampleItem('fast-on','fast-toggle','button',V.icons.zap).replace('class="fast-toggle"','class="fast-toggle" aria-pressed="true"')}${sampleItem('drag','drag-ghost','div')}</div>
 ${samplePart('card',`<div class="card">${samplePart('detail',`<div class="theme-detail">${sampleItem('run-head','run-heading','div')}${samplePart('log',`<div class="theme-log">${sampleItem('log-open','theme-log-open','div')}${sampleItem('log-new','theme-log-new','button')}${sampleItem('log-ok','event-result','span','+42').replace('class="event-result"','class="event-result" data-tone="ok"')}${sampleItem('log-error','event-result','span',t('지적')).replace('class="event-result"','class="event-result" data-tone="error"')}</div>`)}</div>`)}</div>`)}
 <div class="row">${sampleItem('photo','assistant-photo','span',V.icons.users)}<div class="assistant-modes">${samplePart('mode-on',`<label><input type="radio" checked aria-label="${t('선택됨')}">${t('선택됨')}</label>`)}</div>${samplePart('radio',`<div class="design-choice"><input type="radio" checked aria-label="${t('선택됨')}"></div>`)}${sampleItem('credit','chip quota-credit')}${sampleItem('judge-link','theme-judge-link','a','Jev')}</div>
 ${sampleItem('assistant-request','assistant-ask','div')}${sampleItem('draft','design-draft','div')}${sampleItem('chat-message','design-message','p')}${sampleItem('choice','design-choice','div')}${sampleItem('attachment','design-file')}
 <div class="row">${sampleItem('model-trigger','theme-model-trigger','button')}<div class="markdown">${sampleItem('code','','code','console.js')}</div>${sampleItem('danger-hover','icon-btn theme-danger-hover','button',V.icons.trash)}${sampleItem('danger-dark-hover','icon-btn theme-danger-dark-hover','button',V.icons.trash)}${sampleItem('label-on','small-label','button').replace('class="small-label"','class="small-label" aria-pressed="true"')}${sampleItem('danger-label','small-label btn-danger','button')}</div>
 ${samplePart('bottom-nav',`<nav class="theme-bottom-nav">${sampleItem('bottom-nav-on','theme-bottom-on','a',t('활성 메뉴'))}</nav>`)}${sampleItem('folder-on','folder-row','button').replace('class="folder-row"','class="folder-row" aria-selected="true"')}${sampleItem('source','source-box','pre','console.js')}${samplePart('callout-error',`<p class="callout error-text">${V.icons.triangle}${t('지적')}</p>`)}
 </div>`;
}
function sample() {
 const gauges=sampleGauges();
 const badges=states.filter(s=>s.key!=='blocked').map(s=>samplePart('badge-'+s.key,V.badge(s.key==='ready'?'open':s.key==='warn'?'warning':s.key,badgeName(s)))).join('');
 const icons=states.map(s=>sampleItem('state-icon-'+s.key,'theme-state-icon theme-state-'+s.key,'span',V.icons[s.key==='running'?'spinner':s.key==='blocked'||s.key==='warn'?'triangle':s.key==='done'?'check':s.key==='ready'?'play':'pause'])).join('');
 const dots=['pending','blocked','done'].map(s=>samplePart('dot-'+s,`<span class="graph-node-status"><i class="dot ${s}"></i>${V.esc(parts.find(p=>p.id==='dot-'+s).name)}</span>`)).join('');
 const logKinds=[['start','stage_start','implement'],['model','model_request','모델'],['note','note','note'],['read','tool_call','read_file'],['edit','tool_call','edit_file'],['run','tool_call','run'],['submit','tool_call','submit'],['flag','tool_call','지적'],['other','operator_action','operator_action']];
 const logs=logKinds.map(([id,kind,label])=>`<div class="theme-sample-log">${samplePart('log-'+id,V.eventChip({kind,label,tone:id==='flag'?'error':''}))}<span>console.js · ${t('변경 사항 확인')}</span></div>`).join('');
 const controls=`<div class="row">${sampleItem('primary','btn-accent','button')}${samplePart('danger',`<span class="dialog-actions"><button class="btn-danger" type="button">${t('위험 버튼')}</button></span>`)}${sampleItem('danger-text','btn-danger','button')}${sampleItem('button','','button')}${sampleItem('button-hover','theme-button-hover','button')}${sampleItem('halt','halt theme-halt','button')}${sampleItem('link','theme-link','a').replace('<a ','<a href="#theme-editor" ')}${sampleItem('until','until','button')}${sampleItem('until-on','until','button').replace('class="until"','class="until" aria-pressed="true"')}</div>
 <div class="row">${samplePart('check',`<label class="model-check"><input type="checkbox" checked aria-label="${t('체크박스')}"><span class="menu-check"></span></label>`)}${samplePart('check-off',`<label class="model-check"><input type="checkbox" aria-label="${t('빈 체크박스')}"><span class="menu-check"></span></label>`)}${['codex','claude','coral','hive','xai'].map(p=>samplePart('provider-'+p,`<span class="theme-dot-label"><i class="dot provider-${p}"></i>${p}</span>`)).join('')}</div>
 <div class="row">${samplePart('input',`<input readonly placeholder="${t('입력 예시')}">`)}${samplePart('input-focus',`<input readonly class="theme-input-focus" placeholder="${t('포커스된 입력칸')}">`)}${samplePart('input-error',`<input readonly class="theme-input-error" placeholder="${t('입력 오류 테두리')}">`)}</div>
 <p>${sampleItem('diff-add','diff-add','span','+42')} ${sampleItem('diff-del','diff-del','span','−6')}</p>${sampleItem('diff-line','diff-add-line','code','+ console.js')}${sampleItem('choice-done','design-choice design-choice-done','div')}`;
 const graph=samplePart('graph-goal',`<div class="graph-goal"><div class="row">${samplePart('graph-node',`<div class="graph-node">Task 1${sampleItem('graph-stamp','graph-stamp','span','DONE')}</div>`)}<svg width="80" height="64" viewBox="0 0 80 64">${samplePart('graph-edge','<path class="graph-edge" d="M 4 16 H 76"/>')}${samplePart('graph-highlight','<path class="graph-highlight" d="M 4 48 H 76"/>')}</svg>${sampleItem('graph-selected','graph-node selected','div','Task 2')}${sampleItem('graph-match','graph-node match','div','Task 3')}</div></div>`);
 return `<aside class="theme-sample-wrap"><h3>${t('샘플')}</h3><span class="theme-part-name" data-part-name popover="manual" hidden></span><div class="theme-sample-scroll">${samplePart('base-bg',`<div class="theme-sample"><aside class="theme-sample-side" data-part="side" tabindex="0" aria-label="${t('사이드바')}"><div class="brand">${sampleItem('avatar','avatar','span','A')}</div><nav class="settings-nav">${sampleItem('nav-on','active theme-nav-on','a',`<i class="icon">${V.icons.board}</i>${t('활성 메뉴')}`)}<a>${t('일반 행')}</a></nav>${gauges.quota}<div class="row">${sampleItem('engine-on','eng-dot running','span','')}${sampleItem('engine-restart','eng-dot restarting','span','')}</div></aside><div class="theme-sample-main">${samplePart('header',`<header>${samplePart('segment',`<nav class="segments">${sampleItem('segment-on','active','button',t('선택됨'))}</nav>`)}<nav class="panel-tabs">${sampleItem('tab-on','active','button',t('선택된 탭'))}</nav><nav class="tabs">${sampleItem('tab-accent','active','button',t('강조 탭 글자'))}</nav>${sampleItem('trigger-open','theme-trigger-open','button',V.icons.down)}${sampleItem('icon-on','icon-btn','button',V.icons.check).replace('class="icon-btn"','class="icon-btn" aria-pressed="true"')}<div class="settings-section">${sampleItem('icon-accent','icon-btn','button',V.icons.zap).replace('class="icon-btn"','class="icon-btn" aria-pressed="true"')}</div>${sampleItem('meta','muted','small','12:00')}</header>`)}<div class="theme-sample-body">${sampleItem('body','row','div',`${t('본문')}${samplePart('badge-blocked',V.badge('blocked',t('막힘')))}`)}${sampleItem('divider','menu-sep','div','')}<div class="row">${badges}${sampleItem('status-tag','status-tag running')}</div><div class="row">${icons}${dots}</div>${sampleTable()}${logs}${gauges.body}${controls}${graph}${sampleItem('chat-on','design-chat-row active','div',`<span class="design-chat active">${t('대화 목록 활성 행')}</span>`)}${sampleItem('focus-ring','theme-focus-ring','button')}${sampleSurfaces()}${sampleExtras()}</div></div></div>`)}</div></aside>`;
}
export function settingsTheme(current) {
 edit={base:current.base||current.id,scheme:current.scheme,vars:{...current.vars}};
 const groups=[...new Set(tokens.map(t=>t.group))],decl=declarations();
 return `<section id="theme-editor"><div class="theme-edit-heading"><label>${t('이름')}<input id="theme-name" value="${V.esc(current.base?current.name:t('나의 테마'))}"></label><button type="button" data-theme-save>${t('저장')}</button>${current.base?`<button type="button" class="btn-danger" data-theme-delete>${t('삭제')}</button>`:''}<button type="button" data-theme-copy>${t('CSS로 복사')}</button></div><label>${t('상태색·그림자 기본값')}<select id="theme-scheme"><option value="light"${edit.scheme==='light'?' selected':''}>${t('라이트')}</option><option value="dark"${edit.scheme==='dark'?' selected':''}>${t('다크')}</option></select></label><div class="theme-edit-layout"><div><div class="theme-ratios">${ratios.map(([key,description,result])=>`<label>${description}<span><input type="range" min="0" max="100" step="1" data-ratio="--mix-${key}" value="${ratioAmount(key)}"><output></output><i class="theme-swatch" data-swatch="--${result}"></i></span><small class="error-text" role="status" data-cycle></small></label>`).join('')}</div>${groups.map(group=>`<section class="theme-color-group"><h3>${group}</h3>${tokens.filter(t=>t.group===group).map(t=>row(t,decl)).join('')}</section>`).join('')}</div>${sample()}</div><div id="theme-palette" popover aria-label="${t('색 팔레트')}"><div class="theme-palette-colors"></div><div class="theme-color-area" data-area><i class="theme-color-point" data-point></i></div>${[['h','색상',360],['s','채도',100],['v','명도',100]].map(([key,name,max])=>`<label class="theme-color-row">${t(name)}<span><input type="range" min="0" max="${max}" step="1" data-hsv="${key}"><input type="number" min="0" max="${max}" step="1" data-hsv="${key}" aria-label="${V.esc(t('{0} 값',t(name)))}"></span></label>`).join('')}<label class="theme-color-row">${t('16진수')}<input id="theme-color-input" type="text" maxlength="7" autocomplete="off" spellcheck="false"></label></div></section>`;
}
function bindSample(root) {
 const sample=root.querySelector('.theme-sample'),name=root.querySelector('[data-part-name]');
 sample.querySelector('.brand').prepend(document.querySelector('#sidebar .brand .lockup').cloneNode(true));
 V.quotaFill(sample);V.effortTrack(sample.querySelector('.effort-control input'));
 let marked=null;
 const clear=()=>{marked?.classList.remove('theme-part-hover');marked=null;name.hidePopover();name.textContent='';name.hidden=true;};
 const show=event=>{
  clear();
  if(event.pointerType==='touch')return;
  const target=event.target.closest('[data-part]');
  if(!target||!sample.contains(target))return;
  marked=target;marked.classList.add('theme-part-hover');
  name.textContent=parts.find(part=>part.id===target.dataset.part).name;name.hidden=false;
  name.showPopover();V.placeSurface(name,target);
 };
 for(const type of ['pointerover','focusin'])sample.addEventListener(type,show);
 for(const type of ['pointerout','pointerleave','focusout'])sample.addEventListener(type,clear);
 // Sample controls illustrate colors; they do not navigate or change their own values.
 for(const type of ['click','pointerdown','input','change'])sample.addEventListener(type,event=>{event.preventDefault();event.stopPropagation();});
 sample.addEventListener('keydown',event=>{if(event.key!=='Tab'){event.preventDefault();event.stopPropagation();}});
}
export function bind(root,current,selected,notice) {
 bindSample(root);
 let paletteKey='',lit='',confirmDelete=false,hsv={h:0,s:0,v:0};
 const palette=root.querySelector('#theme-palette'),area=palette.querySelector('[data-area]'),point=palette.querySelector('[data-point]');
 const paint=()=>apply({...edit,vars:lit?{...edit.vars,[lit]:'#ff00ff'}:edit.vars});
 paint();
 const update=(key,value,row)=>{
  const next={...edit.vars};if(value)next[key]=value;else delete next[key];
  if(cyclic(next)) {
   const warning=row.querySelector('[data-cycle]');warning.textContent=t('순환');
   setTimeout(()=>warning.textContent='',1600);return false;
  }
  edit.vars=next;paint();paintSources();return true;
 };
 const paintSources=()=>{
  const decl=declarations();
  for(const node of root.querySelectorAll('[data-token]')) {
   const slot=node.querySelector('[data-origin]'),key=node.dataset.token;
   if(slot)slot.textContent=rowMode(key)==='auto'?sourceText(key,decl):'';
  }
 };
 for(const swatch of root.querySelectorAll('[data-swatch]'))swatch.style.setProperty('background',`var(${swatch.dataset.swatch})`);
 for(const input of root.querySelectorAll('[data-ratio]'))input.parentElement.querySelector('output').textContent=input.value+'%';
 const showHsv=()=>{
  const shown={h:Math.round(hsv.h),s:Math.round(hsv.s*100),v:Math.round(hsv.v*100)};
  area.style.setProperty('--theme-hue',String(shown.h));
  point.style.setProperty('left',hsv.s*100+'%');
  point.style.setProperty('top',(1-hsv.v)*100+'%');
  for(const input of palette.querySelectorAll('[data-hsv]'))input.value=String(shown[input.dataset.hsv]);
  palette.querySelector('#theme-color-input').value=hexOf(hsv);
 };
 const pickHsv=()=>{
  const before={...hsv};
  if(chooseColor(hexOf(hsv)))showHsv();
  else{hsv=before;showHsv();}
 };
 const pickAt=event=>{
  const box=area.getBoundingClientRect(),clamp=value=>Math.max(0,Math.min(1,value));
  hsv.s=clamp((event.clientX-box.left)/box.width);
  hsv.v=1-clamp((event.clientY-box.top)/box.height);
  pickHsv();
 };
 let holding=false;
 area.addEventListener('pointerdown',event=>{
  if(event.button!==0)return;
  event.preventDefault();holding=true;
  area.setPointerCapture(event.pointerId);
  pickAt(event);
 });
 area.addEventListener('pointermove',event=>{if(holding)pickAt(event);});
 for(const type of ['pointerup','pointercancel','lostpointercapture'])area.addEventListener(type,()=>{holding=false;});
 root.addEventListener('click',async event=>{
  try {
   const target=event.target,tokenRow=target.closest('[data-token]'),token=tokens.find(t=>t.key===tokenRow?.dataset.token);
   if(target.closest('.theme-sample a'))event.preventDefault();
   if(target.closest('[data-locate]')) {
    lit=lit===token.key?'':token.key;
    for(const button of root.querySelectorAll('[data-locate]'))button.setAttribute('aria-pressed',String(button.closest('[data-token]').dataset.token===lit));
    paint();
   }
   const button=target.closest('[data-mode]');
   if(button) {
    const pick=button.dataset.mode,value=pick==='auto'?'':token.key.endsWith('-label')?pick==='black'?'#000000':'#ffffff':pick==='mix'?mixValue(mixParts(token)):edit.vars[token.key]?.match(/^#[\da-f]{6}$/i)?.[0]||'#000000';
    if(update(token.key,value,tokenRow)){tokenRow.querySelector('.theme-color-controls').innerHTML=controls(token);for(const b of tokenRow.querySelectorAll('[data-mode]'))b.setAttribute('aria-pressed',String(b===button));}
   }
   const opener=target.closest('[data-palette]');
   if(opener)openPalette(opener);
   const choice=target.closest('[data-color]');
   if(choice) {
    const parts=ruleMix(choice.dataset.color),value=parts?mixValue(parts):choice.dataset.color;
    if(chooseColor(value)&&/^#[\da-f]{6}$/i.test(value)){hsv=hsvOf(value);showHsv();}
   }
   if(target.closest('[data-theme-save]')) {
    const theme={id:current.base?current.id:'custom-'+Date.now().toString(36),name:root.querySelector('#theme-name').value.trim()||t('나의 테마'),...edit,vars:{...edit.vars}};
    saveCustom(theme);selected(theme.id);
   }
   if(target.closest('[data-theme-delete]')) {
    const button=target.closest('[data-theme-delete]');
    if(!confirmDelete){confirmDelete=true;button.textContent=t('정말 삭제');button.classList.add('theme-final');return;}
    deleteCustom(current.id);selected(current.base);
   }
   if(target.closest('[data-theme-copy]')) {
    let slug=root.querySelector('#theme-name').value.trim().toLowerCase().replace(/[^a-z0-9가-힣_-]+/g,'-')||'theme';
    if(!/^[a-z_가-힣]/.test(slug))slug='theme-'+slug;
    const vars={...baseRules(),...edit.vars,'color-scheme':edit.scheme};
    await navigator.clipboard.writeText(`[data-theme=${slug}]{${Object.entries(vars).map(([k,v])=>`${k}:${v};`).join('')}}`);notice(t('복사됨'));
   }
  }catch(error){notice(error.message,'error');}
 });
 function openPalette(opener) {
  paletteKey=opener.dataset.palette;
  const values=[...new Set(themeRules().map(r=>r.vars[paletteKey]).filter(Boolean))];
  palette.querySelector('.theme-palette-colors').innerHTML=values.map((value,i)=>`<button type="button" data-color="${V.esc(value)}" title="${V.esc(value)}" aria-label="${t('색 {0}',i+1)}"></button>`).join('');
  for(const button of palette.querySelectorAll('[data-color]'))button.style.setProperty('background',button.dataset.color);
  hsv=hsvOf(edit.vars[paletteKey]?.match(/^#[\da-f]{6}$/i)?.[0]||'#000000');showHsv();
  palette.showPopover();V.placeSurface(palette,opener);
  root.querySelector('#theme-color-input').focus();
  const row=opener.closest('[data-token]');
  palette.paletteOpener=()=>opener.isConnected?opener:row.querySelector('.theme-color-controls [data-palette]')||row.querySelector('[data-palette]');
  palette.onclose=()=>{const target=palette.paletteOpener();if(target?.checkVisibility())target.focus({preventScroll:true});};
 }
 function chooseColor(value) {
  const row=root.querySelector(`[data-token="${paletteKey}"]`);
  if(!update(paletteKey,value,row))return false;
  row.querySelector('.theme-color-controls').innerHTML=controls(tokens.find(t=>t.key===paletteKey));
  for(const button of row.querySelectorAll('[data-mode]'))button.setAttribute('aria-pressed',String(button.dataset.mode===rowMode(paletteKey)));
  if(palette.matches(':popover-open'))V.placeSurface(palette,palette.paletteOpener());
  return true;
 }
 palette.addEventListener('keydown',event=>{if(event.key==='Escape'&&!event.defaultPrevented&&palette.matches(':popover-open')){event.preventDefault();event.stopPropagation();palette.hidePopover();}});
 palette.addEventListener('toggle',event=>{if(event.newState==='closed')palette.onclose?.();});
 root.addEventListener('input',event=>{
  const input=event.target;
  if(input.dataset.ratio){const before=ratioAmount(input.dataset.ratio.slice(6));if(!update(input.dataset.ratio,input.value+'%',input.closest('label')))input.value=before;input.parentElement.querySelector('output').textContent=input.value+'%';}
  if(input.dataset.hsv) {
   if(input.value.trim()==='')return;
   const key=input.dataset.hsv,value=Number(input.value);
   if(!Number.isFinite(value))return;
   hsv[key]=key==='h'?Math.max(0,Math.min(360,value)):Math.max(0,Math.min(100,value))/100;
   pickHsv();
  }
  if(input.id==='theme-color-input'&&/^#[\da-f]{6}$/i.test(input.value)){hsv=hsvOf(input.value);pickHsv();}
 });
 root.addEventListener('change',event=>{
  const input=event.target,row=input.closest('[data-token]');
  if(input.id==='theme-scheme') {
   const before=edit.scheme;edit.scheme=input.value;
   if(cyclic(edit.vars)){edit.scheme=before;input.value=before;notice(t('순환'),'error');return;}
   paint();for(const slider of root.querySelectorAll('[data-ratio]')){slider.value=ratioAmount(slider.dataset.ratio.slice(6));slider.parentElement.querySelector('output').textContent=slider.value+'%';}paintSources();
  }
  if(!input.dataset.part||!row)return;
  const token=tokens.find(t=>t.key===row.dataset.token),parts=mixParts(token),at={from:0,amount:1,to:2}[input.dataset.part],old=parts[at];
  if(at===1&&(!/^\d+$/.test(input.value)||Number(input.value)>100)){input.value=old;return;}
  parts[at]=at===1?Number(input.value):input.value;
  if(!update(token.key,mixValue(parts),row))input.value=old;
 });
 return paint;
}
