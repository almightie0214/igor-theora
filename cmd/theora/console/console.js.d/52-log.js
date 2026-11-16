async function loadLog() {
 if(!state.selected)return;
 bindLogFollow();
 if(state.logBusy){state.logDirty=true;return;}
 state.logBusy=true;state.logDirty=false;
 const serial=state.logSerial,key=state.selected,raw=$('raw').getAttribute('aria-pressed')==='true';
 const box=$('detail-log');
 try {
  if(raw) {
   const response={text:()=>get(taskReadPath('/log/',key),'text')};
   const text=await response.text();if(serial!==state.logSerial||$('raw').getAttribute('aria-pressed')!=='true')return;
   const top=box.scrollTop,bottom=box.scrollHeight-top-box.clientHeight<40;
   const lines=text.split('\n').length, previous=Number(box.dataset.lines||0), added=previous?Math.max(0,lines-previous):0;
   box.dataset.lines=String(lines);
   box.textContent=text;box.classList.add('raw');box.scrollTop=bottom?box.scrollHeight:top;
   noteLog(bottom,added);
  } else {
   const runs=await get(taskReadPath('/api/log/',key)+'&after='+state.after);
   if(serial!==state.logSerial||$('raw').getAttribute('aria-pressed')==='true')return;
   const top=box.scrollTop,bottom=box.scrollHeight-top-box.clientHeight<40;
   const before=box.querySelectorAll('.event').length;
   box.classList.remove('raw');
   for(const run of runs) {
    let section=$('log-run-'+run.run);
    if(!section){section=document.createElement('section');section.id='log-run-'+run.run;section.innerHTML='<div class="run-heading"></div>';box.insertBefore(section,$('log-pending-inputs'));}
    state.after=Math.max(state.after,drawLogRun(section,run,key));
   }
   if(!runs.length&&!box.children.length)box.innerHTML=V.empty(t('아직 로그가 없습니다.'));
   const added=box.querySelectorAll('.event').length-before;
   box.scrollTop=bottom?box.scrollHeight:top;
   noteLog(bottom,added);
   paintPendingInputs();
   focusTaskRun(box);
  }
 }catch(error){if(serial===state.logSerial)fail(error);}finally{if(serial===state.logSerial){state.logBusy=false;if(state.logDirty)loadLog();}}
}
function paintPendingInputs() {
 const box=$('detail-log');if(!box||box.classList.contains('raw'))return;
 const inputs=state.task?.pending_inputs||[],top=box.scrollTop,bottom=!box.hidden&&box.scrollHeight-top-box.clientHeight<40;
 let section=$('log-pending-inputs'),added=0;
 if(!section&&!inputs.length)return;
 if(!section){
  box.querySelector('.empty')?.remove();
  section=document.createElement('section');section.id='log-pending-inputs';
  section.innerHTML='<div class="run-heading">'+V.esc(t('전달 대기'))+'</div>';box.append(section);sizeRunHead(section);
 }
 const ids=new Set(inputs.map(input=>String(input.id)));
 for(const line of section.querySelectorAll('.event'))if(!ids.has(line.dataset.input)){
  if(line.contains(document.activeElement)){box.tabIndex=-1;box.focus({preventScroll:true});}
  line.remove();
 }
 for(const input of inputs){
  let line=section.querySelector('[data-input="'+input.id+'"]');
  if(line||input.body===undefined)continue;
  const kind=t(input.kind==='human_answer'?'사람 답':input.kind==='tell'?'지시':'입력');
  const question=input.kind==='human_answer'&&input.question?' · '+t('질문')+' #'+input.question:'';
  const text=t('입력')+' '+input.id+' · '+kind+question+' · '+V.stamp(input.at);
  line=drawLogRow(section,{kind:'task_input',label:t('입력'),at:input.at,text,more:true,inputBody:input.body||''},false,state.selected);
  line.dataset.input=String(input.id);added++;
  const next=[...section.querySelectorAll('.event')].find(row=>Number(row.dataset.input)>input.id);
  if(next)section.insertBefore(line,next);
 }
 if(!inputs.length)section.remove();
 if(!box.hidden)box.scrollTop=bottom?box.scrollHeight:top;
 noteLog(bottom,added);
}
function drawLogRun(section,run,key) {
 section.classList.toggle('run-open',!!run.open);
 section.modelData ||= {request:null,responseModel:'',effort:'',pending:null};
 section.logRun=run;paintRunHeading(section);
 let after=0;
 section.eventSeqs ||= new Set();
 for(const e of run.events){if(!section.eventSeqs.has(e.seq)){appendLogEvent(section,e,run.open,key);section.eventSeqs.add(e.seq);}after=Math.max(after,e.seq);}
 if(!run.open){flushModel(section,key);section.querySelector(':scope>.event-waiting')?.remove();}
 else ensureWaiting(section);
 if(!run.open)for(const line of section.querySelectorAll(':scope>.event[data-kind="tool_call"]'))if(!line.dataset.paired)line.querySelector('.event-result').textContent='—';
 for(const gate of run.gates||[]) {
  let nested=$('log-run-'+gate.run);
  if(!nested){nested=document.createElement('section');nested.className='run-nested';nested.id='log-run-'+gate.run;nested.innerHTML='<div class="run-nested-heading"></div>';section.append(nested);}
  after=Math.max(after,drawLogRun(nested,gate,key));
 }
 return after;
}
function logPair(section,e) {
 const lines=[...section.querySelectorAll(':scope>.event')];
 if(e.kind==='tool_result') {
  if(e.call)return lines.find(line=>line.dataset.kind==='tool_call'&&line.dataset.call===e.call&&!line.dataset.paired);
  const previous=lines.at(-1);
  if(previous?.dataset.kind==='tool_call'&&!previous.dataset.call&&!previous.dataset.paired)return previous;
 }
 return null;
}
function paintRunHeading(section) {
 const data=section.modelData,run=section.logRun;
 const meta=V.runMeta(run.header);
 section.firstChild.innerHTML='<span class="run-role">'+V.esc(meta.role)+'</span>';
 if(run.model){const model=document.createElement('span');model.className='run-model';model.setAttribute('data-user','');model.textContent=' · '+run.model+(data.effort?' · '+data.effort:'');section.firstChild.append(model);}
 if(meta.extra){const extra=document.createElement('span');extra.className='run-extra muted';extra.textContent=meta.extra;section.firstChild.append(extra);}
 if(meta.round){const round=document.createElement('span');round.className='run-round muted';round.textContent=meta.round;section.firstChild.append(round);}
 sizeRunHead(section);
}
// The sticky band uses the measured heading height so an expanded line sits under wrapped text, not over it (§18.6).
function measureRunHead(head) {
 if(!head?.isConnected)return;
 const height=head.getBoundingClientRect().height, section=head.parentElement;
 if(section&&Number.isFinite(height)&&height>0)section.style.setProperty('--run-head',Math.round(height)+'px');
}
function pruneRunHeads() {
 for(const head of runHeads)if(!head.isConnected){runHeadWatch?.unobserve?.(head);runHeads.delete(head);}
}
function sizeRunHead(section) {
 const head=section?.firstChild;
 if(!head?.classList?.contains('run-heading'))return;
 pruneRunHeads();
 measureRunHead(head);
 if(runHeadWatch && !runHeads.has(head)){runHeadWatch.observe(head);runHeads.add(head);}
}
function modelRow(section,pending,key,text) {
 const line=drawLogRow(section,{kind:'model_response',label:pending.refresh?'캐시 갱신':'모델',at:pending.at,text,more:true,seq:pending.seq},false,key);
 addEventUsage(line,pending);
}
function flushModel(section,key) {
 const pending=section.modelData.pending;
 if(!pending)return;
 modelRow(section,pending,key,t('(호출 {0}개)',pending.calls));
 section.modelData.pending=null;
}
function addEventUsage(line,pending) {
 const usage=document.createElement('span');usage.className='event-usage';usage.textContent=pending.usage;usage.title=pending.usage_title||'';
 line.logData.usageTitle=pending.usage_title||'';
 line.querySelector('.event-end').append(usage);
}
function appendModelEvent(section,e,open,key) {
 const data=section.modelData;
 if(e.refresh) {
  if(e.kind==='model_request'){data.refreshRequest={at:e.at};return;}
  const seconds=data.refreshRequest?Math.max(0,Math.round((Date.parse(e.at)-Date.parse(data.refreshRequest.at))/1000)):null;
  modelRow(section,{...e,usage:e.usage+(seconds==null?'':' · '+t('{0}초',seconds))},key,'');
  data.refreshRequest=null;
  return;
 }
 if(e.kind==='model_request') {
  if(e.inputs?.length)drawLogRow(section,{...e,more:true},false,key);
  data.request={at:e.at};data.effort=e.effort||'';
  paintRunHeading(section);
  section.querySelector(':scope>.event-waiting')?.remove();
  if(open)ensureWaiting(section);
  return;
 }
 flushModel(section,key);
 section.querySelector(':scope>.event-waiting')?.remove();
 if(data.responseModel&&data.responseModel!==e.model)drawLogRow(section,{kind:'model_response',label:'모델 전환',at:e.at,text:data.responseModel+' · '+e.model},false,key);
 data.responseModel=e.model;
 if(e.served?.length){
  const line=drawLogRow(section,{kind:'model_response',label:t('응답 모델'),at:e.at,text:e.requested_model+' · '+e.served.join(', ')},false,key);
  line.querySelector('.event-text').setAttribute('data-user','');
 }
 const seconds=data.request?Math.max(0,Math.round((Date.parse(e.at)-Date.parse(data.request.at))/1000)):null;
 const pending={seq:e.seq,at:e.at,calls:e.calls,usage:e.usage+(seconds==null?'':' · '+t('{0}초',seconds)),usage_title:e.usage_title};
 data.request=null;
 if(e.message||e.calls===0)modelRow(section,pending,key,e.message||t('(빈 응답)'));
 else data.pending=pending;
}
function appendLogCommentary(section,e) {
 section.commentary ||= new Map();
 const key=`${e.request}:${e.attempt}:${e.item}`;
 let item=section.commentary.get(key);
 if(e.op==='reset'){item?.node.remove();section.commentary.delete(key);return;}
 if(!item) {
  const node=document.createElement('div');node.className='log-commentary';
  item={node,text:'',truncated:false};section.commentary.set(key,item);
  const next=section.querySelector(':scope>.event-waiting')||section.querySelector(':scope>.run-nested');section.insertBefore(node,next);
 }
 if(e.op==='append')item.text+=e.text||'';
 if(e.op==='begin')item.text=e.text||'';
 if(e.op==='truncated')item.truncated=true;
 item.node.textContent=item.text.trimEnd()+(item.truncated?'\n'+t('미리보기 한도 도달'):'');
}
function appendLogEvent(section,e,open,key) {
 if(e.kind==='note'&&e.design_stream==='commentary'){appendLogCommentary(section,e);return;}
 if(e.kind==='note'&&e.design_stream===true)return;
 if(e.kind==='model_request'||e.kind==='model_response'){appendModelEvent(section,e,open,key);return;}
 const pair=logPair(section,e);
 if(pair) {
  pair.dataset.paired=String(e.seq);pair.logData.result=e;
  const result=pair.querySelector('.event-result');result.textContent=e.result;result.dataset.tone=e.tone;
  if(e.tone==='error')pair.querySelector('.kind-chip').className='kind-chip kind-error';
  if(pair.getAttribute('aria-expanded')==='true')showEventBody(pair);
  return;
 }
 const line=drawLogRow(section,e,open,key);
 if(e.kind==='tool_call'&&section.modelData.pending){
  const pending=section.modelData.pending;addEventUsage(line,pending);section.modelData.pending=null;
 }
}
function logEventText(e) {
 if(e.path!=null&&e.added!=null){
  const removed=e.removed==null?'':' <span class="diff-del mono">−'+V.esc(e.removed)+'</span>';
  const action=e.label==='write_file'?t('쓰기'):t('수정');
  return V.esc(action)+' · <span class="mono">'+V.esc(e.path)+'</span> · <span class="diff-add mono">+'+V.esc(e.added)+'</span>'+removed;
 }
 return logSentence(e);
}
function commandResult(e) {
 if(e.kind!=='tool_result')return null;
 const match=String(e.text||'').match(/^(.*) · (exit -?\d+(?: · .*)?)$/);
 if(!match||!match[1])return null;
 return {command:match[1],result:match[2]};
}
function logSentence(e) {
 const command=commandResult(e);
 if(command)return V.esc(t('명령'))+' · <span class="mono">'+V.esc(command.command)+'</span>';
 const names={read_output:t('출력'),diff:t('비교'),skill:t('스킬'),read_file:t('읽기'),list_dir:t('목록'),search:t('검색'),delete_file:t('삭제'),run:t('명령'),submit:t('제출')};
 const action=names[e.label]||'';
 const mono=['read_file','list_dir','search','delete_file','run','read_output','diff','skill'].includes(e.label);
 const body=mono?'<span class="mono">'+V.esc(e.text||'')+'</span>':V.esc(e.text||'');
 return action&&e.text?V.esc(action)+' · '+body:body||V.esc(action);
}
function drawLogRow(section,e,open,key) {
 const line=document.createElement('div');line.className='event';line.dataset.kind=e.kind;line.dataset.at=e.at;
 if(e.kind==='tool_call')line.setAttribute('data-call',e.call||'');
 line.logData={key,call:e.kind==='tool_call'?e:null,result:e.kind==='tool_result'?e:null,response:!['tool_call','tool_result'].includes(e.kind)?e:null,bodies:new Map(),pending:new Map()};
 const command=commandResult(e),waiting=command?command.result:(e.kind==='tool_call'?(open?t('실행 중…'):'—'):'');
 line.innerHTML=`<div class="event-line"><time title="${V.esc(V.stamp(e.at))}">${e.more?`<span class="event-arrow chevron folded">${V.icons.down}</span>`:''}${V.clock(e.at)}</time>`+V.eventChip(e)+'<span class="event-text">'+logEventText(e)+'</span><span class="event-end"><span class="event-result" data-tone="'+V.esc(e.tone||'')+'">'+V.esc(waiting)+'</span></span></div>';
 if(e.more) {
  line.setAttribute('role','button');line.tabIndex=0;line.setAttribute('aria-expanded','false');
  line.onclick=event=>{if(!event.target.closest('.event-detail'))toggleEventDetail(line);};
  line.onkeydown=event=>{if(event.target===line&&['Enter',' '].includes(event.key)){event.preventDefault();toggleEventDetail(line);}};
 }
 const next=section.querySelector(':scope>.event-waiting')||section.querySelector(':scope>.run-nested');section.insertBefore(line,next);
 return line;
}
function toggleEventDetail(line) {
 const expanded=line.getAttribute('aria-expanded')!=='true';line.setAttribute('aria-expanded',String(expanded));
 line.querySelector('.event-arrow').classList.toggle('folded',!expanded);
 let detail=line.querySelector('.event-detail');
 if(!detail){detail=document.createElement('div');detail.className='event-detail';line.append(detail);}
 detail.hidden=!expanded;
 if(expanded)showEventBody(line);
}
async function showEventBody(line) {
 const data=line.logData,detail=line.querySelector('.event-detail');
 const resultTool=['read_file','list_dir','search','read_output','diff','skill','run','delete_file',''].includes(data.call?.label||'');
 const event=data.call?(data.result&&(resultTool||data.result.tone==='error')?data.result:data.call):data.response||data.result;
 if(event.inputBody!==undefined){
  if(!detail.firstChild){const body=document.createElement('pre');body.setAttribute('data-user','');body.textContent=event.inputBody;detail.append(body);}
  return;
 }
 const seq=event.seq;
 let part=detail.firstChild;
 if(!part){
  part=document.createElement('div');detail.append(part);
  if(data.usageTitle){const note=document.createElement('p');note.className='event-usage-detail';note.textContent=data.usageTitle;detail.append(note);}
 }
 if(part.dataset.seq===String(seq)&&!part.dataset.failed)return;
 part.dataset.seq=String(seq);delete part.dataset.failed;
 if(data.bodies.has(seq)){paintEventBody(part,data.bodies.get(seq));return;}
 part.textContent=t('불러오는 중…');markCut(part,0);
 if(data.pending.has(seq))return;
 const request=get(taskReadPath('/api/log/',data.key)+'&event='+seq);data.pending.set(seq,request);
 try {
  const body=await request;data.bodies.set(seq,body);
  if(part.dataset.seq===String(seq))paintEventBody(part,body);
 } catch(error) {
  if(part.dataset.seq!==String(seq))return;
  if(error.cancelled){delete part.dataset.seq;part.textContent='';return;}
  part.textContent=t('오류: {0}',error.message);part.dataset.failed='true';
 } finally {data.pending.delete(seq);}
}
function markCut(part,cut) {
  const next=part.nextElementSibling, note=next && next.classList.contains('source-cut')?next:null;
  if(!cut){if(note)note.remove();return;}
  const node=note||document.createElement('p');
  node.className='source-cut callout';
  node.innerHTML=V.icons.alert+'<span>'+V.esc(t('원문이 {0}자에서 잘렸습니다',cut))+'</span>';
  if(!note)part.after(node);
}
function paintEventBody(part,body) {
 const markdown=body.format==='markdown'&&!body.diff&&!body.diff_lines;
 const slot=document.createElement(markdown?'div':'pre');slot.setAttribute('data-user','');
 if(markdown)slot.className='markdown';
 part.replaceChildren(slot);
 if(body.diff_lines){
  const parsed=V.sourceParts(body.text||'');
  paintDiffLines(slot,parsed.text);markCut(part,parsed.cut);return;
 }
 if(!body.diff){const parsed=V.sourceParts(body.text||'');if(body.format==='markdown')slot.innerHTML=V.md(parsed.text,'log-'+part.closest('.event').logData.key+'/'+part.dataset.seq,taskParts(part.closest('.event').logData.key)[0]);else slot.textContent=parsed.text;markCut(part,parsed.cut);return;}
 const oldCut=V.sourceParts(body.diff.old||''), newCut=V.sourceParts(body.diff.new||'');
  slot.append(document.createTextNode(body.diff.path+'\n\n'));
 for(const [prefix,style,parsed] of [['- ','diff-del-line',oldCut],['+ ','diff-add-line',newCut]]){
  if(!parsed.text)continue;
  for(const textLine of parsed.text.replace(/\n$/,'').split('\n')){const line=document.createElement('span');line.className=style;line.textContent=prefix+textLine+'\n';slot.append(line);}
 }
 markCut(part,oldCut.cut||newCut.cut);
}
function paintDiffLines(slot,text) {
 const lines=text.replace(/\n$/,'').split('\n'), marks=diffWordRanges(lines);
 lines.forEach((line,index)=>{
  const prefix=line.slice(0,2);
  if(prefix!=='- '&&prefix!=='+ '){slot.append(document.createTextNode(line+'\n'));return;}
  const chars=[...line.slice(2)], [start,end]=marks[index], node=document.createElement('span');
  node.className=prefix==='- '?'diff-del-line':'diff-add-line';
  node.append(document.createTextNode(prefix+chars.slice(0,start).join('')));
  if(end>start){const word=document.createElement('span');word.className='diff-word';word.textContent=chars.slice(start,end).join('');node.append(word);}
  node.append(document.createTextNode(chars.slice(end).join('')+'\n'));slot.append(node);
 });
}
function diffWordRanges(lines) {
 const marks=lines.map(()=>[0,0]);
 for(let i=0;i+1<lines.length;i++){
  if(!lines[i].startsWith('- ')||!lines[i+1].startsWith('+ '))continue;
  const left=[...lines[i].slice(2)], right=[...lines[i+1].slice(2)];
  let head=0;
  while(head<left.length&&head<right.length&&left[head]===right[head])head++;
  let tail=0;
  while(tail<left.length-head&&tail<right.length-head&&left[left.length-1-tail]===right[right.length-1-tail])tail++;
  marks[i]=[head,left.length-tail];marks[i+1]=[head,right.length-tail];
  i++;
 }
 return marks;
}
function quotaProgress() {
 if (state.quotaPending && (!state.quotas.some(V.quotaQueryable) || state.quotas.some(q=>V.quotaQueryable(q) && [q.observed_at,q.error_at].some(at=>Date.parse(at)>state.quotaPending)))) finishQuota();
}
function finishQuota() {
 clearTimeout(state.quotaTimer);state.quotaTimer=null;state.quotaPending=0;
}
async function refreshQuota() {
 if(state.quotaPending || state.snapshot.engine.state==='stopped')return;
 state.quotaError='';state.quotaPending=Date.now();
 state.quotaTimer=setTimeout(()=>{finishQuota();state.quotaError=t('조회 시간 초과');quotas();},30000);
 quotas();
 const pending=state.quotaPending;
 try {await post('/quota/refresh',{});await refresh();}
 catch(error){if(state.quotaPending!==pending)return;finishQuota();state.quotaError=t('조회 실패');quotas();fail(error);}
}
