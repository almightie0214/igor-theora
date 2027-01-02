import { expect, it, vi } from 'vitest'
import { button, conversation, element, open, reply, select, setWidth, write } from './console_fixture'
import type { VoiceEngine } from './voiceEngine'

function engine(overrides: Partial<VoiceEngine> = {}): VoiceEngine {
  return {supported:true,effective_language:'ko',installed:false,previous:false,size_bytes:153e6,disk_bytes:0,language_mismatch:false,running:false,starting:false,last_error:'',installing:false,stage:'',downloaded_bytes:0,total_bytes:0,error:'',mode:'none',...overrides}
}
it('자동 설치는 TinyASR 네 언어의 진행 상황을 보여 주고 외부 서버와 전환한다',async()=>{
  let status=engine(), saved: Record<string,unknown>={}
  const settings=await(await fetch('/api/settings/console',{})).json()
  reply('/api/settings/console',(r:RequestInit)=>{if(r.method==='PUT'){saved=JSON.parse(String(r.body)).voice;settings.voice=saved;status={...status,mode:saved.source==='custom'?'custom':'managed'}}return Response.json(settings)})
  reply('/api/voice/engine',()=>Response.json(status))
  const installs:unknown[]=[]
  reply('/api/voice/engine/install',(r:RequestInit)=>{installs.push(JSON.parse(String(r.body)));status={...status,installing:true,stage:'model',downloaded_bytes:70e6,total_bytes:153e6};return Response.json(status)})
  await open('/settings/alerts')
  ;(await element('[data-page="speech"]','아직 설치하지 않았습니다')).click()
  await element('[data-setting="speechModel"]','TinyASR · 약 153 MB')
  expect(document.querySelector('[data-setting="speechModel"] select')).toBeNull()
  ;(await button('자동 설치')).click()
  await element('[data-setting="engine"]','음성 인식 모델 내려받는 중 · 70 / 153 MB')
  expect(installs).toEqual([{}])
  expect((document.querySelector('[data-setting="engine"] progress') as HTMLProgressElement).value).toBe(70e6)
  status={...status,installing:false,installed:true,mode:'managed',disk_bytes:180e6}
  await element('[data-setting="engine"]','설치됨 · 음성 시작 시 자동 실행')
  ;(await button('외부 서버')).click()
  const address=await element('[data-setting="speechUrl"] input') as HTMLInputElement
  expect(document.querySelector('[data-setting="engine"]')).toBeNull()
  write(address,'https://speech.example.com')
  address.blur()
  await vi.waitFor(()=>expect(saved).toMatchObject({source:'custom',url:'https://speech.example.com'}))
  ;(await button('이 PC')).click()
  await element('[data-setting="engine"]','설치됨')
  // The address stays for the next time it is chosen.
  await vi.waitFor(()=>expect(saved).toMatchObject({source:'managed',url:'https://speech.example.com'}))
})

it('옛 설치를 바꾸기 전에는 삭제 안내를 보이고 언어는 설치 없이 고른다',async()=>{
  let status=engine({previous:true, disk_bytes:1600e6})
  const settings=await(await fetch('/api/settings/console',{})).json()
  reply('/api/settings/console',(r:RequestInit)=>{if(r.method==='PUT'){settings.voice=JSON.parse(String(r.body)).voice;status={...status,effective_language:settings.voice.language}}return Response.json(settings)})
  reply('/api/voice/engine',()=>Response.json(status))
  await open('/settings/alerts/speech')
  await button('TinyASR로 바꾸기')
  expect(document.body.textContent).toContain('이전 음성 인식 프로그램과 모델을 삭제합니다')
  ;(await button('뒤로')).click()
  const languages=await element('[data-setting="voiceLanguage"] select') as HTMLSelectElement
  expect([...languages.options].map(o=>o.value)).toEqual(['','auto','ko','en','ja','zh','zh-Hant'])
  select(languages,'zh-Hant')
  await vi.waitFor(()=>expect(settings.voice.language).toBe('zh-Hant'))
})

it('받아쓰기는 말하는 동안 임시 글을 바꿔 보이고 녹음이 끝나면 원래 글에 최종 결과만 한 번 붙인다',async()=>{
  let socket!: Live
  class Live {
    static OPEN=1
    readyState=1
    onmessage?: (event:{data:string})=>void
    sent:Uint8Array[]=[]
    constructor(public url:string){socket=this}
    send(data:Uint8Array){this.sent.push(data)}
    close=vi.fn()
  }
  vi.stubGlobal('WebSocket',Live)
  let ready: (value:Response)=>void=()=>{}
  reply('/api/voice/ready',()=>new Promise<Response>(resolve=>{ready=resolve}))
  const stop=vi.fn(), getUserMedia=vi.fn().mockResolvedValue({getTracks:()=>[{stop}],getAudioTracks:()=>[{addEventListener(){}}]})
  vi.stubGlobal('navigator',new Proxy(navigator,{get:(target,key)=>key==='mediaDevices'?{getUserMedia}:Reflect.get(target,key)}))
  const processor={onaudioprocess:undefined as undefined|((e:{inputBuffer:{getChannelData:()=>Float32Array}})=>void),connect(){},disconnect(){}}
  vi.stubGlobal('AudioContext',class {sampleRate=48000;destination={};resume(){return Promise.resolve()};close(){return Promise.resolve()};createMediaStreamSource(){return{connect(){}}};createScriptProcessor(){return processor};createGain(){return{gain:{value:1},connect(){},disconnect(){}}}})
  let upload:File|undefined
  reply('/api/voice/transcribe',(r:RequestInit)=>{upload=(r.body as FormData).get('audio') as File;return Response.json({text:'자동 설치 후 받아쓰기'})})
  await open(conversation())
  const field=await element('.cbox textarea') as HTMLTextAreaElement
  write(field,'기존 글')
  ;(await button('받아쓰기')).click()
  await button('음성 엔진 시작 중…')
  expect(getUserMedia).not.toHaveBeenCalled()
  ready(Response.json({ok:true,preview:true}))
  await button('받아쓰기 끝내기')
  const feed=()=>processor.onaudioprocess!({inputBuffer:{getChannelData:()=>new Float32Array(9600).fill(.2)}})
  feed()
  expect(socket.url).toMatch(/\/api\/voice\/preview$/)
  expect(socket.sent[0].byteLength).toBe(6400)
  socket.onmessage!({data:'자동 설정'})
  await element('.cbox output','자동 설정')
  feed()
  socket.onmessage!({data:'자동 설치 후'})
  expect((await element('.cbox output','자동 설치 후')).textContent).toBe('자동 설치 후')
  expect(field.value).toBe('기존 글')
  expect(upload).toBeUndefined()
  write(field,'고친 글')
  ;(await button('받아쓰기 끝내기')).click()
  await vi.waitFor(()=>expect(field.value).toBe('고친 글 자동 설치 후 받아쓰기'))
  expect(socket.close).toHaveBeenCalledOnce()
  socket.onmessage!({data:'늦은 답'})
  expect(document.querySelector('.cbox output')).toBeNull()
  expect(upload?.name).toBe('voice.wav')
  const data=new DataView(await upload!.arrayBuffer())
  expect(data.getUint32(24,true)).toBe(16000);expect(data.getUint16(22,true)).toBe(1);expect(data.getUint16(34,true)).toBe(16)
  expect(stop).toHaveBeenCalled()
})

for(const width of [1440,390]) it(`음성 모드는 엔진 준비 실패를 마이크를 열기 전에 알려 준다 (${width})`,async()=>{
  setWidth(width)
  reply('/api/voice/engine',engine({installed:true,mode:'managed'}))
  const getUserMedia=vi.fn()
  vi.stubGlobal('navigator',new Proxy(navigator,{get:(target,key)=>key==='mediaDevices'?{getUserMedia}:Reflect.get(target,key)}))
  let finish: (value:Response)=>void=()=>{}
  reply('/api/voice/ready',()=>new Promise<Response>(resolve=>{finish=resolve}))
  await open(conversation())
  ;(await button('음성 바 열기')).click()
  // A phone keeps the bar to one line and tells the rest under it.
  await element('.voice-bar')
  expect(document.querySelector('.voice-bar-notice')).toBeNull()
  ;(await button('음성 모드 시작')).click()
  await element(width<760?'.voice-bar-notice':'.voice-status','음성 엔진 시작 중…')
  expect(document.querySelector('.voice-bar-notice')===null).toBe(width>=760)
  expect(getUserMedia).not.toHaveBeenCalled()
  finish(Response.json({error:'음성 서버를 시작하지 못했습니다'}, {status:502}))
  await element('.voice-bar-notice [role=alert]','음성 서버를 시작하지 못했습니다')
  expect(getUserMedia).not.toHaveBeenCalled()
  expect((await button('음성 모드 시작')).getAttribute('aria-pressed')).toBe('false')
})
