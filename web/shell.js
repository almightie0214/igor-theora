import { recoveryStore } from './recovery-store.js';
import { mountGraphFullscreen } from "./graph-fullscreen.js";
import { mountPanelResize } from "./panel-resize.js";
import { icon } from "./lucide.js";
import {
  settingsMarkup,
  mountSettingsNavigation,
  themes,
} from "./settings-view.js";
export { themes };

const pages = {
  work: ["작업", ""],
  history: ["실행 기록", "작업과 에이전트의 실행 기록을 확인합니다."],
  settings: ["설정", "AI 계정, 역할별 모델과 표시 설정을 관리합니다."],
};
const navigation = [
  ["work", "layout-grid", "작업"],
  ["history", "activity", "실행 기록"],
  ["settings", "settings-2", "설정"],
];

// Fresh presentation tree. Domain state and exact commands belong to the views
// mounted into stable slots; navigation never remounts them.
export function mountShell(root) {
  root.innerHTML = `<a class="skip-link" href="#workspace">본문으로 건너뛰기</a>
    <div class="app-shell" data-page-current="work">
      <aside class="sidebar" aria-label="프로젝트 및 업무 탐색">
        <header class="brand"><span class="brandmark">${icon("circle-minus")}</span><span>theora</span><button type="button" class="iconbutton" data-open-theme popovertarget="theme-popover" aria-label="테마 선택" title="테마 선택">${icon("sun")}</button></header>
        <div id="theme-popover" class="theme-popover" popover aria-label="테마 선택"><h2>테마</h2><div class="theme-quick-grid">${themes.map(name => `<button type="button" data-theme-choice="${name.toLowerCase()}" aria-pressed="false"><span class="theme-swatch" data-theme="${name.toLowerCase()}"></span>${name}</button>`).join("")}</div></div>
        <div class="projectbox"><span class="projectglyph">i</span><div><strong data-project>미지정</strong><small>워크스페이스</small></div>${icon("lock-keyhole")}</div>
        <button type="button" class="connection-button workspace-connect" data-open-connect>${icon("folder")}<span data-connection-label>프로젝트 열기</span></button><div data-slot="project-connections"></div>
        <p class="navsection">WORKSPACE</p>
        <nav class="primarynav" aria-label="주요 화면">${navigation.map(([id, glyph, title]) => `<button type="button" data-page="${id}" ${id === "work" ? 'aria-current="page"' : ""}>${icon(glyph)}<span>${title}</span><small data-nav-count="${id}"></small></button>`).join("")}</nav>
        <div class="sidebar-footer"><div class="project-progress"><p class="navsection">작업 진행</p><p data-progress-label>작업 조회 전</p><progress data-progress max="1" value="0" aria-label="완료 작업 비율"></progress></div>
          <section data-slot="account-summary" class="account-summary" aria-label="AI 계정 현황"></section>
        </div>
      </aside>
      <main id="workspace" tabindex="-1">
        <header class="topbar"><div class="breadcrumb">${icon("folder")}<span data-project-crumb>프로젝트 연결</span>${icon("chevron-right")}<strong data-page-crumb>작업</strong></div><div class="topbar-actions"><div data-slot="scope-project"></div></div></header>
        <header class="page-header"><div><h1 tabindex="-1">작업</h1><p data-description>${pages.work[1]}</p></div><div class="head-metrics" aria-label="프로젝트 작업 요약"><div><strong data-goal-count>—</strong><small>현재 프로젝트 목표</small></div><div><strong data-task-count>—</strong><small>전체 Task</small></div><div><strong data-running-count>—</strong><small>실행 중 Task</small></div><div><strong data-completed-count>—</strong><small>완료 Task</small></div></div></header>
        <div class="freshness" role="status" aria-live="polite"><strong data-freshness>데이터 미연결</strong><span data-freshness-reason>프로젝트 연결 후 작업을 조회할 수 있습니다.</span></div>
        <section data-view="work" class="work-page" aria-label="작업">
          <div data-slot="execution-actions" hidden></div>
          <div class="work-layout"><section class="task-area" aria-label="목표와 작업"><div data-slot="tasks"></div></section><section class="detail-area" aria-labelledby="detail-heading" hidden><header class="inspector-heading"><span class="eyebrow">TASK INSPECTOR</span><button class="iconbutton" data-close-detail type="button" aria-label="상세 닫기">${icon("x")}</button><h2 id="detail-heading" class="sr-only" tabindex="-1">작업 상세</h2></header><div data-slot="detail"></div></section></div>
        </section>
        <section data-view="history" class="pagecontent" aria-label="Agent 및 실행 이력" hidden><div data-slot="history" class="empty-state"><h2>실행 이력 조회 전</h2><p>프로젝트 연결 후 현재·과거 실행을 조회할 수 있습니다.</p></div></section>
        <section data-view="settings" class="pagecontent" aria-label="설정" hidden>${settingsMarkup()}</section>
      </main>
    </div>`;
  const app = root.querySelector(".app-shell");
  root
    .querySelector(".topbar-actions")
    .prepend(root.querySelector(".freshness"));
  const slot = (name) => root.querySelector(`[data-slot="${name}"]`);
  const settings = mountSettingsNavigation(root);
  const fullscreen = mountGraphFullscreen(root);
  const panels = mountPanelResize(root);
  const locationStore = recoveryStore('navigation', 'tab');
  let page = "work", detailTrigger;
  let viewChanged = () => {}, detailChanged = () => {};
  let localConnection = false, detailOpen = false;
  let openProject;
  const saveNavigation = () => { try { locationStore.write({ page, section:settings.current(), detailOpen }); } catch {} };
  settings.onSelect(section => { saveNavigation(); viewChanged('settings', section); });
  function navigate(next) {
    if (!pages[next]) throw new Error("Unknown shell page");
    page = next;
    saveNavigation();
    app.dataset.pageCurrent = page;
    for (const view of root.querySelectorAll("[data-view]"))
      view.hidden = view.dataset.view !== page;
    for (const button of root.querySelectorAll("[data-page]")) {
      if (button.dataset.page === page)
        button.setAttribute("aria-current", "page");
      else button.removeAttribute("aria-current");
    }
    root.querySelector("h1").textContent = pages[page][0];
    root.querySelector("[data-page-crumb]").textContent = pages[page][0];
    root.querySelector("[data-description]").textContent = pages[page][1];
    document.title = `Theora · ${pages[page][0]}`;
    root.querySelector("h1").focus({ preventScroll: true });
    viewChanged(page, settings.current());
    detailChanged(detailOpen && page === "work");
  }
  for (const button of root.querySelectorAll("[data-page]"))
    button.addEventListener("click", () => navigate(button.dataset.page));
  function openForm(selector) {
    if (selector === '.connection-panel' && openProject) { openProject(); return; }
    if (localConnection && selector === '.connection-panel') {
      navigate('settings'); settings.select('general'); return;
    }
    navigate("work");
    const panel = root.querySelector(selector);
    if (!panel) return;
    for (const other of root.querySelectorAll('.connection-panel, .task-intake')) {
      if (other !== panel) other.open = false;
    }
    panel.open = true;
    panel.querySelector("input, textarea")?.focus();
  }
  root.querySelector('[data-open-connect]').addEventListener('click', () => openForm('.connection-panel'));
  const themePopover = root.querySelector('#theme-popover');
  themePopover.addEventListener('toggle', event => {
    if (event.newState === 'open') themePopover.querySelector('[aria-pressed="true"]')?.focus();
  });
  themePopover.addEventListener('click', event => {
    if (!event.target.closest('[data-theme-choice]')) return;
    themePopover.hidePopover(); root.querySelector('[data-open-theme]').focus();
  });
  const detail = root.querySelector(".detail-area");
  function closeDetail(restoreFocus = true) {
    detail.hidden = true; detailOpen = false; saveNavigation();
    detailChanged(false);
    panels.detailChanged(false);
    if (!restoreFocus) return;
    if (detailTrigger?.isConnected && detailTrigger.getClientRects().length)
      detailTrigger.focus({ preventScroll: true });
    else
      root
        .querySelector(fullscreen.active() ? "[data-graph-expand]" : "h1")
        .focus({ preventScroll: true });
  }
  root
    .querySelector("[data-close-detail]")
    .addEventListener("click", closeDetail);
  detail.addEventListener("keydown", (event) => {
    if (
      event.key === "Escape" &&
      !fullscreen.active() &&
      !event.defaultPrevented &&
      !event.target.closest('dialog, [role="dialog"], [popover]')
    ) {
      event.preventDefault();
      closeDetail();
    }
  });
  try { const saved = locationStore.read(); if (saved && pages[saved.page]) { navigate(saved.page); if (saved.section) settings.select(saved.section, false); detailOpen = saved.detailOpen === true; saveNavigation(); } } catch {}
  return {
    onOpenProject(callback) { openProject = callback; },
    useLocalConnection() {
      localConnection = true;
      root.querySelector('[data-connection-label]').textContent = '프로젝트 열기';
      root.querySelector('[data-open-connect]').title = '프로젝트 폴더 선택 또는 최근 프로젝트 열기';
    },
    onViewChange(callback) { viewChanged = callback; },
    onDetailChange(callback) { detailChanged = callback; },
    detailVisible() { return detailOpen && page === "work"; },
    refreshView() { viewChanged(page, settings.current()); },
    slot,
    navigate,
    closeDetail,
    settings: settings.select,
    expandGraph: fullscreen.open,
    closeGraph: fullscreen.close,
    replaceGraph: fullscreen.replace,
    expandedGraph: fullscreen.goal,
    restoreDetail() { if (detailOpen) { detail.hidden = false; panels.detailChanged(true); detailChanged(page === "work"); } },
    openDetail(trigger) {
      detailTrigger = trigger;
      if (page !== "work") navigate("work");
      detail.hidden = false; detailOpen = true; saveNavigation();
      detailChanged(true);
      panels.detailChanged(true);
      const heading = root.querySelector("#selected-task-heading") || root.querySelector("#detail-heading");
      heading.focus({ preventScroll: true });
      heading.scrollIntoView({
        block: "nearest",
        inline: "nearest",
        behavior: "instant",
      });
    },
    setProject(project) {
      for (const selector of [
        "[data-project]",
        "[data-project-crumb]",
        "[data-general-project]",
        "[data-settings-project]",
      ])
        root.querySelector(selector).textContent = project || "미지정";
    },
    setOverview(snapshot, states) { renderOverview(root, snapshot, states); },
    setFreshness(state, reason = "") {
      const labels = {
        disconnected: "데이터 미연결",
        loading: "데이터 조회 중",
        stale: "이전 데이터 · 갱신 필요",
        error: "조회 실패",
      };
      if (state !== "current" && !labels[state])
        throw new Error("Unknown freshness state");
      root.querySelector(".freshness").hidden = state === "current";
      root.querySelector(".freshness").dataset.state = state;
      root.querySelector("[data-freshness]").textContent = labels[state] || "";
      root.querySelector("[data-freshness-reason]").textContent = reason;
    },
  };
}

function renderOverview(root, snapshot, states = []) {
  const goals = snapshot?.Goals || [];
  const total = goals.reduce((count, goal) => count + goal.Bundle.Tasks.length, 0);
  const current = states.length === total && !states.includes('unknown');
	const completed = current ? states.filter((state) => state === "completed").length : '—';
	const running = current ? states.filter((state) => state === "running").length : '—';
  for (const [key, count] of [
    ["goal", goals.length],
    ["task", total],
    ["running", running],
    ["completed", completed],
  ])
    root.querySelector(`[data-${key}-count]`).textContent = snapshot
      ? String(count)
      : "—";
  root.querySelector('[data-nav-count="work"]').textContent = snapshot
    ? String(total)
    : "";
  root.querySelector("[data-progress-label]").textContent = snapshot
    ? `전체 ${total}개 · 실행 중 ${running}개 · 완료 ${completed}개`
    : "작업 조회 전";
  root.querySelector(".head-metrics").setAttribute("aria-label", snapshot
    ? `프로젝트 작업 요약 · 전체 ${total}개 · 실행 중 ${running}개 · 완료 ${completed}개`
    : "프로젝트 작업 요약");
  root.querySelector("[data-progress]").max = Math.max(1, total);
  if (current) root.querySelector("[data-progress]").value = completed;
  else root.querySelector("[data-progress]").removeAttribute('value');
}
