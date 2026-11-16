function accountQuotas() {
 for(const row of document.querySelectorAll('.provider-table tr[data-account]')) {
  const found=state.quotas.find(q=>q.key===row.dataset.account);
  const q=found&&{...found,error:found.error||state.quotaReadError};
  const a=state.settings?.accounts.find(a=>a.key===row.dataset.account)||{};
  const use=row.querySelector('.quota-use');
  use.innerHTML=V.quotaCells(q,state.settings?.credits);
  V.quotaFill(use);
  use.dataset.sortValue=String(Math.max(0,...(q?.windows||[]).map(w=>w.used_percent||0)));
  row.querySelector('.account-detail').innerHTML=V.accountDetail({...a,...q,plan:q?.plan||a.plan});
 }
 const table=document.querySelector('[data-table="accounts"]');
 T.applyOrder(table);accountOrderHint(table);
}
function accountOrderable(table) {
 return !table?.querySelector('th[aria-sort="ascending"],th[aria-sort="descending"]');
}
function accountOrderHint(table) {
 const ordered=accountOrderable(table);
 for(const row of table?.querySelectorAll('tr[data-account]')||[]){
  row.setAttribute('aria-roledescription',ordered?t('드래그로 순서 변경 · Alt+위/아래'):t('기본 순서에서만 순서를 바꿀 수 있습니다'));
  const handle=row.querySelector('.order-handle');
  if(handle)handle.disabled=!ordered;
 }
}
function judgeKeyError(input,message='') {
 const id=input.getAttribute('aria-errormessage'),error=id&&$(id);
 if(!error)return;
 error.textContent=message;
 if(message)input.setAttribute('aria-invalid','true');else input.removeAttribute('aria-invalid');
}
onAction('key-cancel', button=>{const input=$(button.dataset.input);input.value='';judgeKeyError(input);});
onAction('accounts-refresh', async ()=>{refreshQuota();await refresh(true);});
posted('provider-portal',{refresh:'settings', send:button=>post('/provider/portal',{provider:button.dataset.provider,key:button.dataset.account})});
posted('provider-disconnect',{confirm:true, refresh:'settings', send:button=>post('/provider/disconnect',{provider:button.dataset.provider,account:button.dataset.account})});
posted('provider-key',{accountDialog:true, fieldError:accountKeyErrors, refresh:'settings', send:button=>{
 const dialog=button.closest('dialog'),key=dialog.querySelector('#claude-key-input').value;
 const workspace_id=dialog.querySelector('#claude-workspace-input').value.trim();
 const provider=dialog.querySelector('#claude-key-form').dataset.provider;
 return post('/provider/key',{provider,key,...(provider==='claude'?{workspace_id}:{})});
}});
posted('provider-connect',{login:true, accountDialog:true, refresh:'settings', send:button=>post('/provider/connect',{provider:button.dataset.provider,...(button.dataset.account?{account:button.dataset.account}:{})})});
posted('judge-delete',{confirm:true, refresh:'settings', send:button=>post('/judge/delete',button.dataset.service?{service:button.dataset.service}:{})});
posted('judge-key',{refresh:'settings', send:async button=>{
 const input=$(button.dataset.input||'judge-key-input'),key=input.value;
 judgeKeyError(input);
 try {
  const result=await post('/judge/key',{key,...(button.dataset.service?{service:button.dataset.service}:{})});
  if(input.value===key)input.value='';
  return result;
 }catch(error){if(!error.cancelled&&input.isConnected)judgeKeyError(input,error.message);throw error;}
}});

