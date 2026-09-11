import { taskStatus, runStatus, runDiagnostics } from './task-graph-model.js';
import { icon } from "./lucide.js";
import { mountRoleSettings } from "./role-settings.js";

const text = (tag, value, className = "") => {
  const node = document.createElement(tag);
  node.textContent = value;
  node.className = className;
  return node;
};

// Role editing uses the single Crew settings controller; history is read-only.
export function mountActivity(shell) {
  const agents = shell.slot("agents"),
    history = shell.slot("history");
  agents.className = "activity-page";
  history.className = "activity-page";
  const roleSettings = mountRoleSettings(agents);
  history.innerHTML = `<div class="activity-toolbar"><label>Goal<select data-history-goal><option value="">Goal 선택</option></select></label><button type="button" data-history-refresh disabled>${icon("refresh-cw")}실행 기록 조회</button></div><p data-history-status role="status">프로젝트와 Goal을 선택하세요.</p><div data-history-runs class="history-list"></div>`;
  let project,
    api,
    generation = 0,
    historyRequest = 0;
  const historyStatus = history.querySelector("[data-history-status]");
  const picker = history.querySelector("[data-history-goal]");
  const historyButton = history.querySelector("[data-history-refresh]");
  async function refreshHistory() {
    const goal = picker.value;
    if (!api || !goal) return;
    const request = ++historyRequest,
      session = generation;
    historyStatus.textContent = "실행 기록 조회 중";
    try {
      const projection = await api("/api/execution/query", {
        Project: project,
        Goal: goal,
        Limit: 100,
      });
      if (
        request !== historyRequest ||
        session !== generation ||
        picker.value !== goal
      )
        return;
      if (
        projection?.Cursor?.Project !== project ||
        projection.Cursor.Goal !== goal ||
        projection.Flow?.Status !== "ok" ||
        !Array.isArray(projection.Flow.Data?.Runs)
      )
        throw new Error("invalid projection");
      const container = history.querySelector("[data-history-runs]");
      container.replaceChildren();
      const table = document.createElement("table");
      table.innerHTML =
        "<thead><tr><th>Task / Node</th><th>NodeRun</th><th>현재 Task 상태·이유</th><th>이 실행의 상태</th><th>시도</th></tr></thead>";
      const body = document.createElement("tbody");
      for (const run of projection.Flow.Data.Runs) {
        const row = document.createElement("tr");
        row.append(
          text("td", `${run.Task} / ${run.Node}`),
          text("td", run.Run, "mono"),
          text("td", projection.Flow.Data.Runtime?.Snapshot?.Bundle ? taskStatus({ Bundle: projection.Flow.Data.Runtime.Snapshot.Bundle }, run.Task, projection.Flow.Data, projection.Studio).text : '현재 Task 상태 미확인'),
          text("td", runStatus(run, run.Result, runDiagnostics(run, projection.Studio, goal))),
          text("td", String(run.Ordinal)),
        );
        body.append(row);
      }
      table.append(body);
      container.append(table);
      historyStatus.textContent = `조회 시각 ${projection.ObservedAt || "미보고"} · 실행 ${projection.Flow.Data.Runs.length}건${projection.Flow.Data.Runs.length ? "" : " · 이 Goal의 실행 기록이 없습니다."}`;
    } catch {
      if (
        request === historyRequest &&
        session === generation &&
        picker.value === goal
      )
        historyStatus.textContent =
          "조회 실패 · 표시 중인 실행은 이전 기록입니다. 연결을 확인하고 다시 조회하세요.";
    }
  }
  historyButton.addEventListener("click", refreshHistory);
  picker.addEventListener("change", () => {
    historyRequest++;
    history.querySelector("[data-history-runs]").replaceChildren();
    historyStatus.textContent = "선택한 Goal의 실행 기록을 조회하세요.";
    historyButton.disabled = !api || !picker.value;
  });
  return {
    refreshAgents: roleSettings.refresh,
    connect(nextProject, nextAPI) {
      project = nextProject;
      api = nextAPI;
      generation++;
      roleSettings.connect(project, api);
      historyButton.disabled = !picker.value;
    },
    snapshot(snapshot) {
      const selected = picker.value;
      picker.replaceChildren(new Option("Goal 선택", ""));
      for (const goal of snapshot?.Goals || [])
        picker.append(new Option(goal.Bundle.Objective, goal.Bundle.ID));
      picker.value = selected;
      if (!picker.value && selected) {
        historyRequest++;
        history.querySelector("[data-history-runs]").replaceChildren();
        historyStatus.textContent = "선택한 Goal이 현재 목록에 없습니다.";
      }
      historyButton.disabled = !api || !picker.value;
    },
  };
}
