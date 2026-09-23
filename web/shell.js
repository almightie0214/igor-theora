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
  work: ["작업 공간", "목표에서 실행까지, 흐름을 한눈에."],
  history: ["실행 기록", "작업과 에이전트의 실행 기록을 확인합니다."],
  settings: ["설정", "AI 서비스 로그인, 표시 설정과 프로젝트 실행 정책."],
};
const navigation = [
  ["work", "layout-grid", "작업 공간"],
  ["history", "activity", "실행 기록"],
  ["settings", "settings-2", "설정"],
];

// Fresh presentation tree. Domain state and exact commands belong to the views
// mounted into stable slots; navigation never remounts them.
export function mountShell(root) {
  root.innerHTML = `<a class="skip-link" href="#workspace">본문으로 건너뛰기</a>
    <div class="app-shell" data-page-current="work">
      <aside class="sidebar" aria-label="프로젝트 및 업무 탐색">
        <header class="brand"><span class="brandmark">${icon("circle-minus")}</span><span>theora</span><small>α</small></header>
        <div class="projectbox"><span class="projectglyph">i</span><div><strong data-project>미지정</strong><small>Personal workspace</small></div>${icon("lock-keyhole")}</div>
        <p class="navsection">WORKSPACE</p>
        <nav class="primarynav" aria-label="주요 화면">${navigation.map(([id, glyph, title]) => `<button type="button" data-page="${id}" ${id === "work" ? 'aria-current="page"' : ""}>${icon(glyph)}<span>${title}</span><small data-nav-count="${id}"></small></button>`).join("")}</nav>
        <div class="goalnav-heading"><p class="navsection">목표</p><button class="iconbutton" type="button" data-add-goal aria-label="새 목표 등록">${icon("plus")}</button></div>
        <div data-goal-nav><p class="sidebar-empty">프로젝트를 연결하면 목표가 표시됩니다.</p></div>
        <div class="sidebar-footer"><div class="project-progress"><p class="navsection">작업 진행</p><p data-progress-label>작업 조회 전</p><progress data-progress max="1" value="0" aria-label="완료 작업 비율"></progress></div>
          <div class="userrow"><span class="avatar">M</span><div><strong>My workspace</strong><small>Local workspace</small></div><button type="button" class="iconbutton" data-open-theme aria-label="테마 선택">${icon("sun")}</button></div>
        </div>
      </aside>
      <main id="workspace" tabindex="-1">
        <header class="topbar"><div class="breadcrumb">${icon("folder")}<span>작업 공간</span>${icon("chevron-right")}<strong data-project-crumb>프로젝트 연결</strong></div><div class="topbar-actions"><button type="button" class="connection-button" data-open-connect>프로젝트 연결</button><button type="button" data-new-goal>${icon("plus")}새 목표 등록</button></div></header>
        <header class="page-header"><div><h1 tabindex="-1">작업 공간</h1><p data-description>${pages.work[1]}</p></div><div class="head-metrics" aria-label="프로젝트 작업 요약"><div><strong data-goal-count>—</strong><small>현재 프로젝트 목표</small></div><div><strong data-task-count>—</strong><small>전체 Task</small></div><div><strong data-running-count>—</strong><small>실행 중 Task</small></div><div><strong data-completed-count>—</strong><small>완료 Task</small></div></div></header>
        <div class="freshness" role="status" aria-live="polite"><strong data-freshness>데이터 미연결</strong><span data-freshness-reason>프로젝트 연결 후 작업을 조회할 수 있습니다.</span></div>
        <section data-view="work" class="work-page" aria-label="작업 공간">
          <section class="scope-bar" aria-label="실행 범위"><div data-slot="scope"></div></section>
          <div class="work-layout"><section class="task-area" aria-label="목표와 작업"><div data-slot="tasks"></div></section><section class="detail-area" aria-labelledby="detail-heading" hidden><header class="inspector-heading"><span class="eyebrow">TASK INSPECTOR</span><button class="iconbutton" data-close-detail type="button" aria-label="상세 닫기">${icon("x")}</button><h2 id="detail-heading" class="sr-only" tabindex="-1">작업 상세</h2></header><div data-slot="detail"></div></section></div>
        </section>
        <section data-view="history" class="pagecontent" aria-label="Agent 및 실행 이력" hidden><div data-slot="history" class="empty-state"><h2>실행 이력 조회 전</h2><p>프로젝트 연결 후 현재·과거 실행을 조회할 수 있습니다.</p></div></section>
        <section data-view="settings" class="pagecontent" aria-label="설정" hidden>${settingsMarkup()}</section>
        <footer class="app-footer"><span>LOCAL WORKSPACE</span><span>선택과 실행 승인은 구분됩니다.</span><button type="button" data-footer-connect>프로젝트 연결${icon("chevron-right")}</button></footer>
      </main>
    </div>`;
  const app = root.querySelector(".app-shell");
  root
    .querySelector(".topbar-actions")
    .prepend(root.querySelector(".freshness"));
  const slot = (name) => root.querySelector(`[data-slot="${name}"]`);
  const settings = mountSettingsNavigation(root);
  // Fullscreen control is mounted into the board toolbar by the Task view.
  const fullscreenControl = document.createElement("div");
  fullscreenControl.className = "fullscreen-toolbar";
  fullscreenControl.innerHTML = `<button type="button" class="iconbutton" data-fullscreen aria-pressed="false" aria-label="Graph 전체화면">${icon("maximize")}</button><p data-fullscreen-status role="status"></p>`;
  slot("tasks").append(fullscreenControl);
  const fullscreen = mountGraphFullscreen(root);
  const panels = mountPanelResize(root);
  const locationStore = recoveryStore('navigation', 'tab');
  let page = "work",
    detailTrigger,
    goalSelected = () => {};
  let viewChanged = () => {};
  let localConnection = false, detailOpen = false;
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
    root.querySelector("[data-description]").textContent = pages[page][1];
    document.title = `Theora · ${pages[page][0]}`;
    root.querySelector("h1").focus({ preventScroll: true });
    viewChanged(page, settings.current());
  }
  for (const button of root.querySelectorAll("[data-page]"))
    button.addEventListener("click", () => navigate(button.dataset.page));
  function openForm(selector) {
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
  for (const selector of ["[data-open-connect]", "[data-footer-connect]"])
    root
      .querySelector(selector)
      .addEventListener("click", () => openForm(".connection-panel"));
  for (const selector of ["[data-new-goal]", "[data-add-goal]"])
    root
      .querySelector(selector)
      .addEventListener("click", () => { navigate("work"); root.querySelector(".connection-panel").open = false; root.querySelector("[data-open-authoring]")?.click(); });
  root.querySelector("[data-open-theme]").addEventListener("click", () => {
    navigate("settings");
    settings.select("theme");
    root.querySelector("#theme-choice").focus();
  });
  const detail = root.querySelector(".detail-area");
  function closeDetail() {
    detail.hidden = true; detailOpen = false; saveNavigation();
    panels.detailChanged(false);
    if (detailTrigger?.isConnected && detailTrigger.getClientRects().length)
      detailTrigger.focus({ preventScroll: true });
    else
      root
        .querySelector(fullscreen.active() ? "[data-fullscreen]" : "h1")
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
    useLocalConnection() {
      localConnection = true;
      root.querySelector('[data-open-connect]').textContent = '로컬 자동 연결';
      root.querySelector('[data-open-connect]').title = '임시 로컬 인증 우회 모드 · 프로젝트 설정 보기';
    },
    onViewChange(callback) { viewChanged = callback; },
    refreshView() { viewChanged(page, settings.current()); },
    slot,
    navigate,
    closeDetail,
    settings: settings.select,
    fullscreenControl,
    onGoalSelect(callback) {
      goalSelected = callback;
    },
    restoreDetail() { if (detailOpen) { detail.hidden = false; panels.detailChanged(true); } },
    openDetail(trigger) {
      detailTrigger = trigger;
      if (page !== "work") navigate("work");
      detail.hidden = false; detailOpen = true; saveNavigation();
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
    setOverview(snapshot, filter = "") {
      renderOverview(root, snapshot, filter, (id) => {
        navigate("work");
        goalSelected(id);
      });
    },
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

function renderOverview(root, snapshot, filter, select) {
  const goals = snapshot?.Goals || [];
  const states = goals.flatMap((goal) =>
    goal.Bundle.Tasks.map((task) => goal.Tasks[task.ID]),
  );
  const completed = states.filter((state) => state === "succeeded").length;
  const running = states.filter((state) => state === "active").length;
  for (const [key, count] of [
    ["goal", goals.length],
    ["task", states.length],
    ["running", running],
    ["completed", completed],
  ])
    root.querySelector(`[data-${key}-count]`).textContent = snapshot
      ? String(count)
      : "—";
  root.querySelector('[data-nav-count="work"]').textContent = snapshot
    ? String(states.length)
    : "";
  root.querySelector("[data-progress-label]").textContent = snapshot
    ? `전체 ${states.length}개 · 진행 중 ${running}개 · 완료 ${completed}개`
    : "작업 조회 전";
  root.querySelector(".head-metrics").setAttribute("aria-label", snapshot
    ? `프로젝트 작업 요약 · 전체 ${states.length}개 · 진행 중 ${running}개 · 완료 ${completed}개`
    : "프로젝트 작업 요약");
  root.querySelector("[data-progress]").max = Math.max(1, states.length);
  root.querySelector("[data-progress]").value = completed;
  const container = root.querySelector("[data-goal-nav]");
  container.replaceChildren();
  for (const [index, goal] of [null, ...goals].entries()) {
    const id = goal?.Bundle.ID || "";
    const button = document.createElement("button");
    button.type = "button";
    button.className = "goal-nav";
    button.setAttribute("aria-pressed", String(id === filter));
    button.innerHTML = index
      ? `<span class="goalindex">${String(index).padStart(2, "0")}</span><span class="goalnav-copy"><strong></strong><small></small></span>`
      : `${icon("folder")}<span class="goalnav-copy"><strong>모든 목표</strong></span><small>${goals.length}</small>`;
    if (goal) {
      button.querySelector("strong").textContent = goal.Bundle.Objective;
      button.querySelector(".goalnav-copy small").textContent =
        `${goal.Bundle.Tasks.filter((task) => goal.Tasks[task.ID] === "succeeded").length}/${goal.Bundle.Tasks.length} 완료`;
    }
    button.addEventListener("click", () => select(id));
    container.append(button);
  }
}
