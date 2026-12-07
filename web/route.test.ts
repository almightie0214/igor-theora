import { expect, it } from 'vitest'
import { readRoute } from './route'
it.each([
  ['/', '', '', '', 'progress', false], ['/inbox','','','','progress',true],
  ['/c/C-1','C-1','','','progress',false], ['/task/T-2','', 'T-2','','progress',false],
  ['/c/C-1/task/T-2/record','C-1','T-2','','record',false],
  ['/c/C-1/task/T-2/piece/p4/context','C-1','T-2','p4','context',false],
  ['/task/T-2/piece/p4','','T-2','p4','log',false],
])('%s', (path,conversation,id,piece,tab,inbox) => {
  expect(readRoute(String(path),'',null)).toMatchObject({conversation,id,piece,tab,inbox})
})

it.each([
  ['/settings/models', true, false], ['/settings/models/', true, false],
  ['/usage', false, true], ['/usage/', false, true],
  ['/settings/models/extra', false, false], ['/task/usage', false, false],
])('설정·사용량 경로 %s', (path, models, usage) => {
  expect(readRoute(String(path), '', null)).toMatchObject({models, usage, permissions: false, inbox: false})
})
