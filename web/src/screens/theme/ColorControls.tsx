import { useLayoutEffect, useRef, useState } from 'react';
import type { PointerEvent } from 'react';
import { Label, Slider, SliderTrack, SliderThumb, SliderOutput, Button as AriaButton } from 'react-aria-components';
import { t } from '../../app/language';
import { useOptionalReload, useReloadDraft } from '../../header/ReloadBoundary';
import { TextInput } from '../../parts/controls';
import { useCommitHandlers } from '../settings/fields';
import { hexOf, hsvOf } from './calc/colors';
import type { HSV } from './calc/colors';

export type UpdateResult = 'ok' | 'cycle' | 'failed';
type Channel = 'h' | 's' | 'v';
type AppliedColor = { value: string; hsv: HSV; hex: string };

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
  const handlers = useCommitHandlers(onCommit), moved = useRef(false);
  return <div className="theme-color-row">
    <ColorRange label={label} max={max} value={amount}
      onChange={value => { moved.current = true; onSlide(value); }}
      onChangeEnd={value => { if (!moved.current) return; moved.current = false; onSlideEnd(value); }} />
    <TextInput label={t('{0} 값', label)} inputMode="numeric" value={draft ?? String(amount)}
      error={error || undefined} onChange={onDraftChange} {...handlers} />
  </div>;
}
function useColorDrafts({ value, savedValue, isCustom, choose, onDiscard }: {
  value: string; savedValue?: string; isCustom: boolean;
  choose: (value: string, commit: boolean) => UpdateResult; onDiscard: () => void;
}) {
  const initial = validHex(value) ?? '#000000';
  const committed = validHex(savedValue ?? value) ?? '#000000';
  const [applied, setApplied] = useState<AppliedColor>(() => ({ value, hsv: hsvOf(initial), hex: initial }));
  const [hexDraft, setHexDraft] = useState<string | undefined>(undefined);
  const [hexError, setHexError] = useState('');
  const [numDrafts, setNumDrafts] = useState<Partial<Record<Channel, string>>>({});
  const [numErrors, setNumErrors] = useState<Partial<Record<Channel, string>>>({});
  const appliedRef = useRef(applied), hexDraftRef = useRef(hexDraft), numDraftsRef = useRef(numDrafts);
  const hexPreviewedRef = useRef(false), reload = useOptionalReload(), reloadBusy = useRef(false);
  useLayoutEffect(() => {
    appliedRef.current = applied; hexDraftRef.current = hexDraft;
    numDraftsRef.current = numDrafts; reloadBusy.current = Boolean(reload?.busy);
  });
  if (applied.value !== value) {
    setApplied({ value, hsv: hsvOf(initial), hex: initial });
    setHexDraft(undefined); setHexError(''); setNumDrafts({}); setNumErrors({});
  }
  useReloadDraft(() => {
    if (hexDraft !== undefined) return true;
    return (['h', 's', 'v'] as const).some(key => {
      const draft = numDrafts[key];
      if (draft === undefined) return false;
      const parsed = parseChannel(draft, key === 'h' ? 360 : 100);
      return parsed === null || parsed !== channelAmount(applied.hsv, key);
    });
  });
  const syncApplied = (next: AppliedColor) => { appliedRef.current = next; setApplied(next); };
  const syncHexDraft = (next: string | undefined) => { hexDraftRef.current = next; setHexDraft(next); };
  const clearNumDrafts = () => { numDraftsRef.current = {}; setNumDrafts({}); setNumErrors({}); };
  const resetToSaved = () => {
    hexPreviewedRef.current = false;
    syncApplied({ value: savedValue ?? value, hsv: hsvOf(committed), hex: committed });
    syncHexDraft(undefined); setHexError(''); clearNumDrafts();
  };
  const applyColor = (nextHex: string, nextHsv: HSV, commit: boolean) => {
    const res = choose(nextHex, commit);
    if (res === 'ok') {
      if (commit) hexPreviewedRef.current = false;
      syncApplied({ value: nextHex, hsv: nextHsv, hex: nextHex });
      syncHexDraft(undefined); setHexError(''); clearNumDrafts();
    } else if (res === 'failed') resetToSaved();
    return res;
  };
  const changeHex = (hex: string) => {
    setHexError('');
    const valid = validHex(hex), savedHex = validHex(savedValue ?? value);
    if (valid && isCustom && savedHex && valid.toLowerCase() === savedHex.toLowerCase()) {
      if (hexPreviewedRef.current) { onDiscard(); hexPreviewedRef.current = false; }
      syncApplied({ value: savedValue ?? value, hex: savedHex, hsv: hsvOf(savedHex) });
      syncHexDraft(undefined); clearNumDrafts();
      return;
    }
    if (valid && choose(valid, false) === 'ok') {
      if (isCustom) hexPreviewedRef.current = true;
      syncApplied({ value: valid, hex: valid, hsv: hsvOf(valid) });
      syncHexDraft(isCustom ? valid : undefined); clearNumDrafts();
      return;
    }
    if (isCustom && hexPreviewedRef.current) {
      onDiscard(); hexPreviewedRef.current = false;
      syncApplied({ value: savedValue ?? value, hex: committed, hsv: hsvOf(committed) });
    }
    syncHexDraft(hex);
  };
  const commitHex = (source: 'enter' | 'blur') => {
    if (source === 'blur' && reloadBusy.current) return;
    const raw = hexDraftRef.current;
    if (raw === undefined) return;
    const valid = validHex(raw);
    if (!valid) { setHexError(t('#RRGGBB 형식으로 입력하세요.')); return; }
    setHexError('');
    applyColor(valid, hsvOf(valid), isCustom);
  };
  const changeChannel = (key: Channel, raw: string) => {
    setNumErrors(prev => ({ ...prev, [key]: '' }));
    const next = { ...numDraftsRef.current, [key]: raw === String(channelAmount(appliedRef.current.hsv, key)) ? undefined : raw };
    numDraftsRef.current = next; setNumDrafts(next);
  };
  const commitChannel = (key: Channel, max: number, source: 'enter' | 'blur') => {
    if (source === 'blur' && reloadBusy.current) return;
    const raw = numDraftsRef.current[key];
    if (raw === undefined) return;
    const parsed = parseChannel(raw, max);
    if (parsed === null) { setNumErrors(prev => ({ ...prev, [key]: t('0~{0} 정수를 입력하세요.', max) })); return; }
    setNumErrors(prev => ({ ...prev, [key]: '' }));
    const nextHsv = { ...appliedRef.current.hsv, [key]: key === 'h' ? parsed : parsed / 100 };
    applyColor(hexOf(nextHsv), nextHsv, true);
  };
  return {
    applied, appliedRef, hexDraft, hexError, numDrafts, numErrors,
    resetToSaved, applyColor, changeHex, commitHex, changeChannel, commitChannel,
  };
}
export function ColorControls({ value, savedValue, colors, isCustom, choose, onDiscard }: {
  value: string; savedValue?: string; colors: string[]; isCustom: boolean;
  choose: (value: string, commit: boolean) => UpdateResult; onDiscard: () => void;
}) {
  const state = useColorDrafts({ value, savedValue, isCustom, choose, onDiscard });
  const hexHandlers = useCommitHandlers(state.commitHex);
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
      return <ChannelRow key={key} label={name} max={max} amount={amount} draft={state.numDrafts[key]} error={state.numErrors[key] ?? ''}
        onSlide={next => slide(next, false)} onSlideEnd={next => slide(next, true)}
        onDraftChange={raw => state.changeChannel(key, raw)}
        onCommit={source => state.commitChannel(key, max, source)} />;
    })}
    <TextInput label={t('16진수')} value={state.hexDraft ?? state.applied.hex} maxLength={7} autoComplete="off" spellCheck="false"
      error={state.hexError || undefined} {...hexHandlers} onChange={state.changeHex} />
  </div>;
}
function ColorChoice({ color, label, onPress }: { color: string; label: string; onPress: () => void }) {
  const ref = useRef<HTMLButtonElement>(null);
  useLayoutEffect(() => { ref.current?.style.setProperty('background', color); }, [color]);
  return <AriaButton ref={ref} className="theme-color-choice" aria-label={label} aria-description={color} onPress={onPress} />;
}
