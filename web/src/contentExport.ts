import { ui } from './i18n'
import { strToU8, zipSync } from 'fflate'
import { type Detail, type Graphic, imageURL, lines, themes } from './content'
import { saveDownload } from './api'

function esc(s: string) {
  return s
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;')
    .replaceAll("'", '&#39;')
}
function illustration(d: Detail, n: number) {
  const ref = d.spec.images.find((x) => x.after === n)
  if (!ref) return
  const image = d.images.find((x) => x.id === ref.id)
  if (!image) throw new Error(ui('配图缺失，请刷新后重新生成'))
  return { alt: ref.alt, image }
}
function referenceText(d: Detail) {
  return d.sources.map((x) => '《' + x.title + '》 v' + x.revision).join('、')
}
export function htmlArticle(d: Detail) {
  const s = d.spec,
    c = themes[s.theme],
    business = s.layout === 'bulletin'
  const img = (n: number) => {
    const asset = illustration(d, n)
    if (!asset) return ''
    return (
      '<figure style="margin:24px 0;text-align:center"><img style="max-width:100%;border-radius:10px" alt="' +
      esc(asset.alt) +
      '" src="' +
      esc(imageURL(asset.image)) +
      '"><figcaption style="font-size:13px;color:#687088">' +
      esc(asset.alt) +
      '</figcaption></figure>'
    )
  }
  const body = lines(s.body)
    .map((l, i) => {
      const tag = l.startsWith('## ') ? 'h2' : 'p'
      const styles =
        tag === 'p' ? 'font-size:17px;margin:18px 0' : 'font-size:21px;color:' + c.ink + ';margin:28px 0 14px'
      return (
        '<' +
        tag +
        ' style="' +
        styles +
        '">' +
        esc(tag === 'h2' ? l.slice(3) : l) +
        '</' +
        tag +
        '>' +
        img(i + 1)
      )
    })
    .join('\n')
  return (
    '<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta http-equiv="Content-Security-Policy" content="default-src \'none\';img-src data:;style-src \'unsafe-inline\';base-uri \'none\';form-action \'none\'"><title>' +
    esc(s.title) +
    '</title></head>' +
    '<body style="margin:0"><article style="max-width:720px;padding:26px;margin:auto;color:#1b263c;line-height:1.9;overflow-wrap:anywhere;font-family:system-ui,sans-serif">' +
    '<header style="padding:' +
    (business ? '26px;background:' + c.tint + ';border-top:5px solid ' + c.ink : '10px 0') +
    '"><h1 style="line-height:1.45;font-size:30px">' +
    esc(s.title) +
    '</h1><p style="color:#525e77">' +
    esc(s.summary) +
    '</p></header>' +
    img(0) +
    body +
    '<footer style="font-size:14px;border-top:1px solid #dee3eb;padding-top:14px;color:#59647d">' +
    esc(s.tags.map((x) => '#' + x).join(' ')) +
    (d.sources.length ? '<p>参考资料 · ' + esc(referenceText(d)) + '</p>' : '') +
    '</footer></article></body></html>'
  )
}
async function drawRaster(ctx: CanvasRenderingContext2D, g: Graphic, y: number, h: number) {
  const img = new Image()
  img.src = imageURL(g)
  await img.decode()
  const ratio = Math.min(912 / g.width, h / g.height)
  const w = g.width * ratio,
    height = g.height * ratio
  ctx.drawImage(img, (1080 - w) / 2, y + (h - height) / 2, w, height)
}
function textBlock(
  ctx: CanvasRenderingContext2D,
  text: string,
  y: number,
  height: number,
  start: number,
  bold = false,
) {
  if (!text) return
  const chars = Array.from(text)
  for (let size = start; size >= 34; size -= 2) {
    ctx.font = (bold ? '700 ' : '500 ') + size + 'px "PingFang SC","Noto Sans CJK SC",system-ui,sans-serif'
    const rows: string[] = []
    let row = ''
    for (const ch of chars) {
      if (row && ctx.measureText(row + ch).width > 906) {
        rows.push(row)
        row = ''
      }
      row += ch
    }
    rows.push(row)
    const spacing = Math.ceil(size * 1.45)
    if (rows.length * spacing > height) continue
    const offset = y + (height - rows.length * spacing) / 2
    rows.forEach((r, i) => ctx.fillText(r, 84, offset + i * spacing))
    return
  }
  throw new Error(ui('当前字体无法容纳卡片文字，请减少单段内容'))
}
async function card(d: Detail, body: string[], n: number) {
  const c = document.createElement('canvas')
  c.width = 1080
  c.height = 1440
  const ctx = c.getContext('2d')
  if (!ctx) throw new Error(ui('浏览器无法生成卡片'))
  const s = d.spec,
    t = themes[s.theme]
  ctx.fillStyle = n ? '#ffffff' : t.tint
  ctx.fillRect(0, 0, c.width, c.height)
  ctx.fillStyle = t.ink
  ctx.fillRect(84, 90, 76, 12)
  ctx.textBaseline = 'top'
  ctx.font = '600 32px system-ui'
  ctx.fillText(
    Array.from(s.tags[0] || '知衡内刊')
      .slice(0, 18)
      .join(''),
    84,
    152,
  )
  ctx.textAlign = 'right'
  ctx.fillText(String(n + 1).padStart(2, '0') + ' / ' + String(body.length + 1).padStart(2, '0'), 996, 152)
  ctx.textAlign = 'left'
  const art = illustration(d, n)
  ctx.fillStyle = '#19233a'
  if (!n) {
    textBlock(ctx, s.title, 224, art ? 340 : 505, 92, true)
    if (art) await drawRaster(ctx, art.image, 585, 395)
    ctx.fillStyle = '#40516a'
    textBlock(ctx, s.summary, art ? 990 : 740, art ? 305 : 486, 48)
  } else {
    if (art) await drawRaster(ctx, art.image, 240, 490)
    textBlock(ctx, body[n - 1].replace(/^## /, ''), art ? 755 : 230, art ? 550 : 1010, 62, n === 1)
  }
  ctx.fillStyle = t.ink
  ctx.fillRect(84, 1335, 912, 4)
  const blob = await new Promise<Blob | null>((done) => c.toBlob(done, 'image/png'))
  if (!blob) throw new Error(ui('图像生成失败'))
  const result = new Uint8Array(await blob.arrayBuffer())
  c.width = 1
  c.height = 1
  return result
}
export async function exportContent(d: Detail) {
  const name = '知衡-稿件-' + d.post.id + '-v' + d.post.revision
  const html = htmlArticle(d)
  if (d.spec.layout !== 'cards') {
    saveDownload(new Blob([html], { type: 'text/html;charset=utf-8' }), name + '.html')
    return
  }
  const s = d.spec,
    body = lines(s.body)
  if (body.length < 2 || body.length > 8) throw new Error(ui('请检查竖版笔记的段落数'))
  const files: Record<string, Uint8Array> = {
    'article.html': strToU8(html),
    'notes.txt': strToU8(
      [s.title, s.summary, s.body, s.tags.map((t) => '#' + t).join(' '), referenceText(d)]
        .filter(Boolean)
        .join('\n\n'),
    ),
  }
  for (let n = 0; n <= body.length; n++)
    files[String(n + 1).padStart(2, '0') + '.png'] = await card(d, body, n)
  const archive = new Uint8Array(zipSync(files, { level: 0 }))
  saveDownload(new Blob([archive], { type: 'application/zip' }), name + '.zip')
}
