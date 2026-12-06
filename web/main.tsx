import { lazy, Suspense, useEffect, useLayoutEffect, useRef, useState, type CSSProperties } from 'react'
import { createRoot } from 'react-dom/client'
import { InternationalizationProvider } from '@astryxdesign/core/i18n'
import koKR from '@astryxdesign/core/locales/ko-KR.generated.js'
import { Theme } from '@astryxdesign/core/theme'
import '@astryxdesign/core/reset.css'
import '@astryxdesign/core/astryx.css'
import '@astryxdesign/theme-neutral/theme.css'
import './console.css'
import './layout.css'
import { type Account, type Project, type Task, isRunning, taskEndpoint } from './api'
import { theme, type Mode } from './theme'
import { connectEvents } from './events'
import { Sidebar } from './Sidebar'
import { Panel } from './Panel'
import { Inbox } from './Inbox'
import { type Detail } from './detail'
import { IconButton } from './icons'
import { panelWidth, readPreference, savePreference } from './layout'
import { useRead } from './useRead'

const Find = lazy(() => import('./Find'))

function readRoute() {
  const match = /^\/task\/([^/]+)(?:\/(record|log|context|changes)|\/piece\/([^/]+)(?:\/(changes|context))?)?\/?$/.exec(location.pathname)
  let id = '', piece = ''
  try {
    if (match) {
      piece = decodeURIComponent(match[3] || '')
      id = decodeURIComponent(match[1])
    }
  } catch { /* Invalid URL. */ }
  const tab = match?.[2] || match?.[4] || (piece ? 'log' : 'progress')
  return { id, tab, piece, session: new URLSearchParams(location.search).get('session'), panel: history.state?.panel !== false }
}
function App() {
  const [route, setRoute] = useState(readRoute)
  const [project, setProject] = useState('')
  const [viewWidth, setViewWidth] = useState(window.innerWidth)
  const [collapsed, setCollapsed] = useState(false)
  const [drawer, setDrawer] = useState(false)
  const [finding, setFinding] = useState(false)
  const [dragging, setDragging] = useState(false)
  const [preferred, setPreferred] = useState(() => Number(readPreference('theora.panel.width')) || 500)
  const [mode, setMode] = useState<Mode>(() => {
    const value = readPreference('theora.theme')
    return value === 'light' || value === 'dark' ? value : 'system'
  })
  const [resetVersion, setResetVersion] = useState(0)
  const [version, setVersion] = useState(0)
  const [detailVersion, setDetailVersion] = useState(0)
  const [connection, setConnection] = useState({state: 'connecting', missed: 0})
  const openTask = route.panel ? route.id : ''
  const currentTask = useRef(openTask)
  useLayoutEffect(() => { currentTask.current = openTask }, [openTask])
  const refresh = () => setVersion(v => v + 1)
  const refreshDetail = () => setDetailVersion(v => v + 1)
  useEffect(() => connectEvents({
    currentTask: () => currentTask.current,
    refreshState: refresh,
    refreshDetail,
    reset: () => { setResetVersion(v => v + 1); refresh(); refreshDetail() },
    connection: (state, missed = 0) => setConnection({state, missed}),
  }), [])
  useEffect(() => {
    function pop() { setRoute(readRoute()); setDrawer(false); setFinding(false) }
    function resize() { setViewWidth(window.innerWidth) }
    function key(e: KeyboardEvent) {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault(); setFinding(v => !v); setDrawer(false)
      } else if (e.key === 'Escape') setDrawer(false)
    }
    window.addEventListener('popstate', pop)
    window.addEventListener('resize', resize)
    window.addEventListener('keydown', key)
    return () => {
      window.removeEventListener('popstate', pop)
      window.removeEventListener('resize', resize)
      window.removeEventListener('keydown', key)
    }
  }, [])
  useLayoutEffect(() => {
    const media = matchMedia('(prefers-color-scheme: dark)')
    const update = () => {
      const dark = mode === 'dark' || (mode === 'system' && media.matches)
      document.documentElement.classList.toggle('dark', dark)
      document.documentElement.classList.toggle('light', !dark)
    }
    update()
    media.addEventListener('change', update)
    return () => media.removeEventListener('change', update)
  }, [mode])
  const tasks = useRead<Task[]>('/api/tasks', version)
  const allTasks = tasks?.data || []
  const repos = [...new Set(allTasks.map(t => t.repo))].sort()
  const projects = useRead<Project[]>('/api/projects', JSON.stringify([resetVersion, repos]))
  const accounts = useRead<Account[]>('/api/accounts', resetVersion)
  const detail = useRead<Detail>(openTask ? taskEndpoint(openTask) : '', detailVersion)
  const lastDetail = useRef<Detail | undefined>(undefined)
  useLayoutEffect(() => { if (detail?.data) lastDetail.current = detail.data }, [detail?.data])
  const panelDetail = detail?.data || (lastDetail.current?.summary.id === route.id ? lastDetail.current : undefined)
  const selected = detail?.data?.summary || allTasks.find(t => t.id === route.id)
  const scoped = project ? allTasks.filter(t => t.repo === project) : allTasks
  const unread = scoped.reduce((n, t) => n + t.unread, 0)
  useEffect(() => {
    const count = allTasks.reduce((n, t) => n + t.unread, 0)
    document.title = [allTasks.some(isRunning) && '●', count > 0 && '(' + count + ')', 'Theora'].filter(Boolean).join(' ')
  }, [tasks?.data])
  function navigate(path: string) {
    if (location.pathname + location.search !== path || !route.panel) history.pushState({panel: true}, '', path)
    setRoute(readRoute()); setDrawer(false)
  }
  function togglePanel() {
    history.pushState({panel: !route.panel}, '', location.href)
    setRoute(readRoute())
  }
  const phone = viewWidth < 760
  const overlaySide = phone || (Boolean(route.id) && viewWidth < 1048)
  const sidebarWidth = collapsed || overlaySide ? 0 : 288
  const width = panelWidth(preferred, viewWidth, sidebarWidth)
  const panelOpen = Boolean(route.id && route.panel)
  const [panelMounted, setPanelMounted] = useState(panelOpen)
  useEffect(() => {
    if (panelOpen) { setPanelMounted(true); return }
    const timer = setTimeout(() => setPanelMounted(false), matchMedia('(prefers-reduced-motion: reduce)').matches ? 0 : 240)
    return () => clearTimeout(timer)
  }, [panelOpen])
  const sideVisible = overlaySide ? drawer : !collapsed
  const openSidebar = () => { if (overlaySide) setDrawer(true); else setCollapsed(false) }
  const drag = useRef({ x: 0, width: 0, pointer: -1 })
  function resize(value: number) {
    const next = panelWidth(value, viewWidth, sidebarWidth)
    setPreferred(next)
    savePreference('theora.panel.width', String(next))
  }
  useEffect(() => {
    if (!dragging) return
    const start = drag.current
    let next = start.width
    function move(event: PointerEvent) {
      if (event.pointerId !== start.pointer) return
      next = panelWidth(start.width + start.x - event.clientX, viewWidth, sidebarWidth)
      setPreferred(next)
    }
    function finish() {
      savePreference('theora.panel.width', String(next))
      setDragging(false)
    }
    function release(event: PointerEvent) {
      if (event.pointerId !== start.pointer) return
      if (event.type === 'pointerup') move(event)
      finish()
    }
    window.addEventListener('pointermove', move)
    window.addEventListener('pointerup', release)
    window.addEventListener('pointercancel', release)
    window.addEventListener('blur', finish)
    return () => {
      window.removeEventListener('pointermove', move)
      window.removeEventListener('pointerup', release)
      window.removeEventListener('pointercancel', release)
      window.removeEventListener('blur', finish)
    }
  }, [dragging, viewWidth, sidebarWidth])
  const online = connection.state === 'open'
  const reconnect = '다시 연결 중… (놓친 사건만 받음)'
  const connectionError = connection.state === 'error' ? reconnect : ''
  const status = online ? connection.missed ? '놓친 사건 ' + connection.missed + '개를 받음' : '연결됨' : reconnect
  const error = tasks?.error || projects?.error || accounts?.error
  const repoName = projects?.data?.find(p => p.repo === selected?.repo)?.name || selected?.repo.split(/[\\/]/).pop()
  return <InternationalizationProvider locale="ko-KR" messages={{'ko-KR': koKR}}><Theme theme={theme} mode={mode}>
    <div className={['frame', panelOpen ? '' : 'closed', sideVisible ? '' : 'side-hidden', overlaySide ? 'overlay-side' : '', dragging ? 'dragging' : ''].join(' ')}
      style={{'--sw': sidebarWidth + 'px', '--pw': width + 'px'} as CSSProperties}>
      {overlaySide && drawer && <div className="drawer-shade" onClick={() => setDrawer(false)}/>}
      <div className="side-wrap" inert={!sideVisible}>
        <Sidebar project={project} projects={projects?.data || []} tasks={scoped} accounts={accounts?.data || []}
          current={route.id} unread={unread} online={online} connection={status}
          selectProject={repo => { setProject(repo); if (repo && selected?.repo !== repo) navigate('/inbox') }}
          navigate={navigate} collapse={() => overlaySide ? setDrawer(false) : setCollapsed(true)}
          find={() => { setDrawer(false); setFinding(true) }} mode={mode} setMode={value => { setMode(value); savePreference('theora.theme', value) }} />
      </div>
      {route.id ? <main className="main" inert={overlaySide && drawer || phone && panelOpen}>
        <header className="head">{!sideVisible && <IconButton name="side" label="옆 막대 열기" onClick={openSidebar}/>}
          {repoName && <span className="crumb">{repoName}</span>}<h1>{route.id} {selected?.title}</h1>
          <div className="meta"><IconButton name="panel" label={panelOpen ? '패널 닫기' : '패널 열기'} aria-expanded={panelOpen} onClick={togglePanel}/></div>
        </header>
        {(error || detail?.error) && <div className="banner err" role="alert">{error || detail?.error}</div>}
        {selected && <div className="empty"><div><h2>{selected.title || selected.id}</h2>
          <div className="ctx"><b>{repoName}</b><span>/</span><span>로컬</span><span>·</span><span>⎇ {selected.base}</span><span className="p" title={selected.repo}>{selected.repo}</span></div>
        </div></div>}
      </main> : <div className="main" inert={overlaySide && drawer}>
        {error && <div className="banner err" role="alert">{error}</div>}
        <Inbox project={project} version={version} resetVersion={resetVersion} unread={unread} navigate={navigate} connectionError={connectionError} refresh={refresh} openSidebar={openSidebar}/>
      </div>}
      {route.id && <aside className="panel" aria-label="Task 패널" inert={!panelOpen || overlaySide && drawer}>
        <div className="grab"/>
        {panelOpen && !phone && <div className="grip" role="separator" aria-label="패널 폭 (끌거나 ←/→)" aria-orientation="vertical"
          aria-valuemin={360} aria-valuemax={panelWidth(760, viewWidth, sidebarWidth)} aria-valuenow={width} tabIndex={0}
          title="끌어서 패널 폭 바꾸기 · 두 번 누르면 500" onDoubleClick={() => { setPreferred(500); savePreference('theora.panel.width', '500') }}
          onKeyDown={e => { if (['ArrowLeft','ArrowRight'].includes(e.key)) { e.preventDefault(); resize(width + (e.key === 'ArrowLeft' ? 16 : -16)) } }}
          onPointerDown={e => {
            if (e.button !== 0 || !e.isPrimary) return
            drag.current = {x: e.clientX, width, pointer: e.pointerId}
            e.currentTarget.setPointerCapture(e.pointerId)
            setDragging(true)
          }}/>}
        {(panelOpen || panelMounted) && (panelDetail ? <Panel key={route.id} detail={panelDetail} route={route} version={detailVersion} navigate={navigate}
          close={togglePanel} connectionError={connectionError} refresh={() => { refresh(); refreshDetail() }}/> :
          <header className="phead"><span className="panel-load" role="status">{detail?.error || 'Task를 읽는 중…'}</span><IconButton name="close" label="패널 닫기" onClick={togglePanel}/></header>)}
      </aside>}
      {finding && <Suspense fallback={null}><Find tasks={scoped} current={route.id} close={() => setFinding(false)} navigate={navigate}/></Suspense>}
    </div>
  </Theme></InternationalizationProvider>
}
createRoot(document.getElementById('root')!).render(<App/>)
