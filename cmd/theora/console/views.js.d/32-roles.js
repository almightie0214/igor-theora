export const roleTableOrder=['implementer','reviewer','maestro','briefer','curator','retro','checker','librarian'];
const roleNotes={implementer:t('Task worktree에서 구현'),reviewer:t('독립 diff 검토'),maestro:t('Goal 조정'),briefer:t('Telegram 브리핑'),curator:t('교훈 갱신 · 모델의 끄기를 선택하면 끄기'),retro:t('운영 회고 · 모델의 끄기를 선택하면 끄기'),checker:t('착륙 뒤 앱 확인 · 모델의 끄기를 선택하면 끄기'),librarian:t('프로젝트 위키 갱신 · 모델의 끄기를 선택하면 끄기')};
const tagText=html=>String(html).replace(/<[^>]*>/g,'').trim();
function roleAbility(key,view={}) {
 const colon=key.indexOf(':'), provider=colon<0?'':key.slice(0,colon), id=key.slice(colon+1);
 const live=(view.models?.[provider]||[]).find(m=>m.id===id),stored=(view.saved?.[provider]||[]).find(m=>m.id===id);
 return modelAbility(live,view.models?.status?.[provider],stored,view.windowEdits?.[key],undefined);
}
export const roleWindowText=a=>a.window>0?thousands(a.window):'—';
// A list with no real choice shows the value, not steps that would imply a choice (§18.9).
export function roleEffortInner(current,capability) {
 const c=capability||{}, levels=modelLevels(c), text=[current,effortNote(c,current)].filter(Boolean).join(' · ');
 if(!levels.length || (levels.length===1 && levels[0]===current))return `<span class="effort-text read-expand" role="button" tabindex="0" aria-expanded="false">${esc(text)}</span>`;
 return `<label class="effort-control"><input name="effort" aria-label="${esc(t('강도'))}" type="range" min="0" max="${levels.length-1}" step="1" value="${Math.max(0,levels.indexOf(current))}" data-current="${esc(current)}"><output class="read-expand" role="button" tabindex="0" aria-expanded="false">${esc(text)}</output></label>`;
}
export function roleRow(name,r,index,count,view={},hidden=false) {
 const models=view.models||{}, value=r.provider?r.provider+':'+r.model:'', fast=fastTier(models[r.provider]?.find(m=>m.id===r.model)||{});
 const ability=roleAbility(value,view), current=r.effort||'', badge=roleEntryBadge(view.accounts||[],r.provider);
 const fastAttrs=fast?'':` disabled aria-hidden="true" tabindex="-1"`;
 const capability=(view.saved?.[r.provider]||[]).find(m=>m.id===r.model)||{};
 return `<tr data-role-row="${index}" data-model="${esc(value)}" data-tier="${esc(r.service_tier||'')}" data-effort="${esc(current)}" tabindex="0" aria-roledescription="${t('드래그로 순서 변경 · Alt+위/아래')}"${hidden?' hidden':''}><td data-col="order" data-sort-value="${index+1}">${index+1}</td><td data-col="model">${orderHandle()}<div class="model-pick"><button type="button" class="model-name" aria-haspopup="listbox" aria-expanded="false"><strong>${esc(r.model)||t('모델 선택')}</strong></button><div class="model-menu role-menu" role="listbox" aria-label="${t('모델')}" popover="manual" hidden>${modelMenu(name,value,models,view.shown||[],configuredModels(view.roles||{}),index,count)}</div></div><p class="model-error"></p></td><td data-col="provider">${esc(r.provider)}</td><td data-col="window" data-sort-value="${ability.window>0?ability.window:''}">${roleWindowText(ability)}</td><td data-col="efforts" data-sort-value="${esc(current)}">${roleEffortInner(current,capability)}</td><td data-col="fast" data-sort-value="${fast?'1':''}"><button type="button" class="icon-btn fast-toggle" aria-pressed="${!!fast&&r.service_tier===fast.id}" aria-label="${t('빠른 모드')}" data-tier="${esc(fast?.id||'')}"${fastAttrs}>${icons.zap}</button></td><td data-col="state" data-sort-value="${esc(tagText(badge))}"><span class="entry-state read-expand" role="button" tabindex="0" aria-expanded="false">${badge}</span></td></tr>`;
}
function roleHead(name,{list,off,collapsed,view}) {
 // A role with its own array does not follow a parent, so the note goes with that edit (§18.9).
 const parent=view.edited?.has?.(name)?'':(view.inherited||{})[name], count=list.length;
 return `<tr class="role-group group"><td colspan="7"><div class="group-head"><button type="button" class="icon-btn role-fold" data-role-fold="${esc(name)}" aria-expanded="${!collapsed}" aria-label="${esc(roleName(name))} ${collapsed?t('펼치기'):t('접기')}">${chevron(collapsed)}</button><strong>${roleName(name)}</strong><small class="role-note read-expand" role="button" tabindex="0" aria-expanded="false" title="${esc(roleNotes[name])}">${esc(roleNotes[name])}</small><small class="role-inherited read-expand" role="button" tabindex="0" aria-expanded="false">${parent?esc(t('{0} 설정을 따름',roleName(parent))):''}</small>${off?`<span class="chip">${t('꺼짐')}</span>`:''}<span class="count">${count}</span><small class="save-status" data-save="role:${esc(name)}" role="status"></small>${actionButton(t('모델 추가'),'role-add',`data-role-add="${esc(name)}"`)}</div></td></tr>`;
}
export const newRoleEntry=()=>({provider:'',model:'',effort:'high'});
// An empty role keeps a model picker so first setup and re-enabling use the same edit (§18.9).
export function roleRows(name,view={}) {
 const list=(view.roles||{})[name]||[], off=offRoles.includes(name)&&!list.length, collapsed=!!view.collapsed?.has?.(name);
 const shown=list.length?list:[newRoleEntry()];
 return roleHead(name,{list,off,collapsed,view})+shown.map((r,i)=>roleRow(name,r,i,Math.max(1,list.length),view,collapsed)).join('');
}
export function roleGroup(name,view={}) {
 const list=(view.roles||{})[name]||[];
 return `<tbody data-role="${esc(name)}" data-off="${offRoles.includes(name)&&!list.length}" data-edited="${!!view.edited?.has?.(name)}">${roleRows(name,view)}</tbody>`;
}
export function roleCards(view={}) {
 const table=tableFrame('roles','','',{arrow:icons.down}).replace('<tbody></tbody>',roleTableOrder.map(name=>roleGroup(name,view)).join(''));
 return `<section class="settings-section" id="roles-card"><h2>${t('역할별 모델')}</h2><p>${t('역할마다 쓸 모델과 대체 순서를 고릅니다. 변경은 다음 run부터 적용됩니다.')}</p>${table}</section>`;
}
