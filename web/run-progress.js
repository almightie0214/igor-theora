import { taskInputState } from './task-input-model.js';
import { createToolDetailLoader } from './log-details.js';
import { recoveryStore } from './recovery-store.js';
import { text } from './run-evidence.js';
import { createPublicItem, createPublicRecord, createPublicTool, updatePublicItem, updatePublicRecord, updatePublicTool } from './log-presentation.js';

export function createProgressView(model, identity) {
  const store = recoveryStore('run-reader', identity);
  let saved = {}; try { saved = store.read() || {}; } catch {}
  const root = text('section'), viewport = text('div'), section = text('div');
  const status = text('p'), newer = text('button'), empty = text('p', '아직 작업 로그가 없습니다.');
  const retry = text('button', '로그 다시 불러오기'); retry.type = 'button'; retry.dataset.logRetry = ''; retry.hidden = true;
  retry.onclick = () => void model.load(model.fingerprint, true);
  section.className = 'progress-section'; section.setAttribute('aria-label', '현재 읽는 구간');
  root.className = 'progress-reader'; viewport.className = 'progress-log';
  status.className = 'progress-reader-status'; status.setAttribute('role', 'status'); status.setAttribute('aria-live', 'polite');
  newer.type = 'button'; newer.hidden = true; newer.dataset.newRecords = '';
  viewport.tabIndex = 0; viewport.setAttribute('role', 'log'); viewport.setAttribute('aria-label', '작업 로그');
  viewport.setAttribute('aria-busy', 'false'); viewport.append(empty); root.append(section, status, retry, newer, viewport);
  const rows = new Map(), rails = new Map();
  const loadToolDetails = model.owner && model.runs ? createToolDetailLoader(model) : undefined;
  function findToolSource(source) {
    const target = [...(model.targets?.values() || [])].find(item => item.type === 'call' && item.id === source.id && item.Run === source.run);
    if (!target) return null;
    return { label: `${target.summary || target.name} · ${target.subject || target.id}`, open() {
      const detail = [...viewport.querySelectorAll('[data-call-key]')].find(node => node.dataset.callKey === target.key);
      const entry = detail?.closest('details.log-entry');
      if (!entry) return;
      follow = false; entry.open = true; entry.querySelector('summary').focus({ preventScroll: true });
      detail.scrollIntoView({ block: 'center' });
    } };
  }
  let follow = saved.follow !== false, top = Number(saved.top) || 0, unread = Number(saved.unread) || 0;
  let disposed = false, restoring = true, frame = 0, sectionFrame = 0, writtenTop = 0;
  let visibleRecords = [], hasHistory = false;
  const visible = () => !disposed && root.isConnected && viewport.getClientRects().length > 0;
  const persist = () => { if (!restoring) try { store.write({ follow, top, unread }); } catch {} };
  function showActivity() {
    newer.hidden = !unread;
    newer.textContent = unread ? `새 기록 ${unread}건 · 최신으로 이동` : '';
    const notice = model.error ? `로그 조회 실패 · ${model.error}` : ['reconnecting', 'auth_required', 'scope_reset', 'closed', 'error'].includes(model.connection) ? model.notice || '' : '';
    if (status.textContent !== notice) status.textContent = notice;
    status.hidden = !notice; retry.hidden = !model.retryable;
  }
  function position() {
    if (!visible()) return;
    viewport.scrollTop = follow ? viewport.scrollHeight : top; writtenTop = viewport.scrollTop; showSection();
    if (!restoring) { top = viewport.scrollTop; persist(); }
  }
  viewport.addEventListener('scroll', () => {
    scheduleSection();
    if (!visible() || viewport.scrollTop === writtenTop) return;
    restoring = false; top = viewport.scrollTop;
    follow = viewport.scrollHeight - top - viewport.clientHeight <= 2;
    if (follow) unread = 0;
    showActivity(); persist();
  });
  newer.addEventListener('click', () => { restoring = false; follow = true; unread = 0; showActivity(); position(); });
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
    const current = visibleRecords.find(record => record.getBoundingClientRect().bottom > edge) || visibleRecords.at(-1);
    section.textContent = current ? `${current.dataset.worker || '담당 에이전트 미확인'} · ${current.querySelector('.log-source')?.textContent || '진행 기록'}` : '작업 로그';
  }
  function scheduleSection() {
    if (!sectionFrame) sectionFrame = requestAnimationFrame(() => { sectionFrame = 0; showSection(); });
  }
  function readingAnchor() {
    if (follow || !visible()) return null;
    const edge = viewport.getBoundingClientRect().top;
    const record = visibleRecords.find(item => item.getBoundingClientRect().bottom > edge + 1);
    return record && { id: record.dataset.logRecord, offset: record.getBoundingClientRect().top - edge };
  }
  function restoreAnchor(anchor) {
    if (!anchor) return false;
    const record = visibleRecords.find(item => item.dataset.logRecord === anchor.id);
    if (!record) return false;
    viewport.scrollTop += record.getBoundingClientRect().top - viewport.getBoundingClientRect().top - anchor.offset;
    top = writtenTop = viewport.scrollTop; showSection(); persist(); return true;
  }
  function syncRow(activity) {
    const member = activity.members[0], context = { speaker: activity.worker, time: activity.time, record: 'activity', loadToolDetails, findToolSource };
    let row = rows.get(activity.id), changed = false;
    if (activity.kind === 'input') {
      const signature = JSON.stringify(member.input);
      if (!row) { row = text('article'); row.className = 'log-entry task-input-record'; rows.set(activity.id, row); }
      if (row.dataset.inputSignature !== signature) {
        row.replaceChildren(text('p', member.input.Body), text('small', taskInputState(member.input)));
        row.dataset.inputSignature = signature; changed = true;
      }
      row.dataset.logRecord = activity.id; row.dataset.worker = activity.worker;
      return { row, changed };
    }
    if (!row) {
      row = activity.kind === 'message' ? createPublicItem(member, context)
        : activity.kind === 'record' ? createPublicRecord(member, context) : createPublicTool(activity, context);
      rows.set(activity.id, row); changed = true;
    } else changed = activity.kind === 'message' ? updatePublicItem(row, member)
      : activity.kind === 'record' ? updatePublicRecord(row, member) : updatePublicTool(row, activity);
    row.dataset.logRecord = activity.id; row.dataset.worker = activity.worker; return { row, changed };
  }
  function segments(activities) {
    const result = [];
    for (const activity of activities) {
      let segment = result.at(-1);
      if (!segment || segment.worker !== activity.worker) {
        segment = { key: activity.id, worker: activity.worker, activities: [] }; result.push(segment);
      }
      segment.activities.push(activity);
    }
    return result;
  }
  function syncRails(activities) {
    let changes = 0;
    const activeRows = new Set(activities.map(activity => activity.id)), activeRails = new Set();
    for (const [key, row] of rows) if (!activeRows.has(key)) { row.remove(); rows.delete(key); }
    for (const [index, segment] of segments(activities).entries()) {
      activeRails.add(segment.key);
      let rail = rails.get(segment.key);
      if (!rail) {
        const host = text('section'), title = text('h4', segment.worker), body = text('div');
        host.className = 'worker-rail'; title.className = 'worker-rail-title'; body.className = 'worker-rail-body';
        host.setAttribute('role', 'region'); host.setAttribute('aria-label', segment.worker); host.append(title, body);
        rail = { host, body }; rails.set(segment.key, rail);
      }
      for (const activity of segment.activities) {
        const synced = syncRow(activity); changes += Number(synced.changed);
        if (synced.row.parentElement !== rail.body) rail.body.append(synced.row);
      }
      if (viewport.children[index + 1] !== rail.host) viewport.insertBefore(rail.host, viewport.children[index + 1] || null);
    }
    for (const [key, rail] of rails) if (!activeRails.has(key)) { rail.host.remove(); rails.delete(key); }
    visibleRecords = activities.map(activity => rows.get(activity.id)).filter(Boolean); return changes;
  }
  function update() {
    if (disposed) return;
    const anchor = readingAnchor(), activities = model.activities;
    const activity = syncRails(activities);
    viewport.setAttribute('aria-busy', String(model.loading));
    empty.hidden = model.loading || !model.verifiedEmpty || activities.length > 0;
    if (hasHistory && !follow) unread += activity;
    if (follow) unread = 0;
    hasHistory = true; showActivity();
    if (!restoreAnchor(anchor)) position();
  }
  return {
    element: root,
    mount(panel) { panel.append(root); update(); cancelAnimationFrame(frame); frame = requestAnimationFrame(position); },
    update,
    dispose() { persist(); disposed = true; cancelAnimationFrame(frame); cancelAnimationFrame(sectionFrame); resize.disconnect(); },
  };
}
