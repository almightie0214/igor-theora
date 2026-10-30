let mouseRequest=null;
async function reloadFromMouse(g) {
 if(mouseRequest || state.languageBusy)return;
 const request=new AbortController();mouseRequest=request;
 // The signal cancels execution; current also permits same-page focus restoration.
 const current=()=>g.address===location.href && g.navigation===state.navigation && !document.hidden;
 try {
  await leavePage({id:'mouse-refresh-confirm',title:t('새로고침'),note:t('새로고침하면 작성 중인 내용이 사라질 수 있습니다. 계속할까요?'),confirm:t('새로고침'),signal:request.signal,current,commit:()=>location.reload()});
 }finally{if(mouseRequest===request)mouseRequest=null;}
}
async function runMouseAction(action,g,epoch) {
 if(epoch!==mouseEpoch || !mouseCandidateValid(g))return;
 switch(action) {
  case 'back':case 'forward':
   if(!await leaveSettings() || epoch!==mouseEpoch || !mouseCandidateValid(g))return;
   history[action]();return;
  case 'top':case 'bottom':
   if(g.box?.isConnected)g.box.scrollTop=action==='top'?0:Math.max(0,g.box.scrollHeight-g.box.clientHeight);
   // Native scroll events update the existing reading/follow owners; no synthetic reading state.
   return;
  case 'reload':return reloadFromMouse(g);
  case 'new-chat':{
   const source=state.source||state.project;
   return navigate('/design'+(source?'?source='+encodeURIComponent(source):''));
  }
  case 'tasks':case 'done':return navigate(listPath('/'+action));
  case 'usage':return navigate('/usage');
  case 'settings':return navigate('/settings');
 }
}
