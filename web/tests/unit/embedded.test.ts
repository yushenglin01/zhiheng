import { describe, it, expect } from 'vitest'
import { sender, siteId, snippet } from '../../src/embedded'
describe('private frame', () => {
  it('requires the expected window, origin, message type, site and one-time nonce', () => {
    const origin = 'https://intra.example'
    const data = { type: 'zh-access', site: 'analyst', nonce: 'n' }
    const event = new MessageEvent('message', { origin, data, source: window })
    const accept = (e: MessageEvent) => sender(e, window, origin, data.type, data.site, data.nonce)
    expect(accept(event)).toBe(true)
    expect(accept(new MessageEvent('message', { origin, data }))).toBe(false)
    expect(accept(new MessageEvent('message', { origin: origin + '.invalid', data, source: window }))).toBe(
      false,
    )
    for (const k of ['type', 'site', 'nonce']) {
      expect(
        accept(new MessageEvent('message', { origin, source: window, data: { ...data, [k]: 'other' } })),
      ).toBe(false)
    }
  })
  it('embeds only an approved site identifier', () => {
    expect(siteId.test('finance_1')).toBe(true)
    expect(siteId.test('finance?q=secret')).toBe(false)
    expect(snippet('https://platform', 'finance_1')).toBe(
      '<script defer src="https://platform/zh-chat.js" data-site="finance_1"></script>',
    )
  })
})
