import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { Button as AriaButton, Dialog, DialogTrigger } from 'react-aria-components';
import type { ReactNode } from 'react';
import { t } from '../../app/language';
import { Icon } from '../../parts/controls';
import { SurfacePopover } from '../../parts/surfaces';
import type { Part } from './catalog';
import { roleNames } from './catalog';

export type Picking = { kind: 'import' | 'link'; target: string; part: Part; role: string } | null;
export type Selection = { part: Part; role?: string } | null;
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
function RoleList({ part, valueText, onPick }: { part: Part; valueText: (key: string) => string; onPick: (key: string) => void }) {
  return <div className="theme-role-list">{Object.entries(part.roles).map(([role, key]) => <AriaButton key={key}
    className="theme-role" aria-label={part.name + ' · ' + t(roleNames[role])} onPress={() => onPick(key)}>
    <Swatch token={key} /><span>{t(roleNames[role])}</span><small>{valueText(key)}</small>
  </AriaButton>)}</div>;
}
type Roles = { valueText: (key: string) => string };
function PartDialog({ part, picking, selection, setSelection, chooseSource, roles, palette }: {
  part: Part; picking: Picking; selection: Selection; setSelection: (selection: Selection) => void;
  chooseSource: (key: string) => void; roles: Roles; palette: (key: string, back: () => void) => ReactNode;
}) {
  if (picking) {
    return <><h3>{dialogLabel(part, picking, selection)}</h3><RoleList part={part} {...roles} onPick={chooseSource} /></>;
  }
  const role = selection?.part.id === part.id ? selection.role : undefined;
  if (role) return palette(role, () => setSelection({ part }));
  return <><h3>{part.name}</h3><RoleList part={part} {...roles} onPick={key => setSelection({ part, role: key })} /></>;
}
function dialogLabel(part: Part, picking: Picking, selection: Selection) {
  if (picking) return picking.kind === 'import' ? t('가져올 색 · {0}', part.name) : t('연결할 색 · {0}', part.name);
  return selection?.part.id === part.id && selection.role ? t('색 팔레트') : part.name;
}
function NonModalDialog({ label, focusKey, children }: { label: string; focusKey: string; children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const node = ref.current;
    if (node && !node.contains(document.activeElement)) node.focus({ preventScroll: true });
  }, [focusKey]);
  return <div ref={ref} role="dialog" aria-label={label} tabIndex={-1} className="surface-popover-dialog">{children}</div>;
}
function PartPopover({ picking, selection, label, shouldClosePopover, children }: {
  picking: Picking; selection: Selection; label: string;
  shouldClosePopover?: (element: Element) => boolean; children: ReactNode;
}) {
  const nonModal = Boolean(picking || selection?.role);
  const focusKey = picking ? 'pick:' + picking.target : 'role:' + (selection?.role ?? '');
  return <SurfacePopover key={nonModal ? 'non-modal' : 'modal'} className={'theme-roles' + (picking ? ' theme-source-menu' : '')}
    isNonModal={nonModal} shouldCloseOnInteractOutside={picking ? undefined : shouldClosePopover}>
    {nonModal ? <NonModalDialog label={label} focusKey={focusKey}>{children}</NonModalDialog>
      : <Dialog aria-label={label} className="surface-popover-dialog">{children}</Dialog>}
  </SurfacePopover>;
}
function PartControl({ part, selection, setSelection, picking, chooseSource, valueText, shouldClosePopover, palette }: {
  part: Part; selection: Selection; setSelection: (selection: Selection) => void; picking: Picking;
  chooseSource: (key: string) => void; valueText: (key: string) => string;
  shouldClosePopover?: (element: Element) => boolean;
  palette: (key: string, back: () => void) => ReactNode;
}) {
  // The open source menu belongs to one pick; a new or finished pick never reopens it.
  const [source, setSource] = useState<{ pick: Picking; id: string } | null>(null);
  const roles = Object.entries(part.roles), keys = roles.map(([, key]) => key);
  const sourceOpen = !!picking && source?.pick === picking && source.id === part.id;
  const open = picking ? sourceOpen : selection?.part.id === part.id;
  const allowed = picking?.kind !== 'link' || keys.every(key => key.startsWith('--p-'));
  const change = (next: boolean) => {
    if (!picking) { setSelection(next ? { part } : null); return; }
    if (!next) { setSource(null); return; }
    if (!allowed) return;
    if (keys.length === 1) { chooseSource(keys[0]); return; }
    setSource({ pick: picking, id: part.id });
  };
  const label = dialogLabel(part, picking, selection);
  return <DialogTrigger isOpen={open} onOpenChange={change}>
    <AriaButton className="theme-sample-part" aria-label={part.name} data-part={part.id} isDisabled={!!picking && !allowed}>
      <SampleFace part={part} />
    </AriaButton>
    <PartPopover picking={picking} selection={selection} label={label} shouldClosePopover={shouldClosePopover}>
      <PartDialog part={part} picking={picking} selection={selection} setSelection={setSelection}
        chooseSource={key => { setSource(null); chooseSource(key); }} roles={{ valueText }} palette={palette} />
    </PartPopover>
  </DialogTrigger>;
}
export function ThemeSample({ parts, selection, setSelection, picking, chooseSource, valueText, shouldClosePopover, palette }: {
  parts: Part[]; selection: Selection; setSelection: (selection: Selection) => void; picking: Picking;
  chooseSource: (key: string) => void; valueText: (key: string) => string;
  shouldClosePopover?: (element: Element) => boolean;
  palette: (key: string, part: Part, back: () => void) => ReactNode;
}) {
  return <div className="theme-sample-scroll"><div className="theme-sample" aria-label={t('테마 샘플')}>
    {parts.map(part => <PartControl key={part.id} part={part} selection={selection} setSelection={setSelection}
      picking={picking} chooseSource={chooseSource} valueText={valueText} shouldClosePopover={shouldClosePopover}
      palette={(key, back) => palette(key, part, back)} />)}
  </div></div>;
}
