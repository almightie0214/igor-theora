import { useContext } from 'react'
import { Icon, IconButton } from './icons'
import { Rows } from './rows'
import { say } from './text'

/** The box before a row's name while rows are being picked. */
export function Tick({id}: {id: string}) {
  const {picks} = useContext(Rows)
  const on = picks.rows.some(i => i.id === id)
  return <span className={'tick' + (on ? ' on' : '')}>{on && <Icon name="check"/>}</span>
}

/** How many are picked and what can be done to them. It stands where the person picks. */
export function PickBar() {
  const {picks, forPicked, open} = useContext(Rows)
  return <div className="pickbar" role="toolbar" aria-label={say('고른 대화')}>
    <b>{picks.rows.length ? say('{n}개 골랐습니다', {n: picks.rows.length}) : say('대화를 눌러 고르세요')}</b>
    {picks.rows.length > 0 && <div>{forPicked.map(c => <button key={c.name} type="button" className="btn" data-bar={c.page} aria-haspopup={c.page && 'menu'} onClick={e => {
      if (!c.page) return void c.run()
      const {left, bottom} = e.currentTarget.getBoundingClientRect()
      open(c.page, 'bar', {x: left, y: bottom + 4}, c.page)
    }}>{c.icon && <Icon name={c.icon}/>}{c.name}</button>)}</div>}
    <IconButton name="close" label={say('고르기 끝내기')} title={say('고르기 끝내기') + ' · Esc'} onClick={picks.end}/></div>
}
