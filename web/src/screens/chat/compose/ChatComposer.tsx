import { useLayoutEffect, useRef } from 'react';
import type { ClipboardEvent, PointerEvent } from 'react';
import { t } from '../../../app/language';
import { IconButton, MultilineInput, SmallLabelButton } from '../../../parts/controls';
import { ChatFileInput, DraftAttachmentList, extractPastedImages } from '../../chat-files';
import { ChatContextGauge, ChatModelPicker } from '../../chat-models';
import { useMedia } from '../../../shell/environment';
import { useOptionalComposer } from './ComposerSession';
import type { Composer } from './useComposer';
import { StopAction } from './StopAction';
import { ProjectChoice } from './ProjectChoice';
import './compose.css';

export function ChatComposer() {
  const c = useOptionalComposer();
  return c ? <ComposerBody composer={c} /> : null;
}
function ComposerBody({ composer: c }: { composer: Composer }) {
  const input = useRef<HTMLTextAreaElement>(null), box = useRef<HTMLDivElement>(null), conversation = useRef<HTMLDivElement>(null);
  const touch = useMedia('(hover: none), (pointer: coarse)'), narrow = useMedia('(width < 689px)'), pc = !touch && !narrow;
  const { entry, owner, key } = c, { draft } = entry;
  useLayoutEffect(() => {
    const node = input.current;
    if (node) { node.style.height = 'auto'; node.style.height = `${node.scrollHeight}px`; }
  }, [draft.text]);
  useLayoutEffect(() => {
    const state = owner.get(key);
    if (state.ready) input.current?.setSelectionRange(state.draft.start, state.draft.end);
  }, [owner, key, entry.ready]);
  useLayoutEffect(() => { conversation.current = box.current?.closest<HTMLDivElement>('.chat-pane') ?? null; }, []);
  const focus = () => input.current?.focus({ preventScroll: true });
  const keepFocus = (event: PointerEvent) => { if (touch && document.activeElement === input.current) event.preventDefault(); };
  const send = () => c.send(() => {
    const state = owner.get(key);
    if (touch && c.isCurrent() && !state.composing && !state.draft.text && document.activeElement === input.current) input.current?.blur();
  }, () => { if (c.isCurrent()) focus(); });
  const onSelect = () => {
    const node = input.current, state = owner.get(key);
    if (!node || !state.ready) return;
    if (node.selectionStart !== state.draft.start || node.selectionEnd !== state.draft.end) owner.change(key, { start: node.selectionStart, end: node.selectionEnd });
  };
  const onPaste = (event: ClipboardEvent) => {
    const files = extractPastedImages(event.clipboardData);
    if (!files.length) return;
    event.preventDefault(); if (owner.get(key).ready) void c.addFiles(files);
  };
  return <div className="chat-composer" data-pc={pc || undefined} data-reload-clean>
    <DraftAttachmentList files={draft.files} isDisabled={!entry.ready}
      onRemove={index => owner.change(key, { files: owner.get(key).draft.files.filter((_, i) => i !== index) })} />
    <div className="compose-row" ref={box} data-pc={pc || undefined} data-filled={draft.text !== '' || undefined}>
      {c.target.kind === 'new' && <div className="compose-project-line"><ProjectChoice project={c.target.project} /></div>}
      <div className="compose-controls">
        <div className="compose-attach"><ChatFileInput isDisabled={!entry.ready} onFiles={files => { void c.addFiles(files); }} /></div>
        <div className="compose-box" onCompositionStart={() => owner.patch(key, { composing: true })} onCompositionEnd={() => owner.patch(key, { composing: false })}
          onSelect={onSelect} onPaste={onPaste}>
          {draft.edit && <div className="compose-edit-cancel"><IconButton icon="x" label={t('수정 닫기')} isDisabled={!entry.ready || !!draft.editRequest}
            onPointerDownCapture={keepFocus} onPress={() => { owner.change(key, { edit: undefined }); focus(); }} /></div>}
          <MultilineInput label={t('메시지 (32 KiB)')} rows={1} inputRef={input} value={draft.text} isDisabled={!entry.ready}
            placeholder={c.environment.pendingChoice ? t('글을 보내면 결정 카드가 닫힙니다') : ''}
            error={entry.error} onChange={text => owner.change(key, { text })}
            onKeyDown={event => {
              if (event.key === 'Enter' && event.ctrlKey && !event.nativeEvent.isComposing && !owner.get(key).composing) {
                event.preventDefault(); void send();
              } else event.continuePropagation();
            }} />
          <div className="compose-model">{c.settings && <ChatModelPicker state={c.model} settings={c.settings} providers={c.providers}
            context={c.room} scope={key} visible={c.session.active} composeRef={box} inputRef={input} conversationRef={conversation} />}</div>
        </div>
        <div className="compose-action"><ComposerAction composer={c} pc={pc} send={send} keepFocus={keepFocus} /></div>
      </div>
    </div>
    {!entry.ready && entry.error && <SmallLabelButton onPress={() => { void owner.load(key); }}>{t('다시 시도')}</SmallLabelButton>}
    {c.settingsRead.error && <small className="compose-feedback" role="alert">{c.settingsRead.error}</small>}
  </div>;
}
function ComposerAction({ composer: c, pc, send, keepFocus }: { composer: Composer; pc: boolean; send: () => Promise<void>; keepFocus: (event: PointerEvent) => void }) {
  const { entry, environment } = c, { draft } = entry;
  const pending = draft.requests.some(request => request.state !== 'rejected');
  const empty = !draft.text.trim() && !draft.files.length && !pending && !draft.editRequest;
  const disabled = !entry.ready || entry.busy || pending || environment.accepted || environment.stopping || !!environment.pendingChoice && !!draft.edit;
  return <>
    {pc && <ChatContextGauge model={c.model.model} models={c.settings?.models ?? {}} context={c.room} shape="circle">{null}</ChatContextGauge>}
    <StopAction composer={c} empty={empty}>
      <IconButton icon="arrowUp" className="compose-send" label={pending ? t('앞 메시지의 전송 결과를 먼저 확인하세요') : t('보내기 (Ctrl+Enter)')}
        isDisabled={empty || disabled} onPointerDownCapture={keepFocus} onPress={() => { void send(); }} />
    </StopAction>
  </>;
}
