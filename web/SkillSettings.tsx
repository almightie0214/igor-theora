import { useEffect, useState } from 'react'
import { ConfirmAction } from './Modal'
import { Dialog } from '@astryxdesign/core/Dialog'
import { errorText, request } from './api'
import { Icon, IconButton } from './icons'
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
export interface SkillList { skills: Omit<Item, 'kind'>[]; plugins: Omit<Item, 'kind'>[]; /** How many characters a new conversation gets of those that are on. */ size: number; error?: string }
interface External { harness: string; kind: Item['kind']; name: string; description?: string; path: string; problem?: string }
interface Installed { kind: Item['kind']; name: string; skipped?: string[] }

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

const skippedText = (r: Installed) => r.skipped?.length ? say('{name}: 링크는 복사하지 않음 · {list}', {name: r.name, list: r.skipped.join(', ')}) : ''

function AddDialog({close, done}: {close: () => void; done: (r: Installed) => void}) {
  const [source, setSource] = useState('')
  const [path, setPath] = useState('')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  async function install() {
    setBusy(true)
    try { done(await request<Installed>('/api/skills', {source: source.trim(), ...(path.trim() ? {path: path.trim()} : {})})) }
    catch (e) { setErr(errorText(e)) }
    finally { setBusy(false) }
  }
  return <Dialog isOpen width={520} className="mdlg" aria-label={say('스킬·플러그인 추가')} onOpenChange={open => { if (!open) close() }}>
    <header><h2>{say('스킬·플러그인 추가')}</h2></header>
    <div className="mb">
      <p className="dim">{say('SKILL.md가 있는 폴더는 스킬로, plugin.json이나 skills/·rules/·hooks/가 있는 폴더는 플러그인으로 설치합니다. 원본을 Theora 홈에 복사합니다.')}</p>
      <label className="s-field">{say('폴더 경로 또는 Git 주소')}<input className="mono-in" value={source} spellCheck={false} autoComplete="off"
        placeholder="C:\skills\pdf · https://github.com/owner/repo" onChange={e => setSource(e.target.value)}/></label>
      <label className="s-field">{say('하위 폴더 (선택)')}<input className="mono-in" value={path} spellCheck={false} autoComplete="off"
        placeholder="skills/pdf" onChange={e => setPath(e.target.value)}/></label>
      {err && <pre className="errt"><span className="e">{err}</span></pre>}
    </div>
    <footer><button type="button" className="btn" onClick={close}>{say('취소')}</button>
      <button type="button" className="btn primary" disabled={busy || !source.trim()} onClick={install}>{busy ? say('설치 중') : say('설치')}</button></footer>
  </Dialog>
}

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
  return <Dialog isOpen width={640} className="mdlg" aria-label={say('다른 도구에서 가져오기')} onOpenChange={open => { if (!open) close() }}>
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

export function SkillSettings({version}: {version: number}) {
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
  const error = list?.error || list?.data?.error || failure
  const data = list?.data
  const rows: Item[] = data ? [
    ...data.skills.map(s => ({...s, kind: 'skill' as const})),
    ...data.plugins.map(p => ({...p, kind: 'plugin' as const})),
  ] : []
  rows.sort((a, b) => a.name.localeCompare(b.name, 'en', {sensitivity: 'base'}))
  return <section aria-label={say('스킬/플러그인')}>
    <div className="s-head" data-setting="skills"><span className="s-end">
      <button className="s-text" onClick={() => setDialog('import')}><Icon name="dl"/>{say('가져오기')}</button>
      <button className="s-text" onClick={() => setDialog('add')}><Icon name="plus"/>{say('추가')}</button></span></div>
    {error && <div className="banner err" role="alert">{error}</div>}
    {notes.map(n => <div className="banner" role="status" key={n}><span className="bt">{n}</span></div>)}
    {data && !data.skills.length && !data.plugins.length && <p className="dim">{say('설치된 스킬과 플러그인이 없습니다.')}</p>}
    {rows.map(item => <div className={'s-row krow' + (item.on ? '' : ' off')} key={item.kind + ':' + item.name}>
      <div className="kmain">
        <div className="kname">{item.name}</div>
        {item.description && <div className="kdesc" title={item.description}>{item.description}</div>}
        {item.kind === 'plugin' && <Parts item={item}/>}
        {item.error && <div className="kerr">{item.error}</div>}
      </div>
      <span className="kside">
        <span className="s-hide"><IconButton name="trash" label={say('{name} 지우기', {name: item.name})} onClick={() => setRemove(item)}/></span>
        <button type="button" className="sw" role="switch" aria-checked={item.on} aria-label={item.on ? say('{name} 끄기', {name: item.name}) : say('{name} 켜기', {name: item.name})} onClick={() => toggle(item)}/>
      </span>
    </div>)}
    {dialog === 'add' && <AddDialog close={() => setDialog(undefined)} done={r => { setDialog(undefined); setNotes(r.skipped?.length ? [skippedText(r)] : []); reload() }}/>}
    {dialog === 'import' && <ImportDialog close={() => setDialog(undefined)} done={n => { setDialog(undefined); setNotes(n); reload() }}/>}
    {remove && <ConfirmAction action="delete" close={() => setRemove(undefined)} confirm={del}
      title={say('{name}를 지울까요?', {name: remove.name})} description={(remove.kind === 'plugin' ? say('플러그인 폴더를 Theora 홈에서 지웁니다.') : say('스킬 폴더를 Theora 홈에서 지웁니다.')) + ' ' + say('다른 도구에서 가져온 원본은 그대로입니다.')}/>}
  </section>
}
