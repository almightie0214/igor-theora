import { recoveryStore } from './recovery-store.js';
import { text, eventLabel, renderLog } from './run-evidence.js';

// Invocation identities only reconcile owner snapshots; they are not UI groups.
export function createProgressView(model, identity) {
  const store = recoveryStore('run-reader', identity);
  let saved = {}; try { saved = store.read() || {}; } catch {}
  const root = text('section'), viewport = text('div');
  root.className = 'progress-reader'; viewport.className = 'progress-log';
  viewport.tabIndex = 0; viewport.setAttribute('role', 'log'); viewport.setAttribute('aria-label', '작업 로그');
  const empty = text('p', '아직 작업 로그가 없습니다.'); viewport.append(empty); root.append(viewport);
  const entries = new Map();
  let follow = saved.follow !== false, top = Number(saved.top) || 0;
  let disposed = false, busy = false, restoring = true, frame = 0, writtenTop = 0;
  const run = model.selected, agent = model.agentID;
  const ownsSelection = () => !disposed && model.selected === run && model.agentID === agent;
  const visible = () => ownsSelection() && root.isConnected && viewport.getClientRects().length > 0;
  const persist = () => { if (!restoring) try { store.write({ follow, top }); } catch {} };
  function position() {
    if (!visible()) return;
    viewport.scrollTop = follow ? viewport.scrollHeight : top;
    writtenTop = viewport.scrollTop;
    if (!restoring) { top = viewport.scrollTop; persist(); }
  }
  viewport.addEventListener('scroll', () => {
    if (!visible() || viewport.scrollTop === writtenTop) return;
    restoring = false;
    top = viewport.scrollTop;
    follow = viewport.scrollHeight - top - viewport.clientHeight <= 2;
    persist();
  });
  viewport.addEventListener('toggle', position, true);
  const resize = new ResizeObserver(position); resize.observe(viewport);
  function update() {
    if (!ownsSelection()) return;
    for (const event of model.agent?.Events || []) {
      const match = /^dispatch\/(.+)\/(intent|response|usage)$/.exec(event.Reference || '');
      if (!match && ['invocation', 'usage'].includes(event.Kind)) continue;
      const key = match ? match[1] : `event:${event.Sequence}`;
      let entry = entries.get(key);
      if (!entry) {
        const host = text('div');
        entry = { host, dispatch: match?.[1], revision: 0, loaded: 0, pending: true, signature: '' };
        entries.set(key, entry); viewport.append(host);
        if (!match) { const message = text('p', eventLabel(event)); message.className = 'log-notice'; host.append(message); entry.pending = false; }
      }
      entry.revision = Math.max(entry.revision, event.Sequence);
    }
    empty.hidden = entries.size > 0;
    position();
  }
  async function poll() {
    if (busy || model.loading || !visible()) return;
    busy = true;
    try {
      await model.moreEvents(true);
      if (!visible() || model.error) return;
      update();
      const dispatches = [...entries.values()].filter(entry => entry.dispatch);
      for (const entry of dispatches) {
        if (!visible() || model.loading) return;
        if (entry.loaded === entry.revision && !entry.pending && entry !== dispatches.at(-1)) continue;
        await model.openLog(entry.dispatch, true);
        if (!visible() || model.error) return;
        const log = model.log;
        if (!log || log.Dispatch !== entry.dispatch) continue;
        const signature = JSON.stringify(log);
        if (signature !== entry.signature) {
          const opened = [...entry.host.querySelectorAll('details')].map(d => d.open);
          entry.host.replaceChildren(); renderLog(entry.host, log);
          entry.host.querySelectorAll('details').forEach((d, i) => { if (i < opened.length) d.open = opened[i]; });
          entry.signature = signature;
        }
        entry.loaded = entry.revision;
        const calls = (log.Result?.content || []).filter(c => c.call);
        entry.pending = (!log.Response && !log.NoDispatch) || calls.some(c => !(log.ToolResults || []).some(r => r.Call === c.call.id && ['succeeded', 'failed'].includes(r.Status)));
        position();
      }
      if (!model.agent?.More) { restoring = false; position(); }
    } finally { busy = false; }
  }
  const timer = setInterval(() => { void poll(); }, 1000);
  return {
    element: root,
    mount(panel) { panel.append(root); update(); cancelAnimationFrame(frame); frame = requestAnimationFrame(() => { position(); void poll(); }); },
    update,
    dispose() { persist(); disposed = true; clearInterval(timer); cancelAnimationFrame(frame); resize.disconnect(); }
  };
}
