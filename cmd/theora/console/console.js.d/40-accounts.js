// Quota cells follow every /api/quotas read; the account rows only re-render on settings reads.
function accountQuotas() {
 for(const row of document.querySelectorAll('.provider-table tr[data-account]')) {
  const found=state.quotas.find(q=>q.key===row.dataset.account);
  const q=found&&{...found,error:found.error||state.quotaReadError};
  const a=state.settings?.accounts.find(a=>a.key===row.dataset.account)||{};
  const use=row.querySelector('.quota-use');
  use.innerHTML=V.quotaCells(q,state.settings?.credits);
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
  row.setAttribute('aria-roledescription',ordered?'드래그로 순서 변경 · Alt+위/아래':'기본 순서에서만 순서를 바꿀 수 있습니다');
  const handle=row.querySelector('.order-handle');
  if(handle)handle.disabled=!ordered;
 }
}
// Account and channel writes read their own fields; a token field is cleared only when unchanged.
onAction('key-cancel', button=>{$(button.dataset.input).value='';});
onAction('accounts-refresh', async ()=>{refreshQuota();await refresh(true);});
posted('provider-disconnect',{confirm:true, refresh:'settings', send:button=>post('/provider/disconnect',{provider:button.dataset.provider,account:button.dataset.account})});
posted('provider-key',{accountDialog:true, refresh:'settings', send:async button=>{
 const input=$('claude-key-input'),key=input.value,workspace_id=$('claude-workspace-input').value.trim();
 const provider=$('claude-key-form').dataset.provider;
 const result=await post('/provider/key',{provider,key,...(provider==='claude'?{workspace_id}:{})});
 if(input.value===key)input.value='';
 return result;
}});
posted('provider-connect',{login:true, accountDialog:true, refresh:'settings', send:button=>post('/provider/connect',{provider:button.dataset.provider})});
posted('judge-delete',{confirm:true, refresh:'settings'});
posted('judge-key',{refresh:'settings', send:async button=>{
 const input=$('judge-key-input'),key=input.value;
 const result=await post('/judge/key',{key});
 if(input.value===key)input.value='';
 return result;
}});
posted('telegram-token',{refresh:'settings', send:async button=>{
 const input=$('telegram-token'),token=input.value;
 const result=await post('/telegram/token',{token});
 if(input.value===token)input.value='';
 return result;
}});
posted('telegram-bind',{refresh:'settings', send:()=>post('/telegram/bind',{chat_id:state.settings.telegram.pending?.chat_id})});
for(const name of ['telegram-test','telegram-unbind'])posted(name,{refresh:'settings'});

