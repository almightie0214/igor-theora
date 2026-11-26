type Contact = Pick<Touch, 'identifier' | 'clientX' | 'clientY'>;
type Gesture = { path: HTMLElement[]; id: number; x: number; y: number; distance: number; owned: boolean; address: string };
const editable = 'input,textarea,select,[contenteditable]';
const native = editable + ',button,a[href],label,summary,iframe,img,image,[role="img"],[role="slider"],[role="button"],[role="separator"],[draggable="true"],[data-pull-ignore],.table-resize-boundary,.table-resizer,.surface-markdown-resizer,.chat-file';
function pathTo(target: HTMLElement, root: HTMLElement) {
  const path: HTMLElement[] = [];
  for (let node: HTMLElement | null = target; node; node = node.parentElement) { path.push(node); if (node === root) return path; }
  return [];
}
function validPath(path: HTMLElement[]) {
  return path.length > 0 && path[0].checkVisibility() && path.every((node, i) => node.isConnected && !node.inert && !node.hidden
    && getComputedStyle(node).display !== 'none' && node.scrollTop <= 0 && (i === path.length - 1 || node.parentElement === path[i + 1]));
}
function sample(gesture: Gesture, contact: Contact) {
  const dx = contact.clientX - gesture.x, dy = contact.clientY - gesture.y;
  if (!gesture.owned) {
    if (Math.hypot(dx, dy) < 6 || Math.abs(dx) === Math.abs(dy)) return true;
    if (dy <= 0 || dy <= Math.abs(dx)) return false;
    gesture.owned = true;
  }
  gesture.distance = dy; return true;
}
/** Capture observes the full lifetime even when descendants stop bubbling. */
export function installPull(root: HTMLElement, paint: (phase: 'pull' | 'ready' | 'busy' | null) => void,
  leave: (signal: AbortSignal) => Promise<void>, busy: () => boolean) {
  const coarse = window.matchMedia('(hover: none), (pointer: coarse)');
  let gesture: Gesture | null = null, request: AbortController | null = null;
  const environment = () => window.innerWidth < 760 && coarse.matches && !document.hidden && !document.body.inert && (window.visualViewport?.scale ?? 1) === 1;
  const surface = () => !!document.querySelector('[role="dialog"],[role="menu"],[role="listbox"],dialog[open],[popover]:popover-open');
  const valid = (g: Gesture) => environment() && g.address === location.href && !surface() && !document.activeElement?.closest(editable) && validPath(g.path);
  const clear = () => { gesture = null; watch.disconnect(); if (!request) paint(null); };
  const cancel = () => { clear(); request?.abort(); paint(null); };
  const watch = new MutationObserver(records => {
    if (!gesture) return;
    const path = gesture.path;
    if (records.some(record => [...record.removedNodes].some(node => path.some(part => node.contains(part)))) || !valid(gesture)) cancel();
  });
  const start = (event: TouchEvent) => {
    if (gesture) { cancel(); return; }
    if (request || busy() || !environment() || event.touches.length !== 1 || !event.cancelable || surface()) return;
    const target = event.target;
    if (!(target instanceof HTMLElement) || target.closest(native) || String(window.getSelection() ?? '')) return;
    const contact = event.touches[0];
    const g: Gesture = { path: pathTo(target, root), id: contact.identifier, x: contact.clientX, y: contact.clientY, distance: 0, owned: false, address: location.href };
    if (!valid(g)) return;
    gesture = g;
    watch.observe(document.body, { childList: true, subtree: true, attributes: true });
  };
  const move = (event: TouchEvent) => {
    const g = gesture; if (!g) return;
    const contact = [...event.touches].find(touch => touch.identifier === g.id);
    if (event.touches.length !== 1 || !contact || !event.cancelable || !valid(g) || !sample(g, contact)) { cancel(); return; }
    if (g.owned) { event.preventDefault(); paint(g.distance >= 88 ? 'ready' : 'pull'); }
  };
  const end = (event: TouchEvent) => {
    const g = gesture; if (!g) return;
    const contact = [...event.changedTouches].find(touch => touch.identifier === g.id);
    const ready = event.touches.length === 0 && contact && valid(g) && sample(g, contact) && g.owned && g.distance >= 88;
    clear(); if (!ready) return;
    const controller = new AbortController(); request = controller; paint('busy');
    void leave(controller.signal).finally(() => { if (request === controller) { request = null; paint(null); } });
  };
  const recheck = () => { if (gesture && !valid(gesture)) cancel(); };
  document.addEventListener('touchstart', start, { capture: true, passive: true });
  document.addEventListener('touchmove', move, { capture: true, passive: false });
  document.addEventListener('touchend', end, true); document.addEventListener('touchcancel', cancel, true);
  const documents = ['scroll', 'toggle', 'focusin'], windows = ['blur', 'popstate', 'hashchange', 'resize', 'theora:navigate'];
  documents.forEach(name => document.addEventListener(name, recheck, true));
  windows.forEach(name => window.addEventListener(name, cancel));
  const hidden = () => { if (document.hidden) cancel(); };
  document.addEventListener('visibilitychange', hidden);
  window.visualViewport?.addEventListener('resize', cancel); window.visualViewport?.addEventListener('scroll', cancel);
  coarse.addEventListener('change', cancel);
  return () => {
    cancel(); document.removeEventListener('touchstart', start, true); document.removeEventListener('touchmove', move, true);
    document.removeEventListener('touchend', end, true); document.removeEventListener('touchcancel', cancel, true);
    documents.forEach(name => document.removeEventListener(name, recheck, true)); windows.forEach(name => window.removeEventListener(name, cancel));
    document.removeEventListener('visibilitychange', hidden);
    window.visualViewport?.removeEventListener('resize', cancel); window.visualViewport?.removeEventListener('scroll', cancel); coarse.removeEventListener('change', cancel);
  };
}
