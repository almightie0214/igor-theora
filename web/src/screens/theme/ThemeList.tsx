import { useLayoutEffect, useRef, useState } from 'react';
import { Button as AriaButton, Dialog, DialogTrigger } from 'react-aria-components';
import { t } from '../../app/language';
import { useNavigate } from '../../app/navigation';
import { IconButton, SmallLabelButton } from '../../parts/controls';
import { SurfacePopover } from '../../parts/surfaces';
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
export function ThemeList({ onSelected, showBlockedError = false }: {
  onSelected?: () => void; showBlockedError?: boolean;
}) {
  const { themes, selected, select, preview } = useThemes();
  const [error, setError] = useState(''), [blocked, setBlocked] = useState<BlockedSelect | null>(null);
  return <><div className="theme-list" aria-label={t('테마')} onMouseLeave={() => preview()} onBlur={event => {
    if (!event.currentTarget.contains(event.relatedTarget)) preview();
  }}>{themes.map(theme => <ThemeCard key={theme.id} theme={theme} chosen={selected.id === theme.id} onSelect={() => {
    try {
      const res = select(theme.id);
      if (!res.ok) {
        setError('');
        setBlocked(showBlockedError ? { error: res.error, retry: res.retry } : null);
        return;
      }
      setError(''); setBlocked(null);
      onSelected?.();
    } catch (failure) { setBlocked(null); setError(String(failure)); }
  }} />)}</div>
  {blocked && <p className="theme-error" role="alert"><span>{blocked.error}</span>
    {blocked.retry && <SmallLabelButton onPress={() => {
      const res = blocked.retry!();
      setBlocked(res.ok ? null : { error: res.error, retry: res.retry });
    }}>{t('다시 시도')}</SmallLabelButton>}
  </p>}
  {error && <p role="alert">{t('저장하지 못했습니다. 다시 시도하세요.')} {error}</p>}</>;
}
export function ThemeMenuPanel({ onDone }: { onDone: () => void }) {
  const navigate = useNavigate();
  return <>
    <ThemeList showBlockedError onSelected={onDone} />
    <SmallLabelButton onPress={() => { onDone(); navigate('/settings/theme'); }}>{t('테마')} · {t('수정')}</SmallLabelButton>
  </>;
}
export function ThemeMenu({ isOpen, onOpenChange }: { isOpen: boolean; onOpenChange: (open: boolean) => void }) {
  const { preview } = useThemes();
  // Closing after a selection must keep the new theme; only a dismissal restores a draft.
  const change = (open: boolean, restore = true) => { if (!open && restore) preview(); onOpenChange(open); };
  return <DialogTrigger isOpen={isOpen} onOpenChange={change}>
    <IconButton icon="moon" label={t('테마')} data-layout-focus="header-theme" />
    <SurfacePopover className="theme-menu"><Dialog className="surface-popover-dialog" aria-label={t('테마')}>
      <ThemeMenuPanel onDone={() => change(false, false)} />
    </Dialog></SurfacePopover>
  </DialogTrigger>;
}
