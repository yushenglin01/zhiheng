import { describe, it, expect } from 'vitest'
import { triangles } from '../../src/mediaGeometry'
function triangle(count = 3, index = 0) {
  const text = JSON.stringify({
    meshes: [{ primitives: [{ attributes: { POSITION: index } }] }],
    accessors: [{ bufferView: 0, count, componentType: 5126, type: 'VEC3' }],
    bufferViews: [{ buffer: 0, byteLength: 36 }],
  })
  const n = Math.ceil(text.length / 4) * 4
  const buf = new ArrayBuffer(n + 28 + 36),
    view = new DataView(buf)
  view.setUint32(0, 0x46546c67, true)
  view.setUint32(12, n, true)
  new Uint8Array(buf, 20, n).set(new TextEncoder().encode(text.padEnd(n)))
  new Float32Array(buf, n + 28).set([0, 0, 0, 1, 0, 0, 0, 1, 0])
  return buf
}
describe('三维线框预览', () => {
  it('在浏览器内归一化坐标', () =>
    expect(triangles(triangle())).toEqual([
      [-0.5, -0.5, 0],
      [0.5, -0.5, 0],
      [-0.5, 0.5, 0],
    ]))
  it('拒绝越界、索引无效和截断的模型', () => {
    expect(() => triangles(triangle(99))).toThrow()
    expect(() => triangles(triangle(3, 123))).toThrow()
    expect(() => triangles(triangle().slice(0, -8))).toThrow()
  })
})
