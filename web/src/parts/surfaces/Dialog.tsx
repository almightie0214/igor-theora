import { useRef, useState } from 'react';
import type { ReactElement, ReactNode } from 'react';
import { Dialog as AriaDialog, DialogTrigger, Heading, Modal, ModalOverlay, Text } from 'react-aria-components';
import type { ModalOverlayProps } from 'react-aria-components';
import { Button } from '../controls';
import { t } from '../../app/language';
import { ToastDestination } from './Toast';
import { Callout } from './TextSurfaces';
import './surfaces.css';

export type ModalDialogProps = Omit<ModalOverlayProps, 'children' | 'className'> & {
  title: string; description?: string; children: ReactNode; wide?: boolean;
  footer?: ReactNode | ((close: () => void) => ReactNode);
};
export function ModalDialog({ title, description, children, footer, wide, ...props }: ModalDialogProps) {
  return <ModalOverlay {...props} className="surface-modal-overlay">
    <Modal className="surface-modal" data-wide={wide}>
      <AriaDialog className="surface-dialog">
        {({ close }) => <>
          <Heading slot="title">{title}</Heading>
          {description && <Text slot="description" className="surface-dialog-note">{description}</Text>}
          <div className="surface-dialog-body">{children}</div>
          <div className="surface-dialog-actions">{typeof footer === 'function' ? footer(close) : footer ??
            <Button onPress={close}>{t('닫기')}</Button>}</div>
          <ToastDestination />
        </>}
      </AriaDialog>
    </Modal>
  </ModalOverlay>;
}
export function Dialog({ trigger, isOpen, defaultOpen, onOpenChange, ...props }: ModalDialogProps & { trigger: ReactElement }) {
  return <DialogTrigger isOpen={isOpen} defaultOpen={defaultOpen} onOpenChange={onOpenChange}>
    {trigger}<ModalDialog {...props} />
  </DialogTrigger>;
}
export function ConfirmDialog({ trigger, title, description, confirmLabel, onConfirm }: {
  trigger: ReactElement; title: string; description: string; confirmLabel: string;
  onConfirm: () => void | Promise<void>;
}) {
  const [busy, setBusy] = useState(false), [error, setError] = useState('');
  const pending = useRef(false);
  const confirm = async (close: () => void) => {
    if (pending.current) return;
    pending.current = true; setBusy(true); setError('');
    try { await onConfirm(); close(); }
    catch (failure) { setError(failure instanceof Error ? failure.message : String(failure)); }
    finally { pending.current = false; setBusy(false); }
  };
  return <DialogTrigger onOpenChange={open => { if (open) setError(''); }}>
    {trigger}
    <ModalDialog title={title} description={description} isKeyboardDismissDisabled={busy}
      footer={close => <><Button autoFocus isDisabled={busy} onPress={close}>{t('취소')}</Button>
        <Button variant="dangerConfirm" isBusy={busy} onPress={() => { void confirm(close); }}>{confirmLabel}</Button></>}>
      {error && <Callout kind="error">{error}</Callout>}
    </ModalDialog>
  </DialogTrigger>;
}
