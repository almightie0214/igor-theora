import { recoveryStore } from './recovery-store.js';
import { stageLabel, workStage } from './task-graph-model.js';
import { taskStatus, runStatus } from './task-graph-model.js';
import { icon } from "./lucide.js";
import { ownerProjectionStatus } from './projection-status.js';
import { workflowAttemptLabel } from './run-detail-model.js';

const text = (tag, value, className = "") => {
  const node = document.createElement(tag);
  node.textContent = value;
  node.className = className;
  return node;
};

function runLabel(run, projection) {
  const task = projection?.Flow?.Data?.Runtime?.Snapshot?.Bundle?.Tasks?.find(task => task.ID === run.Task);
  const unit = task?.Workflow?.Units?.find(unit => unit.ID === run.WorkUnit);
	const briefing = projection?.Briefings?.find(item => item.Task === run.Task && item.Run === run.Run);
	return `${workflowAttemptLabel(run)} · ${stageLabel(run.Stage || workStage(task?.Workflow, unit))} · 업무 ${run.WorkUnit || '미확인'} · ${runStatus(run, briefing?.Interruptions)}`;
}

// Execution history is a read-only projection.
export function mountActivity(shell, prepare = async () => 'current') {
  const history = shell.slot("history");
  history.className = "activity-page";
  history.innerHTML = `<div class="activity-toolbar"><label>목표<select data-history-goal><option value="">목표 선택</option></select></label><button type="button" data-history-refresh disabled>${icon("refresh-cw")}실행 기록 조회</button></div><p data-history-status role="status">프로젝트와 목표를 선택하세요.</p><div data-history-runs class="history-list"></div>`;
  let recovery, restoredGoal = '';
  let taskSnapshot;
  let project,
    api,
    generation = 0,
    historyRequest = 0;
  const historyStatus = history.querySelector("[data-history-status]");
  const picker = history.querySelector("[data-history-goal]");
  const historyButton = history.querySelector("[data-history-refresh]");
  async function refreshHistory(prepareOwner = true, preparedFreshness) {
    const goal = picker.value;
    if (!api || !goal) return;
    const lifecycleFreshness = prepareOwner ? await prepare() : preparedFreshness;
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
	  if (projection.Flow?.Status !== 'ok') throw new Error(ownerProjectionStatus('Flow', projection.Flow) || 'Flow 조회 실패');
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
        "<thead><tr><th>작업</th><th>단계</th><th>현재 작업 상태·이유</th><th>이 실행의 상태</th><th>시도 구분</th></tr></thead>";
      const body = document.createElement("tbody");
      const currentGoal = lifecycleFreshness === 'current' ? taskSnapshot?.Goals?.find(item => item.Bundle.ID === goal) : undefined;
      for (const run of projection.Flow.Data.Runs) {
        const task = projection.Flow.Data.Runtime?.Snapshot?.Bundle?.Tasks?.find(t => t.ID === run.Task);
        const unit = task?.Workflow?.Units?.find(unit => unit.ID === run.WorkUnit);
        const row = document.createElement("tr");
        row.append(
          text("td", task?.Objective || '작업 이름 확인 불가'),
          text('td', stageLabel(run.Stage || workStage(task?.Workflow, unit))),
			text("td", currentGoal ? taskStatus(currentGoal, run.Task, projection).text : '현재 작업 상태 미확인'),
			text("td", runStatus(run, projection.Briefings?.find(item => item.Task === run.Task && item.Run === run.Run)?.Interruptions)),
          text("td", `${runLabel(run, projection)} · 시작 시각 미보고`),
        );
        body.append(row);
      }
      table.append(body);
      container.append(table);
      historyStatus.textContent = `조회 시각 ${projection.ObservedAt || "미보고"} · 실행 ${projection.Flow.Data.Runs.length}건${projection.Flow.Data.Runs.length ? "" : " · 이 목표의 실행 기록이 없습니다."}`;
	} catch (error) {
      if (
        request === historyRequest &&
        session === generation &&
        picker.value === goal
      )
		historyStatus.textContent = `조회 실패 · ${error.message || '표시 중인 실행은 이전 기록입니다. 연결을 확인하고 다시 조회하세요.'}`;
    }
  }
  historyButton.addEventListener("click", refreshHistory);
  picker.addEventListener("change", () => {
    try { recovery?.write({ goal:picker.value }); } catch {}
    historyRequest++;
    history.querySelector("[data-history-runs]").replaceChildren();
    historyStatus.textContent = "선택한 목표의 실행 기록을 조회하세요.";
    historyButton.disabled = !api || !picker.value;
  });
  return {
    refresh: freshness => refreshHistory(false, freshness),
    connect(nextProject, nextAPI) {
      if (project !== nextProject) { recovery = recoveryStore('history-selection', nextProject); try { restoredGoal = recovery.read()?.goal || ''; } catch {} }
      project = nextProject;
      api = nextAPI;
      generation++;
      historyButton.disabled = !picker.value;
    },
    snapshot(snapshot) {
      taskSnapshot = snapshot;
      const selected = picker.value || restoredGoal; restoredGoal = '';
      picker.replaceChildren(new Option("목표 선택", ""));
      for (const goal of snapshot?.Goals || [])
        picker.append(new Option(goal.Bundle.Objective, goal.Bundle.ID));
      picker.value = selected;
      if (!picker.value && selected) {
        historyRequest++;
        history.querySelector("[data-history-runs]").replaceChildren();
        historyStatus.textContent = "선택한 목표이 현재 목록에 없습니다.";
      }
      historyButton.disabled = !api || !picker.value;
    },
  };
}
