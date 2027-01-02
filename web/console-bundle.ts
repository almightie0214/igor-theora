import assert from 'node:assert/strict'
import {readdirSync, readFileSync} from 'node:fs'
import {test} from 'node:test'

// The Go checks can run before Vite, when dist contains only .keep or a partial local build.
test('콘솔 번들에서 모든 연결 파일과 사용자 지정 제공자 설정을 찾을 수 있다', () => {
  const dist = new URL('../internal/theora/console/dist/', import.meta.url)
  const index = readFileSync(new URL('index.html', dist))
  const links = index.toString().matchAll(/(?:src|href)="\/([^" ]+)"/g)
  for (const [, path] of links) {
    const asset = readFileSync(new URL(path, dist))
    assert.ok(asset.length && !asset.equals(index), `콘솔 파일이 잘못되었습니다: ${path}`)
  }
  const scripts = readdirSync(new URL('assets/', dist)).filter(name => name.endsWith('.js')).map(name => readFileSync(new URL('assets/' + name, dist), 'utf8')).join('\n')
  for (const text of ['/api/settings/providers','service_tiers','서비스 등급','에이전트 자체 격리','구독 한도','공식으로 지원하는 연결','구독 · 공식 프로그램','다른 프로그램','설치가 끝났으면 Theora를 다시 시작하세요','기기 코드 로그인','확인 불가','보고됨']) {
    assert.ok(scripts.includes(text), `콘솔 번들에 ${text} 표시가 없습니다`)
  }
})
