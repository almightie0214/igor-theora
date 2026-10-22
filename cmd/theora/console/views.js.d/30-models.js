export function roleEntryBadge(accounts,provider,now=Date.now()) {
 const rows=accounts.filter(a=>a.provider===provider && a.connected);
 if(!rows.length)return '';
 if(rows.every(a=>a.state==='rejected'))return '<span class="badge warning">거부됨</span>';
 if(rows.every(a=>a.state==='exhausted' && Date.parse(a.until)>now)) {
  const until=rows.reduce((first,a)=>Date.parse(a.until)<Date.parse(first)?a.until:first,rows[0].until);
  return `<span class="badge warning">한도 소진 · ${timeTag(until,now)}까지</span>`;
 }
 return '';
}
// Optional roles: an empty list turns them off (DESIGN 17.35-4).
export const offRoles=['curator','retro'];
export function configuredModels(roles) {
 return new Set(Object.values(roles).flat().map(r=>r.provider+':'+r.model));
}
export function modelMenu(name,value,models,shown=[],configured=new Set(),index=0,count=1) {
 // Every option keeps the 16 check cell at the front so labels start in one column (UI 표준 §5.10).
 const option=(key,label)=>`<button type="button" role="option" class="menu-item" data-pick="${esc(key)}" aria-selected="${value===key}" title="${label}"><span class="menu-check" aria-hidden="true">${value===key?icons.check:''}</span><span class="menu-label">${label}</span></button>`;
 const groups=providerIDs().map(provider=>{
  const items=new Map((models[provider]||[]).map(m=>[m.id,m]));
  for(const key of [...configured,value])if(key.startsWith(provider+':') && !items.has(key.slice(provider.length+1)))items.set(key.slice(provider.length+1),{id:key.slice(provider.length+1),listed:false,context_tokens:0});
  const list=[...items.values()].sort((a,b)=>a.id.localeCompare(b.id)).filter(m=>!shown.length || shown.includes(provider+':'+m.id) || configured.has(provider+':'+m.id) || value===provider+':'+m.id);
  return list.length?`<div role="group" aria-label="${providerName(provider)}"><div class="menu-head">${providerName(provider)}</div>${list.map(m=>option(provider+':'+m.id,esc(m.id)+(m.listed?'':' (목록에 없음)'))).join('')}</div>`:'';
 }).join('');
 const move=(label,step,off)=>`<button type="button" role="option" class="menu-item" data-move="${step}" ${off?'disabled':''}>${label}</button>`;
 return (offRoles.includes(name)?option('','끄기'):'')+groups+`<div class="menu-actions" role="group" aria-label="순서">${move('위로','up',index===0)}${move('아래로','down',index===count-1)}${count>1?'<button type="button" role="option" class="menu-item menu-danger" data-move="delete">삭제</button>':''}</div>`;
}
// The roles whose saved array names this model, in role order: the row's `쓰는 역할` cell, and the
// reason a picked model cannot be unpicked (§18.9).
const roleOrder=['implementer','reviewer','maestro','briefer','curator','retro'];
export function modelUsers(roles,key) {
 return roleOrder.map(name=>[name,(roles[name]||[]).filter(r=>r.provider && r.provider+':'+r.model===key).length]).filter(([,count])=>count).map(([name,count])=>roleName(name)+' '+count).join(' · ');
}
// A model's abilities come from this lookup first, then a typed value, then the saved one (§18.9).
// given says whether this lookup answered, so a failed or window-less provider leaves the parts to a person.
function modelAbilities(provider,m,status,saved,windowEdits,effortEdits) {
 const key=provider+':'+m.id, stored=(saved[provider]||[]).find(s=>s.id===m.id)||{};
 const given=!m.capability_lookup_failed && status?.ok!==false;
 const providerWindow=given?Number(m.provider_tokens||0):0;
 const providerEfforts=given && Array.isArray(m.reasoning_efforts)?m.reasoning_efforts:null;
 const typed=windowEdits[key], typedEfforts=effortEdits[key];
 const window=providerWindow>0?providerWindow:typed!==undefined?typed:Number(stored.context_tokens||0);
 const efforts=providerEfforts??typedEfforts??(Array.isArray(stored.reasoning_efforts)?stored.reasoning_efforts:null);
 return {key,stored,given,providerWindow,providerEfforts,window,efforts,tier:given?m.service_tiers:(stored.service_tiers??m.service_tiers)};
}
const thousands=value=>Number(value).toLocaleString();
// A part this lookup did not give becomes a button inside its own cell that opens the model's edit panel (§18.9).
const editable=(cell,key,part,text,note)=>`<td ${cell}>${text}${note}<button type="button" class="cell-edit" data-model-edit="${esc(key)}" data-edit-part="${part}" aria-haspopup="dialog" aria-label="${part==='window'?'창 지정':'지원 강도 지정'}">${icons.pencil}</button></td>`;
function modelWindowCell(a,canEdit) {
 const text=a.window>0?thousands(a.window):'—', note=a.providerWindow>0||a.window<=0?'':'<small>설정값</small>';
 const cell=`data-col="window" data-sort-value="${a.window>0?String(a.window):''}"`;
 return canEdit?editable(cell,a.key,'window',text,note):`<td ${cell}>${text}${note}</td>`;
}
function modelEffortsCell(a,canEdit) {
 const list=a.efforts, text=!Array.isArray(list)?'미확인':!list.length?'미지원':list.join(' · ');
 const note=a.providerEfforts || !Array.isArray(list)?'':'<small>설정값</small>';
 const cell=`data-col="efforts" data-sort-value="${esc(text)}"`;
 return canEdit?editable(cell,a.key,'efforts',text,note):`<td ${cell}>${text}${note}</td>`;
}
function modelRow(a,m,state) {
 const users=modelUsers(state.roles,a.key), fast=fastTier({service_tiers:a.tier});
 return `<tr data-model="${esc(m.id)}" data-key="${esc(a.key)}" data-used="${state.checked}"><td data-col="shown"><label class="model-check" title="${state.used?'역할에 설정됨':''}"><input type="checkbox" data-shown="${esc(a.key)}" ${state.checked?'checked':''} ${state.used?'disabled':''}><span class="menu-check" aria-hidden="true"></span></label></td><td data-col="model"><strong title="${esc(m.id)}">${esc(m.id)}</strong>${state.isNew?'<span class="badge">새 모델</span>':''}${state.used?'<small>사용 중</small>':''}</td>${modelWindowCell(a,state.checked&&a.providerWindow===0)}${modelEffortsCell(a,state.checked&&!a.providerEfforts)}<td data-col="fast">${fast?icons.zap:''}</td><td data-col="roles" data-sort-value="${esc(users)}">${esc(users)||'—'}</td></tr>`;
}
// 사용 모델 표: provider마다 tbody 하나와 그 첫 행의 그룹 머리, 모델마다 한 행 (§18.9).
// A group head carries the provider name, the pick count and the list note left of it.
export function shownModelsCard(models,shown,roles,windowEdits={},effortEdits={},saved={},newModels=new Set(),busy=false,view={}) {
 const usedOnly=view.usedOnly!==false, filtered=String(view.search||'');
 const groups=providerIDs().map(provider=>{
  const items=models[provider]||[], status=models.status?.[provider];
  const note=!status?'목록 받는 중…':!status.ok?'목록을 받지 못함 · 설정값만':!items.length?'이 provider의 모델 없음':'';
  let picked=0;
  const rows=items.map(m=>{
   const ability=modelAbilities(provider,m,status,saved,windowEdits,effortEdits);
   const used=!!modelUsers(roles,ability.key), checked=shown.includes(ability.key)||used;
   if(checked)picked++;
   return modelRow(ability,m,{roles,used,checked,isNew:newModels.has(ability.key)});
  }).join('');
  return `<tbody data-provider="${provider}"><tr class="provider-group group"><td colspan="6"><div class="group-head"><i class="dot provider-${provider}"></i><strong>${providerName(provider)}</strong><small class="menu-note" title="${esc(status?.error||'')}">${note}</small><span class="count">${picked} / ${items.length}</span></div></td></tr>${rows}</tbody>`;
 }).join('');
 const table=tableFrame('models','','',{arrow:icons.down}).replace('<tbody></tbody>',groups);
 return `<section class="settings-section models-card" id="models-card"><div class="row"><h2>사용 모델</h2><small class="save-status" data-save="models" role="status"></small></div><p>역할에서 선택할 모델을 고릅니다. 이미 사용 중인 모델은 목록에 남습니다. provider가 주지 않은 창·강도는 칸을 눌러 적거나 잽니다.</p><div class="row models-tools"><input type="search" class="models-search" data-models-search aria-label="모델 찾기" placeholder="모델 찾기" value="${esc(filtered)}"><button type="button" class="small-label" data-models-used aria-pressed="${usedOnly}">쓰는 모델만</button>${actionButton(busy?'갱신 중…':'새 모델 갱신','models-refresh',busy?'disabled':'')}</div>${table}<p class="menu-empty" data-models-empty hidden>일치하는 모델 없음</p><p class="model-error"></p></section>`;
}
// The edit panel holds only the parts this provider did not give (§18.9).
export function modelEditPanel(edit) {
 const disabled=edit.busy?' disabled':'', window=edit.windowPart?`<label class="model-edit-field">창<input type="number" min="0" step="1" data-window="${esc(edit.key)}" aria-label="${esc(edit.model)} 컨텍스트 창 (토큰)" value="${edit.windowValue>0?edit.windowValue:''}" placeholder="${edit.placeholder>0?edit.placeholder:''}"${disabled}></label>`:'';
 const efforts=edit.effortPart?`<fieldset class="model-efforts"><legend>지원 강도</legend>${effortOrder.map(level=>`<label><input type="checkbox" data-effort="${esc(edit.key)}" data-level="${level}" ${edit.effortList.includes(level)?'checked':''}${disabled}><span>${level}</span></label>`).join('')}</fieldset>`:'';
 const errors=edit.errors.map(text=>`<p class="model-error">${esc('측정 실패 ('+text+')')}</p>`).join('');
 // Each part has its own 측정, so a known window is not measured again with the strengths.
 const measure=(part,label)=>`<button type="button" class="small-label" data-action="models-measure" data-part="${part}"${disabled}${edit.busy===part?' aria-busy="true"':''}>${edit.busy===part?'측정 중…':label}</button>`;
 return `<p class="model-edit-title"><strong>${esc(edit.model)}</strong> <small>${esc(edit.provider)}</small></p>${window}${efforts}${errors}<div class="row">${edit.windowPart?measure('window','창 측정'):''}${edit.effortPart?measure('efforts','강도 측정'):''}<button type="button" class="small-label" data-action="models-clear"${disabled}>지우기</button></div>`;
}
export const effortOrder=['none','low','medium','high','xhigh','max'];
export const modelLevels=c=>effortOrder.filter(e=>c.reasoning_efforts?.includes(e));
export function effortTrack(range) {
 range.style.setProperty('--gaps',String(Math.max(1,Number(range.max))));
 range.style.setProperty('--at',String(Math.max(0,Number(range.value))));
}
export const fastTier=c=>c.service_tiers?.find(t=>t.id==='priority'||t.name?.toLowerCase()==='fast');
export const effortNote=(c,value)=>!Array.isArray(c.reasoning_efforts)?'지원 미확인':!modelLevels(c).length?'강도 미지원':!modelLevels(c).includes(value)?'지원 목록에 없음':'';
