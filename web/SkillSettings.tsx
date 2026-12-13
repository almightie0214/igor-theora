import { useEffect, useState } from 'react'
import { AlertDialog } from '@astryxdesign/core/AlertDialog'
import { Dialog } from '@astryxdesign/core/Dialog'
import { errorText, request } from './api'
import { Icon, IconButton } from './icons'
import { useRead } from './useRead'
import './mcp.css'
import './skills.css'

interface Skill { name: string; description: string; path: string; error?: string }
interface Plugin { name: string; description?: string; dir: string; on: boolean; skills: Skill[]; rules?: string[]; start_hooks?: string[]; unused?: string[]; error?: string }
interface List { skills: Skill[]; plugins: Plugin[]; error?: string }
interface External { harness: string; kind: 'skill' | 'plugin'; name: string; description?: string; path: string; problem?: string }
interface Installed { kind: string; name: string; skipped?: string[] }
type Removal = {kind: 'skill' | 'plugin'; name: string}

const skippedText = (r: Installed) => r.skipped?.length ? `${r.name}: 링크는 복사하지 않음 · ${r.skipped.join(', ')}` : ''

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
  return <Dialog isOpen width={520} className="mdlg" aria-label="스킬·플러그인 추가" onOpenChange={open => { if (!open) close() }}>
    <header><h2>스킬·플러그인 추가</h2></header>
    <div className="mb">
      <p className="dim">SKILL.md가 있는 폴더는 스킬로, plugin.json이나 skills/·rules/·hooks/가 있는 폴더는 플러그인으로 설치합니다. 원본을 Theora 홈에 복사합니다.</p>
      <label className="s-field">폴더 경로 또는 Git 주소<input className="mono-in" value={source} spellCheck={false} autoComplete="off"
        placeholder="C:\skills\pdf · https://github.com/owner/repo" onChange={e => setSource(e.target.value)}/></label>
      <label className="s-field">하위 폴더 (선택)<input className="mono-in" value={path} spellCheck={false} autoComplete="off"
        placeholder="skills/pdf" onChange={e => setPath(e.target.value)}/></label>
      {err && <pre className="errt"><span className="e">{err}</span></pre>}
    </div>
    <footer><button type="button" className="btn" onClick={close}>취소</button>
      <button type="button" className="btn primary" disabled={busy || !source.trim()} onClick={install}>{busy ? '설치 중' : '설치'}</button></footer>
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
      setItems(r.items); setErr(r.error || ''); setPicks(new Set(r.items.filter(i => !i.problem).map(i => i.path)))
    }, e => { if (!controller.signal.aborted) setErr(errorText(e)) })
    return () => controller.abort()
  }, [])
  async function copy() {
    setBusy(true)
    const notes: string[] = []
    for (const i of items?.filter(i => picks.has(i.path)) || []) {
      try { const r = await request<Installed>('/api/skills', {source: i.path}); if (r.skipped?.length) notes.push(skippedText(r)) }
      catch (e) { notes.push(i.harness + ' ' + i.name + ': ' + errorText(e)) }
    }
    setBusy(false)
    done(notes)
  }
  const harnesses = [...new Set(items?.map(i => i.harness))]
  return <Dialog isOpen width={560} className="mdlg" aria-label="다른 도구에서 가져오기" onOpenChange={open => { if (!open) close() }}>
    <header><h2>다른 도구에서 가져오기</h2></header>
    <div className="mb">
      <p className="dim">이 PC의 Claude Code·Codex·Antigravity에 설치된 스킬과 플러그인입니다. 고른 것을 Theora 홈에 복사하므로, 원래 도구에서 바꾸거나 지워도 Theora 쪽은 그대로입니다.</p>
      {err && <pre className="errt"><span className="e">{err}</span></pre>}
      <div className="tres">{!items ? <span className="dim">찾는 중</span> : !items.length ? <span className="dim">설치된 스킬이 없습니다</span> :
        harnesses.map(h => <div key={h}><div className="kgroup">{h}</div>{items.filter(i => i.harness === h).map(i => {
          const off = !!i.problem
          return <label className={'ck prow' + (off ? ' off' : '')} key={i.path} title={i.path}>
            <input type="checkbox" disabled={off} checked={!off && picks.has(i.path)} onChange={e => {
              const next = new Set(picks); if (e.target.checked) next.add(i.path); else next.delete(i.path); setPicks(next) }}/>
            <b>{i.name}</b><span className="kkind">{i.kind === 'plugin' ? '플러그인' : '스킬'}</span><span className="mt kd">{i.description || i.path}</span>
            {i.problem && <span className="pst"><span className={'dot ' + (i.problem === '이미 설치됨' ? 'ring neu' : 'err')}/>{i.problem}</span>}</label>
        })}</div>)}</div>
    </div>
    <footer><button type="button" className="btn" onClick={close}>취소</button>
      <button type="button" className="btn primary" disabled={busy || !picks.size} onClick={copy}>{busy ? '가져오는 중' : '가져오기 ' + picks.size}</button></footer>
  </Dialog>
}

export function SkillSettings({version}: {version: number}) {
  const [local, setLocal] = useState(0)
  const list = useRead<List>('/api/skills', version + local)
  const [dialog, setDialog] = useState<'add' | 'import'>()
  const [remove, setRemove] = useState<Removal>()
  const [failure, setFailure] = useState('')
  const [notes, setNotes] = useState<string[]>([])
  const reload = () => setLocal(v => v + 1)
  async function toggle(p: Plugin) {
    try { await request('/api/plugins/' + encodeURIComponent(p.name), {on: !p.on}, undefined, 'PUT'); setFailure('') }
    catch (e) { setFailure(errorText(e)) }
    reload()
  }
  async function del() {
    if (!remove) return
    try { await request(`/api/${remove.kind === 'plugin' ? 'plugins' : 'skills'}/` + encodeURIComponent(remove.name), undefined, undefined, 'DELETE'); setFailure('') }
    catch (e) { setFailure(errorText(e)) }
    setRemove(undefined); reload()
  }
  const error = list?.error || list?.data?.error || failure
  const data = list?.data
  return <section aria-labelledby="skills-heading">
    <div className="s-head"><h2 id="skills-heading">스킬</h2><span className="s-end">
      <button className="s-text" onClick={() => setDialog('import')}><Icon name="dl"/>가져오기</button>
      <button className="s-text primary" onClick={() => setDialog('add')}><Icon name="plus"/>추가</button></span></div>
    <p className="dim kintro">대화 도우미는 설치된 스킬의 이름과 설명을 보고 필요할 때 SKILL.md를 읽습니다. 켠 플러그인의 규칙과 시작 훅 출력은 대화를 시작할 때 한 번 들어가 그 대화 내내 적용됩니다. 바꾼 내용은 새 대화부터 적용됩니다.</p>
    {error && <div className="banner err" role="alert">{error}</div>}
    {notes.map(n => <div className="banner" role="status" key={n}><span className="bt">{n}</span></div>)}
    {data && !data.skills.length && !data.plugins.length && <p className="dim">설치된 스킬과 플러그인이 없습니다.</p>}
    {data?.skills.map(s => <div className="s-row mrow krow" key={'s:' + s.name}>
      <span className="mn" title={s.name}>{s.name}</span><span className="kdesc" title={s.description}>{s.description}</span>
      <span className="s-end"><span className="s-hide"><IconButton name="trash" label={s.name + ' 지우기'} onClick={() => setRemove({kind: 'skill', name: s.name})}/></span></span>
      {s.error && <div className="merr">{s.error}</div>}</div>)}
    {!!data?.plugins.length && <h3 className="kgroup">플러그인</h3>}
    {data?.plugins.map(p => {
      const meta = [p.skills.length ? `스킬 ${p.skills.length}` : '', p.rules?.length ? `규칙 ${p.rules.length}` : '', p.start_hooks?.length ? `시작 훅 ${p.start_hooks.length}` : '',
        p.unused?.length ? 'Theora가 쓰지 않음: ' + p.unused.join(', ') : ''].filter(Boolean).join(' · ')
      return <div className="s-row mrow krow" key={'p:' + p.name}>
        <span className="mn" title={p.name}>{p.name}</span>
        <span className="kdesc" title={p.skills.map(s => p.name + ':' + s.name).join('\n')}>{p.description ? p.description + ' · ' : ''}{meta}</span>
        <button type="button" className="sw" role="switch" aria-checked={p.on} aria-label={p.name + (p.on ? ' 끄기' : ' 켜기')} onClick={() => toggle(p)}/>
        <span className="s-end"><span className="s-hide"><IconButton name="trash" label={p.name + ' 지우기'} onClick={() => setRemove({kind: 'plugin', name: p.name})}/></span></span>
        {p.error && <div className="merr">{p.error}</div>}</div>
    })}
    {dialog === 'add' && <AddDialog close={() => setDialog(undefined)} done={r => { setDialog(undefined); setNotes(r.skipped?.length ? [skippedText(r)] : []); reload() }}/>}
    {dialog === 'import' && <ImportDialog close={() => setDialog(undefined)} done={n => { setDialog(undefined); setNotes(n); reload() }}/>}
    <AlertDialog className="stop-dialog mcp-del" width={420} isOpen={!!remove} onOpenChange={open => { if (!open) setRemove(undefined) }}
      title={remove?.name + '를 지울까요?'} description={(remove?.kind === 'plugin' ? '플러그인' : '스킬') + ' 폴더를 Theora 홈에서 지웁니다. 다른 도구에서 가져온 원본은 그대로입니다.'}
      cancelLabel="취소" actionLabel="지우기" onAction={del}
      onKeyDownCapture={event => { if (event.key === 'Enter') { event.preventDefault(); event.stopPropagation(); setRemove(undefined) } }}/>
  </section>
}
