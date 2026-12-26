import test from 'node:test'
import assert from 'node:assert/strict'
import {
  generationPrompt,
  inputVersions,
  replaceSelection,
  orderWorkbench,
  verifyWorkbench,
  workbench,
} from '../src/platform/workbench.ts'
import { formatGroups } from '../src/platform/project-create.ts'
import { inDirectory } from '../src/platform/project-management.ts'
const id = (n: number) => '01900000-0000-7000-8000-' + String(n).padStart(12, '0')
test('all production forms and legacy directories', () => {
  let count = 0
  for (const [category, formats] of Object.entries(formatGroups)) {
    for (const production_format of formats) {
      assert.ok(inDirectory({ category, production_format }, category, '', production_format))
      assert.ok(!inDirectory({ category, production_format }, category, '', 'other'))
      count++
    }
  }
  assert.equal(count, 18)
  assert.ok(inDirectory({ category: 'video' }, 'creative_video', '', ''))
  assert.ok(inDirectory({ category: 'ai_short_drama' }, 'ai_short_drama', '', 'short_drama'))
})
test('preview reflects the updated shooting sheet and preserves explicit retake instructions', () => {
  const row = {
    prompt: 'test',
    lighting: '保留',
    retake: '保留原走位',
    requirement: '仅用于检查',
    plan: '安排',
  }
  const read = (k) => row[k] || ''
  assert.equal(generationPrompt('creative_video', read), 'test\n灯光 · 保留\n补拍要求 · 保留原走位')
  row.lighting = '灭灯'
  assert.equal(generationPrompt('creative_video', read), 'test\n灯光 · 灭灯\n补拍要求 · 保留原走位')
  assert.equal(
    generationPrompt('music', (k) => ({ prompt: '风格', lyrics: '单独提交', mix: '混音' })[k] || ''),
    '风格\n混音要求 · 混音',
  )
  const version = (v) => inputVersions('creative_video', v)
  assert.equal(version({}), version({ generation: { version: id(1) } }))
  assert.notEqual(version({}), version({ retake: { version: id(1) } }))
})
test('script edits only the chosen occurrence and rejects drift', () => {
  const range = { start: 3, end: 5, text: '台词' }
  assert.equal(replaceSelection('台词。台词。', range, '改句'), '台词。改句。')
  assert.throws(() => replaceSelection('台词。新句。', range, '改句'))
})
test('readback and recovery protect manual clears and fixed versions', () => {
  const op = { action: 'edit', object: 'main', field: 'prompt', value: '', base: id(1) }
  assert.throws(() => orderWorkbench([op, op]))
  const row = { prompt: { value: '', version: id(2), human: true } }
  const project = { manifest: { extensions: { 'studio.workbench': { main: row } } } }
  verifyWorkbench(project, [op], id(2))
  assert.throws(() => verifyWorkbench(project, [{ ...op, value: 'unexpected' }], id(2)))
  verifyWorkbench(
    project,
    [{ action: 'keep', object: 'main', field: 'prompt', base: id(2), suggestion: id(3) }],
    id(4),
  )
  assert.throws(() =>
    workbench({ manifest: { extensions: { 'studio.workbench': { main: { prompt: {} } } } } }),
  )
})

import { renderer } from './vue-render.ts'
test('real project components render all 18 formats, retain retake text and isolate review notes', async (t) => {
  const prev = globalThis.window,
    localStorage = { getItem: () => null }
  globalThis.window = { localStorage }
  globalThis.localStorage = localStorage
  t.after(() => {
    globalThis.window = prev
    delete globalThis.localStorage
  })
  const ui = renderer({
    read: async () => ({ items: [] }),
    request: async () => ({ status: 503 }),
    capability: async () => [],
  })
  const field = (value) => ({ value, human: true, version: id(3) })
  for (const [category, formats] of Object.entries(formatGroups)) {
    for (const form of formats) {
      const fields = {
        prompt: field('手写内容'),
        retake: field('手写补拍要求'),
        continuity: field('接戏检查内容'),
      }
      const project = {
        project_id: id(1),
        revision_id: id(2),
        head_revision_id: id(2),
        can_write: true,
        manifest: {
          category,
          files: [],
          domain_documents: [],
          extensions: { 'studio.production_format': form, 'studio.workbench': { main: fields } },
        },
      }
      const props = { page: 'desk', reader: { project }, focus: 'main', link: () => '/projects' }
      const view = await ui.mount('components/ProjectWorkbench.vue', props, '/projects', { routerView: true })
      try {
        assert.match(view.html(), /手写内容/)
        if (form === 'mv') {
          await view.fill('choose-skill', '检查前后镜')
          assert.match(view.html(), /value="接戏检查内容"/)
          await view.click('prepare-retake')
          assert.match(view.html(), /value="手写补拍要求"/)
          assert.doesNotMatch(view.html(), /value="接戏检查内容"/)
        }
      } finally {
        view.unmount()
      }
      if (form === formats[0])
        for (const page of ['panorama', 'assets']) {
          const other = await ui.mount('components/ProjectWorkbench.vue', { ...props, page }, '/projects', {
            routerView: true,
          })
          try {
            assert.match(other.html(), page === 'assets' ? /归档与引用/ : /制作过程/)
          } finally {
            other.unmount()
          }
        }
    }
  }
  assert.doesNotMatch(
    ui.css().split('/* Approved Studio market theme tokens')[1]?.split('.workbench').slice(1).join('') || '',
    /var\(--studio-(canvas|field)\)/,
  )
})

test('preflight rejection releases the button but a lost reply keeps only the original query', async (t) => {
  const prev = globalThis.window,
    store = new Map()
  globalThis.localStorage = {
    getItem: (k) => store.get(k) ?? null,
    setItem: (k, v) => store.set(k, v),
    removeItem: (k) => store.delete(k),
  }
  globalThis.window = { localStorage, confirm: () => true }
  t.after(() => {
    globalThis.window = prev
    delete globalThis.localStorage
  })
  let sends = 0,
    original
  const ui = renderer({
    capability: async (name, req) => {
      assert.equal(name, 'project.creation')
      if (req.action === 'catalog')
        return [
          {
            label: '演示',
            model: 'test',
            path: 'test',
            mode: 'text_to_video',
            personalBlockers: [],
            aspectRatios: ['16:9'],
            resolutions: [],
            qualityProfiles: [],
          },
        ]
      if (req.action === 'submit') {
        sends++
        if (sends === 1) return { status: 'not_sent', intentId: req.intentId }
        original = req.intentId
        throw Error('timeout')
      }
      assert.equal(req.intentId, original)
      return { status: 'running', taskId: 'task' }
    },
  })
  const props = {
    project: { project_id: id(1), revision_id: id(2), manifest: { category: 'creative_video', files: [] } },
    object: 'main',
    medium: 'video',
    disabled: false,
    fields: { prompt: { value: '测试', version: id(3), human: true } },
  }
  const view = await ui.mount('components/WorkbenchGeneration.vue', props)
  t.after(() => view.unmount())
  await view.click('generate')
  assert.match(view.html(), /未提交/)
  assert.equal(store.size, 0)
  await view.click('generate')
  assert.doesNotMatch(view.html(), /data-testid="generate"/)
  assert.equal(JSON.parse([...store.values()][0]).intentId, original)
  await view.click('query-generation')
  assert.match(view.html(), /生成中/)
  assert.equal(sends, 2)
})

test('preview compares against the fixed selection, download stays on the chosen version', async (t) => {
  const prev = globalThis.window
  globalThis.window = { localStorage: { getItem: () => null } }
  t.after(() => {
    globalThis.window = prev
  })
  const ui = renderer({ capability: async () => [] })
  const files = ['chosen.png', 'draft.png'].map((path, i) => ({
    file_id: id(i + 4),
    path,
    content_ref: { version_id: id(i + 6) },
  }))
  const field = (i) => ({
    value: files[i].file_id,
    file_version: files[i].content_ref.version_id,
    human: true,
    version: id(3),
  })
  const main = { selected: field(0), candidate: field(1) }
  const project = {
    project_id: id(1),
    revision_id: id(2),
    head_revision_id: id(2),
    can_write: false,
    manifest: {
      category: 'image',
      domain_documents: [],
      files,
      extensions: { 'studio.workbench': { main } },
    },
  }
  const props = { reader: { project }, page: 'desk', focus: 'main', link: () => '/projects' }
  const mount = () => ui.mount('components/ProjectWorkbench.vue', props, '/projects', { routerView: true })
  const view = await mount()
  try {
    await view.fill('preview-version', files[1].file_id)
    assert.match(view.html(), /预览 · draft.png/)
    assert.match(view.html(), /已选用 · chosen.png/)
    assert.match(view.html(), /download-selected[^>]+title="chosen.png"/)
    assert.doesNotMatch(view.html(), /选用当前版本/)
  } finally {
    view.unmount()
  }
  main.selected.file_version = id(9)
  const stale = await mount()
  try {
    assert.doesNotMatch(stale.html(), /download-selected/)
  } finally {
    stale.unmount()
  }
})
