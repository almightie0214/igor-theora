import { recoveryStore } from './recovery-store.js';
import { text, eventLabel, renderLog } from './run-evidence.js';
import { notice } from './log-presentation.js';
import { logKey } from './run-log-batch.js';

// Invocation identities only reconcile owner snapshots; they are not UI groups.
export function createProgressView(model, identity) {
  const store = recoveryStore('run-reader', identity);
  let saved = {}; try { saved = store.read() || {}; } catch {}
  const root = text('section'), viewport = text('div'), section = text('div');
  const status = text('p'), newer = text('button');
  section.className = 'progress-section'; section.setAttribute('aria-label', '현재 읽는 구간');
  root.className = 'progress-reader'; viewport.className = 'progress-log';
  status.className = 'progress-reader-status'; status.setAttribute('role', 'status'); status.setAttribute('aria-live', 'polite');
  newer.type = 'button'; newer.hidden = true; newer.dataset.newRecords = '';
  viewport.tabIndex = 0; viewport.setAttribute('role', 'log'); viewport.setAttribute('aria-label', '작업 로그');
  const empty = text('p', '아직 작업 로그가 없습니다.'); viewport.append(empty); root.append(section, status, newer, viewport);
  const entries = new Map();
  let follow = saved.follow !== false, top = Number(saved.top) || 0;
  let disposed = false, busy = false, restoring = true, frame = 0, writtenTop = 0, unread = Number(saved.unread) || 0, more = false;
  let latest = Number(saved.latest) || 0, hasHistory = Number.isSafeInteger(saved.latest);
  const run = model.selected, agent = model.agentID;
  const ownsSelection = () => !disposed && model.selected === run && model.agentID === agent;
  const visible = () => ownsSelection() && root.isConnected && viewport.getClientRects().length > 0;
  const persist = () => { if (!restoring) try { store.write({ follow, top, unread, latest }); } catch {} };
  const showActivity = () => {
    newer.hidden = !unread;
    newer.textContent = unread ? `새 기록 ${unread}건 · 최신으로 이동` : '';
    status.textContent = model.error ? `작업 로그 조회 실패 · ${model.error}` : more ? '작업 로그의 남은 기록을 이어 받는 중입니다.' : '';
  };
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
    if (follow) unread = 0;
    showActivity();
    persist();
  });
  newer.addEventListener('click', () => { restoring = false; follow = true; unread = 0; showActivity(); position(); });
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
    if (signature === entry.signature) return false;
    const opened = [...entry.host.querySelectorAll('details')].map(detail => detail.open);
    entry.host.replaceChildren(); renderLog(entry.host, log, { time: entry.time, speaker: entry.speaker || model.agent?.Executor || '에이전트' });
    entry.host.querySelectorAll('details').forEach((detail, index) => { if (index < opened.length) detail.open = opened[index]; });
    entry.signature = signature;
    return true;
  }
  function update() {
    if (!ownsSelection()) return;
    const agent = model.agent;
    more = agent?.More || false;
    let activity = 0;
    let nextLatest = latest;
    for (const event of agent?.Events || []) {
      const match = /^dispatch\/(.+)\/(intent|response|usage)$/.exec(event.Reference || '');
      if (!match && ['invocation', 'usage'].includes(event.Kind)) continue;
      const key = JSON.stringify([event.Run, match ? match[1] : `event:${event.Sequence}`]);
      let entry = entries.get(key);
      let fresh = false;
      if (!entry) {
        const host = text('div');
        host.dataset.section = event.Section || '작업 로그';
        entry = { host, agent: event.Run, speaker: event.Executor, dispatch: match?.[1], time: event.RecordedAt || '', sequence: event.Sequence, signature: '' };
        entries.set(key, entry); viewport.append(host);
        fresh = true;
        if (!match) notice(host, eventLabel(event), false, { time: entry.time, speaker: 'Studio' });
      }
      const log = match && model.logs.get(logKey(event.Run, match[1]));
      const changed = log ? updateLog(entry, log) : false;
      if ((fresh || changed) && (!hasHistory || event.Sequence > latest)) activity++;
      nextLatest = Math.max(nextLatest, event.Sequence || 0);
    }
    if (model.pages) {
      const ordered = [...entries.values()].sort((a, b) => a.time.localeCompare(b.time) || a.sequence - b.sequence || a.agent.localeCompare(b.agent));
      ordered.forEach((entry, index) => { if (viewport.children[index + 1] !== entry.host) viewport.insertBefore(entry.host, viewport.children[index + 1] || null); });
    }
    empty.hidden = entries.size > 0;
    if (hasHistory && !follow) unread += activity;
    if (follow) unread = 0;
    latest = nextLatest; hasHistory = true;
    showActivity();
    position();
  }
  async function poll() {
    if (busy || model.loading || !visible()) return;
    busy = true;
    try {
      await model.moreEvents(true);
      if (!visible() || model.error) return;
      update();
      if (!more) { restoring = false; position(); }
    } finally { busy = false; showActivity(); }
  }
  const timer = setInterval(() => { void poll(); }, 1000);
  return {
    element: root,
    mount(panel) { panel.append(root); update(); cancelAnimationFrame(frame); frame = requestAnimationFrame(() => { position(); void poll(); }); },
    update,
    dispose() { persist(); disposed = true; clearInterval(timer); cancelAnimationFrame(frame); resize.disconnect(); }
  };
}
