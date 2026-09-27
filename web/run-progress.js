import { recoveryStore } from './recovery-store.js';
import { text } from './run-evidence.js';
import { createPublicItem, createPublicRecord, createPublicTool, roleLabel, updatePublicItem, updatePublicRecord, updatePublicTool } from './log-presentation.js';
import { lifecycleLabel, userStages } from './task-graph-model.js';

export function createProgressView(model, identity) {
  const store = recoveryStore('run-reader', identity);
  let saved = {}; try { saved = store.read() || {}; } catch {}
  const root = text('section'), stages = text('nav'), rounds = text('div'), viewport = text('div'), section = text('div');
  const status = text('p'), newer = text('button'), empty = text('p', '아직 작업 로그가 없습니다.');
  stages.className = 'progress-stages'; stages.setAttribute('aria-label', '작업 단계');
  rounds.className = 'progress-rounds'; rounds.hidden = true;
  section.className = 'progress-section'; section.setAttribute('aria-label', '현재 읽는 구간');
  root.className = 'progress-reader'; viewport.className = 'progress-log';
  status.className = 'progress-reader-status'; status.setAttribute('role', 'status'); status.setAttribute('aria-live', 'polite');
  newer.type = 'button'; newer.hidden = true; newer.dataset.newRecords = '';
  viewport.tabIndex = 0; viewport.setAttribute('role', 'log'); viewport.setAttribute('aria-label', '작업 로그');
  viewport.setAttribute('aria-busy', 'false'); viewport.append(empty); root.append(stages, rounds, section, status, newer, viewport);
  const entries = new Map();
  const stageButtons = new Map();
  let follow = saved.follow !== false, top = Number(saved.top) || 0, unread = Number(saved.unread) || 0;
  let disposed = false, restoring = true, frame = 0, sectionFrame = 0, writtenTop = 0, stageSignature = '', groupSignature = '', announced = -1;
  let visibleRecords = [], hasHistory = false;
  const visible = () => !disposed && root.isConnected && viewport.getClientRects().length > 0;
  const contextText = record => `${record.dataset.speaker || '발화자 미보고'} · ${roleLabel(record.dataset.role)} · ${record.dataset.stageLabel || '단계 미보고'} · ${record.dataset.round ? `${record.dataset.round}라운드` : '라운드 미보고'}`;
  const persist = () => { if (!restoring) try { store.write({ follow, top, unread }); } catch {} };
  function showActivity() {
    newer.hidden = !unread;
    newer.textContent = unread ? `새 기록 ${unread}건 · 최신으로 이동` : '';
    if (announced !== model.announcement) { status.textContent = model.notice || ''; announced = model.announcement; }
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
  }, true);
  const resize = new ResizeObserver(position); resize.observe(viewport);
  function showSection() {
    const edge = viewport.getBoundingClientRect().top + 1;
    const current = visibleRecords.find(record => record.getBoundingClientRect().bottom > edge) || visibleRecords.at(-1);
    section.textContent = current ? contextText(current) : '작업 로그';
  }
  function scheduleSection() {
    if (!sectionFrame) sectionFrame = requestAnimationFrame(() => { sectionFrame = 0; showSection(); });
  }
  const orderedEntries = () => model.dispatches.map(dispatch => entries.get(dispatch.key)).filter(Boolean);
  function jump(stage, round) {
    const entry = orderedEntries().find(value => value.dispatch.stage === stage && (round === undefined || value.dispatch.round === round));
    if (!entry) return;
    rounds.hidden = true; follow = false; restoring = false;
    top = viewport.scrollTop + entry.host.getBoundingClientRect().top - viewport.getBoundingClientRect().top; position();
  }
  function chooseRound(stage, label) {
    const values = [...new Set(orderedEntries().filter(entry => entry.dispatch.stage === stage).map(entry => entry.dispatch.round))].sort((a, b) => a - b);
    rounds.dataset.stage = stage; rounds.replaceChildren(text('span', `${label} 라운드`));
    for (const round of values) {
      const button = text('button', `${round}라운드`); button.type = 'button'; button.addEventListener('click', () => jump(stage, round)); rounds.append(button);
    }
    rounds.hidden = false;
  }
  function showStages(dispatches) {
    const progress = new Map((model.owner.progress || []).map(item => [item.stage, item]));
    const available = new Set(dispatches.map(dispatch => dispatch.stage));
    const signature = JSON.stringify([[...progress].map(([stage, value]) => [stage, value.state, value.text]), [...available].sort()]);
    if (signature === stageSignature) return;
    stageSignature = signature;
    const values = [...userStages];
    if (progress.has('unknown') || available.has('unknown')) values.push({ key: 'unknown', label: '알 수 없는 단계' });
    const activeStages = new Set(values.map(stage => stage.key));
    for (const [key, button] of stageButtons) if (!activeStages.has(key)) { button.remove(); stageButtons.delete(key); }
    for (const [index, stage] of values.entries()) {
      const value = progress.get(stage.key) || { state: 'unknown', text: `${stage.label} · 단계 근거 없음` };
      let button = stageButtons.get(stage.key);
      if (!button) {
        button = text('button'); button.type = 'button'; button.dataset.stage = stage.key;
        button.addEventListener('click', () => ['review', 'correction'].includes(stage.key) ? chooseRound(stage.key, stage.label) : jump(stage.key));
        stageButtons.set(stage.key, button);
      }
      button.textContent = `${stage.label} · ${lifecycleLabel(value.state)}`; button.dataset.state = value.state; button.title = value.text;
      button.disabled = !available.has(stage.key);
      if (stages.children[index] !== button) stages.insertBefore(button, stages.children[index] || null);
    }
    if (!available.has(rounds.dataset.stage)) rounds.hidden = true;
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
  function syncDispatch(entry, dispatch) {
    let activity = 0;
    const context = { speaker: dispatch.executor, stageLabel: dispatch.stageLabel, round: dispatch.round, record: dispatch.key };
    const targetContext = target => ({ ...context, time: target.time });
    for (const item of dispatch.items) {
      let row = entry.records.get(`item:${item.id}`);
      if (!row) { row = createPublicItem(item, targetContext(item)); entry.records.set(`item:${item.id}`, row); entry.host.append(row); activity++; }
      else if (updatePublicItem(row, item)) activity++;
    }
    for (const call of dispatch.calls) {
      let row = entry.records.get(`call:${call.id}`);
      if (!row) { row = createPublicTool(call, targetContext(call)); entry.records.set(`call:${call.id}`, row); entry.host.append(row); activity++; }
      else if (updatePublicTool(row, call)) activity++;
    }
    for (const record of dispatch.records) {
      let row = entry.records.get(`record:${record.id}`);
      if (!row) { row = createPublicRecord(record, targetContext(record)); entry.records.set(`record:${record.id}`, row); entry.host.append(row); activity++; }
      else if (updatePublicRecord(row, record)) activity++;
    }
    entry.dispatch = dispatch; return activity;
  }
  function regroup(ordered) {
    const signature = JSON.stringify(ordered.map(entry => [entry.dispatch.key, entry.dispatch.executor, entry.dispatch.stageLabel, entry.dispatch.round, entry.records.size]));
    if (signature === groupSignature) return;
    groupSignature = signature;
    for (const entry of ordered) entry.host.querySelectorAll('.log-group-head').forEach(head => head.remove());
    const records = ordered.flatMap(entry => [...entry.host.querySelectorAll('[data-log-record]')]);
    for (const record of records) record.classList.remove('log-group-start', 'log-group-end');
    let previous, previousKey;
    for (const record of records) {
      const key = JSON.stringify([record.dataset.speaker, record.dataset.role, record.dataset.stageLabel, record.dataset.round]);
      if (key !== previousKey) {
        previous?.classList.add('log-group-end'); record.classList.add('log-group-start');
        const head = text('div', contextText(record)); head.className = 'log-group-head'; head.setAttribute('role', 'heading'); head.setAttribute('aria-level', '4'); record.before(head);
      }
      previous = record; previousKey = key;
    }
    previous?.classList.add('log-group-end'); visibleRecords = records;
  }
  function update() {
    if (disposed) return;
    const anchor = readingAnchor(), dispatches = model.dispatches;
    let activity = 0;
    const active = new Set(dispatches.map(dispatch => dispatch.key));
    for (const [key, entry] of entries) if (!active.has(key)) { entry.host.remove(); entries.delete(key); groupSignature = ''; }
    for (const dispatch of dispatches) {
      let entry = entries.get(dispatch.key);
      if (!entry) { entry = { host: text('div'), records: new Map(), dispatch }; entries.set(dispatch.key, entry); viewport.append(entry.host); }
      activity += syncDispatch(entry, dispatch);
    }
    const ordered = orderedEntries();
    ordered.forEach((entry, index) => { if (viewport.children[index + 1] !== entry.host) viewport.insertBefore(entry.host, viewport.children[index + 1] || null); });
    regroup(ordered);
    viewport.setAttribute('aria-busy', String(model.loading));
    empty.hidden = model.loading || !model.verifiedEmpty || entries.size > 0;
    if (hasHistory && !follow) unread += activity;
    if (follow) unread = 0;
    hasHistory = true; showStages(dispatches); showActivity();
    if (!restoreAnchor(anchor)) position();
  }
  return {
    element: root,
    mount(panel) { panel.append(root); update(); cancelAnimationFrame(frame); frame = requestAnimationFrame(position); },
    update,
    dispose() { persist(); disposed = true; cancelAnimationFrame(frame); cancelAnimationFrame(sectionFrame); resize.disconnect(); },
  };
}
