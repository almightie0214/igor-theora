import { t } from '../../app/language';
import { IconToggle, SmallLabelButton } from '../../parts/controls';
import { SelectionList } from '../../parts/surfaces';
import { chooseEffort, effortDisplay, toggleFast } from '../chat-models/model-calc';
import type { ModelChoice, ModelCatalog } from './types';
import type { ModelItem } from '../chat-models/types';

export function RolePicker({ label, models, value, onChange, optional = false }: {
  label: string; models: ModelCatalog; value: ModelChoice | null; onChange: (value: ModelChoice | null) => void; optional?: boolean;
}) {
  const choices = Object.entries(models).flatMap(([provider, entries]) => Array.isArray(entries)
    ? (entries as readonly ModelItem[]).map(model => ({ id: `${provider}:${model.id}`, label: `${provider}/${model.id}` })) : []);
  const effort = effortDisplay(models, value);
  return <div className="compare-role">
    <SelectionList label={label} items={[{ id: '', label: t('모델 선택') }, ...choices]} selectedKey={value ? `${value.provider}:${value.model}` : ''}
      onSelectionChange={key => {
        if (!key) { onChange(null); return; }
        const text = String(key), colon = text.indexOf(':');
        const choice = { provider: text.slice(0, colon) as ModelChoice['provider'], model: text.slice(colon + 1), effort: value?.effort || 'high' };
        const fast = effortDisplay(models, choice).fast;
        onChange({ ...choice, service_tier: fast ? value?.service_tier || '' : 'default' });
      }} />
    {value && <>
      {!!effort.levels.length && <SelectionList label={t('추론')}
        items={[...new Set([...effort.levels, value.effort || 'high'])].map(id => ({ id, label: id }))}
        selectedKey={value.effort || 'high'} onSelectionChange={key => onChange(chooseEffort(value, models, effort.levels.indexOf(String(key))))} />}
      {effort.note && <small>{value.effort} · {t(effort.note)}</small>}
      {effort.fast && <IconToggle label={t('빠른 모드')} icon="zap" isSelected={effort.fastOn}
        onChange={() => onChange(toggleFast(value, models))} />}
    </>}
    {optional && <SmallLabelButton onPress={() => onChange(null)}>{t('실행 설정 리뷰어 사용')}</SmallLabelButton>}
  </div>;
}
