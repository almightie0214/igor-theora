import { commandStatus } from './recovery-store.js';
import { ScopeController, refLabel, scopeSelection, scopeTargetState } from './scope-model.js';
import { taskIdentity } from './task-graph-model.js';

const element = (tag, text, className) => {
  const node = document.createElement(tag);
  if (text !== undefined) node.textContent = text;
  if (className) node.className = className;
  return node;
};
const sameTarget = (a, b) => a && b && a.kind === b.kind && taskIdentity(a.goal, a.task) === taskIdentity(b.goal, b.task);

// One command owner renders beside every navigation target. Navigation only
// changes the visible target; execution starts from the clicked frozen target.
export function mountScope(shell) {
  let model, snapshot, snapshotFreshness = 'disconnected';
  const names = new Map();
  const mounted = new Set();
  const host = kind => shell.slot(`scope-${kind}`);
  const targetName = ref => names.get(taskIdentity(ref.Goal, ref.Task)) || refLabel(ref);

  function target(kind) {
    if (kind === 'project') return { kind };
  }
  function renderControl(root, value, compact = false) {
    if (!root) return;
    root.replaceChildren();
    root.dataset.scopeControl = value?.kind || '';
    if (!model || !value) return;
    const state = scopeTargetState(snapshot, value, model, snapshotFreshness);
    const controls = element(compact ? 'span' : 'div', undefined, 'target-actions');
    if (state.kind === 'start') {
      const start = element('button', '실행', 'primary');
      start.type = 'button'; start.dataset.scopeStart = value.kind;
      start.addEventListener('click', () => model.start(scopeSelection(value), value));
      controls.append(start);
    } else if (state.kind === 'active') {
      for (const [name, label] of [['stop', '정지'], ['emergency-stop', '긴급정지']]) {
        const button = element('button', label);
        button.type = 'button'; button.disabled = true; button.dataset.scopeStop = name;
        controls.append(button);
      }
    }
    root.append(controls);
    const initiating = sameTarget(model.initiator, value);
    const commandOwner = initiating || (!model.initiator && value.kind === 'project' && model.command.state === 'pending');
    if (initiating && model.confirmation) {
      const confirm = element(compact ? 'span' : 'div', undefined, 'scope-confirmation');
      confirm.append(element(compact ? 'span' : 'p', `실행 범위에서 제외: ${model.confirmation.removed.map(targetName).join(', ')}`));
      const approve = element('button', '제외 확인 후 실행', 'primary');
      approve.type = 'button'; approve.dataset.scopeConfirm = '';
      approve.addEventListener('click', () => model.confirmReplacement());
      const cancel = element('button', '취소'); cancel.type = 'button';
      cancel.addEventListener('click', () => model.cancelConfirmation());
      confirm.append(approve, cancel); root.append(confirm);
    }
    if (initiating && model.previewStatus) root.append(element(compact ? 'span' : 'p', model.previewStatus, 'scope-guidance'));
    if (!compact && state.guidance) root.append(element('p', state.guidance, 'scope-guidance'));
    if (commandOwner && model.command.state !== 'idle') root.append(element(compact ? 'span' : 'p', commandStatus(model), 'scope-command'));
    if (commandOwner && model.command.retryable) {
      const retry = element('button', '저장 결과 다시 확인');
      retry.type = 'button'; retry.dataset.scopeRetry = '';
      retry.disabled = model.busy;
      retry.addEventListener('click', () => model.retry());
      root.append(retry);
    }
  }
  function render() {
    renderControl(host('project'), target('project'));
    for (const item of mounted) {
      if (!item.root.isConnected) { mounted.delete(item); continue; }
      renderControl(item.root, item.target, true);
    }
  }
  return {
    connect(project, api) {
      if (!model) model = new ScopeController(project, api, render);
      else { model.api = api; model.authorizationRenewed(); }
      render();
    },
    snapshot(next, freshness = 'current') {
      snapshot = next;
      snapshotFreshness = freshness;
      names.clear();
      for (const goal of snapshot?.Goals || []) {
        names.set(taskIdentity(goal.Bundle.ID, null), goal.Bundle.Objective);
        for (const task of goal.Bundle.Tasks) names.set(taskIdentity(goal.Bundle.ID, task.ID), `${task.Key || task.ID} ${task.Objective}`);
      }
      if (model) model.unfinished = ref => {
        const goal = snapshot?.Goals.find(item => item.Bundle.ID === ref.Goal);
        return !['succeeded', 'skipped', 'superseded'].includes(goal?.Tasks?.[ref.Task]);
      };
      render();
    },
    mount(root, value) {
      root.addEventListener('click', event => {
        if (event.target.closest('button, a, input, select, textarea')) event.stopPropagation();
      });
      const item = { root, target: structuredClone(value) };
      mounted.add(item);
      renderControl(root, item.target, true);
    },
    render,
    refresh() { return model?.refresh(); },
  };
}
