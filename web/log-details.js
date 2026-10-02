// Interactive details consume only the authenticated server public projection.
export function toolEvidence(detail, target) {
 if (detail?.Run !== target.Run || detail.Dispatch !== target.Dispatch || detail.Call !== target.id || detail.Name !== target.name || target.invocation && detail.Invocation !== target.invocation) throw Error('Tool 호출 식별자가 일치하지 않습니다.');
 const fields = (detail.Fields || []).map(field => ({ label: field.Label, text: field.Text }));
 return { fields, missing: fields.length === 0, source: detail.Source ? { id: detail.Source.ID, run: detail.Source.Run } : null };
}

export function createToolDetailLoader(overview) {
  const cache = new Map(); let epoch = overview.generation;
  return async target => {
    if (epoch !== overview.generation) { cache.clear(); epoch = overview.generation; }
    const generation = overview.generation, manifest = overview.runs.get(target.Run)?.manifest;
    const owner = overview.owner;
    if (!manifest?.Execution || manifest.ID !== target.Run || manifest.Goal !== owner.goal || manifest.Task !== owner.task || !target.Dispatch) throw Error('현재 실행에 연결된 Tool 기록을 확인할 수 없습니다.');
    const key = JSON.stringify([target.Run, target.Dispatch, target.id]);
    // Each dispatch cache is refreshed when a later public receipt is observed.
    const version = BigInt(target.latestSequence ?? 0), prior = cache.get(key);
    if (!prior || prior.version < version) {
      const promise = owner.api('/api/run/tool/query', { Project: owner.project, Goal: owner.goal, Task: owner.task, Call: target.id, Run: manifest.Execution, Agent: target.Run, Dispatch: target.Dispatch, After: 0, Limit: 100 });
      const entry = { version, promise }; cache.set(key, entry);
      promise.catch(() => { if (cache.get(key) === entry) cache.delete(key); });
    }
    const log = await cache.get(key).promise;
    if (generation !== overview.generation || overview.runs.get(target.Run)?.manifest.Execution !== manifest.Execution) throw Error('실행 범위가 변경되었습니다. 현재 기록을 다시 여세요.');
    return toolEvidence(log, target);
  };
}
