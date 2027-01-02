import { useEffect, useRef, useState } from 'react'
import { ConfirmAction } from './Modal'
import { Dialog } from '@astryxdesign/core/Dialog'
import { errorText, request } from './api'
import { Icon, IconButton } from './icons'
import { Loading } from './Loading'
import { Markdown } from './Markdown'
import { InnerPage } from './Setting'
import { settingRows } from './settingRows'
import { SkillAdd } from './SkillAdd'
import { useRead } from './useRead'
import './mcp.css'
import './skills.css'
import { say } from './text'

// A settings row carries the kind used for both switch and delete requests.
interface Item {
  kind: 'skill' | 'plugin' // Selects the endpoint for the installed name.
  name: string; description?: string; error?: string
  on: boolean // Applies to new conversations only.
  skills?: {name: string; description?: string}[]; rules?: string[]; start_hooks?: string[]; unused?: string[]
}
// The server separates installed items by kind.
export interface SkillList { skills: Omit<Item, 'kind'>[]; plugins: Omit<Item, 'kind'>[]; /** How many characters a new conversation gets of those that are on. */ size: number;
  /** The folder of the skills. */ dir: string; /** Those that come with Theora, to be added. */ ready: string[]; error?: string }
interface External { harness: string; kind: Item['kind']; name: string; description?: string; path: string; problem?: string }
export interface Installed { kind: Item['kind']; name: string; skipped?: string[] }

// Match the server's case-insensitive collision rule for valid installation names.
const itemKey = (item: External) => item.kind + ':' + item.name.toLowerCase()
// Both operations address the requested name within its kind.
const itemURL = (item: Item) => '/api/' + item.kind + 's/' + encodeURIComponent(item.name)

// Keep the complete skill list separate from the clamped description.
function Parts({item}: {item: Item}) {
  const {skills, rules, start_hooks, unused} = item
  const rest = [rules?.length && say('규칙 {n}', {n: rules.length}), start_hooks?.length && say('시작 훅 {n}', {n: start_hooks.length}),
    unused?.length && say('Theora가 쓰지 않음: {list}', {list: unused.join(', ')})].filter(Boolean).join(' · ')
  return <div className="kparts">{!!skills?.length && <>{say('스킬 {n}:', {n: skills.length})}{' '}<span className="ks">{skills.map(s => s.name).join(', ')}</span>{rest && ' · '}</>}{rest}</div>
}

export const skippedText = (r: Installed) => r.skipped?.length ? say('{name}: 링크는 복사하지 않음 · {list}', {name: r.name, list: r.skipped.join(', ')}) : ''

function ImportDialog({close, done}: {close: () => void; done: (notes: string[]) => void}) {
  const [items, setItems] = useState<External[]>()
  const [err, setErr] = useState('')
  const [picks, setPicks] = useState(new Set<string>())
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    const controller = new AbortController()
    request<{items: External[]; error?: string}>('/api/skills/external', undefined, controller.signal).then(r => {
      setItems(r.items); setErr(r.error || '')
    }, e => { if (!controller.signal.aborted) setErr(errorText(e)) })
    return () => controller.abort()
  }, [])
  const sources = new Map<string, External>()
  for (const item of items || []) {
    const key = itemKey(item)
    if (!item.problem && !sources.has(key)) sources.set(key, item)
  }
  // Apply either a row or a tool selection to the shared set of names.
  function select(keys: string[], checked: boolean) {
    const next = new Set(picks)
    for (const key of keys) {
      if (checked) next.add(key)
      else next.delete(key)
    }
    setPicks(next)
  }
  async function copy() {
    setBusy(true)
    const notes: string[] = []
    for (const [key, i] of sources) {
      if (!picks.has(key)) continue
      try { const r = await request<Installed>('/api/skills', {source: i.path}); if (r.skipped?.length) notes.push(skippedText(r)) }
      catch (e) { notes.push(i.harness + ' ' + i.name + ': ' + errorText(e)) }
    }
    setBusy(false)
    done(notes)
  }
  const harnesses = [...new Set(items?.map(i => i.harness))]
  return <Dialog isOpen width="40rem" className="mdlg" aria-label={say('다른 도구에서 가져오기')} onOpenChange={open => { if (!open) close() }}>
    <header><h2>{say('다른 도구에서 가져오기')}</h2></header>
    <div className="mb import-list">
      {err && <pre className="errt"><span className="e">{err}</span></pre>}
      {!items ? !err && <span className="dim">{say('찾는 중')}</span> : !items.length ? <span className="dim">{say('가져올 스킬과 플러그인이 없습니다')}</span> :
        harnesses.map(h => {
          const rows = items.filter(i => i.harness === h)
          const keys = rows.filter(i => !i.problem).map(itemKey)
          const count = keys.filter(k => picks.has(k)).length
          return <div role="group" aria-label={h} key={h}>
            <label className="tgroup"><input type="checkbox" disabled={!keys.length}
              ref={box => { if (box) box.indeterminate = count > 0 && count < keys.length }}
              checked={count > 0 && count === keys.length} onChange={e => select(keys, e.target.checked)}/>{h}</label>
            {rows.map(i => {
              const key = itemKey(i)
              const source = !i.problem && sources.get(key)
              return <label className={'skill-choice' + (i.problem ? ' off' : '')} key={i.path}>
                <input type="checkbox" disabled={!!i.problem} checked={!i.problem && picks.has(key)}
                  onChange={e => select([key], e.target.checked)}/>
                <div className="kmain"><div className="kname">{i.name}{i.kind === 'plugin' && <span className="plugin-tag">{say('플러그인')}</span>}</div>
                  {i.problem ? <div className="kerr"><span className="dot s6 err"/>{i.problem}</div> :
                    <div className="kdesc" title={i.description}>{i.description}</div>}
                  {source && source !== i && <div className="same">{say('같은 이름 · {harness} 것을 가져옵니다', {harness: source.harness})}</div>}
                </div>
              </label>
            })}
          </div>
        })}
    </div>
    <footer><button type="button" className="btn" onClick={close}>{say('취소')}</button>
      <button type="button" className="btn primary" disabled={busy || !picks.size} onClick={copy}>{busy ? say('가져오는 중') : picks.size ? say('가져오기 {size}', {size: picks.size}) : say('가져오기')}</button></footer>
  </Dialog>
}

const textKey = (kind: Item['kind'], name: string) => encodeURIComponent(kind + ':' + name)
/** Opens what an installed one tells the model. */
export const skillPath = (name: string, kind: Item['kind'] = 'skill') => '/settings/tools#text-' + textKey(kind, name)

/** The files of a skill or plugin that go to the model. A conversation changes them. */
function ItemText({item, back, talk}: {item: Item; back: () => void; talk: (words: string) => void}) {
  const read = useRead<{path: string; files: {name: string; text: string}[]}>(itemURL(item) + '/text', 0), data = read?.data
  return <InnerPage text title={item.name} note={item.kind === 'plugin' ? say('플러그인') : say('스킬')} back={back} end={data && <button type="button" className="btn"
    onClick={() => talk(say('{file}를 고쳐 줘. 바꿀 것: ', {file: '`' + data.path + '`'}))}><Icon name="comment"/>{say('대화로 고치기')}</button>}>
    {read?.error ? <div className="banner err" role="alert">{read.error}</div> : !data ? <Loading/> : <div className="read">
      {item.start_hooks?.length ? <><h3>{say('새 대화를 열 때 실행')}</h3>{item.start_hooks.map(line => <pre key={line}>{line}</pre>)}</> : null}
      {data.files.map(({name, text}) => <section key={name}>{item.kind === 'plugin' && <h3><code>{name}</code></h3>}<Markdown text={text.replace(/^\ufeff?---\r?\n[\s\S]*?\r?\n---[ \t]*(\r?\n|$)/, '')}/></section>)}</div>}
  </InnerPage>
}

export function SkillSettings({version, open, go, talk}: {version: number; /** The one to read, as in its address. */ open: string; go: (address: string) => void; /** Opens a new conversation with words in its box. */ talk: (words: string) => void}) {
  const [local, setLocal] = useState(0)
  const list = useRead<SkillList>('/api/skills', version + local)
  const [dialog, setDialog] = useState<'add' | 'import'>()
  const [remove, setRemove] = useState<Item>()
  const [failure, setFailure] = useState('')
  const [notes, setNotes] = useState<string[]>([])
  const reload = () => setLocal(v => v + 1)
  async function toggle(p: Item) {
    try { await request(itemURL(p), {on: !p.on}, undefined, 'PUT'); setFailure('') }
    catch (e) { setFailure(errorText(e)) }
    reload()
  }
  async function del() {
    if (!remove) return
    try { await request(itemURL(remove), undefined, undefined, 'DELETE'); setFailure('') }
    catch (e) { setFailure(errorText(e)) }
    setRemove(undefined); reload()
  }
  const section = useRef<HTMLElement>(null), left = useRef('')
  // Coming back from a text gives its line the focus.
  useEffect(() => {
    if (!open && left.current) section.current?.querySelector<HTMLElement>('[data-text="' + left.current + '"]')?.focus()
    left.current = open
  }, [open])
  const error = list?.error || list?.data?.error || failure
  const data = list?.data
  const rows: Item[] = data ? [
    ...data.skills.map(s => ({...s, kind: 'skill' as const})),
    ...data.plugins.map(p => ({...p, kind: 'plugin' as const})),
  ] : []
  rows.sort((a, b) => a.name.localeCompare(b.name, 'en', {sensitivity: 'base'}))
  const shown = rows.find(r => textKey(r.kind, r.name) === open)
  if (shown) return <ItemText item={shown} back={() => go('/settings/tools')} talk={talk}/>
  return <section className="s-group" ref={section} aria-label={settingRows.skills.name}>
    <div className="s-head" data-setting="skills"><h2>{settingRows.skills.name}</h2><span className="s-end">
      {data && <button type="button" className="btn" onClick={() => talk(say('스킬을 만들어 줘. `{dir}`에 영문 이름으로 폴더를 만들고, 그 안 `SKILL.md`의 앞머리에 name과 description을 넣고, 할 일을 순서대로 적어 줘. 스킬이 할 일: ', {dir: data.dir}))}><Icon name="comment"/>{say('대화로 만들기')}</button>}
      <button type="button" className="btn" onClick={() => setDialog('import')}><Icon name="dl"/>{say('가져오기')}</button>
      <button type="button" className="btn" onClick={() => setDialog('add')}><Icon name="plus"/>{say('추가')}</button></span></div>
    {error && <div className="banner err" role="alert">{error}</div>}
    {notes.map(n => <div className="banner" role="status" key={n}><span className="bt">{n}</span></div>)}
    {data && !data.skills.length && !data.plugins.length && <p className="s-muted">{say('설치된 스킬과 플러그인이 없습니다.')}</p>}
    {rows.map(item => <div className={'s-row krow' + (item.on ? '' : ' off')} key={item.kind + ':' + item.name}>
      <button type="button" className="kmain" data-text={textKey(item.kind, item.name)} onClick={() => go(skillPath(item.name, item.kind))}>
        <div className="kname">{item.name}</div>
        {item.description && <div className="kdesc" title={item.description}>{item.description}</div>}
        {item.kind === 'plugin' && <Parts item={item}/>}
        {item.error && <div className="kerr">{item.error}</div>}
      </button>
      <span className="kside">
        <span className="s-hide"><IconButton name="trash" label={say('{name} 지우기', {name: item.name})} onClick={() => setRemove(item)}/></span>
        <button type="button" className="sw" role="switch" aria-checked={item.on} aria-label={item.on ? say('{name} 끄기', {name: item.name}) : say('{name} 켜기', {name: item.name})} onClick={() => toggle(item)}/>
      </span>
    </div>)}
    {dialog === 'add' && data && <SkillAdd ready={data.ready} have={data.skills.map(s => s.name)} added={reload} close={() => setDialog(undefined)} done={r => { setDialog(undefined); setNotes(r.skipped?.length ? [skippedText(r)] : []); reload() }}/>}
    {dialog === 'import' && <ImportDialog close={() => setDialog(undefined)} done={n => { setDialog(undefined); setNotes(n); reload() }}/>}
    {remove && <ConfirmAction action="delete" close={() => setRemove(undefined)} confirm={del}
      title={say('{name}를 지울까요?', {name: remove.name})} description={(remove.kind === 'plugin' ? say('플러그인 폴더를 Theora 홈에서 지웁니다.') : say('스킬 폴더를 Theora 홈에서 지웁니다.')) + ' ' + say('다른 도구에서 가져온 원본은 그대로입니다.')}/>}
  </section>
}
