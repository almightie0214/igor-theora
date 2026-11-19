import type { UsageAnalysisData, UsageChartSelection, UsageProviderInfo, UsageRateMetric } from './types';

export type JudgePeriodUsage = { readonly requests: number; readonly input: number; readonly output: number; readonly cost: string };
export type JudgeUsage = {
  readonly name: string; readonly status: string; readonly url?: string;
  readonly pc_month_cost?: string | null; readonly cap?: string | null; readonly percent?: number | null;
  readonly today: JudgePeriodUsage; readonly month: JudgePeriodUsage; readonly all: JudgePeriodUsage;
};
export type UsageChartView = { readonly selected?: UsageChartSelection | null; readonly hiddenRates?: readonly UsageRateMetric[] };
export type UsageChartsProps = {
  readonly data: UsageAnalysisData; readonly view?: UsageChartView;
  readonly providers?: readonly UsageProviderInfo[];
  readonly onSelect?: (selection: UsageChartSelection) => void;
  readonly onToggleRate?: (metric: UsageRateMetric) => void;
};
export type UsageAnalysisProps = UsageChartsProps & { readonly judge?: JudgeUsage | null; readonly onClearFilters?: () => void };
