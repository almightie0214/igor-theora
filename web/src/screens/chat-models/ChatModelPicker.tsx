import { useCallback, useId, useLayoutEffect, useRef, useState } from 'react';
import { Popover as AriaPopover, ToggleButton, Tooltip, TooltipTrigger } from 'react-aria-components';
import { Button as AstryxButton } from '@astryxdesign/core/Button';
import { ChevronDown } from 'lucide-react';
import { t } from '../../app/language';
import { Button, Icon } from '../../parts/controls';
import { useMedia } from '../../shell/environment';
import { LayoutFocus } from '../../shell/LayoutFocus';
import { ModelReading } from './ModelReading';
import { ContextDisplay } from './ContextDisplay';
import { EffortSlider } from './EffortSlider';
import { ModelListPanel } from './ModelListPanel';
import { contextDisplay, effortDisplay, modelOptions } from './model-calc';
import type { ChatContext, ModelProvider, ModelSettings } from './types';
import type { useChatModelState } from './useChatModelState';
import { useModelDismissal, useModelDock, useModelKeyboard } from './useModelSurface';
import type { ModelComposerRefs } from './useModelSurface';
import '../../parts/surfaces/surfaces.css';
import './model-picker.css';

function promoteNative(node: HTMLElement | null) {
  if (node) { node.setAttribute('popover', 'manual'); node.showPopover(); }
}

export type ChatModelStateResult = ReturnType<typeof useChatModelState>;
export type ChatModelPickerProps = ModelComposerRefs & {
  state: ChatModelStateResult;
  settings: ModelSettings;
  providers: readonly ModelProvider[];
  context?: ChatContext | null;
  /** Cumulative usage of the chat, read under the context reading. */
  usage?: string;
  /** Stable chat/source identity. Hiding the composer closes without focusing its hidden trigger. */
  scope: string;
  visible: boolean;
};

export function ChatModelPicker(props: ChatModelPickerProps) {
  const { state, settings, context, scope, visible, inputRef } = props;
  const touch = useMedia('(hover: none), (pointer: coarse)');
  const narrow = useMedia('(width < 689px)'), pc = !touch && !narrow;
  const identity = `${scope}:${visible}`;
  const [surface, setSurface] = useState({ identity, open: false, list: false, pc });
  // Retire an open visit synchronously; it must not reopen when a hidden composer returns.
  if (surface.identity !== identity) setSurface({ identity, open: false, list: false, pc });
  else if (surface.pc !== pc) setSurface({ ...surface, pc, list: surface.list || !surface.pc });
  const open = visible && surface.identity === identity && surface.open;
  const button = useRef<HTMLButtonElement>(null), surfaceRef = useRef<HTMLElement>(null);
  const keyboard = useModelKeyboard(inputRef);
  const description = useId();
  useLayoutEffect(() => {
    // React Aria filters aria-invalid on buttons; expose the failed field on the actual trigger.
    if (state.error) button.current?.setAttribute('aria-invalid', 'true');
    else button.current?.removeAttribute('aria-invalid');
  }, [state.error, visible]);
  const close = (restore = true) => {
    if (restore && visible) button.current?.focus({ preventScroll: true });
    setSurface(current => ({ ...current, open: false, list: false }));
  };
  const toggle = () => {
    if (open) { close(); return; }
    keyboard.measure();
    if (touch) inputRef.current?.blur();
    setSurface({ identity, open: true, list: false, pc });
  };
  const display = contextDisplay(state.model, settings.models, context, t);
  const model = state.model;
  const triggerText = model ? model.model + (model.effort ? ` · ${model.effort}` : '') : t('모델 선택');
  return <span className="chat-model-picker" data-pc={pc || undefined} hidden={!visible}
    onPointerDownCapture={keyboard.measure}>
    {visible && <AstryxButton ref={button} variant="ghost" size="sm" className="chat-model-trigger"
      isDisabled={!model} label={display.modelLabel} tooltip={display.modelLabel}
      endContent={<ChevronDown size={14} />}
      aria-expanded={open} aria-haspopup="dialog" aria-describedby={description}
      onClick={toggle}
      onKeyDown={event => {
        if (event.nativeEvent.isComposing) return;
        if (event.key === 'Escape' && open) { event.preventDefault(); event.stopPropagation(); close(); }
        if (event.key === 'ArrowDown' || event.key === 'ArrowUp') { event.preventDefault(); if (!open) toggle(); }
      }}>
      {triggerText}
    </AstryxButton>}
    <span id={description} className="chat-model-feedback">
      {state.saving > 0 && <span role="status" aria-label={t('저장 중')}><Icon name="spinner" className="control-spin" /></span>}
      {state.note && <small>{t(state.note)}</small>}
      {state.error && <small role="alert">{state.error.message}</small>}
    </span>
    {open && <ModelReading mode={`${pc}:${touch}`} docked={touch} surface={surfaceRef}>
      <PickerSurface {...props} pc={pc} touch={touch} button={button} surfaceRef={surfaceRef} keyboard={keyboard.height}
        listOpen={surface.list} setListOpen={list => setSurface(current => ({ ...current, list }))} close={close} />
    </ModelReading>}
  </span>;
}

// IconToggle's tooltip has no top-layer ref; keep the shared control skin and Aria behavior.
function FastButton({ selected, onChange }: { selected: boolean; onChange: () => void }) {
  const label = t('Fast: 추가 사용량이 생길 수 있습니다.');
  return <TooltipTrigger delay={300}>
    <ToggleButton className="control-button control-icon-button control-toggle chat-model-fast" aria-label={label}
      data-layout-focus="fast" isSelected={selected} onChange={onChange}><Icon name="zap" /></ToggleButton>
    <Tooltip className="control-tooltip chat-model-tip" ref={promoteNative}>{label}</Tooltip>
  </TooltipTrigger>;
}

type SurfaceProps = ChatModelPickerProps & {
  pc: boolean; touch: boolean; button: React.RefObject<HTMLButtonElement | null>; surfaceRef: React.RefObject<HTMLElement | null>;
  keyboard: React.RefObject<number>; listOpen: boolean; setListOpen: (open: boolean) => void;
  close: (restore?: boolean) => void;
};

function PickerSurface(props: SurfaceProps) {
  const { pc, touch, state, settings, providers, context, button, surfaceRef, inputRef, composeRef, listOpen, setListOpen, close } = props;
  const search = useRef<HTMLInputElement>(null), name = useRef<HTMLButtonElement>(null);
  const firstMode = useRef({ pc, touch });
  const listID = useId();
  // SurfacePopover has no public ref. Use its React Aria owner and shared skin directly
  // to promote this exact element to the native top layer, without a second dismissal owner.
  const mount = useCallback((node: HTMLElement | null) => {
    surfaceRef.current = node;
    promoteNative(node);
  }, [surfaceRef]);
  useModelDock(true, touch, props, surfaceRef, props.keyboard);
  useLayoutEffect(() => {
    if (firstMode.current.touch) return;
    if (!firstMode.current.pc) search.current?.focus({ preventScroll: true });
    else (surfaceRef.current?.querySelector<HTMLElement>('input[type=range]') || name.current)?.focus({ preventScroll: true });
  }, [surfaceRef]);
  useLayoutEffect(() => {
    if ((!pc || listOpen) && document.activeElement === name.current) search.current?.focus({ preventScroll: true });
  }, [pc, listOpen]);
  useModelDismissal(surfaceRef, button, inputRef, close);
  const escapeList = () => {
    if (!pc) { close(); return; }
    name.current?.focus({ preventScroll: true }); setListOpen(false);
  };
  return <AriaPopover ref={mount} isOpen isNonModal triggerRef={pc ? composeRef : button}
    onOpenChange={value => { if (!value) close(false); }} shouldCloseOnInteractOutside={target => !button.current?.contains(target)}
    placement={pc ? 'top end' : 'top start'} offset={8} containerPadding={8} shouldFlip={!pc} maxHeight={pc || touch ? undefined : 360}
    className="surface-popover chat-model-surface" data-pc={pc || undefined} data-docked={touch || undefined}>
    <ModelControls pc={pc} state={state} settings={settings} context={context} usage={props.usage} name={name} search={search} listID={listID} listOpen={listOpen}
      onToggle={() => { if (listOpen) escapeList(); else setListOpen(true); }} />
    <div id={listID} className="chat-model-list-surface" hidden={pc && !listOpen}>
      <ModelListPanel groups={modelOptions(providers, settings.models, state.model)} pc={pc} inputRef={search}
        onSelect={target => { state.selectModel(target); close(); }} onEscape={escapeList} />
    </div>
  </AriaPopover>;
}

type ControlsProps = Pick<SurfaceProps, 'pc' | 'state' | 'settings' | 'context' | 'usage' | 'listOpen'> & {
  name: React.RefObject<HTMLButtonElement | null>; search: React.RefObject<HTMLInputElement | null>; listID: string; onToggle: () => void;
};
function ModelControls({ pc, state, settings, context, usage, name, search, listID, listOpen, onToggle }: ControlsProps) {
  const display = effortDisplay(settings.models, state.model);
  const modelName = state.model?.model || t('모델 선택');
  const mode = JSON.stringify([pc, display.levels, display.disabled, Boolean(display.fast)]);
  return <LayoutFocus mode={mode} resolve={(snapshot, root) => {
    const effort = snapshot.key === 'effort' ? root.querySelector<HTMLElement>('[data-layout-focus=effort] :is(input,button):not(:disabled)') : null;
    return effort || (pc ? name.current : search.current);
  }}><div className="chat-model-settings" role="dialog" aria-label={t('모델 선택')}>
    <ContextDisplay model={state.model} models={settings.models} context={context} />
    {usage && <small className="chat-model-usage">{usage}</small>}
    <EffortSlider pc={pc} display={display} value={state.model?.effort || ''} onCommit={state.selectEffort}
      modelTrigger={<TooltipTrigger delay={300}><Button ref={name} className="chat-model-name-trigger" aria-expanded={pc && listOpen} aria-controls={listID} onPress={onToggle}>
        {modelName}
      </Button><Tooltip className="control-tooltip chat-model-tip" ref={promoteNative}>{modelName}</Tooltip></TooltipTrigger>} />
    {display.fast && <FastButton selected={display.fastOn} onChange={state.toggleFast} />}
    {display.savedTier && <small>{t('저장 선택 {0}', display.savedTier)}{display.fast && <> · {t('Fast 아님')}</>}</small>}
  </div></LayoutFocus>;
}
