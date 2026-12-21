import { ui } from './i18n'
// A bounded, uncompressed PCM stream. Retain samples in memory only.
export function wave(chunks: Float32Array[], rate: number) {
  const count = chunks.reduce((n, c) => n + c.length, 0)
  if (!Number.isInteger(rate) || rate < 8000 || rate > 96000 || count < rate * 0.15 || count > rate * 46)
    throw Error(ui('请录制 1 至 45 秒的语音。'))
  const source = new Float32Array(count)
  let offset = 0
  for (const c of chunks) {
    source.set(c, offset)
    offset += c.length
  }
  const size = Math.floor((count * 16000) / rate)
  const raw = new ArrayBuffer(44 + size * 2)
  const view = new DataView(raw)
  function tag(start: number, value: string) {
    for (let i = 0; i < value.length; i++) view.setUint8(start + i, value.charCodeAt(i))
  }
  tag(0, 'RIFF')
  view.setUint32(4, 36 + size * 2, true)
  tag(8, 'WAVEfmt ')
  view.setUint32(16, 16, true)
  view.setUint16(20, 1, true)
  view.setUint16(22, 1, true)
  view.setUint32(24, 16000, true)
  view.setUint32(28, 32000, true)
  view.setUint16(32, 2, true)
  view.setUint16(34, 16, true)
  tag(36, 'data')
  view.setUint32(40, size * 2, true)
  for (let i = 0; i < size; i++) {
    const a = Math.floor((i * rate) / 16000),
      b = Math.max(a + 1, Math.floor(((i + 1) * rate) / 16000))
    let total = 0
    for (let k = a; k < b; k++) total += source[k] || 0
    view.setInt16(44 + i * 2, Math.round(Math.min(1, Math.max(-1, total / (b - a))) * 32767), true)
  }
  return raw
}
export class Utterance {
  elapsed = 0
  voiced = 0
  last = 0
  level = 0
  push(data: Float32Array, rate: number) {
    this.level = Math.sqrt(data.reduce((n, v) => n + v * v, 0) / Math.max(1, data.length))
    this.elapsed += data.length / rate
    if (this.level > 0.014) {
      this.last = this.elapsed
      this.voiced += data.length / rate
    }
    if (this.elapsed >= 45) return this.voiced > 0.12 ? 'finish' : 'quiet'
    if (this.voiced > 0.12 && this.elapsed - this.last > 1.35) return 'finish'
    if (this.elapsed >= 12 && this.voiced <= 0.12) return 'quiet'
    return 'listening'
  }
}
