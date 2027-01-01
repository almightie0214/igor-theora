import { roleName } from './api'
import { inApp } from './Desktop'
import { sections, type Section } from './route'
import { say } from './text'
import { narrow } from './tabs'

const wide = () => !narrow()

export interface SettingRow {
  /** Where it stands: a section, or the list of shortcuts. */
  section: Section | 'keys'
  /** The line that opens the page it stands on, when that is not the section itself. */
  within?: string
  name: string
  /** Other words a person may look for it by. */
  words: string
  /** It is kept on this device alone, and its line says so. */
  device?: boolean
  /** Whether this screen has it. */
  here?: () => boolean
}

/** Every line of the settings. The sections draw their lines by these names, and finding a setting reads the same. */
const table = {
  theme: {section: 'screen', name: say('화면 모드'), words: say('다크 라이트 어두운 밝은 테마 dark light')},
  accent: {section: 'screen', name: say('강조 색'), words: say('테마 색상 컬러 color')},
  diff: {section: 'screen', name: say('바뀐 줄의 색'), words: say('초록 빨강 색각 색맹 diff')},
  language: {section: 'screen', name: say('언어'), words: say('언어 한국어 영어 일본어 중국어 english korean japanese chinese language 日本語 简体中文')},
  font: {section: 'screen', name: say('본문 글꼴'), words: say('폰트 글씨체 font'), device: true},
  mono: {section: 'screen', name: say('코드와 터미널 글꼴'), words: say('폰트 고정폭 font mono'), device: true},
  size: {section: 'screen', name: say('글자 크기'), words: say('크게 작게 폰트 size'), device: true},
  width: {section: 'screen', name: say('대화 폭'), words: say('넓게 좁게 줄 길이 width'), device: true, here: wide},
  answers: {section: 'screen', name: say('답이 보이는 모양'), words: ''},
  work: {section: 'screen', within: 'answers', name: say('작업 과정'), words: say('도구 접기 펼치기')},
  think: {section: 'screen', within: 'answers', name: say('생각'), words: say('추론 reasoning')},
  reveal: {section: 'screen', within: 'answers', name: say('답이 나타나는 단위'), words: say('글자 낱말 문단')},
  smooth: {section: 'screen', within: 'answers', name: say('부드럽게 떠오르기'), words: say('움직임 애니메이션')},
  wrap: {section: 'screen', within: 'answers', name: say('코드 줄바꿈'), words: say('긴 줄 wrap')},
  send: {section: 'screen', name: say('보내기'), words: say('엔터 enter')},
  afterAnswer: {section: 'screen', name: say('카드에 답한 뒤'), words: say('다음 대화 허락')},
  push: {section: 'alerts', name: say('이 기기로 받기'), words: say('푸시 알림'), here: () => !inApp()},
  notifyKinds: {section: 'alerts', name: say('알림과 소리'), words: say('종류 끝났을 때 기다릴 때')},
  notifyWhen: {section: 'alerts', name: say('알림을 보내는 때'), words: say('언제 창이 뒤에')},
  notifyWords: {section: 'alerts', name: say('대화 이름과 내용 넣기'), words: say('개인정보 알림')},
  daily: {section: 'alerts', name: say('하루 정리'), words: say('요약 아침 매일 알림 시각')},
  notifyTest: {section: 'alerts', name: say('시험 알림'), words: say('테스트 보내기')},
  speech: {section: 'alerts', name: say('음성 인식'), words: say('음성 받아쓰기 마이크')},
  speechFrom: {section: 'alerts', within: 'speech', name: say('인식하는 곳'), words: say('음성 서버')},
  speechModel: {section: 'alerts', within: 'speech', name: say('음성 인식 모델'), words: 'whisper'},
  engine: {section: 'alerts', within: 'speech', name: say('음성 엔진'), words: say('음성 받아쓰기 마이크')},
  speechUrl: {section: 'alerts', within: 'speech', name: say('음성 서버 주소'), words: 'url'},
  speechLink: {section: 'alerts', within: 'speech', name: say('서버 연결'), words: say('음성 서버')},
  voiceLanguage: {section: 'alerts', name: say('말하는 언어'), words: say('음성 모드')},
  wake: {section: 'alerts', name: say('호출어'), words: say('음성 모드')},
  silence: {section: 'alerts', name: say('말이 끝났다고 볼 침묵'), words: say('음성 모드')},
  speakReply: {section: 'alerts', name: say('답을 소리로 읽기'), words: say('음성 모드')},
  speaker: {section: 'alerts', name: say('읽는 목소리'), words: say('음성 모드 소리 tts')},
  announce: {section: 'alerts', name: say('새 확인 요청을 소리로 알리기'), words: say('음성 모드')},
  accounts: {section: 'accounts', name: say('계정'), words: say('로그인 구독 키 api')},
  addAccount: {section: 'accounts', name: say('새 계정'), words: say('로그인 구독 키 api')},
  limits: {section: 'accounts', name: say('한도와 잔액'), words: ''},
  companies: {section: 'accounts', name: say('회사 순서와 주력 모델'), words: say('우선 순위 기본 모델 자동')},
  used: {section: 'models', name: say('사용 모델'), words: say('목록 끄기 고르기')},
  orchestrator: {section: 'models', name: roleName('orchestrator'), words: say('역할마다 쓸 모델')},
  implementer: {section: 'models', name: roleName('implementer'), words: say('역할마다 쓸 모델')},
  reviewer: {section: 'models', name: roleName('reviewer'), words: say('역할마다 쓸 모델')},
  reader: {section: 'models', name: roleName('reader'), words: say('역할마다 쓸 모델')},
  assistant: {section: 'models', name: say('대화 대체'), words: say('역할마다 쓸 모델 한도 이어받기 다른 회사 fallback')},
  judge: {section: 'models', name: roleName('judge'), words: say('역할마다 쓸 모델')},
  rules: {section: 'permissions', name: say('내가 만든 규칙'), words: say('허용 거부 묻기 차단')},
  ruletest: {section: 'permissions', name: say('규칙 시험'), words: say('왜 막혔 확인 테스트')},
  defaultRules: {section: 'permissions', name: say('기본 규칙'), words: say('허용 거부 묻기 차단')},
  lockedRules: {section: 'permissions', name: say('잠긴 규칙'), words: say('허용 거부 묻기 차단')},
  // Only the server knows whether the desktop needs it, so it is not found by its name.
  desk: {section: 'permissions', name: say('열린 앱 조작'), words: '', here: () => false},
  memuser: {section: 'memory', name: say('사용자 기억'), words: say('말투 존댓말 전역 지침 선호')},
  memproj: {section: 'memory', name: say('프로젝트 기억'), words: say('배운 것')},
  agents: {section: 'memory', name: say('지침 파일'), words: say('AGENTS.md CLAUDE.md 규칙')},
  servers: {section: 'tools', name: say('MCP 서버'), words: say('도구 연결 로그')},
  skills: {section: 'tools', name: say('스킬과 플러그인'), words: say('명령 훅')},
  update: {section: 'app', name: say('업데이트'), words: say('새 버전 최신 설치'), here: inApp},
  startup: {section: 'app', name: say('로그인할 때 켜기'), words: say('자동 시작 부팅'), here: inApp},
  quit: {section: 'app', name: say('창을 닫으면 끝내기'), words: say('트레이 종료'), here: inApp},
  awake: {section: 'app', name: say('작업 중 PC가 잠들지 않게'), words: say('절전 전원 sleep')},
  phone: {section: 'app', name: say('폰에서 접속'), words: say('휴대폰 모바일 주소'), here: inApp},
  browser: {section: 'app', name: say('브라우저로 열기'), words: say('크롬 엣지'), here: inApp},
  checks: {section: 'app', name: say('점검 결과'), words: say('진단 정상 health 버전 git node')},
  version: {section: 'app', within: 'checks', name: say('Theora 버전'), words: say('버전 version 정보')},
  sandbox: {section: 'app', within: 'checks', name: say('샌드박스'), words: say('srt 다시 등록 관리자 프로필 읽기 허용 권한')},
  report: {section: 'app', name: say('문제 신고용 글'), words: say('문제 신고 버그 진단 로그')},
  archiveAfter: {section: 'storage', name: say('열지 않은 대화 보관'), words: say('정리')},
  deleteAfter: {section: 'storage', name: say('보관본 지우기'), words: say('삭제 기간 정리')},
  space: {section: 'storage', name: say('저장 공간'), words: say('디스크 용량')},
  move: {section: 'storage', name: say('이 PC의 설정을 파일로'), words: say('설정 옮기기 내보내기 가져오기 백업')},
  folder: {section: 'storage', name: say('설정 폴더'), words: say('파일 json'), here: wide},
  pages: {section: 'storage', name: say('패널 브라우저의 로그인과 저장된 자료'), words: say('쿠키 캐시 로그아웃 지우기'), here: inApp},
  usage: {section: 'tokens', name: say('토큰 사용량'), words: say('토큰 통계 그래프')},
  price: {section: 'tokens', name: say('모델 단가'), words: say('값 비용 가격 돈 달러')},
  csv: {section: 'tokens', name: say('CSV로 받기'), words: say('엑셀 내려받기 표 저장')},
  voiceHotkey: {section: 'keys', name: say('어디서나 음성 모드 켜고 끄기'), words: say('음성 모드'), here: inApp},
  hotkey: {section: 'keys', name: say('어디서나 새 대화 부르기'), words: say('전역 핫키 단축키 hotkey'), here: inApp},
  keys: {section: 'keys', name: say('단축키'), words: say('키 바꾸기 키보드 shortcut')},
} satisfies Record<string, SettingRow>
export type SettingId = keyof typeof table
export const settingRows: Record<SettingId, SettingRow> = table

/** What is chosen where it is used. Finding it only tells where. */
const elsewhere: {name: string; where: string; words: string}[] = [
  {name: say('셸'), where: say('터미널 탭의 메뉴'), words: say('powershell bash cmd wsl 터미널 shell')},
  {name: say('터미널 글자 크기'), where: say('터미널 탭의 메뉴'), words: say('폰트 font')},
  {name: say('화면 배율'), where: say('Ctrl + 와 Ctrl −'), words: say('확대 축소 줌 zoom')},
  {name: say('편집기'), where: say('파일 메뉴의 ‘편집기로 열기’'), words: say('vscode cursor editor')},
]

const has = ({name, words}: {name: string; words: string}, query: string) => (name + ' ' + words).toLowerCase().includes(query)
/** The lines a person means by these words, and those that stand in no section. */
export function findSettings(typed: string) {
  const query = typed.trim().toLowerCase()
  if (!query) return {rows: [], elsewhere: []}
  return {rows: (Object.keys(settingRows) as SettingId[]).filter(id => (settingRows[id].here?.() ?? true) && has(settingRows[id], query)),
    elsewhere: wide() ? elsewhere.filter(row => has(row, query)) : []}
}
const opener = (id: SettingId) => settingRows[id].within as SettingId | undefined
export function placeOf(id: SettingId) {
  const {section} = settingRows[id], page = opener(id)
  return section === 'keys' ? say('도움말의 단축키 목록') : sections[section] + (page ? ' › ' + settingRows[page].name : '')
}
/** The page that a line opens. */
export const innerPath = (id: SettingId) => '/settings/' + settingRows[id].section + '/' + id
export function settingPath(id: SettingId) {
  const page = opener(id)
  return (page ? innerPath(page) : '/settings/' + settingRows[id].section) + '#' + id
}
