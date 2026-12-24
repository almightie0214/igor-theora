import type { MouseEvent, PointerEvent } from 'react'
import { useLongPress } from './menu'
import { openMenu, type Line } from './PointMenu'
import { say } from './text'

/** On a screen without a mouse, what the buttons beside the person's own words do is in a menu that opens where a finger rests
 * on them. lines gives it by the place of the words. Links, pictures and files in them keep their own ways. */
export function useOwnWords(lines: (place: string) => Line[]) {
  const press = useLongPress<HTMLElement>((pressed, x, y) => openMenu(say('내 메시지'), {x, y}, [lines(pressed.dataset.at!)]))
  if (!matchMedia('(hover: none)').matches) return {}
  const unlessOwn = <E extends PointerEvent<HTMLElement> | MouseEvent<HTMLElement>>(run: (e: E) => void) => (e: E) => { if (!(e.target as Element).closest('a,button')) run(e) }
  return {
    onPointerDown: unlessOwn(press.start), onPointerMove: press.move, onPointerUp: press.cancel, onPointerCancel: press.cancel, onContextMenu: unlessOwn(press.contextMenu),
  }
}
