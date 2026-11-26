import { useLayoutEffect, useRef, useState } from 'react';
import type { PointerEvent } from 'react';
import { Label, Slider, SliderTrack, SliderThumb, SliderOutput, Button as AriaButton } from 'react-aria-components';
import type { KeyboardEvent as AriaKeyboardEvent } from 'react-aria-components';
import { t } from '../../app/language';
import { useOptionalReload } from '../../header/ReloadBoundary';
import { TextInput } from '../../parts/controls';
import { useCommitHandlers } from '../settings/fields';
import { hexOf, hsvOf } from './calc/colors';
import type { HSV } from './calc/colors';

export function useTextCommit(commit: (source: 'enter' | 'blur') => void) {
  const handlers = useCommitHandlers(commit);
  return {
    ...handlers,
    onKeyDown: (event: AriaKeyboardEvent) => {
      handlers.onKeyDown(event);
      if (!event.isDefaultPrevented()) event.continuePropagation();
    },
  };
}

export type UpdateResult = 'ok' | 'cycle' | 'failed';
export type Channel = 'h' | 's' | 'v';
export type ColorInputDraft = {
  hex?: string;
  hexError?: string;
  nums?: Partial<Record<Channel, string>>;
  numErrors?: Partial<Record<Channel, string>>;
};
type AppliedColor = { value: string; hsv: HSV; hex: string };

export function hasColorDraft(draft: ColorInputDraft | undefined) {
  if (!draft) return false;
  return draft.hex !== undefined || Object.values(draft.nums ?? {}).some(value => value !== undefined);
}
export function hasColorError(draft: ColorInputDraft | undefined) {
  if (!draft) return false;
  return Boolean(draft.hexError) || Object.values(draft.numErrors ?? {}).some(Boolean);
}
function hasNumericDraft(draft: ColorInputDraft | undefined) {
  if (!draft) return false;
  return Object.values(draft.nums ?? {}).some(value => value !== undefined)
    || Object.values(draft.numErrors ?? {}).some(Boolean);
}
function validHex(value: string | undefined) {
  return value?.match(/^#[\da-f]{6}$/i)?.[0];
}
function parseChannel(raw: string, max: number): number | null {
  const trimmed = raw.trim();
  if (!/^\d+$/.test(trimmed)) return null;
  const parsed = Number(trimmed);
  return Number.isSafeInteger(parsed) && parsed >= 0 && parsed <= max ? parsed : null;
}
function channelAmount(hsv: HSV, key: Channel) {
  return Math.round(key === 'h' ? hsv.h : hsv[key] * 100);
}
const channelMax: Record<Channel, number> = { h: 360, s: 100, v: 100 };

function resolveChannelDrafts(draft: ColorInputDraft, baseHex: string) {
  const numErrors: Partial<Record<Channel, string>> = { ...draft.numErrors };
  const nextHsv = hsvOf(baseHex);
  let invalid = false, changed = false;
  for (const key of ['h', 's', 'v'] as const) {
    const raw = draft.nums?.[key];
    if (raw === undefined) continue;
    changed = true;
    const parsed = parseChannel(raw, channelMax[key]);
    if (parsed === null) { invalid = true; numErrors[key] = t('0~{0} 정수를 입력하세요.', channelMax[key]); }
    else { nextHsv[key] = key === 'h' ? parsed : parsed / 100; delete numErrors[key]; }
  }
  return { invalid, changed, numErrors, value: hexOf(nextHsv) };
}

export function resolveColorDraft(draft: ColorInputDraft | undefined, baseHex: string): {
  value?: string; nextDraft?: ColorInputDraft; invalid: boolean;
} {
  if (!draft || !hasColorDraft(draft)) return { invalid: hasColorError(draft), nextDraft: draft };
  const hexValid = draft.hex === undefined ? undefined : validHex(draft.hex);
  const hexInvalid = draft.hex !== undefined && !hexValid;
  const hexError = hexInvalid ? t('#RRGGBB 형식으로 입력하세요.') : undefined;
  const startHex = hexValid ?? validHex(baseHex) ?? '#000000';
  const channels = resolveChannelDrafts(draft, startHex);
  if (hexInvalid || channels.invalid) {
    return { invalid: true, nextDraft: { ...draft, hexError, numErrors: channels.numErrors } };
  }
  return { invalid: false, value: channels.changed ? channels.value : startHex };
}

export function ColorRange({ label, value, max = 100, onChange, onChangeEnd }: {
  label: string; value: number; max?: number; onChange: (value: number) => void; onChangeEnd?: (value: number) => void;
}) {
  return <Slider className="theme-range" minValue={0} maxValue={max} step={1} value={value} onChange={onChange} onChangeEnd={onChangeEnd}>
    <Label>{label}</Label><SliderTrack className="theme-range-track"><SliderThumb className="theme-range-thumb" /></SliderTrack>
    <SliderOutput>{({ state }) => state.getThumbValue(0) + (max === 100 ? '%' : '°')}</SliderOutput>
  </Slider>;
}
function ColorArea({ hsv, onChange, onChangeEnd, onCancel }: {
  hsv: HSV; onChange: (next: HSV) => void; onChangeEnd: (next: HSV) => void; onCancel: () => void;
}) {
  const ref = useRef<HTMLDivElement>(null), holding = useRef<number | null>(null), latest = useRef(hsv);
  useLayoutEffect(() => {
    latest.current = hsv;
    const style = ref.current?.style;
    style?.setProperty('--theme-hue', String(hsv.h));
    style?.setProperty('--theme-saturation', hsv.s * 100 + '%');
    style?.setProperty('--theme-value', (1 - hsv.v) * 100 + '%');
  }, [hsv]);
  const pick = (event: PointerEvent<HTMLDivElement>): HSV | null => {
    const box = event.currentTarget.getBoundingClientRect(), clamp = (v: number) => Math.max(0, Math.min(1, v));
    if (!box.width || !box.height) return null;
    return { ...hsv, s: clamp((event.clientX - box.left) / box.width), v: 1 - clamp((event.clientY - box.top) / box.height) };
  };
  return <div ref={ref} className="theme-color-area" aria-hidden="true" onPointerDown={event => {
    if (event.button !== 0) return;
    event.preventDefault(); holding.current = event.pointerId; event.currentTarget.setPointerCapture(event.pointerId);
    const next = pick(event);
    if (next) { latest.current = next; onChange(next); }
  }} onPointerMove={event => {
    if (holding.current !== event.pointerId) return;
    const next = pick(event);
    if (next) { latest.current = next; onChange(next); }
  }} onPointerUp={event => {
    if (holding.current !== event.pointerId) return;
    holding.current = null;
    const next = pick(event) ?? latest.current;
    latest.current = next; onChangeEnd(next);
  }} onPointerCancel={event => {
    if (holding.current !== event.pointerId) return;
    holding.current = null; onCancel();
  }} onLostPointerCapture={() => { holding.current = null; }}><i /></div>;
}
function ChannelRow({ label, max, amount, draft, error, onSlide, onSlideEnd, onDraftChange, onCommit }: {
  label: string; max: number; amount: number; draft: string | undefined; error: string;
  onSlide: (value: number) => void; onSlideEnd: (value: number) => void;
  onDraftChange: (raw: string) => void; onCommit: (source: 'enter' | 'blur') => void;
}) {
  const handlers = useTextCommit(onCommit), moved = useRef(false);
  return <div className="theme-color-row">
    <ColorRange label={label} max={max} value={amount}
      onChange={value => { moved.current = true; onSlide(value); }}
      onChangeEnd={value => { if (!moved.current) return; moved.current = false; onSlideEnd(value); }} />
    <TextInput label={t('{0} 값', label)} inputMode="numeric" value={draft ?? String(amount)}
      error={error || undefined} onChange={onDraftChange} {...handlers} />
  </div>;
}
function useColorDrafts({ value, savedValue, getDraft, setDraft, isCustom, choose, onDiscard }: {
  value: string; savedValue?: string;
  getDraft: () => ColorInputDraft | undefined; setDraft: (next: ColorInputDraft | undefined) => void;
  isCustom: boolean; choose: (value: string, commit: boolean) => UpdateResult; onDiscard: () => void;
}) {
  const initial = validHex(value) ?? '#000000';
  const committed = validHex(savedValue ?? value) ?? '#000000';
  const [applied, setApplied] = useState<AppliedColor>(() => ({ value, hsv: hsvOf(initial), hex: initial }));
  const appliedRef = useRef(applied), hexPreviewedRef = useRef(false);
  const reload = useOptionalReload(), reloadBusy = useRef(false);
  useLayoutEffect(() => { appliedRef.current = applied; reloadBusy.current = Boolean(reload?.busy); });
  if (applied.value !== value) setApplied({ value, hsv: hsvOf(initial), hex: initial });
  const syncApplied = (next: AppliedColor) => { appliedRef.current = next; setApplied(next); };
  const resetToSaved = () => {
    hexPreviewedRef.current = false;
    syncApplied({ value: savedValue ?? value, hsv: hsvOf(committed), hex: committed });
    setDraft(undefined);
  };
  const applyColor = (nextHex: string, nextHsv: HSV, commit: boolean) => {
    const res = choose(nextHex, commit);
    if (res === 'ok') {
      if (commit) hexPreviewedRef.current = false;
      syncApplied({ value: nextHex, hsv: nextHsv, hex: nextHex });
      setDraft(undefined);
    } else if (res === 'failed') resetToSaved();
    return res;
  };
  const discardHexPreview = () => {
    if (!isCustom || !hexPreviewedRef.current) return;
    onDiscard(); hexPreviewedRef.current = false;
    syncApplied({ value: savedValue ?? value, hsv: hsvOf(committed), hex: committed });
  };
  const changeHex = (hex: string) => {
    const current = getDraft(), valid = validHex(hex), savedHex = validHex(savedValue ?? value);
    const sameSaved = Boolean(valid && isCustom && savedHex && valid.toLowerCase() === savedHex.toLowerCase());
    if (hasNumericDraft(current)) {
      discardHexPreview();
      setDraft({ ...current, hex: sameSaved ? undefined : hex, hexError: undefined });
      return;
    }
    if (sameSaved && savedHex) {
      discardHexPreview();
      syncApplied({ value: savedValue ?? value, hex: savedHex, hsv: hsvOf(savedHex) });
      setDraft(undefined);
      return;
    }
    if (valid && choose(valid, false) === 'ok') {
      if (isCustom) hexPreviewedRef.current = true;
      syncApplied({ value: valid, hex: valid, hsv: hsvOf(valid) });
      setDraft(isCustom ? { hex: valid } : undefined);
      return;
    }
    discardHexPreview();
    setDraft({ ...current, hex, hexError: undefined });
  };
  // Channel drafts resolve against the saved color on custom themes and the applied color on built-in edits.
  const draftBase = () => (isCustom ? committed : appliedRef.current.hex);
  const commitDraft = (source: 'enter' | 'blur') => {
    if (source === 'blur' && reloadBusy.current) return;
    const current = getDraft();
    if (!hasColorDraft(current)) return;
    const settled = resolveColorDraft(current, draftBase());
    if (settled.invalid) { discardHexPreview(); setDraft(settled.nextDraft); return; }
    if (settled.value === undefined) return;
    applyColor(settled.value, hsvOf(settled.value), true);
  };
  const changeChannel = (key: Channel, raw: string) => {
    const current = getDraft();
    // With a hex draft the channel is resolved against that hex, so a typed channel value always stays a draft.
    const nextValue = current?.hex === undefined && raw === String(channelAmount(hsvOf(draftBase()), key)) ? undefined : raw;
    setDraft({
      ...current,
      nums: { ...current?.nums, [key]: nextValue },
      numErrors: { ...current?.numErrors, [key]: undefined },
    });
  };
  return { applied, appliedRef, resetToSaved, applyColor, changeHex, changeChannel, commitDraft };
}
export function ColorControls({ value, savedValue, draft, getDraft, setDraft, colors, isCustom, choose, onDiscard }: {
  value: string; savedValue?: string; draft?: ColorInputDraft;
  getDraft: () => ColorInputDraft | undefined; setDraft: (next: ColorInputDraft | undefined) => void;
  colors: string[]; isCustom: boolean;
  choose: (value: string, commit: boolean) => UpdateResult; onDiscard: () => void;
}) {
  const state = useColorDrafts({ value, savedValue, getDraft, setDraft, isCustom, choose, onDiscard });
  const hexHandlers = useTextCommit(state.commitDraft);
  return <div className="theme-color-controls">
    <div className="theme-palette-colors">{colors.map((color, i) => <ColorChoice key={color} color={color} label={t('색 {0}', i + 1)}
      onPress={() => { state.applyColor(color, hsvOf(color), true); }} />)}</div>
    <ColorArea hsv={state.applied.hsv}
      onChange={hsv => { state.applyColor(hexOf(hsv), hsv, false); }}
      onChangeEnd={hsv => { state.applyColor(hexOf(hsv), hsv, true); }}
      onCancel={() => { onDiscard(); state.resetToSaved(); }} />
    {([['h', t('색상'), 360], ['s', t('채도'), 100], ['v', t('명도'), 100]] as const).map(([key, name, max]) => {
      const amount = channelAmount(state.applied.hsv, key);
      const slide = (next: number, commit: boolean) => {
        if (!Number.isFinite(next)) return;
        const nextHsv = { ...state.appliedRef.current.hsv, [key]: key === 'h' ? next : next / 100 };
        state.applyColor(hexOf(nextHsv), nextHsv, commit);
      };
      return <ChannelRow key={key} label={name} max={max} amount={amount} draft={draft?.nums?.[key]} error={draft?.numErrors?.[key] ?? ''}
        onSlide={next => slide(next, false)} onSlideEnd={next => slide(next, true)}
        onDraftChange={raw => state.changeChannel(key, raw)}
        onCommit={state.commitDraft} />;
    })}
    <TextInput label={t('16진수')} value={draft?.hex ?? state.applied.hex} maxLength={7} autoComplete="off" spellCheck="false"
      error={draft?.hexError || undefined} {...hexHandlers} onChange={state.changeHex} />
  </div>;
}
function ColorChoice({ color, label, onPress }: { color: string; label: string; onPress: () => void }) {
  const ref = useRef<HTMLButtonElement>(null);
  useLayoutEffect(() => { ref.current?.style.setProperty('background', color); }, [color]);
  return <AriaButton ref={ref} className="theme-color-choice" aria-label={label} aria-description={color} onPress={onPress} />;
}
