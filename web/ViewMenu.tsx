import { useRef } from 'react'
import { Icon, IconButton } from './icons'
import { useFloating, useMenu } from './menu'
import { usePreferences, type Preferences } from './preferences'
import { say } from './text'

const groups: [Preferences['group'], string][] = [['none', say('묶지 않음')], ['project', say('프로젝트#열')], ['date', say('날짜')], ['state', say('상태')], ['label', say('꼬리표')]]
const lines: [Preferences['rows'][number], string][] = [['line', say('요약')], ['proj', say('프로젝트#열')], ['branch', say('브랜치')], ['stat', say('바뀐 줄')]]

/** How the list beside the screens looks: one thing it groups by, and what stands under each title. */
export function ViewMenu() {
  const {group, rows, save} = usePreferences()
  const {show, setShow, box, onKeyDown} = useMenu()
  const button = useRef({x: 0, y: 0})
  useFloating(show, box, button.current, () => null, () => setShow(false))
  return <div ref={box} onKeyDown={onKeyDown}>
    <IconButton name="sliders" label={say('목록 보기 방식')} aria-haspopup="menu" aria-expanded={show} onClick={e => {
      const {left, bottom} = e.currentTarget.getBoundingClientRect()
      button.current = {x: left, y: bottom + 6}
      setShow(!show)
    }}/>
    {show && <div className="menu on card viewpop" role="menu" aria-label={say('목록 보기 방식')}>
      <div className="vgroup" role="group" aria-label={say('묶는 기준')}><h6>{say('묶는 기준')}</h6>
        {groups.map(([key, name]) => <button type="button" key={key} role="menuitemradio" aria-checked={group === key} onClick={() => void save({group: key})}><i className="pickmark round"/>{name}</button>)}</div>
      <div className="vrows" role="group" aria-label={say('줄에 보일 것')}><h6>{say('줄에 보일 것')}</h6>
        {lines.map(([key, name]) => <button type="button" key={key} role="menuitemcheckbox" aria-checked={rows.includes(key)} onClick={() => void save({rows: rows.includes(key) ? rows.filter(r => r !== key) : [...rows, key]})}>
          <i className="pickmark">{rows.includes(key) && <Icon name="check"/>}</i>{name}</button>)}</div>
    </div>}
  </div>
}
