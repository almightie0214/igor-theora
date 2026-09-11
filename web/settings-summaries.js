import { icon } from "./lucide.js";
import { routeSummary } from './role-model-picker.js';
import { roles } from "./role-settings-model.js";

export function mountRoleCards(root, select) {
  const cards = document.createElement("div");
  cards.className = "role-cards";
  for (const [id, label] of roles) {
    const card = document.createElement("section");
    card.className = "role-card";
    card.dataset.roleCard = id;
    card.innerHTML = `<header>${icon("bot")}<div><h3>${label}</h3><p>${id === "reviewer" ? "독립 검토 · 읽기와 검토" : id === "fixer" ? "검토 결과를 반영한 수정" : id === "implementer" ? "작업 구현" : "예외 상황 조율"}</p></div><button type="button" data-edit-role="${id}" disabled>설정 ${icon("chevron-right")}</button></header><div class="role-fields"><div><small>서비스</small><p data-role-provider>조회 전</p></div><div><small>모델</small><p data-role-model>조회 전</p></div><div><small>추론 · 속도</small><p data-role-options-summary>조회 전</p></div><div><small>계정 선택</small><p data-role-account>조회 전</p></div></div>`;
    card.querySelector("button").addEventListener("click", () => select(id));
    cards.append(card);
  }
  root.querySelector("[data-role-form]").before(cards);
  return (current, editable, accounts = [], drafts = new Map()) => {
    for (const card of cards.children) {
      const route = current?.Routes?.find(
        (value) => value.Role === card.dataset.roleCard,
      );
      card.querySelector("[data-role-provider]").textContent =
        route?.Provider === 'openai' ? 'OpenAI' : route?.Provider || (current ? "미배정" : "조회 전");
      const summary = routeSummary(route, accounts);
      card.querySelector("[data-role-model]").textContent = summary.model;
      card.querySelector("[data-role-options-summary]").textContent = route ? `${route.Effort || '미배정'} · ${summary.speed}${drafts.get(card.dataset.roleCard)?.dirty ? ' · 미저장 변경' : ''}` : '미배정';
      card.querySelector("[data-role-account]").textContent =
        (route?.FixedAccount ? (accounts.find(a => a.ID === route.FixedAccount)?.Name || '로그인 계정') : '') ||
        (route?.ApprovedPool?.length
          ? `pool · ${route.ApprovedPool.length}개 계정`
          : route ? "자동 · 전역 로그인 계정" : current
            ? "미배정"
            : "조회 전");
      card.querySelector("button").disabled = !current || !editable;
      card.querySelector("button").textContent = current?.Registry.Roles.some(r => r.ID === card.dataset.roleCard) ? '편집' : '미등록';
    }
  };
}
