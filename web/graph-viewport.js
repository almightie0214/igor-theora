// Viewport state is presentation-only and lives in the owning Task view, not
// browser storage. SVG dimensions/viewBox keep the strict style CSP unchanged.
export function graphViewport(svg, state, selectedTask) {
  const root = document.createElement('div');
  const toolbar = document.createElement('div');
  toolbar.className = 'graph-toolbar';
  toolbar.setAttribute('role', 'group');
  toolbar.setAttribute('aria-label', 'Graph 확대와 이동');
  const scroll = document.createElement('div');
  scroll.className = 'task-graph-scroll';
  scroll.tabIndex = 0;
  scroll.setAttribute('role', 'region');
  scroll.setAttribute('aria-label', 'Task Graph · 두 축 스크롤');
  scroll.append(svg);
  root.append(toolbar, scroll);
  const level = document.createElement('output');
  level.dataset.zoomLevel = '';
  level.setAttribute('aria-label', 'Graph 확대 비율');
  let bounds, restoredPosition;
  function visible() { return scroll.isConnected && scroll.clientWidth > 0 && scroll.clientHeight > 0; }
  function save() {
    if (!visible()) return;
    // Browser clamping during a temporary smaller projection is not user input.
    // Keep the requested position so a later owner status can restore it.
    if (restoredPosition?.left === scroll.scrollLeft && restoredPosition?.top === scroll.scrollTop) return;
    rememberPosition();
  }
  function rememberPosition() {
    state.left = scroll.scrollLeft;
    state.top = scroll.scrollTop;
    restoredPosition = undefined;
  }
  function restore() {
    if (!visible()) return;
    if (!bounds) {
      // Measure rendered nodes AND routed edges; layout estimates are not the
      // canvas authority. Include focus outlines and edge strokes in the margin.
      const box = svg.getBBox();
      const complete = svg.dataset.layoutWidth !== undefined;
      const x = complete ? Math.min(0, box.x - 12) : box.x - 12;
      const y = complete ? Math.min(0, box.y - 12) : box.y - 12;
      bounds = { x, y, width: Math.max(Number(svg.dataset.layoutWidth) || 0, box.x + box.width + 12) - x,
        height: Math.max(Number(svg.dataset.layoutHeight) || 0, box.y + box.height + 12) - y };
      svg.setAttribute('viewBox', `${bounds.x} ${bounds.y} ${bounds.width} ${bounds.height}`);
    }
    svg.setAttribute('width', bounds.width * state.zoom);
    svg.setAttribute('height', bounds.height * state.zoom);
    level.textContent = `${Math.round(state.zoom * 100)}%`;
    scroll.scrollTo(state.left, state.top);
    restoredPosition = { left: scroll.scrollLeft, top: scroll.scrollTop };
  }
  function zoom(next, fit = false) {
    if (!visible()) return;
    restore();
    const ratio = next / state.zoom;
    state.left = fit ? 0 : (scroll.scrollLeft + scroll.clientWidth / 2) * ratio - scroll.clientWidth / 2;
    state.top = fit ? 0 : (scroll.scrollTop + scroll.clientHeight / 2) * ratio - scroll.clientHeight / 2;
    state.zoom = next;
    restore();
    rememberPosition();
  }
  function control(name, label, action) {
    const button = document.createElement('button');
    button.type = 'button';
    button.dataset[name] = '';
    button.textContent = label;
    button.addEventListener('click', action);
    toolbar.append(button);
    return button;
  }
  control('zoomOut', '축소 −', () => zoom(Math.min(state.zoom, Math.max(0.1, state.zoom - 0.25))));
  toolbar.append(level);
  control('zoomIn', '확대 +', () => zoom(Math.max(state.zoom, Math.min(3, state.zoom + 0.25))));
  control('zoomReset', '100%', () => zoom(1));
  control('zoomFit', '전체 맞춤', () => {
    restore();
    if (bounds) zoom(Math.min(scroll.clientWidth / bounds.width, scroll.clientHeight / bounds.height), true);
  });
  const move = control('zoomSelection', '선택 Task로 이동', () => {
    const task = selectedTask(svg);
    if (!task || !visible()) return;
    const card = task.getBoundingClientRect(), viewport = scroll.getBoundingClientRect();
    scroll.scrollBy(card.left + card.width / 2 - viewport.left - scroll.clientWidth / 2,
      card.top + card.height / 2 - viewport.top - scroll.clientHeight / 2);
    rememberPosition();
    task.querySelector('[data-endpoint-check]').focus({ preventScroll: true });
  });
  scroll.addEventListener('scroll', save);
  const observer = new ResizeObserver(restore);
  observer.observe(scroll);
  return {
    root, restore,
    capturePosition() { if (visible()) rememberPosition(); },
    remeasure() { bounds = undefined; restore(); },
    updateSelection() { move.disabled = !selectedTask(svg); },
    dispose() { save(); observer.disconnect(); },
  };
}
