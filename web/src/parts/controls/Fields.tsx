import type { Ref } from 'react';
import {
  TextField as AriaTextField, NumberField as AriaNumberField, DateField as AriaDateField,
  Input, TextArea, Label, Text, FieldError, DateInput, DateSegment,
} from 'react-aria-components';
import type { TextFieldProps, NumberFieldProps, DateFieldProps, DateValue } from 'react-aria-components';
import './controls.css';
import './fields.css';

type FieldLabels = { label: string; description?: string; error?: string; size?: 'normal' | 'small' };
function FieldMessages({ description, error }: Pick<FieldLabels, 'description' | 'error'>) {
  return <>
    {description && <Text className="control-description" slot="description">{description}</Text>}
    <FieldError className="control-field-error">{error}</FieldError>
  </>;
}
export type TextInputProps = Omit<TextFieldProps, 'children' | 'className'> & FieldLabels & {
  placeholder?: string;
  inputRef?: Ref<HTMLInputElement>;
};
export function TextInput({ label, description, error, size = 'normal', placeholder, inputRef,
  isInvalid, ...props }: TextInputProps) {
  return <AriaTextField {...props} className="control-field" data-size={size} isInvalid={isInvalid || !!error}>
    <Label className="control-label">{label}</Label>
    <Input className="control-input" placeholder={placeholder} ref={inputRef} />
    <FieldMessages description={description} error={error} />
  </AriaTextField>;
}
export type MultilineInputProps = Omit<TextInputProps, 'inputRef' | 'type'> & {
  rows?: number;
  inputRef?: Ref<HTMLTextAreaElement>;
};
export function MultilineInput({ label, description, error, size = 'normal', placeholder,
  rows = 3, inputRef, isInvalid, ...props }: MultilineInputProps) {
  return <AriaTextField {...props} className="control-field" data-size={size} isInvalid={isInvalid || !!error}>
    <Label className="control-label">{label}</Label>
    <TextArea className="control-input control-textarea" rows={rows} placeholder={placeholder} ref={inputRef} />
    <FieldMessages description={description} error={error} />
  </AriaTextField>;
}
export type NumericInputProps = Omit<NumberFieldProps, 'children' | 'className'> & FieldLabels & {
  inputRef?: Ref<HTMLInputElement>;
};
export function NumericInput({ label, description, error, size = 'normal', inputRef, isInvalid, ...props }: NumericInputProps) {
  return <AriaNumberField {...props} className="control-field" data-size={size} isInvalid={isInvalid || !!error}>
    <Label className="control-label">{label}</Label>
    <Input className="control-input" ref={inputRef} />
    <FieldMessages description={description} error={error} />
  </AriaNumberField>;
}
export type DateInputProps<T extends DateValue> = Omit<DateFieldProps<T>, 'children' | 'className'> & FieldLabels;
export function DateField<T extends DateValue>({ label, description, error, size = 'normal',
  isInvalid, ...props }: DateInputProps<T>) {
  return <AriaDateField {...props} className="control-field" data-size={size} isInvalid={isInvalid || !!error}>
    <Label className="control-label">{label}</Label>
    <DateInput className="control-input control-date-input">
      {segment => <DateSegment segment={segment} className="control-date-segment" />}
    </DateInput>
    <FieldMessages description={description} error={error} />
  </AriaDateField>;
}
