import { attachCallEvidence } from './log-call-details.js';
import { logText } from './log-text.js';

const node = (tag, value, className) => { const el = document.createElement(tag); if (value !== undefined) el.textContent = value; if (className) el.className = className; return el; };
const statuses = { pending: '실행 중', completed: '완료', succeeded: '완료', partial_failure: '! 일부 실패', failed: '✕ 실패', effect_unknown: '? 실행 효과 확인 필요' };
const roleLabels = { assistant: '에이전트 메시지', user: '사용자 메시지', tool: 'Tool', system: '시스템' };
export const roleLabel = value => roleLabels[value] || value || '역할 미보고';
const speakerLabel = value => ({ 'development.implement': '구현', 'development.review': '검토', 'development.fix': '수정' }[value] || value || '에이전트');
const usageLabels = { input: '입력', output: '출력', cache_read: '캐시 읽기', cache_write: '캐시 쓰기', reasoning: '추론' };
const nextActions = {
  correct_arguments: '같은 실행에서 필드 근거에 맞게 인자를 고치세요.',
  choose_admitted_tool: '허용된 Tool만 다시 호출하세요.',
  wait_for_cause_correction: '원인 호출을 고친 뒤에만 이 호출을 다시 보내세요.',
  resubmit_native_calls: '유효한 native 호출로 다시 보내세요. 호출 ID를 만들지 마세요.',
  repair_configuration: '구성·broker를 복구한 뒤 재평가하세요. 같은 인자 반복으로 해결되지 않습니다.',
  retry_processing_persist: '처리 결과 저장을 다시 시도합니다. 다음 모델 요청으로 넘어가지 않습니다.',
  correct_role_submission: '거절 근거에 맞춰 같은 역할 계약으로 새 제출을 보내세요.',
};
const tools = { 'workspace.read': ['파일 읽기', '↳'], 'workspace.write': ['파일 작성', '+'], 'workspace.patch': ['파일 수정', '±'], 'source.read': ['출력 더 읽기', '↳'], 'process.run': ['명령 실행', '›_'], 'tool.request': ['도구 권한 요청', '↗'] };
const contracts = new Set(['implementation_result', 'findings_and_verdict', 'revised_artifact', 'repair_proposal']);

export function renderLogBody(panel, log, context = {}) {
  const message = (value, error = false) => notice(panel, value, error, { ...context, speaker: log.OutputContract === 'token_assessment' ? '예산 감독' : 'Studio' });
  if (log.NoDispatch) message('전송 없음 확정');
  if (log.HTTPError || log.StreamFailure) message('모델 응답 오류 · 계정·연결을 확인하세요.', true);
  if (log.OutputContract === 'token_assessment') {
    if (!log.NoDispatch) message(log.Response ? '작업 예산 산정 응답 수신' : '작업 예산 산정 중…');
    renderCallRecords(message, log.Records);
    return;
  }
  const contents = log.Result?.content || [];
  const results = new Map((log.ToolResults || []).map(r => [r.Call, { status: r.Status }]));
  for (const c of contents) if (c.result && !results.has(c.result.call)) results.set(c.result.call, c.result);
  const calls = new Set(contents.filter(c => c.call).map(c => c.call.id));
  for (const [index, content] of contents.entries()) {
    if (content.text) {
      const name = content.role === 'user' ? '사용자' : speakerLabel(context.speaker);
      const body = submittedText(content.text, log.OutputContract);
      if (body === null) message('구조화된 보고를 안전하게 표시할 수 없습니다.', true);
      else panel.append(messageRow(body, { ...context, speaker: name }, '', content.role || 'assistant', content.id || `text-${index}`));
    }
    if (content.call) { panel.append(toolRow(content.call, results.get(content.call.id), context, content.call.id || `call-${index}`)); }
    if (content.result && !calls.has(content.result.call)) { panel.append(toolRow({ name: '도구', arguments: {} }, content.result, context, content.result.call || `result-${index}`)); }
  }
  if (!contents.length && !log.NoDispatch) message(log.Response ? '읽기용 응답 내용이 없습니다.' : '응답 수신 중…');
  renderCallRecords(message, log.Records);
}

function renderCallRecords(message, records = []) {
  for (const record of records) if (record.Kind === 'confirmation') {
    message(record.Effect === 'ended' ? '호출 종료 확인' : record.Effect === 'not_dispatched' ? '전송 없음 확인' : '호출 사용량 확인');
    const usage = Object.entries(record.Usage || {}).filter(([dimension, measure]) => usageLabels[dimension] && measure?.value != null)
      .map(([dimension, measure]) => `${usageLabels[dimension]} ${measure.value.toLocaleString()} ${measure.unit}`);
    if (usage.length) message(`provider 실제 사용량 · ${usage.join(' · ')}`);
  } else if (record.Recovery) {
    const recovery = record.Recovery;
    if (record.Kind === 'retry_disposition') {
      const charge = recovery.EstimatedTokens ? ` · 추정 차감 ${recovery.EstimatedTokens.toLocaleString()} token · 실제 사용량 아님` : '';
      message(`원 모델 시도 로컬 소비 포기 · 새 invocation으로 계속${charge}`);
    } else message(`모델 호출 복구 대기 · ${recovery.Reason} · 다음 행동 ${recovery.NextAction}`, true);
  } else if (record.Kind === 'submission_processing' && record.Submission) {
    const rejected = record.Submission;
    message(`Role 제출 거절 · ${rejected.code}`, true);
    for (const issue of rejected.issues || []) message(`${issue.path}: ${issue.reason} · 기대값 ${issue.expected}`, true);
    if (nextActions[rejected.next_action]) message(`제출 교정 중 · ${nextActions[rejected.next_action]}`);
  }
}

function submittedText(value, contract) {
  if (!contracts.has(contract)) return value;
  let result; try { result = JSON.parse(value); } catch { return null; }
  if (result?.contract !== contract || typeof result.summary !== 'string') return null;
  const lines = ['**에이전트 보고**', result.summary];
  if (result.verdict) lines.push(`에이전트 판정: ${result.verdict === 'pass' ? '통과' : result.verdict === 'fail' ? '수정 필요' : result.verdict}`);
  if (result.stop) {
    lines.push(`업무 중단: ${result.stop.reason || '사유 미보고'}`);
    for (const item of Array.isArray(result.stop.remaining) ? result.stop.remaining : []) lines.push(`- 남은 일: ${item}`);
    if (result.stop.next_action) lines.push(`다음 행동: ${result.stop.next_action}`);
  }
  for (const finding of Array.isArray(result.findings) ? result.findings : []) if (typeof finding === 'string') lines.push('- ' + finding);
  return lines.join('\n\n');
}

const toolSummary = call => tools[call.name]?.[0] || '도구 사용';

function clock(value) {
  const time = node('time', '—', 'log-time');
  const date = value ? new Date(value) : null;
  if (date && Number.isFinite(date.getTime()) && date.getUTCFullYear() > 1) {
    time.dateTime = value; time.textContent = [date.getHours(), date.getMinutes(), date.getSeconds()].map(part => String(part).padStart(2,'0')).join(':');
    time.title = date.toLocaleString('ko-KR') + ' · 실행 이벤트 기록 시각';
  } else { time.title = '시각 미기록'; time.setAttribute('aria-label', '시각 미기록'); }
  return time;
}
function header(context, source, preview, status = '', expandable = true) {
  const head = node(expandable ? 'summary' : 'div', undefined, 'log-entry-head');
  if (expandable) { const toggle = node('span', undefined, 'log-toggle'); toggle.setAttribute('aria-hidden','true'); head.append(toggle); }
  head.append(clock(context.time), node('span', source, 'log-source'), node('span', preview, 'log-preview'));
  if (status) head.append(node('span', status, 'log-tool-status'));
  head.title = source + ' · ' + preview;
  return head;
}
function markRecord(row, context, role, key) {
  row.dataset.logRecord = `${context.record || 'log'}:${key}`;
  row.dataset.role = role;
  return row;
}
function messageRow(body, context, status = '', role = 'assistant', key = 'message') {
  const row = node('div', undefined, 'log-entry readable-output log-message');
  const rendered = logText(body);
  const speaker = speakerLabel(context.speaker);
  row.append(header(context, speaker, roleLabel(role), status, false), rendered);
  return markRecord(row, context, role, key);
}
function toolRow(call, result, context, key = 'tool') {
  const [label] = tools[call.name] || [call.name || '도구'];
  const row = node('details', undefined, 'log-entry log-tool');
  const actor = speakerLabel(context.speaker);
  row.append(header(context, actor, toolSummary(call), result ? statuses[result.status] || '상태 확인 필요' : '결과 대기'));
  const body = node('div', undefined, 'log-tool-output');
  body.append(node('div', `공개 Tool 상태 · ${call.name || label}`, 'log-output-label'));
  body.append(node('p', result ? statuses[result.status] || '상태 확인 필요' : '도구 호출 요청됨 · 결과 대기'));
  row.classList.toggle('log-error', Boolean(result && result.status !== 'succeeded'));
  row.append(body);
  return markRecord(row, context, 'tool', key);
}

function publicContext(row, context, role, key) {
  return markRecord(row, context, role, key);
}

export function createPublicItem(item, context = {}) {
  const row = node('div', undefined, 'log-entry readable-output log-message');
  const body = node('div', undefined, 'log-prose'); body.dataset.publicBody = '';
  row.append(header(context, roleLabel('assistant'), '응답', '', false), body);
  publicContext(row, context, 'assistant', item.id); updatePublicItem(row, item); return row;
}

export function updatePublicItem(row, item) {
  const signature = `${item.sequence}:${item.text || ''}:${Boolean(item.complete)}:${Boolean(item.interrupted)}`;
  if (row.dataset.publicSignature === signature) return false;
  const prior = row.querySelector('[data-public-body]'), status = row.querySelector('.log-tool-status');
  let body = prior;
  if (item.complete && row.dataset.markdownFinal !== 'true') {
    body = logText(item.text || ''); body.dataset.publicBody = ''; prior.replaceWith(body); row.dataset.markdownFinal = 'true';
  } else if (row.dataset.markdownFinal !== 'true') prior.textContent = item.text || '';
  const label = item.interrupted ? '미완성 · 수신 중단' : item.complete ? '완료' : '수신 중';
  if (status) status.textContent = label;
  else row.querySelector('.log-entry-head').append(node('span', label, 'log-tool-status'));
  row.classList.toggle('log-error', Boolean(item.interrupted)); row.dataset.publicSignature = signature; return true;
}

export function createPublicTool(call, context = {}) {
  const row = node('details', undefined, 'log-entry log-tool');
  row.append(header(context, '', '', '실행 중'));
  row.append(node('div', undefined, 'log-tool-output'));
  row.publicCallRows = new Map();
  row.loadToolDetails = context.loadToolDetails; row.findToolSource = context.findToolSource;
  row.addEventListener('toggle', () => { if (row.open) for (const parts of row.publicCallRows.values()) void parts.loadEvidence(parts.member); });
  publicContext(row, context, 'tool', call.id); updatePublicTool(row, call); return row;
}

export function updatePublicTool(row, call) {
  const members = call.members || [call];
  const signature = JSON.stringify([call.status, members.map(member => [String(member.latestSequence ?? member.sequence ?? ''), member.summary, member.subject, member.status])]);
  if (row.dataset.publicSignature === signature) return false;
  const status = call.status || 'pending';
  const source = call.kind === 'investigation' ? `코드 조사 ${members.length}건` : members[0]?.summary || toolSummary(call);
  const subjects = call.subjects || [...new Set(members.map(member => member.subject).filter(Boolean))];
  row.querySelector('.log-source').textContent = source;
  row.querySelector('.log-preview').textContent = subjects.join(' · ');
  row.querySelector('.log-tool-status').textContent = publicToolStatus(status, members);
  const body = row.querySelector('.log-tool-output'), active = new Set();
  for (const member of members) {
    const memberKey = member.key || member.id;
    active.add(memberKey);
    let parts = row.publicCallRows.get(memberKey);
    if (!parts) {
      const detail = node('div', undefined, 'log-call-detail'); detail.dataset.callId = member.id;
      parts = { detail, summary: node('span', undefined, 'log-call-summary'), subject: node('span', undefined, 'log-call-subject'), status: node('span', undefined, 'log-call-status') };
      detail.append(parts.summary, parts.subject, parts.status); attachCallEvidence(parts, row); row.publicCallRows.set(memberKey, parts); body.append(detail);
    }
    parts.member = member;
    parts.detail.dataset.callKey = member.key || member.id;
    void parts.loadEvidence(member);
    parts.summary.textContent = member.summary || toolSummary(member);
    parts.subject.textContent = parts.enrichedSubject || member.subject || '';
    parts.subject.hidden = !parts.subject.textContent;
    parts.status.textContent = statuses[member.status || 'pending'] || '상태 확인 필요';
  }
  for (const [id, parts] of row.publicCallRows) if (!active.has(id)) { parts.detail.remove(); row.publicCallRows.delete(id); }
  row.dataset.status = status;
  row.classList.toggle('log-error', ['partial_failure', 'failed', 'effect_unknown'].includes(status));
  row.dataset.publicSignature = signature; return true;
}

function publicToolStatus(status, members) {
  if (status !== 'pending') return statuses[status] || '상태 확인 필요';
  const completed = members.filter(member => ['completed', 'succeeded'].includes(member.status)).length;
  const running = members.length - completed;
  if (completed) return `${completed} 완료 · ${running} 실행 중`;
  return members.length > 1 ? `${running} 실행 중` : statuses.pending;
}

export function createPublicRecord(record, context = {}) {
  const row = node('div', undefined, 'log-notice');
  row.append(header(context, 'Studio', '', '', false));
  markRecord(row, context, 'system', record.id); updatePublicRecord(row, record); return row;
}

export function updatePublicRecord(row, record) {
  const signature = `${record.sequence}:${record.kind || ''}:${record.status || ''}`;
  if (row.dataset.publicSignature === signature) return false;
  const labels = { call_confirmation: '호출 사후 확인', recovery_decision: '모델 호출 복구 상태', submission_processing: 'Role 제출 처리 상태', call_processing: 'Tool 처리 상태' };
  row.querySelector('.log-preview').textContent = `${labels[record.kind] || '진행 기록'}${record.status ? ` · ${record.status}` : ''}`;
  row.classList.toggle('log-error', record.status === 'failed'); row.dataset.publicSignature = signature; return true;
}
export function notice(panel, value, error = false, context = {}) {
  const row = node('div', undefined, error ? 'log-notice log-error' : 'log-notice');
  const speaker = context.speaker || 'Studio';
  const key = context.key || `notice-${panel.querySelectorAll('[data-log-record]').length}`;
  row.append(header(context, speaker, value, '', false)); panel.append(markRecord(row, context, 'system', key));
}
