import { afterEach, expect, test, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { shallowMount } from '@vue/test-utils'
import { defaults, insights, type Analysis } from '../../src/insights'
import { useWorkspace } from '../../src/stores/workspace'
import type { Metric } from '../../src/types'
import DashboardInsights from '../../src/components/DashboardInsights.vue'
afterEach(() => {
  vi.restoreAllMocks()
  vi.useRealTimers()
})
for (const [mode, hidden, pending, running] of [
  ['idle', false, false, false],
  ['scheduled', false, true, false],
  ['background', true, true, false],
  ['running', false, true, true],
  ['due', false, true, false],
] as const) {
  test('dashboard monitor polling over five minutes: ' + mode, async () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-12-25T18:00:00+08:00'))
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(hidden)
    setActivePinia(createPinia())
    const ws = useWorkspace()
    vi.spyOn(ws, 'can').mockReturnValue(true)
    const request = vi.spyOn(insights, 'list').mockResolvedValue([
      {
        id: 1,
        dashboardId: 8,
        version: 1,
        enabled: true,
        pending,
        running,
        name: '净回款',
        title: '当月回款',
        policy: defaults('s1_net'),
        schedule: '09:00',
        history: [],
        nextRunAt: mode === 'due' || running ? '2026-12-25T17:59:00+08:00' : '2026-12-26T09:00:00+08:00',
      },
    ])
    vi.spyOn(insights, 'analyze').mockResolvedValue({} as Analysis)
    const w = shallowMount(DashboardInsights, {
      props: {
        entry: { id: 8, generation: 1, rolling: true, title: '当月回款', updatedAt: '', count: 1 },
        sources: [],
        metrics: [{ key: 's1_net', name: '净回款', unit: '元' } as Metric],
        initial: 's1_net',
      },
    })
    await vi.advanceTimersByTimeAsync(0)
    expect(request).toHaveBeenCalledTimes(1)
    request.mockClear()
    await vi.advanceTimersByTimeAsync(300000)

    expect(request).toHaveBeenCalledTimes(mode === 'running' || mode === 'due' ? 85 : hidden ? 0 : 10)
    if (hidden) {
      vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
      document.dispatchEvent(new Event('visibilitychange'))
      await vi.advanceTimersByTimeAsync(0)
      expect(request).toHaveBeenCalledTimes(1)
    }
    w.unmount()
    request.mockClear()
    document.dispatchEvent(new Event('visibilitychange'))
    await vi.advanceTimersByTimeAsync(300000)
    expect(request).not.toHaveBeenCalled()
  })
}
