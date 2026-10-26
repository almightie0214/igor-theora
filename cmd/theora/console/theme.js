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
function sample() {
 return `<aside class="theme-sample"><h3>${t('샘플')}</h3><div class="row">${[['pending','대기'],['open','열림'],['running','실행 중'],['blocked','막힘'],['done','완료'],['warning','경고']].map(([status,label])=>V.badge(status,t(label))).join('')}</div>${V.tableFrame('theme-sample','',`<tr class="group"><td colspan="2"><span class="dot running"></span>${t('실행 중')}<span class="count">1</span></td></tr><tr><td data-col="task">${t('일반 행')}</td><td data-col="status">${V.badge('running')}</td></tr><tr class="theme-selected"><td data-col="task">${t('선택 행')}</td><td data-col="status">${t('선택됨')}</td></tr>`,{arrow:V.icons.down})}${['read_file','edit_file','run','submit','지적'].map(label=>`<div class="theme-sample-log">${V.eventChip({kind:'tool_call',label,tone:label==='지적'?'error':''})}<span>console.js · ${t('변경 사항 확인')}</span></div>`).join('')}<div class="row"><button type="button" class="theme-primary-button">${t('주 버튼')}</button><button type="button" class="btn-danger theme-final">${t('위험 버튼')}</button><a href="#theme-editor">${t('링크')}</a></div><label>${t('입력칸')}<input placeholder="${t('입력 예시')}"></label><p><span class="diff-add">+42</span> <span class="diff-del">−6</span></p></aside>`;
}
export function settingsTheme(current) {
 edit={base:current.base||current.id,scheme:current.scheme,vars:{...current.vars}};
 const groups=[...new Set(tokens.map(t=>t.group))],decl=declarations();
 return `<section id="theme-editor"><div class="theme-edit-heading"><label>${t('이름')}<input id="theme-name" value="${V.esc(current.base?current.name:t('나의 테마'))}"></label><button type="button" data-theme-save>${t('저장')}</button>${current.base?`<button type="button" class="btn-danger" data-theme-delete>${t('삭제')}</button>`:''}<button type="button" data-theme-copy>${t('CSS로 복사')}</button></div><label>${t('상태색·그림자 기본값')}<select id="theme-scheme"><option value="light"${edit.scheme==='light'?' selected':''}>${t('라이트')}</option><option value="dark"${edit.scheme==='dark'?' selected':''}>${t('다크')}</option></select></label><div class="theme-edit-layout"><div><div class="theme-ratios">${ratios.map(([key,description,result])=>`<label>${description}<span><input type="range" min="0" max="100" step="1" data-ratio="--mix-${key}" value="${ratioAmount(key)}"><output></output><i class="theme-swatch" data-swatch="--${result}"></i></span><small class="error-text" role="status" data-cycle></small></label>`).join('')}</div>${groups.map(group=>`<section class="theme-color-group"><h3>${group}</h3>${tokens.filter(t=>t.group===group).map(t=>row(t,decl)).join('')}</section>`).join('')}</div>${sample()}</div><div id="theme-palette" popover aria-label="${t('색 팔레트')}"><div class="theme-palette-colors"></div><div class="theme-color-area" data-area><i class="theme-color-point" data-point></i></div>${[['h','색상',360],['s','채도',100],['v','명도',100]].map(([key,name,max])=>`<label class="theme-color-row">${t(name)}<span><input type="range" min="0" max="${max}" step="1" data-hsv="${key}"><input type="number" min="0" max="${max}" step="1" data-hsv="${key}" aria-label="${V.esc(t('{0} 값',t(name)))}"></span></label>`).join('')}<label class="theme-color-row">${t('16진수')}<input id="theme-color-input" type="text" maxlength="7" autocomplete="off" spellcheck="false"></label></div></section>`;
}
export function bind(root,current,selected,notice) {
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
