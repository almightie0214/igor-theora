async function writeAction(button) {
 const def=actions.get(button.dataset.action);
 if(!def)return;
 if(def.local)return def.local(button);
 if(def.confirm && !await askSetting(button))return;
 if(button.closest('#engine-menu')){$('engine-menu').hidePopover();$('engine').setAttribute('aria-expanded','false');}
 if(def.engine && state.enginePending)return;
 // A second request must not erase observation of the first login's result.
 if(def.login && state.loginPending){if(!$('toasts').querySelector('[data-toast-key="login"]'))toast(t('로그인이 진행 중이다'),'info');return;}
 return commitWrite(button, def);
}
async function commitWrite(button, def) {
 if(state.writeBusy || def.accountDialog && button.closest('dialog')?.composing)return;
 state.writeBusy=true;button.disabled=true;
 const account=def.accountDialog?button.closest('dialog'):null;
 const controls=account && def.fieldError?[...account.querySelectorAll('input,button')].filter(node=>node.dataset.action!=='account-cancel'):[];
 if(account)account.busy=true;
 controls.forEach(node=>node.disabled=true);
 if(def.fieldError)def.fieldError(account);
 let accepted=false;
 const engine=!!def.engine, goalAction=!!def.goalPending;
 if(goalAction){state.goalPending={goal:button.dataset.goal,action:button.dataset.action};if(screen==='compare')paintCompare();}
 // Open synchronously so OAuth isn't blocked as an unsolicited popup.
 const popup=def.login && !appWindow?window.open('about:blank','_blank'):null;
 if(popup)popup.opener=null;
 try {
  if(def.login)state.loginPending={seq:null};
  if(engine){closeToast('engine');waitEngine(button.dataset.action,button);}
  const result=await def.send(button);accepted=true;
  if(def.login)state.loginPending.seq=result.seq;
  def.note?.();
  if(result?.url && popup)popup.location=result.url;
  if((result?.url && !popup) || result?.code) {
   const content=document.createElement('span');
   if(result.url && !popup){const link=document.createElement('a');link.href=result.url;link.target='_blank';link.rel='noopener noreferrer';link.textContent=t('로그인 페이지 열기');content.append(link);}
   if(result.code)content.append(document.createTextNode(t(' 인증 코드: {0}',result.code)));
   toast(t('로그인'),'error','login',content);
  }
  if(account?.isConnected && account.open)account.close();
  if(def.goalDialog){$('goal-dialog').close();$('goal-json').value='';}
  if(engine && state.enginePending){state.enginePending.sent=true;}
  if(def.refresh!==false)await refresh(def.refresh==='settings');
 }catch(error){
  if(engine)clearEngineWait();
  if(def.login && !accepted){state.loginPending=null;closeToast('login');}
  if(popup)popup.close();
  if(def.goalDialog && $('goal-error'))$('goal-error').textContent=error.message;
  if(def.fieldError && !accepted){if(account?.isConnected && account.open)def.fieldError(account,error);}
  else fail(error);
 } finally {
  state.writeBusy=false;button.disabled=engine && !!state.enginePending;
  if(account)account.busy=false;
  controls.forEach(node=>node.disabled=false);
  if(goalAction){state.goalPending=null;if(screen==='compare')paintCompare();}
 }
}
function sendAction(name, button) {return actions.get(name)?.send?.(button);}
