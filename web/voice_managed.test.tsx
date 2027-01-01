import { expect, it, vi } from 'vitest'
import { button, conversation, element, open, reply, select, setWidth, write } from './console_fixture'
import type { VoiceEngine } from './voiceEngine'

function engine(overrides: Partial<VoiceEngine> = {}): VoiceEngine {
  return {supported:true,has_cuda:false,gpu_name:'',vram_mb:0,effective_language:'ko',recommended_model:'large-v3-turbo-q5_0',models:[{id:'small.en',size_mb:488,english_only:true,downloaded:false},{id:'large-v3-turbo-q5_0',size_mb:574,english_only:false,downloaded:false}],installed:false,accelerator:'cpu',model:'',disk_bytes:0,language_mismatch:false,running:false,starting:false,port:0,last_error:'',installing:false,stage:'',downloaded_bytes:0,total_bytes:0,error:'',mode:'none',...overrides}
}
it('자동 설치는 추천 모델과 진행 상황을 보여 주고 외부 서버와 전환한다',async()=>{
  let status=engine(), saved: Record<string,unknown>={}
  const settings=await(await fetch('/api/settings/console',{})).json()
  reply('/api/settings/console',(r:RequestInit)=>{if(r.method==='PUT'){saved=JSON.parse(String(r.body)).voice;settings.voice=saved;status={...status,mode:saved.source==='custom'?'custom':'managed'}}return Response.json(settings)})
  reply('/api/voice/engine',()=>Response.json(status))
  const installs:unknown[]=[]
  reply('/api/voice/engine/install',(r:RequestInit)=>{installs.push(JSON.parse(String(r.body)));status={...status,installing:true,stage:'model',downloaded_bytes:300e6,total_bytes:574e6};return Response.json(status)})
  await open('/settings/alerts')
  ;(await element('[data-page="speech"]','아직 설치하지 않았습니다')).click()
  const models=await element('[data-setting="speechModel"] select') as HTMLSelectElement
  expect(models.value).toBe('large-v3-turbo-q5_0')
  expect(models.selectedOptions[0].textContent).toContain('추천')
  expect(models.options[0].textContent).toContain('영어 전용')
  ;(await button('자동 설치')).click()
  await element('[data-setting="engine"]','음성 인식 모델 내려받는 중 · 300 / 574 MB')
  expect(installs).toEqual([{model:'large-v3-turbo-q5_0'}])
  expect((document.querySelector('[data-setting="engine"] progress') as HTMLProgressElement).value).toBe(300e6)
  status={...status,installing:false,installed:true,model:'large-v3-turbo-q5_0',mode:'managed',disk_bytes:580e6}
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

it('언어를 저장하면 아직 직접 고르지 않은 추천 모델도 바뀐다',async()=>{
  let status=engine({effective_language:'en',recommended_model:'small.en'})
  const settings=await(await fetch('/api/settings/console',{})).json()
  reply('/api/settings/console',(r:RequestInit)=>{if(r.method==='PUT'){settings.voice=JSON.parse(String(r.body)).voice;status={...status,effective_language:'ko',recommended_model:'large-v3-turbo-q5_0'}}return Response.json(settings)})
  reply('/api/voice/engine',()=>Response.json(status))
  await open('/settings/alerts/speech')
  expect((await element('[data-setting="speechModel"] select') as HTMLSelectElement).value).toBe('small.en')
  ;(await button('뒤로')).click()
  select(await element('[data-setting="voiceLanguage"] select'),'ko')
  await vi.waitFor(()=>expect(settings.voice.language).toBe('ko'))
  ;(await element('[data-page="speech"]')).click()
  const models=await element('[data-setting="speechModel"] select') as HTMLSelectElement
  await vi.waitFor(()=>expect(models.value).toBe('large-v3-turbo-q5_0'))
})

it('영어 전용 모델과 한국어가 맞지 않으면 다국어 모델로 바꿀 수 있다',async()=>{
  const status=engine({installed:true,model:'small.en',language_mismatch:true,mode:'managed'})
  reply('/api/voice/engine',status)
  let chosen=''
  reply('/api/voice/engine/install',(r:RequestInit)=>{chosen=JSON.parse(String(r.body)).model;return Response.json(status)})
  await open('/settings/alerts/speech')
  await element('[data-setting="speechModel"] [role=alert]','영어 전용 모델은 현재 언어')
  ;(await button('다국어 모델로 바꾸기')).click()
  await vi.waitFor(()=>expect(chosen).toBe('large-v3-turbo-q5_0'))
})

it('받아쓰기는 서버 준비를 기다린 다음 마이크를 열고 WAV를 보낸다',async()=>{
  let ready: (value:Response)=>void=()=>{}
  reply('/api/voice/ready',()=>new Promise<Response>(resolve=>{ready=resolve}))
  const stop=vi.fn(), getUserMedia=vi.fn().mockResolvedValue({getTracks:()=>[{stop}],getAudioTracks:()=>[{addEventListener(){}}]})
  vi.stubGlobal('navigator',new Proxy(navigator,{get:(target,key)=>key==='mediaDevices'?{getUserMedia}:Reflect.get(target,key)}))
  const processor={onaudioprocess:undefined as undefined|((e:{inputBuffer:{getChannelData:()=>Float32Array}})=>void),connect(){},disconnect(){}}
  vi.stubGlobal('AudioContext',class {sampleRate=48000;destination={};resume(){return Promise.resolve()};close(){return Promise.resolve()};createMediaStreamSource(){return{connect(){}}};createScriptProcessor(){return processor};createGain(){return{gain:{value:1},connect(){},disconnect(){}}}})
  let upload:File|undefined
  reply('/api/voice/transcribe',(r:RequestInit)=>{upload=(r.body as FormData).get('audio') as File;return Response.json({text:'자동 설치 후 받아쓰기'})})
  await open(conversation())
  ;(await button('받아쓰기')).click()
  await button('음성 엔진 시작 중…')
  expect(getUserMedia).not.toHaveBeenCalled()
  ready(Response.json({ok:true}))
  await button('받아쓰기 끝내기')
  processor.onaudioprocess!({inputBuffer:{getChannelData:()=>new Float32Array(4800).fill(.2)}})
  ;(await button('받아쓰기 끝내기')).click()
  await vi.waitFor(()=>expect((document.querySelector('.cbox textarea') as HTMLTextAreaElement).value).toContain('자동 설치 후 받아쓰기'))
  expect(upload?.name).toBe('voice.wav')
  const data=new DataView(await upload!.arrayBuffer())
  expect(data.getUint32(24,true)).toBe(16000);expect(data.getUint16(22,true)).toBe(1);expect(data.getUint16(34,true)).toBe(16)
  expect(stop).toHaveBeenCalled()
})

for(const width of [1440,390]) it(`음성 모드는 엔진 준비 실패를 마이크를 열기 전에 알려 준다 (${width})`,async()=>{
  setWidth(width)
  reply('/api/voice/engine',engine({installed:true,mode:'managed',model:'large-v3-turbo-q5_0'}))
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
