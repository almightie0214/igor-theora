import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { Button as AriaButton, DialogTrigger } from 'react-aria-components';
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
    // The icon role colours the glyph only; the label keeps the text role so the tile reads like the real part.
    if (fill) style.setProperty('color', `var(${fill})`);
    if (icon) style.setProperty('--sample-icon', `var(${icon})`);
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
function NonModalDialog({ open, label, focusKey, children }: { open: boolean; label: string; focusKey: string; children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const node = ref.current;
    if (open && node && !node.contains(document.activeElement)) node.focus({ preventScroll: true });
  }, [open, focusKey]);
  // Reclaim focus to the non-modal dialog if an internal view change unmounts the focused control.
  useEffect(() => {
    const node = ref.current;
    if (!open || !node) return;
    let within = node.contains(document.activeElement);
    const onFocusIn = (event: FocusEvent) => { within = event.target instanceof Node && node.contains(event.target); };
    const onPointerDown = (event: PointerEvent) => {
      if (!(event.target instanceof Node && node.contains(event.target))) within = false;
    };
    const observer = new MutationObserver(() => {
      if (!within || !node.isConnected) return;
      const active = document.activeElement;
      if (!active || active === document.body) node.focus({ preventScroll: true });
    });
    document.addEventListener('focusin', onFocusIn, true);
    document.addEventListener('pointerdown', onPointerDown, true);
    observer.observe(node, { childList: true, subtree: true });
    return () => {
      observer.disconnect();
      document.removeEventListener('focusin', onFocusIn, true);
      document.removeEventListener('pointerdown', onPointerDown, true);
    };
  }, [open]);
  return <div ref={ref} role="dialog" aria-label={label} tabIndex={-1} className="surface-popover-dialog">{children}</div>;
}
function PartPopover({ open, picking, role, label, shouldClosePopover, children }: {
  open: boolean; picking: Picking; role?: string; label: string;
  shouldClosePopover?: (element: Element) => boolean; children: ReactNode;
}) {
  const nonModal = Boolean(picking || role);
  const focusKey = picking ? 'pick:' + picking.target : 'role:' + (role ?? '');
  return <SurfacePopover className={'theme-roles' + (picking ? ' theme-source-menu' : '')}
    isNonModal={nonModal} shouldSkipAnimation
    aria-label={nonModal ? undefined : label} aria-labelledby={nonModal ? undefined : ''}
    shouldCloseOnInteractOutside={picking ? undefined : shouldClosePopover}>
    {nonModal ? <NonModalDialog open={open} label={label} focusKey={focusKey}>{children}</NonModalDialog>
      : <div className="surface-popover-dialog">{children}</div>}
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
  const triggerRef = useRef<HTMLButtonElement>(null);
  const roles = Object.entries(part.roles), keys = roles.map(([, key]) => key);
  const sourceOpen = !!picking && source?.pick === picking && source.id === part.id;
  const open = picking ? sourceOpen : selection?.part.id === part.id;
  const activeRole = !picking && selection?.part.id === part.id ? selection.role : undefined;
  const allowed = picking?.kind !== 'link' || keys.every(key => key.startsWith('--p-'));
  const focusTrigger = () => {
    if (triggerRef.current && document.activeElement !== triggerRef.current) triggerRef.current.focus({ preventScroll: true });
  };
  const change = (next: boolean) => {
    if (!picking) {
      if (next) focusTrigger();
      setSelection(next ? { part } : null);
      return;
    }
    if (!next) { setSource(null); return; }
    if (!allowed) return;
    if (keys.length === 1) { chooseSource(keys[0]); return; }
    focusTrigger();
    setSource({ pick: picking, id: part.id });
  };
  const label = dialogLabel(part, picking, selection);
  return <DialogTrigger isOpen={open} onOpenChange={change}>
    <AriaButton ref={triggerRef} className="theme-sample-part" aria-label={part.name} data-part={part.id} isDisabled={!!picking && !allowed}>
      <SampleFace part={part} />
    </AriaButton>
    <PartPopover open={open} picking={picking} role={activeRole} label={label} shouldClosePopover={shouldClosePopover}>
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
