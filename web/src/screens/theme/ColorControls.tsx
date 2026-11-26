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

function validHex(value: string | undefined) {
  return value?.match(/^#[\da-f]{6}$/i)?.[0];
}
function parseChannel(raw: string, max: number): number | null {
  const trimmed = raw.trim();
  if (!/^\d+$/.test(trimmed)) return null;
  const parsed = Number(trimmed);
  return Number.isSafeInteger(parsed) && parsed >= 0 && parsed <= max ? parsed : null;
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
export function ColorControls({ value, savedValue, colors, isCustom, choose, onDiscard }: {
  value: string; savedValue?: string; colors: string[]; isCustom: boolean;
  choose: (value: string, commit: boolean) => UpdateResult; onDiscard: () => void;
}) {
  const initial = validHex(value) ?? '#000000';
  const committed = validHex(savedValue ?? value) ?? '#000000';
  const [state, setState] = useState({ value, hsv: hsvOf(initial), hex: initial });
  const [hexError, setHexError] = useState('');
  const [numDrafts, setNumDrafts] = useState<Partial<Record<Channel, string>>>({});
  const [numErrors, setNumErrors] = useState<Partial<Record<Channel, string>>>({});
  const reload = useOptionalReload();
  const reloadBusy = useRef(false);
  useLayoutEffect(() => { reloadBusy.current = Boolean(reload?.busy); }, [reload?.busy]);
  if (state.value !== value) {
    setState({ value, hsv: hsvOf(initial), hex: initial });
    setHexError(''); setNumDrafts({}); setNumErrors({});
  }
  const channelAmount = (key: Channel) => Math.round(key === 'h' ? state.hsv.h : state.hsv[key] * 100);
  const resetToSaved = () => {
    setState({ value: savedValue ?? value, hsv: hsvOf(committed), hex: committed });
    setHexError(''); setNumDrafts({}); setNumErrors({});
  };
  useReloadDraft(() => {
    if (state.hex.toLowerCase() !== committed.toLowerCase()) return true;
    return (['h', 's', 'v'] as const).some(key => {
      const draft = numDrafts[key];
      if (draft === undefined) return false;
      const parsed = parseChannel(draft, key === 'h' ? 360 : 100);
      return parsed === null || parsed !== channelAmount(key);
    });
  });
  const applyHsv = (hsv: HSV, commit: boolean) => {
    const hex = hexOf(hsv);
    const res = choose(hex, commit);
    if (res === 'ok') { setState({ value: hex, hsv, hex }); setHexError(''); setNumDrafts({}); setNumErrors({}); }
    else if (res === 'failed') resetToSaved();
  };
  const commitHex = (source: 'enter' | 'blur') => {
    if (source === 'blur' && reloadBusy.current) return;
    if (!validHex(state.hex)) { setHexError(t('#RRGGBB 형식으로 입력하세요.')); return; }
    setHexError('');
    if (!isCustom) return;
    const res = choose(state.hex, true);
    if (res === 'ok') { setState({ value: state.hex, hex: state.hex, hsv: hsvOf(state.hex) }); setNumDrafts({}); setNumErrors({}); }
    else if (res === 'failed') resetToSaved();
  };
  const hexHandlers = useCommitHandlers(commitHex);
  const commitChannel = (key: Channel, max: number, source: 'enter' | 'blur') => {
    if (source === 'blur' && reloadBusy.current) return;
    const raw = numDrafts[key];
    if (raw === undefined) return;
    const parsed = parseChannel(raw, max);
    if (parsed === null) { setNumErrors(prev => ({ ...prev, [key]: t('0~{0} 정수를 입력하세요.', max) })); return; }
    setNumErrors(prev => ({ ...prev, [key]: '' }));
    applyHsv({ ...state.hsv, [key]: key === 'h' ? parsed : parsed / 100 }, true);
  };
  return <div className="theme-color-controls">
    <div className="theme-palette-colors">{colors.map((color, i) => <ColorChoice key={color} color={color} label={t('색 {0}', i + 1)} onPress={() => {
      const res = choose(color, true);
      if (res === 'ok') { setState({ value: color, hsv: hsvOf(color), hex: color }); setHexError(''); setNumDrafts({}); setNumErrors({}); }
      else if (res === 'failed') resetToSaved();
    }} />)}</div>
    <ColorArea hsv={state.hsv} onChange={hsv => applyHsv(hsv, false)} onChangeEnd={hsv => applyHsv(hsv, true)}
      onCancel={() => { onDiscard(); resetToSaved(); }} />
    {([['h', t('색상'), 360], ['s', t('채도'), 100], ['v', t('명도'), 100]] as const).map(([key, name, max]) => {
      const amount = channelAmount(key);
      const slide = (next: number, commit: boolean) => { if (Number.isFinite(next)) applyHsv({ ...state.hsv, [key]: key === 'h' ? next : next / 100 }, commit); };
      return <ChannelRow key={key} label={name} max={max} amount={amount} draft={numDrafts[key]} error={numErrors[key] ?? ''}
        onSlide={next => slide(next, false)} onSlideEnd={next => slide(next, true)}
        onDraftChange={raw => {
          setNumErrors(prev => ({ ...prev, [key]: '' }));
          setNumDrafts(prev => ({ ...prev, [key]: raw === String(amount) ? undefined : raw }));
        }}
        onCommit={source => commitChannel(key, max, source)} />;
    })}
    <TextInput label={t('16진수')} value={state.hex} maxLength={7} autoComplete="off" spellCheck="false"
      error={hexError || undefined} {...hexHandlers} onChange={hex => {
        setHexError('');
        if (validHex(hex) && choose(hex, false) === 'ok') {
          setState({ value: hex, hex, hsv: hsvOf(hex) }); setNumDrafts({}); setNumErrors({});
        } else setState(prev => ({ ...prev, hex }));
      }} />
  </div>;
}
function ColorChoice({ color, label, onPress }: { color: string; label: string; onPress: () => void }) {
  const ref = useRef<HTMLButtonElement>(null);
  useLayoutEffect(() => { ref.current?.style.setProperty('background', color); }, [color]);
  return <AriaButton ref={ref} className="theme-color-choice" aria-label={label} aria-description={color} onPress={onPress} />;
}
