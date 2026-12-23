import { describe, it, expect } from 'vitest'
import { mount } from '@vue/test-utils'
import { defineComponent, ref } from 'vue'
import ToolFields from '../../src/views/ai/ToolFields.vue'
import { toolArguments, actionSummary } from '../../src/toolFields'
import { parseActionResult } from '../../src/toolResults'
import type { ExtensionInfo } from '../../src/ai'

const browser: ExtensionInfo = {
  protocol: 'browser',
  name: 'Web',
  version: '1',
  runtime: 'Chromium',
  hosts: ['playwright.dev'],
  readFiles: false,
  writeFiles: false,
}
function render(ext: ExtensionInfo) {
  const fields = ref<Record<string, string>>({})
  const wrapper = mount(
    defineComponent({
      components: { ToolFields },
      setup: () => ({ fields, ext }),
      template: '<ToolFields v-model="fields" :params="{}" :extension="ext"/>',
    }),
  )
  return { wrapper, fields }
}
describe('审批工具', () => {
  it('网页步骤按显示顺序提交，切换操作去除旧的输入内容', async () => {
    const { wrapper, fields } = render(browser)
    await wrapper.find('.action-fields button').trigger('click')
    expect(fields.value.url).toBe('https://playwright.dev/')
    const ops = () => JSON.parse(fields.value.steps)
    expect(ops().map((x: { action: string }) => x.action)).toEqual(['click', 'read'])
    await wrapper.findAll('.step')[1].find('button').trigger('click')
    expect(ops()[0]).toEqual({ action: 'read', selector: 'h1' })
    await wrapper.find('select[name=action]').setValue('fill')
    await wrapper.find('input[name=value]').setValue('docs')
    expect(ops()[0].value).toBe('docs')
    await wrapper.find('select[name=action]').setValue('wait')
    expect(ops()[0]).toEqual({ action: 'wait', selector: 'h1' })
    expect(wrapper.find('input[name=value]').exists()).toBe(false)
  })
  it('命令不会混入说明字段，标准输入保留空行', async () => {
    const ext: ExtensionInfo = { ...browser, protocol: 'sandbox', runtime: 'Docker' }
    const { wrapper, fields } = render(ext)
    await wrapper.find('select').setValue('sh')
    await wrapper.find('textarea[name=code]').setValue('wc -l\n')
    await wrapper.find('textarea[name=stdin]').setValue('\n\n')
    expect(actionSummary(ext, fields.value)).not.toContain('wc -l')
    expect(
      toolArguments(
        { code: { type: 'string', required: true }, stdin: { type: 'string' } },
        fields.value,
        ext,
      ),
    ).toEqual({ code: 'wc -l\n', stdin: '\n\n' })
  })
  it('公开来源仅允许有效的 HTTPS 页面', () => {
    for (const url of [
      'javascript:alert(1)',
      'file:///x',
      'http://docs.python.org/',
      'https://user@docs.python.org/',
      'https://127.0.0.1/',
      'https://name.internal/',
      '//docs.python.org/',
    ]) {
      expect(parseActionResult({ kind: 'web_search', results: [{ title: 'site', url }] })).toBeUndefined()
      expect(parseActionResult({ kind: 'browser', url, trace: [] })).toBeUndefined()
    }
    expect(
      parseActionResult({
        kind: 'web_search',
        results: [{ title: 'site', url: 'https://docs.python.org/' }],
      }),
    ).toMatchObject({ sources: [{ host: 'docs.python.org' }] })
    expect(
      parseActionResult({
        kind: 'browser',
        url: 'https://docs.python.org/',
        trace: [{ action: 'unexpected', selector: 'h1' }],
      }),
    ).toBeUndefined()
  })
})

describe('项目操作和跨站回执', () => {
  it('只显示已核对的文件元数据，保留会话标志', () => {
    const upload = {
      action: 'upload',
      selector: '#report',
      file: 'report.txt',
      bytes: 36,
      sha256: 'a'.repeat(64),
      destination: 'https://files.example/submit',
    }
    const result = {
      kind: 'browser',
      url: upload.destination,
      visits: [{ restored: true }],
      trace: [{ action: 'open', selector: 'files.example' }, upload],
    }
    expect(parseActionResult(result)).toMatchObject({
      restored: true,
      upload: { file: 'report.txt', bytes: 36, sha256: upload.sha256 },
    })
    for (const invalid of [
      { bytes: 0 },
      { sha256: 'bad' },
      { destination: 'http://files.example/' },
      { destination: 'https://a:b@files.example/' },
    ]) {
      expect(parseActionResult({ ...result, trace: [{ ...upload, ...invalid }] })).toBeUndefined()
    }
    expect(parseActionResult({ ...result, trace: [upload, upload] })).toBeUndefined()
  })
  it('传递脚本标识与参数，不混入旧的内联代码', () => {
    const script = 'demo@1:scripts/check.py'
    const args = toolArguments(
      {
        script: { type: 'string' },
        code: { type: 'string' },
        argv: { type: 'array' },
        language: { type: 'string' },
        project: { type: 'string' },
      },
      { script, code: '', language: '', argv: '["--file","report.txt"]', project: 'project@4' },
      { ...browser, protocol: 'sandbox', workspace: {} },
    )
    expect(args).toEqual({ script, project: 'project@4', argv: ['--file', 'report.txt'] })
  })
})
