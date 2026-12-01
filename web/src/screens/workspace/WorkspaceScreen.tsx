import { useCallback, useContext, useEffect, useMemo, useState, useSyncExternalStore } from 'react';
import type { Address, WorkspaceGroup } from '../../app/address';
import { CurrentProjectContext, useAddress, useNavigate } from '../../app/navigation';
import { t } from '../../app/language';
import { ReloadActivity } from '../../header/ReloadBoundary';
import { DrawerFocusContext, ScreenRegion } from '../../shell/ScreenRegion';
import { useMedia } from '../../shell/environment';
import { useDataSelector } from '../../data';
import { mergeProjectPrefixes } from '../board/model';
import type { ProjectPrefix } from '../board/model';
import { WorkspaceDetail } from '../detail/WorkspaceDetail';
import { ChatPane } from './ChatPane';
import { composeKey } from '../chat/compose/actions';
import { activeDrafts } from '../chat/contents';
import { ComposeOwnerContext } from '../chat/compose/owner';
import { useGoalTasks } from '../chat/useGoalTasks';
import { DraftPane } from './DraftPane';
import { GoalList, displayedItems } from './GoalList';
import { GroupTable } from './GroupTable';
import { ProgressPane } from './ProgressPane';
import { ResponsivePanes } from './ResponsivePanes';
import { WorkspaceLayout } from './WorkspaceLayout';
import { useChatDetail } from './details';
import type { DesignDetail } from './details';
import { href, targetProject, useSelection } from './navigation';
import type { Pane, Target } from './navigation';
import { useWorkspaceList, useWorkspaceSummarySelector } from './summary';
import { targetKey, unread } from './types';
import type { ChatSummary, WorkspaceItem } from './types';
import './workspace.css';

const emptyItems: readonly WorkspaceItem[] = [];
const emptyProjects: readonly string[] = [];
const selectProjects = (summary: { projects: readonly ProjectPrefix[] }) => summary.projects;

export function WorkspaceScreen({ address: supplied }: { address?: Address }) {
  const browser = useAddress(), address = supplied ?? browser;
  return <main className="workspace-screen" aria-label={t('Goal 작업 공간')}><WorkspaceContent address={address} /></main>;
}
function foreignTargetProjects(address: Address, currentProject: string, entries: readonly AreaEntry[]): readonly string[] {
  if (!address.project) return emptyProjects;
  const ids = new Set<string>();
  const target = targetProject(address, currentProject);
  if (target && target !== address.project) ids.add(target);
  for (const entry of entries) {
    if (entry.target.project && entry.target.project !== address.project) ids.add(entry.target.project);
  }
  return ids.size ? [...ids].sort() : emptyProjects;
}
function useWorkspace(address: Address, entries: readonly AreaEntry[]) {
  const currentProject = useContext(CurrentProjectContext);
  const model = useWorkspaceList(address.project, address.group === 'recent');
  const foreignProjects = useMemo(() => foreignTargetProjects(address, currentProject, entries), [address, currentProject, entries]);
  const selectExtra = useCallback((summary: { items: readonly WorkspaceItem[] }) => {
    if (!foreignProjects.length) return emptyItems;
    return summary.items.filter(item => foreignProjects.includes(item.target.project));
  }, [foreignProjects]);
  const extraItems = useWorkspaceSummarySelector(selectExtra);
  const allProjects = useWorkspaceSummarySelector(selectProjects);
  const projects = useMemo(() => mergeProjectPrefixes(allProjects, model.projects), [allProjects, model.projects]);
  // The list filter never limits the identity of an explicitly addressed target.
  const identities = extraItems.length
    ? [...model.items, ...extraItems.filter(item => !model.items.some(own => own.key === item.key))]
    : model.items;
  const selection = useSelection(identities, displayedItems(model), address, model.chats.data?.chats);
  // A chat's owning Goal is established by the initial shared identity read.
  // Do not start a speculative chat area that would immediately become a second Goal owner.
  const [identityReady, setIdentityReady] = useState(false);
  const settled = !!model.chats.data || model.chats.phase === 'error' || Boolean(model.chats.error);
  if (!identityReady && settled) setIdentityReady(true);
  const resolvingChat = selection.target?.kind === 'chat' && !identityReady && !settled;
  return { currentProject, model, projects, selection, identities, resolvingChat, chats: model.chats.data?.chats };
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
type GroupEntry = { key: string; project: string; group: WorkspaceGroup };
function WorkspaceContent({ address }: { address: Address }) {
  const drawerFocus = useContext(DrawerFocusContext);
  const [entries, setEntries] = useState<AreaEntry[]>([]);
  const [groupEntries, setGroupEntries] = useState<GroupEntry[]>([]);
  const { currentProject, model, projects, selection, identities, resolvingChat, chats } = useWorkspace(address, entries);
  useEffect(() => {
    if (!resolvingChat) drawerFocus?.notifyReady();
  }, [resolvingChat, drawerFocus]);
  const target = address.group || resolvingChat ? undefined : selection.target;
  const key = target ? target.kind === 'new' ? `new:${target.project}` : targetKey(target) : '';
  const current = entries.find(entry => entry.key === key);
  if (target && current?.address.url.href !== address.url.href) {
    setEntries([...entries.filter(entry => entry.key !== key), { key, target, address }]);
  }
  const groupKey = address.group ? `${address.project}:${address.group}` : '';
  if (address.group && !groupEntries.some(entry => entry.key === groupKey)) {
    setGroupEntries([...groupEntries, { key: groupKey, project: address.project, group: address.group }]);
  }
  return <WorkspaceLayout listVisible={selection.listVisible} onBack={selection.back} list={
    <GoalList model={model} project={address.project} current={key} select={item => selection.select(item.target)}
      create={() => selection.select({ kind: 'new', project: selection.project || currentProject })} />
  }>
    {groupEntries.map(entry => (
      <ReloadActivity key={entry.key} mode={entry.key === groupKey ? 'visible' : 'hidden'}>
        <ScreenRegion returnScope={entry.key}>
          <GroupTable group={entry.group} model={model} project={entry.project}
            onSelect={item => selection.select(item.target)} />
        </ScreenRegion>
      </ReloadActivity>
    ))}
    {!address.group && resolvingChat && <p role="status" data-screen-loading="">{t('불러오는 중…')}</p>}
    {entries.map(entry => <ReloadActivity key={entry.key} mode={!address.group && entry.key === key ? 'visible' : 'hidden'}>
      <WorkspaceArea target={entry.target} address={entry.key === key ? address : entry.address}
        current={!address.group && entry.key === key} listVisible={selection.listVisible} projects={projects}
        item={identities.find(item => item.key === entry.key)} chats={chats} />
    </ReloadActivity>)}
  </WorkspaceLayout>;
}
/** Target state outlives addresses: root, Goal, linked chat and Task share this area. */
type AreaProps = { target: Target; address: Address; current: boolean; listVisible: boolean; projects: readonly ProjectPrefix[];
  item?: WorkspaceItem; chats?: readonly ChatSummary[] };
function useAreaActivity({ target, address, current, listVisible }: AreaProps) {
  const documentVisible = useDataSelector(state => state.visible);
  const initialPane = address.path?.startsWith('/design') ? 'chat' : 'progress';
  const [tab, setTab] = useState<{ url: string; pane: Pane }>({ url: address.url.href, pane: initialPane });
  const pane = tab.url === address.url.href ? tab.pane : initialPane;
  const selectPane = (pane: Pane) => setTab({ url: address.url.href, pane });
  const wide = useMedia('(width >= 1100px)'), phone = useMedia('(width < 760px)');
  const displayed = current && !(phone && listVisible), demand = displayed && documentVisible;
  const singleChat = target.kind === 'new';
  const progressDisplayed = !singleChat && displayed && (wide || pane === 'progress');
  return { pane, selectPane, demand, progressDisplayed, chatDemand: demand && (singleChat || wide || pane === 'chat') };
}
function areaChat(target: Target, chats: readonly ChatSummary[] = []) {
  return chats.find(chat => chat.project === target.project && (target.kind === 'chat' ? chat.id === target.chat
    : target.kind === 'goal' && chat.goal === target.goal));
}
function fallbackGoalChat(target: Target, item: WorkspaceItem | undefined, boundChatId?: number): ChatSummary | undefined {
  if (!boundChatId || target.kind !== 'goal') return undefined;
  return { id: boundChatId, project: target.project, goal: target.goal, goal_seq: item?.seq, goal_title: item?.title, title: item?.title ?? '' };
}
const noopSubscribe = () => () => {};
function useGoalChatBinding(target: Target, summaryId: number | undefined) {
  const owner = useContext(ComposeOwnerContext);
  const goalKey = target.kind === 'goal' ? composeKey(target) : '';
  const readBound = () => (owner && goalKey ? owner.get(goalKey).boundChat : undefined);
  const storedBound = useSyncExternalStore(owner ? owner.subscribe : noopSubscribe, readBound, readBound);
  useEffect(() => {
    if (owner && goalKey && storedBound !== undefined && summaryId !== undefined) owner.retireGoalBound(goalKey, summaryId);
  }, [owner, goalKey, storedBound, summaryId]);
  const bindChat = useCallback((forTarget: Target, id: number) => {
    if (owner && forTarget.kind === 'goal' && id > 0) owner.bindGoalChat(composeKey(forTarget), id);
  }, [owner]);
  const unbindChat = useCallback((forTarget: Target, id: number) => {
    if (owner) owner.clearChat(composeKey(forTarget, id), id);
  }, [owner]);
  const clearBound = useCallback((id: number) => {
    if (owner && goalKey) owner.clearChat(goalKey, id);
  }, [owner, goalKey]);
  return { boundChatId: summaryId === undefined ? storedBound : undefined, bindChat, unbindChat, clearBound };
}
function useAreaModel(props: AreaProps, summary: ChatSummary | undefined, boundChatId?: number) {
  const { target, item } = props, activity = useAreaActivity(props);
  const goalTasks = useGoalTasks(target, activity.demand);
  const chatId = target.kind === 'chat' ? target.chat : summary?.id ?? boundChatId;
  const detail = useChatDetail(target.project, chatId, activity.demand && !!target.project);
  const boundNotFound = boundChatId !== undefined && !summary && detail.phase === 'error' && detail.errorKind === 'not-found';
  const visibleDetail = boundNotFound ? unread<DesignDetail>() : detail;
  const chat = boundNotFound ? undefined : (detail.data?.chat ?? summary ?? fallbackGoalChat(target, item, boundChatId));
  return { ...activity, goalTasks, detail: visibleDetail, boundNotFound, attention: !!item?.reasons.length, chat };
}
function WorkspaceArea(props: AreaProps) {
  const { target, address, item } = props, navigate = useNavigate();
  const [replyRequest, setReplyRequest] = useState<{ id: number; questionSeq: number } | null>(null);
  const summary = item?.chat ?? areaChat(target, props.chats);
  const { boundChatId, bindChat, unbindChat, clearBound } = useGoalChatBinding(target, summary?.id);
  const { pane, selectPane, demand, progressDisplayed, chatDemand, goalTasks, detail, boundNotFound, attention, chat } = useAreaModel(props, summary, boundChatId);
  // A design chat is the page; its draft is a right side panel the reader opens and closes.
  const [draftClosed, setDraftClosed] = useState(false);
  const hasDraft = target.kind === 'chat' && activeDrafts(detail.data?.drafts).length > 0;
  const chatOnly = target.kind === 'chat' && (!hasDraft || draftClosed);
  const toggleDraft = () => { if (draftClosed) selectPane('progress'); setDraftClosed(!draftClosed); };
  useEffect(() => {
    if (boundNotFound && boundChatId !== undefined) clearBound(boundChatId);
  }, [boundNotFound, boundChatId, clearBound]);
  const replyInChat = (questionSeq: number) => {
    selectPane('chat');
    setReplyRequest(prev => ({ id: (prev?.id ?? 0) + 1, questionSeq }));
  };
  const close = () => { navigate(href(target, address.project)); };
  const chatPane = <ChatPane target={target} chat={chat} attention={attention}
    detail={detail} goalTasks={goalTasks} active={chatOnly ? demand : chatDemand}
    replyRequest={replyRequest} onChatBound={bindChat} onChatUnbound={unbindChat}
    draftPanel={hasDraft ? { open: !draftClosed, toggle: toggleDraft } : undefined} />;
  if (target.kind === 'new') return <div className="workspace-new-chat">{chatPane}</div>;
  const progress = target.kind === 'goal'
    ? <WorkspaceDetail address={address} visible={progressDisplayed} onClose={close}>
      {lifecycle => <ProgressPane target={target} projects={props.projects} item={item} detail={detail.data} goalTasks={goalTasks!}
        active={lifecycle.progressDemand} onChat={replyInChat} />}
    </WorkspaceDetail>
    : target.kind === 'notice' ? <Notices item={item} /> : chatOnly ? undefined : <DraftPane target={target} detail={detail} onClose={toggleDraft} />;
  return <ResponsivePanes draftSide={target.kind === 'chat'} pane={pane} attention={attention} onPaneChange={selectPane} progress={progress} chat={chatPane} />;
}
