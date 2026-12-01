import { useCallback, useContext, useEffect, useLayoutEffect, useRef, useSyncExternalStore } from 'react';
import { t } from '../../app/language';
import { useDataSelector } from '../../data';
import type { Row } from '../../data';
import { Callout } from '../../parts/surfaces';
import type { Target } from '../workspace/navigation';
import type { ChatSummary, InboxItem } from '../workspace/types';
import { ChatReading } from './ChatReading';
import { ChatHeading } from './contents';
import { ChatSessionContext, useSession } from './session';
import { failureNews, taskNews, timeline } from './timeline';
import { composeKey } from './compose/actions';
import { ComposeOwnerContext } from './compose/owner';
import { ComposerSession, ComposerTranscript, useOptionalComposer } from './compose/ComposerSession';
import { ChatComposer } from './compose/ChatComposer';
import { runningTurn } from './types';
import type { ChatRead } from './types';
import type { GoalTasks } from './useGoalTasks';
import { GoalReadError } from './GoalReadError';
import './chat.css';

export type ReplyRequest = { id: number; questionSeq: number };
export type ChatPaneProps = {
  target?: Target; chat?: ChatSummary; attention: boolean; detail: ChatRead; active: boolean; goalTasks?: GoalTasks;
  replyRequest?: ReplyRequest | null;
  onChatBound?: (target: Target, chatId: number) => void;
  onChatUnbound?: (target: Target, chatId: number) => void;
  /** A design chat with a draft: the header bar toggles the draft side panel. */
  draftPanel?: { open: boolean; toggle: () => void };
};
function newsFor(inbox: readonly InboxItem[] | undefined, project: string, goal: string | undefined, tasks: readonly Row[]) {
  return [...taskNews(tasks, project, goal), ...failureNews(inbox ?? [], project, goal)];
}
function replyScrollTarget(turns: readonly import('./types').Turn[] | undefined, replyRequest?: ReplyRequest | null) {
  if (!replyRequest || !turns) return null;
  const questionTurn = turns.find(turn => turn.kind === 'task_question' && turn.task_question_seq === replyRequest.questionSeq);
  return questionTurn ? { id: replyRequest.id, key: `turn:${questionTurn.id}` } : null;
}
function targetGoal(target?: Target, chat?: ChatSummary) {
  return target?.kind === 'goal' ? target.goal : chat?.goal;
}
const noopSubscribe = () => () => {};
function useBoundChatId(
  target: Target | undefined,
  observedChatId: number | undefined,
  notFound: boolean,
  onChatBound?: (target: Target, chatId: number) => void,
  onChatUnbound?: (target: Target, chatId: number) => void,
) {
  const owner = useContext(ComposeOwnerContext);
  const goalKey = target?.kind === 'goal' ? composeKey(target) : '';
  const readBound = () => (!onChatBound && owner && goalKey ? owner.get(goalKey).boundChat : undefined);
  const storedBound = useSyncExternalStore(owner ? owner.subscribe : noopSubscribe, readBound, readBound);
  useEffect(() => {
    if (onChatBound || !owner || !goalKey || storedBound === undefined) return;
    if (observedChatId !== undefined) owner.retireGoalBound(goalKey, observedChatId);
    else if (notFound) owner.clearChat(goalKey, storedBound);
  }, [onChatBound, owner, goalKey, storedBound, observedChatId, notFound]);
  const bindChat = useCallback((forTarget: Target, chatId: number) => {
    if (!onChatBound && owner && forTarget.kind === 'goal' && chatId > 0) owner.bindGoalChat(composeKey(forTarget), chatId);
    onChatBound?.(forTarget, chatId);
  }, [onChatBound, owner]);
  const unbindChat = useCallback((forTarget: Target, chatId: number) => {
    if (!onChatBound && owner) owner.clearChat(composeKey(forTarget, chatId), chatId);
    onChatUnbound?.(forTarget, chatId);
  }, [onChatBound, onChatUnbound, owner]);
  const boundId = observedChatId === undefined && !notFound ? storedBound : undefined;
  return { boundId, bindChat, unbindChat };
}
function usePaneModel({ target, chat, detail, active, goalTasks, replyRequest, onChatBound, onChatUnbound }: ChatPaneProps) {
  const project = target?.project ?? '';
  const current = detail.data?.chat ?? chat;
  const notFound = detail.phase === 'error' && detail.errorKind === 'not-found';
  const { boundId, bindChat, unbindChat } = useBoundChatId(target, current?.id, notFound, onChatBound, onChatUnbound);
  const visible = useDataSelector(state => state.visible);
  const inbox = useDataSelector(useCallback(
    state => state.sources[project]?.inbox as readonly InboxItem[] | undefined,
    [project],
  ));
  const shown = active && visible;
  const session = useSession(target, detail, shown, current?.id ?? boundId, bindChat, unbindChat);
  const news = newsFor(inbox, project, targetGoal(target, current), goalTasks?.tasks ?? []);
  const scrollTarget = replyScrollTarget(detail.data?.turns, replyRequest);
  return { shown, current, session, items: timeline(detail.data?.turns ?? [], news), live: runningTurn(detail.data), scrollTarget };
}
function ReplyFocus({ request, active }: { request?: ReplyRequest | null; active: boolean }) {
  const composer = useOptionalComposer();
  const handled = useRef(0);
  useLayoutEffect(() => {
    if (!request || !active || !composer || !composer.entry.ready || !composer.isCurrent() || handled.current === request.id) return;
    handled.current = request.id;
    composer.focus();
  }, [request, active, composer, composer?.entry.ready, composer?.isCurrent]);
  return null;
}
function ReadNotice({ detail }: { detail: ChatRead }) {
  return <>{detail.error && <Callout kind="error">{detail.error}{detail.data && <> · {t('일부 자료 미확인')}</>}</Callout>}
    {detail.phase === 'loading' && <p role="status">{t('불러오는 중…')}</p>}</>;
}
function GoalReadNotice({ goalTasks }: Pick<ChatPaneProps, 'goalTasks'>) {
  if (!goalTasks) return null;
  const { read } = goalTasks;
  const unconfirmed = Boolean(read.error) || read.confirmed === false;
  return <div aria-busy={read.loading || read.refreshing}>
    {(read.loading || read.refreshing) && <p role="status">{t('Goal 불러오는 중…')}</p>}
    <GoalReadError goalTasks={goalTasks} />
    {unconfirmed && read.data && <small>{t('일부 자료 미확인')}</small>}
  </div>;
}
function EmptyChat({ target, chat }: Pick<ChatPaneProps, 'target' | 'chat'>) {
  const composer = useOptionalComposer();
  if (!target) return <p>{t('대화를 선택하거나 새 Goal 대화를 시작하세요.')}</p>;
  if (target.kind === 'goal' && !chat && !composer?.acceptedTurn && !composer?.entry.draft.requests.length) {
    return <p>{t('이 Goal의 대화가 아직 없습니다. 메시지를 보내면 대화가 시작됩니다.')}</p>;
  }
  return null;
}
export function ChatPane(props: ChatPaneProps) {
  const { target, attention, detail, goalTasks, replyRequest } = props;
  const { shown, current, session, items, live, scrollTarget } = usePaneModel(props);
  const owner = JSON.stringify(target);
  return <ChatSessionContext value={session}><ComposerSession>
    <ReplyFocus request={replyRequest} active={shown} />
    <section className="workspace-pane chat-pane" aria-label={t('Goal 대화')} aria-busy={detail.phase === 'loading' || detail.phase === 'refreshing'}>
      <ChatHeading chat={current} drafts={detail.data?.drafts} project={target?.project ?? ''}
        attention={attention} showDraftTrigger={target?.kind === 'goal'} blank={target?.kind === 'new'} draftPanel={props.draftPanel} />
      <ReadNotice detail={detail} /><GoalReadNotice goalTasks={goalTasks} />
      <ChatReading owner={owner} active={shown} scrollTarget={scrollTarget}>
        <EmptyChat target={target} chat={current} />
        <ComposerTranscript items={items} turns={detail.data?.turns ?? []} chat={detail.data?.chat ?? current}
          project={target?.project ?? ''} active={shown} live={live?.id} />
      </ChatReading>
      <div className="chat-compose-seat"><ChatComposer /></div>
    </section>
  </ComposerSession></ChatSessionContext>;
}
