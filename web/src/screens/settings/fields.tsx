import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import type { KeyboardEvent, ReactNode } from 'react';
import { Input, Label, TextField, Slider, SliderTrack, SliderThumb, SliderFill, SliderOutput } from 'react-aria-components';
import { t } from '../../app/language';
import { Icon, SmallLabelButton, TimeTag } from '../../parts/controls';
import { useDataSelector } from '../../data';
import { useSettings } from './contract';
import { isActiveSave } from './SettingsController';
import type { SaveSpec } from './types';

export function SettingsTime({ at }: { at?: string | null }) {
  const visible = useDataSelector(state => state.visible), [now, setNow] = useState(Date.now);
  useEffect(() => {
    if (!visible) return;
    const timer = setInterval(() => setNow(Date.now()), 60_000);
    return () => clearInterval(timer);
  }, [visible]);
  return <TimeTag at={at ?? undefined} now={now} />;
}
export function SaveState({ id }: { id: string }) {
  const { controller, snapshot } = useSettings(), entry = snapshot.saves.get(id);
  if (!entry) return null;
  if (entry.phase === 'pending' || entry.phase === 'saving') return <span role="status" aria-label={t('저장 중')} title={t('저장 중')} className="settings-saving"><Icon name="spinner" className="control-spin" /></span>;
  return entry.error ? <p role="alert" id={`${id}-error`} className="settings-error">{entry.error}
    {entry.phase === 'conflict'
      ? <SmallLabelButton onPress={() => { void controller.reloadConflict(id); }}>{t('새로고침')}</SmallLabelButton>
      : entry.phase === 'error' && <SmallLabelButton onPress={() => controller.retry(id)}>{t('다시 시도')}</SmallLabelButton>}
  </p> : null;
}
export function Section({ id, title, description, children, actions }: { id: string; title: string; description?: string; children: ReactNode; actions?: ReactNode }) {
  return <section className="settings-section" id={id}><div className="settings-section-head"><h2>{title}</h2>{actions}</div>{description && <p>{description}</p>}{children}</section>;
}
export function isCommitEnter(event: KeyboardEvent, composing: boolean) {
  return event.key === 'Enter' && !event.repeat && !composing && !event.nativeEvent.isComposing && event.keyCode !== 229;
}
export function useCommitHandlers(onCommit: (source: 'enter' | 'blur') => void, { blur = true }: { blur?: boolean } = {}) {
  const composing = useRef(false);
  const pendingBlur = useRef(false);
  const focused = useRef(false);
  const mounted = useRef(true);
  const commitRef = useRef(onCommit);
  useLayoutEffect(() => { commitRef.current = onCommit; });
  useEffect(() => {
    mounted.current = true;
    return () => { mounted.current = false; };
  }, []);
  return {
    onFocus: () => {
      focused.current = true;
      pendingBlur.current = false;
    },
    onCompositionStart: () => {
      composing.current = true;
      pendingBlur.current = false;
    },
    onCompositionEnd: () => {
      composing.current = false;
      if (!blur || !pendingBlur.current) return;
      pendingBlur.current = false;
      commitRef.current('blur');
      queueMicrotask(() => {
        if (mounted.current && !focused.current && !composing.current) commitRef.current('blur');
      });
    },
    onKeyDown: (event: KeyboardEvent) => {
      pendingBlur.current = false;
      if (!isCommitEnter(event, composing.current)) return;
      event.preventDefault();
      commitRef.current('enter');
    },
    onBlur: () => {
      const wasComposing = composing.current;
      focused.current = false;
      composing.current = false;
      if (!blur) { pendingBlur.current = false; return; }
      pendingBlur.current = wasComposing;
      commitRef.current('blur');
    },
  };
}
export type CommitFieldOptions = {
  id: string;
  saved: string;
  validate?: (raw: string) => string;
  same?: (raw: string, saved: string) => boolean;
  samePending?: (raw: string, payload: Record<string, unknown>) => boolean;
  spec: (raw: string) => SaveSpec;
  trimClean?: boolean;
};
function activeAction(active: { phase: string; error: string; payload: Record<string, unknown> } | undefined, raw: string, source: 'enter' | 'blur',
  samePending?: (raw: string, payload: Record<string, unknown>) => boolean) {
  if (!active || !samePending?.(raw, active.payload)) return 'proceed';
  if (isActiveSave(active)) return 'attach';
  if (source === 'blur' && active.phase === 'invalid' && !active.error) return 'skip';
  return 'proceed';
}
export function useCommitField({ id, saved, validate, same, samePending, spec, trimClean }: CommitFieldOptions) {
  const { controller, snapshot } = useSettings();
  const draft = controller.form<string>(id);
  const value = draft ? draft.value : saved;
  const entry = snapshot.saves.get(id);
  const liveError = draft && validate ? validate(draft.value) : '';
  const error = liveError || (entry?.phase === 'invalid' ? entry.error : '');
  const feedback = useFieldFeedback(id);

  const commit = (source: 'enter' | 'blur') => {
    const current = controller.form<string>(id);
    if (!current) return;
    const raw = current.value;
    const action = activeAction(controller.getSnapshot().saves.get(id), raw, source, samePending);
    if (action === 'attach') { controller.attachForm(id, current.generation); return; }
    if (action === 'skip' || validate?.(raw)) return;
    if (!controller.isSending(id) && (same ? same(raw, saved) : raw === saved)) {
      controller.cancelPending(id);
      controller.clearForm(id);
      return;
    }
    const built = spec(raw);
    controller.schedule(id, {
      ...built,
      revertOnError: true,
      onSuccess: (result, formGeneration) => {
        if (formGeneration !== undefined) controller.clearForm(id, formGeneration);
        built.onSuccess?.(result, formGeneration);
      },
    });
  };
  const onChange = (next: string) => {
    const sending = controller.isSending(id);
    if (!sending && next === saved) {
      controller.cancelPending(id);
      controller.clearForm(id);
      return;
    }
    const clean = !sending && !!trimClean && (next === '' || !!next.trim()) && next.trim() === saved;
    if (clean || entry?.phase === 'invalid') controller.cancelPending(id);
    controller.edit(id, next, clean);
  };
  const handlers = useCommitHandlers(commit);
  return { value, error, feedback, onChange, handlers, commit };
}
/** Keeps raw invalid number/time input, unlike NumberField's normalized numeric value. */
export function RawField({ id, label, value, onChange, onFocus, onBlur, onKeyDown, onCompositionStart, onCompositionEnd, type = 'text', error, description, saveId }: {
  id: string; label: string; value: string; onChange: (value: string) => void;
  onFocus?: () => void; onBlur?: () => void; onKeyDown?: (event: KeyboardEvent<HTMLInputElement>) => void;
  onCompositionStart?: () => void; onCompositionEnd?: () => void;
  type?: 'text' | 'number' | 'time'; error?: string; description?: string; saveId?: string;
}) {
  const feedback = useFieldFeedback(saveId);
  return <TextField {...feedback} id={id} className="control-field" data-size="normal" isInvalid={!!error || feedback.isInvalid}>
    <Label className="control-label">{label}</Label>
    <Input type={type} value={value} onChange={event => onChange(event.currentTarget.value)}
      onFocus={onFocus} onBlur={onBlur} onKeyDown={onKeyDown} onCompositionStart={onCompositionStart} onCompositionEnd={onCompositionEnd}
      aria-invalid={!!error || feedback.isInvalid} aria-describedby={error ? `${id}-error` : feedback['aria-describedby']} className="control-input" />
    {description && <p className="control-description">{description}</p>}
    {error && <p role="alert" id={`${id}-error`} className="settings-error">{error}</p>}
  </TextField>;
}
export function useFieldFeedback(id?: string) {
  const { snapshot } = useSettings();
  const entry = snapshot.saves.get(id ?? '');
  const invalid = entry?.phase === 'error' || entry?.phase === 'conflict';
  return { isInvalid: invalid, 'aria-describedby': invalid ? `${id}-error` : undefined };
}
export function integerError(raw: string, min: number, max: number, error: string) {
  const number = Number(raw);
  return raw.trim() && Number.isInteger(number) && number >= min && number <= max ? '' : error;
}
export function Compaction({ value, onChange, onChangeEnd }: { value: number; onChange: (value: number) => void; onChangeEnd: (value: number) => void }) {
  return <Slider className="control-slider" minValue={50} maxValue={95} step={5} value={value} onChange={onChange} onChangeEnd={onChangeEnd}>
    <Label className="control-label">{t('압축 시작')}</Label>
    <SliderTrack className="control-slider-track">
      <div className="control-slider-rail" /><SliderFill className="control-slider-fill" style={{ height: 4 }} />
      <SliderThumb className="control-slider-thumb" />
    </SliderTrack>
    <SliderOutput>{({ state }) => `${state.getThumbValue(0)}%`}</SliderOutput>
  </Slider>;
}
