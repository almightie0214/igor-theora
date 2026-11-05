import assert from 'node:assert/strict';
import {run,flush,move,dispatch,$,document,back,eventStream,snapshot} from './console_dom_fixture.mjs';
// Requests are observed at fetch, not reconstructed by a test-only screen callback.
run(`
 const usageFetch=fetch,usageRequests=[],usageWrites=[],usageSlots=[];
 let usageHold=false,usageGone=false,usageSeriesAt='2026-01-01T00:00:00Z';
 const usageRecords=[
  {project:'A',provider:'codex',account:'one',model:'m1',goal:'A/g',task:'A/g/t',stage:'implement',attempt:'1',round:'1',effort:'high',tier:'fast',request_kind:'response',status:'completed',n:10},
  {project:'B',provider:'claude',account:'two',model:'m2',goal:'B/g',task:'B/g/t',stage:'review',attempt:'2',round:'2',effort:'low',tier:'fast',request_kind:'tried',status:'failed',n:30},
  {project:'B',provider:'codex',account:null,model:'m2',goal:'B/g',task:'B/g/u',stage:'implement',attempt:'1',round:'1',effort:'high',tier:'standard',request_kind:'refresh',status:'incomplete',n:20}
 ];
 const usageMeasure=n=>({recorded:n,confirmed:n,confirmed_n:1,missing_n:0,unknown_n:0,invalid_n:0});
 function usageSum(rows){const n=rows.reduce((n,r)=>n+r.n,0);return {tokens:Object.fromEntries(['input','output','cached','uncached','write','write_5m','write_1h','input_output'].map(k=>[k,usageMeasure(n)])),hit:.5,reuse:.2,hit_input:n,hit_cached:n/2,reuse_sum:.2,coverage:{total:rows.length,hit_n:1,hit_m:rows.length,reuse_n:1,reuse_m:rows.length}};}
 function usageReply(q) {
  const keys=['project','provider','account','model','goal','task','stage','attempt','round','effort','tier','request_kind','status'];
  const match=(r,skip)=>keys.every(k=>{const values=q.getAll(k);return k===skip||!values.length||k==='project'&&values.includes('all')||values.includes(r[k]===null?'null':r[k]);});
  const records=usageGone?[]:usageRecords,matched=records.filter(r=>match(r)),by=q.get('by');
  const facets=Object.fromEntries(keys.map(k=>[k,[...new Set(records.filter(r=>match(r,k)).map(r=>r[k]))].map(value=>({value,count:1}))]));
  const rows=[...new Set(matched.map(r=>r[by]))].map(key=>({...usageSum(matched.filter(r=>r[by]===key)),key}));
  return {available:true,home_available:true,as_of:'2026-01-02T00:00:00Z',collected_since:'2026-01-01T00:00:00Z',
   from:q.get('from'),to:q.get('to'),zone:q.get('zone'),bucket:q.get('bucket'),by,filters:Object.fromEntries(keys.filter(k=>q.has(k)&&(k!=='project'||q.get(k)!=='all')).map(k=>[k,q.getAll(k).map(v=>v==='null'?null:v)])),
   total:usageSum(matched),rows,series:[{...usageSum(matched),at:usageSeriesAt}],facets,sources:[{id:'A',name:'Alpha'},{id:'B',name:'Beta'}],quotas:[{provider:'one',plan:'Pro',observed_at:'2026-01-01T00:00:00Z',windows:[{label:'5h',used_percent:40+usageRecords[0].n,resets_at:'2026-01-04T00:00:00Z'}]}],observations:[],
   relations:[{account_key:'one',label:' raw window ',cycle:{start:'2026-01-01T00:00:00Z',end:'2026-01-04T00:00:00Z',reason:''},intervals:[{from:'2026-01-01T00:00:00Z',to:'2026-01-01T01:00:00Z',from_seq:1,to_seq:2,from_used:10,to_used:12,from_reset:'2026-01-04T00:00:00Z',to_reset:'2026-01-04T00:00:00Z',seconds:3600,delta:2,reason:'',tokens:usageSum(matched).tokens,coverage:usageSum(matched).coverage,ratio:.1}],interval_n:1,interval_m:1,delta_sum:2,tokens_sum:20,ratio:.1}]};
 }
 fetch=async(path,options={})=>{
  if(options.method==='POST')usageWrites.push(path);
  const url=new URL(path,location);
  if(url.pathname!=='/api/usage')return usageFetch(path,options);
  const reply=data=>({ok:true,status:200,json:async()=>data});
  usageRequests.push(url.search);
  const data=usageReply(url.searchParams);
  if(usageHold)return new Promise((resolve,reject)=>usageSlots.push({data,signal:options.signal,ok:()=>resolve(reply(data)),bad:()=>reject(new Error('late failure'))}));
  return reply(data);
 };
`);
const query=()=>new URLSearchParams(run('usageRequests.at(-1)'));
const reads=()=>run('usageRequests.length');
const signalTables=(project,tables)=>run((project==='B'?'projectStreams.get("B")':'events')+'.handlers.tables('+JSON.stringify({data:JSON.stringify({project,tables})})+')');
const value=(key,v)=>document.querySelector(`[data-usage-filter="${key}"][value="${v}"]`);
async function change(node,v) {assert.ok(node,'missing control');if(node.type==='checkbox')node.checked=v;else node.value=v;dispatch('change',{target:node});await flush();}
async function choose(key,v,checked=true) {await change(value(key,v),checked);}
async function click(node) {assert.ok(node,'missing action');node.click();await flush();}
async function submitPeriod(preset='custom') {await change($('usage-preset'),preset);dispatch('submit',{target:$('usage-period')});await flush();}
const count=()=>document.querySelector('.usage-summary').textContent;
snapshot.judge={name:'Jev',status:'정상',url:'https://typesafe.invalid',pc_month_cost:'$4.2000',cap:'$5',percent:84,today:{requests:1,input:1,output:1,cost:'$1'},month:{requests:2,input:2,output:2,cost:'$2'},all:{requests:3,input:3,output:3,cost:'$3'}};
await move('/usage');
assert.equal(query().get('mode'),'analysis');assert.equal(query().get('project'),'all');assert.equal(query().get('by'),'provider');assert.equal(query().get('bucket'),'day');
assert.ok(query().get('zone'));assert.ok(Date.parse(query().get('to'))>Date.parse(query().get('from')));
assert.match(count(),/전체 입력60/);assert.match($('content').textContent,/선택 조건은 Jev에 적용되지 않습니다/);
assert.deepEqual(document.querySelectorAll('[data-usage-field]').map(n=>n.dataset.usageField),['project','provider','account','model','goal','task','stage','attempt','round','effort','tier','request_kind','status']);
{
 const before=reads();
 assert.match($('judge-usage').textContent,/PC 전체 · 이번 달 \(UTC\) \$4\.2000/);
 const judge={...snapshot.judge,pc_month_cost:'$5.1000',percent:100,status:'한도 도달'};
 await eventStream.handlers.rows({data:JSON.stringify({source:'A',judge})});await flush();
 assert.equal(reads(),before,'judge rows must repaint without a usage request');
 assert.match($('judge-usage').textContent,/PC 전체 · 이번 달 \(UTC\) \$5\.1000/);
 assert.match($('judge-usage').textContent,/100%.*한도 도달/);
 const results=$('usage-results').firstChild;
 for(const project of ['A','B']) {
  await signalTables(project,['usage.pc']);await flush();
  assert.equal(reads(),before,project+': usage.pc must not reread usage analysis');
 }
 await eventStream.handlers.rows({data:JSON.stringify({source:'A',judge})});await flush();
 assert.equal($('usage-results').firstChild,results,'identical rows must retain the rendered results');
 assert.equal(reads(),before);
}
console.log('PASS judge rows: PC month cost, percent and cap status repaint without HTTP; usage.pc from either source does not reread analysis');
$('usage-from').value='2026-01-01T00:00:00Z';$('usage-to').value='2026-01-05T00:00:00Z';$('usage-zone').value='UTC';await submitPeriod();
const basePeriod=[query().get('from'),query().get('to')];
await choose('project','A');await choose('project','B');
assert.deepEqual(query().getAll('project'),['A','B']);assert.match(count(),/전체 입력60/);
await choose('provider','codex');assert.deepEqual(query().getAll('project'),['A','B']);assert.match(count(),/전체 입력30/);
await choose('model','m2');assert.equal(query().get('provider'),'codex');assert.match(count(),/전체 입력20/);
await change(document.querySelector('[data-usage-query="by"]'),'model');
assert.equal(query().get('model'),'m2');assert.equal(query().get('provider'),'codex');assert.equal(query().get('by'),'model');assert.equal(document.querySelector('.usage-analysis-table th').textContent,'모델');
await click(document.querySelector('[data-usage-remove="model"]'));assert.equal(query().has('model'),false);assert.match(count(),/전체 입력30/);
await choose('account','null');assert.equal(query().get('account'),'null');assert.match(count(),/전체 입력20/);
assert.match(document.querySelector('[data-usage-remove="account"]').textContent,/미기록/);
await click(document.querySelector('[data-usage-remove="account"]'));
run('usageGone=true');await signalTables('B',['usage']);await flush();
assert.equal(query().get('provider'),'codex');assert.equal(value('provider','codex').checked,true);assert.match(value('provider','codex').parentElement.textContent,/\(0\)/);assert.match($('content').textContent,/조건에 맞는 기록이 없습니다/);
await click(document.querySelector('[data-clear-filter]'));assert.equal(document.body.dataset.screen,'usage');assert.equal(query().get('project'),'all');assert.equal(query().has('provider'),false);assert.equal(query().get('by'),'model');assert.deepEqual([query().get('from'),query().get('to')],basePeriod);
run('usageGone=false');await signalTables('B',['usage']);await flush();
await choose('project','A');await choose('project','B');await choose('provider','codex');
console.log('PASS filters: actual controls send repeated OR projects and AND provider/model/null, independent grouping, chips, disappearing selections retained as checked zero');
// Selection first, narrowing only after a separate explicit action.
let before=reads();
const share=document.querySelector('[data-usage-chart="share"] [data-usage-pick]');await click(share);
assert.equal(reads(),before);assert.ok(document.querySelector('.usage-selection'));assert.equal(query().has('model'),false);
await click(document.querySelector('[data-usage-narrow]'));assert.equal(query().get('model'),'m1');assert.equal(query().get('provider'),'codex');
await click(document.querySelector('[data-usage-remove="model"]'));
const token=document.querySelector('[data-usage-chart="tokens"] [data-usage-pick]');
dispatch('keydown',{target:token,key:'Enter'});await flush();before=reads();assert.ok(document.querySelector('.usage-selection'));assert.equal(reads(),before);
await click(document.querySelector('[data-usage-narrow]'));assert.equal(query().get('from'),'2026-01-01T00:00:00.000Z');assert.equal(query().get('to'),'2026-01-02T00:00:00.000Z');
await click(document.querySelector('[data-usage-period-back]'));assert.deepEqual([query().get('from'),query().get('to')],basePeriod);
await change(document.querySelector('[data-usage-window]'),JSON.stringify(['one',' raw window ']));assert.equal(query().get('window_label'),' raw window ');
await click(document.querySelector('[data-usage-cycle]'));assert.equal(query().get('to'),'2026-01-04T00:00:00Z');
await click(document.querySelector('[data-usage-period-back]'));
before=reads();await click(document.querySelector('[data-usage-rate="hit"]'));assert.equal(reads(),before);assert.equal(document.querySelector('[data-usage-rate="hit"]').getAttribute('aria-pressed'),'false');
console.log('PASS graph: click/Enter select exact detail without fetching; explicit share/bucket narrow keeps filters and reversible period; raw window/cycle and independent rate visibility');
before=reads();dispatch('keydown',{target:document.querySelector('[data-usage-chart="relation"] [data-usage-pick]'),key:' '});await flush();assert.equal(reads(),before);assert.match(document.querySelector('.usage-selection').textContent,/같은 구간의 관측이며 작업별 인과 비용이 아닙니다/);assert.equal(document.querySelector('[data-usage-narrow]'),null,'a relation point opens its interval, not a causal cost filter');
await click(document.querySelector('[data-usage-rate="hit"]'));const rateMarks=document.querySelector('[data-usage-chart="cache"] svg.usage-chart').querySelectorAll('[data-usage-pick]');rateMarks[0].focus();before=reads();dispatch('keydown',{target:rateMarks[0],key:'ArrowRight'});await flush();assert.equal(reads(),before);assert.equal(JSON.parse(document.activeElement.dataset.usagePick).metric,'reuse');assert.equal(JSON.parse(document.querySelector('.usage-selection code').textContent).metric,'reuse');
// Presets use the selected zone and real calendar midnight, including DST.
$('usage-zone').value='America/New_York';await submitPeriod('today');
const today=new Intl.DateTimeFormat('en-CA',{timeZone:'America/New_York',year:'numeric',month:'2-digit',day:'2-digit'}).formatToParts(new Date());
const date=today.filter(p=>p.type!=='literal').map(p=>[p.type,p.value]);
const fromParts=new Intl.DateTimeFormat('en-CA',{timeZone:'America/New_York',year:'numeric',month:'2-digit',day:'2-digit',hour:'numeric',hourCycle:'h23'}).formatToParts(new Date(query().get('from')));
assert.equal(fromParts.find(p=>p.type==='hour').value,'00');for(const [type,v] of date)assert.equal(fromParts.find(p=>p.type===type).value,v);
await submitPeriod('month');assert.equal(new Intl.DateTimeFormat('en',{timeZone:'America/New_York',day:'numeric'}).format(new Date(query().get('from'))),'1');
await submitPeriod('week');const weekFrom=Date.parse(query().get('from'));assert.ok(Date.now()-weekFrom>=6*86400000-3600000);assert.ok(Date.now()-weekFrom<8*86400000);
$('usage-zone').value='bad/zone';before=reads();await submitPeriod('today');assert.equal(reads(),before);assert.match($('usage-error').textContent,/기간을 확인/);
$('usage-zone').value='UTC';$('usage-from').value='bad';await submitPeriod();assert.equal(reads(),before);
run(`const usageDate=Date;Date=class extends usageDate{constructor(...args){super(...(args.length?args:[Date.now()]));}static now(){return usageDate.parse('2026-03-08T17:00:00Z');}};`);
$('usage-zone').value='America/New_York';await submitPeriod('today');assert.equal(query().get('from'),'2026-03-08T05:00:00.000Z');assert.equal(query().get('to'),'2026-03-08T17:00:00.000Z');
run('Date=usageDate');
$('usage-zone').value='Australia/Lord_Howe';$('usage-from').value='2026-10-03T15:30:00Z';$('usage-to').value='2026-10-03T17:00:00Z';run("usageSeriesAt='2026-10-03T15:30:00Z'");await submitPeriod();
await change(document.querySelector('[data-usage-query="bucket"]'),'hour');await click(document.querySelector('[data-usage-chart="tokens"] [data-usage-pick]'));await click(document.querySelector('[data-usage-narrow]'));assert.equal(query().get('to'),'2026-10-03T16:00:00.000Z','a half-hour DST bucket ends at the next real local hour, not one elapsed hour later');
await change(document.querySelector('[data-usage-query="bucket"]'),'day');run("usageSeriesAt='2026-01-01T00:00:00Z'");$('usage-zone').value='UTC';
$('usage-from').value='2026-01-01T00:00:00Z';$('usage-to').value='2026-01-05T00:00:00Z';await submitPeriod();
// Background invalidation keeps live input drafts, open sections, focus, sorting and scroll.
const modelSection=document.querySelector('[data-usage-extra]');modelSection.setAttribute('open','');
const providerSection=document.querySelector('[data-usage-field="provider"]');providerSection.setAttribute('open','');
const metricRead=document.querySelector('[data-usage-metric="input"] details');metricRead.setAttribute('open','');
const input=$('usage-zone');input.value='draft zone';input.focus();input.selectionStart=2;input.selectionEnd=5;
const wrap=$('content-wrap');wrap.scrollTop=322;
const scroller=document.querySelector('.table-scroll');scroller.scrollLeft=77;
await click(document.querySelector('.usage-analysis-table [data-sort="input"]'));await click(document.querySelector('.usage-analysis-table [data-sort="input"]'));
await click(document.querySelector('#judge-usage [data-sort="input"]'));await click(document.querySelector('#judge-usage [data-sort="input"]'));
const sortedKeys=()=>document.querySelectorAll('.usage-analysis-table [data-usage-row]').map(node=>JSON.parse(node.dataset.usageRow)[1]);assert.deepEqual(sortedKeys(),['m2','m1']);
const checkUsageOrder=()=>{assert.equal(document.querySelector('.usage-analysis-table [data-sort="input"]').closest('th').getAttribute('aria-sort'),'descending');assert.deepEqual(sortedKeys(),['m2','m1']);assert.equal(document.querySelector('#judge-usage [data-sort="input"]').closest('th').getAttribute('aria-sort'),'descending');assert.equal(document.querySelector('#judge-usage tbody tr').querySelector('[data-col="period"]').textContent,'전체');};
const sort=document.querySelector('.usage-analysis-table [data-sort="input"]').closest('th').getAttribute('aria-sort');input.focus();
const rowRead=key=>document.querySelectorAll('[data-usage-row]').find(node=>JSON.parse(node.dataset.usageRow)[1]===key).querySelector('[data-col="input"] details');rowRead('m2').setAttribute('open','');
before=reads();
await eventStream.handlers.rows({data:JSON.stringify({source:'A',judge:{...snapshot.judge,pc_month_cost:'$4.3000',percent:86}})});await flush();
assert.equal(reads(),before);assert.match($('judge-usage').textContent,/PC 전체 · 이번 달 \(UTC\) \$4\.3000/);
assert.equal($('usage-zone'),input);assert.equal(input.value,'draft zone');assert.equal(document.activeElement,input);assert.equal(input.selectionStart,2);assert.equal(input.selectionEnd,5);
assert.equal(wrap.scrollTop,322);assert.equal(document.querySelector('.table-scroll').scrollLeft,77);checkUsageOrder();
assert.equal(rowRead('m2').hasAttribute('open'),true);assert.equal(document.querySelector('[data-usage-field="provider"]').hasAttribute('open'),true);
for(const [project,tables] of [['B',['usage']],['B',['runs','usage']],['A',['quota_observations']],['A',['quotas','login']],['B',['projects']]]) {
 run('usageRecords[0].n++');before=reads();await signalTables(project,tables);await flush();assert.ok(reads()>before,project+':'+tables);
 assert.equal($('usage-zone')===input,true);assert.equal(input.value,'draft zone');assert.equal(document.activeElement===input,true);assert.equal(input.selectionStart,2);assert.equal(input.selectionEnd,5);
 assert.equal(wrap.scrollTop,322);assert.equal(document.querySelector('.table-scroll').scrollLeft,77);assert.equal(document.querySelector('[data-usage-field="provider"]').hasAttribute('open'),true);assert.equal(document.querySelector('[data-usage-extra]').hasAttribute('open'),true);assert.equal(document.querySelector('[data-usage-metric="input"] details').hasAttribute('open'),true);
 assert.equal(document.querySelector('.usage-analysis-table [data-sort="input"]').closest('th').getAttribute('aria-sort'),sort);
 const bar=document.querySelector('.usage-quotas [data-used]');assert.equal(bar.style.getPropertyValue('--used'),bar.dataset.used,'quota updates pass through the shared fill binding');assert.equal(rowRead('m2').hasAttribute('open'),true);assert.equal(rowRead('m1').hasAttribute('open'),false,'an expanded row must not be handed to its sibling after repaint/sort');
}
before=reads();await eventStream.handlers.tables({data:JSON.stringify({project:'B',tables:['task_edges']})});await flush();assert.equal(reads(),before);
document.hidden=true;dispatch('visibilitychange',{});
assert.ok(!run('events'),'a hidden tab kept the engine stream');assert.equal(run('projectStreams.size'),0);
await eventStream.handlers.tables({data:JSON.stringify({project:'B',tables:['events']})});await flush();assert.equal(reads(),before,'a hidden tab read for a late frame');
document.hidden=false;dispatch('visibilitychange',{});await flush();assert.ok(reads()>before,'the reopened base must reread the visible analysis');
const remembered=run('location.href');await move('/projects');await back(-1);await flush();assert.equal(run('location.href'),remembered);assert.equal(wrap.scrollTop,322);assert.equal(document.querySelector('.table-scroll').scrollLeft,77);assert.equal(document.querySelector('[data-usage-extra]').hasAttribute('open'),true);checkUsageOrder();
await move('/tasks?project=B');await back(-1);await flush();checkUsageOrder();assert.deepEqual(query().getAll('project'),['A','B'],'board project changes must not replace the independent analysis OR selection');
await change(document.querySelector('[data-usage-query="bucket"]'),'hour');await back(-1);await flush();assert.equal(query().get('bucket'),'day');assert.equal(document.querySelector('[data-usage-metric="input"] details').hasAttribute('open'),true);await back(1);await flush();assert.equal(query().get('bucket'),'hour');checkUsageOrder();
for(const [key,raw] of [['provider','claude'],['model','m2']]) {
 const field=document.querySelector('[data-usage-field="'+key+'"]');field.setAttribute('open','');document.querySelector('[data-usage-extra]').setAttribute('open','');
 for(const checked of [true,false]) {
  const node=value(key,raw);node.focus();const space={target:node,key:' ',defaultPrevented:false,preventDefault(){this.defaultPrevented=true;}};dispatch('keydown',space);assert.equal(space.defaultPrevented,false,'native checkbox Space must stay available');
  // Supply the browser's native checkbox default and change notification after Space.
  node.checked=checked;dispatch('change',{target:node});await flush();assert.equal(document.activeElement===value(key,raw),true,'keyboard selection must keep the original value, not the first checkbox');
  await signalTables('B',['usage']);await flush();assert.equal(document.activeElement===value(key,raw),true,'SSE must keep the focused non-first value');
 }
}
console.log('PASS lifecycle: relevant external/home/project SSE, hidden close without reads and reopen, history, open/focus/selection/scroll/sort retention and untouched drafts');
// Reverse success/failure and A→B→A must not authorize an old response, even if fetch ignores abort.
run('usageHold=true');
await change(document.querySelector('[data-usage-query="by"]'),'goal');assert.equal(run('usageSlots.length'),1);assert.equal(document.querySelector('.usage-summary'),null,'new conditions cannot show an old total');
await change(document.querySelector('[data-usage-query="by"]'),'stage');assert.equal(run('usageSlots[0].signal.aborted'),true);
run('usageSlots[1].ok()');await flush();assert.equal(document.querySelector('.usage-analysis-table th').textContent,'역할');
run('usageSlots[0].bad()');await flush();assert.doesNotMatch($('usage-error').textContent,/late failure/);
await change(document.querySelector('[data-usage-query="by"]'),'goal');
await change(document.querySelector('[data-usage-query="by"]'),'model');
run('usageSlots[3].ok()');await flush();run('usageSlots[2].ok()');await flush();assert.equal(document.querySelector('.usage-analysis-table th').textContent,'모델');
await change(document.querySelector('[data-usage-query="by"]'),'goal');await move('/projects');assert.equal(run('usageSlots[4].signal.aborted'),true);run('usageSlots[4].bad()');await flush();assert.equal(document.body.dataset.screen,'projects');assert.equal($('usage-error'),null);
run('usageHold=false');await back(-1);await flush();assert.equal(query().get('by'),'goal');assert.equal(document.querySelector('.usage-analysis-table th').textContent,'Goal');
run('usageHold=true');await change(document.querySelector('[data-usage-query="by"]'),'stage');await change(document.querySelector('[data-usage-query="by"]'),'goal');run('usageRecords[0].n=99');await change(document.querySelector('[data-usage-query="by"]'),'stage');
run('usageSlots[7].ok()');await flush();const newest=count();run('usageSlots[5].ok();usageSlots[6].bad()');await flush();assert.equal(count(),newest,'same query A→B→A cannot adopt the first A response');assert.doesNotMatch($('usage-error').textContent,/late failure/);
const failedRead=eventStream.handlers.tables({data:JSON.stringify({project:'A',tables:['usage']})});await flush();run('usageSlots[8].bad()');await failedRead;await flush();assert.match($('usage-error').textContent,/late failure/);assert.equal(count(),newest,'same-condition failure retains its last observed result with an error');
run('usageHold=false');await eventStream.handlers.tables({data:JSON.stringify({project:'A',tables:['usage']})});await flush();assert.ok(document.querySelector('.usage-summary'));
await eventStream.handlers.tables({data:JSON.stringify({project:'A',tables:['usage']})});await flush();assert.equal($('usage-error').textContent,'');
run('usageHold=true');const signal=()=>eventStream.handlers.tables({data:JSON.stringify({project:'A',tables:['events','usage']})});const signalRead=signal();await flush();signal();signal();run('usageSlots[9].ok()');await flush();assert.equal(run('usageSlots.length'),11,'a burst during one source read needs one follow-up, not one request per signal');run('usageSlots[10].ok();usageHold=false');await signalRead;await flush();
run(`const originalUsageDimensions=usageRecords.map(row=>({...row}));Object.assign(usageRecords[0],{account:'all',model:'all',tier:'all'});`);
const metricValue=()=>run('document.querySelector(\'[data-usage-metric="input"] dd\').textContent').match(/^\d+/)[0];
const recordedQuery=query=>Number(run('usageReply(new URLSearchParams('+JSON.stringify(query)+')).total.tokens.input.recorded'));
for(const [key,other] of [['model','m2'],['account','null'],['tier','standard']]) {
 const q=new URLSearchParams({project:'all',from:'2026-01-01T00:00:00Z',to:'2026-01-05T00:00:00Z',zone:'UTC',by:'model',[key]:'all'});await move('/usage?'+q);
 const alone=recordedQuery(q.toString());assert.equal(metricValue(),String(alone),'ordinary all is one recorded value, not a wildcard');
 await choose(key,other);assert.deepEqual(query().getAll(key),['all',other]);assert.equal(metricValue(),String(recordedQuery(query().toString())),'another value must be added beside the ordinary all selection');
 await choose(key,other,false);assert.deepEqual(query().getAll(key),['all']);assert.equal(metricValue(),String(alone));assert.equal(value(key,'all').checked,true);
 await choose(key,'all',false);assert.equal(query().has(key),false);assert.equal(metricValue(),String(recordedQuery(query().toString())),'removing the last selection returns to the unfiltered scope, not to a different all-only scope');
}
run('usageRecords.splice(0,usageRecords.length,...originalUsageDimensions)');
assert.equal(run('usageWrites.length'),0,'reading, narrowing, selection, history and invalidation must not POST quota refresh');
console.log('PASS concurrency: new-condition loading, aborted departure, reverse late success/failure and fresh history return, no provider-refresh POST');
console.log('Environment: '+process.version+' '+process.platform+'/'+process.arch+'; shipped console/view bundle; DOM events/requests only, no browser rendering claim');
