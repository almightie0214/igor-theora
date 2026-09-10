// Fullscreen only changes shell presentation. Keep scope, Graph and detail DOM
// mounted, including on native rejection and browser-initiated exit.
export function mountGraphFullscreen(root) {
  const app = root.querySelector('.app-shell');
  const button = root.querySelector('[data-fullscreen]');
  const status = root.querySelector('[data-fullscreen-status]');
  let expanded = false, native = false, pending = false;
  let pagePosition;
  function display(value) {
    expanded = value;
    app.classList.toggle('graph-fullscreen', value);
    button.setAttribute('aria-label', value ? '전체화면 복귀' : 'Graph 전체화면');
    button.title = button.getAttribute('aria-label');
    button.setAttribute('aria-pressed', String(value));
    if (!value) {
      status.textContent = '';
      button.focus({ preventScroll: true });
      if (pagePosition) window.scrollTo(...pagePosition);
    }
  }
  async function leave() {
    if (document.fullscreenElement === app) {
      try { await document.exitFullscreen(); }
      catch { status.textContent = '전체화면 복귀 실패 · Esc 또는 복귀 버튼으로 다시 시도하세요.'; return; }
    }
    native = false;
    display(false);
  }
  button.addEventListener('click', async () => {
    if (pending) return;
    if (expanded) { await leave(); return; }
    pagePosition = [window.scrollX, window.scrollY];
    display(true);
    pending = true;
    try {
      if (!app.requestFullscreen) throw new Error('unsupported');
      await app.requestFullscreen();
      native = document.fullscreenElement === app;
      // Escape may have restored the shell while the browser request was pending.
      if (!expanded && native) await leave();
    } catch {
      if (expanded) status.textContent = 'Browser 전체화면을 사용할 수 없어 넓은 앱 보기로 표시합니다. Esc 또는 복귀로 돌아갑니다.';
    } finally { pending = false; }
  });
  app.addEventListener('fullscreenchange', () => {
    if (document.fullscreenElement === app) native = true;
    else if (native) { native = false; display(false); }
  });
  root.addEventListener('keydown', event => {
    if (event.key !== 'Escape' || event.defaultPrevented || !expanded) return;
    // Native dialog cancel and owner modal handlers get the first Escape. Do
    // not close their DOM ourselves or interpret modal dismissal as shell exit.
    if ([...root.querySelectorAll('dialog[open], [aria-modal="true"], [popover]:popover-open')].some(node => node.getClientRects().length)) return;
    event.preventDefault();
    void leave();
  });
  return { active: () => expanded };
}
