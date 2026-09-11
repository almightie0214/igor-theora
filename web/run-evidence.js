// Public owner evidence is rendered as text. Private context and wire data are
// never fetched; result receipt presence alone is not a review/publish verdict.
export const text = (tag, value) => { const node = document.createElement(tag); if (value !== undefined) node.textContent = value; return node; };
export function technical(data) {
  const details = text('details'); details.append(text('summary', '기술 진단'), text('pre', JSON.stringify(data, null, 2))); return details;
}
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
const eventLabels = new Map([['invocation', '모델 호출 기록'], ['usage', '사용량 기록'], ['selection_failure', '호출 준비 실패'], ['runtime_wait', '같은 실행의 계정·정산 대기'], ['call_confirmation', '호출 사후 확인 기록']]);
export const eventLabel = event => eventLabels.get(event?.Kind) || '진행 기록';
const outcomes = { pass: '검사 통과', fail: '검사 실패', review_passed: '독립 검토 통과', changes_requested: '수정 요청', published: '게시 완료', completed: '완료', success: '성공' };
export const outcomeLabel = value => outcomes[value] || '판정 미보고';

export function renderResults(panel, detail, agent) {
  panel.append(text('h4', '선택한 시도의 변경과 검토 결과'));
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
    } else card.append(text('h4', '결과물 기록'), text('p', '이 결과물은 읽기용 요약을 제공하지 않습니다. 기술 정보에서 출처를 확인하세요.'));
    panel.append(card);
  }
  if (!detail.Artifacts?.length) panel.append(text('p', '이 시도의 결과물이 아직 없습니다. 다른 단계·검토 회차는 실행 이력에서 선택하세요.'));
}

export function renderLog(panel, log) {
  const disposition = log.NoDispatch ? '전송 없음 확정' : !log.Response ? '응답 미확정 · 다시 조회하세요.' : '응답 기록 있음 · 실행 완료 여부는 개요에서 확인하세요.';
  panel.append(text('h4', disposition));
  if (log.HTTPError || log.StreamFailure) panel.append(text('p', '모델 응답 오류가 기록되었습니다. 실행 상태와 계정·연결을 확인하세요.'));
  const contents = log.Result?.content || (log.Events || []).filter(e => e.kind === 'content').map(e => e.content);
  for (const content of contents) {
    panel.append(text('h5', ({ assistant: '에이전트', user: '사용자', tool: '도구' })[content.role] || '호출 기록'));
    if (content.text) panel.append(output(content.text));
    if (content.call) panel.append(text('p', `도구 호출 요청: ${content.call.name}`), output(JSON.stringify(content.call.arguments, null, 2), '호출 입력'));
    if (content.result) panel.append(text('p', `도구 결과: ${content.result.status}${content.result.truncated ? ' · 일부 출력' : ''}`), output(content.result.output));
  }
  if (!contents.length) {
    const partial = (log.Events || []).filter(e => e.kind === 'delta').map(e => e.delta).join('');
    panel.append(text('p', partial ? '수신 중인 일부 출력 · 완성된 응답이 아닙니다.' : '읽기용 응답 내용이 없습니다.'));
    if (partial) panel.append(output(partial));
  }
  for (const record of log.Records || []) {
    if (record.Kind === 'confirmation') panel.append(text('p', `사후 확인 · ${record.Effect || '사용량 보완'} · ${record.EvidenceReference}`));
  }
  panel.append(technical(log));
}
