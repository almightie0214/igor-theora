import { useEffect, useRef, useState } from 'react'
import { ConfirmAction } from './Modal'
import { Dialog } from '@astryxdesign/core/Dialog'
import { errorText, request } from './api'
import { Icon, IconButton } from './icons'
import { gitHubPath, logIn, tokenPath } from './McpLogins'
import { OtherTools, takeServers, type Tool } from './McpTools'
import { arrived } from './page'
import { settingRows } from './settingRows'
import { useRead } from './useRead'
import './mcp.css'
import { openOutside } from './open'
import { say } from './text'

interface Server {
  name: string; command?: string[]; env?: Record<string, string>; url?: string; token?: string; tools?: string[]; external?: boolean
}
/** available comes from the server. offers is what a conversation can use after selection. */
interface GitHub { github?: string; read_only?: boolean }
export interface Row extends Server, GitHub { on: boolean; state: string; detail?: string; available?: Offer[]; offers?: Offer[]; size?: number }
interface Offer { name: string; description: string; unsupported?: boolean }
interface TestResult extends GitHub { state: string; tools: Offer[] | null; stderr: string[] | null; error?: string }
interface Pasted { name: string; server: Server; problem?: string; taken?: boolean }

const mask = '••••'
const states: Record<string, [string, string]> = {ok: ['ok', say('연결됨')], idle: ['neu', say('아직 연결하지 않음')], test: ['run pulse', say('연결하는 중')], err: ['err', say('쓸 수 없는 항목')],
  fail: ['err', say('연결 실패')], login: ['warn', say('로그인 필요')], token: ['warn', say('토큰 필요')], logging: ['run pulse', say('로그인 중')], in: ['ok', say('로그인됨')], relogin: ['warn', say('다시 로그인 필요')]}
const standing = (r: Row): [string, string] => {
  if (!r.on) return ['neu', say('꺼짐')]
  const [dot, word] = states[r.state] || states.idle
  return [dot, r.state === 'ok' ? word + ' · ' + say('도구 {n}개', {n: r.offers?.length ?? 0}) : word]
}
const sizeWord = (r: Row) => r.size ? say('모델에게 가는 도구 글 {n}자', {n: r.size.toLocaleString()}) : ''
const loginWords: Record<string, string> = {login: say('로그인 필요 · 저장한 뒤 목록에서 로그인하세요'), relogin: say('다시 로그인 필요 · 목록에서 로그인하세요'), token: say('토큰 필요 · 토큰을 넣고 다시 시험하세요')}

const quote = (arg: string) => /[\s"]/.test(arg) || !arg ? JSON.stringify(arg) : arg
const argv = (line: string) => [...line.matchAll(/"((?:[^"\\]|\\.)*)"|(\S+)/g)].map(m => m[2] ?? JSON.parse('"' + m[1] + '"'))
const envText = (env?: Record<string, string>) => Object.entries(env || {}).map(([k, v]) => k + '=' + v).join('\n')
/** Reads name=value lines. A value in quotes goes on until the same quote ends a line, so that a key of many lines is one value. */
function envMap(text: string) {
  const env: Record<string, string> = {}, entry = /\s*(?:([^\s=]+)[ \t]*=(?:[ \t]*(["'])([^]*?)\2[ \t]*|(?![ \t]*["'])(.*))(?=\n|$)|$)/y
  while (entry.lastIndex < text.length) {
    const from = entry.lastIndex, found = entry.exec(text)
    if (!found) throw new Error(say('환경 변수의 {n}번째 줄을 읽을 수 없습니다. 이름=값으로 적고, 여러 줄인 값은 이름="값"처럼 따옴표로 묶으세요', {n: text.slice(0, from + text.slice(from).search(/\S/)).split('\n').length}))
    if (found[1]) env[found[1]] = found[3] ?? found[4]
  }
  return env
}
function target(s: Server) {
  if (s.url) return s.url + (s.token ? ' · ' + say('토큰#인증') + ' ' + mask : '')
  if (!s.command) return ''
  const env = Object.keys(s.env || {})
  return s.command.map(quote).join(' ') + (env.length ? ' · env ' + env.map(k => k + '=' + mask).join(' ') : '')
}
const pastedText = (s: Server) => s.command?.length ? s.command.map(quote).join(' ') + (s.env ? ' · env ' + Object.keys(s.env).length : '') : s.url || ''

interface Form extends GitHub {
  from?: string; name: string; kind: 'cmd' | 'url'; target: string; env: string; token: string; ext: boolean
  /** Logging in does not work with the server: it takes a token. */ needs?: boolean; /** The person came to put it in. */ asked?: boolean
  selection?: string[]; tools?: Offer[]; err?: string; stderr?: string[]; testing?: boolean
}
const blank = (): Form => ({name: '', kind: 'cmd', target: '', env: '', token: '', ext: true})
const fromRow = (r: Row): Form => ({from: r.name, name: r.name, kind: r.url ? 'url' : 'cmd', target: r.url || (r.command || []).map(quote).join(' '),
  env: envText(r.env), token: r.token || '', needs: r.state === 'token', ext: r.external !== false, selection: r.tools, tools: r.available, github: r.github, read_only: r.read_only})

function server(f: Form): Server & {from?: string} {
  const s: Server & {from?: string} = {name: f.name.trim(), from: f.from}
  if (f.kind === 'url') { s.url = f.target.trim(); if (f.token) s.token = f.token }
  else { s.command = argv(f.target); const env = envMap(f.env); if (Object.keys(env).length) s.env = env }
  if (!f.ext) s.external = false
  // Only an explicit choice of all includes tools that appear later.
  if (f.selection !== undefined) s.tools = f.selection
  return s
}

// The name travels in the path of a save.
function body({name, ...rest}: Server & {from?: string}) {
  void name
  return rest
}

/** The GitHub whose server an address is, empty for another server. */
function githubOf(address: string) {
  const host = URL.canParse(address) ? new URL(address).hostname : ''
  return host === 'api.githubcopilot.com' ? 'https://github.com' : /^copilot-api\.[^.]+\.ghe\.com$/.test(host) ? 'https://' + host.slice('copilot-api.'.length) : ''
}

const prWrites = ['create_pull_request', 'update_pull_request', 'merge_pull_request']

function GitHubTools({tools, selected, choose, readOnly}: {readOnly?: boolean; tools: Offer[]; selected: (t: Offer) => boolean; choose?: (names: string[]) => void}) {
  if (readOnly) return <p className="hint">{say('GitHub 연결이 읽기 전용입니다. 도구를 선택해도 PR을 만들거나 병합할 수 없습니다. 서버 주소나 실행 설정을 확인하세요.')}</p>
  const missing = prWrites.filter(name => !tools.some(t => t.name === name))
  const off = tools.filter(t => prWrites.includes(t.name) && !selected(t)).map(t => t.name)
  return <>
    {!!missing.length && <p className="hint">{say('GitHub 서버가 제공하지 않는 PR 도구: {names}. 서버의 읽기 전용 설정, 도구 목록과 계정 권한을 확인한 뒤 다시 연결하세요.', {names: missing.join(', ')})}</p>}
    {!!off.length && <p className="hint">{say('대화에 선택하지 않은 PR 도구: {names}', {names: off.join(', ')})}{' '}
      {choose && <button type="button" onClick={() => choose(off)}>{say('PR 변경 도구 선택')}</button>}</p>}
    {!missing.length && !off.length && <p className="hint">{say('PR 만들기·수정·병합 도구를 선택했습니다. 실제 실행 권한은 저장소마다 다릅니다.')}</p>}
  </>
}

function ServerForm({f, set, test}: {f: Form; set: (f: Form) => void; test: () => void}) {
  const github = githubOf(f.target)
  const changeConnection = (update: Partial<Form>) => set({...f, ...update, tools: undefined, github: undefined, read_only: undefined, err: undefined, stderr: undefined, testing: false})
  const selected = (tool: Offer) => !tool.unsupported && (f.selection === undefined || f.selection.includes(tool.name))
  const picked = f.tools?.filter(selected).length ?? 0
  const toggle = (tool: Offer, on: boolean) => {
    const names = f.selection ?? f.tools!.filter(selected).map(t => t.name)
    set({...f, selection: on ? [...names, tool.name] : names.filter(n => n !== tool.name)})
  }
  return <>
    <label className="s-field">{say('이름')}<input value={f.name} autoComplete="off" spellCheck={false} onChange={e => changeConnection({name: e.target.value})}/></label>
    <div className="s-seg" role="group" aria-label={say('종류')}>{([['cmd', say('명령')], ['url', say('주소')]] as const).map(([k, l]) =>
      <button key={k} type="button" aria-pressed={f.kind === k} onClick={() => changeConnection({kind: k})}>{l}</button>)}</div>
    <label className="s-field">{f.kind === 'cmd' ? say('명령과 인자') : say('주소')}<input className="mono-in" value={f.target} spellCheck={false} autoComplete="off"
      onChange={e => changeConnection({target: e.target.value})}/></label>
    <div className="xbox">{f.kind === 'cmd'
      ? <label className="s-field">env<textarea spellCheck={false} placeholder={say('키=값')} value={f.env} onChange={e => changeConnection({env: e.target.value})}/></label>
      : <label className="s-field">{say('토큰#인증')}<input type="password" autoComplete="off" value={f.token} data-autofocus={f.asked || undefined} placeholder={github ? 'github_pat_…' : undefined} onChange={e => changeConnection({token: e.target.value})}/></label>}</div>
    {f.kind === 'url' && (f.needs || github) && f.token !== mask && <p className="hint">{say('이 서버는 로그인 단추를 쓸 수 없습니다. 토큰을 만들어 넣으세요.')}
      {github && <> {say('이 저장소의 내용과 PR에 읽기와 쓰기, 검사에 읽기 권한이 필요합니다. 실행 현황을 보려면 Actions 읽기 권한도 필요합니다.')} <button type="button" className="lnk" onClick={() => openOutside(github + '/settings/personal-access-tokens/new')}>{say('GitHub에서 토큰 만들기')}</button></>}</p>}
    <div className="swrow"><span id="mcp-ext">{say('결과를 웹 읽기 모델을 거쳐 받기')}</span>
      <button type="button" className="sw" role="switch" aria-checked={f.ext} aria-labelledby="mcp-ext" onClick={() => set({...f, ext: !f.ext})}/></div>
    <div className="trow"><button type="button" className="btn" disabled={f.testing} onClick={test}>
      {f.testing ? <><span className="dot run pulse"/>{say('시험 중')}</> : <><Icon name="play"/>{say('연결 시험')}</>}</button>
      <span className="dim">{f.tools ? say('도구 {n} · 고른 {picked}', {n: f.tools.length, picked}) : ''}</span>
      {f.tools && <label className="ck mall"><input type="checkbox" checked={f.selection === undefined}
        onChange={e => set({...f, selection: e.target.checked ? undefined : []})}/>{say('새 도구까지 모두')}</label>}</div>
    {f.tools && (github || f.github) && <GitHubTools tools={f.tools} readOnly={f.read_only} selected={selected} choose={add => set({...f, selection: [...new Set([...(f.selection ?? []), ...add])]})}/>}
    <div className="tres">{f.err || f.stderr ? <pre className="errt">{f.stderr?.length ? <>{say('stderr 마지막 줄')}{'\n'}<span className="e">{f.stderr.join('\n')}</span></> : <span className="e">{f.err}</span>}</pre>
      : f.tools && <div className="grid2">{f.tools.map(t => <label className="ck" key={t.name}><input type="checkbox" checked={selected(t)} disabled={t.unsupported}
        onChange={e => toggle(t, e.target.checked)}/><code title={t.description}>{t.name}</code></label>)}</div>}</div>
  </>
}

function PasteForm({text, setText, rows, error, picks, setPicks}: {text: string; setText: (t: string) => void; rows: Pasted[]; error: string
  picks: Set<string>; setPicks: (p: Set<string>) => void}) {
  return <>
    <div className="s-field"><textarea className="big" spellCheck={false} aria-label={say('붙여넣을 MCP 설정 JSON')} value={text} onChange={e => setText(e.target.value)}
      placeholder='{"mcpServers": {...}}'/></div>
    <div className="tres">{error ? <pre className="errt"><span className="e">{error}</span></pre> : rows.map(r => {
      const off = !!r.problem
      return <label className={'ck prow' + (off ? ' off' : '')} key={r.name}><input type="checkbox" disabled={off} checked={!off && picks.has(r.name)}
        onChange={e => { const next = new Set(picks); if (e.target.checked) next.add(r.name); else next.delete(r.name); setPicks(next) }}/>
        <b>{r.name}</b><span className="mt">{pastedText(r.server)}</span>
        <span className="pst">{r.problem && <><span className={'dot ' + (r.taken ? 'warn' : 'err')}/>{r.problem}</>}</span></label>
    })}</div>
  </>
}

function ServerDialog({initial, close, saved}: {initial: Form; close: () => void; saved: () => void}) {
  const [f, set] = useState(initial)
  const [tab, setTab] = useState<'form' | 'paste' | 'tool'>('form')
  const [text, setText] = useState('')
  const [pasted, setPasted] = useState<{rows: Pasted[]; error: string}>({rows: [], error: ''})
  const [picks, setPicks] = useState(new Set<string>())
  const [tools, setTools] = useState<Tool[]>()
  const [taken, setTaken] = useState(new Set<string>())
  const [refused, setRefused] = useState('')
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
  const attempt = useRef(0)
  async function test() {
    const id = ++attempt.current
    set({...f, testing: true, tools: undefined, err: undefined, stderr: undefined})
    try {
      const r = await request<TestResult>('/api/mcp/test', server(f))
      set(prev => !prev.testing || id !== attempt.current ? prev : {...prev, testing: false, github: r.github, read_only: r.read_only, tools: r.state === 'ok' ? r.tools ?? [] : undefined,
        needs: prev.needs || r.state === 'token', err: r.state === 'ok' ? undefined : loginWords[r.state] || r.error, stderr: r.state === 'fail' ? r.stderr || [] : undefined})
    } catch (e) { set(prev => !prev.testing || id !== attempt.current ? prev : {...prev, testing: false, err: errorText(e)}) }
  }
  async function save() {
    setBusy(true)
    try {
      if (tab === 'tool') await takeServers(tools!, taken)
      else if (tab === 'paste') {
        for (const r of chosen) await request('/api/mcp/' + encodeURIComponent(r.name), r.server, undefined, 'PUT')
      } else {
        const s = server(f)
        const why = !s.name ? say('이름이 비었음') : !f.target.trim() ? (f.kind === 'cmd' ? say('명령이 비었음') : say('주소가 비었음')) : ''
        if (why) { set({...f, err: why, stderr: undefined, tools: undefined}); return }
        await request('/api/mcp/' + encodeURIComponent(s.name), body(s), undefined, 'PUT')
      }
      saved()
    } catch (e) {
      if (tab === 'tool') setRefused(errorText(e))
      else if (tab === 'paste') setPasted({rows: pasted.rows, error: errorText(e)})
      else set({...f, err: errorText(e), stderr: undefined, tools: undefined})
    } finally { setBusy(false) }
  }
  const title = initial.from ? say('{name} 고치기', {name: initial.from}) : say('MCP 서버 추가')
  return <Dialog isOpen width="32.5rem" className="mdlg" aria-label={title} onOpenChange={open => { if (!open) close() }}>
    <header><h2>{title}</h2>{!initial.from && <div className="s-seg" role="tablist" aria-label={say('추가 방식')}>{([['form', say('직접 입력')], ['paste', say('붙여넣기')], ['tool', say('다른 도구에서')]] as const).map(([k, l]) =>
      <button key={k} type="button" role="tab" aria-pressed={tab === k} aria-selected={tab === k} onClick={() => setTab(k)}>{l}</button>)}</div>}</header>
    <div className="mb">{tab === 'paste' ? <PasteForm text={text} setText={setText} rows={pasted.rows} error={pasted.error} picks={picks} setPicks={setPicks}/>
      : tab === 'tool' ? <OtherTools tools={tools} setTools={setTools} taken={taken} setTaken={setTaken} refused={refused}/>
      : <ServerForm f={f} set={set} test={test}/>}</div>
    <footer><button type="button" className="btn" onClick={close}>{say('취소')}</button>
      <button type="button" className="btn primary" disabled={busy || tab === 'form' && !!f.testing || tab === 'paste' && !chosen.length || tab === 'tool' && !taken.size} onClick={save}>{tab === 'tool' ? say('가져오기') : tab === 'paste' ? say('저장 {n}', {n: chosen.length}) : say('저장')}</button></footer>
  </Dialog>
}

/** What is known of a server from its last connection. */
function ServerStatus({r, failure, close, connect, login, cancelLogin, enter, edit}: {edit: () => void; r: Row; failure: string; close: () => void; connect: () => void; login: () => void; cancelLogin: () => void; /** Lets the person put in a token. */ enter: () => void}) {
  const [dot, word] = standing(r)
  return <Dialog isOpen width="32.5rem" className="mdlg" aria-label={r.name} onOpenChange={open => { if (!open) close() }}>
    <header><h2>{r.name} <small><span className={'dot ' + dot}/>{word}</small></h2></header>
    <div className="mb mseen">
      {failure && <div className="banner err" role="alert">{failure}</div>}
      {r.detail && <><h3>{r.state === 'err' ? say('mcp.json의 문제') : say('마지막 연결의 오류 출력')}</h3><pre className="errt"><span className="e">{r.detail}</span></pre></>}
      {r.on && (r.state === 'login' || r.state === 'relogin') && <p>{say('이 서버는 로그인해야 연결됩니다.')}</p>}
      {r.on && r.state === 'token' && <p>{say('이 서버는 로그인 단추를 쓸 수 없습니다. 토큰을 만들어 넣으세요.')}</p>}
      {r.state === 'logging' && <p>{say('새로 열린 창에서 로그인하세요.')}</p>}
      {r.available && <>
        <h3>{say('서버 도구 {total}개 · 대화에 선택한 도구 {picked}개', {total: r.available.length, picked: r.offers?.length ?? 0})}</h3>
        {r.github && <GitHubTools tools={r.available} readOnly={r.read_only} selected={t => !!r.offers?.some(o => o.name === t.name)}/>}
        <button type="button" className="btn" onClick={edit}>{say('대화 도구 고르기')}</button>
        <ul>{r.available.map(t => <li key={t.name}>{t.name}{!r.offers?.some(o => o.name === t.name) && <small>{t.unsupported ? say('모델에 보낼 수 없는 도구 이름') : say('선택하지 않음')}</small>}{t.description && <small>{t.description}</small>}</li>)}</ul>
      </>}
    </div>
    <footer><span className="dim">{sizeWord(r)}</span><button type="button" className="btn" onClick={close}>{say('닫기')}</button>
      {!r.on || r.state === 'err' ? null : r.state === 'login' || r.state === 'relogin' ? <button type="button" className="btn primary" onClick={login}>{say('로그인')}</button>
        : r.state === 'token' ? <button type="button" className="btn primary" onClick={enter}>{say('토큰 넣기')}</button>
        : r.state === 'logging' ? <><button type="button" className="btn" onClick={login}>{say('다시 로그인')}</button><button type="button" className="btn" onClick={cancelLogin}>{say('로그인 취소')}</button></>
        : <button type="button" className="btn" disabled={r.state === 'test'} onClick={connect}>{say('다시 연결')}</button>}</footer>
  </Dialog>
}

export function McpSettings({version, open}: {version: number; /** The server to put a token in, or the GitHub to add, as in its address. */ open: string}) {
  const [local, setLocal] = useState(0)
  const list = useRead<{servers: Row[]; error?: string}>('/api/mcp', version + local)
  const [form, setForm] = useState<Form>()
  const [remove, setRemove] = useState<string>()
  const [seen, setSeen] = useState<string>()
  const [testing, setTesting] = useState(new Set<string>())
  const [failure, setFailure] = useState('')
  /** Tries something and reads the servers again. */
  async function attempt(run: () => Promise<unknown>) {
    try { await run(); setFailure('') }
    catch (e) { setFailure(errorText(e)) }
    setLocal(v => v + 1)
  }
  const put = (name: string, rest: string, body?: unknown, method = 'PUT') => request('/api/mcp/' + encodeURIComponent(name) + rest, body, undefined, method)
  async function connect({name, command, env, url, token, tools, external}: Row) {
    setTesting(prev => new Set(prev).add(name))
    await attempt(() => request('/api/mcp/test', {name, from: name, command, env, url, token, tools, external}))
    setTesting(prev => { const next = new Set(prev); next.delete(name); return next })
  }
  const servers = list?.data?.servers.map(r => testing.has(r.name) ? {...r, state: 'test', detail: undefined} : r), shown = servers?.find(r => r.name === seen)
  useEffect(() => {
    if (!open || !servers) return
    const is = (path: string) => path === location.pathname + open, r = servers.find(r => is(tokenPath(r.name))), host = decodeURIComponent(open.replace('#github-', ''))
    if (r) setForm({...fromRow(r), asked: true})
    else if (!is(gitHubPath(host))) return
    // One that is there already may only have to be turned on.
    else if (!servers.some(r => githubOf(r.url ?? '') === 'https://' + host)) setForm({...blank(), kind: 'url', name: 'github', target: host === 'github.com' ? 'https://api.githubcopilot.com/mcp/' : 'https://copilot-api.' + host + '/mcp', asked: true})
    arrived()
  })
  const error = list?.error || list?.data?.error || !shown && failure
  return <section className="s-group" aria-label={settingRows.servers.name}>
    <div className="s-head" data-setting="servers"><h2>{settingRows.servers.name}</h2><span className="s-end"><button type="button" className="btn" onClick={() => setForm(blank())}><Icon name="plus"/>{say('서버 추가')}</button></span></div>
    {error && <div className="banner err" role="alert">{error}</div>}
    {servers && !servers.length && <p className="s-muted">{say('연결한 서버가 없습니다')}</p>}
    {servers?.map(r => {
      const [dot, word] = standing(r), t = target(r)
      return <div className={'s-row mrow' + (r.on ? '' : ' off')} key={r.name}><span className="mn" title={r.name}>{r.name}</span><span className="mt" title={t}>{t}</span>
        <span className="s-hide">{r.state !== 'err' && <IconButton name="pencil" label={say('{name} 고치기', {name: r.name})} onClick={() => setForm(fromRow(r))}/>}
          <IconButton name="trash" label={say('{name} 지우기', {name: r.name})} onClick={() => setRemove(r.name)}/></span>
        <button type="button" className="mst" title={r.on ? sizeWord(r) : undefined} aria-label={r.name + ' ' + word} onClick={() => setSeen(r.name)}><span className={'dot ' + dot}/>{word}</button>
        <button type="button" className="sw" role="switch" aria-checked={r.on} aria-label={r.on ? say('{name} 끄기', {name: r.name}) : say('{name} 켜기', {name: r.name})} onClick={() => void attempt(() => put(r.name, '/on', {on: !r.on}))}/></div>
    })}
    {shown && <ServerStatus r={shown} edit={() => { setSeen(undefined); setForm(fromRow(shown)) }} failure={failure} close={() => { setSeen(undefined); setFailure('') }} connect={() => void connect(shown)} login={() => void attempt(() => logIn(shown.name))}
      enter={() => { setSeen(undefined); setForm({...fromRow(shown), asked: true}) }} cancelLogin={() => void attempt(() => put(shown.name, '/login', undefined, 'DELETE'))}/>}
    {form && <ServerDialog initial={form} close={() => setForm(undefined)} saved={() => { setForm(undefined); setLocal(v => v + 1) }}/>}
    {remove && <ConfirmAction action="delete" close={() => setRemove(undefined)} confirm={async () => { await attempt(() => put(remove, '', undefined, 'DELETE')); setRemove(undefined) }}
      title={say('{name}를 지울까요?', {name: remove})} description={say('적어 둔 키도 함께 지웁니다. 잠시 쓰지 않으려면 끄세요.')}/>}
  </section>
}
