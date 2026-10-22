export function settings(data,tab) {
 // An old or unknown tab address opens the account screen (§18.9).
 const menus=[['accounts','Provider 계정'],['roles','Role·모델'],['execution','실행 설정'],['mcp','MCP'],['chat','대화'],['notify','알림'],['theme','테마']];
 if(!menus.some(([key])=>key===tab))tab='accounts';
 let body='';
 if (tab==='accounts') body=accountGroups(data)+judgeKeyCard(data.judge);
 if (tab==='mcp') body='<section class="settings-section" id="mcp-section"><h2>MCP</h2><p role="status">서버를 읽는 중…</p></section>';
 if (tab==='chat') body=assistantSettings(data.assistant);
 if (tab==='roles') body=shownModelsCard(data.models,data.models_shown||[],data.roles,data.windowEdits||{},data.effortEdits||{},data.savedModels||{},data.newModels||new Set(),data.modelsBusy||false,{search:data.modelsSearch,usedOnly:data.modelsUsedOnly})+roleCards({roles:data.roles,models:data.models,inherited:data.roles_inherited,accounts:data.accounts,shown:data.models_shown,saved:data.savedModels,windowEdits:data.windowEdits,collapsed:data.roleFolds,edited:data.roleEdited});
 if (tab==='notify') body=`<div class="settings-section"><h2>Telegram</h2><p>@BotFather의 토큰을 확인한 뒤 봇에게 개인 메시지를 보내세요.</p><label>봇 토큰<input id="telegram-token" type="password" autocomplete="off" placeholder="Bot token"></label><div class="key-actions"><button type="button" data-action="key-cancel" data-input="telegram-token">취소</button><button type="button" data-action="telegram-token">저장</button></div><div id="telegram-state">${telegramState(data.telegram)}</div></div>`+retroCard(data.retro);
 if (tab==='execution') body=limitsCard(data.limits)+cacheCard(data.cache,data.cacheDays,data.cacheReport)+budgetCard(data.budget);
 // Below 900px the menu folds into one disclosure that names the current tab (§18.9); the links stay
 // in the same nav so the desktop column and the anchor rules are one component.
 const current=menus.find(([key])=>key===tab)[1];
 return `<div class="settings-layout"><nav class="settings-nav" aria-label="설정 메뉴"><button type="button" class="settings-nav-toggle" data-settings-nav aria-controls="settings-links" aria-expanded="false">${esc(current)}${chevron(true)}</button><div class="settings-links" id="settings-links">${menus.map(([key,title])=>`<a href="/settings/${key}" class="${tab===key?'active':''}"${tab===key?' aria-current="page"':''}>${title}</a>`).join('')}</div></nav><div class="settings-body" data-settings-tab="${esc(tab)}">${body}</div></div>`;
}

export function menuKeys(event,menu,opener,close) {
 if(event.key==='Escape'){event.preventDefault();close();opener?.focus();return;}
 if(!['ArrowDown','ArrowUp','Home','End'].includes(event.key) || event.target.matches('input,select,textarea'))return;
 const items=[...menu.querySelectorAll('button:not(:disabled),[data-quota]')].filter(el=>!el.hidden);
 if(!items.length)return;
 event.preventDefault();
 const at=items.indexOf(document.activeElement);
 const index=event.key==='Home'?0:event.key==='End'?items.length-1:at<0?(event.key==='ArrowDown'?0:items.length-1):(at+(event.key==='ArrowDown'?1:-1)+items.length)%items.length;
 items[index]?.focus();
}
