import { useState } from 'react'
import { errorText, request } from './api'
import { byteSize } from './detail'
import { ConfirmAction } from './Modal'
import type { Section } from './route'
import { say } from './text'
import { toastFailure } from './Toast'

/** What the person should mend: the files of settings that cannot be read, and the room left on a disk that is nearly full. */
export interface Problems { files: {name: string; path: string; reason: string}[]; low_space?: number; /** The screen is on the computer the console runs on. */ here: boolean }

/** The sections each file holds the settings of, and what goes on without it. */
const files: Record<string, {sections: Section[]; told: string}> = {
  'console.json': {sections: ['screen', 'alerts', 'app', 'storage'], told: say('화면 설정을 읽지 못했습니다. 화면은 처음 값으로 보이고, 대화 보관과 보관본 지우기는 멈췄습니다.')},
  'theora.json': {sections: ['models', 'tokens'], told: say('모델 설정을 읽지 못했습니다. 새 Task를 등록하지 않습니다.')},
  'permissions.json': {sections: ['permissions'], told: say('권한 규칙을 읽지 못했습니다. 도구 호출을 허락하지 않습니다.')},
  'turned-on.json': {sections: ['tools'], told: say('켠 목록을 읽지 못했습니다. 스킬과 MCP 서버를 하나도 켜지 않습니다.')},
  'mcp.json': {sections: ['tools'], told: say('MCP 서버를 읽지 못했습니다. 서버를 시작하지 않습니다.')},
  'desktop.json': {sections: ['app'], told: say('앱 설정을 읽지 못했습니다. 창 크기와 단축키는 처음 값이고, 바꿔도 저장하지 않습니다.')},
}

/** One line for each problem, and the section that mends it. */
export const problemLines = (problems?: Problems): [string, Section][] => [
  ...(problems?.files ?? []).map(({name}): [string, Section] => [say('{file}을 읽지 못했습니다', {file: name}), files[name].sections[0]]),
  ...problems?.low_space === undefined ? [] : [[say('여유 공간이 {size} 남았습니다', {size: byteSize(problems.low_space)}), 'storage'] as [string, Section]],
]

/** Stands over a section whose settings cannot be read. */
export function ProblemBanners({section, problems}: {section: Section; problems?: Problems}) {
  const [asked, setAsked] = useState(false)
  if (!problems) return null
  return <>
    {problems.files.filter(f => files[f.name].sections.includes(section)).map(f => <div key={f.name} className="banner err unread" role="alert">
      <span className="bt"><b>{f.name}</b> {files[f.name].told}<small>{f.reason}</small>{!problems.here && !f.reason.includes(f.path) && <small><code>{f.path}</code></small>}</span>
      {problems.here && <button className="btn" onClick={() => void request('/api/problems/reveal', {name: f.name}).catch(toastFailure)}>{say('폴더 열기')}</button>}
      {f.name === 'console.json' && <button className="btn" onClick={() => setAsked(true)}>{say('처음 값으로 다시 쓰기')}</button>}
    </div>)}
    {asked && <ConfirmAction title={say('화면 설정을 처음 값으로 다시 쓸까요?')} action="delete" label={say('다시 쓰기')} close={() => setAsked(false)}
      description={say('즐겨찾기한 폴더, 알림 설정, 화면 모드가 처음 값이 됩니다. 되돌릴 수 없습니다.')}
      confirm={() => void request('/api/settings/console/rewrite', {}).catch(toastFailure)}/>}
  </>
}
