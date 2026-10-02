// Project metadata carries invalidation only. Canonical snapshots remain the
// authority, and must start after ready installs the server-side subscription.
export async function openProjectChanges(bearer, project, { signal, onEvent, transport = fetch }) {
  let response;
  try {
    response = await transport('/api/project/changes/stream', {
      method: 'POST', headers: { 'Content-Type': 'application/json', ...(bearer ? { Authorization: `Bearer ${bearer}` } : {}) },
      body: JSON.stringify({ Project: project }), cache: 'no-store', credentials: 'omit', redirect: 'error', signal,
    });
    if (response.status === 401 || response.status === 403) return 'auth_required';
    if (!response.ok) return 'reconnecting';
    if (response.headers.get('Content-Type') !== 'text/event-stream' || !response.body) throw Error('invalid_project_stream');
    await readProjectChanges(response.body, onEvent);
  } catch { /* Abort, malformed frames and disconnects never authorize snapshots. */ }
  return signal.aborted ? 'closed' : 'reconnecting';
}

export async function readProjectChanges(stream, onEvent) {
  const reader = stream.getReader(), decoder = new TextDecoder('utf-8', { fatal: true });
  let buffer = '', lines = [], size = 0, ready = false;
  try {
    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      // Frames carry only bounded projection categories; bound bytes before decoding or appending.
      for (const byte of value) {
        if (++size > 4096) throw Error('project_event_too_large');
        buffer += decoder.decode(new Uint8Array([byte]), { stream: true });
        if (byte !== 10) continue;
        const line = buffer.slice(0, -1).replace(/\r$/, ''); buffer = '';
        if (line) { lines.push(line); continue; }
        size = 0;
        const fields = lines.filter(line => !line.startsWith(':')); lines = [];
        if (!fields.length) continue;
        if (fields.length !== 2 || !/^event: ?(ready|changed|server_closing)$/.test(fields[0]) || !/^data: /.test(fields[1])) throw Error('invalid_project_event');
        const type = fields[0].slice(6).trim();
        const data = JSON.parse(fields[1].slice(6));
        const scopes = data?.Scopes;
        if (type === 'changed' ? !scopes?.length || !Array.isArray(scopes) || Object.keys(data).length !== 1 || scopes.length > 6 || new Set(scopes).size !== scopes.length || scopes.some(scope => !['flow','crew','studio','accounts','rotation','session'].includes(scope)) : JSON.stringify(data) !== '{}') throw Error('invalid_project_event');
        if (type === 'ready' ? ready : type === 'changed' && !ready) throw Error('invalid_project_event_order');
        if (type === 'ready') ready = true;
        onEvent(type, scopes);
        if (type === 'server_closing') return;
      }
    }
    decoder.decode();
  } finally { await reader.cancel().catch(() => {}); reader.releaseLock(); }
}
