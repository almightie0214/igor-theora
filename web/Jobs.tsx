import { Popover } from '@astryxdesign/core/Popover'
import { useState } from 'react'
import { panelPath } from './api'
import type { View } from './conversation'
import { IconButton } from './icons'
import { JobControls } from './Sandbox'
import { hideSecrets } from './Secret'
import { VisibleClock } from './VisibleClock'
import { WorkTime } from './Working'
import { say } from './text'

/** The commands still running behind the conversation. Pressed, it lists them. */
export function Jobs({view, navigate}: {view: View; navigate: (path: string) => void}) {
  const [open, setOpen] = useState(false)
  const n = view.jobs.length
  if (!n) return null
  return <Popover label={say('도는 명령')} placement="above" padding={0} hasCloseButton={false} isOpen={open} onOpenChange={setOpen} className="pick-pop" content={open && <div className="joblist"><VisibleClock active>
    {view.jobs.map(job => <div className="jobrow" key={job.n}><code title={hideSecrets(job.command)}>{hideSecrets(job.command)}</code><WorkTime since={job.started_at}/>
      <IconButton name="term" label={say('터미널에서 보기')} onClick={() => {setOpen(false); navigate(panelPath(view.id, 'terminal', {job: job.n}))}}/>
      <JobControls conversation={view.id} job={job} run={view.run} icon/></div>)}</VisibleClock></div>}>
    {trigger => <button type="button" className="jobs" {...trigger}><i className="dot run s6"/>{say('명령 {n}개 도는 중', {n})}</button>}
  </Popover>
}
