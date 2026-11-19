import { useEffect, useId, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { Label, Slider, SliderFill, SliderOutput, SliderThumb, SliderTrack } from 'react-aria-components';
import { t } from '../../app/language';
import { StepSlider } from '../../parts/controls/StepSlider';
import { SmallLabelButton } from '../../parts/controls/Button';
import type { effortDisplay } from './model-calc';
import './model-controls.css';

export type EffortSliderProps = {
  display: Pick<ReturnType<typeof effortDisplay>, 'levels' | 'index' | 'disabled' | 'note'>;
  value: string;
  // Index into display.levels, suitable for chooseEffort. Update value/display locally on commit.
  // React Aria commits each keyboard step and the end of a pointer gesture.
  onCommit: (index: number) => void;
  pc?: boolean;
  modelTrigger?: ReactNode;
};

function EffortThumb({ text }: { text: string }) {
  const ref = useRef<HTMLInputElement>(null);
  useEffect(() => { ref.current?.setAttribute('aria-valuetext', text); }, [text]);
  return <SliderThumb className="control-slider-thumb" inputRef={ref} />;
}

type EffortRangeProps = {
  steps: readonly string[]; value: number; description: string;
  onChange: (index: number) => void; onChangeEnd: (index: number) => void;
};

// StepSlider intentionally only supports 3–5 steps. Providers may offer two or six.
function OtherStepRange({ steps, value, description, onChange, onChangeEnd }: EffortRangeProps) {
  return <Slider className="control-slider" aria-describedby={description} value={value}
    minValue={0} maxValue={steps.length - 1} step={1} onChange={onChange} onChangeEnd={onChangeEnd}>
    <Label className="control-label">{t('추론 강도')}</Label>
    <SliderTrack className="control-slider-track">{({ state }) => <>
      <div className="control-slider-rail" aria-hidden="true" />
      <SliderFill className="control-slider-fill" style={{ height: 4 }} />
      {steps.map((step, index) => <span key={index} className="control-slider-tick" aria-hidden="true"
        style={{ left: `${index / (steps.length - 1) * 100}%` }} />)}
      <EffortThumb text={steps[state.getThumbValue(0)]} />
    </>}</SliderTrack>
    <SliderOutput className="control-slider-output">{({ state }) => steps[state.getThumbValue(0)]}</SliderOutput>
  </Slider>;
}

function EffortInput({ disabled, current, description, ...range }: EffortRangeProps & { disabled: boolean; current: string }) {
  if (disabled || !range.steps.length) return <div role="group" aria-label={t('추론 강도')} aria-describedby={description}>
    <span>{current}</span>
  </div>;
  if (range.steps.length === 1) return <SmallLabelButton aria-label={`${t('추론 강도')} · ${range.steps[0]}`} aria-describedby={description}
    onPress={() => range.onChangeEnd(0)}>{range.steps[0]}</SmallLabelButton>;
  if (range.steps.length >= 3 && range.steps.length <= 5) return <StepSlider label={t('추론 강도')}
    {...range} aria-describedby={description} />;
  return <OtherStepRange {...range} description={description} />;
}

export function EffortSlider({ display, value, onCommit, pc = false, modelTrigger }: EffortSliderProps) {
  const description = useId();
  const { levels, index, disabled, note } = display;
  // Ignore a preview from a different saved value/capability without remounting the focused control.
  const source = JSON.stringify([value, levels, note]);
  const [draft, setDraft] = useState<{ source: string; index: number } | null>(null);
  const preview = draft?.source === source ? draft.index : null;
  const current = preview === null ? value || t('선택 없음') : levels[preview];
  const steps = levels.length === 1 ? levels : levels.map((level, i) => preview === null && i === index ? current : level);
  const details = [t('저장 선택 {0}', value || t('선택 없음')), note ? t(note) : ''].filter(Boolean).join(' · ');
  const change = (index: number) => { setDraft({ source, index }); };
  const commit = (index: number) => {
    setDraft(null);
    if (!disabled && levels[index] !== undefined) onCommit(index);
  };
  const rangeProps = { steps, value: preview ?? index, onChange: change, onChangeEnd: commit, description };
  return <div className="chat-effort" data-pc={pc || undefined}>
    {pc && <strong className="chat-effort-name">{current}</strong>}
    {modelTrigger}
    <div data-layout-focus="effort"><EffortInput {...rangeProps} disabled={disabled} current={current} /></div>
    <small id={description} className="chat-effort-description">{details}</small>
  </div>;
}
