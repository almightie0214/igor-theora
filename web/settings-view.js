import { icon } from "./lucide.js";
import { readDisplayPreferences, saveDisplayPreferences } from './display-preferences.js';

export const themes = [
  "Paper",
  "Slate",
  "Midnight",
  "Graphite",
  "Forest",
  "Sand",
  "Rose",
  "Lavender",
  "Ocean",
  "Contrast",
];
const sections = [
  ["general", "folder", "일반"],
  ["roles", "bot", "역할별 모델"],
  ["execution", "play", "실행·예산"],
  ["accounts", "key-round", "AI 계정"],
  ["rotation", "rotate-cw", "계정 자동 선택"],
  ["theme", "sun", "테마"],
];
const card = (title, description, body) =>
  `<section class="settingscard"><header class="settingscard-head"><h3>${title}</h3>${description ? `<p>${description}</p>` : ''}</header>${body}</section>`;
const row = (label, value, description = "") =>
  `<div class="settingrow"><div class="settinglabel">${label}${description ? `<small>${description}</small>` : ""}</div><div class="settingvalue">${value}</div></div>`;

export function settingsMarkup() {
  return `<div class="settingslayout">
    <nav class="settingsnav" aria-label="설정 세부 메뉴">
      ${sections.map(([id, glyph, label], index) => `${index === 0 ? '<p class="navsection">프로젝트 · <span data-settings-project>연결 전</span></p>' : index === 3 ? '<p class="navsection">전체 프로젝트</p>' : ""}<button type="button" data-settings-tab="${id}" ${index === 0 ? 'aria-current="page"' : ""}>${icon(glyph)}${label}</button>`).join("")}
    </nav>
    <div class="settingscontent">
      <section data-settings-panel="general" aria-label="프로젝트 일반 설정">
        ${card("프로젝트", "", row("현재 프로젝트", '<span data-general-project>연결 전</span>'))}
        <p>작업 목록에서 종료점을 선택하면 필요한 선행 작업을 함께 실행합니다.</p>
      </section>
      <section data-settings-panel="roles" aria-label="역할별 모델" hidden><div data-slot="role-settings" class="settings-editor"></div></section>
      <section data-settings-panel="execution" aria-label="실행과 예산" hidden><div data-slot="project-settings" class="settings-editor"></div></section>
      <section data-settings-panel="accounts" aria-label="전역 Provider 계정" hidden><div data-slot="global-settings" class="settings-editor"></div></section>
      <section data-settings-panel="rotation" aria-label="전역 계정 자동 선택" hidden><div data-slot="rotation-settings" class="settings-editor"></div></section>
      <section data-settings-panel="theme" aria-label="테마" hidden>
        ${card("작업 공간 테마", "목록, 그래프, 상세 화면까지 같은 색상으로 바뀝니다.", `<div class="themegrid">${themes.map((name) => `<button type="button" class="themechoice" data-theme-choice="${name.toLowerCase()}" aria-pressed="${name === "Paper"}"><span class="theme-preview" data-theme="${name.toLowerCase()}"><span></span><i></i><i></i><i></i></span><span>${name}</span></button>`).join("")}</div><div class="settingrow"><label for="theme-choice" class="settinglabel">화면 테마</label><select id="theme-choice">${themes.map((name) => `<option value="${name.toLowerCase()}">${name}</option>`).join("")}</select></div>`)}
        <p class="settingsnote">테마와 패널 폭, 선호 보기는 이 브라우저에 보관됩니다. 실행 설정과 계정에는 영향을 주지 않습니다.</p>
      </section>
    </div>
  </div>`;
}

export function mountSettingsNavigation(root) {
  let current = "general";
  let selected = () => {};
  function select(next, focus = true) {
    if (!sections.some(([id]) => id === next))
      throw new Error("Unknown settings section");
    current = next;
    for (const panel of root.querySelectorAll("[data-settings-panel]"))
      panel.hidden = panel.dataset.settingsPanel !== current;
    for (const button of root.querySelectorAll("[data-settings-tab]")) {
      if (button.dataset.settingsTab === current)
        button.setAttribute("aria-current", "page");
      else button.removeAttribute("aria-current");
    }
    const panel = root.querySelector(`[data-settings-panel="${current}"]`);
    if (focus) {
      panel.tabIndex = -1;
      panel.focus({ preventScroll: true });
    }
    selected(current);
  }
  for (const button of root.querySelectorAll("[data-settings-tab]"))
    button.addEventListener("click", () => select(button.dataset.settingsTab));
  function theme(value, persist = true) {
    if (!themes.some((name) => name.toLowerCase() === value)) return;
    document.documentElement.dataset.theme = value;
    if (persist) saveDisplayPreferences({ theme: value });
    root.querySelector("#theme-choice").value = value;
    for (const choice of root.querySelectorAll("[data-theme-choice]"))
      choice.setAttribute(
        "aria-pressed",
        String(choice.dataset.themeChoice === value),
      );
  }
  root
    .querySelector("#theme-choice")
    .addEventListener("change", (event) => theme(event.target.value));
  for (const choice of root.querySelectorAll("[data-theme-choice]"))
    choice.addEventListener("click", () => theme(choice.dataset.themeChoice));
  theme(readDisplayPreferences().theme, false);
  return { select, current: () => current, onSelect(callback) { selected = callback; } };
}

// Move label/control pairs into setting rows. Form, fieldset, IDs and native
// controls remain the same nodes; owner listeners and draft state stay mounted.
export function arrangeSettingsForm(root) {
  for (const fieldset of root.querySelectorAll("fieldset")) {
    for (const label of [...fieldset.children].filter(
      (node) => node.tagName === "LABEL" && node.htmlFor,
    )) {
      const control = label.nextElementSibling;
      if (!control || control.id !== label.htmlFor) continue;
      const wrapper = document.createElement("div");
      wrapper.className = "settingrow";
      fieldset.insertBefore(wrapper, label);
      wrapper.append(label, control);
    }
  }
}
