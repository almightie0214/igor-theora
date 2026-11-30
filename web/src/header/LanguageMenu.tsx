import { MenuTrigger, Menu as AriaMenu, MenuItem, Text } from 'react-aria-components';
import { langCode, languages, t } from '../app/language';
import { Icon, IconButton } from '../parts/controls';
import { SurfacePopover } from '../parts/surfaces';
import { useReload } from './ReloadBoundary';

export function selectLanguage(
  reload: { leave: (request?: { language?: string }) => Promise<void> },
  code: string,
) {
  if (code !== langCode) void reload.leave({ language: code });
}

export function LanguageMenuList({ onSelect, disabled = false }: {
  onSelect: (code: string) => void;
  disabled?: boolean;
}) {
  return <AriaMenu aria-label={t('언어')} aria-labelledby="" className="surface-menu"
    items={languages.map(language => ({ id: language.code, label: language.name }))}
    selectionMode="single" selectedKeys={[langCode]}
    disabledKeys={disabled ? languages.map(language => language.code) : undefined}
    onAction={key => onSelect(String(key))}>
    {item => <MenuItem id={item.id} textValue={item.label} className="surface-item">
      {({ isSelected }) => <><span className="surface-check">{isSelected && <Icon name="check" />}</span><Text slot="label" className="surface-label">{item.label}</Text></>}
    </MenuItem>}
  </AriaMenu>;
}

export function LanguageMenu({ isOpen, onOpenChange }: { isOpen: boolean; onOpenChange: (open: boolean) => void }) {
  const reload = useReload();
  return <MenuTrigger isOpen={isOpen} onOpenChange={onOpenChange}>
    <IconButton icon="globe" label={t('언어')} data-layout-focus="header-language" isDisabled={reload.busy} />
    <SurfacePopover><LanguageMenuList onSelect={code => selectLanguage(reload, code)} /></SurfacePopover>
  </MenuTrigger>;
}
