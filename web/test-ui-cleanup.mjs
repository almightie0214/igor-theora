import assert from 'node:assert/strict';
import { currentTaskProblems } from './task-problems.js';
import { quotaWindowText, accountTime } from './account-summary.js';
import { ScopeController } from './scope-model.js';
const interruption = { Stage: 'implement', Cause: 'runtime_source_missing', Title: '원본 확인', Owner: 'maestro', NextAction: 'investigate_runtime_cause', Detail: '원본 누락', Wake: { Automatic: false }, Reported: { Reason: '실제 중단 사유', ResumeCondition: '원본이 복구됨', NextAction: '같은 candidate에서 재개' } };
const model = { task: 't', evidenceAvailable: true, runs: [{ Run: 'r1' }, { Run: 'r2' }], projection: { Briefings: [
  { Task: 't', Run: 'r1', State: 'parked', AttemptState: 'current', Interruptions: [interruption, { Cause: 'waiting_dependency', NextAction: 'wait_for_dependency' }] },
  { Task: 't', Run: 'r2', State: 'parked', AttemptState: 'current', Interruptions: [interruption] },
  { Task: 't', Run: 'r0', AttemptState: 'historical', Interruptions: [{ Cause: 'historical-failure' }] },
  { Task: 'other', Interruptions: [{ Cause: 'other-task' }] },
] } };
assert.equal(currentTaskProblems(model).length, 1);
assert.deepEqual(currentTaskProblems(model)[0].Runs, ['r1', 'r2']);
assert.equal(currentTaskProblems(model)[0].TaskState, 'parked');
assert.deepEqual(currentTaskProblems(model)[0].Causes, ['runtime_source_missing']);
assert.equal(currentTaskProblems({ ...model, evidenceAvailable: false }).length, 0);
assert.equal(currentTaskProblems({ ...model, projection: { Briefings: [] } }).length, 0);
assert.equal(accountTime('0001-01-01T00:00:00Z'), '미확인');
assert.match(quotaWindowText({ Name: 'primary', Duration: 18e12, UsedPercent: 0, ResetAt: '2033-05-18T03:33:20Z' }), /5시간.*사용 0%/);
assert.doesNotMatch(quotaWindowText({ Duration: 18e12, UsedPercent: 25, Headers: 'private-header', Authorization: 'private-auth' }), /private|Headers|Authorization/);
assert.match(quotaWindowText({ Name: 'secondary', UsedPercent: null }), /사용량 미확인.*초기화 미확인/);
assert.doesNotMatch(quotaWindowText({ Name: 'secondary', UsedPercent: null }), /0%/);
assert.match(quotaWindowText({ Duration: 18e12, UsedPercent: 100, ResetAt: '2026-01-01T00:00:00Z' }, Date.parse('2026-09-01')), /5시간.*100%.*이전 기록/);
const s = new ScopeController('p', () => {}, () => {}, () => 'command');
s.freshness = 'current'; s.projection = { Pause: { Paused: true } };
s.owner = () => ({ Action: 'start' });
let starts = 0, resumes = 0;
s.start = async () => { starts++; s.command = { state: 'pending' }; };
s.togglePause = async () => { resumes++; };
await s.resumeProject(); assert.equal(starts, 1); assert.equal(resumes, 0, 'unknown start receipt cannot resume admission');
s.command = { state: 'idle' }; s.owner = () => ({ Action: 'stop' }); await s.resumeProject(); assert.equal(resumes, 1, 'already-selected paused project resumes without duplicate start');
console.log('PASS: current deduplicated Problems, truthful quota/reset unknowns and receipt-safe admission resume');
