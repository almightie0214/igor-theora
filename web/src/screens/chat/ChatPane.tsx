import type { ReactNode } from 'react';
import { t } from '../../app/language';
import { useDataSelector, useSource } from '../../data';
import type { Row, SourceSnapshot } from '../../data';
import { Callout } from '../../parts/surfaces';
import type { Target } from '../workspace/navigation';
import type { ChatSummary, InboxItem } from '../workspace/types';
import { ChatReading } from './ChatReading';
import { ChatHeading } from './contents';
import { ChatSessionContext, useSession } from './session';
import { failureNews, taskNews, timeline } from './timeline';
import type { RenderTurn } from './TurnSeat';
import { ComposerSession, ComposerTranscript } from './compose/ComposerSession';
import { ChatComposer } from './compose/ChatComposer';
import { runningTurn } from './types';
import type { ChatRead } from './types';
import type { GoalTasks } from './useGoalTasks';
import { GoalReadError } from './GoalReadError';
import './chat.css';

export type ChatPaneProps = {
  target?: Target; chat?: ChatSummary; attention: boolean; detail: ChatRead; active: boolean; goalTasks?: GoalTasks;
  /** Undefined uses the default composer; null explicitly hides it. */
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
    <GoalReadError goalTasks={goalTasks} />
    {read.stale && read.data && <small>{t('일부 자료 미확인')}</small>}
  </div>;
}
function EmptyChat({ target, chat }: Pick<ChatPaneProps, 'target' | 'chat'>) {
  if (!target) return <p>{t('대화를 선택하거나 새 Goal 대화를 시작하세요.')}</p>;
  if (target.kind === 'goal' && !chat) return <p>{t('이 Goal의 대화가 아직 없습니다. 메시지를 보내면 대화가 시작됩니다.')}</p>;
  return null;
}
export function ChatPane(props: ChatPaneProps) {
  const { target, attention, detail, goalTasks, compose, renderTurn } = props;
  const { shown, current, session, items, live } = usePaneModel(props);
  const owner = JSON.stringify(target);
  return <ChatSessionContext value={session}><ComposerSession enabled={compose === undefined}>
    <section className="workspace-pane chat-pane" aria-label={t('Goal 대화')} aria-busy={detail.phase === 'loading' || detail.phase === 'refreshing'}>
      <ChatHeading chat={current} drafts={detail.data?.drafts} project={target?.project ?? ''}
        attention={attention} active={shown} showDraftTrigger={target?.kind === 'goal'} />
      <ReadNotice detail={detail} /><GoalReadNotice goalTasks={goalTasks} />
      <ChatReading owner={owner} active={shown}>
        <EmptyChat target={target} chat={current} />
        <ComposerTranscript items={items} turns={detail.data?.turns ?? []} chat={detail.data?.chat ?? current}
          project={target?.project ?? ''} active={shown} live={live?.id} renderTurn={renderTurn} />
      </ChatReading>
      <div className="chat-compose-seat">{compose === undefined ? <ChatComposer /> : compose}</div>
    </section>
  </ComposerSession></ChatSessionContext>;
}
