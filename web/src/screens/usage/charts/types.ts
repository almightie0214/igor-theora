// /api/usage analysis response fragments; names is the screen's display-name projection.
export type UsageMeasure = {
  readonly recorded: number;
  readonly confirmed: number;
  readonly confirmed_n: number;
  readonly missing_n: number;
  readonly invalid_n: number;
};

export type UsageCoverage = {
  readonly total: number;
  readonly hit_n: number;
  readonly hit_m: number;
  readonly reuse_n: number;
  readonly reuse_m: number;
  readonly hit_reasons?: Readonly<Record<string, number>>;
  readonly reuse_reasons?: Readonly<Record<string, number>>;
};

export type UsageTokenKey = 'input' | 'uncached' | 'cached' | 'output' | 'write' | 'write_5m' | 'write_1h';
export type UsageTokens = Readonly<Record<UsageTokenKey, UsageMeasure>> & { readonly input_output?: UsageMeasure };

export type UsageAggregate = {
  readonly tokens: UsageTokens;
  readonly coverage: UsageCoverage;
  readonly hit: number | null;
  readonly reuse: number | null;
  readonly hit_input: number;
  readonly hit_cached: number;
  readonly reuse_sum: number;
};

export type UsageRow = UsageAggregate & { readonly key: string | null };
export type UsageSeriesPoint = UsageAggregate & { readonly at: string };

export type UsageQuotaWindow = {
  readonly label: string;
  readonly label_text?: string;
  readonly used_percent: number;
  readonly resets_at: string;
  readonly severity?: string;
};

export type UsageQuota = {
  readonly provider: string;
  readonly kind?: string;
  readonly plan?: string;
  readonly credits?: string | number | null;
  readonly credit_state?: string;
  readonly observed_at: string;
  readonly error?: string;
  readonly error_at?: string;
  readonly windows?: readonly UsageQuotaWindow[] | null;
};

export type UsageQuotaObservation = {
  readonly account_key: string;
  readonly at: string;
  readonly seq: number;
  readonly kind?: string;
  readonly windows?: readonly UsageQuotaWindow[] | null;
};

export type UsageRelationCycle = {
  readonly start: string | null;
  readonly end: string | null;
  readonly reason: string;
};

export type UsageRelationInterval = {
  readonly from: string;
  readonly to: string;
  readonly from_seq: number;
  readonly to_seq: number;
  readonly from_used: number;
  readonly to_used: number;
  readonly from_reset: string;
  readonly to_reset: string;
  readonly seconds: number;
  readonly delta: number | null;
  readonly reason: string;
  readonly ratio: number | null;
  readonly tokens: UsageTokens & { readonly input_output: UsageMeasure };
  readonly coverage: UsageCoverage;
};

export type UsageRelation = {
  readonly account_key: string;
  readonly label: string;
  readonly model_scope?: string;
  readonly cycle?: UsageRelationCycle;
  readonly intervals: readonly UsageRelationInterval[];
  readonly delta_sum: number;
  readonly tokens_sum: number;
  readonly interval_n: number;
  readonly interval_m: number;
  readonly ratio: number | null;
};

export type UsageProviderInfo = { readonly id: string; readonly name?: string };

export type UsageAnalysisData = {
  readonly available: boolean;
  readonly home_available: boolean;
  readonly partial?: boolean;
  readonly errors?: readonly { readonly source: string; readonly error: string }[];
  readonly from: string;
  readonly to: string;
  readonly zone: string;
  readonly as_of?: string;
  readonly by: string;
  readonly bucket?: string;
  readonly window_account?: string;
  readonly window_label?: string;
  readonly filters?: Readonly<Record<string, readonly (string | null)[]>>;
  readonly facets?: Readonly<Record<string, readonly { readonly value: string | null; readonly count: number }[]>>;
  readonly sources?: readonly {
    readonly id: string;
    readonly name: string;
    readonly prefix?: string;
    readonly current?: boolean;
    readonly as_of?: string;
    readonly error?: string;
  }[];
  readonly tasks?: Readonly<Record<string, { readonly seq: number; readonly title: string; readonly reserved?: boolean }>>;
  readonly goals?: Readonly<Record<string, { readonly seq: number; readonly title: string; readonly reserved?: boolean }>>;
  readonly names?: ReadonlyMap<string, string>;
  readonly total: UsageAggregate | null;
  readonly rows?: readonly UsageRow[];
  readonly series?: readonly UsageSeriesPoint[];
  readonly quotas?: readonly UsageQuota[] | null;
  readonly collected_since?: string | null;
  readonly observations?: readonly UsageQuotaObservation[];
  readonly relations?: readonly UsageRelation[];
};

export type UsageRateMetric = 'hit' | 'reuse';

export type UsageChartSelection =
  | { readonly kind: 'tokens'; readonly at: string }
  | { readonly kind: 'cache'; readonly at: string; readonly metric: UsageRateMetric }
  | { readonly kind: 'share'; readonly by: string; readonly key: string | null }
  | { readonly kind: 'quota'; readonly account: string; readonly label: string; readonly seq: number }
  | { readonly kind: 'relation'; readonly account: string; readonly label: string; readonly from_seq: number; readonly to_seq: number };

export type UsageResolvedSelection =
  | { readonly kind: 'series'; readonly key: Extract<UsageChartSelection, { kind: 'tokens' | 'cache' }>; readonly point: UsageSeriesPoint }
  | { readonly kind: 'share'; readonly key: Extract<UsageChartSelection, { kind: 'share' }>; readonly row: UsageRow; readonly name: string }
  | {
    readonly kind: 'quota';
    readonly key: Extract<UsageChartSelection, { kind: 'quota' }>;
    readonly relation: UsageRelation;
    readonly title: string;
    readonly modelScope: string;
    readonly observation: UsageQuotaObservation;
    readonly window: UsageQuotaWindow;
  }
  | {
    readonly kind: 'relation';
    readonly key: Extract<UsageChartSelection, { kind: 'relation' }>;
    readonly relation: UsageRelation;
    readonly title: string;
    readonly modelScope: string;
    readonly interval: UsageRelationInterval;
  };
