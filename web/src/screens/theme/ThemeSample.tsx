import { useLayoutEffect, useRef, useState } from 'react';
import { Button as AriaButton, Dialog, DialogTrigger, Menu, MenuItem, Text } from 'react-aria-components';
import type { ReactNode } from 'react';
import { t } from '../../app/language';
import { Icon } from '../../parts/controls';
import { SurfacePopover } from '../../parts/surfaces';
import type { Part } from './catalog';
import { roleNames } from './catalog';

export type Picking = { kind: 'import' | 'link'; target: string; part?: Part } | null;
export function Swatch({ token }: { token: string }) {
  const ref = useRef<HTMLSpanElement>(null);
  useLayoutEffect(() => { ref.current?.style.setProperty('background', `var(${token})`); }, [token]);
  return <span ref={ref} className="theme-swatch" aria-hidden="true" />;
}
function SampleFace({ part }: { part: Part }) {
  const ref = useRef<HTMLSpanElement>(null);
  useLayoutEffect(() => {
    const style = ref.current?.style;
    if (!style) return;
    const { bg, text, line, icon, fill } = part.roles;
    if (bg) style.setProperty('background', `var(${bg})`);
    if (text) style.setProperty('color', `var(${text})`);
    if (line) style.setProperty('border', `1px solid var(${line})`);
    if (icon || fill) style.setProperty('color', `var(${icon ?? fill})`);
  }, [part]);
  return <span ref={ref} className="theme-sample-face">
    {part.roles.icon && <Icon name={part.id.includes('error') || part.id.includes('warn') ? 'triangle' : 'check'} />}
    {part.roles.fill ? <span className="theme-meter"><span /></span> : part.name}
  </span>;
}
function RoleMenu({ part, title, onPick }: { part: Part; title: string; onPick: (key: string) => void }) {
  return <><h3>{title}</h3><Menu aria-label={title} className="surface-menu" onAction={key => onPick(String(key))}>
    {Object.entries(part.roles).map(([role, key]) => <MenuItem key={key} id={key} textValue={t(roleNames[role])} className="surface-item">
      <Swatch token={key} /><Text slot="label">{t(roleNames[role])}</Text>
    </MenuItem>)}
  </Menu></>;
}
function PartControl({ part, view, setView, picking, setPicking, chooseSource, valueText, palette }: {
  part: Part; view: Part | null; setView: (part: Part | null) => void; picking: Picking;
  setPicking: (picking: Picking) => void; chooseSource: (key: string) => void;
  valueText: (key: string) => string; palette: (key: string, back: () => void) => ReactNode;
}) {
  const [role, setRole] = useState('');
  const pickingThis = picking?.part?.id === part.id, open = view?.id === part.id || pickingThis;
  const allowed = picking?.kind !== 'link' || Object.values(part.roles).every(key => key.startsWith('--p-'));
  const pickTitle = picking?.kind === 'import' ? t('가져올 색 · {0}', part.name) : t('연결할 색 · {0}', part.name);
  const change = (next: boolean) => {
    if (!next) { setRole(''); setView(null); if (picking?.part) setPicking({ ...picking, part: undefined }); return; }
    if (!picking) { setView(part); return; }
    if (!allowed) return;
    const roles = Object.values(part.roles);
    if (roles.length === 1) { chooseSource(roles[0]); return; }
    setPicking({ ...picking, part });
  };
  return <DialogTrigger isOpen={open} onOpenChange={change}>
    <AriaButton className="theme-sample-part" aria-label={part.name} data-part={part.id} isDisabled={!!picking && !allowed}>
      <SampleFace part={part} />
    </AriaButton>
    <SurfacePopover className={'theme-roles' + (picking ? ' theme-source-menu' : '')}>
      <Dialog aria-label={pickingThis ? pickTitle : role ? t('색 팔레트') : part.name} className="surface-popover-dialog">
        {pickingThis ? <RoleMenu part={part} title={pickTitle} onPick={chooseSource} />
          : role ? palette(role, () => setRole(''))
            : <><h3>{part.name}</h3><div className="theme-role-list">{Object.entries(part.roles).map(([name, key]) => <AriaButton key={key}
              className="theme-role" aria-label={part.name + ' · ' + t(roleNames[name])} onPress={() => setRole(key)}>
              <Swatch token={key} /><span>{t(roleNames[name])}</span><small>{valueText(key)}</small>
            </AriaButton>)}</div></>}
      </Dialog>
    </SurfacePopover>
  </DialogTrigger>;
}
export function ThemeSample({ parts, picking, setPicking, chooseSource, valueText, palette }: {
  parts: Part[]; picking: Picking; setPicking: (picking: Picking) => void;
  chooseSource: (key: string) => void; valueText: (key: string) => string;
  palette: (key: string, part: Part, back: () => void) => ReactNode;
}) {
  const [view, setView] = useState<Part | null>(null);
  return <div className="theme-sample-scroll"><div className="theme-sample" aria-label={t('테마 샘플')}>
    {parts.map(part => <PartControl key={part.id} part={part} view={view} setView={setView} picking={picking}
      setPicking={setPicking} chooseSource={chooseSource} valueText={valueText}
      palette={(key, back) => palette(key, part, back)} />)}
  </div></div>;
}
