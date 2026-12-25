import { useEffect, useRef, useState } from 'react'
import type { AddComment } from './Code'
import type { View } from './conversation'
import { ErrorBand } from './Panel'
import { errorText } from './api'
import { Icon, IconButton } from './icons'
import { Loading } from './Loading'
import type { Point } from './menu'
import { openOutside } from './open'
import { deed, openPage, pageErrors, pagePath, pageScreen, shortOf, turnPage, type Fault, type Pages, type PageState } from './pages'
import { PageScreen } from './PageScreen'
import { openMenu, openUnder, type Line } from './PointMenu'
import { hideSecrets } from './Secret'
import { say } from './text'
import { copyAndSay, toast, toastFailure } from './Toast'
import { useMade } from './useMade'
import { useRead } from './useRead'
import './pageview.css'

const sizes: [number, string][] = [[0, say('맞춤')], [390, say('폰')], [768, say('태블릿')], [1280, 'PC']]

/** A page of the browser that the person and the model share, or without an address what can be opened in it. */
export function PageView({view, id, address, item, pages, phone, visible, put, navigate, add, attach}: {
  view: View; id: string; /** Where it was last. */ address: string; /** Its place in the panel. */ item: string
  pages?: Pages; phone: boolean; visible: boolean
  /** Puts another address in the place of one in the panel. */ put: (item: string, to: string) => void; navigate: (path: string) => void
  /** Put something of the page in the message box. */ add: AddComment; attach: (file: File) => void
}) {
  const conversation = view.id
  const [told, setTold] = useState<PageState>(), [off, setOff] = useState(false), [cut, setCut] = useState(false), [busy, setBusy] = useState(false)
  const [typed, setTyped] = useState<string>(), [wrong, setWrong] = useState('')
  const [picking, setPicking] = useState(false), [faulty, setFaulty] = useState(false), body = useRef<HTMLDivElement>(null)
  const field = useRef<HTMLInputElement>(null)
  const page = told ?? pages?.pages.find(p => p.id === id), at = page?.address || address
  useEffect(() => { if (!id && !phone && visible) field.current?.focus() }, [id])
  // The panel keeps where the page is now, which it goes back to when the browser was off.
  useEffect(() => {
    if (!told) return
    const to = pagePath(conversation, told)
    if (told.address && to !== item) put(item, to)
  }, [told?.address])
  async function run(act: () => Promise<PageState>) {
    setWrong('')
    try {
      setBusy(true)
      const next = await act()
      setTyped(undefined)
      // What the page is now comes over its screen, and can be newer than this.
      if (next.id === id) return
      if (id && !off) navigate(pagePath(conversation, next))
      else put(item, pagePath(conversation, next))
    } catch (e) { return errorText(e) }
    finally { setBusy(false) }
  }
  const act = (what: string, how?: object) => void run(() => turnPage(conversation, id, what, how)).then(e => { if (e) toastFailure(new Error(e)) })
  const go = (address: string) => void run(() => id && !off ? turnPage(conversation, id, 'go', {address}) : openPage(conversation, address)).then(e => { if (e) { setTyped(address); setWrong(e) } })
  // While the model has the page nothing else gets there.
  const live = !!id && !off, by = live ? page?.by : undefined, theirs = by === 'model', did = page?.did
  const loading = busy || live && !!page?.loading, note = live && !page?.failed ? page?.note : undefined
  // What is of the page can be taken, whoever has it.
  const seen = live && !page?.failed && !page?.asks, faults = live && page?.faults || 0
  const snap = () => body.current?.querySelector('canvas')?.toBlob(blob => { if (blob) attach(new File([blob], say('화면#그림') + ' ' + (shortOf(at).replace(/[^\p{L}\p{N}.]+/gu, ' ').trim() || 'page') + '.jpg', {type: blob.type})) }, 'image/jpeg', .92)
  const sizeOf = sizes.find(([w]) => w === (page?.width ?? 0))![1], errorsOf = say('오류 {n}', {n: faults})
  const lines = (): Line[][] => [[
    ...phone ? [{name: say('앞으로'), icon: 'arrow', off: theirs || !page?.forward, run: () => act('forward')}, {name: say('골라 넣기'), icon: 'pick', off: !seen, run: () => setPicking(true)}] satisfies Line[] : [],
    {name: say('화면 붙이기'), icon: 'image', off: !seen, run: snap},
    ...phone ? [...faults ? [{name: errorsOf, icon: 'alert', run: () => setFaulty(true)}] satisfies Line[] : [],
      {name: say('화면 크기'), icon: 'panel', side: sizeOf + ' ›', off: theirs, run: (at: Point) => openMenu(say('화면 크기'), at, widths())}] satisfies Line[] : []],
    [{name: say('바깥에서 열기'), icon: 'ext', run: () => openOutside(at)}, {name: say('주소 복사'), icon: 'copy', run: () => copyAndSay(at, undefined, say('주소를 복사했습니다') + ' · ' + hideSecrets(at))}]]
  const widths = (): Line[][] => [sizes.map(([width, name]) => ({name: name + (width ? ' · ' + width : ''), chosen: (page?.width ?? 0) === width, run: () => act('size', {width})}))]
  if (pages?.none) return <div className="pageview"><Blank words={say('이 PC에서 Edge나 Chrome을 찾지 못했습니다')}/></div>
  return <div className="pageview" onKeyDownCapture={e => { if (e.key === 'Escape' && picking) { e.preventDefault(); e.stopPropagation(); setPicking(false) } }}>
    <form className="pagebar" onSubmit={e => { e.preventDefault(); if (!theirs) go(field.current!.value) }}>
      <IconButton name="back" label={say('뒤로')} disabled={!live || theirs || !page?.back} onClick={() => act('back')}/>
      {!phone && <IconButton name="arrow" label={say('앞으로')} disabled={!live || theirs || !page?.forward} onClick={() => act('forward')}/>}
      <IconButton name={loading ? 'close' : 'refresh'} label={loading ? say('멈춤') : say('새로 고침')} disabled={!live || theirs} onClick={() => act(loading ? 'stop' : 'reload')}/>
      <input ref={field} className="priv" value={typed ?? hideSecrets(at)} placeholder={say('주소')} aria-label={say('주소')} readOnly={theirs} aria-invalid={!!wrong || undefined} spellCheck={false} autoCapitalize="off" inputMode="url" enterKeyHint="go"
        onFocus={e => { setTyped(typed ?? at); requestAnimationFrame(() => field.current?.select()); e.stopPropagation() }} onBlur={() => { if (typed === at) setTyped(undefined) }}
        onChange={e => { setTyped(e.target.value); setWrong('') }} onKeyDown={e => { if (e.key === 'Escape' && typed !== undefined && typed !== at) { e.preventDefault(); setTyped(at); setWrong('') } }}/>
      {!phone && faults > 0 && <button type="button" className="given-size bad" aria-expanded={faulty} onClick={() => setFaulty(!faulty)}>{errorsOf}</button>}
      {!phone && live && <button type="button" className="given-size" disabled={theirs} aria-haspopup="menu" title={say('화면 크기')} onClick={e => openUnder(e.currentTarget, say('화면 크기'), widths())}>{sizeOf}</button>}
      {!phone && live && <IconButton name="pick" label={say('골라 넣기')} aria-pressed={picking} disabled={!seen} onClick={() => setPicking(!picking)}/>}
      <IconButton name="more" label={say('페이지 메뉴')} aria-haspopup="menu" disabled={!at} onClick={e => openUnder(e.currentTarget, page?.title || shortOf(at), lines())}/>
    </form>
    {loading && <div className="pageload" role="progressbar" aria-label={say('여는 중')}/>}
    {wrong && <div className="pagesay bad" role="alert"><span>{wrong}</span></div>}
    {by && <div className="pagesay who" role="status">{theirs && <i className="dot s6 run pulse"/>}
      <span className="ell">{theirs ? say('모델이 쓰는 중') : say('내가 쓰는 중')}{theirs && did && <span className="priv"> · {hideSecrets(deed[did.action](did.target ?? ''))}</span>}</span>
      {theirs ? <button type="button" className="btn" onClick={() => void run(() => turnPage(conversation, id, 'take')).then(e => e ? toastFailure(new Error(e)) : toast(say('이제 직접 누를 수 있습니다')))}>{say('내가 하기')}</button>
        : <button type="button" className="btn" onClick={() => act('give')}>{say('모델에게 돌려주기')}</button>}</div>}
    {picking && seen && <div className="pagesay" role="status"><Icon name="pick"/><span className="ell">{say('넣을 곳을 누르세요')}</span><IconButton name="close" label={say('취소')} onClick={() => setPicking(false)}/></div>}
    {live && cut && <div className="pagesay" role="status"><span>{say('연결 끊김') + ' · ' + say('다시 연결하는 중')}</span></div>}
    {note && <div className="pagesay" role="status"><Icon name="shield"/><span>{note.text}</span>
      {note.port && <button type="button" className="btn" onClick={() => act('allow', {port: note.port})}>{say('허용')}</button>}
      {note.address && <button type="button" className="btn" onClick={() => { openOutside(note.address!); act('noted') }}>{say('바깥에서 열기')}</button>}
      <IconButton name="close" label={say('닫기')} onClick={() => act('noted')}/></div>}
    {faulty && faults > 0 && <Faults conversation={conversation} id={id} n={faults} close={phone ? () => setFaulty(false) : undefined} add={list => {
      add({path: '', line: 0, range: '', quote: '', text: '', page: {at: shortOf(at), local: true, errors: true, code: list.map(f => faultLine(f) + (f.where ? ' (' + f.where + ')' : '')).join('\n')}})
      setFaulty(false)
    }}/>}
    {!id ? <Choices view={view} go={go}/>
      : off ? <Blank words={say('브라우저가 꺼졌습니다')} about={shortOf(at)}><button type="button" className="btn" disabled={busy || !at} onClick={() => go(at)}><Icon name="refresh"/>{say('다시 열기')}</button></Blank>
      : page?.failed ? <Blank words={say('연결하지 못했습니다')} about={shortOf(at) + ' · ' + page.failed}>
        {page.port ? <button type="button" className="btn" onClick={() => act('allow', {port: page.port})}>{say('허용')}</button> : <button type="button" className="btn" onClick={() => act('reload')}><Icon name="refresh"/>{say('다시')}</button>}</Blank> : null}
    {live && visible && <div className="pagebody" hidden={!!page?.failed} ref={body}>
      {page?.asks && <Asks key={page.asks.kind + page.asks.text} {...page.asks} answer={(yes, words) => act('answer', {yes, words})} first={page.asks.answer}/>}
      <PageScreen url={pageScreen(conversation, id)} name={page?.title || shortOf(at)} width={page?.width} phone={phone} show={setTold} picking={picking && seen} picked={({text, html = '', local}) => {
        setPicking(false)
        add({path: '', line: 0, range: '', quote: text, text: '', page: {at: shortOf(page?.address ?? at), local, code: html}})
      }}
        lost={setCut} ended={() => setOff(true)} menu={at => openMenu(page?.title || shortOf(address), at, lines())}/></div>}
  </div>
}

const faultLine = ({what, times}: Fault) => what + (times > 1 ? ' ×' + times : '')
/** What went wrong at a page. */
function Faults({conversation, id, n, add, close}: {conversation: string; id: string; n: number; add: (list: Fault[]) => void; close?: () => void}) {
  const read = useRead<Fault[]>(pageErrors(conversation, id), n)
  if (!read) return null
  return <div className="pagefaults">{read.data?.map((f, i) => <div key={i}><span className="priv">{hideSecrets(faultLine(f))}</span>{f.where && <small className="priv">{f.where}</small>}</div>)}
    {read.error && <ErrorBand stage={say('페이지 오류')} text={read.error}/>}
    {!!read.data?.length && <button type="button" className="btn" onClick={() => add(read.data!)}>{say('입력창에 넣기')}</button>}{close && <button type="button" className="btn" onClick={close}>{say('닫기')}</button>}</div>
}

/** What stands in the place of a page. */
const Blank = ({words, about, children}: {words: string; about?: string; children?: React.ReactNode}) =>
  <div className="pageblank"><Icon name="globe"/><b>{words}</b>{about && <span className="priv">{about}</span>}{children}</div>

/** What a page asks, which it waits for. */
function Asks({kind, text, first = '', answer}: {kind: string; text: string; first?: string; answer: (yes: boolean, words: string) => void}) {
  const [words, setWords] = useState(first)
  return <form className="pagesay over" aria-live="assertive" onSubmit={e => { e.preventDefault(); answer(true, words) }}>
    <span className="asks">{kind === 'beforeunload' ? say('이 페이지를 나가면 적은 것이 사라질 수 있습니다') : say('페이지가 묻습니다') + ' · “' + text + '”'}</span>
    {kind === 'prompt' && <input value={words} aria-label={say('답')} onChange={e => setWords(e.target.value)}/>}
    {kind !== 'alert' && <button type="button" className="btn" onClick={() => answer(false, '')}>{say('취소')}</button>}
    <button type="submit" className="btn">{kind === 'beforeunload' ? say('나가기') : say('확인')}</button>
  </form>
}

/** The addresses that the conversation knows, while the page has none. */
function Choices({view, go}: {view: View; go: (address: string) => void}) {
  const read = useMade(view), {pages = [], servers = []} = read?.data ?? {}
  const list = (name: string, addresses: string[]) => addresses.length > 0 && <><h4>{name}</h4>{addresses.map(address => {
    const {host, pathname, search} = new URL(address), path = pathname + search
    return <button key={address} type="button" className="nrow" onClick={() => go(address)}><Icon name="globe"/><span className="ell priv">{host}</span>{path !== '/' && <span className="sub priv">{hideSecrets(path)}</span>}</button>
  })}</>
  if (!read) return <Loading label={say('여는 중')}/>
  return <div className="newpage"><div className="newin">
    {list(say('읽은 웹 주소'), pages)}{list(say('터미널에 나온 주소'), servers)}
    {read.error && <ErrorBand stage={say('만든 것')} text={read.error}/>}
  </div></div>
}
