import type { Pending, Mode } from './conversation'

/** Only an exact spoken decision can approve a card; ambiguous answers stay on screen. */
export function voiceAnswer(text: string, pending: Pending, mode: Mode): object | undefined {
  const value = text.trim().replace(/[.!?。！？]+$/g, '').trim().toLowerCase()
  const approve = /^(?:확인|승인|허용|진행해|진행|좋아|응|예|네|yes|approve|confirm|ok)$/.test(value)
  const deny = /^(?:취소|거부|거절|안\s*돼|아니|아니오|멈춰|no|cancel|deny)$/.test(value)
  if (deny) return {decision:'deny'}
  if (pending.kind === 'question') {
    if (pending.questions?.length !== 1) return
    const question = pending.questions[0]
    if (!question.options.length) return {decision:'answer',answers:{[question.question]:[text.trim()]}}
    const number = /^(\d+)\s*번?$/.exec(value)
    const ordinal = [/^첫\s*번째$/, /^두\s*번째$/, /^세\s*번째$/, /^네\s*번째$/, /^다섯\s*번째$/].findIndex(pattern => pattern.test(value))
    const index = number ? Number(number[1]) - 1 : ordinal >= 0 ? ordinal : question.options.findIndex(option => option.label.toLowerCase() === value)
    if (index < 0 || index >= question.options.length) return
    return {decision:'answer',answers:{[question.question]:[question.options[index].label]}}
  }
  if (pending.kind === 'plan') {
    const selected = /^(?:(묻기)|(자동)|(전체\s*권한))(?:으로)?\s*(?:확인|승인|진행(?:해)?)$/.exec(value)
    if (selected) return {decision:'approve',mode:selected[1] ? 'default' : selected[2] ? 'auto' : 'full'}
  }
  if (!approve) return
  return pending.kind === 'plan' ? {decision:'approve',mode} : {decision:'allow_once'}
}
