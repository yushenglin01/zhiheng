// A bounded wireframe preview of a GLB's first static triangle primitive.
// Parse typed arrays only. No script execution, texture loads, extensions or remote resources.
interface View {
  byteOffset?: number
  byteLength: number
  byteStride?: number
  buffer: number
}
interface Accessor {
  bufferView: number
  componentType: number
  type: string
  count: number
  byteOffset?: number
  sparse?: unknown
}
export function triangles(buffer: ArrayBuffer) {
  const h = new DataView(buffer)
  const jsonSize = h.getUint32(12, true),
    offset = 28 + jsonSize
  if (h.getUint32(0, true) !== 0x46546c67 || jsonSize > 2 * 1024 * 1024 || offset > buffer.byteLength)
    throw new Error()
  const doc = JSON.parse(new TextDecoder().decode(new Uint8Array(buffer, 20, jsonSize)))
  const mesh = doc.meshes[0].primitives[0]
  if ((mesh.mode ?? 4) !== 4) throw new Error()
  function read(id: number, pos: boolean) {
    const acc: Accessor = doc.accessors[id],
      view: View = doc.bufferViews[acc.bufferView]
    const n = acc.count,
      start = view.byteOffset ?? 0,
      inset = acc.byteOffset ?? 0,
      len = view.byteLength
    const bytes = pos ? 12 : ({ 5121: 1, 5123: 2, 5125: 4 } as Record<number, number>)[acc.componentType]
    const stride = view.byteStride ?? bytes
    if (
      ![n, start, inset, len, stride].every(Number.isSafeInteger) ||
      start < 0 ||
      inset < 0 ||
      n < 1 ||
      n > 2000000 ||
      acc.sparse ||
      view.buffer !== 0 ||
      !bytes ||
      stride < bytes ||
      offset + start + len > buffer.byteLength ||
      inset + (n - 1) * stride + bytes > len ||
      acc.type !== (pos ? 'VEC3' : 'SCALAR') ||
      (pos && acc.componentType !== 5126)
    )
      throw new Error()
    const get = (i: number) => {
      if (i < 0 || i >= n) throw new Error()
      const index = offset + start + inset + stride * i
      if (!pos)
        return [
          bytes === 1 ? h.getUint8(index) : bytes === 2 ? h.getUint16(index, true) : h.getUint32(index, true),
        ]
      const vec = [0, 4, 8].map((b) => h.getFloat32(index + b, true))
      if (!vec.every(Number.isFinite)) throw new Error()
      return vec
    }
    return { n, get }
  }
  const points = read(mesh.attributes.POSITION, true)
  const indices = mesh.indices === undefined ? null : read(mesh.indices, false)
  const count = indices?.n ?? points.n,
    result: number[][] = []
  if (count < 3 || count % 3) throw new Error()
  const step = 3 * Math.max(1, Math.ceil(count / (3 * 3500)))
  const mins = [Infinity, Infinity, Infinity],
    maxs = mins.map(() => -Infinity)
  for (let i = 0; i < count; i += step) {
    for (let j = i; j < i + 3; j++) {
      const v = points.get(indices ? indices.get(j)[0] : j)
      v.forEach((x, k) => {
        mins[k] = Math.min(mins[k], x)
        maxs[k] = Math.max(maxs[k], x)
      })
      result.push(v)
    }
  }
  const span = Math.max(...maxs.map((x, i) => x - mins[i]))
  if (!span) throw new Error()
  return result.map((v) => v.map((x, i) => (x - (mins[i] + maxs[i]) / 2) / span))
}
