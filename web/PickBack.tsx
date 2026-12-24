import { useEffect, useMemo, useRef, useState } from 'react'
import { Dialog } from '@astryxdesign/core/Dialog'
import type { AccountList } from './api'
import { chatModels, companyLimits, ModelList, useChatModels, type Target } from './ChatModel'
import type { WordOutline } from './conversation'
import { timeOf } from './detail'
import { Loading } from './Loading'
import { SearchList } from './SearchList'
import { say } from './text'

/** Asks to which of their words the person goes back. The newest stands first. */
export function PickWord({words, pick, close}: {words: WordOutline[]; pick: (word: WordOutline) => void; close: () => void}) {
  const [query, setQuery] = useState(''), needle = query.trim().toLowerCase()
  return <Dialog isOpen className="find-win" aria-label={say('되감을 말 고르기')} onOpenChange={open => {if (!open) close()}}>
    <SearchList label={say('되감을 말 고르기')} placeholder={say('되감을 말 고르기')} query={query} setQuery={setQuery} rows={words.filter(w => w.summary.toLowerCase().includes(needle)).toReversed().map(w => ({
      id: '' + w.seq, icon: 'rewind', name: w.summary, side: timeOf(w.recorded_at), title: w.summary, run: () => pick(w)}))}/>
  </Dialog>
}

/** Asks which model answers again. */
export function PickModel({current, accounts, pick, close}: {current: Target; accounts?: AccountList; pick: (model: Target) => void; close: () => void}) {
  const used = useChatModels(0), limits = useMemo(() => companyLimits(accounts), [accounts]), box = useRef<HTMLDivElement>(null)
  const {groups, recent} = chatModels(used?.data?.models ?? [], current, [], pick)
  // The window opened ahead of its list, which takes the focus when it comes.
  useEffect(() => { if (used) box.current!.querySelector<HTMLElement>('[data-autofocus]')?.focus() }, [!used])
  return <Dialog isOpen className="find-win" aria-label={say('다른 모델로 다시 받기')} onOpenChange={open => {if (!open) close()}}><div ref={box}>
    <p className="find-note">{say('대화의 모델도 바뀝니다')}</p>
    {used?.error && <p className="pick-none" role="alert">{used.error}</p>}
    {used ? <ModelList groups={groups} recent={recent} head={say('이 대화의 모델')} limits={limits}/> : <Loading/>}</div></Dialog>
}
