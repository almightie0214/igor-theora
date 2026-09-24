// Viewport state is presentation-only and lives in the owning Task view, not
// browser storage. SVG dimensions/viewBox keep the strict style CSP unchanged.
export function graphViewport(svg, state, expand) {
  const root = document.createElement('div');
  root.className = 'graph-viewport';
  const toolbar = document.createElement('div');
  toolbar.className = 'graph-toolbar';
  toolbar.setAttribute('role', 'group');
  toolbar.setAttribute('aria-label', 'Graph 확대와 이동');
  const scroll = document.createElement('div');
  scroll.className = 'task-graph-scroll';
  scroll.tabIndex = 0;
  scroll.setAttribute('role', 'region');
  scroll.setAttribute('aria-label', 'Task Graph · 배경을 드래그해 이동하고 휠로 확대·축소');
  scroll.append(svg);
  root.append(toolbar, scroll);
  const level = document.createElement('output');
  level.dataset.zoomLevel = '';
  level.setAttribute('aria-label', 'Graph 확대 비율');
  let bounds, drag;
  function visible() { return scroll.isConnected && scroll.clientWidth > 0 && scroll.clientHeight > 0; }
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
    svg.style.transform = `translate(${state.left}px, ${state.top}px)`;
    level.textContent = `${Math.round(state.zoom * 100)}%`;
  }
  function zoom(next, x = scroll.clientWidth / 2, y = scroll.clientHeight / 2) {
    if (!visible()) return;
    restore();
    const ratio = next / state.zoom;
    state.left = x - (x - state.left) * ratio;
    state.top = y - (y - state.top) * ratio;
    state.zoom = next;
    restore();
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
    if (!bounds) return;
    state.zoom = Math.min(scroll.clientWidth / bounds.width, scroll.clientHeight / bounds.height);
    state.left = (scroll.clientWidth - bounds.width * state.zoom) / 2;
    state.top = (scroll.clientHeight - bounds.height * state.zoom) / 2;
    restore();
  });
  const expanded = control('graphExpand', '전체 화면', () => expand(root, expanded));
  scroll.addEventListener('wheel', event => {
    if (!event.deltaY) return;
    event.preventDefault();
    const rect = scroll.getBoundingClientRect();
    zoom(Math.max(0.1, Math.min(3, state.zoom * (event.deltaY < 0 ? 1.1 : 0.9))), event.clientX - rect.left, event.clientY - rect.top);
  }, { passive: false });
  scroll.addEventListener('pointerdown', event => {
    if (drag || event.button !== 0 || event.target.closest('foreignObject, button')) return;
    drag = { pointerId: event.pointerId, x: event.clientX, y: event.clientY, left: state.left, top: state.top };
    scroll.setPointerCapture(event.pointerId);
    scroll.dataset.dragging = 'true';
  });
  scroll.addEventListener('pointermove', event => {
    if (!drag || event.pointerId !== drag.pointerId || !scroll.hasPointerCapture(event.pointerId)) return;
    state.left = drag.left + event.clientX - drag.x;
    state.top = drag.top + event.clientY - drag.y;
    restore();
  });
  const endDrag = event => {
    if (!drag || event.pointerId !== drag.pointerId) return;
    if (scroll.hasPointerCapture(event.pointerId)) scroll.releasePointerCapture(event.pointerId);
    drag = undefined;
    delete scroll.dataset.dragging;
  };
  scroll.addEventListener('pointerup', endDrag);
  scroll.addEventListener('pointercancel', endDrag);
  const observer = new ResizeObserver(restore);
  observer.observe(scroll);
  return {
    root, restore,
    remeasure() { bounds = undefined; restore(); },
    dispose() { observer.disconnect(); },
  };
}
