import { recoveryStore } from './recovery-store.js';
import { text, eventLabel, renderLog } from './run-evidence.js';

// Keep the reader DOM across query/loading and tab changes. Only presentation
// positions are persisted; logs/receipts themselves are always owner queries.
export function createProgressView(model, identity) {
  const store = recoveryStore('run-reader', identity);
  let saved = {}; try { saved = store.read() || {}; } catch {}
  const root = text('section'), toolbar = text('div'), viewport = text('div');
  root.className = 'progress-reader'; viewport.className = 'progress-log'; viewport.tabIndex = 0; viewport.setAttribute('aria-label', '진행 로그 읽기');
  let follow = saved.follow === true, top = Number(saved.top) || 0, last = Number(saved.last) || 0;
  const expanded = new Set(saved.expanded || []), cards = new Map();
  const dispatches = new Set(saved.dispatches || []), outputs = new Set(saved.outputs || []);
  let restoring = true, started = false, disposed = false, loaded = Number(saved.loaded) || 0;
  const run = model.selected, agent = model.agentID;
  const ownsSelection = () => !disposed && model.selected === run && model.agentID === agent;
  const refresh = text('button', '새 기록 확인'), newest = text('button', '새 내용 없음');
  const label = text('label', '자동 따라가기 '), checkbox = document.createElement('input'); checkbox.type = 'checkbox'; checkbox.checked = follow; label.append(checkbox);
  const persist = () => { if (restoring) return; try { store.write({ follow, top, last, loaded, expanded: [...expanded], dispatches: [...dispatches], outputs: [...outputs] }); } catch {} };
  const end = () => { viewport.scrollTop = viewport.scrollHeight; top = viewport.scrollTop; last = model.agent?.Next || last; newest.textContent = '최신 기록을 보고 있습니다'; persist(); };
  refresh.type = newest.type = 'button'; refresh.addEventListener('click', () => model.moreEvents()); newest.addEventListener('click', end);
  checkbox.addEventListener('change', () => { follow = checkbox.checked; if (follow) end(); persist(); });
  viewport.addEventListener('scroll', () => { if (restoring || !root.isConnected) return; top = viewport.scrollTop; if (viewport.scrollHeight - top - viewport.clientHeight > 24) { follow = false; checkbox.checked = false; } persist(); });
  toolbar.append(refresh, newest, label); root.append(toolbar, viewport);
  let shownLog;
  function update() {
    refresh.disabled = model.loading; refresh.textContent = model.agent?.More ? '다음 기록 불러오기' : '새 기록 확인';
    for (const event of model.agent?.Events || []) {
      if (cards.has(event.Sequence)) continue;
      const card = text('details'); card.dataset.sequence = event.Sequence;
      card.open = expanded.has(event.Sequence);
      card.append(text('summary', `${eventLabel(event)} · 기록 ${event.Sequence}`));
      const match = /^dispatch\/(.+)\/(intent|response|usage)$/.exec(event.Reference || '');
      const logHost = text('div');
      if (match) {
        const button = text('button', '응답·출력 읽기'); button.type = 'button';
        button.addEventListener('click', () => { dispatches.add(match[1]); persist(); void model.openLog(match[1]); }); card.append(button);
      }
      card.append(logHost);
      card.addEventListener('toggle', () => { if (card.open) expanded.add(event.Sequence); else expanded.delete(event.Sequence); persist(); });
      cards.set(event.Sequence, { card, logHost, dispatch: match?.[1] }); viewport.append(card);
    }
    if (model.log && model.log !== shownLog) {
      shownLog = model.log;
      for (const value of cards.values()) if (value.dispatch === shownLog.Dispatch) {
        value.logHost.replaceChildren(); renderLog(value.logHost, shownLog);
        value.logHost.querySelectorAll('.readable-output > details').forEach((details, i) => {
          const key = JSON.stringify([value.dispatch, i]); details.open = outputs.has(key);
          details.addEventListener('toggle', () => { if (details.open) outputs.add(key); else outputs.delete(key); persist(); });
        });
      }
    }
    const unseen = (model.agent?.Events || []).filter(e => e.Sequence > last).length;
    newest.textContent = unseen ? `새 기록 ${unseen}개 · 끝으로 이동` : cards.size ? '최신 기록을 보고 있습니다' : '아직 진행 기록이 없습니다';
    loaded = Math.max(loaded, model.agent?.Next || 0);
    if (root.isConnected && !restoring) { if (follow) end(); else viewport.scrollTop = top; }
  }
  async function restore() {
    while (ownsSelection() && model.agent?.More && model.agent.Next < loaded) {
      const before = model.agent.Next; await model.moreEvents();
      if (model.error || model.agent?.Next === before) break;
    }
    if (!dispatches.size) {
      const latest = [...cards.values()].filter(value => value.dispatch).at(-1);
      if (latest) { latest.card.open = true; expanded.add(Number(latest.card.dataset.sequence)); dispatches.add(latest.dispatch); }
    }
    for (const dispatch of dispatches) {
      if (!ownsSelection() || model.error) break;
      if ([...cards.values()].some(card => card.dispatch === dispatch)) await model.openLog(dispatch);
    }
    if (!ownsSelection()) { started = false; return; }
    restoring = false; update(); persist();
  }
  return { mount(panel) { panel.append(root); update(); if (!started) { started = true; void restore(); } }, update, dispose() { persist(); disposed = true; } };
}
