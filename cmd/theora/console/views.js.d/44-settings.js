export const settingsMenus=[['accounts',t('Provider 계정')],['roles',t('Role·모델')],['execution',t('실행 설정')],['mcp','MCP'],['chat',t('대화')],['notify',t('알림')],['theme',t('테마')],['gestures',t('마우스 제스처')]];
const settingsRead=content=>`<span class="settings-read read-expand" role="button" tabindex="0" aria-expanded="false">${content}</span>`;
export function settings(data,tab) {
 const menus=settingsMenus;
 if(!menus.some(([key])=>key===tab))tab='accounts';
 let body='';
 if (tab==='accounts') body=accountGroups(data)+judgeKeyCard(data.judge,data.retrieval);
 if (tab==='gestures') body=gestureSettings(data.gestures);
 if (tab==='mcp') body=`<section class="settings-section" id="mcp-section"><h2>MCP</h2><p role="status">${t('서버를 읽는 중…')}</p></section>`;
 if (tab==='chat') body=assistantSettings(data.assistant);
 if (tab==='roles') body=shownModelsCard(data.models,data.models_shown||[],data.roles,data.windowEdits||{},data.effortEdits||{},data.savedModels||{},data.newModels||new Set(),data.modelsBusy||false,{search:data.modelsSearch,usedOnly:data.modelsUsedOnly,open:data.modelsOpen})+roleCards({roles:data.roles,models:data.models,inherited:data.roles_inherited,accounts:data.accounts,shown:data.models_shown,saved:data.savedModels,windowEdits:data.windowEdits,collapsed:data.roleFolds,edited:data.roleEdited});
 if (tab==='notify') body=`<section class="settings-section" id="push-settings"><h2>${t('기기 알림')}</h2><p id="push-state" role="status">${t('알림 상태 확인 중…')}</p><div class="row key-actions"><button type="button" class="small-label" data-action="push-enable" disabled>${t('이 기기에서 알림 받기')}</button><button type="button" class="small-label" data-action="push-disable" disabled>${t('이 기기 알림 끄기')}</button><button type="button" class="small-label" data-action="push-test" disabled>${t('테스트 알림')}</button></div></section>`+retroCard(data.retro);
 if (tab==='execution') body=limitsCard(data.limits)+cacheCard(data.cache,data.cacheReport);
 const current=menus.find(([key])=>key===tab)[1];
 const firstHeading=body.match(/<h2[^>]*>(.*?)<\/h2>/)?.[1];
 const repeated=firstHeading===esc(current)?' data-repeat-heading':'';
 return `<div class="settings-layout"><nav class="settings-nav" aria-label="${t('설정 메뉴')}"><button type="button" class="settings-nav-toggle" data-settings-nav aria-controls="settings-links" aria-expanded="false">${esc(current)}${chevron(true)}</button><div class="settings-links" id="settings-links">${menus.map(([key,title])=>`<a href="/settings/${key}" class="${tab===key?'active':''}"${tab===key?' aria-current="page"':''}>${title}</a>`).join('')}</div></nav><div class="settings-body" data-settings-tab="${esc(tab)}"${repeated}>${body}</div></div>`;
}

export function menuKeys(event,menu,opener,close) {
 if(event.defaultPrevented)return;
 if(event.key==='Escape'){event.preventDefault();event.stopPropagation?.();close();if(opener?.isConnected)opener.focus({preventScroll:true});return;}
 if(!['ArrowDown','ArrowUp','Home','End'].includes(event.key) || event.target.matches('input,select,textarea'))return;
 const items=[...menu.querySelectorAll('button:not(:disabled),wa-button:not([disabled]),a[href],[data-quota]')].filter(el=>!el.disabled && el.checkVisibility());
 if(!items.length)return;
 event.preventDefault();
 const at=items.indexOf(menu.ownerDocument.activeElement);
 const index=event.key==='Home'?0:event.key==='End'?items.length-1:at<0?(event.key==='ArrowDown'?0:items.length-1):(at+(event.key==='ArrowDown'?1:-1)+items.length)%items.length;
 items[index]?.focus();
}
