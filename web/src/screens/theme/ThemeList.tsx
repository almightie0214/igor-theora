import { useLayoutEffect, useRef, useState } from 'react';
import { Button as AriaButton } from 'react-aria-components';
import { t } from '../../app/language';
import { SmallLabelButton } from '../../parts/controls';
import { useThemes } from './ThemeServices';
import { themeVariables } from '../../app/theme';
import type { SelectResult, Theme } from './ThemeServices';
import './theme.css';

function ThemeCard({ theme, chosen, onSelect }: { theme: Theme; chosen: boolean; onSelect: () => void }) {
  const ref = useRef<HTMLButtonElement>(null), { preview } = useThemes();
  useLayoutEffect(() => {
    const node = ref.current;
    if (!node) return;
    for (const [key, value] of Object.entries(themeVariables(theme.vars ?? {}))) node.style.setProperty(key, value);
    return () => { Object.keys(theme.vars ?? {}).forEach(key => node.style.removeProperty(key)); };
  }, [theme.vars]);
  return <AriaButton ref={ref} className="theme-card" data-palette={theme.base ?? theme.id} data-scheme={theme.scheme}
    aria-pressed={chosen} onPress={onSelect} onHoverStart={() => preview(theme)} onFocus={() => preview(theme)}>
    <span className="theme-card-mock" aria-hidden="true"><span /><span /><span /><i /></span>
    <span>{theme.name}</span>
  </AriaButton>;
}
type BlockedSelect = { error: string; retry?: () => SelectResult };
/** Picks a theme and keeps what went wrong. A blocked pick shows its reason only where `showBlockedError` asks. */
export function useThemePick(showBlockedError: boolean) {
  const { select } = useThemes();
  const [error, setError] = useState(''), [blocked, setBlocked] = useState<BlockedSelect | null>(null);
  const pick = (id: string) => {
    try {
      const res = select(id);
      if (!res.ok) {
        setError('');
        setBlocked(showBlockedError ? { error: res.error, retry: res.retry } : null);
        return false;
      }
      setError(''); setBlocked(null);
      return true;
    } catch (failure) { setBlocked(null); setError(String(failure)); return false; }
  };
  const retry = blocked?.retry ? () => {
    const res = blocked.retry!();
    setBlocked(res.ok ? null : { error: res.error, retry: res.retry });
  } : undefined;
  return { pick, blocked: blocked?.error ?? '', error, retry };
}
export function ThemeList({ onSelected, showBlockedError = false }: {
  onSelected?: () => void; showBlockedError?: boolean;
}) {
  const { themes, selected, preview } = useThemes();
  const { pick, blocked, error, retry } = useThemePick(showBlockedError);
  return <><div className="theme-list" aria-label={t('테마')} onMouseLeave={() => preview()} onBlur={event => {
    if (!event.currentTarget.contains(event.relatedTarget)) preview();
  }}>{themes.map(theme => <ThemeCard key={theme.id} theme={theme} chosen={selected.id === theme.id} onSelect={() => {
    if (pick(theme.id)) onSelected?.();
  }} />)}</div>
  {blocked && <p className="theme-error" role="alert"><span>{blocked}</span>
    {retry && <SmallLabelButton onPress={retry}>{t('다시 시도')}</SmallLabelButton>}
  </p>}
  {error && <p role="alert">{t('저장하지 못했습니다. 다시 시도하세요.')} {error}</p>}</>;
}
