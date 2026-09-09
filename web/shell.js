import { mountGraphFullscreen } from './graph-fullscreen.js';

export const themes = ['Paper', 'Slate', 'Midnight', 'Graphite', 'Forest', 'Sand', 'Rose', 'Lavender', 'Ocean', 'Contrast'];

const pages = {
  work: ['작업 공간', 'Goal별 Task와 실행 범위를 확인합니다.'],
  history: ['Agent / 실행 이력', '현재 실행과 과거 NodeRun의 evidence를 확인하는 영역입니다.'],
  settings: ['설정', 'Project 설정과 전역 Provider 설정은 별도 권한으로 적용됩니다.'],
};

// Presentation only: owners mount their views in the stable slots. Navigation,
// theme and detail visibility never submit commands or replace owner state.
export function mountShell(root) {
  root.innerHTML = `
    <a class="skip-link" href="#workspace">본문으로 건너뛰기</a>
    <div class="app-shell">
      <aside class="sidebar" aria-label="Project 및 업무 탐색">
        <header class="brand">Theora <span>운영 공간</span></header>
        <div class="project-context"><span class="eyebrow">현재 Project</span><strong data-project>미지정</strong></div>
        <nav aria-label="주요 화면">
          <button type="button" data-page="work" aria-current="page"><span aria-hidden="true">▣</span> 작업 공간 <span class="selected-mark" aria-hidden="true">선택됨</span></button>
          <button type="button" data-page="history"><span aria-hidden="true">≡</span> Agent / 실행 이력 <span class="selected-mark" aria-hidden="true">선택됨</span></button>
          <button type="button" data-page="settings"><span aria-hidden="true">⚙</span> 설정 <span class="selected-mark" aria-hidden="true">선택됨</span></button>
        </nav>
        <p class="sidebar-note">선택과 화면 이동은 실행 승인이 아닙니다.</p>
      </aside>
      <main id="workspace" tabindex="-1">
        <header class="page-header"><div><p class="eyebrow">Project 운영</p><h1 tabindex="-1">작업 공간</h1><p data-description>${pages.work[1]}</p></div></header>
        <div class="freshness" role="status" aria-live="polite"><strong data-freshness>— 데이터 미연결</strong><span data-freshness-reason>Owner API를 연결하기 전에는 실행 상태를 표시하지 않습니다.</span></div>
        <section data-view="work" aria-label="작업 공간">
          <div class="fullscreen-toolbar"><button type="button" data-fullscreen aria-pressed="false">Graph 전체화면</button><p data-fullscreen-status role="status"></p></div>
          <section class="scope-bar" aria-labelledby="scope-heading">
            <div><h2 id="scope-heading">실행 범위</h2><p>초안 선택과 승인된 범위는 별도로 표시됩니다.</p></div>
            <div data-slot="scope"><p>승인된 범위: 조회 전</p><button type="button" disabled aria-describedby="scope-disabled">범위 미리보기</button><p id="scope-disabled" class="muted">Flow preview 연결 후 사용할 수 있습니다.</p></div>
          </section>
          <div class="work-layout">
            <section class="panel task-area" aria-labelledby="tasks-heading"><header class="panel-header"><h2 id="tasks-heading">Goal / Task</h2></header><div data-slot="tasks" class="empty-state"><h3>작업 데이터를 기다립니다</h3><p>아직 목록을 조회하지 않았습니다. 등록된 Task가 없다는 의미는 아닙니다.</p><p class="muted">목록과 Task Graph는 동일한 owner projection을 사용합니다.</p></div></section>
            <section class="panel detail-area" aria-labelledby="detail-heading" hidden><header class="panel-header"><h2 id="detail-heading" tabindex="-1">Task 상세</h2><button type="button" data-close-detail>상세 닫기</button></header><div data-slot="detail"></div></section>
          </div>
        </section>
        <section data-view="history" class="panel" aria-label="Agent 및 실행 이력" hidden><div data-slot="history" class="empty-state"><h2>실행 이력 조회 전</h2><p>현재·과거 NodeRun, 로그와 검토 receipt가 이 영역에 연결됩니다.</p><p>표시할 owner evidence를 아직 받지 않았습니다.</p></div></section>
        <section data-view="settings" aria-label="설정" hidden>
          <div class="settings-grid">
            <section class="panel" aria-labelledby="project-settings"><header class="panel-header"><div><p class="eyebrow">Project</p><h2 id="project-settings">실행과 역할</h2></div></header><div data-slot="project-settings" class="settings-body"><h3>동시성 · 예산 · 실행 프로필</h3><p>Flow 실행 정책과 Studio의 명시 승인을 연결할 영역입니다.</p><h3>역할별 모델</h3><p>Implementer / Reviewer / Fixer / Conductor</p><p class="muted">설정 조회·저장 연결 전입니다. 기존 Run의 설정을 변경하지 않습니다.</p></div></section>
            <section class="panel" aria-labelledby="global-settings"><header class="panel-header"><div><p class="eyebrow">전역</p><h2 id="global-settings">Provider 계정과 rotation</h2></div></header><div data-slot="global-settings" class="settings-body"><h3>계정 · quota group · rotation</h3><p>Studio 설정과 Flow의 실제 resource 상태를 연결할 영역입니다.</p><p class="muted">관리자 권한이 필요한 설정입니다. 계정 사용 중지와 실행 취소는 별개입니다.</p></div></section>
            <section class="panel theme-panel" aria-labelledby="theme-heading"><header class="panel-header"><div><p class="eyebrow">표시</p><h2 id="theme-heading">테마</h2></div></header><div class="settings-body"><label for="theme-choice">화면 테마</label><select id="theme-choice">${themes.map(name => `<option value="${name.toLowerCase()}">${name}</option>`).join('')}</select><p class="muted">현재 화면에만 적용됩니다. 업무와 실행 설정은 바뀌지 않습니다.</p></div></section>
          </div>
        </section>
      </main>
    </div>`;

  const fullscreen = mountGraphFullscreen(root);
  const slot = name => root.querySelector(`[data-slot="${name}"]`);
  let page = 'work';
  let detailTrigger;
  function navigate(next) {
    if (!pages[next]) throw new Error('Unknown shell page');
    page = next;
    for (const view of root.querySelectorAll('[data-view]')) view.hidden = view.dataset.view !== page;
    for (const button of root.querySelectorAll('[data-page]')) {
      if (button.dataset.page === page) button.setAttribute('aria-current', 'page');
      else button.removeAttribute('aria-current');
    }
    root.querySelector('h1').textContent = pages[page][0];
    root.querySelector('[data-description]').textContent = pages[page][1];
    document.title = `Theora · ${pages[page][0]}`;
    root.querySelector('h1').focus();
  }
  for (const button of root.querySelectorAll('[data-page]')) button.addEventListener('click', () => navigate(button.dataset.page));
  root.querySelector('#theme-choice').addEventListener('change', event => {
    document.documentElement.dataset.theme = event.target.value;
  });
  const detail = root.querySelector('.detail-area');
  function closeDetail() {
    detail.hidden = true;
    // Only presentation is closed; the owner view retains its selection/data.
    if (detailTrigger?.isConnected && detailTrigger.getClientRects().length) detailTrigger.focus({ preventScroll: true });
    else root.querySelector(fullscreen.active() ? '[data-fullscreen]' : 'h1').focus({ preventScroll: true });
  }
  root.querySelector('[data-close-detail]').addEventListener('click', closeDetail);
  detail.addEventListener('keydown', event => {
    // Do not steal Escape from an owner dialog/popover or a handled event.
    if (event.key === 'Escape' && !fullscreen.active() && !event.defaultPrevented && !event.target.closest('dialog, [role="dialog"], [popover]')) {
      event.preventDefault();
      closeDetail();
    }
  });
  return {
    slot,
    navigate,
    openDetail(trigger) {
      detailTrigger = trigger;
      if (page !== 'work') navigate('work');
      detail.hidden = false;
      const heading = root.querySelector('#detail-heading');
      heading.focus({ preventScroll: true });
      // Detail is a sibling of the Graph: reveal its focus in the outer page
      // or fullscreen scroller without moving the Graph's own scroll viewport.
      heading.scrollIntoView({ block: 'nearest', inline: 'nearest', behavior: 'instant' });
    },
    closeDetail,
    setProject(project) {
      root.querySelector('[data-project]').textContent = project || '미지정';
    },
    // State/reason must come from the consuming API view, not a timer that
    // fabricates freshness. Healthy connections need no decorative badge.
    setFreshness(state, reason = '') {
      const labels = { disconnected: '— 데이터 미연결', loading: '… 데이터 조회 중', stale: '△ 이전 데이터 · 갱신 필요', error: '! 조회 실패' };
      if (state !== 'current' && !labels[state]) throw new Error('Unknown freshness state');
      root.querySelector('.freshness').hidden = state === 'current';
      root.querySelector('[data-freshness]').textContent = labels[state] || '';
      root.querySelector('[data-freshness-reason]').textContent = reason;
    },
  };
}
