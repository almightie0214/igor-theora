// Explicit, authenticated, read-only drill-down. The public stream remains a
// small allowlisted DTO; a collapsed log never downloads Tool arguments/output.
const LIMIT = 32768;
const object = value => value && typeof value === 'object' && !Array.isArray(value) ? value : {};
export function redactLogText(value) {
  return String(value ?? '')
    .replace(/-----BEGIN [^-]*PRIVATE KEY-----[\s\S]*?(?:-----END [^-]*PRIVATE KEY-----|$)/g, '[비밀 키 가림]')
    .replace(/\b(Bearer|Basic)\s+[^\s"'<>]+/gi, '$1 [가림]')
    .replace(/\b(sk-[A-Za-z0-9_-]{16,}|gh[pousr]_[A-Za-z0-9_]{16,}|eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+)\b/g, '[토큰 가림]')
    .replace(/((?:["']?)(?:api[_-]?key|access[_-]?token|refresh[_-]?token|password|passwd|client[_-]?secret|authorization|cookie|set-cookie)(?:["']?)\s*[:=]\s*)(?:"[^"\n]*"|'[^'\n]*'|[^\s,;\n]+)/gi, '$1[가림]')
    .replace(/(--?(?:api[-_]?key|token|password|passwd|secret|authorization)\s+)(?:"[^"]*"|'[^']*'|\S+)/gi, '$1[가림]')
    .replace(/(https?:\/\/)[^\s/@]+:[^\s/@]+@/gi, '$1[가림]@');
}
function bounded(value) {
  const text = redactLogText(value);
  return text.length > LIMIT ? text.slice(0, LIMIT) + '\n… 표시 상한 32,768자 · 원본 기록은 보존됩니다.' : text;
}
const quote = value => /^[\w./:@%+=,-]+$/.test(value) ? value : JSON.stringify(value);

export function toolEvidence(log, target) {
  if (log?.Run !== target.Run || log.Dispatch !== target.Dispatch) throw Error('Tool 기록의 실행 식별자가 일치하지 않습니다.');
  const contents = [...(log.Events || []).map(event => event.content), ...(log.Result?.content || [])];
  const calls = contents.map(content => content?.call).filter(call => call?.id === target.id);
  if (!calls.length) return { fields: [], missing: true };
  if (calls.some(call => call.name !== target.name || target.invocation && call.invocation !== target.invocation)) throw Error('Tool 호출 식별자가 일치하지 않습니다.');
  const call = calls.at(-1), args = object(call.arguments), receipt = (log.ToolResults || []).find(item => item.Call === target.id);
  const fields = [], add = (label, value) => { if (value !== undefined && value !== null && String(value) !== '') fields.push({ label: bounded(label), text: bounded(value) }); };
  if (call.name === 'process.run') {
    const argv = Array.isArray(args.args) ? args.args.filter(item => typeof item === 'string') : [];
    add('실행 명령', [args.executable, ...argv].filter(item => typeof item === 'string').map(quote).join(' '));
    add('작업 위치', args.cwd || args.directory || '해당 실행의 작업 공간 · 명령별 경로 미기록');
  }
  add('파일', args.path); add('검색어', args.query); add('범위 시작', args.offset); add('읽기 길이', args.limit);
  if (args.source) add('원본 출력 참조', `${args.source}${args.origin_run ? ` · 실행 ${args.origin_run}` : ''}`);
  if (typeof args.content === 'string') add('요청한 내용 · 적용 여부는 결과 참조', args.content);
  for (const file of Array.isArray(args.files) ? args.files.slice(0, 100) : []) {
    const hunks = (Array.isArray(file.hunks) ? file.hunks : []).slice(0, 100).map(hunk => `--- 변경 전\n${String(hunk.old ?? '')}\n+++ 요청한 변경\n${String(hunk.new ?? '')}`).join('\n');
    add(`요청한 변경 · ${String(file.path || '경로 미기록')}`, `${file.operation || '수정'}\n${typeof file.content === 'string' ? file.content : hunks || '변경 본문 미기록'}`);
  }
  if (receipt) {
    add('실행 오류', receipt.Error); add('오류 코드', receipt.Code); add('다음 조치', receipt.NextAction);
    if (receipt.OutputEncoding === 'base64') add('결과', `바이너리 출력 · ${Number.isSafeInteger(receipt.Size) ? receipt.Size : '미확인'} 바이트`);
    else if (!receipt.OutputEncoding && typeof receipt.Output === 'string') appendOutput(receipt.Output, add);
    else if (receipt.OutputEncoding) add('결과', '지원하지 않는 출력 인코딩입니다.');
    if (receipt.Truncated) add('출력 범위', '도구가 보존한 일부 출력입니다. 전체 결과로 간주하지 않습니다.');
  } else add('결과', '아직 이 호출의 결과 기록이 없습니다.');
  return { fields, missing: !fields.length, source: typeof args.source === 'string' ? { id: args.source, run: args.origin_run || target.Run } : null };
}
function appendOutput(raw, add) {
  let parsed; try { parsed = JSON.parse(raw); } catch {}
  if (parsed && typeof parsed === 'object' && !Array.isArray(parsed) && ('exit_code' in parsed || 'stdout' in parsed || 'stderr' in parsed)) {
    if (Number.isInteger(parsed.exit_code)) add('종료 코드', parsed.exit_code);
    add('표준 출력', typeof parsed.stdout === 'string' ? parsed.stdout : '');
    add('오류 출력', typeof parsed.stderr === 'string' ? parsed.stderr : '');
    add('실행 오류', typeof parsed.error === 'string' ? parsed.error : '');
    if (parsed.truncated) add('출력 범위', '명령 출력이 일부만 기록되었습니다.');
  } else add('도구 결과', raw);
}

export function createToolDetailLoader(overview) {
  const cache = new Map(); let epoch = overview.generation;
  return async target => {
    if (epoch !== overview.generation) { cache.clear(); epoch = overview.generation; }
    const generation = overview.generation, manifest = overview.runs.get(target.Run)?.manifest;
    const owner = overview.owner;
    if (!manifest?.Execution || manifest.ID !== target.Run || manifest.Goal !== owner.goal || manifest.Task !== owner.task || !target.Dispatch) throw Error('현재 실행에 연결된 Tool 기록을 확인할 수 없습니다.');
    const key = JSON.stringify([target.Run, target.Dispatch]);
    // Each dispatch cache is refreshed when a later public receipt is observed.
    const calls = overview.byDispatch?.get(key)?.calls || [target];
    const version = calls.reduce((latest, call) => call.latestSequence > latest ? call.latestSequence : latest, BigInt(target.latestSequence ?? 0)), prior = cache.get(key);
    if (!prior || prior.version < version) {
      const promise = owner.api('/api/run/log/query', { Project: owner.project, Goal: owner.goal, Run: manifest.Execution, Agent: target.Run, Dispatch: target.Dispatch, After: 0, Limit: 100 });
      const entry = { version, promise }; cache.set(key, entry);
      promise.catch(() => { if (cache.get(key) === entry) cache.delete(key); });
    }
    const log = await cache.get(key).promise;
    if (generation !== overview.generation || overview.runs.get(target.Run)?.manifest.Execution !== manifest.Execution) throw Error('실행 범위가 변경되었습니다. 현재 기록을 다시 여세요.');
    return toolEvidence(log, target);
  };
}
