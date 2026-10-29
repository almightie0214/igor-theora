import assert from 'node:assert/strict';
import * as V from './console/views.js';
import {root,document,Element} from './restart_dom.mjs';
Element.prototype.closest=function(selector){for(let n=this;n;n=n.parentElement)if(selector.split(',').some(s=>n.matches(s)))return n;return null;};
const at=hour=>`2026-01-01T${String(hour).padStart(2,'0')}:00:00Z`;
const reset='2026-01-08T00:00:00Z';
const measure=(recorded,confirmed=recorded,n=4)=>({recorded,confirmed,confirmed_n:n,missing_n:0,unknown_n:4-n,invalid_n:0});
const aggregate={tokens:{input:measure(1100,1000),cached:measure(800),uncached:measure(300,200),output:measure(90),input_output:measure(1190,1090),write:measure(5),write_5m:measure(0,0,0),write_1h:measure(0)},hit:.8,reuse:.3,hit_input:1000,hit_cached:800,reuse_sum:.6,coverage:{total:4,hit_n:3,hit_m:4,reuse_n:2,reuse_m:4,hit_reasons:{missing:1},reuse_reasons:{request_kind:1,unknown:1}}};
const data={available:true,home_available:true,history_available:true,from:at(0),to:at(23),zone:'UTC',bucket:'hour',by:'model',sources:[],rows:[{...aggregate,key:'model<&>'},{...aggregate,key:null}],total:aggregate,series:[{...aggregate,at:at(1)},{...aggregate,at:at(4),hit:0,reuse:0,hit_cached:0,reuse_sum:0}],observations:[],relations:[]};
const account='account<&>',label=' 1주 · model<&> ';
const makeInterval=(seq,reason='',delta=2)=>({from:at(seq),to:at(seq+1),from_seq:seq,to_seq:seq+1,from_used:10,to_used:12,from_reset:reset,to_reset:reset,seconds:3600,delta,reason,ratio:delta===null?null:delta/1090,tokens:aggregate.tokens,coverage:aggregate.coverage});
const excluded=['reset_unknown','reset_boundary','observation_error','disappeared','same_at','decrease','partial_period','invalid_percent','partial_sources','token_scope_unknown','tokens_unconfirmed'];
const intervals=[makeInterval(1),...excluded.map((reason,index)=>makeInterval(index+2,reason,index<8?null:2)),makeInterval(14,'zero_tokens',0)];
intervals.at(-1).tokens={...aggregate.tokens,input_output:measure(0)};
intervals.find(i=>i.reason==='partial_period').from='2025-12-31T23:00:00Z';
const relation={account_key:account,label,model_scope:'model<&>',cycle:{start:null,end:reset,reason:'start_unknown'},intervals,delta_sum:2,tokens_sum:1090,interval_n:2,interval_m:13,ratio:2/1090};
data.relations=[relation,{...relation,label:'5h',intervals:[],delta_sum:0,tokens_sum:0,interval_n:0,interval_m:0,ratio:null},{...relation,account_key:'second',intervals:[makeInterval(1)],delta_sum:9,ratio:9/1090}];
for(let seq=1;seq<=16;seq++)data.observations.push({account_key:account,at:at(seq),seq,kind:'merge',windows:[{label,used_percent:seq===1?10:12,resets_at:reset},{label:'5h',used_percent:seq,resets_at:reset}]});
data.observations.push({account_key:'second',at:at(1),seq:100,kind:'merge',windows:[{label,used_percent:45,resets_at:reset}]});
let view={},intent;
function draw(input=data) {
 const before=JSON.stringify(input);
 root.innerHTML=V.usageCharts(input,view);
 assert.equal(JSON.stringify(input),before,'drawing cannot rewrite evidence or query inputs');
}
root.addEventListener('click',event=>{intent=V.usageChartInput(event,root);});
root.addEventListener('keydown',event=>{intent=V.usageChartInput(event,root);});
function fire(target,key,extra={}) {
 let prevented=false;intent=undefined;
 root.fire(key?'keydown':'click',{target,key,preventDefault(){prevented=true;},...extra});
 return prevented;
}
const chart=(kind,index=0)=>root.querySelectorAll(`[data-usage-chart="${kind}"]`)[index];
const marks=node=>node.querySelectorAll('[data-usage-pick]').filter(n=>n.tagName==='g');
const pick=node=>JSON.parse(node.dataset.usagePick);
function choose(node,key) {
 fire(node,key);assert.ok(intent?.selected);view={...view,...intent};draw();
 return root.querySelector('.usage-selection');
}
draw();
assert.equal(chart('tokens').parentElement,chart('quota').parentElement,'tokens and each account quota share the time-axis column');
assert.equal(marks(chart('tokens')).length,2,'sparse buckets are not filled with invented zero observations');
assert.match(marks(chart('share'))[0].getAttribute('aria-label'),/기록 토큰 1,190 \/ 2,380 · 비중 50.0%/,'share uses the whole grouped recorded-token denominator, not the largest bar');
assert.equal(chart('quota').querySelectorAll('[data-usage-segment]').length,5,'only direct valid quota pairs join, even when their token coverage is insufficient');
assert.deepEqual(chart('quota').querySelectorAll('[data-usage-segment]').map(n=>JSON.parse(n.dataset.usageSegment)),[1,10,11,12,14].map(seq=>[account,label,seq,seq+1]));
assert.equal(marks(chart('relation')).length,2,'unknown/reset/error/disappearance/source/token gaps are not complete scatter values; confirmed zero remains a point');
assert.equal(chart('relation').querySelector('.usage-excluded').querySelectorAll('button').length,excluded.length);
assert.match(chart('quota').textContent,/주기 시작 미확인/);
assert.match(chart('quota').textContent,/2026-01-08T00:00:00Z/);
assert.match(chart('relation').textContent,/구간 2\/13 · 합계 2%p \/ 1,090 토큰 · 비율 0.001834862385321101/);
assert.match(chart('relation',1).textContent,/구간 0\/0 · 합계 0%p \/ 0 토큰 · 비율 —/);
assert.match(chart('relation',2).textContent,/합계 9%p/,'account/window summaries must not be pooled');
assert.deepEqual(root.querySelectorAll('[data-usage-chart="quota"]').map(n=>JSON.parse(n.dataset.usageWindow)),[[account,label],[account,'5h'],['second',label]]);
assert.ok(marks(chart('quota',1)).every(n=>pick(n).label==='5h'));
assert.ok(marks(chart('quota',2)).every(n=>pick(n).account==='second'));
console.log('PASS boundaries: reset/unknown/error/disappearance/partial/source/token exclusions, valid and zero pairs, no fabricated buckets, separate account/raw-window summaries');
const rates=marks(chart('cache'));
assert.equal(rates.length,4);
assert.match(rates[0].getAttribute('aria-label'),/캐시 히트 80.0% · 계산 가능 3\/4/);
assert.match(rates[1].getAttribute('aria-label'),/평균 재사용 30.0% · 계산 가능 2\/4/);
assert.match(rates[2].getAttribute('aria-label'),/0.0%/,'confirmed zero is a plotted rate');
let detail=choose(rates[1],'Enter');
assert.match(detail.textContent,/히트 분자 800 \/ 입력 분모 1,000/);
assert.match(detail.textContent,/재사용 비율 합 0.6 \/ 계산 가능 2/);
assert.match(detail.textContent,/요청별 재사용률의 동일 비중 평균/);
assert.match(detail.textContent,/기록값 1,100 · 확인값 1,000/);
assert.match(detail.textContent,/2026-01-01T00:00:00Z – 2026-01-01T23:00:00Z/);
assert.equal(detail.querySelector('code').textContent,JSON.stringify({kind:'cache',at:at(1),metric:'reuse'}));
fire(chart('cache').querySelector('[data-usage-rate="hit"]'),' ');
assert.deepEqual(intent,{toggle:'hit'});view={hiddenRates:['hit']};draw();
assert.ok(marks(chart('cache')).every(n=>pick(n).metric==='reuse'));
assert.equal(chart('cache').querySelector('[data-usage-rate="hit"]').getAttribute('aria-pressed'),'false');
view={};draw();
for(const reason of ['missing','unknown','invalid','zero','request_kind']) {
 const input=structuredClone(data);input.series=[{...input.series[0],hit:null,reuse:null,coverage:{...aggregate.coverage,hit_n:0,reuse_n:0,hit_reasons:{[reason]:4},reuse_reasons:{[reason]:4}}}];
 draw(input);assert.equal(marks(chart('cache')).length,0,reason+' must not become a normal 0% point');
 const node=marks(chart('tokens'))[0];fire(node);view={...intent};draw(input);
 assert.match(root.querySelector('.usage-selection').textContent,/— 계산 가능 0\/4/);view={};
}
const uncertain=structuredClone(data);uncertain.rows[0].tokens={...uncertain.rows[0].tokens,input_output:measure(0,0,0)};
view={};draw(uncertain);assert.match(marks(chart('share'))[0].getAttribute('aria-label'),/기록 토큰 — \/ 1,190 · 비중 —/,'unconfirmed recorded zero is not a normal zero share');
console.log('PASS rates: token-ratio hit vs equally weighted request mean with distinct N/M, exact sums/denominators, confirmed zero, toggle intents and unavailable points');
draw();
const point=marks(chart('relation'))[0];
assert.equal(point.getAttribute('role'),'button');assert.equal(point.getAttribute('tabindex'),'0');
assert.ok(point.getAttribute('aria-label').includes('계정 1'));
detail=choose(point.children[0]);
assert.deepEqual(JSON.parse(detail.querySelector('code').textContent),{kind:'relation',account,label,from_seq:1,to_seq:2});
assert.match(detail.textContent,/구간 \(2026-01-01T01:00:00Z, 2026-01-01T02:00:00Z\]/);
assert.match(detail.textContent,/두 관측 사이 3,600초/);
assert.match(detail.textContent,/10% – 12% · 2%p/);
assert.match(detail.textContent,/선택된 Theora 입력\+출력: 기록값 1,190 · 확인값 1,090/);
assert.match(detail.textContent,/적용 모델: model<&>/);
assert.match(detail.textContent,/같은 구간의 관측이며 작업별 인과 비용이 아닙니다./);
assert.equal(marks(chart('relation'))[0].getAttribute('aria-pressed'),'true');
const buttons=chart('relation').querySelector('.usage-excluded').querySelectorAll('button');
detail=choose(buttons.find(n=>pick(n).from_seq===8),'Enter');assert.match(detail.textContent,/2025-12-31T23:00:00Z/);assert.match(detail.textContent,/부분 기간/);assert.match(detail.textContent,/—%p/,'an out-of-range anchor does not get an allocated account delta');
detail=choose(chart('relation').querySelector('.usage-excluded').querySelectorAll('button').at(-1),' ');assert.match(detail.textContent,/토큰 미확인/);assert.match(detail.textContent,/2%p/,'observed account delta is retained despite token exclusion');
detail=choose(marks(chart('quota'))[0],'Enter');assert.match(detail.textContent,/10% · 리셋 2026-01-08T00:00:00Z/);
detail=choose(marks(chart('share'))[0]);assert.match(detail.textContent,/model<&>/);assert.deepEqual(JSON.parse(detail.querySelector('code').textContent),{kind:'share',by:'model',key:'model<&>'});
detail=choose(marks(chart('share'))[1]);assert.equal(JSON.parse(detail.querySelector('code').textContent).key,null,'unrecorded key is not the string null');
assert.equal(root.querySelectorAll('script').length,0);
console.log('PASS exact selection: nested SVG click and native read buttons preserve raw keys/null, account/window, original open/closed interval, seconds, delta, reset, model scope and recorded/confirmed tokens');
view={};draw();
let nodes=marks(chart('cache'));
nodes[0].focus();assert.equal(fire(nodes[0],'Tab'),false);assert.equal(intent,null,'Tab is left to the browser');
assert.equal(fire(nodes[0],'ArrowRight'),true);assert.equal(document.activeElement,nodes[1]);assert.deepEqual(intent,{selected:pick(nodes[1])});
for(const [key,start,end] of [['ArrowLeft',1,0],['ArrowDown',0,1],['ArrowUp',1,0],['End',0,3],['Home',3,0]]) {
 assert.equal(fire(nodes[start],key),true);assert.equal(document.activeElement,nodes[end]);assert.deepEqual(intent,{selected:pick(nodes[end])});
}
const reads=chart('tokens').querySelector('.usage-chart-reads');
assert.equal(reads.tagName,'details');assert.equal(reads.querySelector('summary').textContent,'정확한 읽기');
const readButtons=reads.querySelectorAll('button');
assert.deepEqual(readButtons.map(pick),marks(chart('tokens')).map(pick),'coincident/small points have an independent native reading path');
fire(readButtons[0],'ArrowDown');assert.equal(document.activeElement,readButtons[1]);
for(const key of ['Enter',' ']) {fire(readButtons[0],key);assert.deepEqual(intent,{selected:pick(readButtons[0])});}
for(const extra of [{ctrlKey:true},{altKey:true},{metaKey:true},{isComposing:true}]) {assert.equal(fire(readButtons[0],'Enter',extra),false);assert.equal(intent,null);}
console.log('PASS keyboard: Tab semantics, arrows/Home/End focus and original selection, Enter/Space, native exact-read list, modifiers and IME');
view={};draw({...data,available:false,total:null,home_available:false});
assert.equal(chart('tokens'),undefined);assert.equal(chart('quota'),undefined);assert.match(root.textContent,/그래프에 표시할 자료가 없습니다./);
draw({...data,history_available:false});assert.equal(chart('quota'),undefined);assert.ok(chart('tokens'));
view={selected:{kind:'share',by:'model',key:'gone'}};draw();assert.equal(root.querySelector('.usage-selection'),null,'removed selection is never retargeted to the first item');
console.log('PASS unavailable data/history and absent selection remain distinct from measured zero');
console.log(`Environment: ${process.version} ${process.platform}/${process.arch}; shipped views.js; DOM behavior only, no color/coordinate/viewport assertions or browser layout observation`);
