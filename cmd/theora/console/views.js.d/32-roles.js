// A role row reads the model's stored abilities for its window, its strength list comes from the saved
// capabilities of `/api/settings` (§18.9), and only a list with a real choice keeps the steps (§5.9).
export const roleTableOrder=['implementer','reviewer','maestro','briefer','curator','retro'];
const roleNotes={implementer:'Task worktree에서 구현',reviewer:'독립 diff 검토',maestro:'Goal 조정',briefer:'Telegram 브리핑',curator:'교훈 갱신 · 모델의 끄기를 선택하면 끄기',retro:'운영 회고 · 모델의 끄기를 선택하면 끄기'};
const tagText=html=>String(html).replace(/<[^>]*>/g,'').trim();
function roleAbility(key,view={}) {
 const colon=key.indexOf(':'), provider=colon<0?'':key.slice(0,colon), id=key.slice(colon+1);
 const live=(view.models?.[provider]||[]).find(m=>m.id===id);
 return modelAbilities(provider,live||{id},view.models?.status?.[provider],view.saved||{},view.windowEdits||{},{});
}
export const roleWindowText=a=>a.window>0?thousands(a.window):'—';
// One strength cell: the steps while there is a choice, else the value alone with its note (§5.9, §18.9).
export function roleEffortInner(current,capability) {
 const c=capability||{}, levels=modelLevels(c), text=[current,effortNote(c,current)].filter(Boolean).join(' · ');
 if(!levels.length || (levels.length===1 && levels[0]===current))return `<span class="effort-text">${esc(text)}</span>`;
 return `<label class="effort-control"><input name="effort" aria-label="강도" type="range" min="0" max="${levels.length-1}" step="1" value="${Math.max(0,levels.indexOf(current))}" data-current="${esc(current)}"><output>${esc(text)}</output></label>`;
}
export function roleRow(name,r,index,count,view={},hidden=false) {
 const models=view.models||{}, value=r.provider?r.provider+':'+r.model:'', fast=fastTier(models[r.provider]?.find(m=>m.id===r.model)||{});
 const ability=roleAbility(value,view), current=r.effort||'', badge=roleEntryBadge(view.accounts||[],r.provider);
 // A model without a Fast tier keeps its cell slot, so names start in one column (§5.2).
 const fastAttrs=fast?'':` disabled aria-hidden="true" tabindex="-1"`;
 const capability=(view.saved?.[r.provider]||[]).find(m=>m.id===r.model)||{};
 return `<tr data-role-row="${index}" data-model="${esc(value)}" data-tier="${esc(r.service_tier||'')}" data-effort="${esc(current)}" tabindex="0" aria-roledescription="드래그로 순서 변경 · Alt+위/아래"${hidden?' hidden':''}><td data-col="order" data-sort-value="${index+1}">${index+1}</td><td data-col="model">${orderHandle()}<div class="model-pick"><button type="button" class="model-name" aria-haspopup="listbox" aria-expanded="false"><strong>${esc(r.model)||'모델 선택'}</strong></button><div class="model-menu role-menu" role="listbox" aria-label="모델" popover="manual" hidden>${modelMenu(name,value,models,view.shown||[],configuredModels(view.roles||{}),index,count)}</div></div><p class="model-error"></p></td><td data-col="provider">${esc(r.provider)}</td><td data-col="window" data-sort-value="${ability.window>0?ability.window:''}">${roleWindowText(ability)}</td><td data-col="efforts" data-sort-value="${esc(current)}">${roleEffortInner(current,capability)}</td><td data-col="fast" data-sort-value="${fast?'1':''}"><button type="button" class="icon-btn fast-toggle" aria-pressed="${!!fast&&r.service_tier===fast.id}" aria-label="빠른 모드" data-tier="${esc(fast?.id||'')}"${fastAttrs}>${icons.zap}</button></td><td data-col="state" data-sort-value="${esc(tagText(badge))}"><span class="entry-state">${badge}</span></td></tr>`;
}
// The role's head row: fold chevron, name, its note, the inheritance note, an off chip, the model count,
// the save mark and the add button right (§18.9).
function roleHead(name,{list,off,collapsed,view}) {
 // A role with its own array no longer follows a parent, so the note goes with that edit (§18.9).
 const parent=view.edited?.has?.(name)?'':(view.inherited||{})[name], count=list.length;
 return `<tr class="role-group group"><td colspan="7"><div class="group-head"><button type="button" class="icon-btn role-fold" data-role-fold="${esc(name)}" aria-expanded="${!collapsed}" aria-label="${esc(roleName(name))} ${collapsed?'펼치기':'접기'}">${chevron(collapsed)}</button><strong>${roleName(name)}</strong><small class="role-note" title="${esc(roleNotes[name])}">${esc(roleNotes[name])}</small><small class="role-inherited">${parent?esc(roleName(parent))+' 설정을 따름':''}</small>${off?'<span class="chip">꺼짐</span>':''}<span class="count">${count}</span><small class="save-status" data-save="role:${esc(name)}" role="status"></small>${actionButton('모델 추가','role-add',`data-role-add="${esc(name)}"`)}</div></td></tr>`;
}
// The head followed by the saved array's rows in its own order; an empty optional role still shows one
// row so its model can be chosen again. The order on screen is presentation only (§18.4, §18.9).
export function roleRows(name,view={}) {
 const list=(view.roles||{})[name]||[], off=offRoles.includes(name)&&!list.length, collapsed=!!view.collapsed?.has?.(name);
 const shown=list.length?list:[{provider:'',model:'',effort:'high'}];
 return roleHead(name,{list,off,collapsed,view})+shown.map((r,i)=>roleRow(name,r,i,Math.max(1,list.length),view,collapsed)).join('');
}
// Roles table: one tbody per role, its first row the group head, then the role's rows (§18.9).
export function roleGroup(name,view={}) {
 const list=(view.roles||{})[name]||[];
 return `<tbody data-role="${esc(name)}" data-off="${offRoles.includes(name)&&!list.length}" data-edited="${!!view.edited?.has?.(name)}">${roleRows(name,view)}</tbody>`;
}
export function roleCards(view={}) {
 return tableFrame('roles','','',{arrow:icons.down}).replace('<tbody></tbody>',roleTableOrder.map(name=>roleGroup(name,view)).join(''));
}
