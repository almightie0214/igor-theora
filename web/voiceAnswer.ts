import type { Pending, Mode } from './conversation'

// The speech language can differ from the screen language, so every decision is matched in all four languages.
// Words that also mean "please check it" or "no thanks", such as 確認してください and いいです, are left out.
const approvals = [
  /^(?:확인|승인|허용|진행해|진행|좋아|응|예|네)$/,
  /^(?:yes|approve|confirm|ok)$/,
  /^(?:はい|ええ|うん|確認(?:しました)?|オーケー|オッケー|了解(?:です|しました)?|お願いします|(?:はい[、,\s]*)?(?:(?:承認|許可)(?:する|します|して(?:ください)?)?|進めて(?:ください)?))$/,
  /^(?:是|是的|对|對|好|好的|行|可以|同意|批准|确认|確認|确定|確定|允许|允許|许可|許可|继续|繼續)$/,
]
/** Closes any card, including a question that takes a free answer. */
const cancels = [
  /^취소$/, /^cancel$/,
  /^(?:キャンセル|取消|取り消し|取消し)(?:する|します|して(?:ください)?)?$/, /^取消$/,
]
/** Refuses a permission or a plan. To a question these words can be the answer itself. */
const refusals = [
  /^(?:거부|거절|안\s*돼|아니|아니오|아니요|멈춰)$/, /^(?:no|deny)$/,
  /^(?:いいえ|いや|だめ|ダメ|駄目|却下|中止|やめて(?:ください)?|止めて(?:ください)?|拒否(?:する|します|して(?:ください)?)?|(?:承認|許可)し(?:ない|ません))$/,
  /^(?:不|否|不行|不要|不可以|不同意|不批准|不允许|不允許|拒绝|拒絕|停止|算了)$/,
]
/** Each captures ask, auto and full access, in that order. */
const planModes = [
  /^(?:(묻기)|(자동)|(전체\s*권한))(?:으로)?\s*(?:확인|승인|진행(?:해)?)$/,
  /^(?:approve|confirm)\s+(?:with|in)\s+(?:(ask)|(auto)|(full\s+access))(?:\s+mode)?$/,
  /^(?:(確認(?:する)?)|(自動)|(フルアクセス))(?:モード)?で(?:承認|確認)(?:する|します|して(?:ください)?)?$/,
  /^(?:以|用)?(?:(询问|詢問)|(自动|自動)|(完全访问|完全訪問))(?:模式|权限|權限)?(?:批准|确认|確認|同意)$/,
]
const ordinals = [/^첫\s*번째$/, /^두\s*번째$/, /^세\s*번째$/, /^네\s*번째$/, /^다섯\s*번째$/]

// Recognizers write the same words with full-width letters, digits and punctuation in Japanese and Chinese.
const plain = (text: string) => text.normalize('NFKC').trim().replace(/[.,!?。、]+$/g, '').trim().toLowerCase()
const says = (patterns: RegExp[], value: string) => patterns.some(pattern => pattern.test(value))

/** The zero-based choice a spoken number names, or -1. */
function choiceNumber(value: string) {
  const number = /^第?\s*(\d+)\s*(?:번|番目?|つ目|个|個|号|號|项|項)?$/.exec(value)
  if (number) return Number(number[1]) - 1
  const kanji = /^第?([一二三四五])(?:番目?|つ目|个|個|号|號|项|項)?$/.exec(value)
  return kanji ? '一二三四五'.indexOf(kanji[1]) : ordinals.findIndex(pattern => pattern.test(value))
}

/** Only an exact spoken decision can approve a card; ambiguous answers stay on screen. */
export function voiceAnswer(text: string, pending: Pending, mode: Mode): object | undefined {
  const value = plain(text)
  const cancel = says(cancels, value), deny = cancel || says(refusals, value)
  if (pending.kind === 'question') {
    const question = pending.questions?.length === 1 ? pending.questions[0] : undefined
    if (question && !question.options.length) return cancel ? {decision:'deny'} : {decision:'answer',answers:{[question.question]:[text.trim()]}}
    const named = question?.options.find(option => plain(option.label) === value) ?? question?.options[choiceNumber(value)]
    if (question && named) return {decision:'answer',answers:{[question.question]:[named.label]}}
    return deny ? {decision:'deny'} : undefined
  }
  if (deny) return {decision:'deny'}
  if (pending.kind === 'plan') {
    const selected = planModes.map(pattern => pattern.exec(value)).find(match => match !== null)
    if (selected) return {decision:'approve',mode:selected[1] ? 'default' : selected[2] ? 'auto' : 'full'}
  }
  if (!says(approvals, value)) return
  return pending.kind === 'plan' ? {decision:'approve',mode} : {decision:'allow_once'}
}
