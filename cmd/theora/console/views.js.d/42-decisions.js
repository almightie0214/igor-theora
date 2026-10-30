export const decisionVerdict=value=>({waiting:t('대기'),running:t('실행 중'),ok:t('통과'),redirect:t('변경 요청'),error:t('실패'),unrecorded:t('미기록')})[value]||t('미확인');
function decisionRun(item,run,key) {
 const href='/task/'+encodeURIComponent(item.goal)+'/'+encodeURIComponent(item.task)+'?'+new URLSearchParams({source:item.project,run});
 return `<a class="mono" data-decision-focus="${esc(key)}" href="${esc(href)}">run ${esc(run)}</a>`;
}
function decisionTime(at,key) {
 return timeTag(at).replace('tabindex="0"',`tabindex="0" data-decision-focus="${esc(key)}"`);
}
function decisionField(label,value,user=true) {
 return `<dt>${esc(t(label))}</dt><dd${user?' data-user':''}>${esc(value||'—')}</dd>`;
}
function decisionBody(item) {
 if(item===null)return empty(t('다른 Task의 결정입니다.'));
 if(!item)return empty(t('결정 불러오는 중…'));
 const source=decisionRun(item,item.run_id,item.seq+':run')+' · '+esc(processText(item.attempt,item.round))+(item.lane?' · '+esc(t('lane')):'')+(item.parent_run?' · '+decisionRun(item,item.parent_run,item.seq+':parent'):'')+' · '+decisionTime(item.at,item.seq+':at');
 const advice=(item.advice||[]).map((a,index)=>`<div class="decision-advice">${decisionRun(item,a.run_id,item.seq+':advice:'+index)} · ${esc(decisionVerdict(a.status))}<p data-user>${esc(a.instruction||a.result||'—')}</p>${decisionTime(a.started_at,item.seq+':start:'+index)} · ${decisionTime(a.finished_at,item.seq+':end:'+index)}</div>`).join('');
 const chat=/^[1-9]\d*$/.test(item.task_chat||'')?`<a data-decision-focus="${esc(item.seq)}:chat" href="${esc('/design/'+item.task_chat+'?'+new URLSearchParams({source:item.project}))}">${esc(t('Task 대화'))}</a>`:esc(t('대화 없음'));
 return `<dl class="decision-fields"><dt>${esc(t('원천'))}</dt><dd>${source}</dd>`+
  decisionField('상황',item.situation)+decisionField('고른 것',item.choice)+decisionField('근거',item.reason)+decisionField('경로',(item.paths||[]).join('\n'))+
  `<dt>${esc(t('판정'))}</dt><dd>${esc(decisionVerdict(item.verdict))}${advice}</dd>`+
  decisionField('구현자 응답',item.response_status==='unrecorded'?t('미기록'):t('미확인'),false)+
  `<dt>${esc(t('대화'))}</dt><dd>${esc(t('연결 없음'))} · ${chat}</dd></dl>`;
}
function decisionEntry(row,data) {
 const open=data.open.has(row.seq);
 return `<section class="decision-entry"><button type="button" class="decision-head" data-decision-seq="${esc(row.seq)}" data-decision-focus="${esc(row.seq)}:head" aria-expanded="${open}" aria-controls="decision-body-${esc(row.seq)}"><span class="mono">D${esc(row.seq)}</span><span data-user class="clip">${esc(row.situation)}</span><span data-user class="clip">${esc(row.choice)}</span><span>${esc(decisionVerdict(row.verdict))}</span></button>${open?`<div id="decision-body-${esc(row.seq)}">${decisionBody(data.items.get(row.seq))}</div>`:''}</section>`;
}
export function decisionTab(data) {
 const pages=Math.max(1,Math.ceil(data.total/50));
 const pageButton=(page,label)=>`<button type="button" class="small-label" data-decision-focus="${page<data.page?'prev':'next'}" data-decision-page="${page}">${esc(t(label))}</button>`;
 const controls=`<div class="decision-tools"><button type="button" class="small-label" data-decision-refresh data-decision-focus="refresh">${esc(t('결정 다시 읽기'))}</button><span role="status">${data.busy?`<span class="icon log-spin" role="img" aria-label="${esc(t('결정 불러오는 중…'))}">${icons.spinner}</span>`:data.at?esc(t('마지막 확인 {0}',stamp(data.at))):''}</span>${data.page>1?pageButton(data.page-1,'이전'):''}<span>${esc(t('{0} / {1} 페이지',data.page,pages))}</span>${data.page<pages?pageButton(data.page+1,'다음'):''}</div>`;
 const error=data.error?`<div role="alert">${esc(t('결정을 불러오지 못했습니다.'))}<details><summary>${esc(t('원문'))}</summary><pre data-user>${esc(data.error)}</pre></details></div>`:'';
 const rows=data.rows||[],extra=[...data.open].filter(seq=>!rows.some(row=>row.seq===seq)).map(seq=>data.items.get(seq)||{seq,situation:'',choice:'',verdict:'unrecorded'});
 const content=rows.length||extra.length?[...rows,...extra].map(row=>decisionEntry(row,data)).join(''):data.rows?empty(t('결정 기록이 없습니다.')):data.error?'':empty(t('결정 불러오는 중…'));
 return controls+error+content;
}
