const trim = (text: string) => text.replace(/^[\s\p{P}]+|[\s\p{P}]+$/gu, '')

/** The built-in name as each screen language writes it. Settings saved under another screen language keep that spelling. */
const builtIn = /^(?:테오라|theora|テオラ)$/i
// Include what recognizers write for the name. Chinese runs on without a space or a mark, except the possessive 的.
const spoken = /^(?:(?:테오라|태오라|테올라|태올라|세오라|데오라|티오라|페오라|theora|siora|seora)(?:야|아|님|씨|가|는|이)?|(?:テオラ|セオラ|ティオラ|theora)(?:さん|ちゃん|くん|君|様)?)(?=$|[\s\p{P}]|(?!的)\p{Script=Han})/iu
// TinyASR can join the Japanese name to a following noun. Require a separate
// multi-kana noun and its object marker, not just a shared prefix (テオラマ).
const joinedJapanese = /^(?:テオラ|セオラ|ティオラ)(?=[\p{Script=Katakana}ー]{2,}を\S)/u
const filler = /^(?:(?:헤이|hey|ヘイ|ねえ|ねぇ|嘿|嗨|喂|你好)\s*|(?:어|음|저기)[\s,]+)/iu

/** Match complete phrases at the start, never a substring inside a task instruction. */
export function wakeCommand(text: string, configured = ''): string | null {
  const original = trim(text)
  // Try the literal first: a custom phrase may itself begin with an attention filler.
  const values = [original, trim(original.replace(filler, ''))]
  const phrases = configured.split(',').map(trim).filter(Boolean).toSorted((a, b) => b.length - a.length)
  const named = !phrases.length || phrases.some(phrase => builtIn.test(phrase))
  for (const value of values) {
    const match = named && (spoken.exec(value) ?? joinedJapanese.exec(value))
    if (match) return trim(value.slice(match[0].length))
    for (const phrase of phrases) {
      if (!value.toLowerCase().startsWith(phrase.toLowerCase())) continue
      let rest = value.slice(phrase.length)
      if (/\p{Script=Hangul}$/u.test(phrase)) rest = rest.replace(/^(?:야|아|님|씨)(?=$|[\s\p{P}])/u, '')
      if (!rest || /^[\s\p{P}]/u.test(rest)) return trim(rest)
    }
  }
  return null
}

// Anchors keep quoted control phrases inside longer task requests from taking over.
const controls = {
  off: [
    /^(?:음성(?:\s*(?:모드|대화))?\s*(?:꺼(?:\s*(?:줘|주세요))?|(?:종료|일시\s*정지)(?:\s*해\s*(?:줘|주세요))?|(?:끝내|멈춰)(?:\s*(?:줘|주세요))?)|잠시\s*멈춰|그만\s*(?:들을게|들어))$/,
    /^(?:stop|turn off|pause|disable) voice(?: mode)?$/,
    /^音声(?:モード|会話)?を?(?:(?:オフ|停止|終了)(?:に?して)?|止めて|切って)(?:ください)?$/,
    /^(?:(?:关闭|關閉|停止|结束|結束|退出|暂停|暫停)(?:语音|語音)(?:模式|对话|對話)?|(?:语音|語音)(?:模式|对话|對話)?(?:关闭|關閉|停止))$/,
  ],
  standby: [
    /^(?:(?:호출어\s*대기(?:\s*모드)?(?:로)?|대기\s*모드(?:로)?|테오라\s*대기)(?:\s*(?:전환(?:해)?|바꿔|해)?\s*(?:줘|주세요)?)?|잠깐\s*쉬어)$/,
    /^(?:standby(?: mode)?|sleep(?: voice mode)?)$/,
    /^(?:待機モード|呼びかけ待ち)(?:に(?:して|切り替えて)(?:ください)?)?$/,
    /^(?:(?:进入|進入|切换到|切換到)?(?:待机|待機)(?:模式)?|等待(?:唤醒词|喚醒詞))$/,
  ],
  on: [
    /^(?:음성(?:\s*(?:모드|대화))?\s*켜(?:\s*(?:줘|주세요))?|듣기\s*시작(?:\s*해\s*(?:줘|주세요))?)$/,
    /^(?:start|turn on|enable) voice(?: mode)?$/,
    /^音声(?:モード|会話)?を?(?:(?:オン|開始)(?:に?して)?|つけて|始めて)(?:ください)?$/,
    /^(?:打开|打開|开启|開啟|启动|啟動)(?:语音|語音)(?:模式|对话|對話)?$/,
  ],
}

export function voiceControl(text: string): keyof typeof controls | undefined {
  const value = trim(text).toLowerCase().replace(/\s+/g, ' ')
  return (['off', 'standby', 'on'] as const).find(control => controls[control].some(pattern => pattern.test(value)))
}
