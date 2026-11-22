import { t } from '../../../app/language';
import { FilterPopover } from '../../../parts/surfaces';
import { statusName } from '../../../shell/names';
import { statuses } from './model';

export function StatusFilter({ counts, selected, onChange }: {
  counts: ReadonlyMap<string, number>; selected: ReadonlySet<string>; onChange: (next: Set<string>) => void;
}) {
  const options = statuses.map(status => ({ id: status, label: statusName(status), count: counts.get(status) ?? 0 }));
  return <FilterPopover label={t('상태')} options={options} selected={selected} onChange={onChange} searchable={false} />;
}
