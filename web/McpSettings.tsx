import { useEffect, useState } from 'react'
import { AlertDialog } from '@astryxdesign/core/AlertDialog'
import { Dialog } from '@astryxdesign/core/Dialog'
import { errorText, request } from './api'
import { Icon, IconButton } from './icons'
import { useRead } from './useRead'
import './mcp.css'

interface Server {
  name: string; command?: string[]; env?: Record<string, string>; url?: string; token?: string; tools?: string[]; external?: boolean
}
interface Row extends Server { state: string; count?: number; detail?: string }
interface TestResult { state: string; tools: string[] | null; stderr: string[] | null; error?: string }
interface Pasted { name: string; server: Server; problem?: string }

const mask = '••••'
const states: Record<string, [string, string]> = {ok: ['ok', '연결됨'], idle: ['ring neu', '시험 안 함'], test: ['run pulse', '시험 중'], err: ['err', '오류'],
  fail: ['err', '시험 실패'], login: ['warn', '로그인 필요'], logging: ['run pulse', '로그인 중'], in: ['ok', '로그인됨'], relogin: ['warn', '다시 로그인 필요']}
const loginWords: Record<string, string> = {login: '로그인 필요 · 저장한 뒤 목록에서 로그인하세요', relogin: '다시 로그인 필요 · 목록에서 로그인하세요'}

const quote = (arg: string) => /[\s"]/.test(arg) || !arg ? JSON.stringify(arg) : arg
const argv = (line: string) => [...line.matchAll(/"((?:[^"\\]|\\.)*)"|(\S+)/g)].map(m => m[2] ?? JSON.parse('"' + m[1] + '"'))
const envText = (env?: Record<string, string>) => Object.entries(env || {}).map(([k, v]) => k + '=' + v).join('\n')
const envMap = (text: string) => Object.fromEntries(text.split('\n').filter(l => l.trim()).map(l => {
  const at = l.indexOf('=')
  return at < 0 ? [l.trim(), ''] : [l.slice(0, at).trim(), l.slice(at + 1)]
}))
function target(s: Server) {
  if (s.url) return s.url + (s.token ? ' · 토큰 ' + mask : '')
  if (!s.command) return ''
  const env = Object.keys(s.env || {})
  return s.command.map(quote).join(' ') + (env.length ? ' · env ' + env.map(k => k + '=' + mask).join(' ') : '')
}
const pastedText = (s: Server) => s.command?.length ? s.command.map(quote).join(' ') + (s.env ? ' · env ' + Object.keys(s.env).length : '') : s.url || ''

interface Form {
  from?: string; name: string; kind: 'cmd' | 'url'; target: string; env: string; token: string; ext: boolean
  saved?: string[]; tools?: {n: string; on: boolean}[]; err?: string; stderr?: string[]; testing?: boolean
}
const blank = (): Form => ({name: '', kind: 'cmd', target: '', env: '', token: '', ext: true})
const fromRow = (r: Row): Form => ({from: r.name, name: r.name, kind: r.url ? 'url' : 'cmd', target: r.url || (r.command || []).map(quote).join(' '),
  env: envText(r.env), token: r.token || '', ext: r.external !== false, saved: r.tools})

function server(f: Form): Server & {from?: string} {
  const s: Server & {from?: string} = {name: f.name.trim(), from: f.from}
  if (f.kind === 'url') { s.url = f.target.trim(); if (f.token) s.token = f.token }
  else { s.command = argv(f.target); const env = envMap(f.env); if (Object.keys(env).length) s.env = env }
  if (!f.ext) s.external = false
  // Every tool picked is the same as no list: new tools of the server come through too.
  const picked = f.tools ? f.tools.filter(t => t.on).map(t => t.n) : f.saved
  if (picked?.length && !(f.tools && picked.length === f.tools.length)) s.tools = picked
  return s
}

// The name travels in the path of a save.
function body({name, ...rest}: Server & {from?: string}) {
  void name
  return rest
}

function ServerForm({f, set, test}: {f: Form; set: (f: Form) => void; test: () => void}) {
  const picked = f.tools?.filter(t => t.on).length ?? 0
  return <>
    <label className="s-field">이름<input value={f.name} autoComplete="off" spellCheck={false} onChange={e => set({...f, name: e.target.value})}/></label>
    <div className="s-seg" role="group" aria-label="종류">{([['cmd', '명령'], ['url', '주소']] as const).map(([k, l]) =>
      <button key={k} type="button" aria-pressed={f.kind === k} onClick={() => set({...f, kind: k, tools: undefined, err: undefined, stderr: undefined})}>{l}</button>)}</div>
    <label className="s-field">{f.kind === 'cmd' ? '명령과 인자' : '주소'}<input className="mono-in" value={f.target} spellCheck={false} autoComplete="off"
      onChange={e => set({...f, target: e.target.value})}/></label>
    <div className="xbox">{f.kind === 'cmd'
      ? <label className="s-field">env<textarea spellCheck={false} placeholder="키=값" value={f.env} onChange={e => set({...f, env: e.target.value})}/></label>
      : <label className="s-field">토큰<input type="password" autoComplete="off" value={f.token} onChange={e => set({...f, token: e.target.value})}/></label>}</div>
    <div className="swrow"><span id="mcp-ext">결과를 읽는 모델을 거쳐 받기</span>
      <button type="button" className="sw" role="switch" aria-checked={f.ext} aria-labelledby="mcp-ext" onClick={() => set({...f, ext: !f.ext})}/></div>
    <div className="trow"><button type="button" className="btn" disabled={f.testing} onClick={test}>
      {f.testing ? <><span className="dot run pulse"/>시험 중</> : <><Icon name="play"/>연결 시험</>}</button>
      <span className="dim">{f.tools ? `도구 ${f.tools.length} · 고른 ${picked}` : ''}</span>
      {f.tools && <label className="ck mall"><input type="checkbox" checked={picked === f.tools.length}
        onChange={e => set({...f, tools: f.tools!.map(t => ({...t, on: e.target.checked}))})}/>모두</label>}</div>
    <div className="tres">{f.err || f.stderr ? <pre className="errt">{f.stderr?.length ? <>stderr 마지막 줄{'\n'}<span className="e">{f.stderr.join('\n')}</span></> : <span className="e">{f.err}</span>}</pre>
      : f.tools && <div className="grid2">{f.tools.map((t, i) => <label className="ck" key={t.n}><input type="checkbox" checked={t.on}
        onChange={e => set({...f, tools: f.tools!.map((x, j) => j === i ? {...x, on: e.target.checked} : x)})}/><code>{t.n}</code></label>)}</div>}</div>
  </>
}

function PasteForm({text, setText, rows, error, picks, setPicks}: {text: string; setText: (t: string) => void; rows: Pasted[]; error: string
  picks: Set<string>; setPicks: (p: Set<string>) => void}) {
  return <>
    <div className="s-field"><textarea className="big" spellCheck={false} aria-label="붙여넣을 MCP 설정 JSON" value={text} onChange={e => setText(e.target.value)}
      placeholder='{"mcpServers": {...}}'/></div>
    <div className="tres">{error ? <pre className="errt"><span className="e">{error}</span></pre> : rows.map(r => {
      const off = !!r.problem
      return <label className={'ck prow' + (off ? ' off' : '')} key={r.name}><input type="checkbox" disabled={off} checked={!off && picks.has(r.name)}
        onChange={e => { const next = new Set(picks); if (e.target.checked) next.add(r.name); else next.delete(r.name); setPicks(next) }}/>
        <b>{r.name}</b><span className="mt">{pastedText(r.server)}</span>
        <span className="pst">{r.problem && <><span className={'dot ' + (r.problem === '이름 겹침' ? 'warn' : 'err')}/>{r.problem}</>}</span></label>
    })}</div>
  </>
}

function ServerDialog({initial, close, saved}: {initial: Form; close: () => void; saved: () => void}) {
  const [f, set] = useState(initial)
  const [tab, setTab] = useState<'form' | 'paste'>('form')
  const [text, setText] = useState('')
  const [pasted, setPasted] = useState<{rows: Pasted[]; error: string}>({rows: [], error: ''})
  const [picks, setPicks] = useState(new Set<string>())
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    if (tab !== 'paste' || !text.trim()) { setPasted({rows: [], error: ''}); return }
    const controller = new AbortController()
    const timer = setTimeout(async () => {
      try {
        const rows = (await request<{servers: Pasted[]}>('/api/mcp/import', {text}, controller.signal)).servers
        setPasted({rows, error: ''})
        setPicks(new Set(rows.filter(r => !r.problem).map(r => r.name)))
      } catch (e) { if (!controller.signal.aborted) setPasted({rows: [], error: errorText(e)}) }
    }, 200)
    return () => { clearTimeout(timer); controller.abort() }
  }, [tab, text])
  const chosen = pasted.rows.filter(r => !r.problem && picks.has(r.name))
  async function test() {
    set({...f, testing: true, tools: undefined, err: undefined, stderr: undefined})
    try {
      const r = await request<TestResult>('/api/mcp/test', server(f))
      const on = (n: string) => !f.saved?.length || f.saved.includes(n)
      set({...f, testing: false, tools: r.state === 'ok' ? (r.tools || []).map(n => ({n, on: on(n)})) : undefined,
        err: r.state === 'ok' ? undefined : loginWords[r.state] || r.error, stderr: r.state === 'fail' ? r.stderr || [] : undefined})
    } catch (e) { set({...f, testing: false, err: errorText(e)}) }
  }
  async function save() {
    setBusy(true)
    try {
      if (tab === 'paste') {
        for (const r of chosen) await request('/api/mcp/' + encodeURIComponent(r.name), r.server, undefined, 'PUT')
      } else {
        const s = server(f)
        const why = !s.name ? '이름이 비었음' : !f.target.trim() ? (f.kind === 'cmd' ? '명령이 비었음' : '주소가 비었음') : ''
        if (why) { set({...f, err: why, stderr: undefined, tools: undefined}); return }
        await request('/api/mcp/' + encodeURIComponent(s.name), body(s), undefined, 'PUT')
      }
      saved()
    } catch (e) {
      if (tab === 'paste') setPasted({rows: pasted.rows, error: errorText(e)})
      else set({...f, err: errorText(e), stderr: undefined, tools: undefined})
    } finally { setBusy(false) }
  }
  const title = initial.from ? initial.from + ' 고치기' : 'MCP 서버 추가'
  return <Dialog isOpen width={520} className="mdlg" aria-label={title} onOpenChange={open => { if (!open) close() }}>
    <header><h2>{title}</h2>{!initial.from && <div className="s-seg" role="tablist" aria-label="추가 방식">{([['form', '직접 입력'], ['paste', '붙여넣기']] as const).map(([k, l]) =>
      <button key={k} type="button" role="tab" aria-pressed={tab === k} aria-selected={tab === k} onClick={() => setTab(k)}>{l}</button>)}</div>}</header>
    <div className="mb">{tab === 'paste' ? <PasteForm text={text} setText={setText} rows={pasted.rows} error={pasted.error} picks={picks} setPicks={setPicks}/>
      : <ServerForm f={f} set={set} test={test}/>}</div>
    <footer><button type="button" className="btn" onClick={close}>취소</button>
      <button type="button" className="btn primary" disabled={busy || tab === 'paste' && !chosen.length} onClick={save}>{tab === 'paste' ? '저장 ' + chosen.length : '저장'}</button></footer>
  </Dialog>
}

export function McpSettings({version}: {version: number}) {
  const [local, setLocal] = useState(0)
  const list = useRead<{servers: Row[]; error?: string}>('/api/mcp', version + local)
  const [form, setForm] = useState<Form>()
  const [remove, setRemove] = useState<string>()
  const [testing, setTesting] = useState(new Set<string>())
  const [failure, setFailure] = useState('')
  const reload = () => setLocal(v => v + 1)
  async function testRow(r: Row) {
    setTesting(prev => new Set(prev).add(r.name))
    try {
      await request('/api/mcp/test', {name: r.name, from: r.name, command: r.command, env: r.env, url: r.url, token: r.token})
      setFailure('')
    } catch (e) { setFailure(errorText(e)) }
    finally { setTesting(prev => { const next = new Set(prev); next.delete(r.name); return next }); reload() }
  }
  async function login(name: string) {
    // Open the tab while the click still counts as the person's, then point it at the authorization page.
    const tab = window.open('about:blank', '_blank')
    try {
      const r = await request<{url?: string}>('/api/mcp/' + encodeURIComponent(name) + '/login', {})
      setFailure('')
      if (!r.url) tab?.close()
      else if (tab) { tab.opener = null; tab.location.href = r.url }
      else location.href = r.url // A blocked popup leaves this tab; the callback page links back.
    } catch (e) { tab?.close(); setFailure(errorText(e)) }
    reload()
  }
  async function cancelLogin(name: string) {
    try { await request('/api/mcp/' + encodeURIComponent(name) + '/login', undefined, undefined, 'DELETE'); setFailure('') }
    catch (e) { setFailure(errorText(e)) }
    reload()
  }
  async function del() {
    if (!remove) return
    try { await request('/api/mcp/' + encodeURIComponent(remove), undefined, undefined, 'DELETE'); setFailure('') }
    catch (e) { setFailure(errorText(e)) }
    setRemove(undefined); reload()
  }
  const error = list?.error || list?.data?.error || failure
  return <section aria-labelledby="mcp-heading">
    <div className="s-head"><h2 id="mcp-heading">MCP</h2><span className="s-end"><button className="s-text primary" onClick={() => setForm(blank())}><Icon name="plus"/>추가</button></span></div>
    {error && <div className="banner err" role="alert">{error}</div>}
    {list?.data?.servers.map(r => {
      const state = testing.has(r.name) ? 'test' : r.state
      const [dot, word] = states[state] || states.idle
      const t = target(r)
      return <div className="s-row mrow" key={r.name}><span className="mn" title={r.name}>{r.name}</span><span className="mt" title={t}>{t}</span>
        <span className="mtools">{r.count != null ? '도구 ' + r.count : ''}</span><span className="mst"><span className={'dot ' + dot}/>{word}</span>
        <span className="s-end">{state === 'logging' && <button className="s-text" aria-label={r.name + ' 로그인 취소'} onClick={() => cancelLogin(r.name)}>취소</button>}
          {(state === 'login' || state === 'relogin' || state === 'logging') && <button className="s-text" title="새 탭에서 로그인"
            aria-label={r.name + (state === 'logging' ? ' 다시 로그인' : ' 로그인')} onClick={() => login(r.name)}><Icon name="login"/>{state === 'logging' ? '다시 로그인' : '로그인'}</button>}
          <span className="s-hide">{r.state !== 'err' && <><IconButton name="play" label={r.name + ' 시험'} disabled={state === 'test'} onClick={() => testRow(r)}/>
            <IconButton name="pencil" label={r.name + ' 고치기'} onClick={() => setForm(fromRow(r))}/></>}
            <IconButton name="trash" label={r.name + ' 지우기'} onClick={() => setRemove(r.name)}/></span></span>
        {r.detail && (r.state === 'err' || r.state === 'fail') && <div className="merr">{r.detail}</div>}</div>
    })}
    {form && <ServerDialog initial={form} close={() => setForm(undefined)} saved={() => { setForm(undefined); reload() }}/>}
    <AlertDialog className="stop-dialog mcp-del" width={420} isOpen={!!remove} onOpenChange={open => { if (!open) setRemove(undefined) }}
      title={remove + '를 지울까요?'} description="mcp.json에서 이 항목을 뺍니다. 로그인 토큰이 있으면 함께 지웁니다."
      cancelLabel="취소" actionLabel="지우기" onAction={del}
      onKeyDownCapture={event => { if (event.key === 'Enter') { event.preventDefault(); event.stopPropagation(); setRemove(undefined) } }}/>
  </section>
}
