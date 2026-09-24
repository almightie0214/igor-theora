// App-internal Graph expansion keeps the live viewport DOM and its state.
// It never requests browser fullscreen or clones execution/selection owners.
export function mountGraphFullscreen(root) {
  const app = root.querySelector('.app-shell');
  const overlay = document.createElement('section');
  overlay.className = 'graph-overlay';
  overlay.hidden = true;
  overlay.setAttribute('role', 'dialog');
  overlay.setAttribute('aria-modal', 'true');
  overlay.setAttribute('aria-label', '확대된 Task Graph');
  overlay.innerHTML = '<header><strong>Task Graph</strong><button type="button" data-graph-close>닫기</button></header><div data-graph-overlay-content></div>';
  root.append(overlay);
  const content = overlay.querySelector('[data-graph-overlay-content]');
  const closeButton = overlay.querySelector('[data-graph-close]');
  let viewport, parent, next, opener;

  function adopt(nextViewport, button) {
    viewport = nextViewport;
    parent = viewport.parentNode;
    next = viewport.nextSibling;
    opener = button;
    content.append(viewport);
  }

  function close(restoreFocus = true) {
    if (!viewport) return;
    if (next?.isConnected && next.parentNode === parent) parent.insertBefore(viewport, next);
    else parent?.append(viewport);
    viewport = parent = next = undefined;
    overlay.hidden = true;
    app.inert = false;
    if (restoreFocus && opener?.isConnected) opener.focus({ preventScroll: true });
    opener = undefined;
  }

  function open(nextViewport, button) {
    if (!nextViewport || viewport === nextViewport) { close(); return; }
    close(false);
    adopt(nextViewport, button);
    overlay.hidden = false;
    app.inert = true;
    closeButton.focus({ preventScroll: true });
    requestAnimationFrame(() => viewport?.querySelector('[data-zoom-fit]')?.click());
  }

  function replace(nextViewport, button) {
    if (!viewport) { open(nextViewport, button); return; }
    content.replaceChildren();
    adopt(nextViewport, button);
  }

  closeButton.addEventListener('click', () => close());
  overlay.addEventListener('keydown', event => {
    if (event.key !== 'Escape' || event.defaultPrevented) return;
    if ([...overlay.querySelectorAll('dialog[open], [popover]:popover-open')].some(node => node.getClientRects().length)) return;
    event.preventDefault();
    close();
  });
  return { open, close, replace, goal: () => viewport?.dataset.goal, active: () => !overlay.hidden };
}
