import assert from 'node:assert/strict';
import {run,Element,rows,V} from './console_dom_fixture.mjs';

function checkDoneTime() {
 const now=Date.parse('2026-01-01T00:00:00Z');
 const morning=new Date(now-86400000),evening=new Date(now-3600000);
 for(const [offset,want]of [[0,'방금'],[-180000,'3분 전'],[-7500000,'2시간 5분 전'],[-259200000,'3일 전'],[30000,'1분 이내 후'],[180000,'3분 후']]){
  const at=new Date(now+offset).toISOString();assert.equal(V.relative(at,now),want);assert.equal(V.doneTime(at,new Date(now)),want);
 }
 for(const [value,want]of Object.entries({pending:'대기',ready:'대기',running:'실행 중',blocked:'막힘',done:'완료',paused:'일시정지',closed:'닫힘'})){assert.equal(V.statusName(value),want);assert.ok(V.badge(value).includes('>'+want+'</span>'));}
 for(const [value,want]of Object.entries({implement:'구현',review:'검토',merge:'병합',goal_review:'Goal 최종 검토',gate:'Gate',design_review:'설계 검토',prepare:'준비',capture:'후보 기록'}))assert.equal(V.stageName(value),want);
 assert.equal(V.stamp('2025-12-31T18:30:00-05:00'),'2026-01-01 08:30 KST');
 assert.equal(V.stamp('2025-12-31T16:00:00Z'),'2026-01-01 01:00 KST');
 assert.equal(V.runHeading('run 3 g/t/a2/implement-r4 [running] · go test ./active'),'run 3 g/t · 구현 · 시도 2 · 검토 4회차 [실행 중] · go test ./active');
 assert.equal(V.runHeading('병합 tree gate · run 9 [succeeded]'),'병합 tree gate · run 9 [완료]');
 for(const [value,want]of Object.entries({unselected:'미선택',waiting:'실행 대기',paused:'일시정지',active:'실행 중',stopping:'일시정지 중'}))assert.equal(V.executionName(value),want);
 for(const at of ['',null,undefined,'invalid','0001-01-01T00:00:00Z']){assert.equal(V.doneTime(at),'—');assert.equal(V.timeTag(at),'—');assert.equal(V.resetText(at),'—');}
 assert.equal(V.resetText(new Date(now-1).toISOString(),now),'리셋 지남');assert.equal(V.resetText(new Date(now+30000).toISOString(),now),'1분 이내 후');
 const tag=V.timeTag('2025-12-31T16:00:00Z',now);assert.match(tag,/<time datetime="2025-12-31T16:00:00.000Z" tabindex="0" data-tip="2026-01-01 01:00 KST">/);
 const base={...rows[0],status:'done',attempt:0,merged_commit:'',updated_at:'invalid'};
 const root=new Element();root.innerHTML=V.doneTable({view:'tasks',groups:[],rows:[base],page:1,total:1});
 assert.equal(root.querySelector('td[data-col="attempt"]').textContent,'0');
 assert.equal(root.querySelector('td[data-col="commit"]').textContent,'—');
 assert.equal(root.querySelector('td[data-col="completed"]').textContent,'—');
 assert.match(V.detailFacts(base),/시도 0 · 검토 0회차/);assert.match(V.detailFacts(base),/Commit —/);assert.match(V.detailFacts(base),/완료 —/);
 assert.match(V.detailFacts({...base,attempt:null}),/시도 — · 검토 0회차/);
 root.innerHTML=V.doneTable({view:'tasks',groups:[],rows:[{...base,attempt:null}],page:1,total:1});assert.equal(root.querySelector('td[data-col="attempt"]').textContent,'—');
 for(const at of [morning,evening]) {
  const task={...base,updated_at:at.toISOString()};root.innerHTML=V.doneTable({view:'tasks',groups:[],rows:[task],page:1,total:1});
  assert.equal(root.querySelector('td[data-col="completed"]').textContent,V.doneTime(task.updated_at));
  assert.ok(V.detailFacts(task).includes('완료 '+V.timeTag(task.updated_at)));
 }
 const full={...base,merged_commit:'0123456789abcdef',updated_at:evening.toISOString()};
 assert.match(V.detailFacts(full),/Commit 0123456789ab/);assert.match(V.detailFacts(full),/title="0123456789abcdef"/);assert.ok(V.detailFacts(full).includes(V.timeTag(full.updated_at)));
 console.log('PASS done-time: Korean relative durations; KST offset and year boundary; generated run heading; focusable time markup; invalid/empty/zero dates → —; empty Commit → —; attempt 0 retained, absent → —; done detail full commit title and completion');
}
checkDoneTime();
