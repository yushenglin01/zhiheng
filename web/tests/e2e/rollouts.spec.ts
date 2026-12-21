import { test, expect } from './fixture'
test('灰度入口可指定成员，校验编号后确认切换并回滚', async ({ page, baseURL }) => {
  const root = '/api/ai/rollouts'
  const get = async () =>
    (
      (await (await page.request.get(root)).json()) as {
        code: string
        mode: string
        revision: number
        userIds: number[]
        bookIds: number[]
      }[]
    ).find((f) => f.code === 'chatCreation')!
  await page.goto('/runtime')
  const btn = (name: string) => page.getByRole('button', { name, exact: true })
  await btn('功能灰度').click()
  const initial = await get()
  expect(initial.mode).toBe('all')
  const me = await (await page.request.get('/api/me')).json()
  try {
    const dialog = page.getByRole('dialog', { name: '功能灰度' })
    await dialog.getByRole('button', { name: /对话创作/ }).click()
    const mode = dialog.getByLabel('开放方式')
    await mode.selectOption('selected')
    await expect(btn('保存范围')).toBeDisabled()
    const field = dialog.getByLabel('用户编号')
    await field.fill('1,1')
    await expect(btn('保存范围')).toBeDisabled()
    await field.fill(String(me.user.id))
    await expect(dialog.getByLabel('知识库编号')).toHaveCount(0)
    await btn('保存范围').click()
    await btn('确认调整').click()
    await expect(dialog.getByRole('button', { name: /对话创作.*指定范围/ })).toBeVisible()
    expect((await get()).userIds).toEqual([me.user.id])
    await mode.selectOption('all')
    await btn('保存范围').click()
    await btn('确认调整').click()
    await expect(dialog.getByRole('button', { name: /对话创作.*全部开放/ })).toBeVisible()
    await dialog.getByRole('button', { name: /知识加工/ }).click()
    await mode.selectOption('selected')
    await expect(dialog.getByLabel('知识库编号')).toBeVisible()
  } finally {
    const f = await get()
    if (
      f.mode !== 'all' &&
      f.revision === initial.revision + 1 &&
      f.userIds.length === 1 &&
      f.userIds[0] === me.user.id
    ) {
      expect(
        (
          await page.request.put(root + '/chatCreation', {
            headers: { Origin: baseURL!, 'X-CSRF-Token': me.csrf },
            data: { revision: f.revision, mode: 'all' },
          })
        ).ok(),
      ).toBe(true)
    }
  }
})
