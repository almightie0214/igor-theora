import { recoveryStore } from './recovery-store.js';
import { text, eventLabel, renderLog } from './run-evidence.js';
import { notice } from './log-presentation.js';
import { logKey } from './run-log-batch.js';

// Invocation identities only reconcile owner snapshots; they are not UI groups.
export function createProgressView(model, identity) {
  const store = recoveryStore('run-reader', identity);
  let saved = {}; try { saved = store.read() || {}; } catch {}
  const root = text('section'), viewport = text('div'), section = text('div');
  section.className = 'progress-section'; section.setAttribute('aria-label', '현재 읽는 구간');
  root.className = 'progress-reader'; viewport.className = 'progress-log';
  viewport.tabIndex = 0; viewport.setAttribute('role', 'log'); viewport.setAttribute('aria-label', '작업 로그');
  const empty = text('p', '아직 작업 로그가 없습니다.'); viewport.append(empty); root.append(section, viewport);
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
    showSection();
    if (!restoring) { top = viewport.scrollTop; persist(); }
  }
  viewport.addEventListener('scroll', () => {
    showSection();
    if (!visible() || viewport.scrollTop === writtenTop) return;
    restoring = false;
    top = viewport.scrollTop;
    follow = viewport.scrollHeight - top - viewport.clientHeight <= 2;
    persist();
  });
  // Opening an output is a reading gesture. Preserve its header instead of
  // following the newly expanded body to the bottom.
  viewport.addEventListener('click', event => {
    if (!event.target.closest('summary.log-entry-head')) return;
    follow = false; restoring = false; top = viewport.scrollTop; persist();
  });
  viewport.addEventListener('toggle', event => {
    const entry = event.target;
    if (!visible() || !entry.matches?.('.log-entry')) return;
    if (!entry.open && !follow) {
      const offset = entry.getBoundingClientRect().top - viewport.getBoundingClientRect().top;
      if (offset < 0) top = Math.max(0, viewport.scrollTop + offset);
    }
    position();
    if (!entry.open && viewport.scrollHeight - viewport.scrollTop - viewport.clientHeight <= 2) { follow = true; persist(); }
  }, true);
  const resize = new ResizeObserver(position); resize.observe(viewport);
  function showSection() {
    const edge = viewport.getBoundingClientRect().top + 1;
    const hosts = [...viewport.children].filter(host => host.dataset.section);
    const current = hosts.find(host => host.getBoundingClientRect().bottom > edge) || hosts.at(-1);
    section.textContent = current?.dataset.section || '작업 로그';
  }
  function updateLog(entry, log) {
    const signature = JSON.stringify(log);
    if (signature === entry.signature) return;
    const opened = [...entry.host.querySelectorAll('details')].map(detail => detail.open);
    entry.host.replaceChildren(); renderLog(entry.host, log, { time: entry.time, speaker: entry.speaker || model.agent?.Executor || '에이전트' });
    entry.host.querySelectorAll('details').forEach((detail, index) => { if (index < opened.length) detail.open = opened[index]; });
    entry.signature = signature;
  }
  function update() {
    if (!ownsSelection()) return;
    for (const event of model.agent?.Events || []) {
      const match = /^dispatch\/(.+)\/(intent|response|usage)$/.exec(event.Reference || '');
      if (!match && ['invocation', 'usage'].includes(event.Kind)) continue;
      const key = JSON.stringify([event.Run, match ? match[1] : `event:${event.Sequence}`]);
      let entry = entries.get(key);
      if (!entry) {
        const host = text('div');
        host.dataset.section = event.Section || '작업 로그';
        entry = { host, agent: event.Run, speaker: event.Executor, dispatch: match?.[1], time: event.RecordedAt || '', signature: '' };
        entries.set(key, entry); viewport.append(host);
        if (!match) notice(host, eventLabel(event), false, { time: entry.time, speaker: 'Studio' });
      }
      const log = match && model.logs.get(logKey(event.Run, match[1]));
      if (log) updateLog(entry, log);
    }
    if (model.pages) {
      const ordered = [...entries.values()].sort((a, b) => a.time.localeCompare(b.time));
      ordered.forEach((entry, index) => { if (viewport.children[index + 1] !== entry.host) viewport.insertBefore(entry.host, viewport.children[index + 1] || null); });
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
