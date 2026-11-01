export const decisionVerdict=value=>({waiting:t('대기'),running:t('실행 중'),ok:t('통과'),redirect:t('변경 요청'),error:t('실패'),unrecorded:t('미기록'),answer:t('답변'),human:t('사람 판단 필요')})[value]||t('미확인');
const decisionState=value=>`<span class="decision-status"><i class="dot" aria-hidden="true"></i>${esc(decisionVerdict(value))}</span>`;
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
function decisionLink(item,seq,key) {
 const href='/task/'+encodeURIComponent(item.goal)+'/'+encodeURIComponent(item.task)+'?'+new URLSearchParams({source:item.project,decision:seq});
 return `<a class="mono" data-decision-focus="${esc(key)}" href="${esc(href)}">D${esc(seq)}</a>`;
}
function decisionChat(item,id,key,label,turn='') {
 if(!/^[1-9]\d*$/.test(id||''))return esc(t('대화 없음'));
 return `<a data-decision-focus="${esc(key)}" href="${esc('/design/'+id+'?'+new URLSearchParams({source:item.project}))}">${esc(t(label))}${turn?' · #'+esc(turn):''}</a>`;
}
function decisionRaw(text,key) {
 return `<div class="source-box" data-decision-scroll="${esc(key)}"><button type="button" class="icon-btn source-copy" data-decision-focus="${esc(key)}:copy" aria-label="${esc(t('원문 복사'))}">${icons.copy}</button><pre data-user class="source-text" tabindex="0" data-decision-focus="${esc(key)}">${esc(text)}</pre></div>`;
}
function decisionHuman(item,h,key) {
 const answers=(h.answers||[]).map(a=>`<div class="decision-history"><span>${esc(t('사람 답'))} · ${esc(t('원천 입력'))} #${esc(a.input_id)}${a.source_turn?` · #${esc(a.source_turn)}`:''} · ${decisionTime(a.at,key+':answer:'+a.input_id)}</span><p data-user>${esc(a.body)}</p></div>`).join('')||esc(t('답 미기록'));
 return `<div class="decision-history"><span>${esc(t('사람 질문'))} #${esc(h.seq)} · ${decisionTime(h.at,key+':at')}</span>${decisionRaw(h.body,key+':body')}<p>${decisionChat(item,h.chat_id,key+':chat','관련 대화',h.turn_id)}</p>${answers}</div>`;
}
function decisionAdvice(item,advice,key) {
 return (advice||[]).map(a=>{
  const id=key+':'+a.run_id;
  return `<div class="decision-history">${decisionRun(item,a.run_id,id+':run')} · #${esc(a.request_id)} · ${decisionState(a.status)}<p data-user>${esc(a.instruction||'—')}</p>${a.result?decisionRaw(a.result,id+':result'):''}${decisionTime(a.started_at,id+':start')} · ${decisionTime(a.finished_at,id+':end')}${a.human_question?decisionHuman(item,a.human_question,id+':human'):''}</div>`;
 }).join('')||esc(t('미기록'));
}
function decisionResponses(item) {
 return (item.responses||[]).map(r=>{
  const key=item.seq+':response:'+r.seq;
  return `<div class="decision-history">${decisionLink(item,r.seq,key+':decision')} · ${decisionRun(item,r.run_id,key+':run')} · ${decisionTime(r.at,key+':at')}${r.source_input?' · '+esc(t('원천 입력'))+' #'+esc(r.source_input):''}<dl class="decision-fields">${decisionField('상황',r.situation)+decisionField('고른 것',r.choice)+decisionField('근거',r.reason)}</dl></div>`;
 }).join('')||esc(item.response_status==='unrecorded'?t('미기록'):t('미확인'));
}
function decisionQuestions(item) {
 return (item.questions||[]).map(q=>`<div class="decision-history">#${esc(q.seq)} · ${decisionRun(item,q.run_id,item.seq+':question:'+q.seq+':run')}<dl class="decision-fields">${decisionField('질문',q.question)+decisionField('맥락',q.context)}</dl>${decisionAdvice(item,q.advice,item.seq+':question:'+q.seq)}</div>`).join('')||esc(item.question_status==='unlinked'?t('연결 없음'):t('미확인'));
}
function decisionBody(item) {
 if(item===null)return empty(t('다른 Task의 결정입니다.'));
 if(!item)return empty(t('결정 불러오는 중…'));
 const source=decisionRun(item,item.run_id,item.seq+':run')+' · '+esc(processText(item.attempt,item.round))+(item.lane?' · '+esc(t('lane')):'')+(item.parent_run?' · '+decisionRun(item,item.parent_run,item.seq+':parent'):'')+' · '+decisionTime(item.at,item.seq+':at');
 const linked=item.task_chat && [...(item.advice||[]),...(item.questions||[]).flatMap(q=>q.advice||[])].some(a=>a.human_question?.chat_id===item.task_chat);
 return `<dl class="decision-fields"><dt>${esc(t('원천'))}</dt><dd>${source}</dd>`+
  (item.source_decision?`<dt>${esc(t('원천 결정'))}</dt><dd>${decisionLink(item,item.source_decision,item.seq+':source')}</dd>`:'')+(item.source_input?decisionField('원천 입력','#'+item.source_input,false):'')+
  decisionField('상황',item.situation)+decisionField('고른 것',item.choice)+decisionField('근거',item.reason)+decisionField('경로',(item.paths||[]).join('\n'))+
  `<dt>${esc(t('판정'))}</dt><dd>${decisionState(item.verdict)}${item.advice?.length?decisionAdvice(item,item.advice,item.seq+':advice'):''}</dd>`+
  `<dt>${esc(t('구현자 응답'))}</dt><dd>${item.response_status==='recorded'?esc(t('기록됨')):''}${decisionResponses(item)}</dd>`+
  `<dt>${esc(t('질문'))}</dt><dd>${decisionQuestions(item)}</dd>`+
  (!linked?`<dt>${esc(t('Task 대화'))}</dt><dd>${decisionChat(item,item.task_chat,item.seq+':chat','Task 대화')}</dd>`:'')+'</dl>';
}
function decisionEntry(row,data) {
 const open=data.open.has(row.seq);
 return `<section class="decision-entry"><button type="button" class="decision-head" data-decision-seq="${esc(row.seq)}" data-decision-focus="${esc(row.seq)}:head" aria-expanded="${open}" aria-controls="decision-body-${esc(row.seq)}"><span class="mono">D${esc(row.seq)}</span><span data-user class="clip">${esc(row.situation)}</span><span data-user class="clip">${esc(row.choice)}</span>${decisionState(row.verdict)}</button>${open?`<div id="decision-body-${esc(row.seq)}">${decisionBody(data.items.get(row.seq))}</div>`:''}</section>`;
}
export function decisionTab(data) {
 const pages=Math.max(1,Math.ceil(data.total/50));
 const pageButton=(page,label)=>`<button type="button" class="small-label" data-decision-focus="${page<data.page?'prev':'next'}" data-decision-page="${page}">${esc(t(label))}</button>`;
 const controls=`<div class="decision-tools"><button type="button" class="small-label" data-decision-refresh data-decision-focus="refresh">${esc(t('결정 다시 읽기'))}</button><span role="status">${data.busy?`<span class="icon log-spin" role="img" aria-label="${esc(t('결정 불러오는 중…'))}">${icons.spinner}</span>`:''}${data.at?esc(t('마지막 확인 {0}',stamp(data.at))):''}</span>${data.page>1?pageButton(data.page-1,'이전'):''}<span>${esc(t('{0} / {1} 페이지',data.page,pages))}</span>${data.page<pages?pageButton(data.page+1,'다음'):''}</div>`;
 const error=data.error?`<div role="alert">${esc(t('결정을 불러오지 못했습니다.'))}<details data-decision-fold="error"><summary data-decision-focus="error">${esc(t('원문'))}</summary>${decisionRaw(data.error,'error:body')}</details></div>`:'';
 const rows=data.rows||[],extra=[...data.open].filter(seq=>!rows.some(row=>row.seq===seq)).map(seq=>data.items.get(seq)||{seq,situation:'',choice:'',verdict:'unrecorded'});
 const content=rows.length||extra.length?[...rows,...extra].map(row=>decisionEntry(row,data)).join(''):data.rows?empty(t('결정 기록이 없습니다.')):data.error?'':empty(t('결정 불러오는 중…'));
 return controls+error+content;
}

export function decisionList(data,rows,q,page) {
 const filtered=!!(q||data.goal||data.verdict),pages=Math.max(1,Math.ceil(data.total/50));
 const option=(value,label,selected,user=false)=>`<option value="${esc(value)}"${selected?' selected':''}${user?' data-user':''}>${esc(label)}</option>`;
 const goals=[...new Set([...data.goals,...(data.goal?[data.goal]:[])])];
 const filters=`<div class="decision-tools" data-decision-list><label>Goal <select data-decision-filter="goal" aria-label="${esc(t('결정 Goal 필터'))}">${option('',t('모든 Goal'),!data.goal)}${goals.map(goal=>option(goal,goal,data.goal===goal,true)).join('')}</select></label><label>${esc(t('판정'))} <select data-decision-filter="verdict" aria-label="${esc(t('결정 판정 필터'))}">${option('',t('모든 판정'),!data.verdict)}${['waiting','running','ok','redirect','error','unrecorded'].map(value=>option(value,decisionVerdict(value),data.verdict===value)).join('')}</select></label>${filtered?`<button type="button" class="small-label" data-clear-filter>${esc(t('필터 지우기'))}</button>`:''}<button type="button" class="small-label" data-decisions-refresh>${esc(t('결정 다시 읽기'))}</button><span role="status">${data.busy?`<span class="icon log-spin" role="img" aria-label="${esc(t('결정 불러오는 중…'))}">${icons.spinner}</span>`:''}${data.at?esc(t('마지막 확인 {0}',stamp(data.at))):''}</span></div>`;
 const error=data.error?`<div role="alert">${esc(t('결정을 불러오지 못했습니다.'))}<details><summary>${esc(t('원문'))}</summary>${decisionRaw(data.error,'list:error')}</details></div>`:'';
 const body=rows.map(row=>`<tr tabindex="0" data-decision-row="${esc(row.seq)}" data-decision-task="${esc(data.project+'/'+row.goal+'/'+row.task)}" aria-label="${esc('D'+row.seq+' · '+row.situation+' · '+decisionVerdict(row.verdict))}"><td data-col="seq" class="mono muted">D${esc(row.seq)}</td><td data-col="goal" data-user title="${esc(row.goal_title)}">${esc(row.goal_title||row.goal)}</td><td data-col="task" data-user title="${esc(row.task_title)}">${esc(row.task_title||row.task)}</td><td data-col="situation" data-user>${esc(row.situation)}</td><td data-col="choice" data-user>${esc(row.choice)}</td><td data-col="verdict">${decisionState(row.verdict)}</td><td data-col="at" class="mono muted">${timeTag(row.at)}</td></tr>`).join('');
 const content=rows.length?body:`<tr><td colspan="7">${data.rows?empty(filtered?t('일치하는 결정이 없습니다.'):t('결정 기록이 없습니다.'),filtered?'filter':''):data.error?'':empty(t('결정 불러오는 중…'))}</td></tr>`;
 return filters+error+`<p class="muted decision-list-note">${esc(t('정렬은 현재 페이지 안에만 적용됩니다.'))}</p>`+tableFrame('decisions','decision-list',content,{...data.order,arrow:icons.down})+`<div class="decision-tools"><button type="button" class="small-label" data-decisions-page="${page-1}"${page<=1?' disabled':''}>${esc(t('이전'))}</button><span>${esc(t('{0} / {1} 페이지',page,pages))} · ${esc(t('결정 {0}개',data.total))}</span><button type="button" class="small-label" data-decisions-page="${page+1}"${page>=pages?' disabled':''}>${esc(t('다음'))}</button></div>`;
}
