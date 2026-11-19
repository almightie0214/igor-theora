import { useEffect, useRef } from 'react';
import { Label, Slider, SliderTrack, SliderFill, SliderThumb, SliderOutput } from 'react-aria-components';
import type { SliderProps } from 'react-aria-components';
import './controls.css';
import './slider.css';

export type StepSliderProps = Omit<SliderProps<number>,
  'children' | 'className' | 'minValue' | 'maxValue' | 'step' | 'orientation'> & {
  label: string;
  steps: readonly string[];
};
// aria-valuetext on SliderThumb targets its wrapper, not the native range input.
function StepThumb({ valueText }: { valueText: string }) {
  const inputRef = useRef<HTMLInputElement>(null);
  useEffect(() => { inputRef.current?.setAttribute('aria-valuetext', valueText); }, [valueText]);
  return <SliderThumb className="control-slider-thumb" inputRef={inputRef} />;
}

// Values are indexes into the provider's ordered, localized step names.
export function StepSlider({ label, steps, ...props }: StepSliderProps) {
  if (steps.length < 3 || steps.length > 5) throw new RangeError('StepSlider requires 3–5 steps');
  return <Slider {...props} className="control-slider" minValue={0} maxValue={steps.length - 1}
    step={1} orientation="horizontal">
    <Label className="control-label">{label}</Label>
    <SliderTrack className="control-slider-track">{({ state }) => <>
      <div className="control-slider-rail" aria-hidden="true" />
      <SliderFill className="control-slider-fill" style={{ height: 4 }} />
      {steps.map((name, index) => <span key={`${index}-${name}`} aria-hidden="true"
        className="control-slider-tick" style={{ left: `${index / (steps.length - 1) * 100}%` }} />)}
      <StepThumb valueText={steps[state.getThumbValue(0)]} />
    </>}</SliderTrack>
    <SliderOutput className="control-slider-output">
      {({ state }) => steps[state.getThumbValue(0)]}
    </SliderOutput>
  </Slider>;
}
