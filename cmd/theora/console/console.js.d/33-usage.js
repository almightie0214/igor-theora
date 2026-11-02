Object.assign(state,{usageQuery:null,usageData:null,usageOptions:null,usageJudge:null,usageGeneration:0,usageRead:null});
const usageFields={project:t('프로젝트'),provider:t('프로바이더'),account:t('계정'),model:t('모델'),goal:'Goal',task:'Task',stage:t('역할'),attempt:t('시도'),round:t('회차'),effort:t('추론 강도'),tier:t('서비스 티어'),request_kind:t('요청 종류'),status:t('상태')};
const usagePlaces=new Map(),usageUI=['pick','hide','period','period_before'];
onScreen('usage',{title:t('사용량'),match:path=>path==='/usage'||path==='/usage-view',pageTools:true,
 paths:['/usage','/usage-view'],projectQuery:false,enter:(previous,query)=>{if(previous!=='usage'&&state.snapshot)refreshQuota();usageEnter(query);},draw:serial=>usageScreen(serial)});
function usageDateKey(at,zone) {
 const parts=new Intl.DateTimeFormat('en-CA',{timeZone:zone,year:'numeric',month:'2-digit',day:'2-digit'}).formatToParts(at);
 return ['year','month','day'].map(key=>parts.find(p=>p.type===key).value).join('-');
}
// Find the first real instant of a calendar date, including skipped/repeated midnight.
function usageDay(date,zone) {
 const guess=Date.parse(date+'T00:00:00Z');let low=guess-36*3600000,high=guess+36*3600000;
 while(high-low>1){const mid=Math.floor((low+high)/2);if(usageDateKey(mid,zone)<date)low=mid;else high=mid;}
 return high;
}
function usagePreset(name,zone) {
 const now=Date.now(),today=usageDateKey(now,zone),date=new Date(today+'T00:00:00Z');
 if(name==='week')date.setUTCDate(date.getUTCDate()-6);
 if(name==='month')date.setUTCDate(1);
 return [new Date(usageDay(date.toISOString().slice(0,10),zone)).toISOString(),new Date(now).toISOString()];
}
function usageEnter(query) {
 const q=new URLSearchParams(query);
 if(!q.has('zone'))q.set('zone',Intl.DateTimeFormat().resolvedOptions().timeZone||'UTC');
 if(!q.has('from')&&!q.has('to')){try{const [from,to]=usagePreset('week',q.get('zone'));q.set('from',from);q.set('to',to);q.set('period','week');}catch{}}
 for(const [key,value] of [['project','all'],['bucket','day'],['by','provider']])if(!q.has(key))q.set(key,value);
 state.usageQuery=q;
 address(location.pathname+'?'+q,'replace');
}
function usageAPIQuery() {
 const q=new URLSearchParams(state.usageQuery);for(const key of usageUI)q.delete(key);
 q.set('mode','analysis');q.sort();return q.toString();
}
function usageView() {
 let selected=null;try{selected=JSON.parse(state.usageQuery.get('pick'));}catch{}
 return {selected,hiddenRates:state.usageQuery.getAll('hide')};
}
function usagePath(box,node) {
 const saved=focusPath(box,node);return {...saved,path:saved.path.map(({tag,keys})=>({tag,keys}))};
}
function usagePlace() {
 const box=$('content'),active=document.activeElement,focusBox=$('page-tools').contains(active)?$('page-tools'):box;
 const paths=selector=>[...box.querySelectorAll(selector)].map(node=>usagePath(box,node));
 const scroll=[...box.querySelectorAll('.table-scroll,.usage-chart-scroll,.usage-chart-reads ul,.usage-excluded,.usage-controls-row')].map(node=>({path:usagePath(box,node),left:node.scrollLeft,top:node.scrollTop}));
 return {top:$('content-wrap').scrollTop,scroll,open:paths('details[open]'),expanded:paths('.read-expand[aria-expanded="true"]'),
 focusBox:focusBox.id,focus:active&&focusBox.contains(active)&&active!==focusBox?usagePath(focusBox,active):null};
}
function captureUsagePlace(key=addressKey) {if($('usage-results'))usagePlaces.set(key,usagePlace());}
function restoreUsagePlace(place) {
 if(!place)return;
 const box=$('content'),find=path=>focusTargets(box,path)[0];
 for(const node of box.querySelectorAll('details[open]'))node.removeAttribute('open');
 for(const path of place.open)find(path)?.setAttribute('open','');
 for(const path of place.expanded)find(path)?.setAttribute('aria-expanded','true');
 for(const pos of place.scroll){const node=find(pos.path);if(node){node.scrollLeft=pos.left;node.scrollTop=pos.top;}}
 if(place.focus)(focusTargets($(place.focusBox),place.focus).find(focusReady)||$('usage-preset')).focus({preventScroll:true});
 $('content-wrap').scrollTop=place.top;
}
const usageOption=(value,label,picked)=>`<option value="${V.esc(value)}"${value===picked?' selected':''}>${V.esc(label)}</option>`;
function usageShell() {
 if($('usage-results'))return;
 const q=state.usageQuery;
 $('content').innerHTML=`<div id="usage-controls"><div class="usage-controls-row" data-usage-main><form id="usage-period" class="usage-controls-row"><label>${t('기간')} <select id="usage-preset">${[['week',t('최근 7일')],['today',t('오늘')],['month',t('이번 달')],['custom',t('직접 지정')]].map(([k,label])=>usageOption(k,label,'custom')).join('')}</select></label><details data-usage-custom><summary>${t('직접 지정')}</summary><div class="usage-controls-row"><label>${t('시작')} <input id="usage-from" value="${V.esc(q.get('from'))}"></label><label>${t('끝')} <input id="usage-to" value="${V.esc(q.get('to'))}"></label><label>${t('시간대')} <input id="usage-zone" value="${V.esc(q.get('zone'))}"></label></div></details><button type="submit">${t('적용')}</button></form><div id="usage-facets"></div></div><div id="usage-chips" class="usage-controls-row"></div><div id="usage-status" role="status"></div><div id="usage-error" class="error-text" role="alert"></div></div><div id="usage-results"></div>`;
}
function usageTools() {
 const q=state.usageQuery;
 const html=`<label>${t('집계 기준')} <select data-usage-query="by">${['provider','account','model','stage','goal','task'].map(key=>usageOption(key,usageFields[key],q.get('by'))).join('')}</select></label><label>${t('집계 단위')} <select data-usage-query="bucket">${[['hour',t('시간별')],['day',t('일별')],['week',t('주별')]].map(([key,label])=>usageOption(key,label,q.get('bucket'))).join('')}</select></label>`;
 if(!$('page-tools').firstChild||$('page-tools').usageHTML!==html){keepFocus($('page-tools'),()=>{$('page-tools').innerHTML=html;});$('page-tools').usageHTML=html;}
}
function usageChoiceLabel(key,value) {
 if(value==='null')return t('미기록');
 if(key==='project')return state.projects.find(p=>p.id===value)?.name||value;
 if(key==='goal'||key==='task') {
  const [source,goal,id]=value.split('/'),snapshot=sourceViews.get(source),g=snapshot?.goals?.find(g=>g.id===goal);
  const goalName=g?V.goalLabel({...g,project:source},true):goal;
  if(key==='goal')return (state.projects.find(p=>p.id===source)?.name||source)+' · '+goalName;
  const task=(snapshot?.goal_tasks||snapshot?.tasks||[]).find(t=>t.goal===goal&&t.id===id);
  return (state.projects.find(p=>p.id===source)?.name||source)+' · '+goalName+' / '+(task?V.taskLabel(task):id);
 }
 if(key==='stage')return V.stageName(value);
 if(key==='provider')return V.providerName(value);
 if(key==='status')return value==='incomplete'?t('미완료'):V.statusName(value);
 if(key==='request_kind')return {response:t('본 응답'),refresh:t('캐시 갱신'),tried:t('전환 전 시도')}[value]||value;
 return value;
}
function usageFacets(data) {
 const q=state.usageQuery;
 const field=key=>{
  const choices=new Map((data?.facets?.[key]||[]).map(c=>[c.value===null?'null':String(c.value),data.queryKey===usageAPIQuery()?c.count:'—']));
  const selected=q.getAll(key).filter(v=>key!=='project'||v!=='all');
  for(const value of selected)if(!choices.has(value))choices.set(value,0);
  return `<details data-usage-field="${key}"><summary>${V.esc(usageFields[key])}</summary><div class="usage-controls-row">${[...choices].map(([value,count])=>`<label><input type="checkbox" data-usage-filter="${key}" data-usage-value="${V.esc(value)}" value="${V.esc(value)}"${selected.includes(value)?' checked':''}><span data-user>${V.esc(usageChoiceLabel(key,value))}</span> (${count})</label>`).join('')}</div></details>`;
 };
 const primary=['project','provider','account'].map(field).join('');
 const extra=Object.keys(usageFields).filter(k=>!['project','provider','account'].includes(k)).map(field).join('');
 const html=`<div class="usage-controls-row">${primary}<details data-usage-extra><summary>${t('상세 필터')}</summary>${extra}</details></div>`;
 const box=$('usage-facets');if(box.usageHTML!==html){keepFocus(box,()=>box.innerHTML=html);box.usageHTML=html;}
 const chips=Object.keys(usageFields).flatMap(key=>q.getAll(key).filter(value=>key!=='project'||value!=='all').map(value=>`<button type="button" data-usage-remove="${key}" data-value="${V.esc(value)}">${V.esc(usageFields[key])}: <span data-user>${V.esc(usageChoiceLabel(key,value))}</span> · ${t('조건 해제')}</button>`)).join('');
 const period=q.has('period_before')?`<button type="button" data-usage-period-back>${t('기간 되돌리기')}</button>`:'';
 const narrow=usageCanNarrow()?`<button type="button" data-usage-narrow>${t('선택 조건으로 좁히기')}</button>`:'';
 const cycles=(state.usageData?.relations||[]).filter(r=>r.cycle?.start&&r.cycle?.end);
 const windows=(state.usageData?.relations||[]).map(r=>[r.account_key,r.label]);
 const picked=[q.get('window_account'),q.get('window_label')];if(q.has('window_account')&&!windows.some(pair=>JSON.stringify(pair)===JSON.stringify(picked)))windows.push(picked);
 $('usage-chips').innerHTML=chips+period+narrow+(windows.length?`<label>${t('한도 창')} <select data-usage-window>${usageOption('',t('전체'),'')}${windows.map(pair=>usageOption(JSON.stringify(pair),pair.join(' · '),JSON.stringify([q.get('window_account'),q.get('window_label')]))).join('')}</select></label>`:'')+cycles.map(r=>`<button type="button" data-usage-cycle="${V.esc(JSON.stringify([r.cycle.start,r.cycle.end]))}">${t('현재 주기')} · <span data-user>${V.esc(r.account_key+' · '+r.label)}</span></button>`).join('');
}
function usagePaint() {
 usageShell();usageTools();
 const place=usagePlaces.get(addressKey)||usagePlace();if(state.usageData)usagePlaces.delete(addressKey);
 keepFocus($('content'),()=>{
  usageFacets(state.usageData||state.usageOptions);
  const form=$('usage-period'),q=state.usageQuery,period=JSON.stringify(['from','to','zone'].map(k=>q.get(k)));
  if(form.usagePeriod!==period){for(const key of ['from','to','zone'])$('usage-'+key).value=q.get(key);$('usage-preset').value=q.get('period')||'custom';form.usagePeriod=period;}
  const data=state.usageData,names=new Map();
  for(const key of ['goal','task'])for(const value of [...(data?.facets?.[key]||[]).map(c=>c.value),...state.usageQuery.getAll(key),...(data?.by===key?data.rows.map(r=>r.key):[])])if(value!==null)names.set(JSON.stringify([key,value]),usageChoiceLabel(key,value));
  const box=$('usage-results'),html=data?V.usageAnalysis({...data,names},state.usageJudge,usageView()):'';
  if(box.usageHTML!==html){box.innerHTML=html;box.usageHTML=html;}
  V.quotaFill(box);
 },{others:['#usage-preset']});
 restoreUsagePlace(place);
}
async function usageScreen(serial) {
 if(screen!=='usage')return;
 const key=usageAPIQuery(),owner=addressKey;
 if(state.usageRead?.key===key&&state.usageRead.owner===owner&&state.usageRead.serial===serial){state.usageRead.again=true;return state.usageRead.promise;}
 const read={key,owner,serial,again:false},generation=++state.usageGeneration;
 const current=()=>screen==='usage'&&serial===state.serial&&owner===addressKey&&generation===state.usageGeneration&&key===usageAPIQuery();
 state.usageRead=read;
 if(state.usageData?.queryKey!==key){state.usageData=null;state.usageJudge=null;}
 usagePaint();$('usage-status').textContent=t('조회 중');$('usage-error').textContent='';
 read.promise=(async()=>{
  do {
   read.again=false;
   try {
    const [data,scalar]=await Promise.all([get('/api/usage?'+key),get('/api/usage?by=goal').catch(error=>({error}))]);
    if(!current())return;
    state.usageData={...data,queryKey:key};state.usageOptions=state.usageData;state.usageJudge=scalar.judge;usagePaint();$('usage-error').textContent=scalar.error?.message||'';
   }catch(error){if(!current()||error.cancelled)return;$('usage-error').textContent=error.message;}
  }while(read.again&&current()&&!document.hidden);
 })().finally(()=>{if(current())$('usage-status').textContent='';if(state.usageRead===read)state.usageRead=null;});
 return read.promise;
}
function usageMove(q,read=true) {
 read ||= !!state.usageRead;
 address(location.pathname+'?'+q);state.usageQuery=q;
 const serial=++state.serial;
 if(read)usageScreen(serial).catch(fail);else usagePaint();
}
function usageSet(key,values) {
 const q=new URLSearchParams(state.usageQuery);q.delete(key);for(const value of values)q.append(key,value);
 if(key==='project'&&!values.length)q.set('project','all');
 usageMove(q);
}
function usageClear() {
 const q=new URLSearchParams(state.usageQuery);for(const key of Object.keys(usageFields))q.delete(key);
 q.set('project','all');q.delete('pick');usageMove(q);
}
function usagePeriod(from,to) {
 if(!Number.isFinite(Date.parse(from))||!Number.isFinite(Date.parse(to))||Date.parse(from)>=Date.parse(to)){$('usage-error').textContent=t('기간을 확인해 주세요.');return;}
 const q=new URLSearchParams(state.usageQuery);
 q.set('period_before',JSON.stringify([q.get('from'),q.get('to'),q.get('period')||'custom']));q.set('period','custom');q.set('from',from);q.set('to',to);q.delete('pick');usageMove(q);
}
function usageCanNarrow() {
 const key=usageView().selected,data=state.usageData;if(!key||!data)return false;
 if(key.kind==='share')return key.by===data.by&&data.rows.some(r=>r.key===key.key);
 return ['tokens','cache'].includes(key.kind)&&data.series?.some(s=>s.at===key.at);
}
function usageBucketEnd(at) {
 const q=state.usageQuery,zone=q.get('zone'),bucket=q.get('bucket'),start=Date.parse(at);
 if(bucket==='hour') {
  const fmt=new Intl.DateTimeFormat('en-US',{timeZone:zone,year:'numeric',month:'numeric',day:'numeric',hour:'numeric',timeZoneName:'longOffset'}),id=fmt.format(start);
  let low=start,high=start+3600000;
  while(high-low>1){const mid=Math.floor((low+high)/2);if(fmt.format(mid)===id)low=mid;else high=mid;}
  return high;
 }
 const date=new Date(usageDateKey(start,zone)+'T00:00:00Z');date.setUTCDate(date.getUTCDate()+(bucket==='week'?7:1));
 return usageDay(date.toISOString().slice(0,10),zone);
}
function usageNarrow() {
 const key=usageView().selected;if(!usageCanNarrow())return;
 if(key.kind==='share'){usageSet(key.by,[key.key===null?'null':key.key]);return;}
 if(!['tokens','cache'].includes(key.kind))return;
 const from=Math.max(Date.parse(key.at),Date.parse(state.usageQuery.get('from'))),to=Math.min(usageBucketEnd(key.at),Date.parse(state.usageQuery.get('to')));
 usagePeriod(new Date(from).toISOString(),new Date(to).toISOString());
}
function usageChartEvent(event) {
 if(screen!=='usage'||event.defaultPrevented)return;
 const intent=V.usageChartInput(event,$('content'));if(!intent)return;
 const q=new URLSearchParams(state.usageQuery);
 if(intent.toggle){const hidden=new Set(q.getAll('hide'));hidden.has(intent.toggle)?hidden.delete(intent.toggle):hidden.add(intent.toggle);q.delete('hide');for(const key of hidden)q.append('hide',key);}
 else q.set('pick',JSON.stringify(intent.selected));
 usageMove(q,false);
}
document.addEventListener('click',event=>{
 if(screen!=='usage')return;
 const remove=event.target.closest('[data-usage-remove]');
 if(remove){usageSet(remove.dataset.usageRemove,state.usageQuery.getAll(remove.dataset.usageRemove).filter(v=>v!==remove.dataset.value));return;}
 const cycle=event.target.closest('[data-usage-cycle]');if(cycle){usagePeriod(...JSON.parse(cycle.dataset.usageCycle));return;}
 if(event.target.closest('[data-usage-period-back]')){const q=new URLSearchParams(state.usageQuery),[from,to,period]=JSON.parse(q.get('period_before'));q.set('from',from);q.set('to',to);q.set('period',period);q.delete('period_before');usageMove(q);return;}
 if(event.target.closest('[data-usage-narrow]')){usageNarrow();return;}
 usageChartEvent(event);
});
document.addEventListener('keydown',usageChartEvent);
document.addEventListener('change',event=>{
 if(screen!=='usage')return;
 const node=event.target;
 if(node.id==='usage-preset'){$('content').querySelector('[data-usage-custom]').toggleAttribute('open',node.value==='custom');return;}
 if(node.dataset.usageQuery){usageSet(node.dataset.usageQuery,[node.value]);return;}
 if(node.dataset.usageFilter){const key=node.dataset.usageFilter,values=new Set(state.usageQuery.getAll(key).filter(v=>key!=='project'||v!=='all'));node.checked?values.add(node.value):values.delete(node.value);usageSet(key,[...values]);return;}
 if(node.hasAttribute('data-usage-window')){const q=new URLSearchParams(state.usageQuery);q.delete('window_account');q.delete('window_label');if(node.value){const [account,label]=JSON.parse(node.value);q.set('window_account',account);q.set('window_label',label);}usageMove(q);}
});
document.addEventListener('submit',event=>{
 if(screen!=='usage'||event.target.id!=='usage-period')return;
 event.preventDefault();
 const zone=$('usage-zone').value,preset=$('usage-preset').value;
 let range;try{range=preset==='custom'?[$('usage-from').value,$('usage-to').value]:usagePreset(preset,zone);new Intl.DateTimeFormat('en',{timeZone:zone});}
 catch{$('usage-error').textContent=t('기간을 확인해 주세요.');return;}
 const q=new URLSearchParams(state.usageQuery);q.set('zone',zone);
 if(!Number.isFinite(Date.parse(range[0]))||!Number.isFinite(Date.parse(range[1]))||Date.parse(range[0])>=Date.parse(range[1])){$('usage-error').textContent=t('기간을 확인해 주세요.');return;}
 q.set('from',range[0]);q.set('to',range[1]);q.set('period',preset);q.delete('pick');q.delete('period_before');usageMove(q);
});
