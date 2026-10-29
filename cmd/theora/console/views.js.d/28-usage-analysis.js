const usageDimensions = {
 project:t('프로젝트'),provider:t('프로바이더'),account:t('계정'),model:t('모델'),stage:t('역할'),goal:'Goal',task:'Task',
 attempt:t('시도'),round:t('회차'),effort:t('추론 강도'),tier:t('서비스 티어'),request_kind:t('요청 종류'),status:t('상태')
};
const usageTokenNames = {
 input:t('전체 입력'),uncached:t('비캐시 입력'),cached:t('캐시 읽기'),output:t('출력'),
 write:t('캐시 쓰기'),write_5m:t('쓰기 5분'),write_1h:t('쓰기 1시간')
};
const usageNumber = value => Number.isFinite(value)?value.toLocaleString(undefined,{maximumFractionDigits:20}):'—';
const usagePercent = value => Number.isFinite(value)?`${(value*100).toFixed(1)}%`:'—';
const usageExactTime = at => dateAt(at)?`<time datetime="${esc(at)}">${esc(at)}</time>`:'—';
function usageChoice(data,key,value) {
 if(value===null)return t('미기록');
 const name=data.names?.get(JSON.stringify([key,value]));if(name)return name;
 if(key==='project')return data.sources?.find(s=>s.id===value)?.name||value;
 if(key==='provider')return providerName(value);
 if(key==='stage')return stageName(value);
 if(key==='status')return value==='incomplete'?t('미완료'):statusName(value);
 if(key==='request_kind')return {response:t('본 응답'),refresh:t('캐시 갱신'),tried:t('전환 전 시도')}[value]||value;
 return value;
}
function usageConditions(data) {
 const conditions=Object.entries(data.filters||{}).map(([key,values])=>`<span data-usage-condition="${esc(key)}">${esc(usageDimensions[key]||key)}: ${values.map(value=>`<span data-user>${esc(usageChoice(data,key,value))}</span>`).join(' / ')}</span>`).join(' · ');
 return `<section class="usage-conditions" aria-label="${t('적용 조건')}"><p>${t('{0} 이상 · {1} 미만 · {2}',usageExactTime(data.from),usageExactTime(data.to),esc(data.zone))}</p><p>${conditions}</p><small>${esc(t('집계 기준: {0}',usageDimensions[data.by]||data.by))}</small></section>`;
}
function usageMeasureText(measure,total) {
 const m=measure||{};
 const confirmed=m.confirmed_n>0?usageNumber(m.confirmed):'—';
 return `${t('기록값 {0} · 확인값 {1}',usageNumber(m.recorded),confirmed)} · ${t('확인 {0}/{1} · 미제공 {2} · 미확인 {3} · 자료 이상 {4}',m.confirmed_n??0,total,m.missing_n??0,m.unknown_n??0,m.invalid_n??0)}`;
}
function usageMeasureValue(measure,total) {
 if(!measure || !total)return '—';
 // A recorded zero without field evidence is not an observed zero (§18.8).
 return measure.recorded===0 && measure.confirmed_n!==total?'—':usageNumber(measure.recorded);
}
const usageRead = (value,text) => `<details class="usage-read"><summary title="${esc(t('정확한 읽기'))}">${value}</summary><p>${text}</p></details>`;
function usageReasons(reasons,key) {
 const names={missing:t('미제공'),unknown:t('제공 여부 미확인'),invalid:t('자료 이상'),zero:key==='hit'?t('입력 분모 없음'):t('직전 입력 분모 없음'),request_kind:t('본 응답 외 요청')};
 return Object.entries(reasons||{}).filter(([reason,count])=>reason && count>0).map(([reason,count])=>`${esc(names[reason]||reason)} ${usageNumber(count)}`).join(' · ');
}
function usageRate(aggregate,key) {
 const c=aggregate.coverage,n=c[key+'_n'],m=c[key+'_m'];
 const value=n>0?aggregate[key]:null;
 const scope=t('계산 가능 {0}/{1}',n,m);
 const basis=key==='hit'?t('히트 분자 {0} / 입력 분모 {1}',usageNumber(aggregate.hit_cached),usageNumber(aggregate.hit_input)):t('요청별 재사용률의 동일 비중 평균');
 const sum=key==='reuse'?t('재사용 비율 합 {0} / 계산 가능 {1}',usageNumber(aggregate.reuse_sum),n):'';
 const text=[esc(scope),esc(basis),esc(sum),usageReasons(c[key+'_reasons'],key)].filter(Boolean).join(' · ');
 return {value,html:usageRead(`${usagePercent(value)} <small>${esc(scope)}</small>`,text)};
}
function usageSummaryAnalysis(total) {
 const count=total.coverage.total;
 const tokens=['input','uncached','output'].map(key=>`<div data-usage-metric="${key}"><dt>${esc(usageTokenNames[key])}</dt><dd>${usageRead(usageMeasureValue(total.tokens[key],count),esc(usageMeasureText(total.tokens[key],count)))}</dd></div>`).join('');
 return `<section aria-label="${t('사용량')}" class="usage-summary"><dl>${tokens}<div data-usage-metric="hit"><dt>${t('캐시 히트')}</dt><dd>${usageRate(total,'hit').html}</dd></div></dl><div class="usage-reuse" data-usage-metric="reuse">${t('평균 재사용')} ${usageRate(total,'reuse').html}</div><small>${t('기록 요청/시도')} ${usageNumber(count)} · ${t('같은 조건의 기록 토큰이며 계정 한도의 작업별 인과 비용이 아닙니다.')}</small></section>`;
}
function usageDetailTable(data) {
 const labels={[data.by]:usageDimensions[data.by]||data.by,...usageTokenNames,hit:t('캐시 히트'),reuse:t('평균 재사용'),requests:t('기록 요청/시도')};
 const cols=Object.keys(labels);
 const def={name:'usage-analysis',orderScope:'page',label:t('상세 사용량'),class:'usage-analysis-table',dom:true,memory:'page',cols,room:data.by,saved:cols.slice(1),sorts:Object.fromEntries(cols.map(key=>[key,'asc'])),
  columns:Object.fromEntries(cols.map(key=>[key,{label:labels[key],min:key===data.by?160:64,width:key===data.by?160:64}]))};
 const rows=data.rows.map(row=>{
  const count=row.coverage.total;
  const name=usageChoice(data,data.by,row.key);
  const cells=Object.keys(usageTokenNames).map(key=>{
   const m=row.tokens[key],value=usageMeasureValue(m,count);
   return numericCell(key,value==='—'?'':m.recorded,usageRead(value,esc(usageMeasureText(m,count))));
  }).join('');
  const rates=['hit','reuse'].map(key=>{const rate=usageRate(row,key);return numericCell(key,rate.value??'',rate.html);}).join('');
  return `<tr data-usage-row="${esc(JSON.stringify([data.by,row.key]))}"><td data-col="${esc(data.by)}" data-sort-value="${esc(name)}"><span data-user class="read-expand" role="button" tabindex="0" aria-expanded="false">${esc(name)}</span></td>${cells}${rates}${numericCell('requests',count,usageNumber(count))}</tr>`;
 }).join('');
 return tableFrame(def,'',rows,{arrow:icons.down});
}
function usageQuotaRow(q,index,now) {
 const key=q.provider;
 const windows=(q.windows||[]).map(w=>{
  const split=w.label.indexOf(' · '),head=split<0?w.label:w.label.slice(0,split),tail=split<0?'':w.label.slice(split+3);
  const label=t(head)+(split<0?'':' · '+(tail==='모델'?t('모델'):tail));
  return {...w,label_text:w.label_text??label};
 });
 const quota={...q,windows};
 const values=windows.length?quotaWindows(quota,now):`<span>${esc(q.credits?.trim()?t('잔액 {0}',q.credits):t('한도 정보 없음'))}</span>`;
 const exact=windows.map(w=>`${esc(w.label_text)} · ${usageNumber(w.used_percent)}% · ${t('리셋 {0}',usageExactTime(w.resets_at))}`).join('<br>');
 const observed=`${t('마지막 확인 {0}',timeTag(q.observed_at,now))} · ${usageExactTime(q.observed_at)}`;
 const failure=q.error?`<p class="error-text" role="alert" data-user>${esc(quotaName(q.error))} · ${usageExactTime(q.error_at)}</p>`:'';
 return `<div class="usage-quota-row" data-usage-account="${esc(key)}"><strong>${esc(t('계정 {0}',index+1))}</strong><div class="quota-use">${values}</div>${usageRead(esc(t('정확한 읽기')),`<span data-user>${esc(key)} · ${esc(q.plan)}</span> · ${observed}<br>${exact}`)}${failure}</div>`;
}
function usageQuotas(data) {
 let body;
 const now=dateAt(data.as_of)?.getTime();
 if(!data.home_available)body=`<p class="error-text" role="alert">${t('계정 한도 자료를 읽지 못했습니다.')}</p>`;
 else {
  body=data.quotas?.length?data.quotas.map((q,index)=>usageQuotaRow(q,index,now)).join(''):`<p>${t('수집된 계정 한도가 없습니다.')}</p>`;
  const history=!data.history_available?t('한도 이력 미지원'):dateAt(data.collected_since)?t('수집 시작 {0}',usageExactTime(data.collected_since)):t('아직 한도 관측을 수집하지 않았습니다.');
  body+=`<small>${history}</small>`;
 }
 return `<section class="usage-quotas"><h3>${t('현재 계정 한도')}</h3><p class="subtext">${t('계정 전체의 최신 관측이며 선택한 Theora 토큰과 범위가 다릅니다.')}</p>${body}</section>`;
}
function usageReadErrors(data) {
 if(!data.partial)return '';
 const errors=(data.errors||[]).map(error=>{
  const source=error.source==='registry'?t('프로젝트 목록'):error.source==='home'?t('계정 한도'):data.sources?.find(s=>s.id===error.source)?.name||error.source;
  return `<li>${esc(t('출처 {0}: {1}',source,error.source==='home'?t('계정 한도 자료를 읽지 못했습니다.'):t('사용량 자료를 읽지 못했습니다.')))}</li>`;
 }).join('');
 return `<aside class="usage-errors" role="alert"><p>${icons.alert}${t('일부 자료를 읽지 못했습니다.')}</p><ul>${errors}</ul></aside>`;
}
// The caller owns queries and lifecycle; rendering never fetches or refreshes quotas.
export function usageAnalysis(data,judge=null,view={}) {
 const available=data.available && data.total;
 const count=available?data.total.coverage.total:0;
 const filtered=Object.keys(data.filters||{}).length>0;
 const content=!available?`<p class="error-text" role="alert">${t('사용량 자료를 읽지 못했습니다.')}</p>`:count?usageSummaryAnalysis(data.total):empty(filtered?t('조건에 맞는 기록이 없습니다.'):t('기록된 요청이 없습니다.'),filtered?'filter':'');
 const detail=available && count?`<section class="usage-detail"><h3>${t('상세 사용량')}</h3>${usageDetailTable(data)}</section>`:'';
 const jev=judge?`<section class="usage-jev"><p class="subtext">${t('선택 조건은 Jev에 적용되지 않습니다. 시작 프로젝트의 UTC 오늘·이번 달·전체입니다.')}</p>${judgeUsage(judge)}</section>`:'';
 return `<div class="usage-analysis"><p class="subtext">${t('응답 기록 기준')} · ${usageExactTime(data.as_of)}</p>${usageConditions(data)}${usageReadErrors(data)}${content}${usageQuotas(data)}${usageCharts(data,view)}${detail}${jev}</div>`;
}
