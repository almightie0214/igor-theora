import { ownerProjectionStatus, wakeDescription } from './projection-status.js';

// Presentation relations only. Neither layout nor reachability grants admission.
export const taskIdentity = (goal, task) => JSON.stringify([goal, task]);
const taskOrder = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' });
export const sortTasks = tasks => [...tasks].sort((a, b) => taskOrder.compare(a.Key || a.ID, b.Key || b.ID));

export function predecessorTasks(bundle, task) {
  const result = new Set(), pending = [task];
  while (pending.length) {
    const next = pending.pop();
    for (const edge of bundle.Edges || []) if (edge.To === next && !result.has(edge.From)) {
      result.add(edge.From);
      pending.push(edge.From);
    }
  }
  return result;
}

const lifecycleLabels = { pending: '대기', active: '진행 중', running: '실행 중', parked: '중단 · 확인 필요', succeeded: '완료', failed: '실패', skipped: '건너뜀', superseded: '새 작업으로 대체됨' };
export const lifecycleLabel = state => lifecycleLabels[state] || '상태 미확인';
export const stageLabel = value => ({ implement: '모델 구현', finalize_implementation: '구현 결과 저장', review: '독립 검토', fix: '모델 수정', prepare: '통합 준비', 'prepare-integration': '통합 준비', prepare_integration: '통합 준비', gate: '구조 검사', 'structural-gate': '구조 검사', structural_gate: '구조 검사', publish: '게시', publish_integration: '통합 게시', integrate: '통합', input: '작업 준비', 'maestro-conductor': '예외 조정', 'budget-conductor': '예산 확인', 'token-assessment': '예산 확인', token_assessment: '예산 확인', triage: '검토 결과 분류', conflict_analysis: '충돌 원인 조사', 'conflict-analysis': '충돌 원인 조사', conflict_repair: '충돌 수정', 'conflict-repair': '충돌 수정', investigation: '원인 조사', prerequisite: '선행 작업 복구' })[String(value || '').toLowerCase().replace(/^development[./]/, '')] || `기타 · ${value || '단계 미확인'}`;
export const nodeStage = (graph, node) => graph?.Development?.Nodes?.find(binding => binding.ID === node?.ID)?.Stage || node?.Key;

export const userStages = [
  { key: 'implementation', label: '구현' },
  { key: 'verification', label: '검증' },
  { key: 'review', label: '검토' },
  { key: 'correction', label: '수정' },
  { key: 'integration', label: '통합' },
];

const userStageKeys = {
  input: 'implementation', implement: 'implementation', finalize_implementation: 'implementation',
  prepare_integration: 'verification', structural_gate: 'verification',
  review: 'review', triage: 'review', review_triage: 'review',
  fix: 'correction', publish_integration: 'integration',
};

export function userStage(value) {
  const stage = String(value || '').toLowerCase().replace(/^development[./]/, '').replaceAll('-', '_').split('/').at(-1);
  const key = userStageKeys[stage] || 'unknown';
  return key === 'unknown' ? { key, label: '알 수 없는 단계' } : userStages.find(item => item.key === key);
}

export function taskStageProgress(goal, task, runtime) {
  const bundle = runtime?.Snapshot?.Bundle;
  const matching = bundle?.Project === goal.Bundle.Project && bundle?.ID === goal.Bundle.ID && bundle?.Graph?.ID === goal.Bundle.Graph.ID && bundle?.Graph?.Revision === goal.Bundle.Graph.Revision;
  const graph = (matching ? bundle : goal.Bundle).Tasks?.find(item => item.ID === task)?.Graph;
  const stages = new Map(userStages.map(stage => [stage.key, []]));
  for (const node of graph?.Nodes || []) {
    const binding = graph.Development?.Nodes?.find(item => item.ID === node.ID);
    if (binding?.Retired) continue;
    const stage = userStage(binding?.Stage || node.Key);
    const live = matching ? runtime.Frontier?.Nodes?.[node.ID] : undefined;
    const state = stage.key === 'unknown' ? 'unknown' : live?.Task === task ? live.State || 'unknown' : 'unknown';
    if (!stages.has(stage.key)) stages.set(stage.key, []);
    stages.get(stage.key).push(state);
  }
  const order = [...userStages, { key: 'unknown', label: '알 수 없는 단계' }];
  return order.filter(stage => stage.key !== 'unknown' || stages.has(stage.key)).map(stage => {
    const states = stages.get(stage.key) || [];
    const state = ['running', 'active', 'parked', 'failed', 'pending', 'unknown', 'succeeded', 'skipped'].find(value => states.includes(value)) || 'unknown';
    return { stage: stage.key, label: stage.label, state, text: `${stage.label} · ${states.length ? lifecycleLabel(state) : '단계 근거 없음'}` };
  });
}

// Summarize declared stages, retaining only the latest live round per branch.
// This is a presentation sequence, not a replacement for Flow dependencies.
export function taskProgress(goal, task, runtime) {
  const bundle = runtime?.Snapshot?.Bundle;
  const matching = bundle?.Project === goal.Bundle.Project && bundle?.ID === goal.Bundle.ID && bundle?.Graph?.ID === goal.Bundle.Graph.ID && bundle?.Graph?.Revision === goal.Bundle.Graph.Revision;
  const graph = (matching ? bundle : goal.Bundle).Tasks?.find(item => item.ID === task)?.Graph;
  const order = ['작업 준비', '모델 구현', '모델 수정', '구현 결과 저장', '통합 준비', '구조 검사', '독립 검토', '통합 게시', '게시'];
  const stages = new Map();
  for (const node of graph?.Nodes || []) {
    const binding = graph.Development?.Nodes?.find(item => item.ID === node.ID);
    if (binding?.Retired) continue;
    const key = String(binding?.Stage || node.ExecutorKey || node.Key || '').replace(/^development[./]/, '').split('/').at(-1);
    const stage = key === 'triage' ? '독립 검토' : stageLabel(key);
    const live = matching ? runtime.Frontier?.Nodes?.[node.ID] : undefined;
    const state = live?.Task === task ? live.State || 'unknown' : 'unknown';
    if (!stages.has(stage)) stages.set(stage, new Map());
    const branches = stages.get(stage), branch = binding?.BranchID || node.ID;
    const round = binding?.Round || 0, previous = branches.get(branch);
    if (!previous || round > previous.round) branches.set(branch, { round, states: [state] });
    else if (round === previous.round) previous.states.push(state);
  }
  return [...stages].sort(([a], [b]) => (order.indexOf(a) < 0 ? 99 : order.indexOf(a)) - (order.indexOf(b) < 0 ? 99 : order.indexOf(b))).map(([stage, branches]) => {
    const states = [...branches.values()].flatMap(branch => branch.states);
    const state = ['running', 'parked', 'failed', 'pending', 'unknown', 'succeeded', 'skipped'].find(value => states.includes(value)) || 'unknown';
    const help = { '구현 결과 저장': '검토 전 구현 커밋을 저장합니다. 최종 통합 완료가 아닙니다.', '통합 준비': '최신 통합 브랜치에 적용할 후보를 준비합니다.', '통합 게시': '구조 검사와 독립 검토를 통과한 커밋을 게시합니다.' }[stage];
    return { stage, state, text: `${stage} · ${lifecycleLabel(state)}${help ? ` · ${help}` : ''}` };
  });
}

const terminalTasks = ['succeeded', 'failed', 'skipped'];

// Primary Task presentation uses current execution-owner facts, not Run history.
export function taskExecutionShape(owner, freshness) {
  const shape = owner?.Shape;
  if (freshness !== 'current' || !shape) {
    const summary = freshness === 'stale' ? '상태 미확인 · stale' : '상태 확인 불가';
    return { state: 'unknown', selected: false, summary, text: `${summary} · 실행 owner를 새로 조회하세요.` };
  }
  const state = shape.Completed ? 'succeeded' : shape.Active ? 'active' : 'pending';
  let summary = shape.Completed ? '완료' : shape.Active ? '실행 중' : ({
    execution_held: '정지됨', execution_paused: '일시정지', not_selected: '시작 전',
  }[shape.Reason] || '대기');
  const evidence = [shape.Reason, shape.Owner && `담당: ${shape.Owner}`, shape.WakeCondition && `재평가: ${shape.WakeCondition}`].filter(Boolean).join(' · ');
  const unavailable = shape.DetailsStatus && shape.DetailsStatus !== 'ok' ? ` · 상세 ${shape.DetailsStatus}` : '';
  if (unavailable) summary += ' · 상세 미확인';
  return { state, selected: shape.Selected, summary, text: `${summary}${shape.Selected ? ' · 실행 범위' : ''} · ${evidence}${unavailable}` };
}

const accountReasonLabels = {
  account_authentication_required: '인증 확인 필요', account_credentials_unavailable: 'credential 확인 필요', credential_refresh_unknown: 'credential 갱신 확인 필요',
  catalog_refresh_required: 'catalog 새로고침 필요', model_capability_options_unavailable: '모델 지원 확인 필요', quota_unavailable: 'quota 소진', quota_observation_required: 'quota 조회 필요', quota_reset_required: 'quota reset 확인 필요',
  rate_limited: '일시 제한 확인 필요', settlement_confirmation_required: '정산 확인 필요',
};

export function accountBlockerMessages(briefing) {
  const blockers = briefing?.AccountBlockers || [];
  const names = new Map();
  for (const blocker of blockers) names.set(blocker.Name || '등록된 계정 없음', (names.get(blocker.Name || '등록된 계정 없음') || 0) + 1);
  const messages = blockers.map(blocker => {
    const name = blocker.Name || '등록된 계정 없음';
    const identity = names.get(name) > 1 && blocker.Reference ? `${name} (${blocker.Reference})` : name;
    return `${identity}: ${accountReasonLabels[blocker.Reason] || '계정 상태 확인 필요'} · 다음 행동 ${blocker.NextAction || 'review_account_state'}`;
  });
  if (!messages.length && ['query_failed', 'not_found', 'stale'].includes(briefing?.AccountDetails)) messages.push(`계정 차단 상세 ${briefing.AccountDetails}`);
  return messages;
}

// Status text and navigation consume the owner-composed briefing. The browser
// never derives recovery meaning from reason strings or grants execution.
export function taskStatus(goal, task, projection) {
	const flow = projection?.Flow, bundle = flow?.Data?.Runtime?.Snapshot?.Bundle;
	if (flow?.Status && flow.Status !== 'ok') {
	  const message = ownerProjectionStatus('Flow', flow);
	  return { state: goal.Tasks?.[task], codes: [], interruptions: [], surfaces: [], summary: lifecycleLabel(goal.Tasks?.[task]), text: `${lifecycleLabel(goal.Tasks?.[task])} · ${message}` };
	}
  const matching = flow?.Status === 'ok' && !flow.Stale && bundle?.Project === goal.Bundle.Project && bundle?.ID === goal.Bundle.ID && bundle?.Graph?.ID === goal.Bundle.Graph.ID && bundle?.Graph?.Revision === goal.Bundle.Graph.Revision;
	const briefings = matching ? (projection.Briefings || []).filter(item => item.Task === task) : [];
	const state = goal.Tasks?.[task];
	const interruptions = [...new Map(briefings.flatMap(item => item.Interruptions || []).map(item => [`${item.Run || 'task'}\u0000${item.Stage || ''}\u0000${item.Cause || ''}`, item])).values()];
  const accountDetails = [...new Set(briefings.flatMap(accountBlockerMessages))];
  const codes = [...new Set(interruptions.map(item => item.Cause).filter(Boolean))];
  const titles = interruptions.map(item => item.Title || '중단 근거 확인 필요');
  const compact = titles.slice(0, 2).join(' / ') + (titles.length > 2 ? ` 외 ${titles.length - 2}개` : '');
  const explanation = interruptions.length
	  ? [...interruptions.map(item => `${item.Title || '중단 근거 확인 필요'} · ${item.Detail || 'owner 상세를 확인하세요.'} 현재 담당: ${item.Owner || '미연결'}. 다음 행동: ${item.NextAction || '미연결'}. 재평가 조건: ${wakeDescription(item.Wake)}.`), ...accountDetails].join(' ')
    : matching ? (terminalTasks.includes(state) ? '현재 owner 결과입니다.' : 'owner가 보고한 중단 없음 · 새 실행 가능 여부는 현재 조건에서 다시 검증합니다.') : projection ? ownerProjectionStatus('Flow', flow) || '현재 Flow 목록 상태입니다. execution owner 근거는 사용할 수 없습니다.' : 'execution owner 근거 조회 전 · 상세를 열거나 목록을 새로고침하세요.';
  return { state, codes, interruptions, surfaces: [...new Set(interruptions.map(item => item.Surface).filter(Boolean))], summary: `${lifecycleLabel(state)}${compact ? ` · ${compact}` : ''}`, text: `${lifecycleLabel(state)} · ${explanation}` };
}

export function runStatus(run, interruptions = []) {
  const label = ({ running: '실행 중', claimed: '실행 준비 중', succeeded: '실행 완료', failed: '실행 실패', suspended: '실행 중단', interrupted: '실행 끊김' })[run.State] || '실행 상태 미확인';
  return interruptions.length ? `${label} · ${interruptions.map(item => `${item.Title || item.Cause} · ${item.Detail || 'owner 근거를 확인하세요.'}`).join(' ')}` : label;
}

// Adjacent columns connect within their gap. Longer edges use separate lanes
// above every card, with dedicated side channels and distinct destination ports.
export function graphLayout(bundle, heights = new Map()) {
  const layers = graphLayers(bundle), columns = new Map();
  layers.forEach((layer, col) => layer.forEach(task => columns.set(task.ID, col)));
  const edges = (bundle.Edges || []).filter(e => columns.has(e.From) && columns.has(e.To));
  const detours = edges.filter(e => columns.get(e.To) !== columns.get(e.From) + 1);
  const gap = 54 + detours.length * 12, top = 64 + detours.length * 16;
  const cardHeight = task => Math.max(124, heights.get(task.ID) || 0);
  const columnHeight = layer => layer.reduce((sum, task) => sum + cardHeight(task) + 46, -46);
  const contentHeight = Math.max(294, ...layers.map(columnHeight));
  const positions = new Map();
  layers.forEach((layer, col) => {
    const parentCenter = task => {
      const parents = edges.filter(e => e.To === task.ID).map(e => positions.get(e.From)).filter(Boolean);
      return parents.length ? parents.reduce((sum, p) => sum + p.y + p.height / 2, 0) / parents.length : 0;
    };
    layer.sort((a, b) => parentCenter(a) - parentCenter(b));
    let y = top + (contentHeight - columnHeight(layer)) / 2;
    for (const task of layer) {
      const height = cardHeight(task);
      positions.set(task.ID, { x: col * (184 + gap) + 25, y, width: 184, height });
      y += height + 46;
    }
  });
  const port = (edge, key) => {
    const siblings = edges.filter(e => e[key] === edge[key]);
    const height = positions.get(edge[key]).height;
    return siblings.length === 1 ? height / 2 : 20 + (height - 40) * (siblings.indexOf(edge) + 1) / (siblings.length + 1);
  };
  const routes = edges.map(edge => {
    const from = positions.get(edge.From), to = positions.get(edge.To);
    const start = { x: from.x + from.width, y: from.y + port(edge, 'From') };
    const end = { x: to.x - 5, y: to.y + port(edge, 'To') };
    const lane = detours.indexOf(edge);
    const middle = (start.x + end.x) / 2;
    if (lane < 0) return { edge, path: `M ${start.x} ${start.y} C ${middle} ${start.y} ${middle} ${end.y} ${end.x} ${end.y}` };
    const points = [start,
      { x: start.x + 12 + lane * 6, y: start.y },
      { x: start.x + 12 + lane * 6, y: 20 + lane * 16 },
      { x: end.x - 12 - lane * 6, y: 20 + lane * 16 },
      { x: end.x - 12 - lane * 6, y: end.y }, end];
    return { edge, path: roundedRoute(points) };
  });
  return { positions, routes, width: Math.max(1, layers.length) * (184 + gap), height: top + contentHeight + 40 };
}

function roundedRoute(points) {
  const near = (a, b) => {
    const distance = Math.hypot(b.x - a.x, b.y - a.y);
    const ratio = distance ? Math.min(6, distance / 2) / distance : 0;
    return `${a.x + (b.x - a.x) * ratio} ${a.y + (b.y - a.y) * ratio}`;
  };
  return `M ${points[0].x} ${points[0].y} ` + points.slice(1, -1).map((p, i) =>
    `L ${near(p, points[i])} Q ${p.x} ${p.y} ${near(p, points[i + 2])}`).join(' ') +
    ` L ${points.at(-1).x} ${points.at(-1).y}`;
}

export function graphLayers(bundle) {
  const remaining = new Set(bundle.Tasks.map(t => t.ID)), layers = [];
  while (remaining.size) {
    const layer = bundle.Tasks.filter(t => remaining.has(t.ID) && !(bundle.Edges || []).some(e => e.To === t.ID && remaining.has(e.From)));
    // Corrupt projections remain visible rather than hanging the browser.
    if (!layer.length) { layers.push(bundle.Tasks.filter(t => remaining.has(t.ID))); break; }
    layers.push(layer);
    for (const task of layer) remaining.delete(task.ID);
  }
  return layers;
}
