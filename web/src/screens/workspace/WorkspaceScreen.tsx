import { useContext, useState } from 'react';
import { CurrentProjectContext, useAddress } from '../../app/navigation';
import { t } from '../../app/language';
import { useMedia } from '../../shell/environment';
import { useDataSelector } from '../../data';
import { Callout } from '../../parts/surfaces';
import { ExecutionProvider } from '../detail/ExecutionControls';
import { ChatPane } from './ChatPane';
import { useGoalTasks } from '../chat/useGoalTasks';
import { DraftPane } from './DraftPane';
import { GoalList, displayedItems } from './GoalList';
import { GoalImport } from './GoalImport';
import { ProgressPane } from './ProgressPane';
import { ResponsivePanes } from './ResponsivePanes';
import { WorkspaceLayout } from './WorkspaceLayout';
import { useChatDetail } from './details';
import { useSelection } from './navigation';
import type { Pane } from './navigation';
import { useWorkspaceList, useWorkspaceSummary } from './summary';
import { targetKey } from './types';
import type { WorkspaceItem } from './types';
import './workspace.css';

export function WorkspaceScreen() {
  return <ExecutionProvider><main className="workspace-screen" aria-label={t('Goal 작업 공간')}><WorkspaceContent /></main></ExecutionProvider>;
}
function useWorkspace() {
  const address = useAddress(), currentProject = useContext(CurrentProjectContext);
  const model = useWorkspaceList(address.project), summary = useWorkspaceSummary();
  // The list filter is not the source of an explicit conversation. Include global
  // identities without activating finished-head or detail reads for other Goals.
  const identities = [...model.items, ...summary.items.filter(item => !model.items.some(own => own.key === item.key))];
  const selection = useSelection(identities, displayedItems(model));
  const target = selection.target, key = target && target.kind !== 'new' ? targetKey(target) : '';
  const item = identities.find(item => item.key === key), chat = item?.chat;
  const chatId = chat?.id ?? (target?.kind === 'chat' ? target.chat : undefined);
  const visible = useDataSelector(state => state.visible);
  const detail = useChatDetail(target?.project ?? '', chatId, visible && !!target?.project);
  return { address, currentProject, model, selection, target, key, item, chat, visible, detail };
}
function Notices({ item }: { item?: WorkspaceItem }) {
  return <section className="workspace-pane-body" aria-label={t('받은편지함')}>
    {item?.notices.map(notice => <section key={notice.key}>
      <h2 data-user>{notice.title}</h2><p data-user>{String(notice.text ?? '')}</p>
    </section>)}
    <a href="/inbox">{t('받은편지함')}</a>
  </section>;
}
function areaActive(visible: boolean, phone: boolean, listVisible: boolean) {
  return visible && !(phone && listVisible);
}
function chatActive(active: boolean, wide: boolean, pane: Pane) {
  return active && (wide || pane === 'chat');
}
function WorkspaceContent() {
  const { address, currentProject, model, selection, target, key, item, chat, visible, detail } = useWorkspace();
  const [tab, setTab] = useState<{ url: string; pane: Pane }>({ url: address.url.href, pane: selection.initialPane });
  const pane = tab.url === address.url.href ? tab.pane : selection.initialPane;
  const selectPane = (pane: Pane) => setTab({ url: address.url.href, pane });
  const wide = useMedia('(width >= 1100px)'), phone = useMedia('(width < 760px)');
  const areaVisible = areaActive(visible, phone, selection.listVisible), goalTasks = useGoalTasks(target, areaVisible);
  const progress = target?.kind === 'goal'
    ? <ProgressPane target={target} item={item} detail={detail.data} goalTasks={goalTasks!} active={areaVisible && (wide || pane === 'progress')}
      onChat={() => selectPane('chat')} />
    : target?.kind === 'notice' ? <Notices item={item} /> : <DraftPane target={target} detail={detail} />;
  return <WorkspaceLayout listVisible={selection.listVisible} onBack={selection.back} list={<>
    {!model.attentionComplete && <Callout kind="warning">{t('일부 자료 미확인')} {model.chats.error}</Callout>}
    <GoalList model={model} current={key} select={item => selection.select(item.target)}
      importCard={<GoalImport project={selection.project || currentProject} />}
      create={() => selection.select({ kind: 'new', project: selection.project || currentProject })} />
  </>}>
    <ResponsivePanes pane={pane} attention={!!item?.reasons.length} onPaneChange={selectPane} progress={progress}
      chat={<ChatPane target={target} chat={detail.data?.chat ?? chat} attention={!!item?.reasons.length}
        detail={detail} goalTasks={goalTasks} active={chatActive(areaVisible, wide, pane)} />} />
  </WorkspaceLayout>;
}
