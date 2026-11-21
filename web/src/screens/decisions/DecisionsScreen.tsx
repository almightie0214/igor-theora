import { useContext, useState } from 'react';
import { t } from '../../app/language';
import { CurrentProjectContext, useNavigate } from '../../app/navigation';
import type { ScreenProps } from '../../app/route';
import { useProjectSelectionRevision } from '../../header/HeaderServices';
import { Icon, SmallLabelButton } from '../../parts/controls';
import { Callout, SelectionList, SourceBox } from '../../parts/surfaces';
import { stamp } from '../detail/labels';
import { useMinuteClock } from './clock';
import { DecisionTable } from './DecisionTable';
import {
  decisionRowHref, decisionTotalPages, decisionVerdictLabel,
  goalFilterOptions, nextDecisionSort,
} from './model';
import { VERDICT_FILTER_OPTIONS } from './types';
import type { DecisionSortOrder } from './types';
import { useDecisionList } from './useDecisionList';
import './decisions.css';

function DecisionListError({ error }: { error: string }) {
  if (!error) return null;
  return <Callout kind="error">
    <div>{t('결정을 불러오지 못했습니다.')}</div>
    <details className="decision-error-details">
      <summary>{t('원문')}</summary>
      <SourceBox text={error} />
    </details>
  </Callout>;
}

function DecisionFilters({
  goals, goal, verdict, filtered, busy, at,
  onGoalChange, onVerdictChange, onClear, onRefresh,
}: {
  goals: readonly string[]; goal: string; verdict: string; filtered: boolean;
  busy: boolean; at: string;
  onGoalChange: (value: string) => void;
  onVerdictChange: (value: string) => void;
  onClear: () => void;
  onRefresh: () => void;
}) {
  const goalItems = [
    { id: '', label: t('모든 Goal') },
    ...goalFilterOptions(goals, goal).map(item => ({ id: item, label: item })),
  ];
  const verdictItems = [
    { id: '', label: t('모든 판정') },
    ...VERDICT_FILTER_OPTIONS.map(value => ({ id: value, label: decisionVerdictLabel(value) })),
  ];
  return <div className="decision-tools">
    <SelectionList
      label={t('결정 Goal 필터')}
      items={goalItems}
      selectedKey={goal}
      onSelectionChange={key => onGoalChange(String(key ?? ''))}
    />
    <SelectionList
      label={t('결정 판정 필터')}
      items={verdictItems}
      selectedKey={verdict}
      onSelectionChange={key => onVerdictChange(String(key ?? ''))}
    />
    {filtered && <SmallLabelButton onPress={onClear}>{t('필터 지우기')}</SmallLabelButton>}
    <SmallLabelButton onPress={onRefresh}>{t('결정 다시 읽기')}</SmallLabelButton>
    <span role="status" className="decision-status-text">
      {busy && <Icon name="spinner" label={t('결정 불러오는 중…')} className="control-spin" />}
      {at ? t('마지막 확인 {0}', stamp(at)) : ''}
    </span>
  </div>;
}

function DecisionPager({ page, total, onPage }: {
  page: number; total: number; onPage: (next: number) => void;
}) {
  const pages = decisionTotalPages(total);
  return <div className="decision-tools decision-pager">
    <SmallLabelButton isDisabled={page <= 1} onPress={() => onPage(page - 1)}>
      {t('이전')}
    </SmallLabelButton>
    <span>{t('{0} / {1} 페이지', page, pages)} · {t('결정 {0}개', total)}</span>
    <SmallLabelButton isDisabled={page >= pages} onPress={() => onPage(page + 1)}>
      {t('다음')}
    </SmallLabelButton>
  </div>;
}

function DecisionsContent({ address, project }: ScreenProps & { project: string }) {
  const navigate = useNavigate();
  const revision = useProjectSelectionRevision();
  const [consumed, setConsumed] = useState(revision);
  const [goal, setGoal] = useState('');
  const [verdict, setVerdict] = useState('');
  const [order, setOrder] = useState<DecisionSortOrder | undefined>(undefined);

  if (consumed !== revision) {
    setConsumed(revision);
    setGoal('');
    setVerdict('');
    setOrder(undefined);
  }

  const { state, visible, settled, refresh } = useDecisionList({
    project, search: address.search, page: address.page, goal, verdict,
  });
  const now = useMinuteClock(visible);

  const changeQuery = (update: (params: URLSearchParams) => void) => {
    const url = new URL(address.url);
    update(url.searchParams);
    navigate(url.pathname + url.search);
  };
  const resetPage = () => {
    if (address.page !== 1) changeQuery(params => params.delete('page'));
  };
  const clearFilters = () => {
    setGoal('');
    setVerdict('');
    changeQuery(params => {
      params.delete('q');
      params.delete('page');
    });
  };
  const goToPage = (next: number) => {
    changeQuery(params => {
      if (next <= 1) params.delete('page');
      else params.set('page', String(next));
    });
  };

  const filtered = Boolean(address.search || goal || verdict);
  const filteredEmpty = filtered && state.rows !== null && state.rows.length === 0;
  const empty = state.rows !== null ? (
    <div className="decision-table-empty">
      <span>{filtered ? t('일치하는 결정이 없습니다.') : t('결정 기록이 없습니다.')}</span>
      {filteredEmpty && <SmallLabelButton onPress={clearFilters}>{t('필터 지우기')}</SmallLabelButton>}
    </div>
  ) : state.error ? null : (
    <div className="decision-table-empty">{t('결정 불러오는 중…')}</div>
  );

  return <main className="decisions-screen">
    <h1 className="decisions-sr-only">{t('결정')}</h1>
    <DecisionFilters
      goals={state.goals} goal={goal} verdict={verdict} filtered={filtered && !filteredEmpty}
      busy={state.busy} at={state.at}
      onGoalChange={value => { setGoal(value); resetPage(); }}
      onVerdictChange={value => { setVerdict(value); resetPage(); }}
      onClear={clearFilters} onRefresh={refresh}
    />
    <DecisionListError error={state.error} />
    <p className="decision-list-note">{t('정렬은 현재 페이지 안에만 적용됩니다.')}</p>
    <DecisionTable
      rows={state.rows ?? []}
      settled={settled}
      order={order}
      onSort={field => setOrder(current => nextDecisionSort(current, field))}
      onOpen={row => navigate(decisionRowHref(row, project, { search: address.search, page: address.page }))}
      now={now}
      empty={empty}
    />
    <DecisionPager page={address.page} total={state.total} onPage={goToPage} />
  </main>;
}

export function DecisionsScreen({ address }: ScreenProps) {
  const currentProject = useContext(CurrentProjectContext);
  const project = address.project || currentProject;
  return <DecisionsContent key={project} address={address} project={project} />;
}
