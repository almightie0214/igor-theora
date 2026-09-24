export const logKey = (agent, dispatch) => JSON.stringify([agent, dispatch]);
export const dispatchOf = event => /^dispatch\/(.+)\/(intent|response|usage)$/.exec(event.Reference || '')?.[1];
function pendingLog(log) {
  const calls = (log.Result?.content || []).filter(content => content.call);
  return (!log.Response && !log.NoDispatch) || calls.some(content => !(log.ToolResults || []).some(result => result.Call === content.call.id && ['succeeded', 'failed'].includes(result.Status)));
}

// The server returns a complete event/body batch. Continue immediately only when
// its byte budget was reached; there is no timer between history pages.
export async function loadLogBatch(owner, bindings, pages, logs, current, changed) {
  const sources = bindings.map(binding => {
    const page = pages.get(binding.ID);
    const dispatches = [...new Set((page?.Events || []).map(dispatchOf).filter(Boolean))];
    return { Run: binding.NodeRun, Agent: binding.ID, After: page?.Next || 0,
      Refresh: dispatches.filter((dispatch, index) => index === dispatches.length - 1 || pendingLog(logs.get(logKey(binding.ID, dispatch)) || {})) };
  });
  while (sources.length && current()) {
    const data = await owner.api('/api/run/logs/query', { Project: owner.project, Goal: owner.goal, Task: owner.task, Sources: sources.map(source => ({ ...source, Refresh: [...source.Refresh] })) });
    if (!current()) return;
    if (!Array.isArray(data.Pages) || !data.Pages.length || data.Pages.length > sources.length) throw Error('빈 로그 묶음 응답');
    data.Pages.forEach((page, index) => {
      validatePage(page, sources[index], bindings, logs);
      if (index < data.Pages.length - 1 && (page.More || page.Refreshed < sources[index].Refresh.length)) throw Error('로그 묶음 순서 불일치');
    });
    for (const page of data.Pages) {
      const source = sources[0], binding = bindings.find(agent => agent.ID === source.Agent);
      const events = new Map((pages.get(source.Agent)?.Events || []).map(event => [event.Sequence, event]));
      for (const event of page.Events || []) events.set(event.Sequence, event);
      for (const log of page.Logs || []) logs.set(logKey(source.Agent, log.Dispatch), log);
      pages.set(source.Agent, { ...page, Events: [...events.values()], binding });
      if (page.More || page.Refreshed < source.Refresh.length) {
        if (page.Next === source.After && !page.Refreshed) throw Error('로그 조회 cursor가 진행되지 않았습니다.');
        source.After = page.Next; source.Refresh = source.Refresh.slice(page.Refreshed);
      } else sources.shift();
    }
    changed();
  }
}

function validatePage(page, source, bindings, logs) {
  const binding = bindings.find(agent => agent.ID === source.Agent), manifest = page.Manifest;
  if (!manifest || ['ID', 'NodeRun', 'Goal', 'Task', 'Node'].some(key => manifest[key] !== binding[key])) throw Error('AgentRun identity 불일치');
  if (!Number.isSafeInteger(page.Next) || page.Next < source.After || !Number.isSafeInteger(page.Refreshed) || page.Refreshed < 0 || page.Refreshed > source.Refresh.length) throw Error('로그 cursor 불일치');
  if ((page.Events || []).some(event => event.Run !== source.Agent || event.Sequence <= source.After || event.Sequence > page.Next)) throw Error('이벤트 identity 불일치');
  if ((page.Logs || []).some(log => log.Run !== source.Agent || !log.Dispatch)) throw Error('log Run identity 불일치');
  const bodies = new Set((page.Logs || []).map(log => log.Dispatch));
  if ((page.Events || []).some(event => dispatchOf(event) && !bodies.has(dispatchOf(event)) && !logs.has(logKey(source.Agent, dispatchOf(event))))) throw Error('로그 본문 누락');
}
