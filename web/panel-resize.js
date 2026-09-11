import { displayDefaults, readDisplayPreferences, saveDisplayPreferences } from './display-preferences.js';

const mounts = new WeakMap();
const clamp = (value, min, max) => Math.max(min, Math.min(max, value));

export function mountPanelResize(root) {
  mounts.get(root)?.();
  const app = root.querySelector('.app-shell');
  const sidebar = root.querySelector('.sidebar');
  const layout = root.querySelector('.work-layout');
  const detail = root.querySelector('.detail-area');
  sidebar.id = 'workspace-navigation';
  detail.id = 'workspace-detail';
  const toolbar = document.createElement('div');
  toolbar.className = 'panel-controls';
  toolbar.innerHTML = `<button type="button" data-toggle-left aria-controls="workspace-navigation">탐색 접기</button>
    <button type="button" data-toggle-right aria-controls="workspace-detail" disabled>상세 열기</button>
    <button type="button" data-reset-panels>패널 폭 초기화</button>`;
  app.querySelector('main').prepend(toolbar);
  let prefs = readDisplayPreferences(), hasDetail = false, drag;
  const controller = new AbortController();
  const on = (node, event, handler) => node.addEventListener(event, handler, { signal: controller.signal });
  const handles = {};
  for (const side of ['left', 'right']) {
    const handle = document.createElement('div');
    handle.className = `panel-separator panel-separator-${side}`;
    handle.tabIndex = 0;
    handle.setAttribute('role', 'separator');
    handle.setAttribute('aria-orientation', 'vertical');
    handle.setAttribute('aria-label', side === 'left' ? '탐색 패널 너비' : '상세 패널 너비');
    handle.setAttribute('aria-controls', side === 'left' ? sidebar.id : detail.id);
    handle.title = '방향키: 너비 조절 · Home/End: 최소/최대 · Enter: 접기 · 두 번 클릭: 폭 초기화 · Esc: 드래그 취소';
    if (side === 'left') sidebar.after(handle); else detail.before(handle);
    handles[side] = handle;
    on(handle, 'pointerdown', event => begin(event, side));
    on(handle, 'pointermove', move);
    on(handle, 'pointerup', event => { if (event.pointerId === drag?.id) finish(false); });
    on(handle, 'pointercancel', () => finish(true));
    on(handle, 'lostpointercapture', () => finish(true));
    on(handle, 'keydown', event => key(event, side));
    on(handle, 'dblclick', () => { prefs[`${side}Width`] = displayDefaults[`${side}Width`]; commit(); });
  }
  function limits(side) {
    if (side === 'left') return [180, Math.max(180, Math.min(360, app.clientWidth - 492))];
    return [280, Math.max(280, Math.min(560, layout.clientWidth - 372))];
  }
  function refresh() {
    const narrow = matchMedia('(max-width: 700px)').matches;
    const stacked = narrow || layout.clientWidth < 652;
    app.classList.toggle('panels-stacked', stacked);
    app.classList.toggle('navigation-collapsed', prefs.leftCollapsed);
    sidebar.hidden = prefs.leftCollapsed;
    for (const side of ['left', 'right']) {
      const [min, max] = limits(side), handle = handles[side];
      const width = clamp(prefs[`${side}Width`], min, max);
      app.style.setProperty(`--${side}-panel-width`, `${width}px`);
      handle.setAttribute('aria-valuemin', min);
      handle.setAttribute('aria-valuemax', max);
      handle.setAttribute('aria-valuenow', width);
      handle.setAttribute('aria-valuetext', `${width}px${(side === 'left' ? narrow : stacked) ? ' · 좁은 화면에서는 전체 너비' : ''}`);
      const disabled = side === 'left' ? narrow : stacked;
      handle.setAttribute('aria-disabled', String(disabled));
      handle.hidden = side === 'left' ? prefs.leftCollapsed : detail.hidden;
      const toggle = toolbar.querySelector(`[data-toggle-${side}]`);
      const expanded = side === 'left' ? !prefs.leftCollapsed : !detail.hidden;
      toggle.setAttribute('aria-expanded', String(expanded));
      toggle.textContent = `${side === 'left' ? '탐색' : '상세'} ${expanded ? '접기' : '열기'}`;
    }
  }
  function commit() {
    const { leftWidth, rightWidth, leftCollapsed, rightCollapsed } = prefs;
    saveDisplayPreferences({ leftWidth, rightWidth, leftCollapsed, rightCollapsed }); refresh();
  }
  function finish(cancel) {
    if (!drag) return;
    const active = drag; drag = undefined;
    if (cancel) prefs[`${active.side}Width`] = active.original;
    app.classList.remove('resizing-panels');
    if (active.handle.hasPointerCapture(active.id)) active.handle.releasePointerCapture(active.id);
    if (cancel) refresh(); else commit();
  }
  function begin(event, side) {
    if (drag || event.button !== 0 || !event.isPrimary || handles[side].getAttribute('aria-disabled') === 'true') return;
    event.preventDefault();
    const handle = handles[side];
    handle.focus({ preventScroll: true });
    drag = { side, handle, id: event.pointerId, x: event.clientX,
      original: prefs[`${side}Width`], width: Number(handle.getAttribute('aria-valuenow')) };
    handle.setPointerCapture(event.pointerId);
    app.classList.add('resizing-panels');
  }
  function move(event) {
    if (event.pointerId !== drag?.id) return;
    const delta = (event.clientX - drag.x) * (drag.side === 'left' ? 1 : -1);
    prefs[`${drag.side}Width`] = clamp(drag.width + delta, ...limits(drag.side));
    refresh();
  }
  function toggle(side) {
    finish(true);
    if (side === 'left') prefs.leftCollapsed = !prefs.leftCollapsed;
    else { prefs.rightCollapsed = !detail.hidden; detail.hidden = prefs.rightCollapsed; }
    commit();
    toolbar.querySelector(`[data-toggle-${side}]`).focus({ preventScroll: true });
  }
  function key(event, side) {
    if (event.key === 'Escape' && drag) { event.preventDefault(); finish(true); return; }
    if (event.key === 'Enter') { event.preventDefault(); toggle(side); return; }
    if (handles[side].getAttribute('aria-disabled') === 'true') return;
    const [min, max] = limits(side);
    const current = Number(handles[side].getAttribute('aria-valuenow'));
    const step = (event.shiftKey ? 40 : 10) * (side === 'left' ? 1 : -1);
    const values = { Home: min, End: max, ArrowLeft: current - step, ArrowRight: current + step };
    if (!(event.key in values)) return;
    event.preventDefault();
    prefs[`${side}Width`] = clamp(values[event.key], min, max); commit();
  }
  for (const side of ['left', 'right']) on(toolbar.querySelector(`[data-toggle-${side}]`), 'click', () => toggle(side));
  on(toolbar.querySelector('[data-reset-panels]'), 'click', () => {
    finish(true); prefs.leftWidth = displayDefaults.leftWidth; prefs.rightWidth = displayDefaults.rightWidth; commit();
  });
  on(root, 'keydown', event => {
    if (event.key === 'Escape' && drag) { event.preventDefault(); event.stopPropagation(); finish(true); }
  });
  on(window, 'blur', () => finish(true));
  const observer = new ResizeObserver(refresh);
  observer.observe(app); observer.observe(layout);
  refresh();
  mounts.set(root, () => { finish(true); controller.abort(); observer.disconnect(); });
  return {
    detailChanged(open) {
      hasDetail ||= open;
      toolbar.querySelector('[data-toggle-right]').disabled = !hasDetail;
      prefs.rightCollapsed = !open;
      commit();
    },
  };
}
