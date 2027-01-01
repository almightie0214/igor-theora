import { useEffect, useRef, useState } from 'react'
import { Dialog } from '@astryxdesign/core/Dialog'
import { errorText, projectName, request, type Project } from './api'
import { asTarget, chatModels, isHeld, offered, useChatModels, type Target } from './ChatModel'
import { IconButton } from './icons'
import { modelLabel } from './models'
import { dayName, intervals, inWords, readsOnly, thenNext, week, type Every, type Schedule } from './schedule'
import { Specified } from './ScheduleCard'
import { say } from './text'
import { byCompany, checkUsedModels, type UsedModel } from './UsedModels'
import { useRead } from './useRead'
import { local, nine } from './When'

const units = [['day', say('매일')], ['weekday', say('평일')], ['week', say('매주')], ['minutes', say('몇 시간마다')], ['once', say('한 번')]] as const
const ideas = [say('어제 한 일을 정리해 줘.'), say('쓰는 라이브러리에 새 버전이 나왔는지 봐 줘. 없으면 알리지 마.')]
const key = (t: {provider: string; model: string}) => t.provider + '/' + t.model

/** The models that can be held to reading, and those that cannot, which are not to be picked. */
function Models({models, value, set}: {models: UsedModel[]; value?: Target; set: (model: Target) => void}) {
  const groups = byCompany(models.filter(offered)).map(g => ({...g, models: g.models.map(({model, same}) => same.find(m => value && key(m) === key(value)) ?? same.find(isHeld) ?? model)}))
  const picked = value && models.find(m => key(m) === key(value)), efforts = value ? [...new Set([...picked?.efforts ?? [], value.effort])] : []
  return <div className="s-field"><label htmlFor="schedule-model">{say('모델#하나')}</label><div>
    <select id="schedule-model" value={value && key(value)} onChange={e => set(asTarget(groups.flatMap(g => g.models).find(m => key(m) === e.target.value)!, value?.effort))}>
      {/* An earlier version is not among them, and what has it keeps it. */}
      {value && !groups.some(g => g.models.some(m => key(m) === key(value))) && <option value={key(value)}>{modelLabel(value.model, value.provider)}</option>}
      {groups.map(g => <optgroup key={g.id} label={g.name}>{g.models.map(m => <option key={key(m)} value={key(m)} disabled={!isHeld(m)}>{modelLabel(m.model, m.provider)}{!isHeld(m) && ' · ' + say('읽기만 하게 할 수 없음')}</option>)}</optgroup>)}</select>
    {value && efforts.length > 1 && <select className="s-quiet" aria-label={say('{name} 추론 수준', {name: modelLabel(value.model, value.provider)})} value={value.effort} onChange={e => set({...value, effort: e.target.value})}>
      {efforts.map(e => <option key={e} value={e}>{e || say('기본')}</option>)}</select>}</div></div>
}

/** Makes a schedule, or changes the one given. */
export function ScheduleWindow({of, repo, projects, close, saved}: {of?: Schedule; repo: string; projects: Project[]; close: () => void; saved: (id: number) => void}) {
  const task = of?.kind === 'task'
  const title = of ? say('예약 고치기') : say('새 예약'), box = useRef<HTMLTextAreaElement>(null)
  const [body, setBody] = useState(of?.body ?? ''), [place, setFolder] = useState(of?.repo), folder = place ?? (repo || projects[0]?.repo || '')
  const [every, setEvery] = useState<Required<Every>>(() => ({unit: 'weekday', clock: '09:00', days: [1], minutes: 60, at: nine(1).toISOString(), ...of?.every}))
  const [chosen, setModel] = useState(of?.model)
  const models = useChatModels(0)?.data?.models, last = useRead<{model: Target | null}>(of ? '' : '/api/conversations/defaults', 0)
  const model = chosen ?? (models && last?.data && chatModels(models, last.data.model ?? undefined, [], () => {}, true).held)
  const [next, setNext] = useState(''), [wrong, setWrong] = useState(''), [error, setError] = useState(''), [busy, setBusy] = useState(false)
  useEffect(checkUsedModels, [])
  const when = JSON.stringify(every)
  useEffect(() => {
    const stop = new AbortController()
    request<{next: string}>('/api/schedules/next', JSON.parse(when), stop.signal).then(({next}) => { setNext(next); setWrong('') }, e => { if (!stop.signal.aborted) setWrong(errorText(e)) })
    return () => stop.abort()
  }, [when])
  const set = (change: Partial<Every>) => setEvery(was => ({...was, ...change}))
  async function save(now = false) {
    if (busy) return
    if (!task && !body.trim()) { setError(say('보낼 말을 적어 주세요')); return box.current?.focus() }
    setBusy(true); setError('')
    try {
      const {id} = await request<{id: number}>('/api/schedules' + (of ? '/' + of.id : ''), task ? {every} : {repo: folder, body, model, every}, undefined, of ? 'PUT' : 'POST')
      saved(id)
      close()
      if (now) await request('/api/schedules/' + id + '/run', {}).finally(() => saved(id))
    } catch (e) { setError(errorText(e)) } finally { setBusy(false) }
  }
  const clock = <input type="time" value={every.clock} required aria-label={say('시각')} onChange={e => { if (e.target.value) set({clock: e.target.value}) }}/>
  const off = busy || !task && (!folder || !model) || !!wrong
  return <Dialog isOpen width={520} className="mdlg schedule-win" aria-label={title} onOpenChange={open => { if (!open) close() }}>
    <header><h2>{title}</h2><IconButton name="close" label={say('닫기')} onClick={close}/></header>
    <div className="mb">{task ? <><p>{say('Task 예약입니다. 명세를 바꾸려면 대화에서 새로 만들어 달라고 하고 이것은 지우세요.')}</p><Specified spec={of!.spec!}/></> : <><label className="s-field">{say('보낼 말')}<textarea ref={box} data-autofocus value={body} placeholder={say('차례마다 새 대화에 보낼 말')} onChange={e => setBody(e.target.value)}/></label>
      {!of && <div className="ideas">{ideas.map(idea => <button type="button" key={idea} onClick={() => setBody(idea)}>{idea}</button>)}</div>}
      <div className="pair"><label className="s-field">{say('프로젝트#하나')}<select value={folder} onChange={e => setFolder(e.target.value)}>
        {folder && !projects.some(p => p.repo === folder) && <option value={folder}>{projectName(projects, folder)}</option>}{projects.map(p => <option key={p.repo} value={p.repo}>{p.name}</option>)}</select></label>
        <Models models={models ?? []} value={model || undefined} set={setModel}/></div></>}
      <div className="s-field">{say('언제')}<div className="s-seg" role="group" aria-label={say('언제')}>{units.map(([unit, name]) => <button type="button" key={unit} aria-pressed={every.unit === unit} onClick={() => set({unit})}>{name}</button>)}</div>
        <div className="at">{every.unit === 'week' && <div className="days" role="group" aria-label={say('요일')}>{week.map(day => <button type="button" key={day} aria-pressed={every.days.includes(day)}
          onClick={() => { const days = every.days.includes(day) ? every.days.filter(d => d !== day) : [...every.days, day]; if (days.length) set({days}) }}>{dayName(day)}</button>)}</div>}
          {every.unit === 'minutes' ? <select value={every.minutes} aria-label={say('간격')} onChange={e => set({minutes: Number(e.target.value)})}>{Object.entries(intervals).map(([n, name]) => <option key={n} value={n}>{name}</option>)}</select>
            : every.unit === 'once' ? <input type="datetime-local" min={local(new Date(Date.now() + 6e4))} value={local(new Date(every.at))} aria-label={say('날짜와 시각')} aria-invalid={!!wrong} onChange={e => { if (e.target.value) set({at: new Date(e.target.value).toISOString()}) }}/> : clock}</div></div>
      <p className="when" role="status">{wrong || [inWords(every), thenNext(every, next)].filter(Boolean).join(' ')}</p>
      {!task && <p className="dim">{readsOnly}</p>}
      {error && <p role="alert" className="input-error">{error}</p>}</div>
    <footer><button type="button" className="btn" onClick={close}>{say('취소')}</button>
      {!of && <button type="button" className="btn" disabled={off} onClick={() => void save(true)}>{say('만들고 지금 돌려 보기')}</button>}
      <button type="button" className="btn primary" disabled={off} onClick={() => void save()}>{of ? say('저장') : say('만들기')}</button></footer>
  </Dialog>
}
