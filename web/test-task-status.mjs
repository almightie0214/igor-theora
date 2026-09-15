import assert from 'node:assert/strict';
import { taskStatus, runStatus, reasonText, runtimeReasons, runDiagnostics, taskProgress } from './task-graph-model.js';
const goal = { Bundle: { Project: 'p', ID: 'g', Graph: { ID: 'gg', Revision: 1 } }, Tasks: { t: 'parked' } };
const data = (codes, state = 'parked') => ({ Runtime: { Snapshot: { Bundle: goal.Bundle }, Tasks: { t: state }, Frontier: { Nodes: { n: { Task: 't', Reasons: codes.map(Code => ({ Code })) } } }, Nodes: {} }, Scope: { Revision: 1, Members: [{ Goal: 'g', Task: 't' }] }, Control: {} });
assert.match(taskStatus(goal, 't').text, /이유 미확인/);
assert.doesNotMatch(taskStatus(goal, 't').text, /parked/);
assert.match(taskStatus(goal, 't', data(['budget_exhausted'])).text, /예산.*설정/);
assert.doesNotMatch(taskStatus(goal, 't', data(['budget_exhausted'])).text, /실패/);
assert.match(taskStatus(goal, 't', data(['effect_unknown', 'retry_wait'])).text, /재실행하지/);
assert.match(taskStatus(goal, 't', data(['waiting_dependency'])).text, /선행/);
assert.match(taskStatus(goal, 't', data(['resource_wait'])).text, /자원/);
const paused = data([], 'active'); paused.Control.Paused = true;
assert.match(taskStatus(goal, 't', paused).text, /진행 중.*일시정지.*진행 중인 실행/);
const mismatch = data([]); mismatch.Runtime.Snapshot.Bundle = { ...goal.Bundle, Graph: { ID: 'gg', Revision: 2 } };
assert.match(taskStatus(goal, 't', mismatch).text, /이유 미확인/);
assert.match(runStatus({ State: 'suspended', SlotState: 'quarantined' }), /확인.*재실행하지/);
assert.match(runStatus({ State: 'suspended' }, { Class: 'budget_exhausted', EffectState: 'settled' }), /예산/);
assert.match(reasonText('new_unknown_reason'), /미분류.*상세/);
assert.match(reasonText('invalid_argument'), /인자 오류/);
assert.match(reasonText('tool_capability_unavailable'), /broker/);
assert.match(reasonText('tool_definition_conflict'), /정의 충돌/);
assert.doesNotMatch(reasonText('invalid_argument'), /정산 대기/);
console.log('task status tests passed');

const history = data(['parked']);
history.Runtime.Frontier.Nodes.n.State = 'parked';
history.Runtime.Nodes.n = { LatestRun:'current' };
history.Runs = [{Run:'old',Task:'t',Node:'n',State:'suspended',Result:{Class:'parked',Reason:'context_capacity_exceeded',EffectState:'settled'}},
  {Run:'current',Task:'t',Node:'n',State:'suspended',Result:{Class:'budget_exhausted',EffectState:'settled'}}];
assert.doesNotMatch(taskStatus(goal,'t',history).text,/컨텍스트/);
assert.match(taskStatus(goal,'t',history).text,/예산 소진/);
history.Runtime.Frontier.Nodes.unknown = {Task:'t',State:'parked',Reasons:[{Code:'parked'}]};
assert.match(taskStatus(goal,'t',history).text,/중단 이유 미확인/,'one known cause does not hide an unknown sibling');
delete history.Runtime.Frontier.Nodes.unknown;
assert.match(runStatus(history.Runs[0]),/컨텍스트/);
history.Runtime.Frontier.Nodes.n.State = 'pending';
assert.doesNotMatch(taskStatus(goal,'t',history).text,/예산 소진/,'resumed Node does not inherit its previous stop');
const retryRuntime = {Frontier:{Nodes:{n:{Task:'t',State:'pending',Reasons:[]}}},Nodes:{n:{Reasons:[{Code:'retry_wait'},{Code:'claimed'},{Code:'resumed'},{Code:'integration_ready'}]}}};
assert.deepEqual(runtimeReasons(retryRuntime,'t'),[],'expired retry and claimed are not current waits');
retryRuntime.Frontier.Nodes.n.Reasons = [{Code:'retry_wait'}];
assert.deepEqual(runtimeReasons(retryRuntime,'t'),['retry_wait']);
const authRun = {Run:'r',Task:'t',Node:'n',State:'suspended',Result:{Class:'effect_unknown',EffectState:'unknown'}};
const studio = {Status:'ok',Data:{Runs:[{NodeRun:'r',Task:'t',Node:'n',Goal:'g',Diagnostics:[{Status:401}]},{NodeRun:'foreign',Task:'t',Node:'n',Goal:'g',Diagnostics:[{Status:429}]}]}};
const auth = runStatus(authRun,authRun.Result,runDiagnostics(authRun,studio,'g'));
assert.match(auth,/인증/); assert.match(auth,/재실행하지/); assert.doesNotMatch(auth,/제공자 사용 한도/);
studio.Data.Runs[0].Diagnostics = [];
studio.Data.Runs[0].SelectionFailures = [{Invocation:'inv-2',Reason:'account_authentication_required'}];
const later = runStatus(authRun,authRun.Result,runDiagnostics(authRun,studio,'g'));
assert.match(later,/계정 인증 필요/); assert.match(later,/재실행하지/);
assert.match(runStatus({State:'suspended',Result:{Class:'retryable_failure',DecisionReason:'replay_unsafe'}}),/재실행하지/);
assert.match(runStatus({State:'failed',Result:{Class:'retryable_failure',DecisionReason:'retry_exhausted'}}),/한도 도달/);
assert.match(runStatus({State:'suspended',Result:{Class:'parked',Reason:'gate_repair_required'}}),/검증 수정/);
assert.match(runStatus({State:'suspended',Result:{Class:'parked',Reason:'publication_confirmation_required'}}),/다시 게시하지/);
const recovered = data([], 'succeeded');
recovered.Runtime.Frontier.Nodes.n.State = 'skipped';
recovered.Runtime.Nodes.n = {Reasons:['template_replaced','conflict_repaired','integration_reentry'].map(Code=>({Code}))};
assert.doesNotMatch(taskStatus(goal,'t',recovered).text,/미분류|확인 필요/);
const readiness = data(['parked']);
readiness.Runtime.Frontier.Nodes.n.State = 'parked';
readiness.Runtime.Nodes.n = {Reasons:[{Code:'integration_readiness_required'}]};
assert.match(taskStatus(goal,'t',readiness).text,/통합 확인 필요/);
assert.doesNotMatch(taskStatus(goal,'t',readiness).text,/이유 미확인/);

// The whole pipeline stays visible; historical success cannot hide a new round.
const progressGoal = { Bundle: { Project: 'p', ID: 'g', Graph: { ID: 'gg', Revision: 1 }, Tasks: [{ ID: 't', Graph: {
  Nodes: [{ ID: 'impl', Key: 'implement' }, { ID: 'old', Key: 'opaque/review' }, { ID: 'current', Key: 'opaque/review' }, { ID: 'future', Key: 'publish_integration' }],
  Development: { Nodes: [
    { ID: 'old', Stage: 'review', BranchID: 'main', Round: 1 },
    { ID: 'current', Stage: 'review', BranchID: 'main', Round: 2 },
  ] },
} }] } };
const progressRuntime = { Snapshot: { Bundle: progressGoal.Bundle }, Tasks: { t: 'active' }, Frontier: { Nodes: {
  impl: { Task: 't', State: 'succeeded' }, old: { Task: 't', State: 'succeeded' }, current: { Task: 't', State: 'running' }, future: { Task: 't', State: 'pending' },
} } };
assert.deepEqual(taskProgress(progressGoal, 't', progressRuntime).map(({ stage, state }) => [stage, state]), [
  ['구현', 'succeeded'], ['독립 검토', 'running'], ['통합 게시', 'pending'],
]);
progressRuntime.Frontier.Nodes.current.State = 'pending';
assert.equal(taskProgress(progressGoal, 't', progressRuntime)[1].state, 'pending');
progressRuntime.Frontier.Nodes.current.State = 'parked';
assert.equal(taskProgress(progressGoal, 't', progressRuntime)[1].state, 'parked');
for (const node of Object.values(progressRuntime.Frontier.Nodes)) node.State = 'succeeded';
progressRuntime.Tasks.t = 'succeeded';
assert.equal(taskProgress(progressGoal, 't', progressRuntime).length, 3);
assert.ok(taskProgress(progressGoal, 't', progressRuntime).every(step => step.state === 'succeeded'));
assert.ok(taskProgress(progressGoal, 't').every(step => step.state === 'unknown'));
const staleProgress = structuredClone(progressRuntime); staleProgress.Snapshot.Bundle.Graph.Revision++;
assert.ok(taskProgress(progressGoal, 't', staleProgress).every(step => step.state === 'unknown'));
progressGoal.Bundle.Tasks[0].Graph.Development.Nodes[0].Retired = true;
progressRuntime.Frontier.Nodes.old.State = 'running';
assert.equal(taskProgress(progressGoal, 't', progressRuntime)[1].state, 'succeeded');
