export function roleEntryBadge(accounts,provider,now=Date.now()) {
 const rows=accounts.filter(a=>a.provider===provider && a.connected);
 if(!rows.length)return '';
 if(rows.every(a=>a.state==='rejected'))return `<span class="badge warning">${t('거부됨')}</span>`;
 if(rows.every(a=>a.state==='exhausted' && Date.parse(a.until)>now)) {
  const until=rows.reduce((first,a)=>Date.parse(a.until)<Date.parse(first)?a.until:first,rows[0].until);
  return `<span class="badge warning">${t('한도 소진')} · ${t('{0}까지',timeTag(until,now))}</span>`;
 }
 return '';
}
// An empty list turns an optional role off (§18.9).
export const offRoles=['curator','retro','checker','librarian'];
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
  return list.length?`<div role="group" aria-label="${providerName(provider)}"><div class="menu-head">${providerName(provider)}</div>${list.map(m=>option(provider+':'+m.id,esc(m.id)+(m.listed?'':t(' (목록에 없음)')))).join('')}</div>`:'';
 }).join('');
 const move=(label,step,off)=>`<button type="button" role="option" class="menu-item" data-move="${step}" ${off?'disabled':''}>${label}</button>`;
 return (offRoles.includes(name)?option('',t('끄기')):'')+groups+`<div class="menu-actions" role="group" aria-label="${t('순서')}">${move(t('위로'),'up',index===0)}${move(t('아래로'),'down',index===count-1)}${count>1?`<button type="button" role="option" class="menu-item menu-danger" data-move="delete">${t('삭제')}</button>`:''}</div>`;
}
const roleOrder=['implementer','reviewer','curator','retro','checker','librarian'];
export function modelUsers(roles,key) {
 return roleOrder.map(name=>[name,(roles[name]||[]).filter(r=>r.provider && r.provider+':'+r.model===key).length]).filter(([,count])=>count).map(([name,count])=>roleName(name)+' '+count).join(' · ');
}
export function modelAbility(live,status,stored,windowEdit,effortEdit) {
 const given=!!live && !live.capability_lookup_failed && status?.ok!==false;
 const providerWindow=given?Number(live.provider_tokens||0):0;
 const providerEfforts=given && Array.isArray(live.reasoning_efforts)?live.reasoning_efforts:null;
 const window=providerWindow>0?providerWindow:windowEdit!==undefined?windowEdit:Number(stored?.context_tokens||0);
 const efforts=providerEfforts!==null?providerEfforts:effortEdit!==undefined?effortEdit:Array.isArray(stored?.reasoning_efforts)?stored.reasoning_efforts:null;
 const tiers=given?live.service_tiers??null:stored?.service_tiers??null;
 return {given,providerWindow,providerEfforts,window,efforts,tiers,windowPart:providerWindow===0,effortPart:providerEfforts===null};
}
const thousands=value=>Number(value).toLocaleString();
const editable=(cell,key,part,text,note)=>`<td ${cell}>${settingsRead(text+note)}<button type="button" class="cell-edit" data-model-edit="${esc(key)}" data-edit-part="${part}" aria-haspopup="dialog" aria-label="${part==='window'?t('창 지정'):t('지원 강도 지정')}">${icons.pencil}</button></td>`;
function modelWindowCell(a,canEdit) {
 const text=a.window>0?thousands(a.window):'—', note=a.providerWindow>0||a.window<=0?'':`<small>${t('설정값')}</small>`;
 const cell=`data-col="window" data-sort-value="${a.window>0?String(a.window):''}"`;
 return canEdit?editable(cell,a.key,'window',text,note):`<td ${cell}>${settingsRead(text+note)}</td>`;
}
function modelEffortsCell(a,canEdit) {
 const list=a.efforts, text=!Array.isArray(list)?t('미확인'):!list.length?t('미지원'):list.join(' · ');
 const note=a.providerEfforts || !Array.isArray(list)?'':`<small>${t('설정값')}</small>`;
 const cell=`data-col="efforts" data-sort-value="${esc(text)}"`;
 return canEdit?editable(cell,a.key,'efforts',text,note):`<td ${cell}>${settingsRead(text+note)}</td>`;
}
function modelRow(a,m,state) {
 const users=modelUsers(state.roles,a.key), fast=fastTier({service_tiers:a.tiers});
 return `<tr data-model="${esc(m.id)}" data-key="${esc(a.key)}" data-used="${state.checked}"><td data-col="shown"><label class="model-check" title="${state.used?t('역할에 설정됨'):''}"><input type="checkbox" data-shown="${esc(a.key)}" ${state.checked?'checked':''} ${state.used?'disabled':''}><span class="menu-check" aria-hidden="true"></span></label></td><td data-col="model"><strong class="read-expand" role="button" tabindex="0" aria-expanded="false" title="${esc(m.id)}">${esc(m.id)}</strong>${state.isNew?`<span class="badge">${t('새 모델')}</span>`:''}${state.used?`<small>${t('사용 중')}</small>`:''}</td>${modelWindowCell(a,state.checked&&a.windowPart)}${modelEffortsCell(a,state.checked&&a.effortPart)}<td data-col="fast">${fast?icons.zap:''}</td><td data-col="roles" data-sort-value="${esc(users)}">${settingsRead(esc(users)||'—')}</td></tr>`;
}
export function shownModelsCard(models,shown,roles,windowEdits={},effortEdits={},saved={},newModels=new Set(),busy=false,view={}) {
 const usedOnly=view.usedOnly!==false, filtered=String(view.search||''), open=!!view.open, hidden=open?'':' hidden';
 const groups=providerIDs().map(provider=>{
  const items=models[provider]||[], status=models.status?.[provider];
  const note=!status?t('목록 받는 중…'):!status.ok?t('목록을 받지 못함 · 설정값만'):!items.length?t('이 provider의 모델 없음'):'';
  let picked=0;
  const rows=items.map(m=>{
   const key=provider+':'+m.id, stored=saved[provider]?.find(s=>s.id===m.id);
   const ability={key,...modelAbility(m,status,stored,windowEdits[key],effortEdits[key])};
   const used=!!modelUsers(roles,ability.key), checked=shown.includes(ability.key)||used;
   if(checked)picked++;
   return modelRow(ability,m,{roles,used,checked,isNew:newModels.has(ability.key)});
  }).join('');
  return `<tbody data-provider="${provider}"><tr class="provider-group group"><td colspan="6"><div class="group-head"><i class="dot provider-${provider}"></i><strong>${providerName(provider)}</strong><small class="menu-note${note?' read-expand':''}"${note?' role="button" tabindex="0" aria-expanded="false"':''} title="${esc(status?.error||'')}">${note}<span class="model-lookup-error">${esc(status?.error||'')}</span></small><span class="count">${picked} / ${items.length}</span></div></td></tr>${rows}</tbody>`;
 }).join('');
 const table=tableFrame('models','','',{arrow:icons.down}).replace('<tbody></tbody>',groups).replace('<div ',`<div data-models-body${hidden} `);
 return `<section class="settings-section models-card" id="models-card"><div class="row"><button type="button" class="icon-btn" data-action="models-fold" aria-expanded="${open}" aria-label="${open?t('사용 모델 접기'):t('사용 모델 펼치기')}">${chevron(!open)}</button><h2>${t('사용 모델')}</h2><small class="save-status" data-save="models" role="status"></small></div><p data-models-body${hidden}>${t('역할에서 선택할 모델을 고릅니다. 이미 사용 중인 모델은 목록에 남습니다. provider가 주지 않은 창·강도는 칸을 눌러 지정합니다.')}</p><div class="row models-tools" data-models-body${hidden}><input type="search" class="models-search" data-models-search aria-label="${t('모델 찾기')}" placeholder="${t('모델 찾기')}" value="${esc(filtered)}"><button type="button" class="small-label" data-models-used aria-pressed="${usedOnly}">${t('쓰는 모델만')}</button>${actionButton(busy?t('갱신 중…'):t('새 모델 갱신'),'models-refresh',busy?'disabled':'')}</div>${table}<p class="menu-empty" data-models-empty hidden>${t('일치하는 모델 없음')}</p><p class="model-error"></p></section>`;
}
export function modelEditPanel(edit) {
 const disabled=edit.busy?' disabled':'', window=edit.windowPart?`<label class="model-edit-field">${t('창')}<input type="number" min="0" step="1" data-window="${esc(edit.key)}" aria-label="${esc(t('{0} 컨텍스트 창 (토큰)',edit.model))}" value="${edit.windowValue>0?edit.windowValue:''}" placeholder="${edit.placeholder>0?edit.placeholder:''}"${disabled}></label>`:'';
 const efforts=edit.effortPart?`<fieldset class="model-efforts"><legend>${t('지원 강도')}</legend>${effortOrder.map(level=>`<label><input type="checkbox" data-effort="${esc(edit.key)}" data-level="${level}" ${edit.effortList.includes(level)?'checked':''}${disabled}><span>${level}</span></label>`).join('')}</fieldset>`:'';
 const errors=edit.errors.map(text=>`<p class="model-error">${esc(t('측정 실패 ({0})',text))}</p>`).join('');
 const canMeasure=!isCLIProvider(edit.provider);
 // Separate measurements avoid remeasuring a known window with the strengths.
 const measure=(part,label)=>`<button type="button" class="small-label" data-action="models-measure" data-part="${part}"${disabled}${edit.busy===part?' aria-busy="true"':''}>${edit.busy===part?t('측정 중…'):label}</button>`;
 return `<p class="model-edit-title"><strong class="read-expand" role="button" tabindex="0" aria-expanded="false">${esc(edit.model)}</strong> <small>${esc(edit.provider)}</small></p>${window}${efforts}${errors}<div class="row">${canMeasure&&edit.windowPart?measure('window',t('창 측정')):''}${canMeasure&&edit.effortPart?measure('efforts',t('강도 측정')):''}<button type="button" class="small-label" data-action="models-clear"${disabled}>${t('지우기')}</button></div>`;
}
export const effortOrder=['none','low','medium','high','xhigh','max'];
export const modelLevels=c=>effortOrder.filter(e=>c.reasoning_efforts?.includes(e));
export function effortTrack(range) {
 range.style.setProperty('--gaps',String(Math.max(1,Number(range.max))));
 range.style.setProperty('--at',String(Math.max(0,Number(range.value))));
}
export const fastTier=c=>c.service_tiers?.find(t=>t.id==='priority'||t.name?.toLowerCase()==='fast');
export const effortNote=(c,value)=>!Array.isArray(c.reasoning_efforts)?t('지원 미확인'):!modelLevels(c).length?t('강도 미지원'):!modelLevels(c).includes(value)?t('지원 목록에 없음'):'';
