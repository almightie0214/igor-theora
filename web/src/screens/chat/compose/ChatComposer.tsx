import { useLayoutEffect, useRef } from 'react';
import type { ClipboardEvent, PointerEvent } from 'react';
import { Button } from '@astryxdesign/core/Button';
import { ChatComposer as AstryxChatComposer, ChatComposerDrawer } from '@astryxdesign/core/Chat';
import { IconButton } from '@astryxdesign/core/IconButton';
import { ArrowUp, X } from 'lucide-react';
import { t } from '../../../app/language';
import { ChatFileInput, DraftAttachmentList, extractPastedImages } from '../../chat-files';
import { ChatContextText, ChatModelPicker } from '../../chat-models';
import { useMedia } from '../../../shell/environment';
import { cumulativeUsageText } from '../contents/model';
import { useOptionalComposer } from './ComposerSession';
import type { Composer } from './useComposer';
import { StopAction } from './StopAction';
import { ProjectChoice } from './ProjectChoice';
import './compose.css';

// Astryx ChatComposerProps requires onSubmit; custom input and sendButton own submission.
const noopSubmit = () => {};

export function ChatComposer() {
  const c = useOptionalComposer();
  return c ? <ComposerBody composer={c} /> : null;
}
function ComposerInput({ composer: c, inputRef, send, onSelect, onPaste }: {
  composer: Composer;
  inputRef: React.RefObject<HTMLTextAreaElement | null>;
  send: () => Promise<void>;
  onSelect: () => void;
  onPaste: (event: ClipboardEvent) => void;
}) {
  const { entry, owner, key } = c;
  return <textarea ref={inputRef} className="chat-composer-input" rows={1}
    aria-label={t('메시지 (32 KiB)')} aria-invalid={entry.error ? true : undefined}
    value={entry.draft.text} disabled={!entry.ready}
    placeholder={c.environment.pendingChoice ? t('글을 보내면 결정 카드가 닫힙니다') : t('메시지')}
    onChange={event => owner.change(key, { text: event.target.value })}
    onCompositionStart={() => owner.patch(key, { composing: true })}
    onCompositionEnd={() => owner.patch(key, { composing: false })}
    onSelect={onSelect} onPaste={onPaste}
    onKeyDown={event => {
      if (event.key === 'Enter' && event.ctrlKey && !event.nativeEvent.isComposing && !owner.get(key).composing) {
        event.preventDefault(); void send();
      }
    }} />;
}
function ComposerFooter({ composer: c, box, conversation, keepFocus }: {
  composer: Composer;
  box: React.RefObject<HTMLDivElement | null>;
  conversation: React.RefObject<HTMLDivElement | null>;
  keepFocus: (event: PointerEvent) => void;
}) {
  const { entry, owner, key } = c, { draft } = entry;
  return <div className="chat-composer-actions">
    {draft.edit && <IconButton variant="ghost" size="sm" icon={<X size={16} />} label={t('수정 닫기')}
      tooltip={t('수정 닫기')} isDisabled={!entry.ready || !!draft.editRequest}
      onPointerDownCapture={keepFocus} onClick={() => { owner.change(key, { edit: undefined }); c.focus(); }} />}
    {c.target.kind === 'new' && <ProjectChoice project={c.target.project} onHiddenFocus={c.focus} />}
    <ChatFileInput isDisabled={!entry.ready} onFiles={files => { void c.addFiles(files); }} />
    {c.settings && <ChatModelPicker state={c.model} settings={c.settings} providers={c.providers}
      context={c.room} usage={c.session.detail?.chat ? cumulativeUsageText(c.session.detail.chat) : undefined} scope={key} visible={c.session.active} composeRef={box} inputRef={c.inputRef} conversationRef={conversation} />}
    <ChatContextText model={c.model.model} models={c.settings?.models ?? {}} context={c.room} />
  </div>;
}
function ComposerBody({ composer: c }: { composer: Composer }) {
  const box = useRef<HTMLDivElement>(null), conversation = useRef<HTMLDivElement>(null);
  const touch = useMedia('(hover: none), (pointer: coarse)'), narrow = useMedia('(width < 689px)'), pc = !touch && !narrow;
  const { entry, owner, key } = c, { draft } = entry;
  useLayoutEffect(() => {
    const state = owner.get(key);
    if (state.ready) c.inputRef.current?.setSelectionRange(state.draft.start, state.draft.end);
  }, [owner, key, entry.ready, c.inputRef]);
  useLayoutEffect(() => { conversation.current = box.current?.closest<HTMLDivElement>('.chat-pane') ?? null; }, []);
  const keepFocus = (event: PointerEvent) => { if (touch && document.activeElement === c.inputRef.current) event.preventDefault(); };
  const send = () => c.send(() => {
    const state = owner.get(key);
    if (touch && c.isCurrent() && !state.composing && !state.draft.text && document.activeElement === c.inputRef.current) c.inputRef.current?.blur();
  }, () => { if (c.isCurrent()) c.focus(); });
  const onSelect = () => {
    const node = c.inputRef.current, state = owner.get(key);
    if (!node || !state.ready) return;
    if (node.selectionStart !== state.draft.start || node.selectionEnd !== state.draft.end) owner.change(key, { start: node.selectionStart, end: node.selectionEnd });
  };
  const onPaste = (event: ClipboardEvent) => {
    const files = extractPastedImages(event.clipboardData);
    if (!files.length) return;
    event.preventDefault(); if (owner.get(key).ready) void c.addFiles(files);
  };
  const drawer = draft.files.length > 0 ? <ChatComposerDrawer className="chat-composer-drawer">
    <DraftAttachmentList files={draft.files} isDisabled={!entry.ready}
      onRemove={index => owner.change(key, { files: owner.get(key).draft.files.filter((_, i) => i !== index) })} />
  </ChatComposerDrawer> : undefined;
  return <div className="chat-composer" data-pc={pc || undefined} data-reload-clean>
    <AstryxChatComposer ref={box} className="chat-composer-shell" elevation="low" density="balanced"
      onSubmit={noopSubmit} drawer={drawer}
      input={<ComposerInput composer={c} inputRef={c.inputRef} send={send} onSelect={onSelect} onPaste={onPaste} />}
      footerActions={<ComposerFooter composer={c} box={box} conversation={conversation} keepFocus={keepFocus} />}
      sendButton={<ComposerAction composer={c} send={send} keepFocus={keepFocus} />}
      status={entry.error ? { type: 'error', message: entry.error } : undefined} />
    {!entry.ready && entry.error && <div className="compose-retry">
      <Button variant="ghost" size="sm" label={t('다시 시도')} onClick={() => { void owner.load(key); }} />
    </div>}
    {c.settingsRead.error && <small className="compose-feedback" role="alert">{c.settingsRead.error}</small>}
  </div>;
}
function ComposerAction({ composer: c, send, keepFocus }: { composer: Composer; send: () => Promise<void>; keepFocus: (event: PointerEvent) => void }) {
  const { entry, environment } = c, { draft } = entry;
  const pending = draft.requests.some(request => request.state !== 'rejected');
  const empty = !draft.text.trim() && !draft.files.length && !pending && !draft.editRequest;
  const disabled = !entry.ready || entry.busy || pending || environment.accepted || environment.stopping || !!environment.pendingChoice && !!draft.edit;
  const label = pending ? t('앞 메시지의 전송 결과를 먼저 확인하세요') : t('보내기 (Ctrl+Enter)');
  return <StopAction composer={c} empty={empty}>
    <IconButton variant="primary" size="md" icon={<ArrowUp size={16} />} label={label} tooltip={label}
      isDisabled={empty || disabled} onPointerDownCapture={keepFocus} onClick={() => { void send(); }} />
  </StopAction>;
}
