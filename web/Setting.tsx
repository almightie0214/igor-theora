import type { ReactNode } from 'react'
import { settingRows, type SettingId } from './settingRows'

/** A line of the settings: its name from the table, what it means, and what changes it. With check the whole line ticks its box. */
export function Setting({of, note, check, children}: {of: SettingId; note?: ReactNode; check?: boolean; children: ReactNode}) {
  const Line = check ? 'label' : 'div'
  return <Line className="s-row" data-setting={of}><span>{settingRows[of].name}</span>{note && <small>{note}</small>}{children}</Line>
}

export function CheckSetting({of, note, on, disabled, change}: {of: SettingId; note?: ReactNode; on: boolean; disabled?: boolean; change: (on: boolean) => void}) {
  return <Setting of={of} note={note} check><input className="s-end" type="checkbox" checked={on} disabled={disabled} onChange={e => change(e.target.checked)}/></Setting>
}

export function ChoiceSetting<T extends string | number>({of, value, choices, choose}: {of: SettingId; value: T; choices: readonly (readonly [T, ReactNode])[]; choose: (value: T) => void}) {
  return <Setting of={of}><div className="s-seg s-end" role="group" aria-label={settingRows[of].name}>
    {choices.map(([one, label]) => <button type="button" key={one} aria-pressed={value === one} onClick={() => choose(one)}>{label}</button>)}</div></Setting>
}
