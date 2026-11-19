import { t } from '../../../app/language';
import { SmallLabelButton } from '../../../parts/controls';
import type { UsageAnalysisProps } from './props';
import { JudgeUsageSection } from './JudgeUsageSection';
import { UsageCharts } from './UsageCharts';
import { ExactTime } from './UsageReads';
import { UsageConditions, UsageDetailTable, UsageQuotas, UsageReadErrors, UsageSummary } from './UsageTables';
import './usage-charts.css';

// The screen owns queries, period navigation and refresh; rendering never fetches.
export function UsageAnalysis({ data, judge, onClearFilters, ...charts }: UsageAnalysisProps) {
  const available = data.available && Boolean(data.total);
  const count = available ? data.total!.coverage.total : 0;
  const filtered = Object.keys(data.filters ?? {}).length > 0;
  return <div className="usage-analysis"><p className="usage-subtext">{t('응답 기록 기준')} · <ExactTime at={data.as_of} /></p>
    <UsageConditions data={data} providers={charts.providers} /><UsageReadErrors data={data} />
    {!available ? <p role="alert">{t('사용량 자료를 읽지 못했습니다.')}</p> : count > 0 ? <UsageSummary data={data} />
      : <div className="usage-empty">{filtered ? t('조건에 맞는 기록이 없습니다.') : t('기록된 요청이 없습니다.')}
        {filtered && onClearFilters && <SmallLabelButton onPress={onClearFilters}>{t('필터 지우기')}</SmallLabelButton>}</div>}
    <UsageQuotas data={data} /><UsageCharts data={data} {...charts} />
    {available && count > 0 && <UsageDetailTable data={data} providers={charts.providers} />}
    {judge && <JudgeUsageSection judge={judge} />}
  </div>;
}
