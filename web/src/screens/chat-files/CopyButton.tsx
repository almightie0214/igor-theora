import { useLayoutEffect, useRef } from 'react';
import { t } from '../../app/language';
import { IconButton } from '../../parts/controls';
import { useToasts } from '../../parts/surfaces';
import { defaultClipboardWriter, isCopyableText } from './copy';
import type { ClipboardWriter } from './copy';
import type { CopyKind } from './types';

export type CopyBodyButtonProps = {
  kind: CopyKind; copyId: string | number; scopeKey: string;
  getText: () => string | null | undefined; isActive?: () => boolean;
  writeText?: ClipboardWriter;
};
export function CopyBodyButton({ kind, copyId, scopeKey, getText, isActive = () => true,
  writeText = defaultClipboardWriter }: CopyBodyButtonProps) {
  const toasts = useToasts();
  const session = useRef({ active: false });
  useLayoutEffect(() => {
    const current = { active: true };
    session.current = current;
    return () => { current.active = false; };
  }, [scopeKey, kind, copyId]);
  const copy = async () => {
    if (!isActive()) return;
    const text = getText();
    if (!isCopyableText(text)) return;
    const captured = session.current;
    const active = () => captured.active && isActive();
    try {
      await writeText(text);
      if (active()) toasts.show({ title: t('복사됨'), kind: 'info' });
    } catch (error) {
      if (active()) toasts.show({ kind: 'error',
        title: `${t('본문을 복사하지 못했습니다')} · ${error instanceof Error ? error.message : String(error)}` });
    }
  };
  if (!isCopyableText(getText())) return null;
  return <IconButton size="small" icon="copy" label={t('복사')} onPress={() => { void copy(); }} />;
}
