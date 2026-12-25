import { useContext, useLayoutEffect, useRef } from 'react'
import { inApp } from './Desktop'
import { size } from './files'
import { Icon, IconButton } from './icons'
import { useLook } from './look'
import { useLooking } from './looking'
import type { Point } from './menu'
import { Leads, openOutside, targetOf } from './open'
import { askFor, barredWords, changeOwn, clearOwn, enterOwn, failureOf, isAsked, ownPath, showOwn, snapOwn, turnOwn, useOwnPage, type Download } from './ownPages'
import { isLocal, plainOf, shortOf } from './pages'
import { Blank, pictureOf, useAddress } from './PageView'
import { openMenu, openUnder, type Line } from './PointMenu'
import { hideSecrets, oneLine } from './Secret'
import { say } from './text'
import { copyAndSay, toast, toastFailure } from './Toast'
import './pageview.css'

/** A page that only the person has: the app draws it where this leaves its place empty. A browser cannot show one, and tells where it was. */
export function OwnPage({conversation, id, address, phone, shown, low, navigate, attach}: {
  conversation: string; id: string; /** Where it was last. */ address: string; phone: boolean; /** It is in sight. */ shown: boolean; low: boolean
  navigate: (path: string) => void; /** Puts a picture of it in the message box. */ attach: (file: File) => void
}) {
  const app = inApp(), page = useOwnPage(id), at = page.url || address, {live, loading, note} = page, {hide} = useLook(), leads = useContext(Leads)
  const box = useRef<HTMLDivElement>(null), hole = useRef<HTMLDivElement>(null), name = oneLine(page.title) || shortOf(at)
  const failed = !loading && page.failure && page.failure !== 'canceled' ? page.failure : '', waits = app && !isAsked(id), sees = app && shown && !waits && !page.gone && !failed && !hide
  useLooking(box, conversation, shown ? plainOf(at) : '', low)
  useLayoutEffect(() => sees ? showOwn(hole.current!, id, address) : undefined, [sees, id])
  /** Goes on in this page, also when it is shut or could not be shown. */
  const go = (to: string) => { changeOwn(id, {url: to, gone: '', failure: ''}); turnOwn(id, 'go', {url: to}) }
  const {field, box: words, wrong} = useAddress(at, to => {
    const known = targetOf(to)
    if (known?.kind === 'console') leads.go(known.address, false)
    else if (isLocal(to)) leads.files?.page(to)
    else { askFor(id); go(to) }
  })
  if (!app) return <div className="pageview" ref={box}><Blank words={name} about={hideSecrets(at)}><button type="button" className="btn" onClick={() => openOutside(at)}><Icon name="ext"/>{say('새 브라우저 탭으로 열기')}</button></Blank></div>
  const lines = (): Line[][] => [[
    ...phone ? [{name: say('앞으로'), icon: 'arrow', off: !live || !page.forward, run: () => turnOwn(id, 'forward')}] satisfies Line[] : [],
    {name: say('화면 붙이기'), icon: 'image', off: !live, run: async () => attach(pictureOf(await snapOwn(id), at))},
    {name: say('주소 복사'), icon: 'copy', run: () => copyAndSay(at, undefined, say('주소를 복사했습니다') + ' · ' + hideSecrets(at))},
    {name: say('개발자 도구'), icon: 'code', off: !live, run: () => turnOwn(id, 'tools')}],
  [{name: say('이 사이트의 자료 지우기'), icon: 'trash', off: !live, run: async () => { const site = await clearOwn(id); toast(say('쿠키와 저장된 자료를 지웠습니다') + ' · ' + site) }}]]
  const menu = (open: (name: string, groups: Line[][]) => void) => open(name, lines())
  const place = note?.kind === 'console' ? targetOf(note.what) : undefined, drop = () => changeOwn(id, {note: undefined})
  const goes = note?.kind === 'window' ? () => navigate(ownPath(conversation, note.what)) : place?.kind === 'console' ? () => leads.go(place.address, false) : undefined
  const forget = (n: number) => changeOwn(id, {downloads: page.downloads.filter(f => f.n !== n)})
  return <div className="pageview own" ref={box} onKeyDown={e => { if (e.ctrlKey && !e.altKey && !e.shiftKey && e.code === 'KeyL') { e.preventDefault(); field.current?.focus() } }}>
    <div className="pagebar">
      <IconButton name="back" label={say('뒤로')} disabled={!live || !page.back} onClick={() => turnOwn(id, 'back')}/>
      {!phone && <IconButton name="arrow" label={say('앞으로')} disabled={!live || !page.forward} onClick={() => turnOwn(id, 'forward')}/>}
      <IconButton name={loading ? 'close' : 'refresh'} label={loading ? say('멈춤') : say('새로 고침')} disabled={!live} onClick={() => turnOwn(id, loading ? 'stop' : 'reload')}/>
      {words}
      <IconButton name="ext" label={say('바깥에서 열기')} onClick={() => openOutside(at)}/>
      <IconButton name="more" label={say('페이지 메뉴')} aria-haspopup="menu" onClick={e => menu((name, groups) => openUnder(e.currentTarget, name, groups))}/>
    </div>
    {loading && <div className="pageload" role="progressbar" aria-label={say('여는 중')}/>}
    {wrong}
    {page.downloads.map(f => <DownloadLine key={f.n} {...f} act={what => { turnOwn(id, what, {file: f.n}); if (what === 'cancel') forget(f.n) }} close={() => forget(f.n)}/>)}
    {note && <div className="pagesay" role="status"><Icon name="shield"/><span>{barredWords(note)}</span>
      {goes && <button type="button" className="btn" onClick={() => { drop(); goes() }}>{say('열기')}</button>}<IconButton name="close" label={say('닫기')} onClick={drop}/></div>}
    {waits ? <Blank words={shortOf(at)} about={hideSecrets(at)}><button type="button" className="btn" onClick={() => askFor(id)}>{say('열기')}</button></Blank>
      : page.gone ? <Blank words={page.gone} about={shortOf(at)}><button type="button" className="btn" onClick={() => go(at)}><Icon name="refresh"/>{say('다시 열기')}</button></Blank>
      : failed ? <Blank words={say('연결하지 못했습니다')} about={shortOf(at) + ' · ' + failureOf(at, failed)}><button type="button" className="btn" onClick={() => go(at)}><Icon name="refresh"/>{say('다시')}</button></Blank>
      : hide ? <Blank words={say('화면을 가리는 동안에는 보이지 않습니다')}/>
      : <div className={page.drawn ? 'page-hole open' : 'page-hole'} ref={hole} tabIndex={0} aria-label={name} onFocus={() => enterOwn(id)} onContextMenu={e => { e.preventDefault(); const at: Point = {x: e.clientX, y: e.clientY}; menu((name, groups) => openMenu(name, at, groups)) }}><i/></div>}
  </div>
}

function DownloadLine({name, received, total, done, failed, act, close}: Download & {act: (what: 'cancel' | 'folder') => void; close: () => void}) {
  return <div className="pagesay" role="status"><Icon name="dl"/><span className="ell priv">{name}</span>
    {failed ? <b className="bad">{say('받지 못했습니다')}</b> : !done && <small>{total < 0 ? size(received) : size(received) + ' / ' + size(total)}</small>}
    {done && <button type="button" className="btn" onClick={() => act('folder')}>{say('폴더에서 보기')}</button>}
    {done || failed ? <IconButton name="close" label={say('닫기')} onClick={close}/> : <IconButton name="stop" label={say('멈춤')} onClick={() => act('cancel')}/>}</div>
}
