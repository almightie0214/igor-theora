import { useState, type ReactNode } from 'react'
import { actionIds, actionName, actions, groups, keyFor, keyName, keyNow, Keys, pressed, useHeldKeys, type ActionId } from './actions'
import { inApp, send, useDesktop, type Desktop } from './Desktop'
import { IconButton } from './icons'
import { barred, isBare, isFixed, withKey, without } from './keyChoice'
import { usePreferences } from './preferences'
import { settingRows } from './settingRows'
import { say } from './text'
import { toast } from './Toast'
import { useViewWidth } from './useColumns'

// One key more than a letter would take it from every other program, as Ctrl+C.
const reachable = /^(?:Ctrl\+Alt\+Shift|Ctrl\+Alt|Ctrl\+Shift|Alt\+Shift)\+(?:[A-Z\d]|F[1-9]|F1[0-2])$/

const Line = ({name, note, back, taking, value, press, stop}: {name: string; note?: ReactNode; back?: () => void; taking: boolean; value: string; press: () => void; stop: () => void}) =>
  <div className="key-line"><span>{name}</span>{note}
    {back && <IconButton className="ib-sm" name="undo" label={say('처음 키로')} onClick={back}/>}
    <button type="button" className="key-pick" aria-label={name + ' ' + (value ? keyName(value) : say('키 없음#단축키'))} aria-pressed={taking} onClick={press} onBlur={stop}>
      {taking ? say('누를 키를 누르세요') : value ? <Keys of={value}/> : <small>{say('키 없음#단축키')}</small>}</button></div>

/** Takes the next key a person presses. Escape leaves things as they are, Backspace is no key. */
const taker = (done: (key?: string) => void) => (e: KeyboardEvent) => {
  if (/^(?:Control|Alt|Shift|Meta)$/.test(e.key)) return
  done(e.key === 'Escape' ? undefined : e.key === 'Backspace' ? '' : pressed(e))
}

/** The key that opens a new conversation from any program. Windows knows whether another one has it. */
function Hotkey({hotkey, hotkeyError, voice = false}: Pick<Desktop, 'hotkey' | 'hotkeyError'> & {voice?: boolean}) {
  const [taking, setTaking] = useState(false), [refused, setRefused] = useState(false)
  useHeldKeys(taking ? taker(key => {
    setTaking(false)
    if (key === undefined) return
    setRefused(!!key && !reachable.test(key))
    if (!key || reachable.test(key)) send((voice ? 'voice-hotkey ' : 'hotkey ') + (key || 'off'))
  }) : undefined)
  const problem = refused ? say('Ctrl, Alt, Shift 가운데 둘 이상과 글자, 숫자, F1~F12 가운데 하나를 함께 누르세요') : hotkeyError
  return <Line name={voice ? settingRows.voiceHotkey.name : settingRows.hotkey.name} note={problem && !taking && <small role="alert">{problem}</small>} taking={taking} value={hotkey} press={() => setTaking(true)} stop={() => setTaking(false)}/>
}

/** Every act with its key, each of which the person can change where there is a keyboard. */
export function KeyList({query}: {query: string}) {
  const {send: sends, keys, save} = usePreferences(), app = useDesktop(), phone = useViewWidth() < 760
  const [taking, setTaking] = useState<ActionId>()
  const [clash, setClash] = useState<{id: ActionId; key: string} & NonNullable<ReturnType<typeof barred>>>()
  const give = (id: ActionId, key: string, from = keys) => { setClash(undefined); void save({keys: withKey(from, id, key)}) }
  useHeldKeys(taking ? taker(key => {
    setTaking(undefined)
    if (key === undefined) return
    const no = key ? barred(taking, key) : undefined
    if (no) setClash({id: taking, key, ...no})
    else give(taking, key)
  }) : undefined)
  const found = (name: string, key: string) => (name + ' ' + keyName(key)).toLowerCase().includes(query.trim().toLowerCase())
  const listed = actionIds.filter(id => (actions[id].key || inApp() || isBare(id)) && found(actionName(actions[id]), keyFor(id, sends)))
  const line = (id: ActionId) => {
    const name = actionName(actions[id]), key = keyFor(id, sends)
    if (phone || isFixed(id)) return <div className="key-line fixed" key={id}><span>{name}</span>{key && <Keys of={key}/>}</div>
    const {by, key: wanted, why} = clash?.id === id ? clash : {}, note = why && <small role="alert">{why}</small>
    if (by) return <div className="key-line" key={id}><span>{name}</span>{note}
      <button type="button" className="s-text" onClick={() => give(id, wanted!, without(keys, by, wanted!))}>{say('바꿔 쓰기')}</button>
      <IconButton className="ib-sm" name="close" label={say('그만두기')} onClick={() => setClash(undefined)}/></div>
    return <Line key={id} name={name} note={note} back={keys[id] && (() => { const {[id]: _, ...rest} = keys; void save({keys: rest}) })} taking={taking === id} value={key}
      press={() => {setClash(undefined); setTaking(id)}} stop={() => setTaking(undefined)}/>
  }
  const sections = [...Object.entries(groups).map(([group, name]) => [name, listed.filter(id => actions[id].group === group && !isBare(id))] as const), [say('그 밖'), phone ? [] : listed.filter(isBare)] as const]
  const chatKey = app && found(settingRows.hotkey.name, app.hotkey)
  const voiceKey = app && found(settingRows.voiceHotkey.name, app.voiceHotkey ?? 'Ctrl+Alt+V')
  const anywhere = chatKey || voiceKey
  return <div className="key-list"><div className="key-groups">
    {anywhere && <section><h3>{say('어디서나')}</h3>{chatKey && app && <Hotkey {...app}/>} {voiceKey && app && <Hotkey voice hotkey={app.voiceHotkey ?? 'Ctrl+Alt+V'} hotkeyError={app.voiceHotkeyError}/>} </section>}
    {sections.map(([name, ids]) => ids.length > 0 && <section key={name}><h3>{name}</h3>{ids.map(line)}</section>)}
    {!anywhere && !listed.length && <p role="status">{say('찾은 것이 없습니다')}</p>}
  </div></div>
}

export function AllBack() {
  const {keys, save} = usePreferences()
  return Object.keys(keys).length > 0 && <button type="button" className="s-text" onClick={() => {
    void save({keys: {}})
    toast(say('모두 처음 키로 돌렸습니다'), () => save({keys}))
  }}>{say('모두 처음 키로')}</button>
}
