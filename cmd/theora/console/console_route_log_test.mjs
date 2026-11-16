import assert from 'node:assert/strict';
import {run,flush,move,$,Element,response,requests,row,rows,V,writes,storage,context,location,document,eventStream,apiOverrides} from './console_dom_fixture.mjs';

async function checkLog() {
 const event=(seq,kind,extra={})=>({seq,kind,at:'2026-01-01T00:00:02Z',text:'event '+seq,...extra});
 const section=(id,events=[],extra={})=>({run:id,header:'run '+id+' g/t/a1/implement-r1 [running]',open:true,model:'',events,gates:[],...extra});
 let batch=[section(11,[event(1,'model_request',{model:'m',effort:'high',at:'2026-01-01T00:00:00Z'})],{gates:[section(12,[],{model:'server/only'})]})];
 let slowBody=null;
 const bodies=new Map([[3,{kind:'tool_call',text:'literal',diff:{path:'a<"',old:'old<script>\n',new:'new"\n'}}],[2,{kind:'model_response',text:'response body'}],[4,{kind:'tool_result',format:'text',text:'result body'}],[8,{kind:'tool_result',format:'text',text:'8: file contents'}],[23,{kind:'model_response',format:'markdown',text:'**x**'}]]);
 // The wrapper only adds the query; controller code stays unmodified.
 const original=context.fetch;context.fetch=async(path,options)=>{
  const url=new URL(path,location);
  if(url.pathname==='/api/log/g/t'){
   requests.push(url.pathname+url.search);
   const seq=Number(url.searchParams.get('event'));
   if(slowBody?.seq===seq){const slot=slowBody;slowBody=null;await new Promise(resolve=>slot.release=resolve);return response({format:'text',text:'late old body'});}
   return response(url.searchParams.has('event')?bodies.get(seq)||{kind:'note',format:'text',text:'body'}:batch);
  }
  return original(path,options);
 };
 await move('/task/g/t');const parent=$('log-run-11'),nested=$('log-run-12');
 assert.ok(parent.classList.contains('run-open'));assert.equal(parent.querySelectorAll('.event').length,0);assert.equal(nested.parent,parent);assert.ok(nested.querySelector('.run-nested-heading'));assert.equal(nested.querySelector('.run-model').textContent,' · server/only');assert.equal(parent.firstChild.querySelector('.run-model'),null);
 assert.ok(parent.children.indexOf(parent.querySelector('.event-waiting'))<parent.children.indexOf(nested));
 batch=[section(11,[event(2,'model_response',{model:'m',calls:1,usage:'10 tokens',usage_title:'ten'})],{model:'provider/m',gates:[section(12)]})];
 await run('loadLog()');assert.equal(parent.querySelectorAll(':scope>.event').length,0);
 batch=[section(11,[event(3,'tool_call',{label:'edit_file',call:'c',path:'<script>bad</script> \"',removed:1,added:1,more:true})],{gates:[section(12)]})];
 await run('loadLog()');const line=parent.querySelector('.event');assert.equal(line.querySelector('.event-line').parent,line);assert.equal(line.querySelector('.event-line').children.length,4);
 assert.equal(line.getAttribute('role'),'button');assert.equal(line.getAttribute('aria-expanded'),'false');assert.equal(parent.children.indexOf(line)<parent.children.indexOf(nested),true);
 assert.equal(line.querySelector('.event-usage').textContent,'10 tokens · 2초');assert.equal(line.querySelector('.event-usage').title,'ten');
 assert.equal(line.querySelector('.diff-del').textContent,'−1');assert.equal(line.querySelector('.diff-add').textContent,'+1');assert.equal(line.querySelector('script'),null);assert.ok(line.textContent.includes('<script>bad</script> \"'));
 line.onkeydown({target:line,key:'Enter',preventDefault(){}});await flush();assert.equal(line.getAttribute('aria-expanded'),'true');
 assert.equal(line.querySelector('.diff-del-line').textContent,'- old<script>\n');assert.equal(line.querySelector('.diff-add-line').textContent,'+ new"\n');assert.equal(line.querySelector('script'),null);
 assert.ok(requests.some(p=>p.endsWith('&event=3')));assert.ok(!requests.some(p=>p.endsWith('&event=2')));assert.ok(!requests.some(p=>p.endsWith('&event=1')));
 const body=line.querySelector('[data-seq="3"]'),before=requests.length;
 batch=[section(11,[event(4,'tool_result',{call:'c',tone:'error',result:'exit 1',more:true})],{gates:[section(12)]})];await run('loadLog()');await flush();
 assert.equal(parent.querySelector('.event'),line);assert.equal(line.querySelector('.kind-chip').className,'kind-chip kind-error');assert.equal(line.querySelector('.event-result').dataset.tone,'error');
 assert.equal(line.querySelector('[data-seq="4"]'),body);assert.equal(requests.slice(before).filter(p=>p.includes('&event=')).length,1);
 const detail=line.querySelector('.event-detail'),usageNote=detail.querySelector('.event-usage-detail');
 assert.equal(detail.children.length,2);assert.equal(detail.firstChild,body);assert.equal(body.textContent,'result body');
 assert.equal(usageNote.textContent,'ten');assert.equal(detail.querySelectorAll('.event-usage-detail').length,1);
 line.onkeydown({target:line,key:' ',preventDefault(){}});assert.equal(line.getAttribute('aria-expanded'),'false');line.onclick({target:line});await flush();assert.equal(line.getAttribute('aria-expanded'),'true');
 assert.equal(requests.slice(before).filter(p=>p.includes('&event=')).length,1,'reopened seq bodies must be reused');
 batch=[section(11,[event(5,'note'),event(6,'note',{design_stream:true}),event(7,'tool_call',{label:'read_file',more:true}),event(8,'tool_result',{result:'ok',tone:'ok'})],{gates:[section(12)]})];
 await run('loadLog()');await run('loadLog()');assert.equal($('log-run-11'),parent);assert.equal($('log-run-12'),nested);assert.equal(parent.querySelectorAll('.run-nested').length,1);
 assert.equal(run('state.after'),8);assert.equal(parent.querySelectorAll(':scope>.event').length,3);assert.equal(parent.querySelectorAll(':scope>.event')[2].querySelector('.event-result').textContent,'ok');
 const readLine=parent.querySelectorAll(':scope>.event')[2],readStart=requests.length;
 readLine.click();await flush();assert.equal(readLine.querySelector('.event-detail pre').textContent,'8: file contents');
 assert.deepEqual(requests.slice(readStart).filter(p=>p.includes('&event=')).map(p=>new URL(p,location).searchParams.get('event')),['8']);
 const shown=readLine.querySelector('pre');await move('/task/g/t?source=A&q=log');await flush();
 assert.equal(readLine.querySelector('pre'),shown,'same chosen body is not redrawn after address changes');
 assert.equal(line.querySelector('.event-detail').firstChild,body);assert.equal(body.textContent,'result body');
 assert.equal(line.querySelector('.event-usage-detail'),usageNote);assert.equal(usageNote.textContent,'ten');
 assert.deepEqual(requests.slice(readStart).filter(p=>p.includes('&event=')).map(p=>new URL(p,location).searchParams.get('event')),['8']);
 batch=[section(13,[event(9,'note')]),section(11,[event(10,'model_request',{model:'m',effort:'high'}),event(11,'model_response',{model:'new-model',calls:1,usage:'pending'}),event(12,'tool_call',{label:'run',text:'call',more:true})],{model:'provider/new-model',open:false,gates:[section(12,[event(13,'note',{more:true})],{open:false})]})];
 await run('loadLog()');assert.equal($('detail-log').children[0],parent);assert.equal(parent.classList.contains('run-open'),false);assert.equal(parent.querySelector('.event-waiting'),null);
 assert.match(parent.querySelector('.run-model').textContent,/new-model · high/);assert.match(parent.textContent,/전환m · new-model/);assert.equal(parent.querySelectorAll('.event-usage').length,2,'closed run must attach pending usage after events');
 await run('loadLog()');assert.match(parent.querySelector('.run-model').textContent,/new-model/);
 storage.set('detailTab','task');await move('/task/g/t?source=A&run=12');assert.equal(run('state.detailTab'),'log');assert.equal($('raw').getAttribute('aria-pressed'),'false');assert.equal($('log-run-12').scrollOptions.block,'center');assert.equal($('log-run-12').querySelector('.event').getAttribute('aria-expanded'),'true');await flush();assert.ok(requests.some(p=>p.endsWith('&event=13')));
 const focused=$('log-run-12');
 batch=[section(21,[event(20,'model_request',{at:'2026-01-01T00:00:00Z',model:'a'}),event(21,'model_response',{calls:2,model:'a',usage:'first'}),event(22,'model_request',{model:'b'}),event(23,'model_response',{calls:0,model:'b',usage:'second',message:'said'}),event(24,'model_request',{model:'b'}),event(25,'model_response',{calls:0,model:'b'})],{open:false})];
 await run('loadLog()');const pending=$('log-run-21');assert.match(pending.textContent,/\(호출 2개\)/);assert.match(pending.textContent,/said/);assert.match(pending.textContent,/\(빈 응답\)/);assert.equal(pending.querySelectorAll('.event-usage').length,3);assert.equal(pending.querySelector('.event-waiting'),null);
 const first=pending.querySelector('.event');first.onclick({target:first});await flush();assert.ok(!requests.some(p=>p.endsWith('&event=20')));assert.ok(requests.some(p=>p.endsWith('&event=21')));assert.equal($('log-run-12'),focused);
 const modelLine=pending.querySelectorAll('.event').find(n=>n.querySelector('.event-text').textContent==='said');
 const delay={seq:23};slowBody=delay;const modelStart=requests.length;
 modelLine.click();await flush();assert.equal(typeof delay.release,'function');
 await move('/task/g/t?source=A&q=changed');await flush();
 assert.equal(modelLine.querySelector('.event-detail').children.length,1);
 assert.equal(modelLine.querySelector('.markdown strong').textContent,'x');
 assert.deepEqual(requests.slice(modelStart).filter(p=>p.includes('&event=')).map(p=>new URL(p,location).searchParams.get('event')),['23','23'],'address change retries only the selected response');
 delay.release();await flush();assert.equal(modelLine.querySelector('.markdown strong').textContent,'x','late cancelled body cannot replace current Markdown');
 modelLine.onclick({target:modelLine.querySelector('strong')});assert.equal(modelLine.getAttribute('aria-expanded'),'true','body clicks must not collapse');
 batch=[section(31,[event(30,'tool_call',{call:'a'}),event(31,'tool_call',{call:'b'}),event(32,'tool_result',{call:'a',result:'older ID'}),event(33,'tool_result',{call:'missing',result:'standalone'}),event(34,'note'),event(35,'tool_result',{result:'no immediate call'})],{open:false})];
 await run('loadLog()');const paired=$('log-run-31').querySelectorAll('.event');assert.equal(paired.length,5);assert.equal(paired[0].querySelector('.event-result').textContent,'older ID');assert.equal(paired[1].querySelector('.event-result').textContent,'—');
 batch=[section(41,[event(40,'tool_call',{label:'read_output',text:'gate-1-2',call:'output',more:true}),event(41,'tool_call',{label:'write_file',call:'write',more:true})])];
 await run('loadLog()');const output=$('log-run-41').querySelector('.event-text');assert.equal(output.textContent,'출력 · gate-1-2');assert.equal(output.querySelector('.mono').textContent,'gate-1-2');
 bodies.set(40,{format:'text',text:'call before output'});bodies.set(41,{format:'text',text:'write content'});bodies.set(42,{format:'text',text:'arrived output'});
 const [outputLine,writeLine]=$('log-run-41').querySelectorAll('.event');
 outputLine.click();writeLine.click();await flush();assert.equal(outputLine.querySelector('pre').textContent,'call before output');
 const writeBody=writeLine.querySelector('pre'),arrival=requests.length;
 batch=[section(41,[event(42,'tool_result',{call:'output',result:'ok',tone:'ok'}),event(43,'tool_result',{call:'write',result:'ok',tone:'ok'})])];
 await run('loadLog()');await flush();
 assert.equal(outputLine.querySelector('.event-detail').children.length,1);assert.equal(outputLine.querySelector('pre').textContent,'arrived output');
 assert.equal(writeLine.querySelector('pre'),writeBody,'successful writes keep the call body');
 assert.deepEqual(requests.slice(arrival).filter(p=>p.includes('&event=')).map(p=>new URL(p,location).searchParams.get('event')),['42']);
 // Refresh pairs neither consume pending model usage nor replace a main request's timing or waiting row.
 batch=[section(51,[event(50,'model_request',{at:'2026-01-01T00:00:00Z',model:'a',effort:'high'}),event(51,'model_response',{calls:1,model:'a',usage:'main'})])];
 await run('loadLog()');const refreshed=$('log-run-51'),waiting=refreshed.querySelector('.event-waiting');
 batch=[section(51,[event(52,'model_request',{refresh:true,at:'2026-01-01T00:04:30Z',model:'other',effort:'low'})])];
 await run('loadLog()');assert.equal(refreshed.querySelector('.event-waiting'),waiting);assert.equal(refreshed.querySelectorAll('.event').length,0);
 batch=[section(51,[event(53,'model_response',{refresh:true,at:'2026-01-01T00:04:32Z',model:'other',calls:0,usage:'refresh tokens',message:'discarded'}),event(54,'tool_call',{label:'run',call:'refresh-tool'})])];
 await run('loadLog()');const refreshRows=refreshed.querySelectorAll('.event');assert.equal(refreshRows.length,2);
 assert.equal(refreshRows[0].querySelector('.kind-chip').textContent,'캐시 갱신');assert.equal(refreshRows[0].querySelector('.event-text').textContent,'');
 assert.equal(refreshRows[0].querySelector('.event-usage').textContent,'refresh tokens · 2초');assert.equal(refreshRows[1].querySelector('.event-usage').textContent,'main · 2초');
 batch=[section(51,[event(55,'model_request',{at:'2026-01-01T00:05:00Z',model:'a'}),event(56,'model_request',{refresh:true,at:'2026-01-01T00:05:01Z'}),event(57,'model_response',{refresh:true,at:'2026-01-01T00:05:02Z',model:'other',calls:0,usage:'second refresh'}),event(58,'model_response',{at:'2026-01-01T00:05:04Z',model:'a',calls:0,message:'continued',usage:'continued tokens'})],{open:false})];
 await run('loadLog()');assert.equal(refreshed.querySelectorAll('.event').length,4);assert.equal(refreshed.querySelectorAll('.kind-chip').filter(n=>n.textContent==='캐시 갱신').length,2);
 assert.ok(!refreshed.textContent.includes('(빈 응답)'));assert.ok(!refreshed.textContent.includes('전환'));assert.ok(!refreshed.textContent.includes('discarded'));
 assert.equal(refreshed.querySelectorAll('.event-usage').at(-1).textContent,'continued tokens · 4초');
 batch=[section(61,[
  event(60,'model_request',{model:'org/name'}),
  event(61,'model_response',{model:'hive/org/name@account',requested_model:'org/name',served:['B<script>','C'],calls:0,message:'answer',usage:'one'}),
  event(62,'model_response',{model:'hive/org/name@account',calls:0,message:'no difference',usage:'two'}),
  event(63,'model_response',{model:'hive/org/name@account',requested_model:'org/name',served:['B'],calls:1,usage:'three'}),
  event(64,'tool_call',{label:'run',text:'pending tool'}),
  event(65,'model_response',{refresh:true,model:'hive/org/name@account',requested_model:'org/name',served:['refresh-only'],calls:0,usage:'refresh'}),
  event(66,'model_response',{model:'hive/org/name@account',requested_model:'org/name',served:['C'],calls:2,usage:'four'})
 ],{open:false})];
 await run('loadLog()');const servedRows=$('log-run-61').querySelectorAll(':scope>.event');
 assert.deepEqual(servedRows.map(n=>[n.querySelector('.kind-chip').textContent,n.querySelector('.event-text').textContent]),[
  ['응답 모델','org/name · B<script>, C'],['모델','answer'],['모델','no difference'],
  ['응답 모델','org/name · B'],['명령','명령 · pending tool'],['캐시 갱신',''],['응답 모델','org/name · C'],['모델','(호출 2개)']
 ]);
 assert.equal(servedRows[0].querySelector('script'),null);assert.equal(servedRows[0].querySelector('.event-text').getAttribute('data-user'),'');
 assert.equal(servedRows[4].querySelector('.event-usage').textContent,'three');assert.equal(servedRows[7].querySelector('.event-usage').textContent,'four');
 assert.ok(!servedRows.some(n=>n.textContent.includes('refresh-only')));
 await move('/task/g/t?source=A');run('t=consoleText;state.runFocus="";');
 document.querySelector('[data-detail-tab="log"]').click();await flush();
 const box=$('detail-log'),kept=$('log-run-61').querySelector('.event[role="button"]');
 if(kept.getAttribute('aria-expanded')!=='true'){kept.click();await flush();}
 kept.focus();box.scrollHeight=2000;box.clientHeight=200;box.scrollTop=123;
 const cursor=run('state.after'),unread=run('state.logNew'),startRequests=requests.length;
 const notify=async()=>{await eventStream.handlers.tables({data:JSON.stringify({project:'A',tables:['task_inputs']})});await flush();};
 rows[0].pending_inputs=[{id:59,kind:'human_answer',question:23,at:'2026-01-01T00:10:00Z',body:'answer <script>not markup</script>\nsecond line'},{id:60,kind:'tell',at:'2026-01-01T00:11:00Z',body:'direction'}];
 await notify();
 const waitingInputs=$('log-pending-inputs'),input=waitingInputs.querySelector('[data-input="59"]');
 assert.equal(waitingInputs.firstChild.textContent,'전달 대기');assert.equal(box.children.at(-1),waitingInputs);
 assert.match(input.textContent,/입력 59 · 사람 답 · 질문 #23/);assert.ok(input.textContent.includes(V.stamp(rows[0].pending_inputs[0].at)));
 assert.match(waitingInputs.querySelector('[data-input="60"]').textContent,/입력 60 · 지시/);
 assert.equal(box.scrollTop,123);assert.equal(document.activeElement===kept,true);assert.equal(kept.getAttribute('aria-expanded'),'true');
 assert.equal(run('state.after'),cursor);assert.equal(run('state.logNew'),unread+2);
 assert.equal(requests.slice(startRequests).filter(p=>p.startsWith('/api/task/')).length,1);
 assert.equal(requests.slice(startRequests).filter(p=>p.startsWith('/api/log/')).length,0,'input table updates must not reset or reread the log cursor');
 input.onkeydown({target:input,key:'Enter',preventDefault(){}});await flush();
 const inputBody=input.querySelector('pre');assert.equal(inputBody.textContent,rows[0].pending_inputs[0].body);assert.equal(inputBody.getAttribute('data-user'),'');assert.equal(input.querySelector('script'),null);
 input.focus();await notify();assert.equal(waitingInputs.querySelector('[data-input="59"]'),input);assert.equal(input.querySelector('pre'),inputBody);assert.equal(document.activeElement===input,true);assert.equal(input.getAttribute('aria-expanded'),'true');assert.equal(run('state.logNew'),unread+2);
 await eventStream.handlers.log({data:JSON.stringify({project:'A',goal:'g',task:'t',runs:[section(71,[event(70,'note')])]})});await flush();
 assert.equal(box.children.at(-1),waitingInputs);assert.equal(box.children.at(-2),$('log-run-71'));assert.equal(box.scrollTop,123);assert.equal(document.activeElement,input);
 batch=[section(72,[event(71,'note')])];await run('loadLog()');assert.equal(box.children.at(-1),waitingInputs);assert.equal(box.children.at(-2),$('log-run-72'));
 const deliveryText='입력 59(사람 답), 60(지시) 전달 · 대화 3개';
 bodies.set(72,{format:'text',text:'request with delivered inputs'});
 await eventStream.handlers.log({data:JSON.stringify({project:'A',goal:'g',task:'t',runs:[section(73,[event(72,'model_request',{label:'입력',text:deliveryText,inputs:[{id:59,kind:'human_answer',question:23},{id:60,kind:'tell'}]})])]})});await flush();
 const delivered=$('log-run-73').querySelector('.event');assert.equal(delivered.querySelector('.kind-chip').textContent,'입력');assert.equal(delivered.querySelector('.event-text').textContent,deliveryText);assert.equal(delivered.getAttribute('aria-expanded'),'false');
 delivered.focus();rows[0].pending_inputs=[];const deliveredUnread=run('state.logNew');await notify();
 assert.equal($('log-pending-inputs'),null);assert.equal(document.activeElement===delivered,true);assert.equal(box.scrollTop,123);assert.equal(run('state.after'),72);assert.equal(run('state.logNew'),deliveredUnread);assert.equal(kept.getAttribute('aria-expanded'),'true');
 delivered.onkeydown({target:delivered,key:' ',preventDefault(){}});await flush();assert.equal(delivered.querySelector('pre').textContent,'request with delivered inputs');
 assert.ok(requests.some(p=>p.endsWith('&after=70')));assert.ok(requests.some(p=>p.endsWith('&event=72')));
 await checkPendingInputOwnership(notify);
 batch=[section(74,[event(73,'note',{more:true})])];await run('loadLog()');
 await checkPendingInputTabReturn(notify);
 delete rows[0].pending_inputs;
 context.fetch=original;
 for(const [kind,label,tone,shown] of [['stage_start','', 'start'],['model_response','','model'],['note','','note'],...['read_file','list_dir','search'].map(x=>['tool_call',x,'read']),...['edit_file','write_file','delete_file'].map(x=>['tool_call',x,'write']),['tool_call','run','run'],['tool_call','submit','submit'],['tool_call','read_output','read','출력'],['tool_call','diff','read','비교'],['tool_call','skill','read','스킬'],['tool_call','submit_review','submit','판정']]) {
  const root=new Element();root.innerHTML=V.eventChip({kind,label});assert.ok(root.querySelector('.kind-'+tone),kind+label);if(shown)assert.equal(root.querySelector('.kind-chip').textContent,shown);
  if(kind==='tool_call'){root.innerHTML=V.eventChip({kind,label,tone:'error'});assert.ok(root.querySelector('.kind-error'));}
 }
 console.log('PASS log: nested headings/order/waiting/dedup, model metadata/duration/pending, call-ID and immediate pairing, error tone, ARIA Enter/Space, one selected body/diff/Markdown, address-change retry and cache, server heading model without model events, stream cursor only, stable sections/closed finishing and run-address focus');
}
async function checkPendingInputOwnership(notify) {
 const inputs=[{id:81,kind:'human_answer',question:31,at:'2026-01-01T00:20:00Z',body:'full answer <tag>\ncontinued'},{id:82,kind:'tell',question:0,at:'2026-01-01T00:21:00Z',body:'full directive'}];
 rows[0].pending_inputs=inputs;
 const metadata={...rows[0],pending_inputs:inputs.map(({body,...input})=>input)};
 await eventStream.handlers.rows({data:JSON.stringify({source:'A',tasks:[metadata]})});await notify();
 const expand=async id=>{const line=$('log-pending-inputs')?.querySelector('[data-input="'+id+'"]');assert.ok(line,'pending input '+id+' disappeared');line.click();await flush();assert.equal(line.querySelector('pre').textContent,inputs.find(input=>input.id===id).body);assert.equal(line.querySelector('pre').getAttribute('data-user'),'');};
 await expand(81);
 const before=requests.filter(p=>p.startsWith('/api/task/')).length;
 const foreign=async title=>{await eventStream.handlers.rows({data:JSON.stringify({source:'B',tasks:[{...rows[1],title}]})});await eventStream.handlers.tables({data:JSON.stringify({project:'B',tables:['tasks']})});await flush();};
 await foreign('Beta changed while Alpha detail is open');
 assert.equal(requests.filter(p=>p.startsWith('/api/task/')).length,before,'foreign rows must not fetch the current Task detail');
 const rawRoundTrip=async()=>{$('raw').click();await flush();assert.equal($('detail-log').textContent,'raw A');$('raw').click();await flush();};
 await rawRoundTrip();
 assert.equal($('log-pending-inputs').querySelectorAll('.event').length,2,'body-free board metadata erased detailed inputs');
 await expand(81);await expand(82);
 rows[0].pending_inputs=[];await notify();assert.equal($('log-pending-inputs'),null);
 // A's board still contains the old numbers: another source's redraw must not resurrect them.
 await foreign('Beta changed after Alpha delivery');await rawRoundTrip();
 assert.equal($('log-pending-inputs'),null,'stale board metadata resurrected delivered input numbers');
 console.log('PASS pending input ownership: foreign SSE rows, raw round-trip, full bodies and no delivered-number resurrection');
}
async function checkPendingInputTabReturn(notify) {
 apiOverrides.set('/api/decisions',{project:'A',rows:[],total:0,page:1,goal_options:[]});
 const tab=name=>document.querySelector('[data-detail-tab="'+name+'"]');
 const taskReads=()=>requests.filter(path=>path.startsWith('/api/task/')).length;
 const logReads=()=>requests.filter(path=>path.startsWith('/api/log/')).length;
 const box=$('detail-log'),kept=box.querySelector('.event[role="button"]');
 if(kept.getAttribute('aria-expanded')!=='true'){kept.click();await flush();}
 for(const [i,name] of ['goal','decision'].entries()) {
  const input={id:91+i,kind:'tell',question:0,at:'2026-01-01T00:30:00Z',body:'received while viewing '+name};
  tab(name).click();await flush();
  box.scrollTop=123;
  const before=taskReads(),logs=logReads(),after=run('state.after'),unread=run('state.logNew');
  rows[0].pending_inputs=[input];await notify();
  assert.equal(taskReads(),before,'hidden Task data should remain deferred on '+name);
  assert.equal($('log-pending-inputs'),null);
  tab('log').click();await flush();
  const line=$('log-pending-inputs')?.querySelector('[data-input="'+input.id+'"]');
  assert.ok(line,'return from '+name+' did not consume the pending Task change');
  assert.equal(taskReads(),before+1);assert.equal(logReads(),logs);
  assert.equal(box.scrollTop,123);assert.equal(run('state.after'),after);assert.equal(run('state.logNew'),unread+1);
  assert.equal(box.querySelector('.event[role="button"]'),kept);assert.equal(kept.getAttribute('aria-expanded'),'true');
  line.click();await flush();assert.equal(line.querySelector('pre').textContent,input.body);
  const clean=taskReads();tab(name).click();await flush();tab('log').click();await flush();
  assert.equal(taskReads(),clean,'clean log re-entry must not refetch the Task');
  assert.equal($('log-pending-inputs').querySelector('[data-input="'+input.id+'"]'),line);
  assert.equal(line.getAttribute('aria-expanded'),'true');
  tab(name).click();await flush();rows[0].pending_inputs=[];await notify();
  assert.equal(taskReads(),clean);assert.ok($('log-pending-inputs'));
  tab('log').click();await flush();
  assert.equal(taskReads(),clean+1);assert.equal($('log-pending-inputs'),null,'delivery while viewing '+name+' left stale waiting inputs');
  assert.equal(box.scrollTop,123);assert.equal(run('state.after'),after);assert.equal(logReads(),logs);
 }
 apiOverrides.delete('/api/decisions');
 console.log('PASS pending input tabs: Goal/decision deferred receipts and delivery, no extra notifications, clean return and log continuity');
}
await checkLog();
