import { useContext, useState } from 'react';
import type { Address } from '../../app/address';
import { CurrentProjectContext, useAddress, useNavigate } from '../../app/navigation';
import { t } from '../../app/language';
import { ReloadActivity } from '../../header/ReloadBoundary';
import { useMedia } from '../../shell/environment';
import { useDataSelector } from '../../data';
import { Callout } from '../../parts/surfaces';
import { WorkspaceDetail } from '../detail/WorkspaceDetail';
import { listReturnHref } from '../detail/navigation';
import { ChatPane } from './ChatPane';
import { useGoalTasks } from '../chat/useGoalTasks';
import { DraftPane } from './DraftPane';
import { GoalList, displayedItems } from './GoalList';
import { GoalImport } from './GoalImport';
import { ProgressPane } from './ProgressPane';
import { ResponsivePanes } from './ResponsivePanes';
import { WorkspaceLayout } from './WorkspaceLayout';
import { useChatDetail } from './details';
import { href, useSelection } from './navigation';
import type { Pane, Target } from './navigation';
import { useWorkspaceList, useWorkspaceSummarySelector } from './summary';
import { targetKey } from './types';
import type { ChatSummary, WorkspaceItem } from './types';
import './workspace.css';

const emptyItems: readonly WorkspaceItem[] = [];

export function WorkspaceScreen({ address: supplied }: { address?: Address }) {
  const browser = useAddress(), address = supplied ?? browser;
  return <main className="workspace-screen" aria-label={t('Goal 작업 공간')}><WorkspaceContent address={address} /></main>;
}
function foreignProjectScope(address: Address): string | undefined {
  if (!address.project) return undefined;
  if (address.source && address.source !== address.project) return address.source;
  if (address.chatId || address.goal || address.path?.startsWith('/goal/')) return '';
  return undefined;
}
function useWorkspace(address: Address) {
  const currentProject = useContext(CurrentProjectContext);
  const model = useWorkspaceList(address.project);
  const foreignProject = foreignProjectScope(address);
  const extraItems = useWorkspaceSummarySelector(summary => {
    if (foreignProject === undefined) return emptyItems;
    return summary.items.filter(item => item.target.project !== address.project
      && (!foreignProject || item.target.project === foreignProject));
  });
  // The list filter never limits the identity of an explicitly addressed target.
  const identities = extraItems.length
    ? [...model.items, ...extraItems.filter(item => !model.items.some(own => own.key === item.key))]
    : model.items;
  const selection = useSelection(identities, displayedItems(model), address, model.chats.data?.chats);
  // A chat's owning Goal is established by the initial shared identity read.
  // Do not start a speculative chat area that would immediately become a second Goal owner.
  const [identityReady, setIdentityReady] = useState(false);
  const settled = !!model.chats.data || model.chats.phase === 'error';
  if (!identityReady && settled) setIdentityReady(true);
  const resolvingChat = selection.target?.kind === 'chat' && !identityReady && !settled;
  return { currentProject, model, selection, identities, resolvingChat, chats: model.chats.data?.chats };
}
function Notices({ item }: { item?: WorkspaceItem }) {
  return <section className="workspace-pane-body" aria-label={t('받은편지함')}>
    {item?.notices.map(notice => <section key={notice.key}>
      <h2 data-user>{notice.title}</h2><p data-user>{String(notice.text ?? '')}</p>
    </section>)}
    <a href="/inbox">{t('받은편지함')}</a>
  </section>;
}
type AreaEntry = { key: string; target: Target; address: Address };
function WorkspaceContent({ address }: { address: Address }) {
  const { currentProject, model, selection, identities, resolvingChat, chats } = useWorkspace(address);
  const target = resolvingChat ? undefined : selection.target, key = target ? target.kind === 'new' ? `new:${target.project}` : targetKey(target) : '';
  const [entries, setEntries] = useState<AreaEntry[]>([]);
  const current = entries.find(entry => entry.key === key);
  if (target && current?.address.url.href !== address.url.href) {
    setEntries([...entries.filter(entry => entry.key !== key), { key, target, address }]);
  }
  return <WorkspaceLayout listVisible={selection.listVisible} onBack={selection.back} list={<>
    {!model.attentionComplete && <Callout kind="warning">{t('일부 자료 미확인')} {model.chats.error}</Callout>}
    <GoalList model={model} current={key} select={item => selection.select(item.target)}
      importCard={<GoalImport project={selection.project || currentProject} />}
      create={() => selection.select({ kind: 'new', project: selection.project || currentProject })} />
  </>}>
    {resolvingChat && <p role="status">{t('불러오는 중…')}</p>}
    {entries.map(entry => <ReloadActivity key={entry.key} mode={entry.key === key ? 'visible' : 'hidden'}>
      <WorkspaceArea target={entry.target} address={entry.key === key ? address : entry.address}
        current={entry.key === key} listVisible={selection.listVisible}
        item={identities.find(item => item.key === entry.key)} chats={chats} />
    </ReloadActivity>)}
  </WorkspaceLayout>;
}
/** Target state outlives addresses: root, Goal, linked chat and Task share this area. */
type AreaProps = { target: Target; address: Address; current: boolean; listVisible: boolean; item?: WorkspaceItem; chats?: readonly ChatSummary[] };
function useAreaActivity({ address, current, listVisible }: AreaProps) {
  const documentVisible = useDataSelector(state => state.visible);
  const initialPane = address.path?.startsWith('/design') ? 'chat' : 'progress';
  const [tab, setTab] = useState<{ url: string; pane: Pane }>({ url: address.url.href, pane: initialPane });
  const pane = tab.url === address.url.href ? tab.pane : initialPane;
  const selectPane = (pane: Pane) => setTab({ url: address.url.href, pane });
  const wide = useMedia('(width >= 1100px)'), phone = useMedia('(width < 760px)');
  const displayed = current && !(phone && listVisible), demand = displayed && documentVisible;
  const progressDisplayed = displayed && (wide || pane === 'progress');
  return { pane, selectPane, demand, progressDisplayed, chatDemand: demand && (wide || pane === 'chat') };
}
function areaChat(target: Target, chats: readonly ChatSummary[] = []) {
  return chats.find(chat => chat.project === target.project && (target.kind === 'chat' ? chat.id === target.chat
    : target.kind === 'goal' && chat.goal === target.goal));
}
function useAreaModel(props: AreaProps) {
  const { target, item } = props, activity = useAreaActivity(props);
  const goalTasks = useGoalTasks(target, activity.demand);
  const summary = item?.chat ?? areaChat(target, props.chats);
  const chatId = target.kind === 'chat' ? target.chat : summary?.id;
  const detail = useChatDetail(target.project, chatId, activity.demand && !!target.project);
  return { ...activity, goalTasks, detail, attention: !!item?.reasons.length, chat: detail.data?.chat ?? summary };
}
function WorkspaceArea(props: AreaProps) {
  const { target, address, item } = props, navigate = useNavigate();
  const { pane, selectPane, progressDisplayed, chatDemand, goalTasks, detail, attention, chat } = useAreaModel(props);
  const close = () => {
    const from = address.query.get('from');
    navigate(from === 'tasks' || from === 'done' || from === 'decisions'
      ? listReturnHref(address) : href(target, address.project));
  };
  const progress = target.kind === 'goal'
    ? <WorkspaceDetail address={address} visible={progressDisplayed} onClose={close}>
      {lifecycle => <ProgressPane target={target} item={item} detail={detail.data} goalTasks={goalTasks!}
        active={lifecycle.progressDemand} onChat={() => selectPane('chat')} />}
    </WorkspaceDetail>
    : target.kind === 'notice' ? <Notices item={item} /> : <DraftPane target={target} detail={detail} />;
  return <ResponsivePanes pane={pane} attention={attention} onPaneChange={selectPane} progress={progress}
    chat={<ChatPane target={target} chat={chat} attention={attention}
      detail={detail} goalTasks={goalTasks} active={chatDemand} />} />;
}
