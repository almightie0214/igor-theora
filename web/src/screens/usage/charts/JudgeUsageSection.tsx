import { t } from '../../../app/language';
import { DataTable } from '../../../parts/table';
import type { TableColumn } from '../../../parts/table';
import { usageNumber } from './format';
import { formatNodes } from './UsageReads';
import type { JudgePeriodUsage, JudgeUsage } from './props';

type JudgeRow = JudgePeriodUsage & { readonly label: string };
export function judgeBudget(judge: JudgeUsage) {
  const cap = judge.cap ? ` / ${judge.cap} · ${judge.percent == null ? t('미확인') : `${judge.percent}%`}` : '';
  return t('PC 전체 · 이번 달 (UTC) {0} (추정)', judge.pc_month_cost ?? t('미확인')) + cap;
}
export function JudgeUsageSection({ judge }: { readonly judge: JudgeUsage }) {
  const columns: TableColumn<JudgeRow>[] = [
    { id: 'period', label: t('기간'), minWidth: 160, width: 160, rowHeader: true, kind: 'title', sortValue: row => row.label, render: row => row.label },
    ...(['requests', 'input', 'output'] as const).map((key): TableColumn<JudgeRow> => ({
      id: key, label: { requests: t('요청'), input: t('입력'), output: t('출력') }[key], minWidth: 64, width: 64, kind: 'number',
      sortValue: row => row[key], render: row => usageNumber(row[key]),
    })),
    { id: 'cost', label: t('비용 (추정)'), minWidth: 64, width: 64, kind: 'number', sortValue: row => Number(row.cost.replace(/^\$/, '')), render: row => row.cost },
  ];
  const labels = { today: t('오늘 (UTC)'), month: t('이번 달 (UTC)'), all: t('전체') };
  const items = (['today', 'month', 'all'] as const).map(id => ({ id, textValue: labels[id], value: { ...judge[id], label: labels[id] } }));
  const url = /^https?:\/\//i.test(judge.url ?? '') ? judge.url : '';
  return <section className="usage-jev"><p className="usage-subtext">{t('선택 조건은 Jev에 적용되지 않습니다. 시작 프로젝트의 UTC 오늘·이번 달·전체입니다.')}</p>
    <h3>{judge.name}</h3><p>{t('프로젝트 감사 사용량')}</p>
    <DataTable label={t('Jev 사용량')} widthKey="jev-usage" memory="page" room="period"
      saved={['requests', 'input', 'output', 'cost']} columns={columns} items={items} />
    <small>{url && <>{judgeBudget(judge)} · </>}{t(judge.status)}{url && <> · {formatNodes(t('잔액은 {0}에서 확인', '{0}'),
      <a href={url} target="_blank" rel="noopener noreferrer">{t('TypeSafe 콘솔')}</a>)}</>}</small>
  </section>;
}
