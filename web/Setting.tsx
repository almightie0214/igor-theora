import { useEffect, useRef, type KeyboardEvent, type ReactNode } from 'react'
import { Icon, IconButton } from './icons'
import { settingRows, type SettingId } from './settingRows'
import { say } from './text'

/** What a line says on its left: its name, whether only this device keeps it, and a sentence when the name is not enough. */
export function LineName({name, device, note}: {name: ReactNode; device?: boolean; note?: ReactNode}) {
  return <span className="s-name">{name}{device && <i className="s-device">{say('이 기기에만')}</i>}{note && <small>{note}</small>}</span>
}

/** A line of the settings: its name from the table and what changes it. With check the whole line presses its switch.
 * under: it belongs to what the line above chose. */
export function Setting({of, note, check, under, children}: {of: SettingId; note?: ReactNode; check?: boolean; under?: boolean; children?: ReactNode}) {
  const Line = check ? 'label' : 'div', {name, device} = settingRows[of]
  return <Line className={under ? 's-row under' : 's-row'} data-setting={of}><LineName name={name} device={device} note={note}/>{children}</Line>
}

export function CheckSetting({of, note, on, disabled, change}: {of: SettingId; note?: ReactNode; on: boolean; disabled?: boolean; change: (on: boolean) => void}) {
  return <Setting of={of} note={note} check><input className="s-switch s-end" type="checkbox" role="switch" checked={on} disabled={disabled} onChange={e => change(e.target.checked)}/></Setting>
}

export function ChoiceSetting<T extends string | number>({of, note, value, choices, choose}: {of: SettingId; note?: ReactNode; value: T; choices: readonly (readonly [T, ReactNode])[]; choose: (value: T) => void}) {
  return <Setting of={of} note={note}><div className="s-seg s-end" role="group" aria-label={settingRows[of].name}>
    {choices.map(([one, label]) => <button type="button" key={one} aria-pressed={value === one} onClick={() => choose(one)}>{label}</button>)}</div></Setting>
}

/** A choice of many, or of long names. */
export function PickSetting({of, note, under, value, disabled, choices, choose}: {of: SettingId; note?: ReactNode; under?: boolean; value: string; disabled?: boolean; choices: readonly (readonly [string, string])[]; choose: (value: string) => void}) {
  return <Setting of={of} note={note} under={under}><select className="s-pick s-end" aria-label={settingRows[of].name} value={value} disabled={disabled} onChange={e => choose(e.target.value)}>
    {choices.map(([one, label]) => <option key={one} value={one}>{label}</option>)}</select></Setting>
}

/** Words or a number a person writes. They are kept once the person leaves the box or presses Enter. */
export function FieldSetting({of, note, under, value, placeholder, maxLength, number, unit, keep}: {
  of: SettingId; note?: ReactNode; under?: boolean; value: string; placeholder?: string; maxLength?: number; number?: {min: number; max: number; step: number}; unit?: string; keep: (value: string) => void
}) {
  const done = (box: HTMLInputElement) => { if (box.value.trim() !== value) keep(box.value.trim()) }
  return <Setting of={of} note={note} under={under}><span className="s-end"><input key={value} className={number ? 's-in short' : 's-in'} type={number ? 'number' : 'text'} {...number} defaultValue={value} placeholder={placeholder}
    aria-label={settingRows[of].name} maxLength={maxLength} spellCheck={false} autoComplete="off" onBlur={e => done(e.currentTarget)}
    onKeyDown={e => {if (e.key === 'Enter' && !e.nativeEvent.isComposing) done(e.currentTarget)}}/>{unit && <small>{unit}</small>}</span></Setting>
}

/** A line that opens a page in the place of the section. page: the name of it in the address, by which the line gets the focus back. */
export function OpenRow({of, name, note, end, bad, page, open}: {of?: SettingId; name?: ReactNode; note?: ReactNode; end?: ReactNode; /** What is wrong on that page. */ bad?: ReactNode; page?: string; open: () => void}) {
  return <div className="s-open" data-setting={of}><button type="button" className="s-row" data-page={page} onClick={open}><LineName name={name ?? settingRows[of!].name} note={note}/><small className="s-end">{end}</small><Icon name="chev"/></button>
    {bad && <small role="alert">{bad}</small>}</div>
}

/** What one line of a section opens in its place, with the way back. text: it fills the height and scrolls in its own box. */
export function InnerPage({title, note, end, text, back, children}: {title: ReactNode; note?: ReactNode; end?: ReactNode; text?: boolean; back: () => void; children: ReactNode}) {
  const page = useRef<HTMLDivElement>(null)
  // The line that was pressed is gone, so the keys go on from here.
  useEffect(() => { page.current!.querySelector('button')!.focus({preventScroll: true}) }, [])
  function onKeyDown(e: KeyboardEvent) {
    if (e.key !== 'Escape' || e.defaultPrevented || e.nativeEvent.isComposing) return
    e.preventDefault(); e.stopPropagation()
    back()
  }
  return <div ref={page} className={text ? 's-inner s-text-page' : 's-inner'} onKeyDown={onKeyDown}><div className="s-head"><IconButton name="back" label={say('뒤로')} onClick={back}/><h2>{title}</h2><small>{note}</small>{end && <span className="s-end">{end}</span>}</div>{children}</div>
}
