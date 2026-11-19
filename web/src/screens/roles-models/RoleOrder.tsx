import { useEffect, useRef } from 'react';
import { mergeProps, useMove } from 'react-aria';
import { Button, Tooltip, TooltipTrigger } from 'react-aria-components';
import { t } from '../../app/language';
import { Icon } from '../../parts/controls';
import { useSettings } from '../settings/contract';

export function RoleOrder({ name, index, disabled, move }: { name: string; index: number; disabled: boolean; move: (to: number) => void }) {
  const { controller } = useSettings();
  const ref = useRef<HTMLButtonElement>(null), target = useRef(index), y = useRef(0), dragging = useRef(false), cancelled = useRef(false);
  useEffect(() => () => { if (dragging.current) controller.setPaused(false); }, [controller]);
  const { moveProps } = useMove({
    onMoveStart: () => { if (!disabled) { dragging.current = true; cancelled.current = false; target.current = index; y.current = 0; controller.setPaused(true); } },
    onMove: event => {
      if (disabled) return;
      if (event.pointerType === 'keyboard') { target.current = index + Math.sign(event.deltaY); return; }
      y.current += event.deltaY;
      const row = ref.current?.closest('tr'), table = row?.closest('table');
      const middle = (row?.getBoundingClientRect().top ?? 0) + (row?.getBoundingClientRect().height ?? 0) / 2 + y.current;
      const rows = [...table?.querySelectorAll<HTMLElement>('[data-role-order]') ?? []].filter(node => node.dataset.roleOrder === name);
      const hit = rows.find(node => { const rect = node.closest('tr')!.getBoundingClientRect(); return middle >= rect.top && middle <= rect.bottom; });
      if (hit) target.current = Number(hit.dataset.index);
    },
    onMoveEnd: () => { if (!disabled && !cancelled.current) move(target.current); dragging.current = false; controller.setPaused(false); },
  });
  return <TooltipTrigger delay={300}><Button onPointerCancel={() => { cancelled.current = true; }}
    onKeyDown={event => { if (event.key === 'Escape') cancelled.current = true; }} render={props => <button {...mergeProps(props, moveProps)} />} ref={ref} className="control-button control-icon-button role-order" aria-label={t('순서 이동')}
    aria-description={t(disabled ? '기본 순서에서만 순서를 바꿀 수 있습니다' : '드래그로 순서 변경 · Alt+위/아래')}
    isDisabled={disabled} data-role-order={name} data-index={index}><Icon name="grip" /></Button><Tooltip className="control-tooltip">{t('순서 이동')}</Tooltip></TooltipTrigger>;
}
