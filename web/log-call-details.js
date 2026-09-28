const element = (tag, text, className) => { const node = document.createElement(tag); if (text !== undefined) node.textContent = text; if (className) node.className = className; return node; };

// Each row owns its drill-down DOM. Live receipts update only that exact call;
// they never collapse an open output, steal focus or re-render another member.
export function attachCallEvidence(parts, row) {
  const host = element('section', undefined, 'log-call-evidence');
  parts.evidence = host;
  parts.detail.append(host);
  let version, request = 0, failed = false;
  parts.loadEvidence = async (member, retry = false) => {
    if (!row.open) return;
    const next = `${member.latestSequence ?? member.sequence ?? ''}:${member.status || ''}`;
    if (!retry && next === version) return;
    version = next; const ticket = ++request;
    if (!row.loadToolDetails) {
      if (!host.childElementCount) host.append(element('p', '이 기록에는 요약만 있습니다. 상세 근거가 제공되지 않았습니다.', 'muted'));
      return;
    }
    const status = host.querySelector('[data-evidence-status]') || element('p', '', 'muted');
    status.dataset.evidenceStatus = ''; status.setAttribute('role', 'status'); status.textContent = '상세 기록을 불러오는 중입니다.';
    if (!status.isConnected) host.append(status);
    try {
      const evidence = await row.loadToolDetails(member);
      if (ticket !== request || !parts.detail.isConnected) return;
      // Leave a user's focused disclosure/button intact until they move away.
      const focused = host.contains(document.activeElement);
      if (focused && !failed && host.querySelector('[data-evidence-body]')) { version = undefined; status.textContent = '새 결과가 있습니다. 닫았다가 다시 열면 갱신됩니다.'; return; }
      failed = false;
      const source = evidence.source && row.findToolSource?.(evidence.source, member);
      parts.enrichedSubject = source?.label || evidence.fields.find(field => field.label === '실행 명령' || field.label === '검색어')?.text?.slice(0, 180);
      if (parts.enrichedSubject) {
        parts.subject.textContent = parts.enrichedSubject; parts.subject.hidden = false;
        row.querySelector('.log-preview').textContent = [...new Set([...row.publicCallRows.values()].map(part => part.enrichedSubject || part.member.subject).filter(Boolean))].join(' · ');
      }
      const body = renderEvidence(evidence, row, member); body.dataset.evidenceBody = '';
      const old = host.querySelector('[data-evidence-body]'); if (old) old.replaceWith(body); else host.append(body);
      status.remove(); host.querySelector('[data-evidence-retry]')?.remove();
    } catch {
      if (ticket !== request || !parts.detail.isConnected) return;
      failed = true; status.textContent = '상세 기록을 불러오지 못했습니다. 연결과 현재 실행 범위를 확인하세요.';
      host.querySelector('[data-evidence-body]')?.remove();
      if (!host.querySelector('[data-evidence-retry]')) {
        const retryButton = element('button', '상세 다시 조회'); retryButton.type = 'button'; retryButton.dataset.evidenceRetry = '';
        retryButton.onclick = () => parts.loadEvidence(parts.member, true); host.append(retryButton);
      }
    }
  };
}
function renderEvidence(evidence, row, member) {
  const body = element('div');
  if (evidence.missing) body.append(element('p', '이 호출의 상세 근거가 기록되지 않았습니다.', 'muted'));
  if (evidence.source) {
    const source = row.findToolSource?.(evidence.source, member);
    if (source) {
      const jump = element('button', `원본으로 이동 · ${source.label}`); jump.type = 'button'; jump.className = 'log-source-link';
      jump.onclick = source.open; body.append(jump);
    } else body.append(element('p', '원본 참조는 아래에 표시됩니다. 현재 읽기 범위에는 원본 호출이 없습니다.', 'muted'));
  }
  for (const field of evidence.fields) {
    const section = element('section', undefined, 'log-evidence-field');
    section.append(element('h5', field.label));
    if (field.text.length > 1800) {
      section.append(element('pre', field.text.slice(0, 1800) + '\n…', 'log-output-preview'));
      const more = element('details'); more.append(element('summary', '기록된 내용 더 보기'), element('pre', field.text)); section.append(more);
    } else section.append(element('pre', field.text));
    body.append(section);
  }
  return body;
}
