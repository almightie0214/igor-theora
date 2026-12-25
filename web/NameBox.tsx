import { useLayoutEffect, useRef } from 'react'
import { toastFailure } from './Toast'

/** Changes a name where it stands. Leaving the box keeps the new name, Escape the old one. */
export function NameBox({name, label, save, done}: {name: string; label: string; save: (next: string) => Promise<unknown>; /** back: the person ended it with a key. */ done: (back: boolean) => void}) {
  const box = useRef<HTMLInputElement>(null), over = useRef(false)
  useLayoutEffect(() => { box.current!.focus(); box.current!.select() }, [])
  async function end(keep: boolean, back: boolean) {
    if (over.current) return
    over.current = true
    const next = box.current!.value.trim()
    if (keep && next !== name) await save(next).catch(toastFailure)
    done(back)
  }
  return <input className="rename" ref={box} defaultValue={name} aria-label={label} autoComplete="off" onClick={e => e.stopPropagation()} onBlur={() => void end(true, false)}
    onKeyDown={e => {
      if (e.nativeEvent.isComposing || e.nativeEvent.keyCode === 229 || e.key !== 'Enter' && e.key !== 'Escape') return
      e.preventDefault()
      void end(e.key === 'Enter', true)
    }}/>
}
