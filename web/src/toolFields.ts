import { ui } from './i18n'
import type { ToolParam, ExtensionInfo } from './ai'

export function isAction(ext?: ExtensionInfo) {
  return !!ext && ['web_search', 'browser', 'sandbox'].includes(ext.protocol)
}

export function actionSummary(ext: ExtensionInfo | undefined, fields: Record<string, string>) {
  if (!isAction(ext)) return ''
  switch (ext?.protocol) {
    case 'web_search':
      return ui('搜索公开资料') + (fields.query ? ' · ' + fields.query.trim().slice(0, 300) : '')
    case 'browser':
      return (
        (ext.workspace ? ui('操作获准网页') : ui('读取公开网页')) +
        (fields.url ? ' · ' + fields.url.trim().slice(0, 180) : '')
      )
    case 'sandbox':
      return (
        ui('隔离运行脚本') +
        (fields.script ? ' · ' + fields.script : fields.language === 'python' ? ' · Python' : ' · Shell')
      )
    default:
      return ''
  }
}

export function actionNote(type?: ExtensionInfo['protocol'], workspace = false) {
  if (workspace && type === 'browser')
    return ui('可使用获准会话、跨站打开网页及提交指定文件。核对文件、接收站点和登录身份后再批准。')
  if (workspace && type === 'sandbox')
    return ui('使用隔离项目沙箱。运行成功会写回指定项目，请核对脚本和依赖。')
  if (type === 'browser') return ui('全新浏览器会话，仅允许同站 HTTPS GET 请求。')
  if (type === 'web_search') return ui('仅将下方搜索词和结果条数发送至 Exa。')
  if (type === 'sandbox') return ui('隔离容器无网络、无主机挂载。限时 10 秒，内存 128 MB。')
  return ''
}
export function toolArguments(
  params: Record<string, ToolParam> = {},
  raw: Record<string, string> = {},
  extension?: ExtensionInfo,
) {
  const out: Record<string, unknown> = {}
  for (const [k, p] of Object.entries(params)) {
    const v = raw[k] ?? '',
      label = p.label || k
    if (!v.trim()) {
      if (extension?.protocol === 'sandbox' && k === 'stdin' && v) {
        out[k] = v
        continue
      }
      if (p.required) throw Error(ui('请填写') + label)
      continue
    }
    if (p.type === 'object' || p.type === 'array') {
      try {
        out[k] = JSON.parse(v)
      } catch {
        throw Error(label + ui(' 需要使用有效的 JSON 格式'))
      }
    } else if (p.type === 'number' || p.type === 'integer') {
      const n = Number(v)
      if (
        !Number.isFinite(n) ||
        (p.type === 'integer' && !Number.isSafeInteger(n)) ||
        (p.minimum !== undefined && n < p.minimum) ||
        (p.maximum !== undefined && n > p.maximum)
      )
        throw Error(ui('请检查') + label + ui('的数值范围'))
      out[k] = n
    } else if (p.type === 'boolean') {
      out[k] = v === 'true'
    } else {
      out[k] = v
    }
  }
  return out
}
