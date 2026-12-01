import { useContext, useEffect, useRef, useState } from 'react';
import { DropdownMenu } from '@astryxdesign/core/DropdownMenu';
import type { DropdownMenuOption } from '@astryxdesign/core/DropdownMenu';
import { Ellipsis } from 'lucide-react';
import { t } from '../../../app/language';
import { useAddress, useNavigate } from '../../../app/navigation';
import { useApi } from '../../../data';
import { useProjectPrefix } from '../../../header/HeaderServices';
import { HeaderBarPortal, HeaderNoticePortal } from '../../../header/HeaderTools';
import { SmallLabelButton } from '../../../parts/controls';
import { Callout } from '../../../parts/surfaces';
import { useMedia } from '../../../shell/environment';
import type { ClipboardWriter } from '../../chat-files';
import { ReadExpandButton } from '../../usage/charts/UsageReads';
import { href } from '../../workspace/navigation';
import { ChatSessionContext } from '../session';
import { ChatActionDialog } from './ChatActionDialog';
import { DraftReaderDialog } from './DraftReader';
import {
  activeDrafts, chatDeleteReason, chatDisplayTitle,
  executeChatChange, registeredDraftGoals, resolveSelectedDraft, useOptionalToasts,
} from './model';
import { useDraftSelection } from './readingMemory';
import { useDraftRegister } from './register';
import type {
  ChatActionKind, ContentsChat, ContentsDraft, PendingChatAction,
} from './types';

function ChatActionsMenu({ chat, title, goals, project, listProject, phone, triggerRef, compactBusy, onAction, navigate }: {
  chat: ContentsChat;
  title: string;
  goals: readonly string[];
  project: string;
  listProject: string;
  phone: boolean;
  triggerRef: React.RefObject<HTMLButtonElement | null>;
  compactBusy: boolean;
  onAction: (action: ChatActionKind) => void;
  navigate: (to: string) => void;
}) {
  const deleteReason = chatDeleteReason(chat);
  const items: DropdownMenuOption[] = [
    ...goals.map(goal => {
      const to = href({ kind: 'goal', project, goal }, listProject);
      return { id: `goal:${goal}`, label: t('Goal {0} 확인', goal), href: to,
        onClick: (event: React.MouseEvent) => { event.preventDefault(); navigate(to); } };
    }),
    { id: 'scope', label: t('설정'), onClick: () => onAction('scope') },
    { id: 'compact', label: t('압축'), isDisabled: compactBusy, onClick: () => onAction('compact') },
    { id: 'reset', label: t('초기화'), onClick: () => onAction('reset') },
    { type: 'divider' },
    { id: 'delete', label: t('삭제'), variant: 'destructive', isDisabled: Boolean(deleteReason),
      description: deleteReason || undefined, onClick: () => onAction('delete') },
  ];
  // The phone header has no room for the title, so the menu opens with it.
  return <DropdownMenu className="chat-menu" alignment="end" hasChevron={false} items={items}
    header={phone ? <p className="chat-menu-title" data-user="">{title}</p> : undefined}
    button={{ ref: triggerRef, label: t('대화 메뉴'), tooltip: t('대화 메뉴'), icon: <Ellipsis size={16} />,
      isIconOnly: true, variant: 'ghost', size: 'sm' }} />;
}

export type ChatHeadingProps = {
  chat?: ContentsChat;
  drafts?: readonly ContentsDraft[];
  project: string;
  attention: boolean;
  /** A Goal room: the Goal pane already titles the header bar, and the draft reader opens from here. */
  showDraftTrigger?: boolean;
  /** The new Goal chat before its first message. */
  blank?: boolean;
  /** A design chat with a draft: opens and closes the draft side panel. */
  draftPanel?: { open: boolean; toggle: () => void };
  writeText?: ClipboardWriter;
};

function useChatHeadingController({ chat, project }: Pick<ChatHeadingProps, 'chat' | 'project'>) {
  const api = useApi(), toasts = useOptionalToasts();
  const address = useAddress(), navigate = useNavigate();
  const session = useContext(ChatSessionContext);
  const [pending, setPending] = useState<PendingChatAction | null>(null);
  const [compactBusy, setCompactBusy] = useState(false);
  const [notice, setNotice] = useState<{ scope: string; text: string } | null>(null);

  const scope = `${project}:${chat?.id ?? 0}`;
  const actionSeq = useRef(0), compactPending = useRef(false);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const restoreFocusRef = useRef(false);
  const latestRef = useRef({
    chat, project, listProject: address.project, target: session?.target, unbindChat: session?.unbindChat,
  });
  useEffect(() => {
    latestRef.current = {
      chat, project, listProject: address.project, target: session?.target, unbindChat: session?.unbindChat,
    };
  }, [chat, project, address.project, session?.target, session?.unbindChat]);
  useEffect(() => {
    if (pending || !restoreFocusRef.current) return;
    restoreFocusRef.current = false;
    triggerRef.current?.focus({ preventScroll: true });
  }, [pending]);

  const closeDialog = () => {
    restoreFocusRef.current = true;
    setPending(null);
  };

  async function runCompact(targetChat: ContentsChat, targetProject: string) {
    if (compactPending.current) return;
    compactPending.current = true;
    setCompactBusy(true);
    setNotice(null);
    try {
      const { warnings } = await executeChatChange(api, {
        chatId: targetChat.id, source: targetProject, action: 'compact',
      });
      if (warnings) {
        toasts?.show({ kind: 'error', title: warnings });
        setNotice({ scope: `${targetProject}:${targetChat.id}`, text: warnings });
      }
    } catch (failure) {
      const message = failure instanceof Error ? failure.message : String(failure);
      toasts?.show({ kind: 'error', title: message });
      setNotice({ scope: `${targetProject}:${targetChat.id}`, text: message });
    } finally {
      compactPending.current = false;
      setCompactBusy(false);
    }
  }

  function handleAction(action: ChatActionKind) {
    const latest = latestRef.current;
    if (!latest.chat || latest.chat.id <= 0) return;
    if (action === 'delete') {
      const reason = chatDeleteReason(latest.chat);
      if (reason) {
        toasts?.show({ kind: 'info', title: reason });
        return;
      }
    }
    if (action === 'compact') {
      void runCompact(latest.chat, latest.project);
      return;
    }
    restoreFocusRef.current = false;
    setNotice(null);
    setPending({ id: ++actionSeq.current, kind: action, chat: latest.chat, source: latest.project });
  }

  function handleDeleted(chatId: number, source: string) {
    const latest = latestRef.current;
    if (latest.chat?.id === chatId && latest.project === source) {
      restoreFocusRef.current = false;
      if (latest.target) latest.unbindChat?.(latest.target, chatId);
      navigate(href({ kind: 'new', project: source }, latest.listProject));
    }
  }

  return {
    address, navigate, pending, compactBusy,
    noticeText: notice?.scope === scope ? notice.text : '',
    setWarning: (text: string) => setNotice({ scope, text }),
    closeDialog, handleAction, handleDeleted, triggerRef,
  };
}

function RoomDraftTrigger({ drafts, project, chatId, writeText }: {
  drafts: readonly ContentsDraft[];
  project: string;
  chatId?: number;
  writeText?: ClipboardWriter;
}) {
  const session = useContext(ChatSessionContext);
  const resolvedChatId = session?.detail?.chat.id ?? chatId;
  const fresh = session?.read.fresh ?? false;
  const [selected, setSelected] = useDraftSelection(project, resolvedChatId, drafts);
  const current = resolveSelectedDraft(drafts, selected);
  const registration = useDraftRegister({ project, chatId: resolvedChatId, draft: current, fresh });
  return <DraftReaderDialog drafts={drafts} selectedId={current?.id} onSelectDraft={setSelected}
    project={project} chatId={resolvedChatId} writeText={writeText} registration={registration} />;
}

/** The chat pane has no heading of its own: its title (outside a Goal room), "답이 필요함", the draft reader and the
 * chat menu go to the page header bar. The chat group sits after the Goal pane's own controls (chat-bar-actions). */
export function ChatHeading({ chat, drafts, project, attention, showDraftTrigger, blank, draftPanel, writeText }: ChatHeadingProps) {
  const phone = useMedia('(width < 689px)');
  const ctrl = useChatHeadingController({ chat, project });
  const prefix = useProjectPrefix(project);
  const title = blank ? t('새 Goal 대화') : chatDisplayTitle(chat, [{ id: project, prefix }]);
  const draftsActive = activeDrafts(drafts);
  return <>
    <HeaderBarPortal>
      {!showDraftTrigger && <span className="header-title" role="heading" aria-level={1} data-user="">
        <ReadExpandButton className="chat-title" label={title} />
      </span>}
      <span className="chat-bar-actions">
        {attention && <span role="status">{t('답이 필요함')}</span>}
        {showDraftTrigger && draftsActive.length > 0 && <RoomDraftTrigger drafts={draftsActive} project={project}
          chatId={chat?.id} writeText={writeText} />}
        {draftPanel && <SmallLabelButton aria-pressed={draftPanel.open} onPress={draftPanel.toggle}>{t('초안')}</SmallLabelButton>}
        {chat && chat.id > 0 && <ChatActionsMenu chat={chat} title={title} goals={registeredDraftGoals(drafts)}
          project={project} listProject={ctrl.address.project} phone={phone} triggerRef={ctrl.triggerRef}
          compactBusy={ctrl.compactBusy} onAction={ctrl.handleAction} navigate={ctrl.navigate} />}
      </span>
    </HeaderBarPortal>
    {ctrl.noticeText && <HeaderNoticePortal><Callout kind="error">{ctrl.noticeText}</Callout></HeaderNoticePortal>}
    <ChatActionDialog pending={ctrl.pending} onClose={ctrl.closeDialog}
      onDeleted={ctrl.handleDeleted} onWarning={ctrl.setWarning} />
  </>;
}
