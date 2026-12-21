import { test, expect } from './fixture'
import type { Page } from '@playwright/test'
import { wave } from '../../src/speech'

async function scenario(page: Page) {
  const audio = Buffer.from(wave([new Float32Array(8000)], 16000))
  const messages: { question: string; creation?: { confirm: boolean; provider: string } }[] = []
  const sounds: {
    provider: string
    voice?: string
    runId?: number
    file?: { data: string }
    prompt: string
  }[] = []
  await page.addInitScript(() => {
    Object.defineProperty(window, 'EventSource', { value: undefined })
    Object.defineProperty(navigator.mediaDevices, 'getUserMedia', {
      value: async () => {
        const ac = new AudioContext()
        await ac.resume()
        const dest = ac.createMediaStreamDestination(),
          osc = ac.createOscillator(),
          gain = ac.createGain()
        osc.connect(gain).connect(dest)
        gain.gain.value = 0.25
        osc.start()
        gain.gain.setValueAtTime(0, ac.currentTime + 1.2)
        const target = document.body.dataset
        target.captured = String(Number(target.captured || 0) + 1)
        const track = dest.stream.getAudioTracks()[0],
          stop = track.stop.bind(track)
        track.stop = () => {
          stop()
          osc.stop()
          void ac.close()
          target.released = String(Number(target.released || 0) + 1)
        }
        return dest.stream
      },
    })
  })
  await page.route('**/api/ai/agents', async (route) => {
    const response = await route.fetch(),
      data = await response.json()
    const a = data.items.find((x: { code: string }) => x.code === 'analyst')
    Object.assign(a.skills[0], {
      kind: 'chat',
      requiresReview: false,
      attach: true,
      models: [{ id: a.modelId, name: '测试', modalities: ['image'] }],
    })
    await route.fulfill({ response, json: data })
  })
  await page.route('**/api/ai/media?providers=1', (route) =>
    route.fulfill({
      json: {
        providers: [
          { alias: 'draw', name: '绘图', kind: 'image' },
          { alias: 'read', name: '配音', kind: 'tts', voices: ['qing', 'mei'] },
          { alias: 'hear', name: '转写', kind: 'stt' },
        ],
      },
    }),
  )
  await page.route('**/api/ai/media', async (route) => {
    const data = route.request().postDataJSON()
    sounds.push(data)
    await route.fulfill({ json: { id: data.provider === 'read' ? 91 : 92, state: 'succeeded' } })
  })
  await page.route('**/api/ai/media/92/file', (route) =>
    route.fulfill({ contentType: 'text/plain', body: '语音问候' }),
  )
  await page.route('**/api/ai/media/91/file', (route) =>
    route.fulfill({ contentType: 'audio/wav', body: audio }),
  )
  await page.route('**/api/ai/media/81/file', (route) =>
    route.fulfill({
      contentType: 'image/png',
      body: Buffer.from(
        'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=',
        'base64',
      ),
    }),
  )
  let polls = 0
  await page.route('**/api/ai/media/81', (route) =>
    route.fulfill({
      json: {
        id: 81,
        runId: 1001,
        kind: 'image',
        state: ++polls === 1 ? 'queued' : 'succeeded',
        mime: 'image/png',
        filename: 'flower.png',
      },
    }),
  )
  await page.route('**/api/ai/agents/*/activity?*', (route) => route.fulfill({ json: [] }))
  await page.route('**/api/ai/threads/991/queue', (route) =>
    route.fulfill({ json: { latest: 1001, items: [] } }),
  )
  const queued = () => ({
    id: 1001,
    threadId: 991,
    state: 'queued',
    agentName: '测试',
    kind: 'chat',
    createdAt: new Date().toISOString(),
    artifactKind: messages[0]?.creation ? 'image' : undefined,
  })
  await page.route('**/api/ai/agents/*/run', async (route) => {
    messages.push(route.request().postDataJSON())
    await route.fulfill({ json: queued() })
  })
  await page.route('**/api/ai/runs/1001', async (route) => {
    await route.fulfill({
      json: {
        run: { ...queued(), state: 'succeeded', artifactId: messages[0].creation ? 81 : undefined },
        answer: { text: '你好，欢迎来到知衡' },
        question: messages[0].question,
      },
    })
  })
  await page.goto('/agents')
  return { sounds, messages }
}
test('对话创作先确认再从排队卡片切换到可预览作品', async ({ page }) => {
  const { messages } = await scenario(page)
  await page.getByRole('button', { name: '本轮创作' }).click()
  await page.getByLabel('本轮创作服务').selectOption('draw')
  await page.getByLabel('发给数字员工').fill('单朵玫瑰')
  await page.getByLabel('发送问题').click()
  const confirm = page.getByRole('button', { name: '确认创作' })
  await expect(confirm).toBeVisible()
  expect(messages).toHaveLength(0)
  await confirm.click()
  const card = page.getByLabel('本轮作品')
  await expect(card).toContainText('排队中')
  expect(messages[0]).toMatchObject({ creation: { provider: 'draw', confirm: true } })
  await expect(card.getByAltText('本轮生成的图片')).toBeVisible()
  await card.getByText(/预览及下载/).click()
  await expect(page.getByRole('dialog').locator('img')).toBeVisible()
})
test('合成麦克风验证按住转写、连续对话、逐轮朗读及关闭收音', async ({ page }) => {
  const { sounds, messages } = await scenario(page)
  const button = (name: string) => page.getByRole('button', { name, exact: true })
  await button('语音').click()
  const consent = page.getByLabel(/同意使用所选内网语音服务/)
  const press = button('按住说话')
  await expect(press).toBeDisabled()
  await page.getByLabel('朗读音色').selectOption('mei')
  await button('试听音色').click()
  await button('确认朗读').click()
  await expect.poll(() => sounds[0]?.voice).toBe('mei')
  await expect(consent).toBeVisible()
  await expect(consent).not.toBeChecked()
  await consent.check()
  await press.hover()
  await page.mouse.down()
  await expect(page.getByText(/松开结束录音/)).toBeVisible()
  await expect
    .poll(() => page.getByLabel('输入音量').evaluate((e) => Number(e.getAttribute('value'))))
    .toBeGreaterThan(0)
  await page.waitForTimeout(350)
  await page.mouse.up()
  const draft = page.getByLabel('发给数字员工')
  await expect(draft).toHaveValue('语音问候')
  expect(messages).toHaveLength(0)
  const pcm = Buffer.from(sounds[1].file!.data, 'base64')
  expect(pcm.toString('ascii', 0, 4)).toBe('RIFF')
  expect(pcm.readUInt32LE(24)).toBe(16000)
  expect(pcm.byteLength).toBeGreaterThan(4400)
  await draft.fill('')
  await button('连续对话').click()
  await button('开始连续对话').click()
  await expect.poll(() => sounds[3]?.prompt).toBe('你好，欢迎来到知衡')
  expect(messages[0].question).toBe('语音问候')
  expect(sounds[3].runId).toBe(1001)
  await expect(page.locator('body')).toHaveAttribute('data-captured', '3')
  await button('停止语音').click()
  await expect(page.locator('body')).toHaveAttribute('data-released', '3')
  await expect(button('朗读回答')).toBeEnabled()
  await button('朗读回答').click()
  await expect.poll(() => sounds.length).toBe(5)
  expect(sounds[4]).toMatchObject({ provider: 'read', voice: 'mei', runId: 1001 })
  await page.keyboard.press('Escape')
  await expect(button('语音')).toBeVisible()
})
