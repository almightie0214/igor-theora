const usageChartKey = value => JSON.stringify(value);
function usageIntervalReason(reason) {
 const names={unobserved:t('관측 없음'),start_unknown:t('주기 시작 미확인'),reset_unknown:t('리셋 미확인'),reset_expired:t('리셋 지남'),reset_boundary:t('리셋 경계'),observation_error:t('관측 오류'),disappeared:t('창 소멸'),same_at:t('동일 시각'),decrease:t('사용률 하락'),partial_period:t('부분 기간'),invalid_percent:t('사용률 자료 이상'),partial_sources:t('출처 일부 누락'),token_scope_unknown:t('토큰 범위 미확인'),tokens_unconfirmed:t('토큰 미확인'),zero_tokens:t('선택 토큰 없음')};
 return names[reason]||reason;
}
function usageChartMark(key,label,shape,selected) {
 const id=usageChartKey(key);
 return `<g data-usage-pick="${esc(id)}" role="button" tabindex="0" aria-pressed="${id===usageChartKey(selected)}" aria-label="${esc(label)}">${shape}</g>`;
}
function usageChartReads(items,selected) {
 const buttons=items.map(({key,label})=>`<li><button type="button" data-usage-pick="${esc(usageChartKey(key))}" aria-pressed="${usageChartKey(key)===usageChartKey(selected)}">${esc(label)}</button></li>`).join('');
 return `<details class="usage-chart-reads"><summary>${t('정확한 읽기')}</summary><ul>${buttons}</ul></details>`;
}
function usageChartMarks(items,selected) {
 return items.map(item=>usageChartMark(item.key,item.label,item.shape,selected)).join('');
}
function usageChartSVG(label,body,xLabel,yLabel,max=1) {
 return `<div class="usage-chart-scroll"><svg class="usage-chart" viewBox="0 0 640 196" role="group" aria-label="${esc(label)}"><path class="usage-axis" d="M40 20V164H616"/><text x="4" y="20">${esc(usageNumber(max))}</text><text x="20" y="164">0</text>${body}<text x="40" y="188">${esc(xLabel)}</text><text x="40" y="12">${esc(yLabel)}</text></svg></div>`;
}
const usageChartY = (value,max) => 164-136*value/(max||1);
function usageChartTokens(aggregate) {
 const count=aggregate.coverage.total;
 return Object.keys(usageTokenNames).map(key=>`<p>${esc(usageTokenNames[key])}: ${esc(usageMeasureText(aggregate.tokens[key],count))}</p>`).join('');
}
function usageChartAggregate(aggregate) {
 return usageChartTokens(aggregate)+`<div>${t('캐시 히트')} ${usageRate(aggregate,'hit').html}</div><div>${t('평균 재사용')} ${usageRate(aggregate,'reuse').html}</div>`;
}
function usageTimeAxis(data) {
 const from=Date.parse(data.from),to=Date.parse(data.to);
 return at=>40+576*(Date.parse(at)-from)/(to-from);
}
function usageChartLegend(items) {
 return `<div class="usage-chart-legend">${items.map(([cls,label])=>`<span><svg viewBox="0 0 16 16" aria-hidden="true"><rect class="${cls}" x="2" y="2" width="12" height="12"/></svg>${esc(label)}</span>`).join('')}</div>`;
}
function usageTokenChart(data,selected) {
 const series=data.series||[],x=usageTimeAxis(data);
 const max=series.reduce((n,s)=>Math.max(n,s.tokens.input.recorded,s.tokens.output.recorded),1);
 const items=series.map(s=>{
  const pos=x(Date.parse(s.at)<Date.parse(data.from)?data.from:s.at),input=s.tokens.input,output=s.tokens.output;
  const known=s.hit_input||0,cached=s.hit_cached||0,uncached=known-cached;
  const rect=(offset,value,bottom,cls)=>value>0?`<rect class="${cls}" x="${pos+offset}" y="${usageChartY(bottom+value,max)}" width="8" height="${136*value/max}"/>`:'';
  const shapes=rect(-10,uncached,0,'usage-uncached')+rect(-10,cached,uncached,'usage-cached')+rect(-10,Math.max(0,input.recorded-known),known,'usage-unknown')+rect(2,output.confirmed,0,'usage-output')+rect(2,Math.max(0,output.recorded-output.confirmed),output.confirmed,'usage-unknown');
  const label=`${t('버킷 시작 {0}',s.at)} · ${t('기록 토큰')} ${usageMeasureValue(input,s.coverage.total)} / ${usageMeasureValue(output,s.coverage.total)}`;
  return {key:{kind:'tokens',at:s.at},label,shape:shapes+`<circle class="usage-marker" cx="${pos}" cy="164" r="4"/>`};
 });
 return `<section data-usage-chart="tokens"><h3>${t('사용 추이')}</h3><p class="subtext">${t('확인된 입력 구성 · 미확인 기록은 상세에서 읽습니다.')}</p>${usageChartLegend([['usage-uncached',t('비캐시 입력')],['usage-cached',t('캐시 읽기')],['usage-output',t('출력')],['usage-unknown',t('기록 토큰')]])}${usageChartSVG(t('기록 토큰'),usageChartMarks(items,selected),t('시간축'),t('기록 토큰'),max)}${usageChartPeriod(data)}${usageChartReads(items,selected)}</section>`;
}
function usageChartPeriod(data) {
 return `<p class="subtext">${usageExactTime(data.from)} – ${usageExactTime(data.to)} · ${esc(data.zone)}</p>`;
}
function usageShareChart(data,selected) {
 const rows=data.rows||[],values=rows.map(r=>r.tokens.input_output?.recorded??r.tokens.input.recorded+r.tokens.output.recorded);
 const sum=values.every(value=>Number.isFinite(value)&&value>=0)?values.reduce((n,value)=>n+value,0):null;
 const height=Math.max(40,rows.length*36);
 const items=rows.map((row,index)=>{
  const label=usageChoice(data,data.by,row.key),value=values[index],y=index*36+24;
  const text=usageMeasureValue(row.tokens.input_output||{recorded:value,confirmed_n:0},row.coverage.total);
  const rate=sum>0&&text!=='—'?value/sum:null;
  const shape=`<text data-user x="4" y="${y}">${esc(String(label).length>32?String(label).slice(0,32)+'…':label)}</text><rect class="usage-unknown" x="300" y="${y-16}" width="${rate===null?0:rate*300}" height="20"/><text x="304" y="${y}">${text} · ${usagePercent(rate)}</text>`;
  return {key:{kind:'share',by:data.by,key:row.key},label:`${label} · ${t('기록 토큰')} ${text} / ${usageNumber(sum)} · ${t('비중')} ${usagePercent(rate)}`,shape};
 });
 return `<section data-usage-chart="share"><h3>${t('비중')}</h3><p class="subtext">${esc(t('집계 기준: {0}',usageDimensions[data.by]||data.by))} · ${t('기록 토큰')} · ${t('전체 입력')} + ${t('출력')}</p><div class="usage-chart-scroll"><svg class="usage-chart usage-share" viewBox="0 0 640 ${height}" role="group" aria-label="${t('비중')}">${usageChartMarks(items,selected)}</svg></div>${usageChartReads(items,selected)}</section>`;
}
function usageCacheChart(data,view) {
 const hidden=view.hiddenRates||[],x=usageTimeAxis(data);
 const buttons=['hit','reuse'].map(key=>`<button type="button" class="small-label" data-usage-rate="${key}" aria-pressed="${!hidden.includes(key)}">${key==='hit'?t('캐시 히트'):t('평균 재사용')}</button>`).join('');
 const items=(data.series||[]).flatMap(s=>['hit','reuse'].flatMap(key=>{
  if(hidden.includes(key)||!s.coverage[key+'_n']||!Number.isFinite(s[key]))return [];
  const pos=x(Date.parse(s.at)<Date.parse(data.from)?data.from:s.at),y=usageChartY(s[key],1),name=key==='hit'?t('캐시 히트'):t('평균 재사용');
  const label=`${s.at} · ${name} ${usagePercent(s[key])} · ${t('계산 가능 {0}/{1}',s.coverage[key+'_n'],s.coverage[key+'_m'])}`;
  const shape=key==='hit'?`<circle class="usage-hit" cx="${pos}" cy="${y}" r="5"/>`:`<rect class="usage-reuse-point" x="${pos-5}" y="${y-5}" width="10" height="10"/>`;
  return [{key:{kind:'cache',at:s.at,metric:key},label,shape}];
 }));
 return `<section data-usage-chart="cache"><h3>${t('캐시 추이')}</h3><div class="usage-chart-tools">${buttons}</div>${usageChartLegend([['usage-hit',t('캐시 히트')],['usage-reuse-point',t('평균 재사용')]])}${usageChartSVG(t('캐시 추이'),usageChartMarks(items,view.selected),t('시간축'),t('비율 (%)'),100)}${usageChartPeriod(data)}${usageChartReads(items,view.selected)}</section>`;
}
function usageRelationTitle(data,r) {
 const accounts=[...new Set([...(data.quotas||[]).map(q=>q.provider),...(data.relations||[]).map(item=>item.account_key)])];
 return t('계정 {0} · {1}',accounts.indexOf(r.account_key)+1,r.label);
}
function usageQuotaChart(data,r,selected) {
 const x=usageTimeAxis(data),inside=at=>Date.parse(at)>=Date.parse(data.from)&&Date.parse(at)<Date.parse(data.to);
 const observations=(data.observations||[]).filter(o=>o.account_key===r.account_key);
 const points=observations.flatMap(o=>(o.windows||[]).filter(w=>w.label===r.label).map(w=>({at:o.at,seq:o.seq,used:w.used_percent})));
 const max=points.reduce((n,p)=>Number.isFinite(p.used)?Math.max(n,p.used):n,100);
 const lines=r.intervals.filter(i=>i.delta!==null&&inside(i.from)&&inside(i.to)).map(i=>`<path class="usage-quota-line" data-usage-segment="${esc(usageChartKey([r.account_key,r.label,i.from_seq,i.to_seq]))}" d="M${x(i.from)} ${usageChartY(i.from_used,max)}L${x(i.to)} ${usageChartY(i.to_used,max)}"/>`).join('');
 const items=points.filter(p=>inside(p.at)&&Number.isFinite(p.used)&&p.used>=0).map(p=>({key:{kind:'quota',account:r.account_key,label:r.label,seq:p.seq},label:`${usageRelationTitle(data,r)} · ${p.at} · ${usageNumber(p.used)}%`,shape:`<circle class="usage-marker" cx="${x(p.at)}" cy="${usageChartY(p.used,max)}" r="5"/>`}));
 const title=usageRelationTitle(data,r),cycle=r.cycle||{};
 return `<section data-usage-chart="quota" data-usage-window="${esc(usageChartKey([r.account_key,r.label]))}"><h3 data-user>${esc(title)}</h3><p class="subtext">${esc(usageIntervalReason(cycle.reason))} · ${usageExactTime(cycle.start)} – ${usageExactTime(cycle.end)}</p>${usageChartSVG(title,lines+usageChartMarks(items,selected),t('시간축'),t('계정 전체 사용률 (%)'),max)}${usageChartPeriod(data)}${usageChartReads(items,selected)}</section>`;
}
function usageRelationKey(r,i) {
 return {kind:'relation',account:r.account_key,label:r.label,from_seq:i.from_seq,to_seq:i.to_seq};
}
function usageRelationChart(data,r,selected) {
 const valid=r.intervals.filter(i=>i.delta!==null&&['','zero_tokens'].includes(i.reason));
 const maxX=valid.reduce((n,i)=>Math.max(n,i.tokens.input_output.confirmed),1),maxY=valid.reduce((n,i)=>Math.max(n,i.delta),1);
 const items=valid.map(i=>({key:usageRelationKey(r,i),label:`${usageRelationTitle(data,r)} · ${i.from} – ${i.to} · ${usageNumber(i.tokens.input_output.confirmed)} · ${usageNumber(i.delta)}%p`,shape:`<circle class="usage-marker" cx="${40+576*i.tokens.input_output.confirmed/maxX}" cy="${usageChartY(i.delta,maxY)}" r="5"/>`}));
 const excluded=r.intervals.filter(i=>!valid.includes(i)).map(i=>`<li><button type="button" data-usage-pick="${esc(usageChartKey(usageRelationKey(r,i)))}">${usageExactTime(i.from)} – ${usageExactTime(i.to)} · ${esc(usageIntervalReason(i.reason))}</button></li>`).join('');
 const summary=t('구간 {0}/{1} · 합계 {2}%p / {3} 토큰 · 비율 {4}',r.interval_n,r.interval_m,usageNumber(r.delta_sum),usageNumber(r.tokens_sum),usageNumber(r.ratio));
 return `<section data-usage-chart="relation" data-usage-window="${esc(usageChartKey([r.account_key,r.label]))}"><h3>${t('소모 관계')} · <span data-user>${esc(usageRelationTitle(data,r))}</span></h3><p>${esc(summary)}</p><p class="subtext">${t('선택된 Theora 입력+출력')} (0 – ${usageNumber(maxX)}) · ${t('같은 구간의 관측이며 작업별 인과 비용이 아닙니다.')}</p>${usageChartSVG(t('소모 관계'),usageChartMarks(items,selected),t('선택된 Theora 입력+출력'),t('계정 전체 한도 변화 (%p)'),maxY)}${usageChartReads(items,selected)}<ul class="usage-excluded">${excluded}</ul></section>`;
}
function usageSelectionDetail(data,key) {
 if(!key)return '';
 let body='';
 if(['tokens','cache'].includes(key.kind)) {
  const item=data.series?.find(s=>s.at===key.at);
  if(item)body=`<p>${esc(t('버킷 시작 {0}',item.at))} · ${esc(data.zone)}</p>${usageChartPeriod(data)}${usageChartAggregate(item)}`;
 } else if(key.kind==='share') {
  const item=key.by===data.by&&data.rows?.find(r=>r.key===key.key);
  if(item)body=`<p data-user>${esc(usageChoice(data,data.by,item.key))}</p>${usageChartPeriod(data)}${usageChartAggregate(item)}`;
 } else {
  const r=data.relations?.find(r=>r.account_key===key.account&&r.label===key.label);
  if(r)body=usageQuotaDetail(data,r,key);
 }
 return body?`<section class="usage-selection" aria-live="polite"><h3>${t('선택 상세')}</h3><p>${t('원본 키')} <code data-user>${esc(usageChartKey(key))}</code></p>${body}</section>`:'';
}
function usageQuotaDetail(data,r,key) {
 const title=`<p data-user>${esc(usageRelationTitle(data,r))}</p><p>${esc(t('적용 모델: {0}',r.model_scope||t('전체')))}</p>`;
 if(key.kind==='quota') {
  const o=data.observations?.find(o=>o.account_key===key.account&&o.seq===key.seq),w=o?.windows?.find(w=>w.label===key.label);
  return w?title+`<p>${usageExactTime(o.at)} · ${usageNumber(w.used_percent)}% · ${t('리셋 {0}',usageExactTime(w.resets_at))}</p>`:'';
 }
 const i=r.intervals.find(i=>i.from_seq===key.from_seq&&i.to_seq===key.to_seq);
 if(!i)return '';
 return title+`<p>${t('구간 ({0}, {1}]',usageExactTime(i.from),usageExactTime(i.to))} · ${esc(t('두 관측 사이 {0}초',usageNumber(i.seconds)))}</p><p>${usageNumber(i.from_used)}% – ${usageNumber(i.to_used)}% · ${usageNumber(i.delta)}%p · ${esc(usageIntervalReason(i.reason))}</p><p>${t('리셋 {0}',usageExactTime(i.from_reset))} – ${usageExactTime(i.to_reset)}</p><p>${t('선택된 Theora 입력+출력')}: ${esc(usageMeasureText(i.tokens.input_output,i.coverage.total))}</p>${usageChartTokens(i)}<p>${t('비율')}: ${usageNumber(i.ratio)} %p / ${t('토큰')}</p><p>${t('같은 구간의 관측이며 작업별 인과 비용이 아닙니다.')}</p>`;
}
// Query, history and focus restoration belong to the screen, not this renderer (§18.8).
export function usageCharts(data,view={}) {
 const available=data.available&&data.total,relations=data.home_available&&data.history_available?data.relations||[]:[];
 const tokens=available&&(data.series?.length||data.rows?.length);
 const timeline=tokens?usageTokenChart(data,view.selected):`<p>${t('그래프에 표시할 자료가 없습니다.')}</p>`;
 const quotaCharts=relations.map(r=>usageQuotaChart(data,r,view.selected)).join('');
 const analysis=(tokens?usageShareChart(data,view.selected)+usageCacheChart(data,view):'')+relations.map(r=>usageRelationChart(data,r,view.selected)).join('');
 return `<section class="usage-charts"><p class="subtext">${t('확인된 관측 구간만 연결하며 마지막 관측 이후는 연장하지 않습니다.')}</p><div class="usage-chart-grid"><div class="usage-chart-column">${timeline}${quotaCharts}</div><div class="usage-chart-column">${analysis}</div></div>${usageSelectionDetail(data,view.selected)}</section>`;
}
// Returns original keys (including null) so displayed names never become query identities.
export function usageChartInput(event,root) {
 if(event.isComposing||event.altKey||event.ctrlKey||event.metaKey)return null;
 let node=event.target.closest?.('[data-usage-pick],[data-usage-rate]');
 if(!node||!root.contains(node))return null;
 const key=event.key;
 if(key&& !['Enter',' ','ArrowLeft','ArrowRight','ArrowUp','ArrowDown','Home','End'].includes(key))return null;
 if(key&& !['Enter',' '].includes(key)&&!node.dataset.usagePick)return null;
 if(key)event.preventDefault();
 if(key&& !['Enter',' '].includes(key)) {
  const chart=node.closest('svg')||node.closest('ul'),items=[...chart.querySelectorAll('[data-usage-pick]')];
  const index=items.indexOf(node),back=['ArrowLeft','ArrowUp'].includes(key);
  node=items[key==='Home'?0:key==='End'?items.length-1:(index+(back?-1:1)+items.length)%items.length];
  node.focus();
 }
 return node.dataset.usageRate?{toggle:node.dataset.usageRate}:{selected:JSON.parse(node.dataset.usagePick)};
}
