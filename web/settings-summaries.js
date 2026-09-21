import { icon } from './lucide.js';
import { fastOption, fillChoices, modelLabel, routeModels, selectionIssues, catalogNotice } from './role-model-picker.js';
import { roles, roleDraft } from './role-settings-model.js';

export function mountRoleCards(root, change, action) {
  const cards = document.createElement('div');
  cards.className = 'role-cards';
  const fields = [['Provider', '프로바이더'], ['Model', '모델'], ['Effort', '추론'], ['Tier', '속도']];
  for (const [id, label] of roles) {
    const card = document.createElement('section');
    card.className = 'role-card'; card.dataset.roleCard = id;
    card.innerHTML = `<header>${icon('bot')}<div><h3>${label}</h3><p>${id === 'reviewer' ? '독립 검토 · 읽기와 검토' : id === 'fixer' ? '검토 결과를 반영한 수정' : id === 'implementer' ? '작업 구현' : '예외 상황 조율'}</p></div><span data-role-state role="status"></span></header>
      <div class="role-fields">${fields.map(([key, name]) => `<label for="role-${id}-${key}"><small>${name}</small><select id="role-${id}-${key}" data-role-field="${key}" aria-label="${label} ${name}" disabled></select></label>`).join('')}</div>
      <p data-role-options role="status"></p><p data-role-compare></p>
      <div class="role-actions" hidden><button type="button" data-role-reapply hidden>내 선택을 최신 설정에 다시 적용</button><button type="button" data-role-save>다시 저장</button><button type="button" data-role-reset>변경 취소</button></div>`;
    for (const select of card.querySelectorAll('select')) select.onchange = () => change(id, select.dataset.roleField, select.value);
    for (const name of ['save', 'reset', 'reapply']) card.querySelector(`[data-role-${name}]`).onclick = () => action(id, name);
    cards.append(card);
  }
  root.querySelector('[data-role-current]').after(cards);
  return (model, drafts) => {
    const { current, accounts = [] } = model;
    const providers = [...new Set(accounts.filter(a => !a.Issue && a.CatalogRevision).map(a => a.Provider))];
    for (const card of cards.children) {
      const id = card.dataset.roleCard, draft = drafts.get(id);
      const route = draft?.route ?? roleDraft(current ?? {}, id);
      const registered = current?.Registry.Roles.some(r => r.ID === id);
      const models = route.Provider ? routeModels(route, accounts) : [];
      const choice = models.find(m => m.ID === route.Model), fast = fastOption(choice);
      const options = {
        Provider: providers.map(p => [p, p === 'openai' ? 'OpenAI' : p]),
        Model: models.map(m => [m.ID, modelLabel(m)]),
        Effort: (choice?.Efforts ?? []).map(e => [e, e]),
        Tier: [['', '표준'], ...(fast ? [[fast.ID, 'Fast']] : [])],
      };
      for (const [key, label] of fields) {
        const select = card.querySelector(`[data-role-field=${key}]`);
        fillChoices(select, options[key], route[key] ?? '', `${label} 선택`);
        select.disabled = !model.canMutate || !registered;
      }
      card.querySelector('[data-role-field=Tier]').title = fast ? 'Fast는 같은 모델을 더 빠르게 처리하며 사용량이 증가합니다.' : '현재 모델 목록에서 Fast 지원이 확인되지 않았습니다.';
      const conflict = draft && draft.revision !== current?.Revision;
      const issues = selectionIssues(route, accounts);
      card.querySelector('[data-role-state]').textContent = !current ? '조회 전' : !registered ? '미등록' : conflict ? '충돌' : draft ? '미저장 변경' : '저장된 설정';
      card.querySelector('[data-role-options]').textContent = current ? !registered ? '등록되지 않은 역할입니다.' : issues.length ? issues.join(' ') : catalogNotice(route, accounts) : '';
      const describe = r => `${r.Provider || '프로바이더 미선택'} · ${r.Model || '모델 미선택'} · ${r.Effort || '추론 미선택'} · ${r.Tier || '표준'}`;
      card.querySelector('[data-role-compare]').textContent = conflict ? `최신: ${describe(roleDraft(current, id))} / 내 변경: ${describe(route)}` : '';
      card.querySelector('.role-actions').hidden = !draft;
      card.querySelector('[data-role-reapply]').hidden = !conflict;
      card.querySelector('[data-role-reapply]').disabled = !model.canMutate || !registered;
      card.querySelector('[data-role-save]').disabled = !model.canMutate || !registered || conflict || issues.length > 0 || !route.Provider;
      card.querySelector('[data-role-reset]').disabled = !model.canMutate;
    }
  };
}
