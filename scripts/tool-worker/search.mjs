import { check, clean, request, text } from './common.mjs'

export function parseResults(raw, limit) {
  const frames = raw.startsWith('{') ? [raw] : raw.split(/\r?\n/).filter(x => x.startsWith('data:')).map(x => x.slice(5))
  const results = []
  for (const frame of frames) {
    let message
    try { message = JSON.parse(frame) } catch { continue }
    if (message.id !== 1 || !message.result || message.result.isError) continue
    for (const item of message.result.content ?? []) {
      if (item.type !== 'text' || typeof item.text !== 'string') continue
      for (const block of item.text.split(/^Title: /m).slice(1)) {
        const lines = block.split('\n')
        const title = clean(lines[0], 200)
        const url = lines[1]?.match(/^URL: (https:\/\/\S+)$/)?.[1]
        if (!url || !title || url.length > 1800 || !URL.canParse(url)) continue
        const parsed = new URL(url)
        if (parsed.username || parsed.password || parsed.port || results.some(x => x.url === url)) continue
        const snippet = clean(lines.slice(2).join(' ').replace(/^.*?Highlights:\s*/, '').replace(/\s+/g, ' '), 480)
        results.push({ title, url, snippet })
        if (results.length === limit) return results
      }
    }
  }
  check(results.length, '未获得可显示的 HTTPS 搜索结果，请调整搜索词或稍后重试')
  return results
}

export async function search({ query, limit = 4 }, signal) {
  check(text(query, 300) && query.trim() && !/[\r\n]/.test(query) && Number.isInteger(limit) && limit >= 1 && limit <= 6)
  const data = await request('https://mcp.exa.ai/mcp', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Accept: 'application/json, text/event-stream' },
    body: JSON.stringify({ jsonrpc: '2.0', id: 1, method: 'tools/call', params: {
      name: 'web_search_exa', arguments: { query, numResults: limit },
    } }),
  }, signal, 512000, 'Exa')
  const results = parseResults(data.toString(), limit)
  return {
    text: results.map((x, i) => [String(i + 1) + '. ' + x.title, x.url, x.snippet].join('\n')).join('\n\n'),
    structured: { kind: 'web_search', results },
  }
}
