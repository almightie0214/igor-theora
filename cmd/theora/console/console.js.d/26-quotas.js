Object.assign(state,{quotaHTML:null,quotaOpen:false,quotaTimer:null});
function quotas() {
 quotaProgress();
 if (!state.quotas.length) return;
 const shown=state.quotas.filter(row=>row.connected).map(row=>({...row,error:row.error||state.quotaReadError}));
 const q=V.quotaChoice(shown,state.quota);
 if(!$('quota-menu')) {
  $('quota-card').setAttribute('aria-label',t('사용현황'));
  $('quota-card').innerHTML=`<details id="quota-menu"><summary title="${V.esc(t('사용현황'))}"></summary><div id="quota-list"></div></details>`;
  $('quota-menu').addEventListener('keydown',event=>V.menuKeys(event,$('quota-menu'),$('quota-menu').querySelector('summary'),()=>{$('quota-menu').open=false;}));
   $('quota-menu').addEventListener('toggle',()=>{
   const open=$('quota-menu').open;
   if(open===state.quotaOpen)return;
   state.quotaOpen=open;
   if(open)refreshQuota();
  });
 }
 const top=[...(q?.windows||[])].sort((a,b)=>b.used_percent-a.used_percent)[0];
 const pct=top?`<strong class="quota-pct">${Math.round(top.used_percent)}%</strong><span class="chip">${V.esc(top.label_text||top.label)}</span>`:q?.kind==='api_key'?`<strong class="quota-pct">${V.esc(V.keyCredits(q))}</strong>`:`<small>${V.esc(t('한도 정보 없음'))}</small>`;
 const error=(q?.tracked!==false && q?.error)||state.quotaReadError;
 const summary=q?`<i class="dot on"></i><span class="quota-text"><span class="quota-who">${V.esc(V.providerName(q.provider))} · ${V.esc(V.quotaName(q.name,q.key)||t('계정 {0}',q.rank))}</span>${pct}${error?V.stale(q.observed_at,error):''}</span>`:t('연결된 계정 없음');
 const node=$('quota-menu').querySelector('summary');
 if(node.innerHTML!==summary)node.innerHTML=summary;
 const next=Math.min(...state.quotas.flatMap(row=>(row.windows||[]).map(w=>Date.parse(w.resets_at))).filter(t=>t>Date.now()));
 if(next!==state.quotaResetAt){clearTimeout(state.quotaResetTimer);state.quotaResetAt=next;state.quotaResetTimer=Number.isFinite(next)?setTimeout(refreshQuota,Math.min(next-Date.now()+1000,2**31-1)):null;}
 const pending=state.snapshot.engine.state!=='stopped'&&state.quotaPending, status=state.snapshot.engine.state==='stopped'?t('엔진 정지'):pending?t('조회 중…'):state.quotaError||state.quotaReadError;
 const groups=[...new Set(shown.map(row=>row.provider))].map(provider=>`<section class="quota-provider"><h3>${V.esc(V.providerName(provider))}</h3>${shown.filter(row=>row.provider===provider).sort((a,b)=>a.rank-b.rank).map(row=>V.quotaDetails(row,q.key)).join('')}</section>`).join('')||`<small class="warning">${V.esc(t('연결된 계정 없음'))} · <a href="/settings/accounts">${V.esc(t('계정 연결 설정'))}</a></small>`;
 const html=`${status?`<span class="quota-status ${pending?'pending':''}" role="status" tabindex="0" aria-label="${V.esc(status)}" data-tip="${V.esc(status)}">${pending?V.icons.refresh:V.icons.alert}</span>`:''}${groups}${V.judgeLine(state.snapshot.judge)}`;
 if (html===state.quotaHTML) return;
 const scrollTop=$('quota-list').scrollTop||0;
 const active=document.activeElement?.closest('#quota-list')?document.activeElement:null;
 const focusKey=active?.closest('[data-quota]')?.dataset.quota, focusLink=active?.closest('a')?.getAttribute('href');
 $('quota-list').innerHTML=html;state.quotaHTML=html;
 V.quotaFill($('quota-list'));
 if($('quota-menu').open)V.placeSurface($('quota-list'),node);
 if(focusKey||focusLink){
  const root=focusKey?[...$('quota-list').querySelectorAll('[data-quota]')].find(card=>card.dataset.quota===focusKey):$('quota-list');
  const target=focusLink?[...(root?.querySelectorAll('a')||[])].find(link=>link.getAttribute('href')===focusLink):root;
  target?.focus({preventScroll:true});
 }
 $('quota-list').scrollTop=scrollTop;
}

onAction('quota', ()=>refreshQuota());
