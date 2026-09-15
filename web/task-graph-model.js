// Presentation relations only. Neither layout nor reachability grants admission.
export const taskIdentity = (goal, task) => JSON.stringify([goal, task]);

export function selectEndpoint(selected, identity) {
  if (selected.has(identity)) selected.delete(identity);
  else selected.add(identity);
}

export function relations(bundle, task) {
  const walk = reverse => {
    const seen = new Set([task]), pending = [task];
    while (pending.length) {
      const current = pending.pop();
      for (const edge of bundle.Edges || []) {
        const from = reverse ? edge.To : edge.From, to = reverse ? edge.From : edge.To;
        if (from === current && !seen.has(to)) { seen.add(to); pending.push(to); }
      }
    }
    seen.delete(task);
    return seen;
  };
  const before = walk(true), after = walk(false);
  return {
    before: bundle.Tasks.filter(t => before.has(t.ID)).map(t => t.ID),
    after: bundle.Tasks.filter(t => after.has(t.ID)).map(t => t.ID),
    parallel: bundle.Tasks.filter(t => t.ID !== task && !before.has(t.ID) && !after.has(t.ID)).map(t => t.ID),
  };
}

export function runtimeReasons(runtime, task) {
  return [...new Set(Object.entries(runtime.Frontier?.Nodes || {}).filter(([, n]) => n.Task === task)
    .flatMap(([id, n]) => nodeReasons(runtime, id, n)))];
}
function nodeReasons(runtime, id, node) {
  const transitions = ['claimed', 'retry_wait', 'result_accepted', 'resumed', 'ref_confirmed', 'integration_ready', 'development_expansion', 'operator_review_triage', 'template_replaced', 'conflict_repaired', 'integration_reentry'];
  return [...(node.Reasons || []), ...(runtime.Nodes?.[id]?.Reasons || []).filter(r => !transitions.includes(r.Code))].map(r => r.Code);
}

const lifecycleLabels = { pending: '대기', active: '진행 중', running: '실행 중', parked: '중단 · 확인 필요', succeeded: '완료', failed: '실패', skipped: '건너뜀', superseded: '새 작업으로 대체됨' };
export const lifecycleLabel = state => lifecycleLabels[state] || '상태 미확인';
export const stageLabel = value => ({ implement: '구현', review: '독립 검토', fix: '수정', prepare: '통합 준비', 'prepare-integration': '통합 준비', prepare_integration: '통합 준비', gate: '구조 검사', 'structural-gate': '구조 검사', structural_gate: '구조 검사', publish: '게시', publish_integration: '통합 게시', integrate: '통합', input: '작업 준비', 'maestro-conductor': '예외 조정' })[String(value || '').toLowerCase().replace(/^development\./, '')] || '작업 단계';
export const nodeStage = (graph, node) => graph?.Development?.Nodes?.find(binding => binding.ID === node?.ID)?.Stage || node?.Key;

// Summarize declared stages, retaining only the latest live round per branch.
// This is a presentation sequence, not a replacement for Flow dependencies.
export function taskProgress(goal, task, runtime) {
  const bundle = runtime?.Snapshot?.Bundle;
  const matching = bundle?.Project === goal.Bundle.Project && bundle?.ID === goal.Bundle.ID && bundle?.Graph?.ID === goal.Bundle.Graph.ID && bundle?.Graph?.Revision === goal.Bundle.Graph.Revision;
  const graph = (matching ? bundle : goal.Bundle).Tasks?.find(item => item.ID === task)?.Graph;
  const order = ['작업 준비', '구현', '수정', '통합 준비', '구조 검사', '독립 검토', '통합 게시', '게시'];
  const stages = new Map();
  for (const node of graph?.Nodes || []) {
    const binding = graph.Development?.Nodes?.find(item => item.ID === node.ID);
    if (binding?.Retired) continue;
    const key = String(binding?.Stage || node.Key || '').split('/').at(-1);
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
    return { stage, state, text: `${stage} · ${lifecycleLabel(state)}` };
  });
}
const reasonLabels = {
  waiting_dependency: '선행 대기 · 선행 작업의 완료를 기다리세요.',
  dependency_failed: '선행 작업 실패 · 선행 작업 상세에서 복구 근거를 확인하세요.',
  quarantine_wait: '미정산 실행 대기 · 개발 세션에서 효과를 확인하세요. 확인 전 재실행하지 마세요.',
  upstream_failed: '선행 작업 실패 · 선행 작업 상세에서 복구 근거를 확인하세요.',
  upstream_skipped: '선행 작업 건너뜀 · 작업 구성을 확인하세요.',
  branch_not_selected: '선택되지 않은 경로입니다.',
  capacity_wait: '자원 대기 · 사용 중인 실행이 끝난 뒤 새로고침하세요.',
  resource_wait: '자원 대기 · 작업 공간이나 계정의 점유 해제를 기다리세요.',
  integration_wait: '통합 대기 · 개발 세션에서 통합 순서와 확인 결과를 조회하세요.',
  execution_paused: '사용자 일시정지 · 승인 범위에서 재개할 수 있습니다. 진행 중인 실행은 즉시 취소되지 않습니다.',
  budget_exhausted: '예산 소진 · 실행 설정과 개발 세션의 예산·재개 승인을 확인하세요. 설정 저장만으로 충전되지 않습니다.',
  execution_budget_exhausted: '예산 제한 · 실행 설정을 확인하세요. 설정 저장만으로 기존 실행의 예산이 충전되지 않습니다.',
  effect_unknown: '실행 효과 확인 필요 · 작업 상세에서 종료 근거와 복구 동작을 확인하세요. 확인 전 재실행하지 마세요.',
  slot_quarantined: '실행 자원 확인 필요 · 개발 세션에서 정산 근거를 확인하세요. 확인 전 재실행하지 마세요.',
  replay_unsafe: '안전한 재실행 미확인 · 개발 세션에서 효과를 확인하세요. 확인 전 재실행하지 마세요.',
  retry_wait: '재시도 대기 · 안전성이 확인된 재시도 시간을 기다리세요.',
  retry_exhausted: '재시도 한도 도달 · 개발 세션에서 복구 계획을 확인하세요.',
  round_exhausted: '검토·수정 한도 도달 · 개발 세션에서 재개 조건을 확인하세요.',
  context_capacity_exceeded: '컨텍스트 한도 초과 · 실행 상세와 모델·컨텍스트 설정을 확인하세요. 일시정지 해제로 해결되지 않습니다.',
  authentication_failed: '계정 인증 필요 · 설정의 계정에서 다시 로그인하세요.',
  execution_scope_required: '실행 승인 필요 · 종료점을 선택하고 승인 범위를 확인하세요.',
  execution_scope_excluded: '승인 범위 밖 · 실행하려면 종료점을 선택하고 범위 변경을 승인하세요.',
  execution_policy_required: '실행 설정 승인 필요 · 설정에서 실행 조건을 확인하세요.',
  integration_readiness_required: '통합 확인 필요 · 개발 세션에서 검토와 게시 준비 근거를 확인하세요.',
  integration_conflict: '통합 충돌 · 개발 세션에서 충돌 복구 결과를 확인하세요.',
  gate_repair_required: '검증 수정 필요 · 작업 상세에서 검증 보고서와 수정 승인을 확인하세요.',
  fatal_failure: '실행 실패 · 상세에서 실패 근거와 복구 계획을 확인하세요.',
  context_evidence_unavailable: '컨텍스트 근거 부족 · 모델과 컨텍스트 구성을 확인하세요. 같은 요청을 반복하지 마세요.',
  preparation_unavailable: '실행 준비 확인 필요 · 역할·모델과 개발 세션의 준비 오류를 확인하세요.',
  admission_failed: '실행 조건 확인 필요 · 실행 설정과 개발 세션의 승인·역할·경로 구성을 확인하세요.',
  waiting: '같은 실행에서 재개 조건 확인 대기 · 저장된 호출·Tool 결과와 용량·예산을 확인합니다.',
  quota_unavailable: '계정 사용 한도 대기 · 사용량과 복구 시각을 확인하세요.',
  execution_reconciliation_required: '같은 실행에서 정산 대기 · 원격 효과와 사용량 확인 전에는 다시 보내지 않습니다.',
  invalid_argument: 'Tool 인자 오류 · 작업 로그의 필드 근거를 보고 같은 실행에서 고친 호출을 보내세요.',
  unknown_tool: '알 수 없는 Tool · 허용된 Tool만 사용하세요.',
  permission_denied: 'Tool 권한 거절 · 현재 역할과 허용 목록을 확인하고 같은 실행에서 허용된 Tool을 사용하세요.',
  not_executed: '실행하지 않음 · 원인 호출이 거절되어 이 호출은 시작하지 않았습니다.',
  malformed_call_binding: '호출 연결 손상 · 원 응답을 보존하고 유효한 native 호출로 다시 보내세요.',
  tool_capability_unavailable: 'Studio Tool 실행 능력 없음 · broker 연결과 구성을 확인하세요. 같은 인자 반복으로 해결되지 않습니다.',
  tool_definition_conflict: 'Tool 정의 충돌 · 같은 이름의 정의를 구성에서 맞추세요. 모델 인자 교정으로 해결되지 않습니다.',
  tool_processing_uncommitted: 'Tool 처리 결과 저장 실패 · 같은 거절을 다시 연결합니다. 다음 모델 요청으로 넘어가지 않습니다.',
  rate_limited: '제공자 사용 한도 · 계정의 사용량과 복구 시각을 확인하세요. 효과 정산 여부는 별도로 확인해야 합니다.',
  provider_failure: '제공자 오류 관측 · 실행 상세에서 응답과 효과 정산을 확인하세요.',
  invalid_request: '모델 요청 확인 필요 · 역할·모델 설정과 실행 상세의 오류 근거를 확인하세요.',
  gate_approval: '검증 승인 대기 · 개발 세션에서 현재 검증 후보와 실행 권한을 확인하세요.',
  publication_confirmation_required: '게시 결과 확인 필요 · 개발 세션에서 정확한 대상 ref를 확인하세요. 다시 게시하지 마세요.',
  development_input: '작업 입력 확인 필요 · 개발 세션에서 실행할 작업 자료를 확인하세요.',
  review_triage: '검토 확인 대기 · 개발 세션에서 지적사항과 수정 분류를 확인하세요.',
  account_authentication_required: '계정 인증 필요 · 계정 설정에서 로그인 상태를 확인하세요.',
  account_configuration_required: '계정 설정 확인 필요 · 활성 상태·사용 모델·호출 설정을 확인하세요.',
  account_credentials_unavailable: '계정 연결 확인 필요 · 계정 설정에서 인증과 연결 오류를 확인하세요.',
  credential_refresh_unknown: '인증 갱신 결과 확인 필요 · 계정의 갱신 기록을 확인하세요. 확인 전 다시 실행하지 마세요.',
  active_run: '실행 중인 내부 단계가 있습니다.',
  parked: '중단 이유 미확인 · 작업 상세에서 원래 실행과 복구 가능 여부를 확인하세요.',
};
export const reasonText = code => reasonLabels[code] || '미분류 이유 · 실행 상세의 원본 근거를 확인하세요.';

// A Run's diagnostics are joined by exact owner identity. Old attempts never
// become the current Task's cause, and HTTP auth failures never authorize replay.
export function runDiagnostics(run, studio, goal) {
  if (studio?.Status !== 'ok') return [];
  return (studio.Data?.Runs || []).filter(agent => agent.NodeRun === run.Run && agent.Goal === goal && agent.Task === run.Task && agent.Node === run.Node)
    .flatMap(agent => [...(agent.WaitReasons || []), ...(agent.PreparationReasons || []), ...(agent.SelectionFailures || []).map(d => d.Reason), ...(agent.Diagnostics || []).map(d => {
      if (d.Status === 401 || d.ErrorType === 'authentication_error' || d.ErrorCode === 'invalid_api_key') return 'authentication_failed';
      if (d.ErrorCode === 'context_length_exceeded') return 'context_capacity_exceeded';
      if (d.Status === 429) return 'rate_limited';
      if (d.Status >= 500) return 'provider_failure';
      return 'invalid_request';
    })]);
}

const unsafeCodes = ['effect_unknown', 'slot_quarantined', 'quarantine_wait', 'replay_unsafe'];
const terminalTasks = ['succeeded', 'failed', 'skipped'];
function uniqueReasons(reasons) {
  const unsafe = reasons.some(code => unsafeCodes.includes(code));
  return [...new Set(reasons)].filter(code => !(unsafe && code === 'retry_wait') && !(code === 'slot_quarantined' && reasons.includes('effect_unknown')));
}
function resultReasons(run, detail = run.Result) {
  const codes = [];
  if (run.SlotState === 'quarantined' || detail?.EffectState === 'unknown' || detail?.Class === 'effect_unknown') codes.push('effect_unknown');
  if (detail?.Class && !['success', 'retryable_failure', 'parked', 'effect_unknown'].includes(detail.Class)) codes.push(detail.Class);
  if (detail?.Reason && !['completed', 'interrupted', 'cancelled', 'budget_exhausted'].includes(detail.Reason)) codes.push(detail.Reason);
  const decision = detail?.DecisionReason || run.Result?.DecisionReason;
  if (decision && !['parked', 'result_accepted'].includes(decision)) codes.push(decision);
  return uniqueReasons(codes);
}

// One Flow transaction supplies lifecycle, current Run identity and admission
// fences. Studio diagnostics are a separately identified peer observation.
export function taskStatus(goal, task, data, studio) {
  const runtime = data?.Runtime, b = runtime?.Snapshot?.Bundle;
  const matching = b?.Project === goal.Bundle.Project && b?.ID === goal.Bundle.ID && b?.Graph?.ID === goal.Bundle.Graph.ID && b?.Graph?.Revision === goal.Bundle.Graph.Revision;
  const state = matching ? runtime.Tasks?.[task] : goal.Tasks?.[task];
  let reasons = matching ? runtimeReasons(runtime, task).filter(code => code !== 'result_accepted') : [];
  if (matching) {
    const current = (data.Runs || []).filter(run => {
      const nodeState = runtime.Frontier?.Nodes?.[run.Node]?.State;
      return run.Task === task && runtime.Nodes?.[run.Node]?.LatestRun === run.Run && !['pending', 'succeeded', 'skipped'].includes(nodeState) && state !== 'succeeded';
    });
    const specific = current.flatMap(run => [...resultReasons(run), ...runDiagnostics(run, studio, b.ID)]);
    const unresolved = Object.entries(runtime.Frontier?.Nodes || {}).some(([id, node]) => node.Task === task && node.State === 'parked' && !nodeReasons(runtime, id, node).some(code => code !== 'parked') && !current.some(run => run.Node === id && (resultReasons(run).length || runDiagnostics(run, studio, b.ID).length)));
    if (!unresolved && (specific.length || reasons.some(code => code !== 'parked'))) reasons = reasons.filter(code => code !== 'parked');
    reasons.push(...specific);
    if (!terminalTasks.includes(state)) {
      reasons.push(...(data.Admission?.[task] || []).map(r => r.Code));
      const member = data.Scope?.Members?.some(ref => ref.Goal === b.ID && ref.Task === task);
      if (!data.Scope?.Revision) reasons.push('execution_scope_required');
      else if (!member) reasons.push('execution_scope_excluded');
      else if (data.Control?.Paused) reasons.push('execution_paused');
    }
    if (Object.entries(runtime.Frontier?.Nodes || {}).some(([id, node]) => node.Task === task && runtime.Nodes?.[id]?.SlotState === 'quarantined')) reasons.unshift('slot_quarantined');
  }
  const codes = uniqueReasons(reasons);
  const explanation = codes.length ? codes.map(reasonText).join(' ') : state === 'parked' ? reasonText('parked') : matching ? (terminalTasks.includes(state) ? '현재 작업 결과입니다.' : '보고된 대기 이유 없음 · 시작 가능 여부는 실행 시 다시 확인합니다.') : '대기 이유 조회 전 또는 조회 실패 · 상세를 열거나 목록을 새로고침하세요.';
  const names = codes.map(code => reasonText(code).split(' · ')[0]);
  const compact = names.slice(0, 2).join(' / ') + (names.length > 2 ? ` 외 ${names.length - 2}개` : '');
  return { state, codes, summary: `${lifecycleLabel(state)}${codes.length ? ` · ${compact}` : state === 'parked' ? ' · 이유 미확인' : ''}`, text: `${lifecycleLabel(state)} · ${explanation}` };
}

export function runStatus(run, detail = run.Result, diagnostics = []) {
  const codes = uniqueReasons([...resultReasons(run, detail), ...diagnostics]);
  const label = ({ running: '실행 중', claimed: '실행 준비 중', succeeded: '실행 완료', failed: '실행 실패 · 작업 상태와 복구 방법을 확인하세요.', suspended: '실행 중단', interrupted: '실행 끊김 · 효과 확인 전 재실행하지 마세요.' })[run.State] || '실행 상태 미확인';
  return codes.length ? `${label} · ${codes.map(code => code === 'retry_wait' ? '이 시도는 안전한 재시도 대기로 정산됐습니다. 현재 재시도 여부는 작업 상태를 확인하세요.' : reasonText(code)).join(' ')}` : run.State === 'suspended' ? `${label} · 이유 미확인 · 상세에서 원본 근거와 재개 조건을 확인하세요.` : label;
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
