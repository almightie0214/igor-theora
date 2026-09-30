import { icon } from './lucide.js';
import { fastOption, fillChoices, modelLabel, modelKey, modelEfforts, routeModels, catalogNotice } from './role-model-picker.js';
import { roles, roleDraft } from './role-settings-model.js';

export function mountRoleCards(root, change, action) {
  const cards = document.createElement('div');
  cards.className = 'role-cards';
  for (const [id, label, description] of roles) {
    const card = document.createElement('section');
    card.className = 'role-card'; card.dataset.roleCard = id;
    card.innerHTML = `<header>${icon('bot')}<div><h3>${label}</h3><p>${description}</p></div><span data-role-state role="status"></span></header>
      <div class="role-fields">
        <label for="role-${id}-Model"><small>모델</small><select id="role-${id}-Model" data-role-field="Model" aria-label="${label} 모델" disabled></select></label>
        <label class="role-effort" for="role-${id}-Effort"><small>추론 <output for="role-${id}-Effort"></output></small><input id="role-${id}-Effort" data-role-field="Effort" type="range" min="0" max="0" step="1" aria-label="${label} 추론" disabled><span class="effort-ticks" aria-hidden="true"></span></label>
        <div class="role-speed" hidden><small>속도</small><div class="speed-toggle" role="group" aria-label="${label} 속도"><button type="button" id="role-${id}-Tier" data-role-tier="" aria-pressed="true" disabled>일반</button><button type="button" data-role-tier="fast" aria-pressed="false" disabled>빠름</button></div></div>
      </div>
      <p data-role-options role="status"></p><p data-role-compare></p>
      <div class="role-actions" hidden><button type="button" data-role-reapply>내 선택을 최신 설정에 다시 적용</button></div>`;
    const modelSelect = card.querySelector('select'), effort = card.querySelector('input');
    modelSelect.onchange = () => change(id, 'Model', modelSelect.value);
    effort.oninput = () => {
      const value = JSON.parse(effort.dataset.choices)[Number(effort.value)];
      card.querySelector('output').textContent = value;
      effort.setAttribute('aria-valuetext', value);
    };
    effort.onchange = () => change(id, 'Effort', JSON.parse(effort.dataset.choices)[Number(effort.value)]);
    for (const button of card.querySelectorAll('[data-role-tier]')) button.onclick = () => change(id, 'Tier', button.value);
    card.querySelector('[data-role-reapply]').onclick = () => action(id, 'reapply');
    cards.append(card);
  }
  root.querySelector('[data-role-current]').after(cards);
  return (model, drafts) => {
    const { current, accounts = [] } = model, models = routeModels({}, accounts);
    const labels = models.map(m => [modelKey(m), models.filter(other => other.ID === m.ID).length > 1 ? `${modelLabel(m)} · ${m.Provider} (${m.Protocol})` : modelLabel(m)]);
    for (const card of cards.children) {
      const id = card.dataset.roleCard, draft = drafts.get(id);
      const route = draft?.route ?? roleDraft(current ?? {}, id);
      const registered = current?.Registry.Roles.some(r => r.ID === id), disabled = !model.canMutate || !registered;
      const choice = models.find(m => modelKey(m) === modelKey({ ...route, ID: route.Model }));
      const select = card.querySelector('select');
      fillChoices(select, labels, route.Model ? modelKey({ ...route, ID: route.Model }) : '', '모델 선택');
      if (!choice && route.Model) select.selectedOptions[0].textContent = `이전 선택 · ${route.Model} (다시 선택 필요)`;
      select.disabled = disabled;
      const efforts = modelEfforts(choice), effort = card.querySelector('input'), index = efforts.indexOf(route.Effort);
      effort.dataset.choices = JSON.stringify(efforts);
      effort.max = Math.max(0, efforts.length - 1); effort.value = Math.max(0, index);
      effort.disabled = disabled || !efforts.length;
      const effortText = index >= 0 ? route.Effort : route.Effort ? `${route.Effort} (다시 선택 필요)` : '모델 선택';
      card.querySelector('output').textContent = effortText;
      effort.setAttribute('aria-valuetext', effortText);
      const ticks = card.querySelector('.effort-ticks');
      ticks.replaceChildren(...efforts.map(value => { const tick = document.createElement('span'); tick.textContent = '•'; tick.title = value; return tick; }));
      const codex = choice?.Protocol === 'codex-oauth', fast = codex && fastOption(choice);
      card.querySelector('.role-speed').hidden = !codex;
      for (const button of card.querySelectorAll('[data-role-tier]')) {
        button.value = button.dataset.roleTier === 'fast' ? fast?.ID ?? '' : '';
        button.disabled = disabled || (button.dataset.roleTier === 'fast' && !fast);
        button.setAttribute('aria-pressed', String(button.dataset.roleTier === 'fast' ? !!fast && route.Tier === fast.ID : !route.Tier));
      }
      const conflict = current && draft && draft.revision !== current.Revision;
      card.querySelector('[data-role-state]').textContent = !current ? '조회 전' : !registered ? '미등록' : conflict ? '충돌' : draft ? '미저장 변경' : '저장된 설정';
      card.querySelector('[data-role-options]').textContent = current ? !registered ? '등록되지 않은 역할입니다.' : catalogNotice(route, accounts) : '';
      const describe = r => `${r.Model || '모델 미선택'} · ${r.Effort || '추론 미선택'} · ${r.Tier ? '빠름' : '일반'}`;
      card.querySelector('[data-role-compare]').textContent = conflict ? `최신: ${describe(roleDraft(current, id))} / 내 변경: ${describe(route)}` : '';
      card.querySelector('.role-actions').hidden = !conflict;
      card.querySelector('[data-role-reapply]').disabled = disabled;
    }
  };
}
