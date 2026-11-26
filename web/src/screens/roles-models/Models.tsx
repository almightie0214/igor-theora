import { useState } from 'react';
import { t } from '../../app/language';
import { Checkbox, Icon, IconButton, SmallLabelButton, TextInput } from '../../parts/controls';
import { DataTable } from '../../parts/table';
import type { TableColumn, TableGroup } from '../../parts/table';
import { Section, SaveState } from '../settings/fields';
import { useSettings } from '../settings/contract';
import type { SettingsController } from '../settings/SettingsController';
import type { SaveEntry } from '../settings/types';
import { useModels, useRoleSettings } from './settings';
import { ability, applyModels, findModel, itemsOf, modelPayload, splitKey, users } from './model';
import type { Catalog, Item, RoleSettings } from './model';
import { ModelEditor } from './ModelEditor';
import { Read } from './reading';
import { effortDisplay } from '../chat-models/model-calc';

type ModelRow = { key: string; item: Item; checked: boolean; used: string };
type ModelPayload = ReturnType<typeof modelPayload>;
export type BoundForm = { id: string; generation: number };
export function buildPatchedModels(current: RoleSettings, shown: readonly string[] | undefined, key?: string, patch?: Partial<Item>) {
  let saved = current.models ?? {};
  const selected = [...(shown ?? current.models_shown ?? [])];
  if (key && patch) {
    const { provider, model: id } = splitKey(key);
    saved = { ...saved, [provider]: [...itemsOf(saved, provider).filter(item => item.id !== id), { ...findModel(saved, key), id, ...patch }] } as Catalog;
    if (!selected.includes(key)) selected.push(key);
  }
  return { saved, selected };
}
function inheritedBoundForms(controller: SettingsController, previous: SaveEntry | undefined, bind?: BoundForm) {
  const inherited = controller.isProjected('models') && previous?.boundForms
    ? Object.fromEntries(Object.entries(previous.boundForms)
      .filter(([formId, gen]) => controller.form(formId)?.generation === gen))
    : {};
  return bind ? { ...inherited, [bind.id]: bind.generation } : inherited;
}
function sameModelPayload(next: ModelPayload, base: ModelPayload) {
  const nextShown = new Set(next.shown), baseShown = new Set(base.shown);
  if (nextShown.size !== baseShown.size) return false;
  for (const key of nextShown) {
    if (!baseShown.has(key) || JSON.stringify(next.capabilities[key]) !== JSON.stringify(base.capabilities[key])) return false;
  }
  return true;
}
export function useModelSave() {
  const { controller } = useSettings(), settings = useRoleSettings(), { live } = useModels();
  return (shown: readonly string[] | undefined, key?: string, patch?: Partial<Item>, bind?: BoundForm) => {
    const current = (controller.getSnapshot().data as RoleSettings | null) ?? settings;
    const { saved, selected } = buildPatchedModels(current, shown, key, patch);
    const previous = controller.getSnapshot().saves.get('models');
    const boundForms = inheritedBoundForms(controller, previous, bind);
    const payload = modelPayload(live, saved, selected);
    const raw = (controller.savedData() as RoleSettings | null) ?? settings;
    const rawPayload = modelPayload(live, raw.models ?? {}, raw.models_shown ?? []);
    if (!controller.isSending('models') && sameModelPayload(payload, rawPayload)) {
      if (controller.isProjected('models')) controller.cancelPending('models');
      for (const [formId, gen] of Object.entries(boundForms)) controller.clearForm(formId, gen);
      return;
    }
    controller.schedule('models', {
      path: '/settings/models', revision: true, revertOnError: true, payload, apply: applyModels,
      ...(Object.keys(boundForms).length ? { boundForms } : {}),
    });
  };
}
function WindowCell({ row, part, expanded }: { row: ModelRow; part: 'window' | 'efforts'; expanded: boolean }) {
  const settings = useRoleSettings(), { live } = useModels();
  const value = ability(live, settings.models ?? {}, row.key);
  const editable = part === 'window' ? value.windowPart : value.effortPart;
  const configured = part === 'window' ? value.windowConfigured : value.effortsConfigured;
  const text = part === 'window' ? value.context_tokens > 0 ? value.context_tokens.toLocaleString() : '—'
    : value.reasoning_efforts === null ? t('미확인') : !value.reasoning_efforts.length ? t('미지원') : value.reasoning_efforts.join(' · ');
  return <div className="model-capability"><Read text={text} />{configured && <small className="model-configured">{t('설정값')}</small>}
    {row.checked && editable && <ModelEditor modelKey={row.key} part={part} expanded={expanded} />}</div>;
}
export function Models() {
  const settings = useRoleSettings(), { live, providers, busy, newKeys, refresh } = useModels(), save = useModelSave();
  const [open, setOpen] = useState(false), [search, setSearch] = useState(''), [usedOnly, setUsedOnly] = useState(true);
  const shown = settings.models_shown ?? [], roles = settings.roles ?? {};
  const columns: TableColumn<ModelRow>[] = [
    { id: 'shown', label: t('사용'), minWidth: 60, render: row => <Checkbox aria-label={row.key} className="model-checkbox" isSelected={row.checked} isDisabled={!!row.used}
      onChange={on => save(on ? [...shown, row.key] : shown.filter(key => key !== row.key))} /> },
    { id: 'model', label: t('모델'), minWidth: 180, rowHeader: true, sortValue: row => row.item.id, render: row => <div className="model-name"><Read text={row.item.id} />
      {newKeys.has(row.key) && <small>{t('새 모델')}</small>}{row.used && <small>{t('사용 중')}</small>}</div> },
    { id: 'window', label: t('창'), minWidth: 140, sortValue: row => ability(live, settings.models ?? {}, row.key).context_tokens, render: row => <WindowCell row={row} part="window" expanded={open} /> },
    { id: 'efforts', label: t('지원 강도'), minWidth: 240, render: row => <WindowCell row={row} part="efforts" expanded={open} /> },
    { id: 'fast', label: 'Fast', minWidth: 60, render: row => effortDisplay({ [row.key.slice(0, row.key.indexOf(':'))]: [{ id: row.item.id, ...ability(live, settings.models ?? {}, row.key) }] }, splitKey(row.key)).fast ? <Icon name="zap" /> : '—' },
    { id: 'roles', label: t('역할'), minWidth: 180, sortValue: row => row.used, render: row => <Read text={row.used} /> },
  ];
  const groups: TableGroup<ModelRow>[] = providers.filter(provider => provider.connected).flatMap(provider => {
    const list = itemsOf(live, provider.id), status = live.status?.[provider.id];
    const rows = list.map(item => {
      const key = `${provider.id}:${item.id}`, used = users(roles, key);
      return { id: key, textValue: item.id, value: { key, item, checked: shown.includes(key) || !!used, used } };
    }).filter(row => (!usedOnly || row.value.checked) && row.id.toLowerCase().includes(search.trim().toLowerCase()));
    if (search.trim() && !rows.length) return [];
    const note = !status ? t('목록 받는 중…') : !status.ok ? t('목록을 받지 못함 · 설정값만') : !list.length ? t('이 provider의 모델 없음') : '';
    return [{ type: 'group', id: provider.id, label: provider.name, count: list.filter(item => shown.includes(`${provider.id}:${item.id}`) || users(roles, `${provider.id}:${item.id}`)).length,
      actions: <>{note && <Read text={[note, status?.error].filter(Boolean).join(' · ')} />}<span>/ {list.length}</span></>, rows }];
  });
  return <Section id="models-card" title={t('사용 모델')} actions={<><IconButton icon="down" label={open ? t('사용 모델 접기') : t('사용 모델 펼치기')} aria-expanded={open} onPress={() => setOpen(!open)} /><SaveState id="models" /></>}>
    <div hidden={!open}>
      <p>{t('역할에서 선택할 모델을 고릅니다. 이미 사용 중인 모델은 목록에 남습니다. provider가 주지 않은 창·강도는 칸을 눌러 지정합니다.')}</p>
      <div className="models-tools"><TextInput label={t('모델 찾기')} type="search" value={search} onChange={setSearch} />
        <SmallLabelButton aria-pressed={usedOnly} onPress={() => setUsedOnly(!usedOnly)}>{t('쓰는 모델만')}</SmallLabelButton>
        <SmallLabelButton isBusy={busy} onPress={refresh}>{busy ? t('갱신 중…') : t('새 모델 갱신')}</SmallLabelButton></div>
      <DataTable label={t('사용 모델')} columns={columns} widthKey="models" room="model" saved={['model', 'window', 'efforts', 'roles']} items={groups}
        emptyState={t('일치하는 모델 없음')} />
      {groups.length > 0 && !groups.some(group => group.rows.length) && <p>{t('일치하는 모델 없음')}</p>}
    </div>
  </Section>;
}
