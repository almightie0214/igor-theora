import { icon } from "./lucide.js";
import { roles } from "./role-settings-model.js";

export function mountRoleCards(root, select) {
  const cards = document.createElement("div");
  cards.className = "role-cards";
  for (const [id, label] of roles) {
    const card = document.createElement("section");
    card.className = "role-card";
    card.dataset.roleCard = id;
    card.innerHTML = `<header>${icon("bot")}<div><h3>${label}</h3><p>${id === "reviewer" ? "독립 검토 · 읽기와 검토" : id === "fixer" ? "검토 결과를 반영한 수정" : id === "implementer" ? "작업 구현" : "예외 상황 조율"}</p></div><button type="button" data-edit-role="${id}" disabled>설정 ${icon("chevron-right")}</button></header><div class="role-fields"><div><small>Provider</small><p data-role-provider>조회 전</p></div><div><small>Model</small><p data-role-model>조회 전</p></div><div><small>계정 선택</small><p data-role-account>조회 전</p></div></div>`;
    card.querySelector("button").addEventListener("click", () => select(id));
    cards.append(card);
  }
  root.querySelector("[data-role-form]").before(cards);
  return (current, editable) => {
    for (const card of cards.children) {
      const route = current?.Routes?.find(
        (value) => value.Role === card.dataset.roleCard,
      );
      card.querySelector("[data-role-provider]").textContent =
        route?.Provider || (current ? "미배정" : "조회 전");
      card.querySelector("[data-role-model]").textContent =
        route?.Model || (current ? "미배정" : "조회 전");
      card.querySelector("[data-role-account]").textContent =
        route?.FixedAccount ||
        (route?.ApprovedPool?.length
          ? `자동 pool · ${route.ApprovedPool.length}개 계정`
          : current
            ? "미배정"
            : "조회 전");
      card.querySelector("button").disabled = !editable;
    }
  };
}

export function mountAccountTable(root, select) {
  const section = document.createElement("section");
  section.className = "settingscard account-table";
  section.innerHTML =
    '<header class="settingscard-head"><h3>Provider 계정</h3><p>여러 프로젝트가 공유하는 계정과 인증 상태입니다.</p></header><div class="account-table-scroll"><table><thead><tr><th>계정</th><th>Provider</th><th>상태</th><th>호출 상한</th><th></th></tr></thead><tbody></tbody></table></div>';
  root.querySelector("[data-account-create]").before(section);
  return (accounts, editable) => {
    const body = section.querySelector("tbody");
    body.replaceChildren();
    if (!accounts.length) {
      const row = document.createElement("tr"),
        cell = document.createElement("td");
      cell.colSpan = 5;
      cell.textContent = "계정을 조회하면 여기에 표시됩니다.";
      row.append(cell);
      body.append(row);
    }
    for (const account of accounts) {
      const row = document.createElement("tr");
      for (const value of [
        account.Name,
        account.Provider,
        `${account.Active ? "Enabled" : "Disabled"} · ${account.Auth}`,
        account.Concurrency ?? "미보고",
      ]) {
        const cell = document.createElement("td");
        cell.textContent = String(value ?? "미보고");
        row.append(cell);
      }
      const cell = document.createElement("td"),
        button = document.createElement("button");
      button.type = "button";
      button.textContent = "관리";
      button.disabled = !editable;
      button.addEventListener("click", () => select(account.ID));
      cell.append(button);
      row.append(cell);
      body.append(row);
    }
  };
}
