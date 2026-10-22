// A click reads the registered table: names a feature registered run its handler, and a
// button whose name is not registered does nothing rather than reaching the server.
async function writeAction(button) {
 const def=actions.get(button.dataset.action);
 if(!def)return;
 if(def.local)return def.local(button);
 if(def.confirm && !await askSetting(button))return;
 if(button.closest('#engine-menu')){$('engine-menu').hidePopover();$('engine').setAttribute('aria-expanded','false');}
 if(def.engine && state.enginePending)return;
 // A second request must not erase observation of the first login's result.
 if(def.login && state.loginPending){if(!$('toasts').querySelector('[data-toast-key="login"]'))toast('로그인이 진행 중이다','info');return;}
 return commitWrite(button, def);
}
// One write's shared steps: the busy mark, the wait an engine command opens, the popup a
// provider login needs, and the refresh its answer asks for. A feature registers only its send.
async function commitWrite(button, def) {
 if(state.writeBusy)return;
 state.writeBusy=true;button.disabled=true;
 const engine=!!def.engine, goalAction=!!def.goalPending;
 if(goalAction){state.goalPending={goal:button.dataset.goal,action:button.dataset.action};if(screen==='compare')paintCompare();if(screen==='tasks' && state.boardView==='goals')goalBoard();}
 // Open synchronously so OAuth isn't blocked as an unsolicited popup.
 const popup=def.login?window.open('about:blank','_blank'):null;
 if(popup)popup.opener=null;
 try {
  if(def.login)state.loginPending=loginMark(state.settings,button.dataset.provider);
  if(engine){closeToast('engine');waitEngine(button.dataset.action,button.dataset.target||'',button);}
  const result=await def.send(button);
  def.note?.();
  if(result?.url && popup)popup.location=result.url;
  if((result?.url && !popup) || result?.code) {
   const content=document.createElement('span');
   if(result.url && !popup){const link=document.createElement('a');link.href=result.url;link.target='_blank';link.rel='noopener noreferrer';link.textContent='로그인 페이지 열기';content.append(link);}
   if(result.code)content.append(document.createTextNode(` 인증 코드: ${result.code}`));
   toast('로그인','error','login',content);
  }
  if(def.accountDialog)$('account-dialog')?.close();
  if(def.goalDialog){$('goal-dialog').close();$('goal-json').value='';}
  if(engine && state.enginePending){state.enginePending.sent=true;state.enginePending.child=result.child||0;}
  if(def.refresh!==false)await refresh(def.refresh==='settings');
 }catch(error){
  if(engine){clearEngineWait();header(state.snapshot);}
  if(def.login){state.loginPending=null;closeToast('login');}
  if(popup)popup.close();
  if(def.goalDialog && $('goal-error'))$('goal-error').textContent=error.message;
  fail(error);
 } finally {
  state.writeBusy=false;button.disabled=engine && !!state.enginePending;
  if(goalAction){state.goalPending=null;if(screen==='compare')paintCompare();if(screen==='tasks' && state.boardView==='goals')goalBoard();}
 }
}
// A feature's send is reachable by name for the same reason the table is: one lookup.
function sendAction(name, button) {return actions.get(name)?.send?.(button);}
