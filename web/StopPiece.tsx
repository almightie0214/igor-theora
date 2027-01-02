import { useState } from 'react'
import { Dialog } from '@astryxdesign/core/Dialog'
import { errorText, request, taskEndpoint } from './api'
import { unmarked } from './ChatOutline'
import { pieceName, type Piece } from './detail'
import { IconButton } from './icons'
import { openUnder } from './PointMenu'
import { say } from './text'
import { toast } from './Toast'

/** Tells the orchestrator to stop a piece at work. It stops it itself, for only then does it know what is left to do. */
export function StopPiece({task, piece}: {task: string; piece: Piece}) {
  const [open, setOpen] = useState(false), [why, setWhy] = useState(''), [busy, setBusy] = useState(false), [error, setError] = useState('')
  const title = say('이 조각 멈추기'), close = () => { setOpen(false); setError('') }
  async function send() {
    if (busy) return
    setBusy(true); setError('')
    // The orchestrator knows the piece by its id.
    const what = say('멈춰 줘: {name}', {name: pieceName(piece.id) + ' (' + piece.id + ') · ' + unmarked(piece.description.split(/\.\s|\n/)[0]).slice(0, 60)})
    try {
      await request(taskEndpoint(task) + '/messages', {text: what + (why.trim() && '\n' + say('까닭: {why}', {why: why.trim()}))})
      close(); setWhy('')
      toast(say('총괄 모델에게 전했습니다'))
    } catch (err) { setError(errorText(err)) }
    finally { setBusy(false) }
  }
  return <><IconButton name="more" label={say('조각 메뉴')} aria-haspopup="menu" onClick={e => openUnder(e.currentTarget, say('조각 메뉴'), [[{name: title, icon: 'stop', run: () => setOpen(true)}]])}/>
    {open && <Dialog isOpen width="26.25rem" className="mdlg" aria-label={title} onOpenChange={on => { if (!on) close() }}>
      <header><h2>{title}</h2><IconButton name="close" label={say('닫기')} onClick={close}/></header>
      <form onSubmit={e => { e.preventDefault(); void send() }}><div className="mb"><p>{say('총괄 모델에게 멈추라고 전합니다. 남은 일을 다시 나눌지, 뺄지는 총괄 모델이 정합니다.')}</p>
        <label className="s-field">{say('까닭')}<input data-autofocus value={why} onChange={e => setWhy(e.target.value)} placeholder={say('비워 두어도 됩니다')}/></label>
        {error && <div role="alert" className="input-error">{error}</div>}</div>
      <footer><button type="button" className="btn" onClick={close}>{say('취소')}</button><button type="submit" className="btn primary" disabled={busy}>{say('멈추라고 전하기')}</button></footer></form></Dialog>}</>
}
