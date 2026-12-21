import { ui } from './i18n'
import { api } from './api'
import { readFile } from './utils'

export interface InputPage {
  body: string
  image?: { name: string; data: string }
  model?: string
}
function preview(c: HTMLCanvasElement) {
  const data = c.toDataURL('image/jpeg', 0.86).split(',')[1]
  if (!data || data.length > 2048000) throw Error(ui('单页图像过大，请降低分辨率后重试。'))
  return { name: 'page.jpg', data }
}
async function picture(file: File): Promise<InputPage[]> {
  const img = await createImageBitmap(file)
  try {
    if (img.width * img.height > 18000000) throw Error(ui('图片分辨率过高。'))
    const c = document.createElement('canvas')
    const scale = Math.min(1, 1700 / Math.max(img.width, img.height))
    c.width = Math.max(1, Math.round(img.width * scale))
    c.height = Math.max(1, Math.round(img.height * scale))
    const ctx = c.getContext('2d')!
    ctx.fillStyle = '#fff'
    ctx.fillRect(0, 0, c.width, c.height)
    ctx.drawImage(img, 0, 0, c.width, c.height)
    return [{ body: '', image: preview(c) }]
  } finally {
    img.close()
  }
}
async function pdf(file: File): Promise<InputPage[]> {
  const { getDocument, GlobalWorkerOptions } = await import('pdfjs-dist')
  GlobalWorkerOptions.workerSrc = (await import('pdfjs-dist/build/pdf.worker.min.mjs?url')).default
  const task = getDocument({
    data: await file.arrayBuffer(),
    useWorkerFetch: false,
    useWasm: false,
    disableAutoFetch: true,
    disableStream: true,
    disableRange: true,
    enableXfa: false,
    maxImageSize: 12000000,
    stopAtErrors: true,
  })
  const out: InputPage[] = []
  let bytes = 0
  try {
    const doc = await task.promise
    if (doc.numPages > 40) throw Error(ui('一份资料最多 40 页，请按章节拆分。'))
    for (let i = 1; i <= doc.numPages; i++) {
      const page = await doc.getPage(i)
      const size = page.getViewport({ scale: 1 })
      const viewport = page.getViewport({ scale: Math.min(2, 1420 / size.width, 1780 / size.height) })
      const c = document.createElement('canvas')
      c.width = Math.ceil(viewport.width)
      c.height = Math.ceil(viewport.height)
      await page.render({ canvas: c, viewport }).promise
      const image = preview(c)
      bytes += image.data.length
      if (bytes > 16 * 1024 * 1024) throw Error(ui('页图已超过 12 MiB，请分批导入。'))
      const raw = await page.getTextContent()
      const body = raw.items
        .map((v) => ('str' in v ? v.str + (v.hasEOL ? '\n' : ' ') : ''))
        .join('')
        .trim()
      out.push({ body, image })
      c.width = 0
      c.height = 0
      page.cleanup()
    }
    return out
  } finally {
    await task.destroy()
  }
}
export async function extractPages(file: File): Promise<InputPage[]> {
  if (!file.size || file.size > 16 << 20) throw Error(ui('请选择 16 MiB 内的非空文件。'))
  if (/\.pdf$/i.test(file.name)) return pdf(file)
  if (/\.(jpe?g|png)$/i.test(file.name)) return picture(file)
  if (/\.docx$/i.test(file.name)) {
    if (file.size > 3 << 20) throw Error(ui('Word 限制为 3 MiB。'))
    const content = await new Promise<string>((resolve, reject) => {
      const reader = new FileReader()
      reader.onload = () => resolve(String(reader.result).split(',')[1] ?? '')
      reader.onerror = () => reject(Error(ui('无法读取文档')))
      reader.readAsDataURL(file)
    })
    return [await api<{ body: string }>('/documents/import-preview', { content })]
  }
  if (!/\.(md|csv|txt)$/i.test(file.name)) throw Error(ui('不支持该文件类型。'))
  return [{ body: await readFile(file, 200000) }]
}
