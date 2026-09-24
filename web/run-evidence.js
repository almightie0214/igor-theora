import { renderLogBody } from './log-presentation.js';
import { wakeDescription } from './projection-status.js';
// Public owner evidence is rendered as text. Private context and wire data are
// never fetched; result receipt presence alone is not a review/publish verdict.
export const text = (tag, value) => { const node = document.createElement(tag); if (value !== undefined) node.textContent = value; return node; };
export function output(value, label = '전체 출력') {
  const root = text('section'); root.className = 'readable-output';
  const body = String(value || '');
  if (body.length > 800) {
    root.append(text('pre', body.slice(0, 800) + '…'));
    const more = text('details'); more.append(text('summary', `${label} 펼치기 (${body.length.toLocaleString()}자)`), text('pre', body)); root.append(more);
  } else root.append(text('pre', body));
  const copy = text('button', '복사'); copy.type = 'button';
  copy.addEventListener('click', async () => {
    try { await navigator.clipboard.writeText(body); copy.textContent = '복사됨'; }
    catch { copy.textContent = '복사하지 못했습니다. 텍스트를 선택해 복사하세요.'; }
  }); root.append(copy); return root;
}
const eventLabels = new Map([['invocation', '모델 호출 기록'], ['usage', '사용량 기록'], ['selection_failure', '호출 준비 실패'], ['runtime_wait', '같은 실행의 계정·정산 대기'], ['call_confirmation', '호출 사후 확인 기록'], ['tool_processing', 'Tool 처리 결과'], ['submission_processing', 'Role 제출 처리 결과']]);
export const eventLabel = event => event?.Kind === 'progress'
  ? event.Reference === 'investigate' ? '같은 실패가 교정 뒤에도 반복되어 원인 조사를 요청했습니다.'
    : event.Reference === 'failure_correction' ? '같은 실패를 감지해 다음 모델 요청을 위한 구체적인 교정을 기록했습니다.'
      : '새 진전 근거가 없어 다음 모델 요청을 위한 교정을 기록했습니다.'
  : eventLabels.get(event?.Kind) || '진행 기록';
const outcomes = { pass: '검사 통과', fail: '검사 실패', review_passed: '독립 검토 통과', changes_requested: '수정 요청', published: '게시 완료', completed: '완료', success: '성공' };
export const outcomeLabel = value => outcomes[value] || '판정 미보고';

export function renderBriefing(panel, briefing) {
  const region = text('section'); region.className = 'execution-briefing'; region.setAttribute('aria-label', '작업 재개 briefing');
	region.append(text('h4', `작업 재개 briefing${briefing.Run ? ` · Run ${briefing.Run}` : ''}`));
  const facts = text('dl'), workspace = briefing.Workspace, budget = briefing.Budget, recovery = briefing.Recovery || {};
	const values = [
	  ['목표', briefing.Work?.Goal], ['작업', briefing.Work?.Task], ['작업 명세', briefing.Work?.Specification], ['현재 단계', briefing.Work?.Stage],
	  ['semantic round', briefing.Round || '해당 없음'], ['workflow attempt', briefing.AttemptReference ? `${briefing.AttemptReference} · ${briefing.AttemptState === 'current' ? '현재' : '과거'}` : '해당 없음'], ['node retry', briefing.NodeRetry || '미보고'],
    ['완료 조건', (briefing.Work?.Completion || []).join(', ')], ['남은 일', (briefing.Progress?.Remaining || []).join(', ')],
    ['검증된 완료물', (briefing.Progress?.Verified || []).map(item => item.Reference).join(', ')],
	  ['작업자 완료 주장', (briefing.Progress?.ModelClaims || []).join(', ')],
	  ['Studio checkpoint', briefing.Progress?.StudioCheckpoint?.Reference || '미보고'],
    ['workspace', workspace ? `${workspace.State} · ${workspace.Allocation} · 기준 ${workspace.BaseCommit || '미보고'} · HEAD ${workspace.HeadCommit || '미보고'} · ${workspace.Dirty ? '미커밋 변경 있음' : '미커밋 변경 없음 또는 관측 불가'}` : 'Studio owner 자료 없음'],
	  ['누적 사용량', budget ? `입력 ${budget.Input?.Unknown ? '미확인' : budget.InputTokens} · 출력 ${budget.Output?.Unknown ? '미확인' : budget.OutputTokens} · 추론 ${budget.Reasoning?.Unknown ? '미확인' : budget.ReasoningTokens ?? '미확인'} · 비용 ${budget.Cost?.Unknown ? '미확인' : budget.CostMicros ?? '미확인'} · 미확인 ${budget.UnknownUsage}` : 'Studio loop 자료 없음'],
	  ['승인·남은 budget', budget ? ['Input','Output','Reasoning','Cost'].map(key => `${key} 승인 ${budget[key]?.Approved ?? '무제한'} / 남음 ${budget[key]?.Remaining ?? '미확인'}${budget[key]?.Unknown ? ' (usage 미확인)' : ''}`).join(' · ') : 'Studio loop 자료 없음'],
	  ['budget 중단', budget?.Reason ? `${budget.Reason} · ${budget.Resumable ? '새 승인 Run으로 재개 가능' : '자동 재개 불가'} · ${budget.RemainingWork || '남은 일 미보고'}` : '중단 없음'],
	  ['복구 작업', recovery.Linked ? `${recovery.Total ?? (recovery.Runs || []).length}건 연결${recovery.Truncated ? ' · 일부만 표시' : ''}` : `${recovery.Status || '미보고'} · 연결된 복구 작업 없음`],
	  ['실행 lineage', `continuation ${briefing.History?.ContinuationRun || '없음'} · replaced ${(briefing.History?.ReplacedRuns || []).join(', ') || '없음'} / 전체 ${briefing.History?.ReplacedTotal ?? 0}${briefing.History?.Truncated ? ' · 일부만 표시' : ''} · budget ${briefing.History?.BudgetReference || '미보고'}`],
	  ['근거 범위', briefing.EvidenceSummary ? `input ${briefing.EvidenceSummary.Inputs}${briefing.EvidenceSummary.InputsTruncated ? ' (일부)' : ''} · verified ${briefing.EvidenceSummary.Verified}${briefing.EvidenceSummary.VerifiedTruncated ? ' (일부)' : ''} · effect ${briefing.EvidenceSummary.Effects}${briefing.EvidenceSummary.EffectsTruncated ? ' (일부)' : ''} · interruption ${briefing.EvidenceSummary.Interruptions}${briefing.EvidenceSummary.InterruptionsTruncated ? ' (일부)' : ''}` : '미보고'],
	  ['owner 관측', (briefing.Sources || []).map(source => `${source.Owner} ${source.Status || '미보고'} · revision ${digestText(source.Revision)} · ${source.ObservedAt || '시각 미보고'}${source.Stale ? ' · stale' : ''}${source.Retryable ? ' · retryable' : ''}`).join(' / ')],
	  ['원본 근거', [...(briefing.Work?.Inputs || []), ...(briefing.Progress?.Verified || [])].map(item => `${item.Reference}${item.Excerpt ? ` · ${item.Excerpt}` : ''}`).join(' · ')],
	  ['실행 권한', briefing.Revalidation?.ExecutionAuthority ? '있음' : '없음 · 적용 전 현재 Graph·권한·workspace·effect·budget 재검증 필요'],
  ];
  for (const [label, value] of values) facts.append(text('dt', label), text('dd', value || '미보고'));
  region.append(facts);
  for (const recoveryRun of recovery.Runs || []) {
    const card = text('section'); card.className = 'result-card';
    card.append(text('h5', `조사·복구 ${recoveryRun.Identity || ''}`));
    card.append(text('p', `원 장애 실행: ${recoveryRun.Source || '미보고'} · 조사 Node: ${recoveryRun.AnalysisNode || '등록 대기'}`));
    card.append(text('p', `관측 상태: ${recoveryRun.State || '미보고'} · 지휘 결과: ${recoveryRun.DecisionState || '조사 중'} · 현재 담당: ${recoveryRun.NextOwner || 'maestro-conductor'}`));
    card.append(text('p', `다음 행동: ${recoveryRun.DecisionAction || 'Conductor 조사'} · ${recoveryRun.DecisionReason || 'owner 근거와 현재 조건을 확인합니다.'}`));
    if (recoveryRun.DecisionAction === 'user_decision') card.append(text('p', '사용자 판단이 필요합니다. 이 제안은 실행 권한이나 원 작업의 성공을 뜻하지 않습니다.'));
    region.append(card);
  }
  for (const interruption of briefing.Interruptions || []) {
    const card = text('section'); card.className = 'result-card interruption-card';
    card.append(text('h5', interruption.Title || interruption.Cause || '중단 근거'));
    card.append(text('p', interruption.Detail || 'owner 상세를 확인하세요.'));
	card.append(text('p', `근거 실행: ${interruption.Run || 'Task'}${interruption.AgentRun ? ` / ${interruption.AgentRun}` : ''} · 현재 담당: ${interruption.Owner || '미연결'} · 영향: ${interruption.Impact || '미보고'}`));
	card.append(text('p', `다음 행동: ${interruption.NextAction || '미연결'} · 재평가 조건: ${wakeDescription(interruption.Wake)}`));
    if (interruption.Reported) card.append(text('p', `작업자 보고: ${interruption.Reported.Reason} · ${interruption.Reported.NextAction}`));
    region.append(card);
  }
  panel.append(region);
}

function digestText(value) {
  if (!Array.isArray(value) || !value.some(Boolean)) return '미보고';
  return value.slice(0, 6).map(byte => Number(byte).toString(16).padStart(2, '0')).join('');
}

export function renderOperations(panel, operations = []) {
  if (!operations.length) return;
  const region = text('section'); region.className = 'operation-protections'; region.setAttribute('aria-label', '보호 중인 작업과 자원');
  region.append(text('h4', '보호 중인 작업과 자원'));
  for (const operation of operations) {
    const card = text('section'); card.className = 'result-card operation-card';
    const attempt = operation.AttemptReference ? `${operation.AttemptReference} · ${operation.AttemptState === 'current' ? '현재' : '과거'} · ` : '';
    card.append(text('h5', `${attempt}${operation.Kind || 'operation'} · ${operation.ID}`));
    const facts = text('dl');
    for (const [label, value] of [['semantic round', operation.Round || '해당 없음'], ['node retry', operation.Ordinal || '미보고'], ['상태', operation.State], ['보호 자원', operation.Resource], ['근거', operation.Evidence], ['현재 owner', operation.OwnerState], ['필요한 확인', operation.RequiredConfirmation], ['허용된 다른 행동', (operation.AllowedActions || []).join(', ')]]) {
      facts.append(text('dt', label), text('dd', value || '미보고'));
    }
    card.append(facts); region.append(card);
  }
  panel.append(region);
}

export function renderResults(panel, detail, agent) {
  panel.append(text('h4', '선택한 시도의 변경과 검토 결과'));
  renderOperations(panel, detail.Operations);
  if (detail.Stop) {
    panel.append(text('h4', '업무 중단'), text('p', detail.Stop.Reason));
    for (const item of detail.Stop.Completed || []) panel.append(text('p', `완료: ${item}`));
    for (const item of detail.Stop.Remaining || []) panel.append(text('p', `남은 일: ${item}`));
    for (const item of detail.Stop.Evidence || []) panel.append(text('p', `근거: ${item}`));
    panel.append(text('p', `재개 조건: ${detail.Stop.ResumeCondition}`), text('p', `다음 행동: ${detail.Stop.NextAction}`));
  }
  if (agent?.Review) {
    const review = agent.Review;
    panel.append(text('p', '검토 대상 변경'), text('p', `구현 commit: ${review.ImplementationCommit} · 기준: ${review.Head} · 검토 후보: ${review.Commit}`));
    if (review.Report) {
      panel.append(text('p', `구조 검사: ${outcomeLabel(review.Report.Outcome)} · 주의사항 ${review.Report.SoftWarnings ?? '미보고'}건`));
      if (review.Report.Stdout) panel.append(output(review.Report.Stdout, '검사 보고서'));
      if (review.Report.Stderr) panel.append(output(review.Report.Stderr, '검사 오류'));
    }
    panel.append(text('p', '검토 대상 정보입니다. 최종 검토 판정은 아래 결과 기록으로 확인하세요.'));
  }
  if (detail.GateReport) panel.append(text('p', `구조 검사: ${outcomeLabel(detail.GateReport.Outcome)} · 개발 세션에서 수정할 내용을 확인하세요.`));
  for (const artifact of detail.Artifacts || []) {
    const kind = artifact.Binding.Type, evidence = artifact.Evidence;
    const card = text('section'); card.className = 'result-card';
    if (kind === 'flow.development.review_result' && evidence) {
      card.append(text('h4', evidence.Verdict === 'pass' ? '독립 검토 통과' : outcomeLabel(evidence.Verdict)));
      for (const finding of evidence.Findings || []) {
        card.append(text('h5', `${finding.Severity} · ${finding.Summary}`), text('p', `${finding.Path}:${finding.StartLine}–${finding.EndLine}`), output(finding.Detail, '검토 내용'));
      }
      if (!evidence.Findings?.length) card.append(text('p', '기록된 미해결 지적사항이 없습니다.'));
    } else if (kind === 'flow.development.gate_report' && evidence) {
      card.append(text('h4', `구조 검사 · ${outcomeLabel(evidence.Outcome)}`));
    } else if (kind === 'flow.development.publication_result' && evidence) {
      card.append(text('h4', '게시 대상 확인 기록'), text('p', `대상: ${evidence.TargetRef} · 확인한 commit: ${evidence.ObservedHead}`));
    } else card.append(text('h4', '결과물 기록'), text('p', '결과물이 저장되었습니다. 읽기용 요약은 제공되지 않습니다.'));
    panel.append(card);
  }
  if (!detail.Artifacts?.length) panel.append(text('p', '이 시도의 결과물이 아직 없습니다. 다른 단계·검토 회차는 실행 이력에서 선택하세요.'));
}

export const renderLog = renderLogBody;
