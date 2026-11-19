import { useState } from 'react';
import type { ReactNode } from 'react';
import { Icon, IconButton } from '../controls';
import { t } from '../../app/language';
import './surfaces.css';

export function Callout({ children, kind = 'info', shaded = false }: {
  children: ReactNode; kind?: 'info' | 'error' | 'warning'; shaded?: boolean;
}) {
  return <div className="surface-callout" data-kind={kind} data-shaded={shaded}
    role={kind === 'error' ? 'alert' : 'status'}><Icon name="alert" /><div>{children}</div></div>;
}
export function SourceBox({ text, format = 'text', truncatedAt, copy = value => navigator.clipboard.writeText(value) }: {
  text: string; format?: 'text' | 'code' | 'diff'; truncatedAt?: number;
  copy?: (text: string) => Promise<void>;
}) {
  const [error, setError] = useState('');
  const write = async () => {
    try { await copy(text); setError(''); }
    catch (failure) { setError(failure instanceof Error ? failure.message : String(failure)); }
  };
  return <div>
    <div className="surface-source-box" data-format={format}>
      <IconButton className="surface-source-copy" size="small" label={t('복사')} icon="copy" onPress={() => { void write(); }} />
      <pre tabIndex={0}>{text}</pre>
    </div>
    {truncatedAt !== undefined && <Callout kind="warning">{t('원문이 {0}자에서 잘렸습니다', truncatedAt)}</Callout>}
    {error && <Callout kind="error">{error}</Callout>}
  </div>;
}
