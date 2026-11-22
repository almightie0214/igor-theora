import { useLayoutEffect, useRef, useState } from 'react';
import type { PointerEvent } from 'react';
import { Label, Slider, SliderTrack, SliderThumb, SliderOutput, Button as AriaButton } from 'react-aria-components';
import { t } from '../../app/language';
import { useReloadDraft } from '../../header/ReloadBoundary';
import { NumericInput, TextInput } from '../../parts/controls';
import { hexOf, hsvOf } from './calc/colors';
import type { HSV } from './calc/colors';

export function ColorRange({ label, value, max = 100, onChange }: { label: string; value: number; max?: number; onChange: (value: number) => void }) {
  return <Slider className="theme-range" minValue={0} maxValue={max} step={1} value={value} onChange={onChange}>
    <Label>{label}</Label><SliderTrack className="theme-range-track"><SliderThumb className="theme-range-thumb" /></SliderTrack>
    <SliderOutput>{({ state }) => state.getThumbValue(0) + (max === 100 ? '%' : '°')}</SliderOutput>
  </Slider>;
}
function ColorArea({ hsv, onChange }: { hsv: HSV; onChange: (next: HSV) => void }) {
  const ref = useRef<HTMLDivElement>(null), holding = useRef<number | null>(null);
  useLayoutEffect(() => {
    const style = ref.current?.style;
    style?.setProperty('--theme-hue', String(hsv.h));
    style?.setProperty('--theme-saturation', hsv.s * 100 + '%');
    style?.setProperty('--theme-value', (1 - hsv.v) * 100 + '%');
  }, [hsv]);
  const pick = (event: PointerEvent<HTMLDivElement>) => {
    const box = event.currentTarget.getBoundingClientRect(), clamp = (v: number) => Math.max(0, Math.min(1, v));
    if (!box.width || !box.height) return;
    onChange({ ...hsv, s: clamp((event.clientX - box.left) / box.width), v: 1 - clamp((event.clientY - box.top) / box.height) });
  };
  return <div ref={ref} className="theme-color-area" aria-hidden="true" onPointerDown={event => {
    if (event.button !== 0) return;
    event.preventDefault(); holding.current = event.pointerId; event.currentTarget.setPointerCapture(event.pointerId); pick(event);
  }} onPointerMove={event => { if (holding.current === event.pointerId) pick(event); }}
  onPointerUp={() => { holding.current = null; }} onPointerCancel={() => { holding.current = null; }}
  onLostPointerCapture={() => { holding.current = null; }}><i /></div>;
}
export function ColorControls({ value, colors, choose }: { value: string; colors: string[]; choose: (value: string) => boolean }) {
  const initial = value.match(/^#[\da-f]{6}$/i)?.[0] ?? '#000000';
  const [state, setState] = useState({ value, hsv: hsvOf(initial), hex: initial });
  const numericInputs = useRef<Partial<Record<'h' | 's' | 'v', HTMLInputElement | null>>>({});
  if (state.value !== value) setState({ value, hsv: hsvOf(initial), hex: initial });
  const channelAmount = (key: 'h' | 's' | 'v') => Math.round(key === 'h' ? state.hsv.h : state.hsv[key] * 100);
  useReloadDraft(() => {
    if (state.hex.toLowerCase() !== initial.toLowerCase()) return true;
    return (['h', 's', 'v'] as const).some(key => {
      const node = numericInputs.current[key];
      if (!node) return false;
      const trimmed = node.value.trim();
      return trimmed === '' || Number(trimmed.replace(/,/g, '')) !== channelAmount(key);
    });
  });
  const change = (hsv: HSV) => {
    const hex = hexOf(hsv);
    if (choose(hex)) setState({ value: hex, hsv, hex });
  };
  return <div className="theme-color-controls">
    <div className="theme-palette-colors">{colors.map((color, i) => <ColorChoice key={color} color={color} label={t('색 {0}', i + 1)} onPress={() => {
      if (choose(color)) setState({ value: color, hsv: hsvOf(color), hex: color });
    }} />)}</div>
    <ColorArea hsv={state.hsv} onChange={change} />
    {([['h', t('색상'), 360], ['s', t('채도'), 100], ['v', t('명도'), 100]] as const).map(([key, name, max]) => {
      const amount = channelAmount(key);
      const update = (value: number) => { if (Number.isFinite(value)) change({ ...state.hsv, [key]: key === 'h' ? value : value / 100 }); };
      return <div className="theme-color-row" key={key}>
        <ColorRange label={name} max={max} value={amount} onChange={update} />
        <NumericInput label={t('{0} 값', name)} minValue={0} maxValue={max} value={amount} onChange={update}
          inputRef={node => { numericInputs.current[key] = node; }} />
      </div>;
    })}
    <TextInput label={t('16진수')} value={state.hex} maxLength={7} autoComplete="off" spellCheck="false" onChange={hex => {
      setState({ ...state, hex });
      if (/^#[\da-f]{6}$/i.test(hex) && choose(hex)) setState({ value: hex, hex, hsv: hsvOf(hex) });
    }} />
  </div>;
}
function ColorChoice({ color, label, onPress }: { color: string; label: string; onPress: () => void }) {
  const ref = useRef<HTMLButtonElement>(null);
  useLayoutEffect(() => { ref.current?.style.setProperty('background', color); }, [color]);
  return <AriaButton ref={ref} className="theme-color-choice" aria-label={label} aria-description={color} onPress={onPress} />;
}
