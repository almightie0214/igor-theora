import assert from 'node:assert/strict';
import { taskStatus, runStatus, taskProgress, taskExecutionShape } from './task-graph-model.js';

const shapeOwner = { Shape: { Selected: true, Active: false, Completed: false, Reason: 'completion_source_required', Owner: 'maestro' } };
assert.deepEqual(taskExecutionShape(shapeOwner, 'current').state, 'pending');
assert.equal(taskExecutionShape(shapeOwner, 'current').selected, true);
assert.doesNotMatch(taskExecutionShape(shapeOwner, 'current').summary, /실패|중단|재시도|조사/);
assert.equal(taskExecutionShape({ Shape: { ...shapeOwner.Shape, Active: true } }, 'current').state, 'active');
assert.equal(taskExecutionShape({ Shape: { ...shapeOwner.Shape, Completed: true } }, 'current').state, 'succeeded');
assert.equal(taskExecutionShape(shapeOwner, 'stale').selected, false);
assert.equal(taskExecutionShape(shapeOwner, 'stale').state, 'unknown');
assert.match(taskExecutionShape(shapeOwner, 'stale').summary, /stale/);
assert.match(taskExecutionShape(undefined, 'error').summary, /확인 불가/);
assert.match(taskExecutionShape({ Shape: { ...shapeOwner.Shape, DetailsStatus: 'unavailable' } }, 'current').summary, /상세 미확인/);
assert.match(taskExecutionShape({ Shape: { ...shapeOwner.Shape, Reason: 'execution_held' } }, 'current').summary, /정지/);
assert.match(taskExecutionShape({ Shape: { ...shapeOwner.Shape, Reason: 'execution_paused' } }, 'current').summary, /일시정지/);
assert.match(taskExecutionShape({ Shape: { ...shapeOwner.Shape, Reason: 'authority_required', WakeCondition: 'approved authority changes' } }, 'current').text, /authority_required.*approved authority changes/);

const goal = { Bundle: { Project: 'p', ID: 'g', Graph: { ID: 'gg', Revision: 1 } }, Tasks: { t: 'parked' } };
const projection = (interruptions = [], state = 'parked') => ({
  Flow: { Status: 'ok', Data: { Runtime: { Snapshot: { Bundle: goal.Bundle } } } },
  Briefings: [{ Task: 't', Run: 'current', State: state, Interruptions: interruptions }],
});
const interruption = (Cause, Title, Detail, Surface = 'run') => ({ Cause, Title, Detail, Owner: 'owner', NextAction: 'owner action', Surface, Wake: { Condition: 'owner evidence changes' } });

assert.match(taskStatus(goal, 't').text, /조회 전/);
assert.match(taskStatus(goal,'t',{Flow:{Status:'query_failed',Retryable:true,Stale:true}}).text,/Flow 조회 실패.*다시 조회.*stale/);
assert.match(taskStatus(goal, 't', projection([interruption('budget_exhausted', '예산 소진', '실행 설정을 확인하세요.', 'execution')])).text, /예산 소진.*실행 설정/);
assert.match(taskStatus(goal, 't', projection([interruption('effect_unknown', '효과 확인 필요', '확인 전 재실행하지 마세요.')])).text, /재실행하지/);
assert.match(taskStatus(goal, 't', projection([interruption('waiting_dependency', '선행 대기', 'accepted result를 기다립니다.')])).text, /선행/);
const activeGoal = { ...goal, Tasks: { t: 'active' } };
const historical = taskStatus(activeGoal, 't', projection([interruption('effect_unknown', '효과 확인 필요', '이전 실행을 확인하세요.')], 'parked'));
assert.equal(historical.state, 'active');
assert.match(historical.text, /^진행 중.*효과 확인 필요/);
const scheduled = interruption('retry_wait','재시도 대기','기다립니다.'); scheduled.Wake = {Condition:'retry eligibility',RetryAfter:5_000_000_000};
assert.match(taskStatus(goal,'t',projection([scheduled])).text,/5초 후 재평가/);
assert.deepEqual(taskStatus(goal, 't', projection([interruption('account_authentication_required', '계정 인증 필요', '로그인하세요.', 'accounts')])).surfaces, ['accounts']);
const accountStopped = projection([interruption('account_unavailable', '계정 사용 불가로 작업 취소', '보존된 작업이 있습니다.', 'accounts')]);
accountStopped.Briefings[0].AccountDetails = 'ok';
accountStopped.Briefings[0].AccountBlockers = [
  {Name:'공용',Reference:'account-a',Reason:'capacity_wait',NextAction:'review_account_capacity'},
  {Name:'공용',Reference:'account-b',Reason:'settlement_confirmation_required',NextAction:'confirm_account_settlement'},
];
assert.match(taskStatus(goal, 't', accountStopped).text, /공용 \(account-a\).*capacity 점유.*공용 \(account-b\).*정산 확인 필요/);
accountStopped.Briefings[0].AccountBlockers = [{Name:'계정',Reference:'account-c',Reason:'quota_observation_required',NextAction:'refresh_account_quota'}];
assert.match(taskStatus(goal, 't', accountStopped).text, /quota 조회 필요/);
assert.doesNotMatch(taskStatus(goal, 't', accountStopped).text, /quota 소진/);
const accountDetailsUnavailable = projection([interruption('cancelled', '중단한 작업', '보존된 작업이 있습니다.', 'accounts')]);
accountDetailsUnavailable.Briefings[0].AccountDetails = 'query_failed';
assert.match(taskStatus(goal, 't', accountDetailsUnavailable).text, /보존된 작업.*계정 차단 상세 query_failed/);
const parallel = projection([interruption('resource_wait', '자원 대기', '첫 실행 대기')]);
parallel.Briefings.push({ Task:'t', Run:'other', State:'parked', Interruptions:[interruption('effect_unknown','효과 확인 필요','둘째 실행 확인')] });
assert.match(taskStatus(goal,'t',parallel).text,/첫 실행 대기.*둘째 실행 확인/);
assert.equal(runStatus({ State: 'suspended' }), '실행 중단');
assert.match(runStatus({ State: 'suspended' }, [interruption('work_blocked', '중단 근거 확인 필요', 'owner 근거를 확인하세요.')]), /중단 근거/);

const mismatch = projection([]); mismatch.Flow.Data.Runtime.Snapshot.Bundle = { ...goal.Bundle, Graph: { ID: 'gg', Revision: 2 } };
assert.match(taskStatus(goal, 't', mismatch).text, /근거.*사용할 수 없/);
const stale = projection([interruption('effect_unknown', '오래된 중단', '이전 근거')]); stale.Flow.Stale = true;
const staleStatus = taskStatus(goal, 't', stale);
assert.equal(staleStatus.interruptions.length, 0);
assert.match(staleStatus.text, /stale/);

// The whole pipeline stays visible; historical success cannot hide a new round.
const progressGoal = { Bundle: { Project: 'p', ID: 'g', Graph: { ID: 'gg', Revision: 1 }, Tasks: [{ ID: 't', Graph: {
  Nodes: [{ ID: 'impl', Key: 'implement' }, { ID: 'finalize', Key: 'finalize_implementation' }, { ID: 'old', Key: 'opaque/review' }, { ID: 'current', Key: 'opaque/review' }, { ID: 'future', Key: 'publish_integration' }],
  Development: { Nodes: [
    { ID: 'finalize', Stage: 'finalize_implementation', BranchID: 'main', Round: 2 },
    { ID: 'old', Stage: 'review', BranchID: 'main', Round: 1 },
    { ID: 'current', Stage: 'review', BranchID: 'main', Round: 2 },
  ] },
} }] } };
const progressRuntime = { Snapshot: { Bundle: progressGoal.Bundle }, Tasks: { t: 'active' }, Frontier: { Nodes: {
  impl: { Task: 't', State: 'succeeded' }, finalize: { Task: 't', State: 'pending' }, old: { Task: 't', State: 'succeeded' }, current: { Task: 't', State: 'running' }, future: { Task: 't', State: 'pending' },
} } };
assert.deepEqual(taskProgress(progressGoal, 't', progressRuntime).map(({ stage, state }) => [stage, state]), [
  ['모델 구현', 'succeeded'], ['산출물 확정', 'pending'], ['독립 검토', 'running'], ['통합 게시', 'pending'],
]);
progressRuntime.Frontier.Nodes.current.State = 'pending';
assert.equal(taskProgress(progressGoal, 't', progressRuntime)[2].state, 'pending');
progressRuntime.Frontier.Nodes.current.State = 'parked';
assert.equal(taskProgress(progressGoal, 't', progressRuntime)[2].state, 'parked');
for (const node of Object.values(progressRuntime.Frontier.Nodes)) node.State = 'succeeded';
progressRuntime.Tasks.t = 'succeeded';
assert.ok(taskProgress(progressGoal, 't', progressRuntime).every(step => step.state === 'succeeded'));
assert.ok(taskProgress(progressGoal, 't').every(step => step.state === 'unknown'));
const staleProgress = structuredClone(progressRuntime); staleProgress.Snapshot.Bundle.Graph.Revision++;
assert.ok(taskProgress(progressGoal, 't', staleProgress).every(step => step.state === 'unknown'));
progressGoal.Bundle.Tasks[0].Graph.Development.Nodes[0].Retired = true;
progressRuntime.Frontier.Nodes.old.State = 'running';
assert.equal(taskProgress(progressGoal, 't', progressRuntime)[1].state, 'succeeded');

console.log('task status tests passed');
