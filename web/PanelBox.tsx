import { memo, useRef, type CSSProperties, type ReactNode, type Ref } from 'react'
import { Guard } from './Guard'
import { OpenTabs, UnderHead, type Known } from './OpenTabs'
import { say } from './text'
import { useCut } from './useCut'
import type { usePanel } from './usePanel'

/** While the panel slides shut it keeps showing what it showed when it was last open. */
export const Keep = memo(({children}: {open: boolean; children: ReactNode}) => children, (_, next) => !next.open)

interface PanelBoxProps {
  panel: ReturnType<typeof usePanel>; known: Known; phone: boolean; big: boolean; widen: () => void; hide?: Ref<HTMLButtonElement> | false
  /** Where the sides draw what stands in front, and what stands under it. */
  front: Ref<HTMLDivElement>; under: Ref<HTMLDivElement>
}

/** The row of what is open in the panel over what stands in front, and under that a second part with a head of its own. */
export function PanelBox({panel, known, phone, big, widen, hide, front, under}: PanelBoxProps) {
  const box = useRef<HTMLDivElement>(null), {open, low} = panel
  const {cut, line} = useCut('theora.panel-under', box, false, 140, say('아래 칸의 높이 바꾸기'), say('끌어서 아래 칸의 높이 바꾸기 · 두 번 누르면 반반'))
  return <>
    <Guard name={say('패널')}><Keep open={open}><OpenTabs panel={panel} known={known} phone={phone} big={big} widen={widen} hide={hide}/></Keep></Guard>
    <div className="halves" ref={box} style={{'--under': cut + '%'} as CSSProperties}>
      <div className="half" ref={front}/>
      <Keep open={open}>{low && <><div {...line}/><div className="half low"><UnderHead panel={panel} known={known}/><div className="half" ref={under}/></div></>}</Keep>
    </div>
  </>
}
