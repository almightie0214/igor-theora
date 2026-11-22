import type { ReactNode } from 'react';
import { Checkbox as AriaCheckbox } from 'react-aria-components';
import type { CheckboxProps as AriaCheckboxProps } from 'react-aria-components';
import { Icon } from './Icon';
import './controls.css';

export type CheckboxProps = Omit<AriaCheckboxProps, 'className' | 'children'> & {
  readonly className?: string;
  readonly children?: ReactNode;
};

/** Standard §5 multi-select checkbox built on React Aria and shared check tokens. */
export function Checkbox({ className, children, ...props }: CheckboxProps) {
  return <AriaCheckbox {...props} className={className ? `control-checkbox ${className}` : 'control-checkbox'}>
    <span className="control-checkbox-box" aria-hidden="true"><Icon name="check" /></span>
    {children}
  </AriaCheckbox>;
}
