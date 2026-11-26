import { Header, Label, ListBox, ListBoxItem, ListBoxSection, Select, SelectValue, Text } from 'react-aria-components';
import { t } from '../../app/language';
import { Button, Icon, IconToggle, SmallLabelButton } from '../../parts/controls';
import { SelectionList, SurfacePopover } from '../../parts/surfaces';
import { providerName } from '../../shell/names';
import { chooseEffort, effortDisplay, toggleFast } from '../chat-models/model-calc';
import type { ModelChoice, ModelCatalog } from './types';
import type { ModelItem } from '../chat-models/types';

export type CompareProvider = { readonly id: string; readonly name?: string; readonly connected?: boolean };

function modelGroups(models: ModelCatalog, providers: readonly CompareProvider[]) {
  const byProvider = models as Readonly<Record<string, unknown>>;
  return providers.filter(provider => provider.connected).flatMap(provider => {
    const raw = Object.hasOwn(byProvider, provider.id) ? byProvider[provider.id] : null;
    const items = Array.isArray(raw) ? [...raw as readonly ModelItem[]].sort((a, b) => a.id.localeCompare(b.id)) : [];
    return items.length ? [{ id: provider.id, name: providerName(provider.id, providers), items }] : [];
  });
}

export function RolePicker({ label, models, providers, value, onChange, optional = false }: {
  label: string; models: ModelCatalog; providers: readonly CompareProvider[];
  value: ModelChoice | null; onChange: (value: ModelChoice | null) => void; optional?: boolean;
}) {
  const groups = modelGroups(models, providers);
  const effort = effortDisplay(models, value);
  return <div className="compare-role">
    <Select className="surface-select" selectedKey={value ? `${value.provider}:${value.model}` : ''}
      onSelectionChange={key => {
        if (!key) { onChange(null); return; }
        const text = String(key), colon = text.indexOf(':');
        const choice = { provider: text.slice(0, colon) as ModelChoice['provider'], model: text.slice(colon + 1), effort: value?.effort || 'high' };
        const fast = effortDisplay(models, choice).fast;
        onChange({ ...choice, service_tier: fast ? value?.service_tier || '' : 'default' });
      }}>
      <Label>{label}</Label>
      <Button><SelectValue>{value ? `${value.provider}/${value.model}` : t('모델 선택')}</SelectValue><Icon name="down" /></Button>
      <SurfacePopover>
        <ListBox className="surface-menu">
          <ListBoxItem id="" textValue={t('모델 선택')} className="surface-item">
            {({ isSelected }) => <><span className="surface-check">{isSelected && <Icon name="check" />}</span>
              <Text slot="label" className="surface-label">{t('모델 선택')}</Text></>}
          </ListBoxItem>
          {groups.map(group => <ListBoxSection key={group.id} id={group.id}>
            <Header className="surface-section-head">{group.name}</Header>
            {group.items.map(model => <ListBoxItem key={model.id} id={`${group.id}:${model.id}`} textValue={model.id} className="surface-item">
              {({ isSelected }) => <><span className="surface-check">{isSelected && <Icon name="check" />}</span>
                <Text slot="label" className="surface-label">{model.id}</Text></>}
            </ListBoxItem>)}
          </ListBoxSection>)}
        </ListBox>
      </SurfacePopover>
    </Select>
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
