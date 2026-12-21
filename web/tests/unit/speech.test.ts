import { expect, test } from 'vitest'
import { wave, Utterance } from '../../src/speech'
test('48k input becomes bounded mono PCM and preserves duration', () => {
  const b = wave([new Float32Array(24000).fill(0.25), new Float32Array(24000).fill(-0.5)], 48000)
  const v = new DataView(b)
  expect(v.getUint32(24, true)).toBe(16000)
  expect(v.getUint16(22, true)).toBe(1)
  expect(v.getUint32(40, true)).toBe(32000)
  expect(b.byteLength).toBe(32044)
  expect(v.getInt16(44, true)).toBe(8192)
  expect(v.getInt16(32042, true)).toBe(-16383)
  expect(() => wave([], 48000)).toThrow()
  expect(() => wave([new Float32Array(16000 * 47)], 16000)).toThrow()
})
test('continuous speech stops on silence without submitting an empty request', () => {
  const silence = new Float32Array(16000),
    voice = new Float32Array(3200).fill(0.05)
  const a = new Utterance()
  expect(a.push(voice, 16000)).toBe('listening')
  expect(a.push(silence, 16000)).toBe('listening')
  expect(a.push(silence, 16000)).toBe('finish')
  const quiet = new Utterance()
  for (let i = 0; i < 11; i++) expect(quiet.push(silence, 16000)).toBe('listening')
  expect(quiet.push(silence, 16000)).toBe('quiet')
})
