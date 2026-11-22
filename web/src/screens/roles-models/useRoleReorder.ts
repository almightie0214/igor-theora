import { insideScrollBounds, rowReorderHandle, useRowReorder } from '../../parts/table';
import type { Point } from '../../parts/table';
import { useSettings } from '../settings/contract';

type RoleItem = { readonly name: string; readonly index: number };
const interactive = 'button,a,input,textarea,select,label,[role="button"],[contenteditable="true"],.role-effort';

function dropRole(root: HTMLElement, item: RoleItem, point: Point): RoleItem | null {
  if (!insideScrollBounds(root, point)) return null;
  const hit = [...root.querySelectorAll<HTMLElement>('[data-role-order]')].find(handle => {
    if (handle.dataset.roleOrder !== item.name) return false;
    const rect = handle.closest('tr')!.getBoundingClientRect();
    return point.x >= rect.left && point.x <= rect.right && point.y >= rect.top && point.y <= rect.bottom;
  });
  return hit ? { name: item.name, index: Number(hit.dataset.index) } : null;
}

/** Shared table row reorder owns pointer drag; this screen owns role drop boundaries and settings pause. */
export function useRoleReorder(ordered: boolean, move: (name: string, from: number, to: number) => void) {
  const { controller } = useSettings();
  const reorder = useRowReorder<RoleItem>({
    enabled: ordered,
    resolveItem: (target, root, touch) => {
      const owner = rowReorderHandle(target, root, '[data-role-order]', touch, interactive);
      return owner?.dataset.roleOrder ? { name: owner.dataset.roleOrder, index: Number(owner.dataset.index) } : null;
    },
    resolveDrop: dropRole,
    sameItem: (a, b) => a.name === b.name && a.index === b.index,
    onCommit: (from, to) => move(from.name, from.index, to.index),
    onActiveChange: active => controller.setPaused(active),
  });
  return {
    root: reorder.root,
    preview: reorder.drag ? { name: reorder.drag.item.name, from: reorder.drag.item.index, to: reorder.drag.target?.index ?? null } : null,
    handlers: reorder.handlers,
  };
}
