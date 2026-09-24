import { recoveryStore } from './recovery-store.js';
import { text, eventLabel, renderLog } from './run-evidence.js';
import { notice, roleLabel } from './log-presentation.js';
import { dispatchOf, logKey } from './run-log-batch.js';
import { lifecycleLabel, userStages } from './task-graph-model.js';

// Invocation identities only reconcile owner snapshots; they are not UI groups.
export function createProgressView(model, identity) {
  const store = recoveryStore('run-reader', identity);
  let saved = {}; try { saved = store.read() || {}; } catch {}
  const root = text('section'), stages = text('nav'), rounds = text('div'), viewport = text('div'), section = text('div');
  const status = text('p'), newer = text('button');
  stages.className = 'progress-stages'; stages.setAttribute('aria-label', '작업 단계');
  rounds.className = 'progress-rounds'; rounds.hidden = true;
  section.className = 'progress-section'; section.setAttribute('aria-label', '현재 읽는 구간');
  root.className = 'progress-reader'; viewport.className = 'progress-log';
  status.className = 'progress-reader-status'; status.setAttribute('role', 'status'); status.setAttribute('aria-live', 'polite');
  newer.type = 'button'; newer.hidden = true; newer.dataset.newRecords = '';
  viewport.tabIndex = 0; viewport.setAttribute('role', 'log'); viewport.setAttribute('aria-label', '작업 로그');
  const empty = text('p', '아직 작업 로그가 없습니다.'); viewport.append(empty); root.append(stages, rounds, section, status, newer, viewport);
  const entries = new Map();
  let follow = saved.follow !== false, top = Number(saved.top) || 0;
  let disposed = false, busy = false, restoring = true, frame = 0, sectionFrame = 0, writtenTop = 0, unread = Number(saved.unread) || 0, more = false;
  let visibleRecords = [], entryOrder = [], stageSignature = '';
  const latestByRun = new Map(Object.entries(saved.latestByRun || {}).map(([run, sequence]) => [run, Number(sequence) || 0]));
  let hasHistory = latestByRun.size > 0;
  const ownsSelection = () => !disposed;
  const visible = () => ownsSelection() && root.isConnected && viewport.getClientRects().length > 0;
  const recordContext = record => `${record.dataset.speaker || '발화자 미보고'} · ${roleLabel(record.dataset.role)} · ${record.dataset.stageLabel || '단계 미보고'} · ${record.dataset.round ? `${record.dataset.round}라운드` : '라운드 미보고'}`;
  const persist = () => { if (!restoring) try { store.write({ follow, top, unread, latestByRun: Object.fromEntries(latestByRun) }); } catch {} };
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
    scheduleSection();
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
    const current = visibleRecords.find(record => record.getBoundingClientRect().bottom > edge) || visibleRecords.at(-1);
    section.textContent = current ? recordContext(current) : '작업 로그';
  }
  function scheduleSection() {
    if (sectionFrame) return;
    sectionFrame = requestAnimationFrame(() => { sectionFrame = 0; showSection(); });
  }
  const orderedEntries = () => [...entries.values()].sort((a, b) => a.time.localeCompare(b.time) || a.sequence - b.sequence || a.run.localeCompare(b.run));
  function jump(stage, round) {
    const entry = orderedEntries().find(item => item.stage === stage && (round === undefined || item.round === round));
    if (!entry) return;
    rounds.hidden = true; follow = false; restoring = false;
    top = viewport.scrollTop + entry.host.getBoundingClientRect().top - viewport.getBoundingClientRect().top;
    position();
  }
  function chooseRound(stage, label) {
    const values = [...new Set(orderedEntries().filter(entry => entry.stage === stage).map(entry => entry.round))].sort((a, b) => a - b);
    rounds.dataset.stage = stage; rounds.replaceChildren(text('span', `${label} 라운드`));
    for (const round of values) {
      const button = text('button', `${round}라운드`); button.type = 'button';
      button.addEventListener('click', () => jump(stage, round));
      rounds.append(button);
    }
    rounds.hidden = false;
  }
  function showStages(timeline) {
    const progress = new Map((model.owner?.progress || []).map(item => [item.stage, item]));
    const available = new Set((timeline?.Events || []).map(event => event.Stage));
    const signature = JSON.stringify([[...progress].map(([stage, value]) => [stage, value.state, value.text]), [...available].sort()]);
    if (signature === stageSignature) return;
    stageSignature = signature;
    const values = [...userStages];
    if (progress.has('unknown') || available.has('unknown')) values.push({ key: 'unknown', label: '알 수 없는 단계' });
    stages.replaceChildren();
    for (const stage of values) {
      const value = progress.get(stage.key) || { state: 'unknown', text: `${stage.label} · 단계 근거 없음` };
      const button = text('button', `${stage.label} · ${lifecycleLabel(value.state)}`);
      button.type = 'button'; button.dataset.stage = stage.key; button.dataset.state = value.state; button.title = value.text;
      button.disabled = !available.has(stage.key);
      button.addEventListener('click', () => ['review', 'correction'].includes(stage.key) ? chooseRound(stage.key, stage.label) : jump(stage.key));
      stages.append(button);
    }
    if (!available.has(rounds.dataset.stage)) rounds.hidden = true;
  }
  function updateLog(entry, log) {
    if (entry.log === log) return false;
    entry.log = log;
    const signature = JSON.stringify(log);
    if (signature === entry.signature) return false;
    const opened = new Set([...entry.host.querySelectorAll('details[open][data-log-record]')].map(detail => detail.dataset.logRecord));
    entry.host.replaceChildren(); renderLog(entry.host, log, { time: entry.time, speaker: entry.speaker || '에이전트', stageLabel: entry.stageLabel, round: entry.round, record: entry.key });
    entry.host.querySelectorAll('details[data-log-record]').forEach(detail => { detail.open = opened.has(detail.dataset.logRecord); });
    entry.signature = signature;
    return true;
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
    top = writtenTop = viewport.scrollTop;
    showSection(); persist();
    return true;
  }
  function groupKey(record) {
    return JSON.stringify([record.dataset.speaker, record.dataset.role, record.dataset.stageLabel, record.dataset.round]);
  }
  function regroupFrom(ordered, start) {
    const affected = ordered.slice(start).flatMap(entry => [...entry.host.querySelectorAll('[data-log-record]')]);
    for (const entry of ordered.slice(start)) entry.host.querySelectorAll('.log-group-head').forEach(head => head.remove());
    for (const record of affected) record.classList.remove('log-group-start', 'log-group-end');
    let previous;
    for (let index = start - 1; index >= 0 && !previous; index--) previous = [...ordered[index].host.querySelectorAll('[data-log-record]')].at(-1);
    previous?.classList.remove('log-group-end');
    let previousKey = previous ? groupKey(previous) : undefined;
    for (const record of affected) {
      const key = groupKey(record);
      if (key !== previousKey) {
        previous?.classList.add('log-group-end');
        record.classList.add('log-group-start');
        const head = text('div', recordContext(record)); head.className = 'log-group-head'; head.setAttribute('role', 'heading'); head.setAttribute('aria-level', '4');
        record.before(head);
      }
      previous = record; previousKey = key;
    }
    previous?.classList.add('log-group-end');
    visibleRecords = ordered.flatMap(entry => [...entry.host.querySelectorAll('[data-log-record]')]);
  }
  function update() {
    if (!ownsSelection()) return;
    const anchor = readingAnchor();
    const timeline = model.timeline;
    more = timeline?.More || false;
    let activity = 0;
    const changedEntries = new Set();
    const nextLatest = new Map(latestByRun);
    for (const event of timeline?.Events || []) {
      const dispatch = dispatchOf(event);
      if (!dispatch && ['invocation', 'usage'].includes(event.Kind)) continue;
      const key = logKey(event.Run, dispatch || `event:${event.Sequence}`);
      let entry = entries.get(key);
      let fresh = false;
      if (!entry) {
        const host = text('div');
        host.dataset.section = event.Section || '작업 로그';
        entry = { host, key, run: event.Run, speaker: event.Executor, time: event.RecordedAt || '', sequence: event.Sequence, stage: event.Stage, stageLabel: event.StageLabel, round: event.Round, signature: '' };
        entries.set(key, entry); viewport.append(host);
        fresh = true; changedEntries.add(entry);
        if (!dispatch) notice(host, eventLabel(event), false, { time: entry.time, speaker: 'Studio', stageLabel: entry.stageLabel, round: entry.round, record: entry.key });
      }
      entry.stage = event.Stage; entry.stageLabel = event.StageLabel; entry.round = event.Round;
      const log = dispatch && model.logs.get(logKey(event.Run, dispatch));
      const changed = log ? updateLog(entry, log) : false;
      if (changed) changedEntries.add(entry);
      if ((fresh || changed) && event.Sequence > (latestByRun.get(event.Run) || 0)) activity++;
      nextLatest.set(event.Run, Math.max(nextLatest.get(event.Run) || 0, event.Sequence || 0));
    }
    const ordered = orderedEntries();
    const nextOrder = ordered.map(entry => entry.key);
    let firstChanged = nextOrder.findIndex((key, index) => entryOrder[index] !== key);
    if (firstChanged < 0) firstChanged = ordered.length;
    for (const entry of changedEntries) firstChanged = Math.min(firstChanged, ordered.indexOf(entry));
    ordered.forEach((entry, index) => {
      if (viewport.children[index + 1] === entry.host) return;
      viewport.insertBefore(entry.host, viewport.children[index + 1] || null);
      firstChanged = Math.min(firstChanged, index);
    });
    if (firstChanged < ordered.length) regroupFrom(ordered, firstChanged);
    entryOrder = nextOrder;
    empty.hidden = entries.size > 0;
    if (hasHistory && !follow) unread += activity;
    if (follow) unread = 0;
    latestByRun.clear();
    for (const [run, sequence] of nextLatest) latestByRun.set(run, sequence);
    hasHistory = true;
    showStages(timeline);
    showActivity();
    if (!restoreAnchor(anchor)) position();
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
    dispose() { persist(); disposed = true; clearInterval(timer); cancelAnimationFrame(frame); cancelAnimationFrame(sectionFrame); resize.disconnect(); }
  };
}
