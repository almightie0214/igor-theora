import { useState } from 'react';
import { Menu, MenuItem, MenuTrigger, Text } from 'react-aria-components';
import type { ScreenProps } from '../../app/route';
import { useNavigate } from '../../app/navigation';
import { taskHref } from '../../app/address';
import { t } from '../../app/language';
import { useProjectSelectionRevision } from '../../header/HeaderServices';
import { HeaderTools } from '../../header/HeaderTools';
import { Button, Icon, IconButton, Segments, TimeTag } from '../../parts/controls';
import { Callout, SurfacePopover } from '../../parts/surfaces';
import { LayoutFocus, layoutTarget } from '../../shell/LayoutFocus';
import { focusVisible } from '../../shell/ScreenRegion';
import { useMedia } from '../../shell/environment';
import { relative } from '../detail/labels';
import { HistoryTable } from './HistoryTable';
import { FinishedGoals } from './FinishedGoals';
import { partialMessage, useHistoryClock, useHistoryPage } from './query';
import { defaultOrder, nextOrder } from './types';
import type { DonePage, Order } from './types';
import './history.css';

function HistoryViewTools({ view, onChange }: { view: string; onChange: (view: string) => void }) {
  const phone = useMedia('(width < 760px)'), [open, setOpen] = useState(false);
  const views = [{ id: 'goals', label: t('Goal별'), icon: 'layers' }, { id: 'tasks', label: t('Task별'), icon: 'list' }] as const;
  const active = views.find(item => item.id === view) ?? views[0];
  return <HeaderTools><LayoutFocus mode={`${phone}:${open}`} resolve={(_saved, root) =>
    layoutTarget(root, 'history-view')?.querySelector<HTMLElement>('input:checked') ?? layoutTarget(root, 'history-view')}>
    <div hidden={phone || open} className="header-wide-tools" data-layout-focus="history-view">
      <Segments label={t('작업 이력 보기')} value={view} onChange={onChange} items={views} />
    </div>
    <MenuTrigger isOpen={open} onOpenChange={setOpen}>
      <IconButton icon={active.icon} hidden={!phone && !open}
        onFocus={event => {
          if (!phone && !open) focusVisible(event.currentTarget.parentElement?.querySelector<HTMLInputElement>('input:checked'));
        }}
        label={`${t('작업 이력 보기')} · ${active.label}`} data-layout-focus="history-view" />
      <SurfacePopover><Menu aria-label={t('작업 이력 보기')} aria-labelledby="" className="surface-menu"
        selectionMode="single" selectedKeys={[view]} onAction={key => onChange(String(key))}>
        {views.map(item => <MenuItem key={item.id} id={item.id} textValue={item.label} className="surface-item">
          {({ isSelected }) => <><span className="surface-check">{isSelected && <Icon name="check" />}</span><Text slot="label">{item.label}</Text></>}
        </MenuItem>)}
      </Menu></SurfacePopover>
    </MenuTrigger>
  </LayoutFocus></HeaderTools>;
}

function Pager({ data, onPage }: { data: DonePage; onPage: (page: number) => void }) {
  const count = data.view === 'goals' ? data.groups.length : data.rows.length;
  const first = count ? (data.page - 1) * 50 + 1 : 0;
  return <div className="history-pager">
    <Button size="small" isDisabled={data.page <= 1} onPress={() => onPage(data.page - 1)}>{t('이전')}</Button>
    <span>{first}–{count ? first + count - 1 : 0} / {data.total} {data.view === 'goals' ? 'Goal' : 'Task'}</span>
    <Button size="small" isDisabled={data.page * 50 >= data.total} onPress={() => onPage(data.page + 1)}>{t('다음')}</Button>
  </div>;
}
function Feedback({ page, partial, now }: { page: ReturnType<typeof useHistoryPage>; partial: string; now: number }) {
  const { data, error, pending, confirmedAt, retry } = page;
  const failure = error || partial;
  return <>
    {failure && <Callout kind="error"><span>{failure}</span> <Button size="small" onPress={retry}>{t('다시 시도')}</Button></Callout>}
    {error && data && confirmedAt && <TimeTag at={confirmedAt} now={now} text={t('마지막 확인 {0}', relative(confirmedAt, now))} />}
    {pending && <div role="status" aria-label={t('불러오는 중…')}>{data ? <Icon name="spinner" /> : t('불러오는 중…')}</div>}
  </>;
}
export function HistoryScreen({ address }: ScreenProps) {
  const navigate = useNavigate(), scope = useProjectSelectionRevision();
  const [epoch, setEpoch] = useState(scope);
  const [order, setOrder] = useState<Order>();
  const [selected, setSelected] = useState<ReadonlyMap<string, string>>(() => new Map());
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(() => new Set());
  if (epoch !== scope) { setEpoch(scope); setOrder(undefined); setSelected(new Map()); }
  const page = useHistoryPage(address, order, selected);
  const { data } = page;
  const now = useHistoryClock(page.visible);
  const changeQuery = (change: (params: URLSearchParams) => void) => {
    const url = new URL(address.url);
    change(url.searchParams);
    navigate(url.pathname + url.search);
  };
  const resetPage = () => { if (address.page !== 1) changeQuery(params => params.delete('page')); };
  const clear = () => {
    setSelected(new Map());
    changeQuery(params => { params.delete('q'); params.delete('page'); });
  };
  const effective = order ?? defaultOrder;
  const partial = partialMessage(data);
  const filtered = !!address.search || selected.size > 0;
  const empty = <div className="history-empty">
    {partial || (filtered ? t('일치하는 Task가 없습니다.') : t('완료한 Task가 없습니다.'))}
    {filtered && <Button size="small" onPress={clear}>{t('필터 지우기')}</Button>}
  </div>;
  return <main className="history-screen">
    <h1 className="history-sr-only">{t('작업 이력')}</h1>
    <HistoryViewTools view={address.doneView}
      onChange={view => changeQuery(params => { params.set('view', view); params.delete('page'); })} />
    <Feedback page={page} partial={partial} now={now} />
    {data && <>
      <HistoryTable data={data} grouped={data.view === 'goals'} sort={{ column: effective.sort, direction: effective.dir === 'asc' ? 'ascending' : 'descending' }}
        onSort={field => { setOrder(current => nextOrder(current, field)); resetPage(); }}
        selected={selected} onFilter={values => { setSelected(values); resetPage(); }} expanded={expanded}
        onToggle={key => setExpanded(current => {
          const next = new Set(current);
          if (next.has(key)) next.delete(key); else next.add(key);
          return next;
        })} onOpen={task => navigate(taskHref(`${task.goal}/${task.id}`, task.project, 'done', address.query))} now={now} empty={empty} />
      <Pager data={data} onPage={page => changeQuery(params => params.set('page', String(page)))} />
    </>}
    <FinishedGoals address={address} projects={data?.projects ?? []} now={now} />
  </main>;
}
