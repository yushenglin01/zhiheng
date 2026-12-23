// Errors crossing this boundary are short operator messages. Never send raw
// platform exceptions, environment variables, upstream headers or cookies.
export class TaskError extends Error {}

export function check(ok, message = '工具参数不符合要求') {
  if (!ok) throw new TaskError(message)
}

export function text(value, size) {
  return typeof value === 'string' && !value.includes('\0') && Array.from(value).length <= size
}

export function clean(value, size) {
  return Array.from(String(value ?? '').replace(/[\x00-\x08\x0b\x0c\x0e-\x1f\x7f]/g, '').trim()).slice(0, size).join('')
}

export async function request(url, options, signal, max, name) {
  try {
    const res = await fetch(url, { ...options, redirect: 'error', signal: AbortSignal.any([signal, AbortSignal.timeout(13000)]) })
    if (res.status === 429) throw new TaskError(name + ' 请求过于频繁，请稍后重试')
    if (res.status === 404) throw new TaskError(name + ' 未找到指定的技能或版本')
    if (res.status === 409) throw new TaskError(name + ' 有同名条目，请确认发布者后重试')
    check(res.ok && res.body, name + ' 暂时不可用，请稍后重试')
    let total = 0
    const blocks = []
    for await (const block of res.body) {
      total += block.length
      check(total <= max, name + ' 返回内容过大')
      blocks.push(block)
    }
    return Buffer.concat(blocks)
  } catch (e) {
    if (e instanceof TaskError) throw e
    throw new TaskError(name + ' 网络连接失败或超时')
  }
}
