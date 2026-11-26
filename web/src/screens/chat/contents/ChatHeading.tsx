import { useCallback, useContext, useEffect, useRef, useState } from 'react';
import {
  Menu as AriaMenu, MenuItem, MenuTrigger, RouterProvider, Separator, Text,
} from 'react-aria-components';
import type { Key } from 'react-aria-components';
import { t } from '../../../app/language';
import { useAddress, useNavigate } from '../../../app/navigation';
import { useApi, useDataSelector } from '../../../data';
import { Icon, IconButton, SmallLabelButton } from '../../../parts/controls';
import { Callout, SurfacePopover } from '../../../parts/surfaces';
import { useMedia } from '../../../shell/environment';
import { AssistantIdentity } from '../../assistant';
import type { AssistantProfile } from '../../assistant';
import type { ClipboardWriter } from '../../chat-files';
import { ReadExpandButton } from '../../usage/charts/UsageReads';
import { href } from '../../workspace/navigation';
import { useOptionalComposer } from '../compose/ComposerSession';
import { ChatSessionContext } from '../session';
import { ChatActionDialog } from './ChatActionDialog';
import { DraftReaderDialog } from './DraftReader';
import {
  activeDrafts, chatDeleteReason, chatDisplayTitle, cumulativeUsageText,
  executeChatChange, registeredDraftGoals, resolveSelectedDraft, useOptionalToasts,
} from './model';
import { useDraftSelection } from './readingMemory';
import { useDraftRegister } from './register';
import type {
  ChatActionKind, ContentsChat, ContentsDraft, PendingChatAction,
} from './types';

function GoalLinks({ goals, project, listProject }: {
  goals: readonly string[];
  project: string;
  listProject: string;
}) {
  if (!goals.length) return null;
  return <span className="chat-heading-goals">
    {goals.map(goal => <a key={goal} className="chat-goal-link"
      href={href({ kind: 'goal', project, goal }, listProject)}>
      {t('Goal {0} 확인', goal)}
    </a>)}
  </span>;
}

function HeadingUsage({ chat, narrow, open, onToggle }: {
  chat: ContentsChat;
  narrow: boolean;
  open: boolean;
  onToggle: () => void;
}) {
  const usage = cumulativeUsageText(chat);
  if (!narrow) return <small className="chat-heading-usage">{usage.full}</small>;
  return <div className="chat-heading-usage-fold">
    <SmallLabelButton aria-expanded={open} onPress={onToggle}>
      <Icon name="down" className={open ? 'chat-fold-arrow' : 'chat-fold-arrow folded'} />
      <span>{usage.foldLabel}</span>
    </SmallLabelButton>
    {open && <small className="chat-heading-usage">{usage.full}</small>}
  </div>;
}

function PhoneMenuReading({ title, chat, showSeparator }: {
  title: string;
  chat: ContentsChat;
  showSeparator: boolean;
}) {
  const usage = cumulativeUsageText(chat);
  return <div className="chat-menu-reading">
    <p className="chat-menu-title" data-user="">{title}</p>
    <small className="chat-heading-usage">{usage.full}</small>
    {showSeparator && <div className="chat-menu-sep" role="separator" />}
  </div>;
}

function ChatActionsMenu({ chat, title, goals, project, listProject, phone, menuOpen, onOpenChange,
  triggerRef, compactBusy, onAction, navigate }: {
  chat: ContentsChat;
  title: string;
  goals: readonly string[];
  project: string;
  listProject: string;
  phone: boolean;
  menuOpen: boolean;
  onOpenChange: (open: boolean) => void;
  triggerRef: React.RefObject<HTMLButtonElement | null>;
  compactBusy: boolean;
  onAction: (action: ChatActionKind) => void;
  navigate: (to: string) => void;
}) {
  const deleteReason = chatDeleteReason(chat);
  const disabledKeys: Key[] = [];
  if (compactBusy) disabledKeys.push('compact');
  if (deleteReason) disabledKeys.push('delete');
  const showPhoneGoals = phone && goals.length > 0;

  function handleMenuAction(key: Key) {
    const id = String(key);
    if (id === 'scope' || id === 'compact' || id === 'reset' || id === 'delete') {
      onAction(id);
    }
  }

  return <MenuTrigger isOpen={menuOpen} onOpenChange={onOpenChange}>
    <IconButton ref={triggerRef} icon="more" label={t('대화 메뉴')} />
    <SurfacePopover>
      {phone && <PhoneMenuReading title={title} chat={chat} showSeparator={!showPhoneGoals} />}
      <RouterProvider navigate={navigate}>
        <AriaMenu aria-label={t('대화 메뉴')} aria-labelledby="" className="surface-menu"
          disabledKeys={disabledKeys} onAction={handleMenuAction}>
          {showPhoneGoals && goals.map(goal => {
            const label = t('Goal {0} 확인', goal);
            return <MenuItem key={`goal:${goal}`} id={`goal:${goal}`}
              href={href({ kind: 'goal', project, goal }, listProject)} textValue={label}
              className="surface-item chat-menu-goal">
              <Text slot="label" className="surface-label">{label}</Text>
            </MenuItem>;
          })}
          {showPhoneGoals && <Separator className="chat-menu-sep" />}
          <MenuItem id="scope" textValue={t('설정')} className="surface-item">
            <Text slot="label" className="surface-label">{t('설정')}</Text>
          </MenuItem>
          <MenuItem id="compact" textValue={t('압축')} className="surface-item">
            <Text slot="label" className="surface-label">{t('압축')}</Text>
          </MenuItem>
          <MenuItem id="reset" textValue={t('초기화')} className="surface-item">
            <Text slot="label" className="surface-label">{t('초기화')}</Text>
          </MenuItem>
          <Separator className="chat-menu-sep" />
          <MenuItem id="delete" textValue={t('삭제')} className="surface-item" data-danger={true}
            aria-description={deleteReason || undefined}>
            <Text slot="label" className="surface-label">{t('삭제')}</Text>
            {deleteReason && <Text slot="description" className="surface-description">{deleteReason}</Text>}
          </MenuItem>
        </AriaMenu>
      </RouterProvider>
    </SurfacePopover>
  </MenuTrigger>;
}

export type ChatHeadingProps = {
  chat?: ContentsChat;
  drafts?: readonly ContentsDraft[];
  project: string;
  attention: boolean;
  active: boolean;
  showDraftTrigger?: boolean;
  writeText?: ClipboardWriter;
  profile?: Pick<AssistantProfile, 'name' | 'avatar'>;
};

function useChatHeadingController({ chat, project, active }: Pick<ChatHeadingProps, 'chat' | 'project' | 'active'>) {
  const api = useApi(), toasts = useOptionalToasts();
  const address = useAddress(), navigate = useNavigate();
  const session = useContext(ChatSessionContext);
  const [menuOpen, setMenuOpen] = useState(false);
  const [prevActive, setPrevActive] = useState(active);
  const [pending, setPending] = useState<PendingChatAction | null>(null);
  const [compactBusy, setCompactBusy] = useState(false);
  const [notice, setNotice] = useState<{ scope: string; text: string } | null>(null);
  const [usageFold, setUsageFold] = useState<{ scope: string; open: boolean }>({ scope: '', open: false });

  const scope = `${project}:${chat?.id ?? 0}`;
  if (prevActive !== active) {
    setPrevActive(active);
    if (!active && menuOpen) setMenuOpen(false);
  }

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
    if (active) triggerRef.current?.focus({ preventScroll: true });
  }, [pending, active]);

  const usageOpen = usageFold.scope === scope && usageFold.open;
  const toggleUsage = () => setUsageFold({ scope, open: !usageOpen });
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
    address, navigate, menuOpen, setMenuOpen, pending, compactBusy,
    noticeText: notice?.scope === scope ? notice.text : '',
    setWarning: (text: string) => setNotice({ scope, text }),
    usageOpen, toggleUsage, closeDialog, handleAction, handleDeleted, triggerRef,
  };
}

function HeadingMeta({ chat, goals, project, listProject, phone, narrow, usageOpen, onToggleUsage }: {
  chat?: ContentsChat;
  goals: readonly string[];
  project: string;
  listProject: string;
  phone: boolean;
  narrow: boolean;
  usageOpen: boolean;
  onToggleUsage: () => void;
}) {
  if (phone) return null;
  const hasChat = Boolean(chat && chat.id > 0);
  if (!hasChat && !goals.length) return null;
  return <div className="chat-heading-meta">
    {hasChat && chat && <HeadingUsage chat={chat} narrow={narrow} open={usageOpen} onToggle={onToggleUsage} />}
    <GoalLinks goals={goals} project={project} listProject={listProject} />
  </div>;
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

export function ChatHeading({ chat, drafts, project, attention, active, showDraftTrigger, writeText, profile }: ChatHeadingProps) {
  const phone = useMedia('(width < 689px)'), narrow = useMedia('(width < 1000px)');
  const ctrl = useChatHeadingController({ chat, project, active });
  const composer = useOptionalComposer();
  const resolvedProfile = profile ?? composer?.assistant;
  const prefix = useDataSelector(useCallback(state => state.sources[project]?.project?.prefix, [project]));
  const title = chatDisplayTitle(chat, typeof prefix === 'string' && prefix ? prefix : 'G');
  const hasChat = Boolean(chat && chat.id > 0);
  const goals = registeredDraftGoals(drafts);
  const draftsActive = activeDrafts(drafts);
  const hasDraft = Boolean(showDraftTrigger && draftsActive.length > 0);

  return <header className="workspace-pane-head chat-heading-wrap">
    <div className="chat-heading-main">
      <AssistantIdentity profile={resolvedProfile} photoOnly={phone} />
      <h2 data-user=""><ReadExpandButton className="chat-title" label={title} /></h2>
      {attention && <span role="status">{t('답이 필요함')}</span>}
      {hasDraft && <RoomDraftTrigger drafts={draftsActive} project={project} chatId={chat?.id}
        writeText={writeText} />}
      {hasChat && chat && <ChatActionsMenu chat={chat} title={title} goals={goals} project={project}
        listProject={ctrl.address.project} phone={phone} menuOpen={active && ctrl.menuOpen}
        onOpenChange={ctrl.setMenuOpen} triggerRef={ctrl.triggerRef} compactBusy={ctrl.compactBusy}
        onAction={ctrl.handleAction} navigate={ctrl.navigate} />}
    </div>
    <HeadingMeta chat={chat} goals={goals} project={project} listProject={ctrl.address.project}
      phone={phone} narrow={narrow} usageOpen={ctrl.usageOpen} onToggleUsage={ctrl.toggleUsage} />
    {ctrl.noticeText && <Callout kind="error">{ctrl.noticeText}</Callout>}
    <ChatActionDialog pending={ctrl.pending} onClose={ctrl.closeDialog}
      onDeleted={ctrl.handleDeleted} onWarning={ctrl.setWarning} />
  </header>;
}
