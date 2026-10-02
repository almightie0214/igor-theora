import { commandStatus } from './recovery-store.js';
import { ScopeController, scopeTargetState } from './scope-model.js';
import { taskIdentity } from './task-graph-model.js';

const element = (tag, text, className) => {
  const node = document.createElement(tag);
  if (text !== undefined) node.textContent = text;
  if (className) node.className = className;
  return node;
};
const sameTarget = (a, b) => a && b && a.kind === b.kind && taskIdentity(a.goal, a.task) === taskIdentity(b.goal, b.task);

export function mountScope(shell, changed = () => {}) {
  let model;
  const mounted = new Set();
  const pendingFocus = new WeakMap();
  const host = kind => shell.slot(`scope-${kind}`);

  function button(label, action, name, primary = false) {
    const control = element('button', label, primary ? 'primary' : '');
    control.type = 'button';
    control.dataset[name] = '';
    control.disabled = model.locked;
    control.addEventListener('click', async () => {
      try { await action(); }
      finally { window.dispatchEvent(new Event('theora-owner-change')); }
    });
    return control;
  }
  function renderControl(root, target, compact = false) {
    if (!root) return;
    const focused = root.contains(document.activeElement)
      ? document.activeElement.getAttributeNames().find(name => name.startsWith('data-scope-'))
      : '';
    if (focused) pendingFocus.set(root, focused);
    root.replaceChildren();
    root.dataset.scopeControl = target?.kind || '';
    if (!model || !target) return;
    const state = scopeTargetState(model.projection, target, model);
    const controls = element(compact ? 'span' : 'div', undefined, 'target-actions');
    if (target.kind === 'project' && state.action !== 'none' && model.projection?.Pause?.Paused) {
	  controls.append(button('전체 시작', () => model.resumeProject(), 'scopeResume', true));
      if (state.action === 'stop') controls.append(button(state.Local?.State === 'running' ? '긴급정지' : '정지', () => model.stop(target), 'scopeStop'));
	} else if (['start', 'continue', 'fresh_start'].includes(state.action)) {
	  const label = target.kind === 'project' ? '전체 시작' : state.action === 'continue' ? '이어하기' : state.action === 'fresh_start' ? '새로 시작' : '시작';
	  controls.append(button(label, () => model.start(target), 'scopeStart', true));
    } else if (state.action === 'stop') {
      controls.append(button('정지', () => model.stop(target), 'scopeStop'));
    }
    if (state.Through) controls.append(button('여기까지 실행', () => model.start(target, 'through_task'), 'scopeThrough'));
    for (const stop of controls.querySelectorAll('[data-scope-stop]')) stop.title = '진행 중인 작업을 중단하고 보존합니다. 다시 시작하려면 시작을 누르세요.';
    root.append(controls);
    if (!compact && state.action === 'none' && state.guidance) root.append(element('p', state.guidance, 'scope-guidance'));
    const ownsCommand = sameTarget(model.initiator, target) || (!model.initiator && target.kind === 'project' && model.command.state === 'pending');
    if (ownsCommand && !['idle', 'accepted'].includes(model.command.state)) root.append(element(compact ? 'span' : 'p', commandStatus(model, '실행 제어를 저장했습니다.'), 'scope-command'));
    if (ownsCommand && model.command.retryable) {
      const retry = button('저장 결과 다시 확인', () => model.retry(), 'scopeRetry');
      retry.disabled = model.busy;
      root.append(retry);
    }
    const nextFocus = pendingFocus.get(root);
    const nextControl = nextFocus ? root.querySelector(`[${nextFocus}]`) : null;
    if (nextControl) {
      nextControl.focus({ preventScroll: true });
      pendingFocus.delete(root);
    }
  }
  function render() {
    renderControl(host('project'), { kind: 'project' });
    for (const item of mounted) {
      if (!item.root.isConnected) { mounted.delete(item); continue; }
      renderControl(item.root, item.target, true);
    }
    changed();
  }
  return {
    connect(project, api) {
      if (!model) model = new ScopeController(project, api, render);
      else { model.api = api; model.authorizationRenewed(); }
      render();
    },
    snapshot() { render(); },
    observation(target) { return { owner: model?.owner(target), freshness: model?.freshness }; },
    mount(root, target) {
      root.addEventListener('click', event => {
        if (event.target.closest('button, a, input, select, textarea')) event.stopPropagation();
      });
      mounted.add({ root, target: structuredClone(target) });
      renderControl(root, target, true);
    },
    render,
    refresh(background = false) { return model?.refresh(background); },
    pollingActive() {
      return !!model && (model.busy || model.command.state === 'pending' || model.projection?.Targets.some(owner =>
        owner.Shape?.Active || owner.Action === 'stop' || owner.Reason === 'preparing' ||
        owner.Shape?.Reason === 'execution_preparing' || owner.Local?.State === 'termination_unknown'));
    },
  };
}
