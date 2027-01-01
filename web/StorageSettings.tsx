import { useState } from 'react'
import { errorText, request, type Project } from './api'
import { inApp } from './Desktop'
import { ConfirmAction, SureButton } from './Modal'
import { MoveSetting } from './MoveSettings'
import { wipeOwn } from './ownPages'
import { usePreferences, type Preferences } from './preferences'
import type { Problems } from './Problems'
import { ChoiceSetting, Setting } from './Setting'
import { Space } from './Space'
import { narrow } from './tabs'
import { say } from './text'
import { toast, toastFailure } from './Toast'

/** What this PC keeps, and when it goes. */
export function StorageSettings({projects, problems, archive, go}: {projects: Project[]; problems?: Problems; archive: (kind: 'task' | 'conversation', id: string) => Promise<void>; go: (address: string) => void}) {
  const {archive_after, error, save} = usePreferences()
  return <>{error && <p role="alert" className="banner err">{error}</p>}
    <section className="s-group"><div className="s-head"><h2>{say('저절로 정리')}</h2></div>
      <ChoiceSetting of="archiveAfter" note={say('지우지 않고 보관함으로 옮깁니다')} value={archive_after} choices={[[0, say('안 함')], [7, say('{n}일', {n: 7})], [14, say('{n}일', {n: 14})], [30, say('{n}일', {n: 30})]]} choose={archive_after => void save({archive_after})}/>
      <DeleteAfter/>
    </section>
    <Space projects={projects} archive={archive} go={go}/>
    <section className="s-group"><div className="s-head"><h2>{say('옮기고 지우기')}</h2></div>
      <MoveSetting/>
      {problems?.here && !narrow() && <Setting of="folder"><button type="button" className="btn s-end" onClick={() => void request('/api/settings/reveal', {}).catch(toastFailure)}>{say('열기')}</button></Setting>}
      {inApp() && <Setting of="pages"><SureButton className="btn danger s-end" label={say('지우기')} sure={say('정말 지우기')} run={() => void wipeOwn().then(() => toast(say('패널 브라우저 자료를 지웠습니다')), toastFailure)}/></Setting>}
    </section>
  </>
}

/** Archives that are older than what the person picks go at once, so these are counted and asked for first. */
function DeleteAfter() {
  const {delete_after: days, save} = usePreferences()
  const [old, setOld] = useState<{days: Preferences['delete_after']; count: number}>()
  const [error, setError] = useState('')
  async function choose(next: Preferences['delete_after']) {
    setError('')
    try {
      const count = next && (await request<{archived_at: string}[]>('/api/archives')).filter(i => Date.now() - Date.parse(i.archived_at) >= next * 864e5).length
      if (count) setOld({days: next, count})
      else void save({delete_after: next})
    } catch (e) { setError(errorText(e)) }
  }
  return <><ChoiceSetting of="deleteAfter" note={say('지우면 되돌릴 수 없습니다')} value={days} choose={next => void choose(next)}
    choices={[[0, say('안 함')], [30, say('{n}일', {n: 30})], [90, say('{n}일', {n: 90})], [365, say('1년')]]}/>
    {error && <p role="alert">{error}</p>}
    {old && <ConfirmAction title={say('보관본 {n}개를 지울까요?', {n: old.count})} action="delete" label={say('지우고 저장')} close={() => setOld(undefined)}
      description={<p>{say('{n}일이 지난 보관본 {c}개가 지금 지워집니다. 되돌릴 수 없습니다.', {n: old.days, c: old.count})}</p>} confirm={() => void save({delete_after: old.days})}/>}
  </>
}
