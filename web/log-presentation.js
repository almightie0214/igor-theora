import { logText } from './log-text.js';

const node = (tag, value, className) => { const el = document.createElement(tag); if (value !== undefined) el.textContent = value; if (className) el.className = className; return el; };
const statuses = { succeeded: '완료', failed: '실패', effect_unknown: '실행 효과 확인 필요' };
const tools = { 'workspace.read': ['파일 읽기', '↳'], 'workspace.write': ['파일 작성', '+'], 'workspace.patch': ['파일 수정', '±'], 'source.read': ['출력 더 읽기', '↳'], 'process.run': ['명령 실행', '›_'], 'tool.request': ['도구 권한 요청', '↗'] };
const contracts = new Set(['implementation_result', 'findings_and_verdict', 'revised_artifact', 'repair_proposal']);

export function renderLogBody(panel, log) {
  if (log.NoDispatch) notice(panel, '전송 없음 확정');
  if (log.HTTPError || log.StreamFailure) notice(panel, '모델 응답 오류 · 계정·연결을 확인하세요.', true);
  if (log.OutputContract === 'token_assessment') {
    if (!log.NoDispatch) notice(panel, log.Response ? '작업 예산 산정 응답 수신' : '작업 예산 산정 중…');
    return;
  }
  const contents = log.Result?.content?.length ? log.Result.content : (log.Events || []).filter(e => e.kind === 'content' && e.content).map(e => e.content);
  const results = new Map((log.ToolResults || []).map(r => [r.Call, { status: r.Status, output: r.Output, error: r.Error, output_encoding: r.OutputEncoding, size: r.Size, truncated: r.Truncated }]));
  for (const c of contents) if (c.result && !results.has(c.result.call)) results.set(c.result.call, c.result);
  const calls = new Set(contents.filter(c => c.call).map(c => c.call.id));
  let speaker;
  for (const content of contents) {
    if (content.text) {
      const name = content.role === 'user' ? '사용자' : '에이전트';
      if (speaker !== name) { panel.append(node('div', name, 'log-speaker')); speaker = name; }
      const body = submittedText(content.text, log.OutputContract);
      const section = node('section', undefined, 'readable-output log-message'); section.append(logText(body)); panel.append(section);
    }
    if (content.call) { panel.append(toolRow(content.call, results.get(content.call.id))); speaker = undefined; }
    if (content.result && !calls.has(content.result.call)) { panel.append(toolRow({ name: '도구', arguments: {} }, content.result)); speaker = undefined; }
  }
  const partials = new Map();
  const complete = new Set(contents.map(c => c.id));
  for (const event of log.Events || []) {
    if (event.kind !== 'delta' || complete.has(event.item)) continue;
    partials.set(event.item, (partials.get(event.item) || '') + (event.delta || ''));
  }
  for (const partial of partials.values()) {
    panel.append(node('div', log.Response ? '에이전트 · 수신된 일부 응답' : '에이전트 · 응답 수신 중', 'log-speaker'), logText(partial));
  }
  if (!contents.length && !partials.size && !log.NoDispatch) notice(panel, log.Response ? '읽기용 응답 내용이 없습니다.' : '응답 수신 중…');
  for (const record of log.Records || []) if (record.Kind === 'confirmation') notice(panel, record.Effect === 'ended' ? '호출 종료 확인' : record.Effect === 'not_dispatched' ? '전송 없음 확인' : '호출 사용량 확인');
}

function submittedText(value, contract) {
  if (!contracts.has(contract)) return value;
  let result; try { result = JSON.parse(value); } catch { return value; }
  if (result?.contract !== contract || typeof result.summary !== 'string') return value;
  const lines = ['**에이전트 보고**', result.summary];
  if (result.verdict) lines.push(`에이전트 판정: ${result.verdict === 'pass' ? '통과' : result.verdict === 'fail' ? '수정 필요' : result.verdict}`);
  for (const finding of Array.isArray(result.findings) ? result.findings : []) if (typeof finding === 'string') lines.push('- ' + finding);
  return lines.join('\n\n');
}

function target(call) {
  const args = call.arguments && typeof call.arguments === 'object' ? call.arguments : {};
  if (call.name === 'process.run') return [args.executable, ...(Array.isArray(args.args) ? args.args : [])].map(value => /\s/.test(String(value)) ? JSON.stringify(value) : String(value ?? '')).join(' ');
  if (call.name === 'workspace.patch') return (Array.isArray(args.files) ? args.files : []).map(f => f?.path).filter(p => typeof p === 'string').join(', ');
  return [args.path, args.source, args.tool].find(value => typeof value === 'string') || '';
}

function toolRow(call, result) {
  const [label, symbol] = tools[call.name] || [call.name, '↳'];
  const row = node(result ? 'details' : 'div', undefined, 'log-tool');
  const head = node(result ? 'summary' : 'div', undefined, 'log-tool-head');
  head.append(node('span', symbol, 'log-tool-icon'), node('span', label, 'log-tool-name'));
  const destination = target(call); if (destination) head.append(node('code', destination, 'log-tool-target'));
  head.title = call.name;
  head.append(node('span', result ? statuses[result.status] || '상태 확인 필요' : '요청됨 · 결과 대기', 'log-tool-status'));
  row.append(head);
  if (result) {
    row.classList.toggle('log-error', result.status !== 'succeeded'); row.open = result.status !== 'succeeded';
    const body = node('div', undefined, 'log-tool-output');
    if (result.error) body.append(node('p', result.error));
    if (result.output_encoding === 'base64') body.append(node('p', `바이너리 출력 · ${result.size ?? 0}바이트`));
    else if (result.output) body.append(node('pre', result.output, 'log-code'));
    else if (!result.error) body.append(node('p', '출력 없음'));
    if (result.truncated) body.append(node('p', '일부 출력 · 원본의 앞부분만 표시됩니다.'));
    row.append(body);
  }
  return row;
}

export function notice(panel, value, error = false) {
  panel.append(node('p', value, error ? 'log-notice log-error' : 'log-notice'));
}
