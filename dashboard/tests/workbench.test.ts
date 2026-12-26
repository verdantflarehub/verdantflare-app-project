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

test('suspended workbench restores the same unsaved retake, requires review on concurrent changes and drops it on lost access', async (t) => {
  const prev = globalThis.window
  const writes = []
  const storage = { getItem: () => null, setItem: (k, v) => writes.push(v) }
  globalThis.window = { localStorage: storage }
  t.after(() => {
    globalThis.window = prev
  })
  const field = (value, n) => ({ value, human: true, version: id(n) })
  const main = { prompt: field('逆光', 3), retake: field('保留走位', 4) }
  const project = {
    project_id: id(1),
    revision_id: id(2),
    head_revision_id: id(2),
    can_write: true,
    manifest: {
      category: 'creative_video',
      name: '森林',
      files: [],
      domain_documents: [],
      extensions: { 'studio.production_format': 'mv', 'studio.workbench': { main } },
    },
  }
  const seen = []
  const ui = renderer({
    read: async (name, args) => {
      seen.push(name)
      if (name === 'project.open') return structuredClone(project)
      throw Error(name)
    },
    capability: async () => [],
  })
  const view = await ui.mount(
    'pages/ProjectBrowser.vue',
    {},
    '/projects?category=creative_video&project=' + id(1) + '&tab=desk',
    { routerView: true },
  )
  t.after(() => view.unmount())
  const back = async () => {
    ui.lifecycle('hidden')
    await view.settle()
    assert.doesNotMatch(view.html(), /补拍只改收尾/)
    ui.lifecycle('active')
    await view.settle()
  }
  await view.fill('choose-skill', '补拍这一镜')
  await view.input('workbench-input', '临时补拍要求')
  await view.input('workbench-input', '')
  await back()
  assert.match(view.html(), /save-workbench/)
  assert.doesNotMatch(view.html(), /临时补拍要求/)
  await view.input('workbench-input', '补拍只改收尾')
  project.revision_id = project.head_revision_id = id(5)
  main.prompt = field('另一端调整镜头', 6)
  await back()
  assert.match(view.html(), /value="补拍只改收尾"/)
  assert.doesNotMatch(view.html(), /这一处已更新/)
  main.retake = field('同事调整走位', 7)
  project.revision_id = project.head_revision_id = id(8)
  await back()
  assert.match(view.html(), /同事调整走位/)
  assert.match(view.html(), /这一处已更新/)
  assert.match(view.html(), /save-workbench"[^>]*disabled/)
  await view.click('keep-input-retake')
  assert.doesNotMatch(view.html(), /这一处已更新/)
  await back()
  assert.match(view.html(), /value="补拍只改收尾"/)
  assert.doesNotMatch(view.html(), /这一处已更新/)
  main.retake = field('改成近景', 9)
  project.revision_id = project.head_revision_id = id(10)
  await back()
  await view.click('use-current-retake')
  assert.doesNotMatch(view.html(), /补拍只改收尾|save-workbench/)
  assert.match(view.html(), /value="改成近景"/)
  await view.input('workbench-input', '补拍只改收尾')
  project.can_write = false
  await back()
  assert.doesNotMatch(view.html(), /补拍只改收尾/)
  project.can_write = true
  await back()
  assert.doesNotMatch(view.html(), /补拍只改收尾/)
  assert.equal(writes.length, 0)
  assert.deepEqual([...new Set(seen)], ['project.open'])
})

test('panorama links the exact production shot and refuses ambiguous, stale and unscoped tasks', async (t) => {
  const project = {
    project_id: id(1),
    revision_id: id(2),
    head_revision_id: id(2),
    manifest: { category: 'ai_short_drama', files: [] },
  }
  const episode = (key) => ({
    key,
    title: key,
    scenes: [{ key: 's1', title: '渡口', shots: [{ key: 'SH003', title: '接绳' }] }],
  })
  const content = { ai_short_drama: { episodes: [episode('ep1'), episode('ep2')] } }
  const row = {
    task_id: 'work',
    generation: 'round',
    input_revision_id: id(2),
    production_revision_id: id(2),
    input_count: 0,
    kind: 'crew',
    target_kind: 'shot',
    stage: 'storyboard',
    target_key: 'SH003',
    scene_key: 's1',
    episode_key: 'ep2',
    phase: 'working',
    brief: '保留风灯',
  }
  const props = {
    project,
    content,
    link: (tab, where) => '/' + [tab, where.view, where.episode, where.scene, where.shot].join('/'),
  }
  const page = {
    project_id: id(1),
    head_revision_id: id(2),
    items: [
      row,
      { ...row, task_id: 'unresolved', episode_key: undefined },
      { ...row, task_id: 'old', production_revision_id: id(5) },
    ],
  }
  const ui = renderer({
    read: async (name, args) => {
      assert.equal(name, 'project.crew_task_list')
      assert.equal(args.project_id, id(1))
      return page
    },
  })
  const view = await ui.mount('components/ProjectCrewProgress.vue', props)
  try {
    assert.match(view.html(), /href="\/production\/boards\/ep2\/s1\/SH003"/)
    assert.equal(view.html().split('href=').length, 2)
  } finally {
    view.unmount()
  }
  const old = renderer({ read: async () => ({ items: [{ ...row, production_revision_id: undefined }] }) })
  const legacy = await old.mount('components/ProjectCrewProgress.vue', props)
  try {
    assert.match(legacy.html(), /保留风灯/)
    assert.doesNotMatch(legacy.html(), /href=/)
  } finally {
    legacy.unmount()
  }
})

test('the workbench resumes the selected formal shot without opening a different scene or generating directly', async (t) => {
  const prev = globalThis.window
  globalThis.window = { localStorage: { getItem: () => null } }
  t.after(() => {
    globalThis.window = prev
  })
  const shot = (key) => ({ key, title: key, reference_file_ids: [], result_file_ids: [] })
  const episode = (key) => ({
    key,
    title: key,
    scenes: [{ key: 's1', title: '渡口', shots: [shot('SH003'), shot('SH004')] }],
  })
  const project = {
    project_id: id(1),
    revision_id: id(2),
    head_revision_id: id(2),
    can_write: true,
    manifest: {
      category: 'ai_short_drama',
      name: '灯影',
      files: [],
      domain_documents: [{ document_type: 'project-content' }],
    },
  }
  const testReader = {
    projectID: id(1),
    project,
    content: {
      ai_short_drama: {
        episodes: [episode('ep1'), episode('ep2')],
        globals: [],
        deliverables: [],
        usages: [],
        continuity: [],
      },
    },
    dispose() {},
  }
  const ui = renderer()
  const view = await ui.mount(
    'pages/ProjectBrowser.vue',
    { testReader },
    '/ai_short_drama/' + id(1) + '/desk',
    { routerView: true },
  )
  t.after(() => view.unmount())
  await view.click('object-shot/ep2/s1/SH004')
  assert.ok(view.html().includes('/production/shots/ep2/s1/SH004'), view.html().slice(-860))
  assert.doesNotMatch(view.html(), /生成视频|生成模型/)
})

test('SH003 keeps the current take but cannot adopt or directly select an obsolete preview', async (t) => {
  const prev = globalThis.window
  globalThis.window = { localStorage: { getItem: () => null } }
  t.after(() => { globalThis.window = prev })
  const files = ['chosen.mp4', 'workbench/candidate/late.mp4'].map((path, i) => ({
    file_id: id(i + 4), path, content_ref: { version_id: id(i + 6) },
  }))
  const field = (value, version) => ({ value, version: id(version), human: true })
  const selected = {
    ...field(id(4), 9), file_version: id(6),
    suggestions: [{ id: id(12), value: id(5), file_version: id(7), base: id(9), reason: '补拍', impact: '本镜' }],
  }
  const row: any = {
    title: field('SH003', 14), prompt: field('雨夜', 8), lighting: field('亮灯', 10),
    selected, candidate: { ...field(id(5), 13), file_version: id(7) },
  }
  const inputs = inputVersions('ai_short_drama', row)
  assert.equal(inputs, id(8) + '||' + id(9) + '|||||' + id(10) + '||')
  row.generation = { ...field('', 11), candidate_inputs: { [id(7)]: inputs } }
  const board = { 'shot/SH003': row, 'shot/SH004': { lighting: field('提前灭灯', 20) } }
  const project = {
    project_id: id(1), revision_id: id(2), head_revision_id: id(2), can_write: true,
    manifest: { category: 'ai_short_drama', domain_documents: [], files, extensions: { 'studio.workbench': board } },
  }
  const ui = renderer({ capability: async () => [] })
  async function check(stale) {
    const view = await ui.mount('components/ProjectWorkbench.vue',
      { reader: { project }, page: 'desk', focus: 'shot/SH003', link: () => '/projects' },
      '/projects', { routerView: true })
    try {
      await view.fill('preview-version', id(5))
      const html = view.html()
      assert.match(html, /已选用 · chosen.mp4/)
      assert.match(html, /预览 · workbench\/candidate\/late.mp4/)
      assert.equal(html.includes('选用当前版本'), !stale)
      assert.equal(html.includes('采用这一处'), !stale)
      assert.equal(html.includes('此版本仅供对照'), stale)
    } finally { view.unmount() }
  }
  await check(false)
  board['shot/SH004'].lighting = field('改后景', 21)
  await check(false)
  row.lighting = field('提前灭灯', 22)
  await check(true)
  row.lighting = field('亮灯', 10)
  row.retake = field('', 23)
  await check(true)
  delete row.retake
  delete row.generation.candidate_inputs
  await check(true)
})
