import { expect, it, onTestFinished, vi } from 'vitest'
import { button, conversation, element, open, reply, sendEvent, setWidth, write } from './console_fixture'
import type { Pending, View } from './conversation'

function microphone() {
  let energy = 0
  const track = {stop: vi.fn(), enabled: true, addEventListener: vi.fn()}
  const stream = {getTracks: () => [track], getAudioTracks: () => [track]}
  const getUserMedia = vi.fn().mockResolvedValue(stream), release = vi.fn().mockResolvedValue(undefined)
  const wake = vi.fn().mockResolvedValue({release})
  vi.stubGlobal('navigator', new Proxy(navigator, {get: (target, key) => key === 'mediaDevices' ? {getUserMedia} : key === 'wakeLock' ? {request: wake} : Reflect.get(target, key)}))
  class Recorder {
    static isTypeSupported() {return true}
    mimeType = 'audio/webm'; state = 'inactive'
    ondataavailable?: (event: {data: Blob}) => void
    onstop?: () => void
    start() {this.state = 'recording'}
    stop() {this.state = 'inactive'; queueMicrotask(() => {this.ondataavailable?.({data: new Blob(['recorded speech'])}); this.onstop?.()})}
  }
  vi.stubGlobal('MediaRecorder', Recorder)
  vi.stubGlobal('AudioContext', class {
    resume() {return Promise.resolve()}
    close() {return Promise.resolve()}
    createMediaStreamSource() {return {connect() {}}}
    createAnalyser() {return {fftSize: 2048, getFloatTimeDomainData: (samples: Float32Array) => samples.fill(energy)}}
  })
  const spoken: {text: string; onend?: () => void}[] = []
  vi.stubGlobal('SpeechSynthesisUtterance', class {constructor(public text: string) {}})
  const cancel = vi.fn()
  vi.stubGlobal('speechSynthesis', {cancel, speak: (utterance: {text: string}) => {if (utterance.text.trim()) spoken.push(utterance)}})
  return {track, getUserMedia, wake, release, spoken, cancel, energy: (value: number) => {energy = value}}
}


async function voiceSettings(speak = true) {
  const settings = {...await (await fetch('/api/settings/console', {})).json(), voice:{url:'http://127.0.0.1:8080',silence_ms:500,wake_word:'테오라',speak_reply:speak}}
  reply('/api/settings/console',(r: RequestInit)=>{
    if(r.method==='PUT') settings.voice = {...settings.voice,...JSON.parse(String(r.body)).voice}
    return Response.json(settings)
  })
  reply('/api/voice/engine',{mode:'custom',models:[],supported:true})
  return settings
}
async function utter(mic: ReturnType<typeof microphone>, text: string) {
  reply('/api/voice/transcribe',()=>Response.json({text}))
  mic.energy(.1); await new Promise(resolve=>setTimeout(resolve,600)); mic.energy(0)
}
async function startVoice(listening = '듣는 중') {
  window.dispatchEvent(new Event('theora-voice-toggle'))
  await element('.voice-bar',listening)
}
// What the bar tells besides its one line. A phone gives it a second one.
const told = () => document.querySelector('.voice-bar-notice')
// The server writes the chosen language into the page before the console starts.
function screenLanguage(code: string) {
  document.documentElement.lang = code
  onTestFinished(() => document.documentElement.removeAttribute('lang'))
}

it('받아쓰기와 음성 설정은 일반 대화에서 쓴다', async () => {
  microphone(); const settings=await voiceSettings()
  reply('/api/voice/transcribe',()=>Response.json({text:'받아쓴 문장'}))
  await open(conversation())
  ;(await button('받아쓰기')).click()
  ;(await button('받아쓰기 끝내기')).click()
  await vi.waitFor(()=>expect((document.querySelector('.cbox textarea') as HTMLTextAreaElement).value).toContain('받아쓴 문장'))
  await open('/settings/alerts/speech')
  const field=await element('[data-setting="speechUrl"] input') as HTMLInputElement
  write(field,'http://127.0.0.1:8081')
  field.blur()
  await vi.waitFor(()=>expect(settings.voice.url).toBe('http://127.0.0.1:8081'))
  let tested=''
  reply('/api/voice/test',(r:RequestInit)=>{tested=JSON.parse(String(r.body)).url;return Response.json({ok:true})})
  ;(await button('연결 시험')).click()
  await vi.waitFor(()=>expect(tested).toBe('http://127.0.0.1:8081'))
  await element('[data-setting="speechLink"] [role=status]','연결되었습니다')
  ;(await button('뒤로')).click()
  const silence=await element('[data-setting="silence"] input') as HTMLInputElement
  expect(silence.value).toBe('0.5')
  silence.focus(); silence.value='9'; silence.blur()
  await vi.waitFor(()=>expect(settings.voice).toMatchObject({silence_ms:5000,url:'http://127.0.0.1:8081',wake_word:'테오라'}))
})

for(const width of [1440,390]) it(`현재 대화에 말하고 새 완료 답만 정리해 읽는다 (${width})`,async()=>{
  setWidth(width)
  const mic=microphone();await voiceSettings()
  const path=conversation({items:[{id:1,kind:'assistant',text:'지난 답',recorded_at:new Date().toISOString()}]})
  let view: View=await (await fetch('/api/conversations/spring',{})).json()
  reply('/api/conversations/spring',()=>Response.json(view))
  const sent:unknown[]=[]
  reply('/api/conversations/spring/messages',(r:RequestInit)=>{
    sent.push(JSON.parse(String(r.body)))
    view={...view,status:'working',items:[...view.items,{id:2,kind:'human',text:'질문',recorded_at:new Date().toISOString()}]}
    return Response.json({ok:true})
  })
  await open(path)
  ;(await button('음성 바 열기')).click()
  ;(await button('음성 모드 시작')).click()
  await element('.voice-bar','듣는 중')
  expect(mic.spoken).toHaveLength(0)
  expect(told()).toBeNull()
  await utter(mic,'프로젝트 상태 알려 줘')
  await vi.waitFor(()=>expect(sent).toEqual([{text:'프로젝트 상태 알려 줘',files:[]}]))
  view={...view,items:[...view.items,{id:3,kind:'assistant',text:'중간 설명',recorded_at:new Date().toISOString()}]}
  sendEvent('status',{conversation:'spring'})
  await element('.chat','중간 설명')
  expect(mic.spoken).toHaveLength(0)
  view={...view,status:'idle',items:[...view.items,{id:4,kind:'assistant',text:'**완료했습니다.**\n```go\nsecret code\n```\n[결과](https://example.com)',recorded_at:new Date().toISOString()}]}
  sendEvent('status',{conversation:'spring'})
  await vi.waitFor(()=>expect(mic.spoken.length).toBeGreaterThan(0))
  expect(mic.spoken.map(s=>s.text).join(' ')).not.toMatch(/\*\*|secret code|https:|중간 설명/)
  expect(mic.track.enabled).toBe(false)
  expect(told()===null).toBe(width<760)
  ;(await element('.voice-bar [role="button"]')).click()
  await vi.waitFor(()=>expect(mic.track.enabled).toBe(true))
  await vi.waitFor(()=>expect(told()).toBeNull())
  const count=mic.spoken.length
  sendEvent('status',{conversation:'spring'})
  await new Promise(resolve=>setTimeout(resolve,50))
  expect(mic.spoken).toHaveLength(count)
  window.dispatchEvent(new Event('theora-voice-toggle'))
  await vi.waitFor(()=>expect(document.querySelector('.voice-bar')).toBeNull())
  expect(mic.track.stop).toHaveBeenCalled()
},10000)

it('새 화면에서 말하면 기본 모델로 일반 대화를 시작한다', async()=>{
  const mic=microphone();await voiceSettings(false)
  reply('/api/conversations/defaults',{mode:'default',model:{provider:'openai',model:'fixture',effort:'low'}})
  const created: unknown[]=[]
  reply('/api/conversations',(r: RequestInit)=>{
    if(r.method==='POST') {created.push(JSON.parse(String(r.body)));conversation({id:'C-8'});return Response.json({id:'C-8'})}
    return Response.json([])
  })
  await open('/')
  await startVoice()
  await utter(mic,'새로 계획을 세워 줘')
  await vi.waitFor(()=>expect(created[0]).toMatchObject({text:'새로 계획을 세워 줘',files:[],mode:'default',model:{model:'fixture'}}))
  await vi.waitFor(()=>expect(location.pathname).toBe('/c/C-8'))
  expect(mic.spoken).toHaveLength(0)
})

for(const [kind, phrase, mode] of [['permission','확인','default'],['plan','확인','default'],['plan','전체 권한으로 승인','full'],['question','2번','default']] as const) it(`열린 ${kind} 카드의 번호에만 ${phrase}로 답한다`,async()=>{
  const mic=microphone();await voiceSettings()
  const pending: Pending={id:'ask-7',kind,action:'theora',target:'C-2',tool:'workspace_archive',summary:'대상 확인',rule:null,...kind==='question'?{questions:[{header:'선택',question:'어느 쪽?',options:[{label:'첫 안',description:''},{label:'둘째 안',description:''}]}]}:{}}
  const path=conversation({pending,status:'asking'})
  const answers:unknown[]=[]
  reply('/api/conversations/spring/asks/ask-7',(r:RequestInit)=>{answers.push(JSON.parse(String(r.body)));return Response.json({ok:true})})
  await open(path);await startVoice()
  await utter(mic,phrase)
  await vi.waitFor(()=>expect(answers).toHaveLength(1))
  expect(answers[0]).toEqual(kind==='question'?{decision:'answer',answers:{'어느 쪽?':['둘째 안']}}:kind==='plan'?{decision:'approve',mode}:{decision:'allow_once'})
  ;(await button('음성 모드 종료')).click()
})

it('모호한 승인 요청은 제출하지 않고 취소와 자유 답변만 명확히 전달한다',async()=>{
  const mic=microphone();await voiceSettings()
  const pending:Pending={id:'ask-old',kind:'permission',action:'theora',target:'T-1',tool:'task_finish',summary:'반영',rule:null}
  const path=conversation({pending,status:'asking'})
  let view:View=await(await fetch('/api/conversations/spring',{})).json()
  reply('/api/conversations/spring',()=>Response.json(view))
  const answers:unknown[]=[]
  reply('/api/conversations/spring/asks/ask-new',(r:RequestInit)=>{answers.push(JSON.parse(String(r.body)));return Response.json({ok:true})})
  await open(path);await startVoice()
  await utter(mic,'다른 프로젝트는 어때')
  await element('.voice-bar','열린 확인 카드')
  expect(answers).toHaveLength(0)
  view={...view,pending:{...pending,id:'ask-new'}}
  await utter(mic,'취소')
  await vi.waitFor(()=>expect(answers).toEqual([{decision:'deny'}]))
  await vi.waitFor(()=>expect(told()).toBeNull())
  view={...view,pending:{...pending,id:'ask-new',kind:'question',questions:[{header:'질문',question:'할 일은?',options:[]}]}}
  await utter(mic,'문서를 정리해 줘')
  await vi.waitFor(()=>expect(answers[1]).toEqual({decision:'answer',answers:{'할 일은?':['문서를 정리해 줘']}}))
},10000)

for(const width of [1440,390]) it(`호출어 대기와 추가, 로컬 종료는 대화와 별도로 동작한다 (${width})`,async()=>{
  setWidth(width)
  const mic=microphone(), settings=await voiceSettings()
  await open(conversation())
  ;(await button('음성 바 열기')).click()
  ;(await button('호출어 대기')).click()
  await element('.voice-bar','호출어 대기')
  await vi.waitFor(()=>expect(told()).toBeNull())
  await utter(mic,'써라야')
  await element('.voice-bar-notice','들린 말: 써라야')
  ;(await button('호출어에 추가')).click()
  await vi.waitFor(()=>expect(settings.voice.wake_word).toContain('써라야'))
  await vi.waitFor(()=>expect(told()).toBeNull())
  await utter(mic,'테오라, 음성 모드 켜 줘')
  await vi.waitFor(()=>expect(mic.spoken.at(-1)?.text).toBe('네, 말씀하세요.'))
  mic.spoken.at(-1)?.onend?.()
  await element('.voice-bar','듣는 중')
  expect((await button('호출어 대기')).getAttribute('aria-checked')).toBe('false')
  await utter(mic,'잠시 멈춰')
  await vi.waitFor(()=>expect(mic.spoken.at(-1)?.text).toBe('음성 모드를 멈춥니다.'))
  mic.spoken.at(-1)?.onend?.()
  await vi.waitFor(()=>expect(mic.track.stop).toHaveBeenCalled())
},10000)

it('호출어로 불러 답을 들은 뒤에도 호출어 대기가 켜져 있고 부르지 않은 말은 보내지 않는다',async()=>{
  const mic=microphone();await voiceSettings()
  const path=conversation()
  let view:View=await(await fetch('/api/conversations/spring',{})).json()
  reply('/api/conversations/spring',()=>Response.json(view))
  const sent:string[]=[]
  reply('/api/conversations/spring/messages',(r:RequestInit)=>{sent.push(JSON.parse(String(r.body)).text);return Response.json({ok:true})})
  const answer=(text:string)=>{
    view={...view,items:[...view.items,{id:100+view.items.length,kind:'assistant',text,recorded_at:new Date().toISOString()}]}
    sendEvent('status',{conversation:'spring'})
  }
  const waiting=async()=>{
    await element('.voice-bar .voice-status','호출어 대기')
    expect((await button('호출어 대기')).getAttribute('aria-checked')).toBe('true')
  }
  await open(path)
  ;(await button('음성 바 열기')).click()
  ;(await button('호출어 대기')).click()
  await waiting()
  for(const round of [1,2]) {
    await utter(mic,'테오라, 상태 알려 줘')
    await vi.waitFor(()=>expect(sent).toHaveLength(round))
    await waiting()
    answer(`답 ${round}`)
    await vi.waitFor(()=>expect(mic.spoken.at(-1)?.text).toBe(`답 ${round}`))
    mic.spoken.at(-1)?.onend?.()
    await waiting()
  }
  await utter(mic,'옆 사람과 하는 말')
  await element('.voice-bar','들린 말: 옆 사람과 하는 말')
  answer('글로 물은 답')
  await vi.waitFor(()=>expect(mic.spoken.at(-1)?.text).toBe('글로 물은 답'))
  mic.spoken.at(-1)?.onend?.()
  await waiting()
  const call=async()=>{
    const before=mic.spoken.length
    await utter(mic,'테오라')
    await vi.waitFor(()=>expect(mic.spoken.slice(before).map(s=>s.text)).toEqual(['네, 말씀하세요.']))
    mic.spoken.at(-1)?.onend?.()
    await element('.voice-bar .voice-status','듣는 중')
    expect((await button('호출어 대기')).getAttribute('aria-checked')).toBe('true')
  }
  await call()
  await utter(mic,'이름 없이 이어 한 말')
  await vi.waitFor(()=>expect(sent.at(-1)).toBe('이름 없이 이어 한 말'))
  await waiting()
  await call()
  await vi.waitFor(waiting,{timeout:12000})
  await utter(mic,'늦게 들린 말')
  await element('.voice-bar','들린 말: 늦게 들린 말')
  expect(sent).toEqual(['상태 알려 줘','상태 알려 줘','이름 없이 이어 한 말'])
  ;(await button('음성 모드 종료')).click()
  await vi.waitFor(()=>expect(told()).toBeNull())
},40000)

for(const [code,name,labels,calls,standby,saved] of [
  ['en','Theora',{bar:'Open voice bar',wait:'Waiting for wake word',listen:'Listening'},['Theora, show the status'],'standby',''],
  ['ja','テオラ',{bar:'音声バーを開く',wait:'呼びかけ待ち',listen:'聞いています'},['テオラ、状態を教えて','テオラさん状態を教えて','テオラファイルを開いてください。'],'待機モード',''],
  ['ja','테오라, 써라야',{bar:'音声バーを開く',wait:'呼びかけ待ち',listen:'聞いています'},['テオラ、状態を教えて'],'待機モードにして','테오라, 써라야'],
  ['zh','Theora',{bar:'打开语音栏',wait:'等待唤醒词',listen:'正在聆听'},['Theora，显示状态','Theora显示状态'],'待机模式',''],
] as const) it(`${code} 화면은 호출어 ${name}를 보이고 그 말로 부르면 듣는다`,async()=>{
  screenLanguage(code)
  const mic=microphone(), settings=await voiceSettings(false)
  settings.voice.wake_word=saved
  const sent:string[]=[]
  reply('/api/conversations/spring/messages',(r:RequestInit)=>{sent.push(JSON.parse(String(r.body)).text);return Response.json({ok:true})})
  await open(conversation())
  ;(await button(labels.bar)).click()
  expect((await element('.voice-wake-switch small')).textContent).toBe(`“${name}”`)
  ;(await button(labels.wait)).click()
  await element('.voice-bar .voice-status',labels.wait)
  await utter(mic,code==='zh'?'Theora的文档':code==='ja'?'テオラマの作り方':'Theorall is a word')
  await element('.voice-bar .voice-add-wake')
  for(const [i,call] of calls.entries()) {
    await utter(mic,call)
    await vi.waitFor(()=>expect(sent).toHaveLength(i+1))
    await element('.voice-bar .voice-status',labels.wait)
  }
  // Continuous listening returns to standby by voice in every language.
  ;(await element('.voice-bar .voice-power')).click()
  ;(await element('.voice-bar .voice-power:not(.on)')).click()
  await element('.voice-bar .voice-status',labels.listen)
  await utter(mic,standby)
  await element('.voice-bar .voice-status',labels.wait)
  expect(new Set(sent)).toEqual(new Set([{en:'show the status',ja:'状態を教えて',zh:'显示状态'}[code], ...code==='ja' && !saved ? ['ファイルを開いてください'] : []]))
  if(saved) return
  await open('/settings/alerts')
  const field=await element('[data-setting="wake"] input[placeholder="'+name+'"]')
  expect(field.closest('.s-row')!.textContent).not.toMatch(/[가-힣]/)
},15000)

for(const [code,listening,answers] of [
  ['ko','듣는 중',[
    ['permission','아니요.',{decision:'deny'}],
  ]],
  ['ja','聞いています',[
    ['permission','承認します。',{decision:'allow_once'}],['permission','はい、許可してください。',{decision:'allow_once'}],['permission','キャンセル',{decision:'deny'}],
    ['permission','確認してください'],['permission','承認しないで状態を教えて'],
    ['plan','確認',{decision:'approve',mode:'default'}],['plan','フルアクセスで承認',{decision:'approve',mode:'full'}],['plan','いいえ',{decision:'deny'}],
    ['question','２番目',{decision:'answer',answers:{'?':['いいえ']}}],['question','いいえ。',{decision:'answer',answers:{'?':['いいえ']}}],['question','取り消し',{decision:'deny'}],
    ['free','いいえ',{decision:'answer',answers:{'?':['いいえ']}}],
  ]],
  ['zh','正在聆听',[
    ['permission','批准。',{decision:'allow_once'}],['permission','確認',{decision:'allow_once'}],['permission','不允许',{decision:'deny'}],
    ['permission','不是很确定'],
    ['plan','好的',{decision:'approve',mode:'default'}],['plan','以自动模式批准',{decision:'approve',mode:'auto'}],['plan','取消',{decision:'deny'}],
    ['question','第二个',{decision:'answer',answers:{'?':['いいえ']}}],
  ]],
] as [string,string,[string,string,object?][]][]) it(`${code} 음성으로 카드를 승인하거나 거절하고 모호한 말은 보내지 않는다`,async()=>{
  screenLanguage(code)
  const mic=microphone();await voiceSettings(false)
  const path=conversation({status:'asking'})
  const base:View=await(await fetch('/api/conversations/spring',{})).json()
  let view=base
  reply('/api/conversations/spring',()=>Response.json(view))
  const posted:unknown[]=[]
  reply('/api/conversations/spring/asks/ask',(r:RequestInit)=>{posted.push(JSON.parse(String(r.body)));return Response.json({ok:true})})
  await open(path);await startVoice(listening)
  for(const [kind,phrase,want] of answers) {
    const asked=kind==='question'||kind==='free'
    view={...base,pending:{id:'ask',kind:asked?'question':kind,action:'theora',target:'T-1',tool:'task_finish',summary:'',rule:null,
      ...asked?{questions:[{header:'',question:'?',options:kind==='free'?[]:[{label:'はい',description:''},{label:'いいえ',description:''}]}]}:{}} as Pending}
    posted.length=0
    await utter(mic,phrase)
    if(want) await vi.waitFor(()=>expect(posted,phrase).toEqual([want]))
    else {await element('.voice-bar-snippet',code==='ja'?'未回答の確認カード':'待处理的确认卡片');expect(posted,phrase).toHaveLength(0)}
    await element('.voice-bar',listening)
  }
},30000)

it('음성 바의 임시 승인은 보내지 않으며 최종 WAV에는 앞 400밀리초를 유지한다',async()=>{
  microphone();await voiceSettings()
  reply('/api/voice/ready',{ok:true,preview:true})
  reply('/api/voice/engine',{mode:'managed'})
  const answers=vi.fn((_r:RequestInit)=>Response.json({ok:true}))
  reply('/api/conversations/spring/asks/ask',answers)
  vi.stubGlobal('WebSocket',class {
    static OPEN=1
    readyState=1
    onmessage?: (event:{data:string})=>void
    send(){queueMicrotask(()=>this.onmessage?.({data:'승인'}))}
    close(){}
  })
  let clock=0
  const processor={onaudioprocess:undefined as undefined|((e:{inputBuffer:{getChannelData:()=>Float32Array}})=>void),connect(){},disconnect(){}}
  vi.stubGlobal('AudioContext',class{sampleRate=48000;destination={};get currentTime(){return clock};resume(){return Promise.resolve()};close(){return Promise.resolve()};createMediaStreamSource(){return{connect(){}}};createScriptProcessor(){return processor};createGain(){return{gain:{value:1},connect(){},disconnect(){}}}})
  let upload:File|undefined
  reply('/api/voice/transcribe',(r:RequestInit)=>{upload=(r.body as FormData).get('audio') as File;return Response.json({text:'취소'})})
  const pending:Pending={id:'ask',kind:'permission',action:'theora',target:'T-1',tool:'task_finish',summary:'반영',rule:null}
  await open(conversation({status:'asking',pending}));await startVoice()
  await vi.waitFor(()=>expect(processor.onaudioprocess).toBeDefined())
  const frames=(count:number,value:number)=>{for(let i=0;i<count;i++){clock+=.05;processor.onaudioprocess!({inputBuffer:{getChannelData:()=>new Float32Array(2400).fill(value)}})}}
  frames(12,.01);frames(8,.1)
  await element('.voice-bar-snippet','승인')
  expect(answers).not.toHaveBeenCalled()
  frames(12,0)
  await vi.waitFor(()=>expect(answers).toHaveBeenCalledTimes(1))
  expect(JSON.parse(String(answers.mock.calls[0][0].body))).toEqual({decision:'deny'})
  expect(upload?.name).toBe('voice.wav')
  const data=new DataView(await upload!.arrayBuffer())
  expect(data.getUint32(24,true)).toBe(16000);expect(data.getUint16(34,true)).toBe(16)
  expect(data.getInt16(44,true)).toBeGreaterThan(300);expect(data.getInt16(44+6399*2,true)).toBeLessThan(400);expect(data.getInt16(44+6400*2,true)).toBeGreaterThan(3000)
})

it('변환 중 교체된 카드를 승인하지 않고 화면에서 다시 확인하게 한다',async()=>{
  const mic=microphone();await voiceSettings()
  const old:Pending={id:'old',kind:'permission',action:'theora',target:'T-1',tool:'task_finish',summary:'첫 확인',rule:null}
  const path=conversation({pending:old,status:'asking'})
  let view:View=await(await fetch('/api/conversations/spring',{})).json()
  reply('/api/conversations/spring',()=>Response.json(view))
  const calls:unknown[]=[]
  for(const id of ['old','new']) reply('/api/conversations/spring/asks/'+id,(r:RequestInit)=>{calls.push(r);return Response.json({ok:true})})
  reply('/api/voice/transcribe',()=>{view={...view,pending:{...old,id:'new',summary:'다른 확인'}};return Response.json({text:'확인'})})
  await open(path);await startVoice()
  mic.energy(.1);await new Promise(resolve=>setTimeout(resolve,600));mic.energy(0)
  await element('.voice-bar','확인 카드가 바뀌었습니다')
  expect(calls).toHaveLength(0)
})

it('음성을 끈 동안의 답과 지난 기록은 다시 읽지 않으며 낭독 설정을 지킨다',async()=>{
  const mic=microphone(), settings=await voiceSettings()
  const path=conversation()
  let view:View=await(await fetch('/api/conversations/spring',{})).json()
  reply('/api/conversations/spring',()=>Response.json(view))
  await open(path);await startVoice()
  window.dispatchEvent(new Event('theora-voice-toggle'))
  view={...view,items:[{id:1,kind:'assistant',text:'꺼진 동안의 답',recorded_at:new Date().toISOString()}]}
  await startVoice()
  await new Promise(resolve=>setTimeout(resolve,50))
  expect(mic.spoken).toHaveLength(0)
  settings.voice.speak_reply=false
  sendEvent('settings',{})
  await new Promise(resolve=>setTimeout(resolve,50))
  view={...view,items:[...view.items,{id:2,kind:'assistant',text:'새 답',recorded_at:new Date().toISOString()}]}
  sendEvent('status',{conversation:'spring'})
  await element('.chat','새 답')
  expect(mic.spoken).toHaveLength(0)
})

it('다른 대화를 보는 동안 끝난 답과 소리를 변환하는 동안 끝난 답도 읽고, 읽지 못하면 이유를 보인다',async()=>{
  const mic=microphone();await voiceSettings()
  const path=conversation()
  let view:View=await(await fetch('/api/conversations/spring',{})).json()
  conversation({id:'C-2',title:'다른 대화',items:[{id:50,kind:'assistant',text:'전에 끝난 답',recorded_at:new Date().toISOString()}]})
  let reads=0
  reply('/api/conversations/spring',()=>{reads++;return Response.json(view)})
  const answer=(id:number,text:string)=>{
    view={...view,items:[...view.items,{id,kind:'assistant',text,recorded_at:new Date().toISOString()}]}
    sendEvent('status',{conversation:'spring'})
  }
  const go=async(title:string)=>{
    if(document.querySelector('.side-wrap')?.hasAttribute('inert')) (await button('옆 막대 열기')).click()
    ;(await element('.side .conv .srow',title)).click()
    await element('.side .srow[aria-current="page"]',title)
  }
  const heard=async(text:string)=>{
    await vi.waitFor(()=>expect(mic.spoken.at(-1)?.text).toBe(text))
    mic.spoken.at(-1)?.onend?.()
    await element('.voice-bar .voice-status','듣는 중')
  }
  await open(path)
  const before=reads
  await startVoice()
  await vi.waitFor(()=>expect(reads).toBeGreaterThan(before))
  await go('다른 대화')
  await element('.chat','전에 끝난 답')
  answer(101,'자리를 비운 동안의 답')
  await new Promise(resolve=>setTimeout(resolve,50))
  expect(mic.spoken).toHaveLength(0)
  await go(view.title)
  await heard('자리를 비운 동안의 답')
  let transcribed:((response:Response)=>void)|undefined
  reply('/api/voice/transcribe',()=>new Promise<Response>(resolve=>{transcribed=resolve}))
  mic.energy(.1);await new Promise(resolve=>setTimeout(resolve,600));mic.energy(0)
  await vi.waitFor(()=>expect(transcribed).toBeDefined())
  answer(102,'변환하는 동안의 답')
  await element('.chat','변환하는 동안의 답')
  await new Promise(resolve=>setTimeout(resolve,50))
  expect(mic.spoken).toHaveLength(1)
  transcribed!(Response.json({text:''}))
  await heard('변환하는 동안의 답')
  answer(103,'막힌 답')
  await vi.waitFor(()=>expect(mic.spoken.at(-1)?.text).toBe('막힌 답'))
  ;(mic.spoken.at(-1) as {onerror?:(event:{error:string})=>void}).onerror?.({error:'not-allowed'})
  await element('.voice-bar [role="alert"]','브라우저가 소리를 막아')
  await element('.voice-bar .voice-status','듣는 중')
},15000)

it('다른 대화의 확인 요청은 호출어 대기 중에도, 답을 읽는 중에 와도 소리로 알린다',async()=>{
  const mic=microphone(), settings=await voiceSettings()
  Object.assign(settings.voice,{announce_alert:true})
  const path=conversation()
  let view:View=await(await fetch('/api/conversations/spring',{})).json()
  reply('/api/conversations/spring',()=>Response.json(view))
  await open(path)
  ;(await button('음성 바 열기')).click()
  ;(await button('호출어 대기')).click()
  await element('.voice-bar .voice-status','호출어 대기')
  const ask=(id:string)=>sendEvent('attention',{items:{[id]:{state:'wait',ask:'ask-'+id,since:new Date().toISOString()}},whole:false})
  ask('C-5')
  await vi.waitFor(()=>expect(mic.spoken.at(-1)?.text).toContain('C-5'))
  mic.spoken.at(-1)?.onend?.()
  await element('.voice-bar .voice-status','호출어 대기')
  view={...view,items:[...view.items,{id:101,kind:'assistant',text:'읽는 중인 답',recorded_at:new Date().toISOString()}]}
  sendEvent('status',{conversation:'spring'})
  await vi.waitFor(()=>expect(mic.spoken.at(-1)?.text).toBe('읽는 중인 답'))
  ask('C-6')
  await new Promise(resolve=>setTimeout(resolve,50))
  expect(mic.spoken.at(-1)?.text).toBe('읽는 중인 답')
  mic.spoken.at(-1)?.onend?.()
  await vi.waitFor(()=>expect(mic.spoken.at(-1)?.text).toContain('C-6'))
})

it('폰의 음성 막대는 화면에 관한 안내를 잠시만 보이고 한 줄로 돌아온다',async()=>{
  setWidth(390)
  vi.useFakeTimers({shouldAdvanceTime:true})
  onTestFinished(()=>{vi.useRealTimers()})
  const mic=microphone();await voiceSettings()
  mic.wake.mockRejectedValueOnce(new Error('low power'))
  await open(conversation());await startVoice()
  await element('.voice-bar-notice','화면을 켜 두세요')
  await vi.advanceTimersByTimeAsync(8000)
  await vi.waitFor(()=>expect(told()).toBeNull()) // It is drawn after the timer.
  const hidden=vi.spyOn(document,'hidden','get').mockReturnValue(true)
  document.dispatchEvent(new Event('visibilitychange'))
  hidden.mockReturnValue(false)
  document.dispatchEvent(new Event('visibilitychange'))
  await element('.voice-bar-notice','듣기를 멈췄습니다')
  await vi.advanceTimersByTimeAsync(8000)
  await vi.waitFor(()=>expect(told()).toBeNull()) // It is drawn after the timer.
  expect(mic.track.enabled).toBe(true)
})

it('막대는 현황과 넓은 패널에서도 열리고 닫히며 모델 선택기를 따로 두지 않는다',async()=>{
  await voiceSettings()
  const path=conversation()
  reply('/api/conversations/spring/agents',{tasks:[],background:[]})
  await open(path+'/panel/agents')
  ;(await button('음성 바 열기')).click()
  await element('.voice-bar')
  expect(document.querySelector('.voice-bar .models')).toBeNull()
  document.dispatchEvent(new KeyboardEvent('keydown',{key:'J',code:'KeyJ',altKey:true,bubbles:true,cancelable:true}))
  await vi.waitFor(()=>expect(document.querySelector('.frame')?.classList.contains('big')).toBe(true))
  expect(document.querySelector('.voice-bar')).not.toBeNull()
  if(document.querySelector('.side-wrap')?.hasAttribute('inert')) (await button('옆 막대 열기')).click()
  ;(await element('.side .srow','현황')).click()
  await element('.overview')
  expect(document.querySelector('.voice-bar')).not.toBeNull()
  ;(await element('.voice-bar button[aria-label="끝내기"]')).click()
  await vi.waitFor(()=>expect(document.querySelector('.voice-bar')).toBeNull())
})

it('새 대화의 기본 모델이 없으면 음성 막대에 이유를 보인다',async()=>{
  const mic=microphone();await voiceSettings()
  await open('/')
  await startVoice()
  await utter(mic,'새 대화를 시작해 줘')
  await element('.voice-bar [role="alert"]','대화 모델을 고르세요')
})

for (const when of ['capture','turn','reply'] as const) it(`음성 ${when} 조회는 보관한 대화를 되살리지 않는다`, async () => {
  const mic=microphone();await voiceSettings()
  const pending:Pending={id:'permission-before-archive',kind:'permission',action:'theora',target:'T-1',tool:'task_finish',summary:'반영 확인',rule:null}
  const path=conversation(when==='reply'?{}:{pending,status:'asking'})
  const view:View=await(await fetch('/api/conversations/spring',{})).json()
  let archived=false, restored=0, refreshReads=0, archivedReads=0
  reply('/api/conversations/spring', (_:RequestInit,url:URL)=>{
    if(url.searchParams.get('refresh')==='1') refreshReads++
    if(archived) {
      archivedReads++
      if(url.searchParams.get('refresh')==='1') return Response.json({error:'보관 중인 대화입니다'}, {status:409})
      restored++;archived=false
    }
    return Response.json(view)
  })
  const posted:unknown[]=[]
  for(const suffix of ['/messages','/asks/'+pending.id]) reply('/api/conversations/spring'+suffix,(r:RequestInit)=>{posted.push(JSON.parse(String(r.body)));return Response.json({ok:true})})
  await open(path)
  const before=refreshReads
  await startVoice()
  await vi.waitFor(()=>expect(refreshReads).toBeGreaterThan(before))
  if(when==='reply') {
    archived=true
    sendEvent('status',{conversation:'spring'})
  } else {
    if(when==='capture') archived=true
    reply('/api/voice/transcribe',()=>{if(when==='turn') archived=true;return Response.json({text:'확인'})})
    mic.energy(.1);await new Promise(resolve=>setTimeout(resolve,600));mic.energy(0)
  }
  await vi.waitFor(()=>expect(archivedReads).toBeGreaterThan(0))
  await element('.voice-bar [role="alert"]','보관 중인 대화입니다')
  expect(archived).toBe(true)
  expect(restored).toBe(0)
  expect(posted).toHaveLength(0)
  expect(mic.spoken).toHaveLength(0)
})

for(const card of [false,true]) it(`최신 대화 조회를 기다리는 동안 다른 대화로 옮기면 이전 ${card?'카드':'대화'}에 보내지 않는다`,async()=>{
  const mic=microphone();await voiceSettings()
  const pending:Pending={id:'old-card',kind:'permission',action:'theora',target:'T-1',tool:'task_finish',summary:'이전 대화의 확인',rule:null}
  const path=conversation(card?{pending,status:'asking'}:{})
  const original:View=await(await fetch('/api/conversations/spring',{})).json()
  conversation({id:'C-2',title:'다른 대화'})
  let hold=false, release:((response:Response)=>void)|undefined
  reply('/api/conversations/spring', (_:RequestInit,url:URL)=>{
    if(hold && url.searchParams.get('refresh')==='1') return new Promise<Response>(resolve=>{release=resolve})
    return Response.json(original)
  })
  const posted:unknown[]=[]
  for(const id of ['spring','C-2']) for(const suffix of ['/messages','/asks/old-card']) reply('/api/conversations/'+id+suffix,(r:RequestInit)=>{posted.push(JSON.parse(String(r.body)));return Response.json({ok:true})})
  reply('/api/voice/transcribe',()=>{hold=true;return Response.json({text:card?'확인':'이전 대화에 전달할 말'})})
  await open(path);await startVoice()
  mic.energy(.1);await new Promise(resolve=>setTimeout(resolve,600));mic.energy(0)
  await vi.waitFor(()=>expect(release).toBeDefined())
  if(document.querySelector('.side-wrap')?.hasAttribute('inert')) (await button('옆 막대 열기')).click()
  ;(await element('.side .conv .srow','다른 대화')).click()
  await element('.side .srow[aria-current="page"]','다른 대화')
  hold=false;release!(Response.json(original))
  await element('.voice-bar','대화가 바뀌었습니다. 다시 말씀해 주세요.')
  expect(location.pathname).toBe('/c/C-2')
  expect(posted).toHaveLength(0)
})

for(const overview of [false,true]) it(`음성 새 대화는 ${overview?'현황의 기본값':'화면에 저장된 초안의 프로젝트와 계획 모드'}를 따른다`,async()=>{
  const mic=microphone();await voiceSettings(false)
  const draftModel={provider:'openai',model:'draft-model',effort:'high'}, defaultModel={provider:'openai',model:'default-model',effort:'low'}
  reply('/api/projects',[{repo:'/orchard',name:'Orchard'},{repo:'/saved-project',name:'저장 프로젝트'}])
  reply('/api/unsent',[{id:7,text:'저장한 초안',attached:0,project:'/saved-project'}])
  const kept={input:{id:7,text:'저장한 초안',files:[],comments:[]},stash:[],start:{project:'/saved-project',task:'',mode:'auto',planning:true,model:draftModel}}
  reply('/api/drafts',()=>Response.json(kept))
  reply('/api/conversations/defaults',{mode:'default',model:defaultModel})
  reply('/api/models/used',{models:[draftModel,defaultModel].map(m=>({...m,used:true,context_window:100000,efforts:['low','high']})),effort_candidates:['low','high'],problems:{}})
  const created:unknown[]=[]
  reply('/api/conversations',(r:RequestInit)=>{
    if(r.method==='POST'){created.push(JSON.parse(String(r.body)));conversation({id:'C-9'});return Response.json({id:'C-9'})}
    return Response.json([])
  })
  await open('/new/7')
  await vi.waitFor(()=>expect((document.querySelector('.cbox textarea') as HTMLTextAreaElement)?.value).toBe('저장한 초안'))
  if(overview){
    if(document.querySelector('.side-wrap')?.hasAttribute('inert')) (await button('옆 막대 열기')).click()
    ;(await element('.side .srow','현황')).click()
    await element('.overview')
  }
  await startVoice()
  await utter(mic,'음성으로 새 대화')
  await vi.waitFor(()=>expect(created).toHaveLength(1))
  expect(created[0]).toMatchObject(overview?{project:'/orchard',mode:'default',model:defaultModel}:{project:'/saved-project',mode:'auto',planning:true,model:draftModel})
  if(overview) expect((created[0] as {planning?:boolean}).planning).not.toBe(true)
  await vi.waitFor(()=>expect(location.pathname).toBe('/c/C-9'))
})
