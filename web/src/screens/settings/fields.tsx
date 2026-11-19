import type { ReactNode } from 'react';
import { Input, Label, TextField, Slider, SliderTrack, SliderThumb, SliderFill, SliderOutput } from 'react-aria-components';
import { t } from '../../app/language';
import { Icon, SmallLabelButton } from '../../parts/controls';
import { useSettings } from './contract';

export function TranslatedSlot({ text, children }: { text: string; children: ReactNode }) {
  const index = text.indexOf('\u0000');
  return index < 0 ? <>{text}</> : <>{text.slice(0, index)}{children}{text.slice(index + 1)}</>;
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
/** Keeps raw invalid number/time input, unlike NumberField's normalized numeric value. */
export function RawField({ id, label, value, onChange, type = 'text', error, description, saveId }: {
  id: string; label: string; value: string; onChange: (value: string) => void;
  type?: 'text' | 'number' | 'time'; error?: string; description?: string; saveId?: string;
}) {
  const feedback = useFieldFeedback(saveId);
  return <TextField {...feedback} id={id} className="control-field" data-size="normal" isInvalid={!!error || feedback.isInvalid}>
    <Label className="control-label">{label}</Label>
    <Input type={type} value={value} onChange={event => onChange(event.currentTarget.value)}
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
