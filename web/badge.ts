import { inApp, send } from './Desktop'

/** Puts the number of conversations that wait for the person on the app's button in the taskbar, which takes a picture. */
export function showWaiting(count: number) {
  if (!inApp()) return
  if (!count) return send('waiting 0')
  const canvas = document.createElement('canvas'), draw = canvas.getContext('2d')!, words = count > 9 ? '9+' : String(count)
  canvas.width = canvas.height = 32
  draw.fillStyle = '#2c5fd6'
  draw.beginPath()
  draw.arc(16, 16, 16, 0, 2 * Math.PI)
  draw.fill()
  draw.fillStyle = '#fff'
  draw.font = `600 ${words.length > 1 ? 19 : 24}px "Segoe UI", sans-serif`
  draw.textAlign = 'center'
  const {actualBoundingBoxAscent: above, actualBoundingBoxDescent: below} = draw.measureText(words)
  draw.fillText(words, 16, 16 + (above - below) / 2)
  send('waiting ' + count + ' ' + canvas.toDataURL('image/png').split(',')[1])
}
