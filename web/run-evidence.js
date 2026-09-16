import { renderLogBody } from './log-presentation.js';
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
export const eventLabel = event => eventLabels.get(event?.Kind) || '진행 기록';
const outcomes = { pass: '검사 통과', fail: '검사 실패', review_passed: '독립 검토 통과', changes_requested: '수정 요청', published: '게시 완료', completed: '완료', success: '성공' };
export const outcomeLabel = value => outcomes[value] || '판정 미보고';

export function renderOperations(panel, operations = []) {
  if (!operations.length) return;
  const region = text('section'); region.className = 'operation-protections'; region.setAttribute('aria-label', '보호 중인 작업과 자원');
  region.append(text('h4', '보호 중인 작업과 자원'));
  for (const operation of operations) {
    const card = text('section'); card.className = 'result-card operation-card';
    const attempt = operation.Ordinal ? `${operation.Ordinal}번째 시도 · ` : '';
    card.append(text('h5', `${attempt}${operation.Kind || 'operation'} · ${operation.ID}`));
    const facts = text('dl');
    for (const [label, value] of [['상태', operation.State], ['보호 자원', operation.Resource], ['근거', operation.Evidence], ['현재 owner', operation.OwnerState], ['필요한 확인', operation.RequiredConfirmation], ['허용된 다른 행동', (operation.AllowedActions || []).join(', ')]]) {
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
