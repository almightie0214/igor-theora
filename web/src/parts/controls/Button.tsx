import type { PointerEvent, PointerEventHandler, ReactElement, ReactNode, Ref } from 'react';
import {
  Button as AriaButton, ToggleButton as AriaToggleButton, Tooltip, TooltipTrigger,
} from 'react-aria-components';
import type { ButtonProps as AriaButtonProps, ToggleButtonProps } from 'react-aria-components';
import { Icon } from './Icon';
import type { IconName } from './Icon';

export type ButtonVariant = 'secondary' | 'primary' | 'danger' | 'dangerConfirm';
export type ButtonProps = Omit<AriaButtonProps, 'children' | 'className' | 'render'> & {
  children: ReactNode;
  variant?: ButtonVariant;
  size?: 'normal' | 'small';
  icon?: IconName;
  isBusy?: boolean;
  className?: string;
  ref?: Ref<HTMLButtonElement>;
};

// Native disabled buttons still receive pointerdown but not the click usePress
// needs to finish that press. Do not start its state machine for disabled input.
function captureDisabledPointer<E extends HTMLElement>(event: PointerEvent<E>, capture?: PointerEventHandler<E>) {
  if (event.currentTarget instanceof HTMLButtonElement && event.currentTarget.disabled) event.stopPropagation();
  else capture?.(event);
}
// React Aria filters aria-busy; attach it to the actual focus target at the render boundary.
function PressButton({ isBusy, isDisabled, onPointerDownCapture, ...props }: Omit<AriaButtonProps, 'render'> & {
  isBusy?: boolean; ref?: Ref<HTMLButtonElement>;
}) {
  return <AriaButton {...props} isDisabled={isBusy ? true : isDisabled}
    onPointerDownCapture={event => captureDisabledPointer(event, onPointerDownCapture)}
    render={domProps => <button {...domProps} aria-busy={isBusy || undefined} />} />;
}

export function Button({ children, variant = 'secondary', size = 'normal', icon,
  isBusy = false, className = '', isDisabled, ...props }: ButtonProps) {
  return <PressButton {...props} className={`control-button control-text ${className}`}
    data-variant={variant} data-size={size} data-busy={isBusy || undefined}
    isDisabled={isDisabled} isBusy={isBusy}>
    <span className="control-button-content">{icon && <Icon name={icon} />}{children}</span>
    {isBusy && <span className="control-button-spinner"><Icon name="spinner" className="control-spin" /></span>}
  </PressButton>;
}

export function SmallLabelButton(props: Omit<ButtonProps, 'size'>) {
  return <Button {...props} size="small" />;
}

function ControlTooltip({ label, shortcut, children }: {
  label: string; shortcut?: string; children: ReactElement;
}) {
  return <TooltipTrigger delay={300} closeDelay={0}>
    {children}
    <Tooltip className="control-tooltip" placement="top" offset={6}>
      {label}{shortcut && <> <kbd>{shortcut}</kbd></>}
    </Tooltip>
  </TooltipTrigger>;
}

type IconControlProps = {
  label: string;
  icon: IconName;
  size?: 'normal' | 'small';
  shortcut?: string;
  className?: string;
  ref?: Ref<HTMLButtonElement>;
};
export type IconButtonProps = Omit<AriaButtonProps, 'children' | 'className' | 'aria-label' | 'render'> &
  IconControlProps & { variant?: 'secondary' | 'primary' | 'danger'; isBusy?: boolean };

export function IconButton({ label, icon, shortcut, size = 'normal', variant = 'secondary',
  isBusy = false, isDisabled, className = '', ...props }: IconButtonProps) {
  return <ControlTooltip label={label} shortcut={shortcut}>
    <PressButton {...props} aria-label={label} isBusy={isBusy}
      isDisabled={isDisabled} className={`control-button control-icon-button ${className}`}
      data-size={size} data-variant={variant}>
      <Icon name={isBusy ? 'spinner' : icon} className={isBusy ? 'control-spin' : ''} />
    </PressButton>
  </ControlTooltip>;
}

export type IconToggleProps = Omit<ToggleButtonProps, 'children' | 'className' | 'aria-label'> & IconControlProps;
export function IconToggle({ label, icon, shortcut, size = 'normal', className = '', onPointerDownCapture, ...props }: IconToggleProps) {
  return <ControlTooltip label={label} shortcut={shortcut}>
    <AriaToggleButton {...props} aria-label={label} data-size={size}
      onPointerDownCapture={event => captureDisabledPointer(event, onPointerDownCapture)}
      className={`control-button control-icon-button control-toggle ${className}`}>
      <Icon name={icon} />
    </AriaToggleButton>
  </ControlTooltip>;
}
