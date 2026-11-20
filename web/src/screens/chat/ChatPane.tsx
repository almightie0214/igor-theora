import type { ReactNode } from 'react';
import { t } from '../../app/language';
import { useDataSelector, useSource } from '../../data';
import type { Row, SourceSnapshot } from '../../data';
import { Callout } from '../../parts/surfaces';
import { ReadExpandButton } from '../usage/charts/UsageReads';
import type { Target } from '../workspace/navigation';
import type { ChatSummary, InboxItem } from '../workspace/types';
import { ChatReading } from './ChatReading';
import { ChatSessionContext, useSession } from './session';
import { failureNews, taskNews, timeline } from './timeline';
import { TurnSeat } from './TurnSeat';
import type { RenderTurn } from './TurnSeat';
import { runningTurn } from './types';
import type { ChatRead } from './types';
import type { TimelineItem } from './timeline';
import type { GoalTasks } from './useGoalTasks';
import './chat.css';

export type ChatPaneProps = {
  target?: Target; chat?: ChatSummary; attention: boolean; detail: ChatRead; active: boolean; goalTasks?: GoalTasks;
  /** web-chat-compose consumes useChatSession; it owns draft, request_id and retries. */
  compose?: ReactNode;
  /** web-chat-turns supplies transcript rendering, consuming the two per-turn seats. */
  renderTurn?: RenderTurn;
};
function newsFor(source: SourceSnapshot | undefined, project: string, goal: string | undefined, tasks: readonly Row[]) {
  return [...taskNews(tasks, project, goal), ...failureNews(source?.inbox as readonly InboxItem[] ?? [], project, goal)];
}
function usePaneModel({ target, chat, detail, active, goalTasks }: ChatPaneProps) {
  const project = target?.project ?? '';
  const visible = useDataSelector(state => state.visible), source = useSource(project);
  const shown = active && visible, current = detail.data?.chat ?? chat;
  const session = useSession(target, detail, shown, current?.id);
  const goal = target?.kind === 'goal' ? target.goal : current?.goal;
  const news = newsFor(source, project, goal, goalTasks?.tasks ?? []);
  return { shown, current, session, items: timeline(detail.data?.turns ?? [], news), live: runningTurn(detail.data) };
}
function ReadNotice({ detail }: { detail: ChatRead }) {
  return <>{detail.error && <Callout kind="error">{detail.error}{detail.data && <> · {t('일부 자료 미확인')}</>}</Callout>}
    {detail.phase === 'loading' && <p role="status">{t('불러오는 중…')}</p>}</>;
}
function GoalReadNotice({ goalTasks }: Pick<ChatPaneProps, 'goalTasks'>) {
  if (!goalTasks) return null;
  const { read } = goalTasks;
  return <div aria-busy={read.loading || read.refreshing}>
    {(read.loading || read.refreshing) && <p role="status">{t('Goal 불러오는 중…')}</p>}
    {read.error && <Callout kind="error">{t('Goal을 불러오지 못했습니다. 탭을 다시 선택하세요.')} · {read.error.message}</Callout>}
    {read.stale && read.data && <small>{t('일부 자료 미확인')}</small>}
  </div>;
}
function EmptyChat({ target, chat }: Pick<ChatPaneProps, 'target' | 'chat'>) {
  if (!target) return <p>{t('대화를 선택하거나 새 Goal 대화를 시작하세요.')}</p>;
  if (target.kind === 'goal' && !chat) return <p>{t('이 Goal의 대화가 아직 없습니다. 메시지를 보내면 대화가 시작됩니다.')}</p>;
  return null;
}
function Timeline({ items, project, chat, active, live, renderTurn }: {
  items: readonly TimelineItem[]; project: string; chat?: number; active: boolean; live?: number; renderTurn?: RenderTurn;
}) {
  return items.map(item => <div key={item.key} data-reading-key={item.key}>
    {item.kind === 'news' ? <p className="chat-task-news"><time dateTime={item.at} data-user>{item.at}</time> · <a href={item.news.href} data-user>{item.news.text}</a></p>
      : <TurnSeat turn={item.turn} project={project} chat={chat} active={active} live={live === item.turn.id} renderTurn={renderTurn} />}
  </div>);
}
export function ChatPane(props: ChatPaneProps) {
  const { target, attention, detail, goalTasks, compose, renderTurn } = props;
  const { shown, current, session, items, live } = usePaneModel(props);
  const owner = JSON.stringify(target);
  return <ChatSessionContext value={session}>
    <section className="workspace-pane chat-pane" aria-label={t('Goal 대화')} aria-busy={detail.phase === 'loading' || detail.phase === 'refreshing'}>
      <header className="workspace-pane-head"><h2 data-user><ReadExpandButton className="chat-title" label={current?.title || t('Goal 대화')} /></h2>
        {attention && <span role="status">{t('답이 필요함')}</span>}</header>
      <ReadNotice detail={detail} /><GoalReadNotice goalTasks={goalTasks} />
      <ChatReading owner={owner} active={shown}>
        <EmptyChat target={target} chat={current} />
        <Timeline items={items} project={target?.project ?? ''} chat={current?.id} active={shown} live={live?.id} renderTurn={renderTurn} />
      </ChatReading>
      <div className="chat-compose-seat">{compose}</div>
    </section>
  </ChatSessionContext>;
}
