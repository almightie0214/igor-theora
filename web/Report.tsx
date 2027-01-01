import { useEffect, useRef, useState } from 'react'
import { Dialog } from '@astryxdesign/core/Dialog'
import { errorText, request } from './api'
import { copyWords } from './icons'
import { say } from './text'
import { toast } from './Toast'
import './mcp.css'

/** What the person hands on when something is wrong. They read and change it, and take it away themselves. */
export function Report({close}: {close: () => void}) {
  const [text, setText] = useState(''), [error, setError] = useState(''), box = useRef<HTMLTextAreaElement>(null)
  useEffect(() => {
    const controller = new AbortController()
    request<{text: string}>('/api/report', undefined, controller.signal).then(r => setText(r.text), e => { if (!controller.signal.aborted) setError(errorText(e)) })
    return () => controller.abort()
  }, [])
  const copy = () => copyWords(text).then(() => { toast(say('복사했습니다')); close() }, () => { box.current?.select(); setError(say('클립보드에 복사할 수 없음')) })
  return <Dialog isOpen width="40rem" className="mdlg" aria-label={say('진단')} onOpenChange={open => { if (!open) close() }}>
    <header><h2>{say('진단')}</h2></header>
    <div className="mb"><p className="dim">{say('오류는 Theora와 운영체제가 정한 말만 적고, 서버나 프로그램이 한 말과 주소, 명령은 ‹가림›으로 바꿨습니다. 이름과 이메일도 가렸습니다. 고쳐서 쓸 수 있고, 어디로도 보내지 않습니다.')}</p>
      {error && <pre className="errt"><span className="e">{error}</span></pre>}
      <div className="s-field"><textarea ref={box} className="report" aria-label={say('진단')} spellCheck={false} aria-busy={!text && !error} placeholder={error ? '' : say('점검하는 중')} value={text} onChange={e => setText(e.target.value)}/></div></div>
    <footer><button type="button" className="btn" onClick={close}>{say('취소')}</button><button type="button" className="btn primary" disabled={!text} onClick={() => void copy()}>{say('복사')}</button></footer>
  </Dialog>
}
