import { t } from '../../app/language';
import { useDataSelector } from '../../data';
import { TimeTag } from '../../parts/controls';
import { relative } from '../detail/labels';
import { useHistoryClock } from '../history/query';

export function LastChecked({ at }: { at: string }) {
  const visible = useDataSelector(state => state.visible);
  const now = useHistoryClock(visible);
  return <TimeTag at={at} now={now} text={t('마지막 확인 {0}', relative(at, now))} />;
}
