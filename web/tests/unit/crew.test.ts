import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { teams, type Board } from '../../src/boards'
import { lab } from '../../src/lab'
import CrewStart from '../../src/views/ai/CrewStart.vue'
import TeamDocument from '../../src/views/ai/TeamDocument.vue'
import CrewProgress from '../../src/views/ai/CrewProgress.vue'

vi.mock('../../src/stores/workspace', () => ({ useWorkspace: () => ({ can: () => true }) }))
const modal = { template: '<div><slot/><slot name="footer"/></div>' }
afterEach(() => vi.restoreAllMocks())

describe('自主协作', () => {
  it('修改目标和工具后须重新授权，失败重交使用同一请求号', async () => {
    vi.spyOn(teams, 'crewOptions').mockResolvedValue({
      allowed: true,
      models: [{ id: 3, name: '示例模型' }],
      tools: [{ skillId: 4, name: '脚本执行', kind: 'sandbox' }],
      maxActions: 6,
    })
    const submit = vi
      .spyOn(teams, 'formCrew')
      .mockRejectedValueOnce(new Error('临时错误'))
      .mockResolvedValue({ id: 12 } as Board)
    const wrapper = mount(CrewStart, { global: { stubs: { Modal: modal } } })
    await flushPromises()
    await wrapper.get('textarea').setValue('合成数据')
    const [tool, confirm] = wrapper.findAll('input')
    expect(tool.element.checked).toBe(false)
    await confirm.setValue(true)
    await tool.setValue(true)
    expect(confirm.element.checked).toBe(false)
    await wrapper.get('form').trigger('submit')
    expect(submit).not.toHaveBeenCalled()
    await confirm.setValue(true)
    await wrapper.get('textarea').setValue('复算合成数据')
    expect(confirm.element.checked).toBe(false)
    await confirm.setValue(true)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(submit.mock.calls[0][0]).toEqual(submit.mock.calls[1][0])
    expect(submit.mock.calls[0][0]).toMatchObject({
      modelId: 3,
      goal: '复算合成数据',
      tools: [4],
      share: true,
    })
    expect(wrapper.emitted('opened')).toEqual([[12]])
  })
  it('新增工具保留已选项目，撤销网页工具后丢弃会话和上传授权', async () => {
    const target = 'https://files.example/submit'
    const script = 'stats@2:scripts/stats.py'
    vi.spyOn(teams, 'crewOptions').mockResolvedValue({
      allowed: true,
      models: [{ id: 3, name: '模型' }],
      tools: [
        {
          skillId: 2,
          kind: 'sandbox',
          name: '项目执行员',
          workspace: { wheels: { 'example==1': 'a', 'example==2': 'b' } },
        },
        {
          skillId: 4,
          kind: 'browser',
          name: '跨站网页',
          workspace: { sessionHosts: ['work.example'], uploadTargets: [target] },
        },
      ],
    })
    vi.spyOn(lab, 'list').mockResolvedValue({
      projects: [
        {
          id: 5,
          key: 'demo@2',
          code: 'demo',
          name: '合成',
          files: [],
          packages: {},
          revision: 2,
          lastRun: 0,
        },
      ],
      scripts: [{ name: '统计', key: script, file: 'scripts/stats.py', source: 'print(2)', sha256: 'a' }],
      upload: true,
      project: true,
      session: true,
    })
    const send = vi.spyOn(teams, 'formCrew').mockResolvedValue({ id: 7 } as Board)
    const w = mount(CrewStart, { global: { stubs: { Modal: modal } } })
    await flushPromises()
    await w.get('textarea').setValue('合成任务')
    const [code, web, consent] = w.findAll('input[type=checkbox]')
    await code.setValue(true)
    await flushPromises()
    await w.get('select[name=project]').setValue('demo@2')
    const choices = w.findAll('.resources input[type=checkbox]')
    await choices[0].setValue(true)
    await choices[1].setValue(true)
    expect((choices[0].element as HTMLInputElement).checked).toBe(false)
    await w.get('select[name=script]').setValue(script)
    await web.setValue(true)
    expect((w.get('select[name=project]').element as HTMLSelectElement).value).toBe('demo@2')
    await w.get('input[name=profile]').setValue('demo')
    await w.get('input[name=upload]').setValue('report.txt')
    await w.get('select[name=destination]').setValue(target)
    await consent.setValue(true)
    await web.setValue(false)
    expect((consent.element as HTMLInputElement).checked).toBe(false)
    expect(w.find('input[name=profile]').exists()).toBe(false)
    await consent.setValue(true)
    await w.get('form').trigger('submit')
    expect(send.mock.calls[0][0].assets).toEqual({ project: 'demo@2', packages: 'example==2', script })
  })
  it('格式化文件名和引用并保留转义', () => {
    const w = mount(TeamDocument, {
      props: {
        answer: {
          text: '',
          brief: [
            { kind: 'quote', text: '合成工单' },
            { kind: 'paragraph', text: '`report.txt` 和 `<img src=x>`' },
          ],
        },
      },
    })
    expect(w.get('blockquote').text()).toBe('合成工单')
    expect(w.get('code').text()).toBe('report.txt')
    expect(w.find('img').exists()).toBe(false)
  })
  it('无员工创建范围时不显示任务输入', async () => {
    vi.spyOn(teams, 'crewOptions').mockResolvedValue({ allowed: false })
    const wrapper = mount(CrewStart, { global: { stubs: { Modal: modal } } })
    await flushPromises()
    expect(wrapper.find('textarea').exists()).toBe(false)
    expect(wrapper.get('button[type=submit]').element.hasAttribute('disabled')).toBe(true)
  })
  it('正文只展示转义文字和表格，不加载模型提供的 HTML', () => {
    const w = mount(TeamDocument, {
      props: {
        answer: {
          text: 'raw',
          brief: [
            { kind: 'title', text: '报告' },
            {
              kind: 'table',
              rows: [
                ['原因', '通过率'],
                ['<img src=x>', '**80%**'],
              ],
            },
            { kind: 'code', text: '<script>alert(1)</' + 'script>' },
          ],
        },
      },
    })
    expect(w.get('h2').text()).toBe('报告')
    expect(w.get('td strong').text()).toBe('80%')
    expect(w.get('td').text()).toBe('<img src=x>')
    expect(w.find('img,script').exists()).toBe(false)
  })
  it('复核之前和暂停时不提供下载', async () => {
    const board = {
      state: 'working',
      steps: [],
      planning: { crew: { staff: [], revisions: 1 }, phase: 'review' },
    } as unknown as Board
    const w = mount(CrewProgress, { props: { board, answers: { 5: { text: '文稿' } } } })
    expect(w.find('.delivery').exists()).toBe(false)
    const approved = {
      ...board,
      planning: { ...board.planning, crew: { staff: [], revisions: 1, delivery: 5 } },
    } as Board
    await w.setProps({ board: { ...approved, state: 'paused' } })
    expect(w.find('.delivery').exists()).toBe(false)
    await w.setProps({ board: { ...approved, state: 'completed' } })
    expect(w.get('.delivery').text()).toContain('文稿')
    expect(w.findAll('.delivery button')).toHaveLength(4)
  })
})
