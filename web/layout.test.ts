import { expect, it } from 'vitest'
import { panelWidth } from './layout'

it('clamps the panel while reserving the center column', () => {
  expect(panelWidth(900, 1600, 288)).toBe(760)
  expect(panelWidth(300, 1600, 288)).toBe(360)
  expect(panelWidth(740, 1200, 288)).toBe(512)
  expect(panelWidth(500, 760, 0)).toBe(360)
  expect(panelWidth(500, 1400, 288)).toBe(500)
})
