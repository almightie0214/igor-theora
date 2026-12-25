import { useLayoutEffect, useRef, type ReactNode } from 'react'
import { Icon, IconButton } from './icons'
import { say } from './text'

/** A box for words to find in what lies under it. `enter` is the way the Enter key goes, and Shift with it the other. */
export function FindBar({className = '', label, words, change, status, enter = 1, step, close}: {
  className?: string; label: string; words: string; change: (words: string) => void
  /** How many there are and which one is in turn. */
  status: ReactNode; enter?: 1 | -1; step: (by: number) => void; close: () => void
}) {
  const box = useRef<HTMLInputElement>(null), key = (by: number) => ' · ' + (by === enter ? 'Enter' : 'Shift+Enter')
  useLayoutEffect(() => { box.current!.focus(); box.current!.select() }, [])
  return <div className={'tfind ' + className} role="search"><Icon name="search"/>
    <input ref={box} aria-label={label} placeholder={label} value={words} spellCheck={false} onChange={e => change(e.target.value)}
      onKeyDown={e => {
        if (e.nativeEvent.isComposing || e.nativeEvent.keyCode === 229) return
        if (e.key === 'Enter') step(e.shiftKey ? -enter : enter)
        else if (e.key === 'Escape') close()
        else return
        e.preventDefault()
      }}/>
    <span role="status">{status}</span>
    <IconButton name="up" label={say('이전')} title={say('이전') + key(-1)} onClick={() => step(-1)}/>
    <IconButton name="down" label={say('다음')} title={say('다음') + key(1)} onClick={() => step(1)}/>
    <IconButton name="close" label={say('닫기')} onClick={close}/></div>
}
