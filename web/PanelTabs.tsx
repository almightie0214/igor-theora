import type { ReactNode } from 'react'
import { Icon } from './icons'
import { say } from './text'

const taskTabs = ['progress', 'record', 'log', 'context', 'report', 'changes'] as const
const pieceTabs = ['talk', 'changes', 'context', 'report'] as const
const labels = {talk: say('대화#하나'), progress: say('진행'), record: say('기록'), log: say('명령#여럿'), context: say('컨텍스트'), report: say('보고'), changes: say('변경')}

export function PanelTabs({ selected, piece, choose, children }: {
  selected: string; /** What of a Task the tabs are of. The orchestrator and the reviewer change no files. */ piece?: 'piece' | 'role'; choose: (tab: string) => void; children?: ReactNode
}) {
  const tabs = piece ? pieceTabs.filter(tab => piece === 'piece' || tab !== 'changes') : taskTabs
  return <div className="ptabs" role="tablist" aria-label={piece ? say('조각 보기') : say('Task 패널 보기')}>{tabs.map((tab, i) => {
    const label = labels[tab]
    return <button key={tab} id={'tab-' + tab} className="ptab" role="tab" aria-selected={selected === tab}
      aria-controls="panel-body" tabIndex={selected === tab ? 0 : -1} title={label} aria-label={label}
      onClick={() => { if (selected !== tab) choose(tab) }}
      onKeyDown={e => {
        const index = {Home: 0, End: tabs.length - 1, ArrowLeft: (i + tabs.length - 1) % tabs.length, ArrowRight: (i + 1) % tabs.length}[e.key]
        if (index === undefined) return
        e.preventDefault()
        const next = tabs[index]
        document.getElementById('tab-' + next)?.focus()
        if (selected !== next) choose(next)
      }}><Icon name={tab === 'report' ? 'inbox' : tab === 'talk' ? 'comment' : tab}/><span className="lb">{label}</span></button>
  })}{children}</div>
}
