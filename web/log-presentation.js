import { logText } from './log-text.js';

const node = (tag, value, className) => { const el = document.createElement(tag); if (value !== undefined) el.textContent = value; if (className) el.className = className; return el; };
const statuses = { succeeded: '완료', failed: '⚠ 실패', effect_unknown: '⚠ 실행 효과 확인 필요' };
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
  const contents = log.Result?.content?.length ? log.Result.content : (log.Events || []).filter(e => e.kind === 'content' && e.content).map(e => e.content);
  const results = new Map((log.ToolResults || []).map(r => [r.Call, { status: r.Status, output: r.Output, error: r.Error, output_encoding: r.OutputEncoding, size: r.Size, truncated: r.Truncated, code: r.Code, next_action: r.NextAction, effect: r.Effect }]));
  for (const c of contents) if (c.result && !results.has(c.result.call)) results.set(c.result.call, c.result);
  const calls = new Set(contents.filter(c => c.call).map(c => c.call.id));
  for (const [index, content] of contents.entries()) {
    if (content.text) {
      const name = content.role === 'user' ? '사용자' : speakerLabel(context.speaker);
      const body = submittedText(content.text, log.OutputContract);
      panel.append(messageRow(body, { ...context, speaker: name }, '', content.role || 'assistant', content.id || `text-${index}`));
    }
    if (content.call) { panel.append(toolRow(content.call, results.get(content.call.id), context, content.call.id || `call-${index}`)); }
    if (content.result && !calls.has(content.result.call)) { panel.append(toolRow({ name: '도구', arguments: {} }, content.result, context, content.result.call || `result-${index}`)); }
  }
  const partials = new Map();
  const complete = new Set(contents.map(c => c.id));
  for (const event of log.Events || []) {
    if (event.kind !== 'delta' || complete.has(event.item)) continue;
    partials.set(event.item, (partials.get(event.item) || '') + (event.delta || ''));
  }
  for (const [item, partial] of partials) {
    panel.append(messageRow(partial, context, log.Response ? '일부 응답' : '수신 중', 'assistant', item));
  }
  if (!contents.length && !partials.size && !log.NoDispatch) message(log.Response ? '읽기용 응답 내용이 없습니다.' : '응답 수신 중…');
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
  let result; try { result = JSON.parse(value); } catch { return value; }
  if (result?.contract !== contract || typeof result.summary !== 'string') return value;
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

function target(call) {
  const args = call.arguments && typeof call.arguments === 'object' ? call.arguments : {};
  if (call.name === 'process.run') return [args.executable, ...(Array.isArray(args.args) ? args.args : [])].map(value => /\s/.test(String(value)) ? JSON.stringify(value) : String(value ?? '')).join(' ');
  if (call.name === 'workspace.patch') return (Array.isArray(args.files) ? args.files : []).map(f => f?.path).filter(p => typeof p === 'string').join(', ');
  return [args.path, args.source, args.tool].find(value => typeof value === 'string') || '';
}

function toolSummary(call, destination) {
  const args = call.arguments && typeof call.arguments === 'object' ? call.arguments : {};
  let label = tools[call.name]?.[0] || '도구 사용';
  let summaryTarget = destination;
  if (call.name === 'workspace.patch') {
    const count = Array.isArray(args.files) ? args.files.filter(file => typeof file?.path === 'string').length : 0;
    label = count ? `파일 ${count}개 수정` : label;
  } else if (call.name === 'process.run') {
    const executable = String(args.executable || '').split(/[\\/]/).at(-1)?.toLowerCase().replace(/\.(exe|cmd|bat)$/, '');
    const commandArgs = Array.isArray(args.args) ? args.args.map(String) : [];
    summaryTarget = '';
    if (['rg', 'grep'].includes(executable) || executable === 'git' && commandArgs[0] === 'grep') {
      label = '관련 코드 찾기';
      const searchArgs = executable === 'git' ? commandArgs.slice(1) : commandArgs;
      if (searchArgs.length > 1 && !searchArgs.at(-1).startsWith('-')) summaryTarget = searchArgs.at(-1);
    }
    else if (executable === 'go' && commandArgs[0] === 'test'
      || ['npm', 'pnpm', 'yarn', 'bun'].includes(executable) && commandArgs.some(value => ['test', 'check', 'lint'].includes(value))
      || executable === 'node' && commandArgs.some(value => /(^|[\\/])test[^\\/]*\.(m?js|cjs)$/.test(value))) {
      label = '검사 실행';
      summaryTarget = executable === 'go' ? commandArgs.find(value => /^\.{1,2}[\\/]/.test(value))
        : executable === 'node' ? commandArgs.find(value => /(^|[\\/])test[^\\/]*\.(m?js|cjs)$/.test(value))
          : commandArgs.find(value => /^(test|check|lint)(:|$)/.test(value));
      summaryTarget ||= '';
    }
  }
  return summaryTarget ? `${label} · ${summaryTarget}` : label;
}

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
function markRecord(row, context, speaker, role, key) {
  row.dataset.logRecord = `${context.record || 'log'}:${key}`;
  row.dataset.speaker = speaker;
  row.dataset.role = role;
  row.dataset.stageLabel = context.stageLabel || '';
  row.dataset.round = context.round ?? '';
  return row;
}
function messageRow(body, context, status = '', role = 'assistant', key = 'message') {
  const row = node('div', undefined, 'log-entry readable-output log-message');
  const rendered = logText(body);
  const speaker = speakerLabel(context.speaker);
  row.append(header(context, speaker, roleLabel(role), status, false), rendered);
  return markRecord(row, context, speaker, role, key);
}
function toolRow(call, result, context, key = 'tool') {
  const [label] = tools[call.name] || [call.name || '도구'];
  const row = node('details', undefined, 'log-entry log-tool');
  const destination = target(call);
  const actor = speakerLabel(context.speaker);
  row.append(header(context, actor, toolSummary(call, destination), result ? statuses[result.status] || '상태 확인 필요' : '결과 대기'));
  const body = node('div', undefined, 'log-tool-output');
  body.append(node('div', `원본 도구 기록 · ${call.name || label}`, 'log-output-label'));
  if (destination) body.append(node('pre', destination, 'log-code log-command'));
  if (result) {
    row.classList.toggle('log-error', result.status !== 'succeeded');
    if (result.code) body.append(node('p', result.code));
    if (result.error) body.append(node('p', result.error));
    if (result.next_action && nextActions[result.next_action]) body.append(node('p', nextActions[result.next_action]));
    if (result.effect === 'none') body.append(node('p', '실행 효과 없음'));
    if (result.output_encoding === 'base64') body.append(node('p', `바이너리 출력 · ${result.size ?? 0}바이트`));
    else if (result.output) body.append(node('pre', result.output, 'log-code'));
    else if (!result.error) body.append(node('p', '출력 없음'));
    if (result.truncated) body.append(node('p', '일부 출력 · 원본의 앞부분만 표시됩니다.'));
  } else body.append(node('p', '도구 호출 요청됨 · 결과 대기'));
  row.append(body);
  return markRecord(row, context, actor, 'tool', key);
}
export function notice(panel, value, error = false, context = {}) {
  const row = node('div', undefined, error ? 'log-notice log-error' : 'log-notice');
  const speaker = context.speaker || 'Studio';
  const key = context.key || `notice-${panel.querySelectorAll('[data-log-record]').length}`;
  row.append(header(context, speaker, value, '', false)); panel.append(markRecord(row, context, speaker, 'system', key));
}
