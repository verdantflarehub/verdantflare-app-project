import test from 'node:test'
import assert from 'node:assert/strict'
import {
  generationPrompt,
  inputVersions,
  previewInputsFor,
  previewSelectable,
  replaceSelection,
  shotContext,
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

test('ChatGPT images skip the cost dialog and retain the intent on a lost response', async (t) => {
  const previous = globalThis.localStorage, store = new Map()
  globalThis.localStorage = {
    getItem: (k) => store.get(k) ?? null,
    setItem: (k, v) => store.set(k, v),
    removeItem: (k) => store.delete(k),
  }
  t.after(() => {
    if (previous) globalThis.localStorage = previous
    else delete globalThis.localStorage
  })
  const actions = []
  const ui = renderer({ capability: async (_, req) => {
    actions.push(req.action)
    if (req.action === 'catalog') return [{
      label: 'ChatGPT', model: 'gpt-image-2.6-sunburst', path: 'codex', mode: 'text_to_image',
      personalBlockers: [], aspectRatios: ['1:1'], resolutions: [], qualityProfiles: [],
    }]
    throw Error('timeout')
  } })
  const view = await ui.mount('components/WorkbenchGeneration.vue', {
    project: { project_id: id(1), revision_id: id(2), manifest: { category: 'image', files: [] } },
    object: 'main', medium: 'image', disabled: false,
    fields: { prompt: { value: '试拍', version: id(3) } },
  })
  t.after(() => view.unmount())
  assert.match(view.html(), /生成图片/)
  await view.click('generate')
  assert.deepEqual(actions, ['catalog','submit'])
  assert.equal(store.size, 1)
  assert.doesNotMatch(view.html(), /data-testid="(generate|confirm-cost)"/)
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
      if (req.action === 'quote') return {status:'quoted', projectId:req.projectId, revisionId:req.revisionId, lines:['费用未知（USD）'], uncertain:true}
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
  await view.click('confirm-cost')
  assert.match(view.html(), /未提交/)
  assert.equal(store.size, 0)
  await view.click('generate')
  await view.click('confirm-cost')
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
    can_write: true,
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
    assert.match(legacy.html(), /制作进度与成果/)
    assert.doesNotMatch(legacy.html(), /保留风灯|导演分工/)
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
  assert.doesNotMatch(view.html(), /data-testid="object-shot/)
  await view.input('workbench-input', '第一集的手写动作')
  await view.change('shot-episode','ep2')
  assert.doesNotMatch(view.html(), /第一集的手写动作/)
  await view.click('shot-next')
  await view.input('workbench-input', '第二集的补拍')
  await view.click('shot-previous')
  assert.doesNotMatch(view.html(), /第二集的补拍/)
  await view.change('shot-episode','ep1')
  assert.match(view.html(), /第一集的手写动作/)
  await view.change('shot-episode','ep2')
  await view.click('shot-current')
  await view.click('pick-shot/ep2/s1/SH004')
  assert.match(view.html(), /第二集的补拍/)
  assert.match(view.html(), /data-testid="shot-next"[^>]*disabled/)
  const missing = await ui.render('components/ProjectWorkbench.vue', {
    reader: testReader, focus:'shot/ep2/s1/removed', page:'desk', link:()=>'/projects',
  })
  assert.match(missing,/回分镜重选/)
  assert.doesNotMatch(missing,/data-testid="workbench-input"/)
  assert.equal(project.manifest.extensions, undefined)
  assert.ok(view.html().includes('/production/shots/ep2/s1/SH004'), view.html().slice(-860))
  assert.doesNotMatch(view.html(), /生成视频|生成模型/)
})

test('a saved choice keeps siblings selectable only on the same verified receipt and unchanged picture', async (t) => {
  const prev = globalThis.window
  globalThis.window = { localStorage: { getItem: () => null } }
  t.after(() => { globalThis.window = prev })
  const files = ['one.png', 'two.png'].map((name, i) => ({
    file_id: id(i + 4), path: 'workbench/candidate/' + name, content_ref: { version_id: id(i + 6) },
  }))
  const field = (value, n) => ({ value, version: id(n), human: true })
  const row: any = { prompt: field('灯下', 8), composition: field('近景', 9) }
  const versions = inputVersions('image', row)
  const outputs = files.map(f => ({ artifactId: 'vfa1_' + f.content_ref.version_id, sha256: 'a'.repeat(64) }))
  const result = { taskId: 'imgtask-1234567890123456', revision: id(3), versions, status: 'completed', intentId: id(13), model: 'test', outputs }
  row.generation = { ...field(JSON.stringify(result), 10), candidate_inputs: { [id(6)]: versions, [id(7)]: versions },
    verified_outputs: [id(6), id(7)] }
  row.selected = { ...field(id(4), 11), file_version: id(6) }
  row.candidate = { ...field(id(5), 12), file_version: id(7) }
  const board = { main: row, 'draft/another': {} }
  const project: any = { project_id: id(1), revision_id: id(2), head_revision_id: id(2), can_write: true,
    manifest: { category: 'image', domain_documents: [], files, extensions: { 'studio.workbench': board } } }
  const ui = renderer({ capability: async () => [] })
  async function check(stale) {
    const view = await ui.mount('components/ProjectWorkbench.vue',
      { reader: { project }, page: 'desk', focus: 'main', link: () => '/projects' }, '/projects', { routerView: true })
    try {
      await view.fill('preview-version', id(5))
      const html = view.html()
      assert.match(html, /已选用 · workbench\/candidate\/one.png/)
      assert.match(html, /查看候选 2/)
      assert.equal(html.includes('选用当前版本'), !stale)
      assert.equal(html.includes('此版本仅供对照'), stale)
      assert.equal(html.includes('当前稿与生成时不同'), stale)
    } finally { view.unmount() }
  }
  await check(false)
  row.composition = field('全景', 14)
  await check(true)
  row.composition = field('近景', 9)
  assert.equal(previewSelectable(project, board, 'draft/another', id(5)), false)
  for (const ids of [undefined, [id(6)], [id(7)]]) {
    row.generation.verified_outputs = ids
    assert.equal(previewSelectable(project, board, 'main', id(5)), false)
  }
  row.generation.verified_outputs = [id(6), id(7)]
  row.selected = field('', 15)
  assert.equal(previewSelectable(project, board, 'main', id(5)), false)
})

test('switching between sibling previews still checks the lyrics and the fixed MV mix', () => {
  for (const category of ['music', 'creative_video']) {
    const source = { revision_id: id(4) }
    const project: any = { manifest: { category, extensions: { 'studio.source_work': source },
      files: [6, 7].map(n => ({ file_id: id(n), content_ref: { version_id: id(n+2) } })) } }
    const row: any = { prompt: { version: id(1) }, lyrics: { version: id(2) } }
    const inputs = previewInputsFor(project, row)
    row.generation = { human: true, verified_outputs: [id(8), id(9)], candidate_inputs: { [id(8)]: inputs, [id(9)]: inputs } }
    row.selected = { value: id(6), version: id(10), human: true, file_version: id(8) }
    const allowed = () => previewSelectable(project, { main: row }, 'main', id(7))
    assert.ok(allowed())
    if (category === 'music') row.lyrics.version = id(11)
    else source.revision_id = id(11)
    assert.equal(allowed(), false)
  }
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

test('drama panorama offers the actual storyboard, character and stage progress without an extra overview', async (t) => {
  const prev = globalThis.window
  globalThis.window = { localStorage: { getItem: () => null } }
  t.after(() => { globalThis.window = prev })
  const project = {
    project_id: id(1), revision_id: id(2), head_revision_id: id(2), can_write: true,
    manifest: { name: '渡口', category: 'ai_short_drama', files: [], domain_documents: [],
      extensions: { 'studio.production_format': 'film' } },
  }
  const links = (tab, pos = {}) => '/' + [tab, pos.view].filter(Boolean).join('/')
  const ui = renderer({ read: async () => ({ items: [] }) })
  const view = await ui.mount('components/ProjectWorkbench.vue',
    { page: 'panorama', focus: '', reader: { project }, link: links }, '/projects', { routerView: true })
  t.after(() => view.unmount())
  const html = view.html()
  assert.match(html, /href="\/character"/)
  for (const path of ['/production/boards','/production','/production/quality','/production/editing','/delivery'])
    assert.ok(html.includes('href="' + path + '"'), path)
  assert.match(html, /分镜设计/)
  assert.match(html, /href="\/location"/)
  assert.match(html, /整场分镜/)
  assert.equal(html.match(/href="\/production\/boards"/g)?.length, 2)
  assert.doesNotMatch(html, /分集进度/)
})

test('boards and review open lists while editing preserves the focused shot', async () => {
  const ui = renderer()
  for (const view of ['boards', 'quality', 'editing']) {
    const html = await ui.render('components/drama/DramaStageNav.vue', {
      location: { projectId: id(1), tab: 'production', view, episode: 'e2', scene: 's3', shot: 'SH003', query: {} },
    })
    assert.ok(html.includes('/desk'))
    assert.ok(html.includes('/panorama'))
    assert.ok(html.includes('/production/editing/e2/s3/SH003'))
    for (const stage of ['boards','quality']) {
      assert.ok(html.includes('/production/'+stage+'/e2'))
      assert.ok(!html.includes('/production/'+stage+'/e2/s3/SH003'))
    }
    assert.doesNotMatch(html, /delivery\/e2|music\/e2/)
  }
})

test('VF skill mode retains the model and settings and cannot send a direct generation', async (t) => {
  const prev = globalThis.window, storage = globalThis.localStorage
  const values = new Map()
  globalThis.localStorage = {getItem: k => values.get(k), setItem: (k, v) => values.set(k, v), removeItem: k => values.delete(k)}
  globalThis.window = { localStorage, confirm: () => true }
  t.after(() => { globalThis.window = prev; globalThis.localStorage = storage })
  let catalogs = 0
  const sent = []
  const ui = renderer({ capability: async (_, args) => {
    if (args.action === 'catalog') {
      catalogs++
      return ['one','two'].map(model => ({
        label: model, model, path: model, mode: 'text_to_video', personalBlockers: [],
        aspectRatios: ['16:9','9:16'], resolutions: ['720p','1080p'], qualityProfiles: [], durations: [5,10],
      }))
    }
    if (args.action === 'quote') return {status:'quoted', projectId:args.projectId, revisionId:args.revisionId, lines:['费用未知（USD）'], uncertain:true}
    sent.push(args)
    return { status: 'not_sent', intentId: args.intentId }
  }})
  const project = {
    project_id: id(1), revision_id: id(2), head_revision_id: id(2), can_write: true,
    manifest: { category: 'creative_video', files: [], domain_documents: [],
      extensions: { 'studio.workbench': { main: { prompt: { value: '雨后', version: id(3), human: true } } } } },
  }
  const view = await ui.mount('components/ProjectWorkbench.vue',
    { reader: { project }, page: 'desk', focus: 'main', link: () => '/projects' }, '/projects', { routerView: true })
  t.after(() => view.unmount())
  await view.fill('generation-model', 1)
  await view.fill('generation-aspect', '9:16')
  await view.fill('generation-resolution', '1080p')
  await view.fill('generation-duration', 10)
  await view.fill('choose-skill','检查前后镜')
  await view.click('generate')
  assert.equal(sent.length, 0)
  await view.fill('choose-skill','')
  assert.equal(catalogs, 1)
  await view.click('generate')
  await view.click('confirm-cost')
  assert.equal(sent.length, 1)
  assert.deepEqual([sent[0].model,sent[0].aspectRatio,sent[0].resolution,sent[0].durationSeconds],['two','9:16','1080p',10])
})

test('continuity uses only fixed originals in the same scene and flags missing or replaced media', () => {
  const project = { manifest: { files: [
    { file_id: id(3), path: '开场.mp4', content_ref: { version_id: id(8) } },
    { file_id: id(4), path: '转身.mp4', content_ref: { version_id: id(9) } },
  ] } }
  const current = { key: 'shot/E2/S1/SH003', position: { episode: 'E2', scene: 'S1', shot: 'SH003' } }
  const content = { ai_short_drama: { episodes: [
    { key: 'E1', scenes: [{key:'S1', shots:[{key:'SH003'}, {key:'SH099'}]}] },
    { key: 'E2', scenes: [{key:'S1', shots:[
      {key:'SH002', selected_result_file_id:id(3)}, {key:'SH003', selected_result_file_id:id(4)}, {key:'SH004'},
    ]}] },
  ] } }
  const scope = shotContext(content, current, project, {})
  assert.match(scope, /本镜 SH003 · 转身.mp4/)
  assert.match(scope, /仅对照 SH002 · 开场.mp4/)
  assert.match(scope, /仅对照 SH004 · 待补选原片/)
  assert.doesNotMatch(scope, /SH099/)
  const changed = { [current.key]: { selected: { human:true, value:id(4), file_version:id(7) } } }
  assert.match(shotContext(content, current, project, changed), /本镜 SH003 · 待补选原片/)
  assert.match(shotContext(null, current, project, {}), /尚无可核对的相邻镜顺序/)
})

test('director plan shows the existing roles and leaves dispatch and saving to the user', async (t) => {
  const prev = globalThis.window
  globalThis.window = { localStorage: { getItem: () => null } }
  t.after(() => { globalThis.window = prev })
  const project = {
    project_id: id(1), revision_id: id(2), head_revision_id: id(2), can_write: true,
    manifest: { category: 'creative_video', files: [], domain_documents: [],
      extensions: { 'studio.workbench': { main: { requirement: { value: '保留原走位', human: true, version: id(3) } } } } },
  }
  const calls = []
  const ui = renderer({ capability: async (_, args) => {
    calls.push(args.action)
    if (args.action === 'catalog') return []
    return { director: 'director-dance', tasks: ['crew-storyboard', 'crew-movement', 'crew-shot'].map(role => ({ role, question: '分工要求' })) }
  } })
  const view = await ui.mount('components/ProjectWorkbench.vue',
    { reader: { project }, page: 'desk', focus: 'main', link: () => '/projects' }, '/projects', { routerView: true })
  t.after(() => view.unmount())
  await view.fill('choose-skill','导演安排')
  assert.deepEqual(calls, ['catalog'])
  await view.click('director-plan')
  assert.deepEqual(calls, ['catalog', 'plan'])
  for (const name of ['舞蹈总导演', '分镜与关键帧设计专员', '运镜设计专员', '单镜制作专员', '尚未派发']) assert.ok(view.html().includes(name), name)
  assert.doesNotMatch(view.html(), /crew-shot/)
})

test('a pending model catalog cannot report no models or offer submission', async (t) => {
  const catalog = Promise.withResolvers()
  const ui = renderer({ capability: () => catalog.promise })
  const props = {
    project: { project_id: id(1), revision_id: id(2), manifest: { category: 'creative_video', files: [] } },
    medium: 'video', object: 'draft/clip', fields: {}, disabled: false,
  }
  const view = await ui.mount('components/WorkbenchGeneration.vue', props)
  t.after(() => view.unmount())
  assert.match(view.html(), /正在读取可用模型/)
  assert.doesNotMatch(view.html(), /当前没有匹配|data-testid="generate"/)
  catalog.resolve([])
  await view.settle()
  assert.match(view.html(), /当前没有匹配/)
  assert.doesNotMatch(view.html(), /正在读取可用模型|data-testid="generate"/)
  const other = await ui.mount('components/WorkbenchGeneration.vue', { ...props, object: 'SH003' })
  t.after(() => other.unmount())
  assert.match(other.html(), /当前镜头不能直接生成/)
  assert.doesNotMatch(other.html(), /正在读取可用模型|data-testid="generate"/)
})

test('Music3 distinguishes project references from generation inputs and checks their pinned version first', async (t) => {
  const calls = []
  const ui = renderer({ capability: async (_, args) => {
    calls.push(args.action)
    return { accepting: true, style: 1000, lyrics: 1000, seconds: { min: 10, max: 120 } }
  } })
  const files = [{ file_id: id(4), path: 'reference.wav', content_ref: { version_id: id(5) } }]
  const project = { project_id: id(1), revision_id: id(2), manifest: { category: 'music', files } }
  for (const version of [id(5), id(6), '']) {
    const fields = {
      prompt: { value: '编配', version: id(3) },
      lyrics: { value: '测试', version: id(7) },
      ...(version ? { reference: { value: id(4), file_version: version, version: id(8) } } : {}),
    }
    const view = await ui.mount('components/WorkbenchGeneration.vue', {
      project, medium: 'music', object: 'main', fields, disabled: false,
    })
    t.after(() => view.unmount())
    const html = view.html()
    assert.doesNotMatch(html, /支持的图片/)
    assert.equal(html.includes('原参考已变化'), version === id(6))
    assert.equal(html.includes('不使用参考'), version === id(5))
    assert.match(html, /data-testid="generate"/)
    assert.equal(/<button[^>]*disabled="true"[^>]*data-testid="generate"/.test(html), !!version, html)
  }
  assert.deepEqual(calls, ['catalog', 'catalog', 'catalog'])
})

for (const interruption of ['submit', 'result', 'save', 'other editor', 'rejected', 'wrong rejection', 'late rejection']) {
  test('a second generation survives interruption at ' + interruption + ' without replacing an unrelated job', async (t) => {
    const prev = globalThis.window, originalStore = globalThis.localStorage, store = new Map()
    globalThis.localStorage = {
      getItem: (k) => store.get(k) ?? null,
      setItem: (k, v) => store.set(k, v),
      removeItem: (k) => store.delete(k),
    }
    globalThis.window = { localStorage, confirm: () => true }
    t.after(() => {
      globalThis.window = prev
      if (originalStore) globalThis.localStorage = originalStore
      else delete globalThis.localStorage
    })
    const receipts = [], requests = []
    let intent, offline = true
    const ui = renderer({ capability: async (_, req) => {
      if (req.action === 'catalog') return [{
        label: '第二单', model: 'test', path: 'test', mode: 'text_to_image',
        personalBlockers: [], aspectRatios: ['1:1'], resolutions: [], qualityProfiles: [],
      }]
      if (req.action === 'quote') return {status:'quoted', projectId:req.projectId, revisionId:req.revisionId, lines:['费用未知（USD）'], uncertain:true}
      requests.push(req)
      if (req.action === 'submit') intent = req.intentId
      if (offline && (req.action === interruption || ['other editor', 'rejected', 'wrong rejection'].includes(interruption))) throw Error('timeout')
      if (interruption === 'late rejection' && offline) return { status: 'running', taskId: 'second' }
      if (['rejected', 'wrong rejection', 'late rejection'].includes(interruption))
        return { status: 'not_sent', intentId: interruption === 'wrong rejection' ? id(99) : intent }
      if (req.action === 'result') return { taskId: 'second', orderId: 'image_order_' + 'b'.repeat(32), outputs: [{ artifactId: 'vfa1_' + id(8), sha256: 'a'.repeat(64) }] }
      return { status: 'completed', taskId: 'second' }
    } })
    const generation = (n) => ({ version: id(n), value: JSON.stringify({
      model: '已保存' + n, status: 'failed', revision: id(2), intentId: id(n + 10),
    }) })
    const props = {
      project: { project_id: id(1), revision_id: id(2), manifest: { category: 'image', files: [] } },
      object: 'main', medium: 'image', disabled: false, onRecord: ([op]) => receipts.push(op),
      fields: { prompt: { value: '试拍', version: id(3) }, generation: generation(4) },
    }
    const mount = () => ui.mount('components/WorkbenchGeneration.vue', props)
    let view = await mount()
    await view.click('generate')
    await view.click('confirm-cost')
    assert.ok(intent)
    assert.doesNotMatch(view.html(), /data-testid="generate"|查看候选/)
    if (interruption === 'result') assert.match(view.html(), /待取回结果/)
    assert.equal(receipts.length, ['save', 'late rejection'].includes(interruption) ? 1 : 0)
    view.unmount()
    offline = false
    receipts.length = 0
    if (interruption === 'other editor') props.fields.generation = generation(5)
    props.project.revision_id = id(22)
    view = await mount()
    assert.doesNotMatch(view.html(), /data-testid="generate"|查看候选/)
    await view.click('query-generation')
    if (['rejected', 'wrong rejection', 'late rejection'].includes(interruption)) {
      assert.deepEqual(requests.map(r => r.action), ['submit', 'status'])
      assert.equal(receipts.length, 0)
      assert.equal(store.size, interruption === 'rejected' ? 0 : 1)
      if (interruption === 'rejected') {
        assert.match(view.html(), /未提交/)
        assert.match(view.html(), /已保存4/)
        assert.match(view.html(), /data-testid="generate"/)
      } else assert.doesNotMatch(view.html(), /data-testid="generate"/)
      view.unmount()
      return
    }
    assert.deepEqual(requests.slice(-2).map(r => r.action), ['status', 'result'])
    assert.ok(requests.every(r => r.intentId === intent))
    assert.equal(requests.filter(r => r.action === 'submit').length, 1)
    if (interruption === 'other editor') {
      assert.equal(receipts.length, 0)
      assert.match(view.html(), /已保存5/)
      assert.match(view.html(), /只查询原单/)
      assert.doesNotMatch(view.html(), /查看候选/)
    } else {
      assert.equal(receipts.length, 1)
      const op = receipts[0], receipt = JSON.parse(op.value)
      assert.equal(op.base, id(4))
      assert.equal(op.field, 'generation')
      assert.equal(receipt.taskId, 'second')
      assert.equal(receipt.orderId, 'image_order_' + 'b'.repeat(32))
      assert.equal(receipt.intentId, intent)
      assert.equal(receipt.revision, id(2))
      assert.ok(!('baseVersion' in receipt))
      view.unmount()
      props.fields.generation = { version: id(6), value: op.value }
      view = await mount()
      assert.match(view.html(), /查看候选 1/)
      assert.match(view.html(), /data-testid="generate"/)
    }
    assert.equal(store.size, 0)
    view.unmount()
  })
}

test('catalog denial, expired session and transient failure have different recovery paths', async t => {
  const ui = renderer({capability: async () => { throw failure }})
  const props = {project:{project_id:id(1), revision_id:id(2), manifest:{category:'image',files:[]}},
    medium:'image', object:'main', fields:{}, disabled:false}
  let failure: unknown = {code:'CAPABILITY_DENIED'}
  const mount = async () => {
    const view = await ui.mount('components/WorkbenchGeneration.vue', props)
    t.after(()=>view.unmount())
    return view
  }
  const missing = await mount()
  assert.match(missing.html(),/安装授权/)
  assert.doesNotMatch(missing.html(),/重新检查|data-testid="generate"/)
  failure = {code:'SESSION_REVOKED'}
  assert.match((await mount()).html(),/当前会话已变化/)
  failure = Error('WEB_REQUIRED')
  assert.match((await mount()).html(),/网页版 Studio/)
  failure = Error('temporary')
  const retry = await mount()
  assert.match(retry.html(),/重新检查/)
  failure = {code:'CAPABILITY_DENIED'}
  await retry.click('reload-models')
  assert.match(retry.html(),/安装授权/)
  assert.doesNotMatch(retry.html(),/重新检查/)
})

test('a denied director plan may only hand off the saved request and shows no fake plan', async t => {
  const prev = globalThis.window
  globalThis.window = { localStorage: { getItem: () => null } }
  t.after(() => { globalThis.window = prev })
  const project = {
    project_id:id(1), revision_id:id(2), head_revision_id:id(2), can_write:true,
    manifest:{category:'creative_video', files:[], domain_documents:[],
      extensions:{'studio.workbench':{main:{requirement:{value:'保留手写走位',human:true,version:id(4)}}}}},
  }
  const calls = []
  const ui = renderer({ capability: async (_, args) => {
    calls.push(args.action)
    throw {code:'CAPABILITY_DENIED'}
  } })
  const view = await ui.mount('components/ProjectWorkbench.vue',
    {reader:{project},page:'desk',focus:'main',link:()=>'/projects'}, '/projects', {routerView:true})
  t.after(()=>view.unmount())
  await view.fill('choose-skill','导演安排')
  await view.click('director-plan')
  assert.match(view.html(),/复制委托/)
  assert.match(view.html(),/安装授权/)
  assert.doesNotMatch(view.html(),/保存本次安排|请导演建议分工/)
  assert.deepEqual(calls,['catalog','plan'])
})

test('video modes on the same model and channel stay distinct through confirmation, submission and reload', async (t) => {
  const prev = globalThis.window, storage = globalThis.localStorage, values = new Map()
  let unavailable = true
  const requests = [], receipts = []
  globalThis.localStorage = {
    getItem: k => values.get(k) ?? null, setItem: (k, v) => values.set(k, v), removeItem: k => values.delete(k),
  }
  globalThis.window = { localStorage }
  t.after(() => { globalThis.window = prev; globalThis.localStorage = storage })
  const ui = renderer({ capability: async (_, req) => {
    if (req.action === 'catalog') return ['text_to_video','image_to_video','reference_to_video'].map((mode, i) => ({
      label: '同名', model: 'same', path: 'channel', mode, revision: id(i + 10), referenceCount: i ? 1 : 0,
      personalBlockers: [], aspectRatios: ['16:9'], resolutions: [], qualityProfiles: [], durations: [5],
    }))
    if (req.action === 'quote' && unavailable) throw Error('QUOTE_OPTION_UNAVAILABLE')
    if (req.action === 'quote') return {status:'quoted', projectId:req.projectId, revisionId:req.revisionId, lines:['费用未知（USD）'], uncertain:true}
    requests.push(req)
    return { status: 'queued', taskId: 'example' }
  } })
  const files = [{ file_id: id(4), path: 'reference.png', content_ref: { version_id: id(5) } }]
  const props = {
    project: { project_id: id(1), revision_id: id(2), manifest: { category: 'creative_video', files } },
    object: 'main', medium: 'video', disabled: false, onRecord: ([op]) => receipts.push(op),
    fields: { prompt: { value: '试拍', version: id(3) } },
  }
  const mount = () => ui.mount('components/WorkbenchGeneration.vue', props)
  const plain = await mount()
  assert.match(plain.html(), /文生视频 · 同名 · channel/)
  assert.doesNotMatch(plain.html(), /图生视频|参考生视频/)
  plain.unmount()
  props.fields.reference = { value: id(4), file_version: id(5), version: id(8) }
  const ref = await mount()
  assert.doesNotMatch(ref.html(), /文生视频/)
  assert.match(ref.html(), /图生视频 · 同名 · channel/)
  assert.match(ref.html(), /参考生视频 · 同名 · channel/)
  await ref.click('generate')
  assert.match(ref.html(), /当前渠道不支持/)
  assert.doesNotMatch(ref.html(), /confirm-cost/)
  assert.equal(values.size, 0)
  unavailable = false
  await ref.click('generate')
  assert.match(ref.html(), /费用未确定，仍确认生成/)
  assert.equal(requests.length, 0)
  await ref.fill('generation-model', 1)
  assert.doesNotMatch(ref.html(), /confirm-cost/)
  await ref.click('generate')
  assert.match(ref.html(), /参考生视频 · 同名 · channel/)
  await ref.click('confirm-cost')
  assert.deepEqual(requests.map(r => r.revision), [id(12)])
  assert.equal(JSON.parse(receipts[0].value).model, '参考生视频 · 同名 · channel · 16:9 · 5 秒')
  ref.unmount()
  props.fields.generation = { value: receipts[0].value, version: id(20) }
  const again = await mount()
  t.after(() => again.unmount())
  assert.match(again.html(), /参考生视频 · 同名 · channel · 16:9 · 5 秒/)
})

test('Music3 validates the saved song separately from an unfinished arrangement', async (t) => {
  const ui = renderer({ capability: async () => ({
    accepting: true, style: 12, lyrics: 4, seconds: { min: 15, max: 200 },
  }) })
  const project = { project_id: id(1), revision_id: id(2), manifest: { category: 'music', files: [] } }
  const field = (value: string) => ({ value, version: id(3) })
  for (const [prompt, lyrics, unsaved, hint] of [
    ['', '', false, '需要填写歌词和'],
    ['编配', '  ', false, '编配可单独保存'],
    ['', '输入', false, '还需填写「音乐风格与编配」'],
    ['编配', '', true, '编配可单独保存'],
    ['编配', '一二三四五', false, '歌词过长，请缩短至 4 字以内'],
    ['编配', '🌧️文字', false, ''],
  ] as const) {
    const view = await ui.mount('components/WorkbenchGeneration.vue', {
      project, medium: 'music', object: 'main', disabled: unsaved, unsaved,
      fields: { prompt: field(prompt), lyrics: field(lyrics) },
    })
    try {
      const html = view.html()
      assert.equal(/<button[^>]*disabled="true"[^>]*data-testid="generate"/.test(html), !!hint, html)
      if (hint) assert.ok(html.includes(hint), html)
    } finally { view.unmount() }
  }
  const long = await ui.mount('components/WorkbenchGeneration.vue', {
    project, medium: 'music', object: 'main', disabled: false,
    fields: { prompt: field('编配'), lyrics: field('测试'), mix: field('保留手工混音调整') },
  })
  t.after(() => long.unmount())
  assert.match(long.html(), /编配说明过长.*12 字以内/)
})

test('plans keep the original production stages and distinguish routine checks from assigned work', async t => {
  const previous = globalThis.window
  globalThis.window = { localStorage: { getItem: () => null } }
  t.after(() => { globalThis.window = previous })
  const project = {
    project_id: id(1), revision_id: id(2), head_revision_id: id(2), can_write: true,
    manifest: { category: 'creative_video', files: [], domain_documents: [], extensions: {
      'studio.workbench': { main: {
        requirement: { human: true, version: id(9), value: '安排接绳这镜' },
        plan: { human: true, version: id(8), value: '原安排仍保留' },
      } },
    } },
  }
  const check = { role: 'crew-shot', stage: 'shoot', question: '核对接点', routine: true }
  const tasks = [
    { role: 'craft-camera', stage: 'consult', question: '机位取舍' },
    { role: 'crew-lighting', stage: 'frame', question: '保住灯芯亮部' },
    check,
  ]
  let response = tasks
  const before = JSON.stringify(project)
  const ui = renderer({ capability: async (_, args) => {
    if (args.action === 'catalog') return []
    assert.equal(args.action, 'plan')
    return { director: 'director-film', tasks: response }
  } })
  const view = await ui.mount('components/ProjectWorkbench.vue',
    { reader: { project }, page: 'desk', focus: 'main', link: () => '/projects' }, '/projects', { routerView: true })
  t.after(() => view.unmount())
  await view.fill('choose-skill', '导演安排')
  await view.click('director-plan')
  assert.match(view.html(), /工艺咨询 · 摄影工艺专家.*机位取舍.*关键帧 · 光影设计专员.*保住灯芯亮部.*例行检查 · 拍摄 · 单镜制作专员/s)
  assert.match(view.html(), /保存本次安排/)
  response = [check]
  await view.click('director-plan')
  assert.match(view.html(), /核对接点/)
  assert.match(view.html(), /复制委托/)
  assert.match(view.html(), /原安排不变/)
  assert.doesNotMatch(view.html(), /原安排仍保留/)
  assert.doesNotMatch(view.html(), /保存本次安排|机位取舍|保住灯芯亮部/)
  assert.equal(JSON.stringify(project), before)
})

test('overlong director input keeps the saved brief available for handoff only', async t => {
  const previous = globalThis.window
  globalThis.window = { localStorage: { getItem: () => null } }
  t.after(() => { globalThis.window = previous })
  const project = {
    project_id: id(1), revision_id: id(2), head_revision_id: id(2), can_write: true,
    manifest: { category: 'creative_video', files: [], domain_documents: [], extensions: {
      'studio.workbench': { main: { requirement: { human: true, version: id(9), value: '保留风灯' } } },
    } },
  }
  const ui = renderer({ capability: async (_, args) => {
    if (args.action === 'catalog') return []
    throw Error('SCOPE_TOO_LARGE')
  } })
  const view = await ui.mount('components/ProjectWorkbench.vue',
    { reader: { project }, page: 'desk', focus: 'main', link: () => '/projects' }, '/projects', { routerView: true })
  t.after(() => view.unmount())
  await view.fill('choose-skill', '导演安排')
  await view.click('director-plan')
  assert.match(view.html(), /240/)
  assert.match(view.html(), /复制委托/)
  assert.doesNotMatch(view.html(), /保存本次安排|核对应用中心/)
})

function creativeProgress(can_write = true) {
  const project = {
    project_id: id(1), revision_id: id(2), head_revision_id: id(2), can_write,
    manifest: { category: 'creative_video', files: [{ file_id: id(6), content_ref: { version_id: id(7) } }] },
  }
  return {
    project,
    content: { creative_video: { shots: [{ key: 'same' }] } },
    link: (tab, where) => '/' + tab + '/' + where.shot,
  }
}
const workRow = {
  task_id: 'active', kind: 'crew', phase: 'working', generation: 'now',
  input_revision_id: id(2), production_revision_id: id(2), input_count: 0,
  target_kind: 'shot', target_key: 'same', brief: '灯光',
}
const workPage = (items) => ({ project_id: id(1), head_revision_id: id(2), items })

test('creative progress requires current crew binding or scoped craft advice and fixed inputs', async () => {
  const craft = { ...workRow, kind: 'craft', production_revision_id: undefined, task_id: 'advice' }
  const inputs = { ...craft, input_count: 1, input_files: [{ file_id: id(6), version_id: id(7) }] }
  const page = workPage([
    { ...workRow, opinion: { generation: 'old', note: '旧意见' } },
    { ...inputs, opinion: { generation: 'now', note: '当前意见' } },
    { ...workRow, task_id: 'other', scene_key: 's1' },
    { ...workRow, task_id: 'expired', production_revision_id: undefined },
    { ...craft, task_id: 'episode', episode_key: 'ep1' },
    { ...craft, task_id: 'missing', input_count: 1 },
    { ...inputs, task_id: 'changed', input_files: [{ file_id: id(6), version_id: id(8) }] },
  ])
  const view = await renderer({ read: async () => page }).mount('components/ProjectCrewProgress.vue', creativeProgress())
  try {
    assert.equal(view.html().match(/href="\/shots\/same"/g)?.length, 2)
    assert.match(view.html(), /当前意见/)
    assert.doesNotMatch(view.html(), /旧意见/)
  } finally { view.unmount() }
})

test('read-only panorama never requests protected task lists', async () => {
  let calls = 0
  const ui = renderer({ read: async () => { calls++; return workPage([workRow]) } })
  const view = await ui.mount('components/ProjectCrewProgress.vue', creativeProgress(false))
  try {
    ui.lifecycle('hidden')
    ui.lifecycle('active')
    await view.settle()
    assert.equal(calls, 0)
    assert.doesNotMatch(view.html(), /导演分工|灯光/)
  } finally { view.unmount() }
})

test('creative progress ignores late reads from before a suspension and reloads on return', async () => {
  let calls = 0, finish
  const ui = renderer({ read: async () => {
    if (++calls === 1) return new Promise(resolve => { finish = resolve })
    return workPage([{ ...workRow, brief: '新进度' }])
  } })
  const view = await ui.mount('components/ProjectCrewProgress.vue', creativeProgress())
  try {
    ui.lifecycle('hidden')
    ui.lifecycle('active')
    await view.settle()
    finish(workPage([workRow]))
    await view.settle()
    assert.equal(calls, 2)
    assert.match(view.html(), /新进度/)
    assert.doesNotMatch(view.html(), /灯光/)
    ui.lifecycle('hidden')
    await view.settle()
    assert.doesNotMatch(view.html(), /新进度/)
  } finally { view.unmount() }
})

test('direct generation waits for the saved draft, cancels without writing and ignores duplicate clicks', async t => {
  const { reactive, nextTick } = await import('vue')
  const prev = globalThis.window, storage = globalThis.localStorage, values = new Map()
  globalThis.localStorage = {
    getItem: k => values.get(k) ?? null, setItem: (k, v) => values.set(k, v), removeItem: k => values.delete(k),
  }
  let accept = false, saves = 0, finish
  globalThis.window = { localStorage, confirm: () => accept }
  t.after(() => { globalThis.window = prev; globalThis.localStorage = storage })
  const sent = []
  const ui = renderer({ capability: async (_, args) => {
    if (args.action === 'catalog') return [{
      label: '模型', path: 'test', model: 'one', mode: 'text_to_video', personalBlockers: [],
      aspectRatios: ['16:9'], durations: [5], resolutions: [], qualityProfiles: [],
    }]
    if (args.action === 'quote') return {status:'quoted', projectId:args.projectId, revisionId:args.revisionId, lines:['费用未知（USD）'], uncertain:true}
    sent.push(args)
    return { status: 'not_sent', intentId: args.intentId }
  } })
  const props = reactive({
    project: { project_id: id(1), revision_id: id(2), manifest: { category: 'creative_video', files: [] } },
    object: 'main', medium: 'video', disabled: false, unsaved: true,
    fields: { prompt: { value: '保留手部位置', version: '' } },
    prepare: async () => {
      saves++
      if (saves === 1) return false
      await new Promise(resolve => { finish = resolve })
      props.project.revision_id = id(5)
      props.fields.prompt.version = id(6)
      props.unsaved = false
      await nextTick()
      return true
    },
  })
  const view = await ui.mount('components/WorkbenchGeneration.vue', props)
  t.after(() => view.unmount())
  assert.doesNotMatch(view.html(), /data-testid="generation-(model|aspect|duration)"/)
  await view.click('generate')
  assert.equal(saves, 0)
  accept = true
  await view.click('generate')
  assert.equal(saves, 1)
  assert.equal(sent.length, 0)
  await Promise.all([view.click('generate'), view.click('generate')])
  assert.equal(saves, 2)
  assert.equal(sent.length, 0)
  finish()
  await view.settle()
  assert.equal(sent.length, 0)
  await view.click('confirm-cost')
  await view.settle()
  assert.equal(sent.length, 1)
  assert.equal(sent[0].revisionId, id(5))
  assert.equal(sent[0].prompt, '保留手部位置')
})

test('fixed score sources stay under editing and link back to their cue only', async () => {
  const ui = renderer()
  const show = (reference: string) => ui.render('components/drama/DramaStageNav.vue', {
    location: { projectId: id(1), tab: 'references', query: { reference } },
  })
  const score = await show('project:music:outro')
  assert.match(score, /<a (?=[^>]*production\/editing")[^>]*aria-current="step"/)
  assert.match(score, /<a (?=[^>]*materials\/music\/outro")[^>]*aria-current="page"/)
  for (const other of ['project:music:bad/key', 'project:character:outro']) {
    assert.doesNotMatch(await show(other), /materials\/music/)
  }
})

test('first frame can submit on the confirmed save click, but never if the prompt changed', async t => {
  const { reactive, nextTick } = await import('vue')
  const storage = globalThis.localStorage, previous = globalThis.window
  const values = new Map()
  globalThis.localStorage = {getItem:k=>values.get(k)??null,setItem:(k,v)=>values.set(k,v),removeItem:k=>values.delete(k)}
  globalThis.window = {localStorage,confirm:()=>true}
  t.after(()=>{globalThis.localStorage=storage;globalThis.window=previous})
  for (const modified of [true,false]) {
    const sent=[]
    const ui=renderer({capability:async(_,req)=>{
      if(req.action==='catalog')return [{label:'ChatGPT',path:'codex',model:'gpt-image-2.6-sunburst',mode:'text_to_image',
        personalBlockers:[],aspectRatios:['16:9'],resolutions:[],qualityProfiles:[]}]
      sent.push(req)
      return {status:'not_sent',intentId:req.intentId}
    }})
    const props=reactive({
      project:{project_id:id(1),revision_id:id(2),manifest:{category:'ai_short_drama',files:[]}},
      object:'frame/E01/S01/SH01',medium:'image',unsaved:true,disabled:false,
      fields:{prompt:{value:'风灯亮着',version:''},reference:{value:'',version:''}},
      prepare: async()=>{
        props.fields.prompt.version=props.fields.reference.version=id(4)
        props.project.revision_id=id(5)
        if(modified)props.fields.prompt.value='改成白天'
        props.unsaved=false
        await nextTick()
        return true
      },
    })
    const view=await ui.mount('components/WorkbenchGeneration.vue',props)
    try {
      assert.match(view.html(),/生成分镜图/)
      await view.click('generate')
      await view.settle()
      assert.deepEqual(sent.map(r=>[r.action,r.prompt,r.revisionId]),modified?[]:[['submit','风灯亮着',id(5)]])
    }finally{view.unmount()}
  }
})

function videoChoices(view) {
  const select=view.html().match(/<select[^>]*data-testid="preview-version"[^>]*>(.*?)<\/select>/s)?.[1] || ''
  return [...select.matchAll(/<option[^>]*value="([^"]*)"[^>]*>([^<]*)<\/option>/g)].map(([,key,label])=>[key,label.trim()])
}

test('an unattached result remains accessible alongside the archived film only on its own shot', async t => {
  const prior = globalThis.window
  globalThis.window = { localStorage: { getItem: () => null } }
  t.after(() => { globalThis.window = prior })
  const run = { service_id: 'video', run_id: 'video_task_' + 'a'.repeat(32) }
  const file = { file_id: id(3), path: 'clip.mp4', content_ref: { store_id:id(4), artifact_id:id(5), version_id:id(6) } }
  const project = {
    project_id: id(1), revision_id: id(2), head_revision_id: id(2),
    manifest: { category: 'ai_short_drama', name:'试片', files:[file], run_refs:[run], domain_documents:[{document_type:'project-content'}] },
  }
  const shot = { key:'SH1', title:'江边', versions:[], selected_versions:[], reference_file_ids:[], result_file_ids:[file.file_id], selected_result_file_id:file.file_id, run_ref:run }
  const episodes = [{key:'e',title:'上集',scenes:[{key:'s',title:'渡口',shots:[shot,{key:'SH2',title:'山顶',versions:[],selected_versions:[],reference_file_ids:[],result_file_ids:[]}]}]}]
  const reader = { projectID: id(1), project, content: { ai_short_drama: { episodes,globals:[],deliverables:[],usages:[],continuity:[] } },
    media: async ()=>'blob:film', dispose(){} }
  const requests = []
  let artifact = 'vfa1_'+id(7)
  const ui = renderer({capability: async (name,input)=>{
    requests.push([name,input])
    return {status:'hit',mime:'video/mp4',artifact_id:artifact,size:3,sha256:'a'.repeat(64)}
  }})
  const view = await ui.mount('pages/ProjectBrowser.vue',{testReader:reader},'/ai_short_drama/'+id(1)+'/desk',{routerView:true})
  t.after(()=>view.unmount())
  assert.deepEqual(videoChoices(view),[['','已选用'],['run','本镜回片']])
  assert.doesNotMatch(view.html(),/未归档/)
  assert.deepEqual(requests,[['artifact.read',{mode:'metadata',project_video_run_id:run.run_id,project_id:id(1),project_revision_id:id(2)}]])
  await view.fill('preview-version','run')
  assert.match(view.html(), /▶ 播放视频/)
  assert.equal(requests.length,1)
  await view.click('shot-next')
  assert.doesNotMatch(view.html(),/本镜回片|▶ 播放视频/)
  artifact = 'vfa1_'+file.content_ref.version_id
  await view.click('shot-previous')
  assert.equal(requests.length,2)
  assert.deepEqual(videoChoices(view),[])
  assert.doesNotMatch(view.html(), /本镜回片|未归档/)
  assert.equal(shot.selected_result_file_id,file.file_id)
})

test('formal film desk checks this frame before review, generation or querying the same attempt', async t=>{
  const oldWindow=globalThis.window, observer=globalThis.IntersectionObserver
  globalThis.window={localStorage:{getItem:()=>null}}
  globalThis.IntersectionObserver=class {
    constructor(callback){this.callback=callback}
    observe(target){this.callback([{target,isIntersecting:true,intersectionRect:{width:240,height:150}}])}
    unobserve(){}
    disconnect(){}
  }
  t.after(()=>{globalThis.window=oldWindow;globalThis.IntersectionObserver=observer})
  const calls=[]
  const project={project_id:id(1),revision_id:id(2),head_revision_id:id(2),can_write:true,production_phase:'preview',
    manifest:{category:'creative_video',name:'风铃',domain_documents:[{document_type:'project-content'}],
      files:[{file_id:id(3),path:'Production/S03/'+id(4)+'/start.png',content_ref:{version_id:id(5)}}]}}
  const reader={project,content:{creative_video:{shots:[{key:'S03',storyboard_file_id:id(3),take_keys:[],planned_frames:144}],
    sequences:[],takes:[],edits:[],packages:[],reviews:[],rights:[],delivery_variants:[],concepts:[],brief:{}}},thumbnail:async()=> 'blob:frame'}
  let mode='preview'
  const ui=renderer({capability:async(name,input)=>{
    assert.equal(name,'project.creation')
    assert.equal(input.object,'shot/S03')
    calls.push(input.action)
    if(input.action!=='shoot_info')return {status:'cancelled'}
    if(mode==='unsupported')throw Error('unavailable')
    if(mode==='other_shot')return {status:mode}
    return {model:'minimax-h3-ref2va',prompt:'<Picture 1> 风铃晃动',seconds:6,status:project.production_phase,
      frameFile:id(3),frameVersion:mode==='mismatch'?id(8):id(5),pending:mode==='submitted'}
  }})
  for(mode of ['preview','approved','submitted','mismatch','other_shot','unsupported','unprepared']){
    calls.length=0
    project.production_phase=mode==='unprepared'?'':['preview','submitted'].includes(mode)?mode:'approved'
    const page=await ui.mount('components/ProjectWorkbench.vue',{reader,page:'desk',focus:'shot/S03',link:()=>'/projects'},'/projects',{routerView:true})
    try{
      assert.doesNotMatch(page.html(),/按原拍摄流程继续|进入拍摄流程/)
      if(['mismatch','unsupported','other_shot','unprepared'].includes(mode)){
        assert.doesNotMatch(page.html(),/shoot-action|生成视频|风铃晃动/)
        assert.match(page.html(),{mismatch:/不一致/,unsupported:/暂时无法核对/,other_shot:/属于另一镜/,unprepared:/暂无可核对/}[mode])
        assert.deepEqual(calls,mode==='unprepared'?[]:['shoot_info'])
        continue
      }
      assert.match(page.html(),/风铃晃动/)
      assert.match(page.html(),/minimax-h3-ref2va · 6 秒/)
      if(mode!=='submitted'){
        await page.click('shoot-action')
        assert.deepEqual(calls,['shoot_info'])
        await page.imageLoaded('本镜首帧')
      }
      assert.match(page.html(),{preview:/确认拍摄稿/,approved:/生成视频/,submitted:/查询原任务/}[mode])
      await page.click('shoot-action')
      assert.deepEqual(calls,['shoot_info',{preview:'shoot_approve',approved:'shoot',submitted:'shoot_status'}[mode]])
    }finally{page.unmount()}
  }
})

test('drama uses the same shooting image on both sides and never reopens a rejected take as the default',async t=>{
  const oldWindow=globalThis.window, observer=globalThis.IntersectionObserver
  globalThis.window={localStorage:{getItem:()=>null}}
  globalThis.IntersectionObserver=class {
    constructor(callback){this.callback=callback}
    observe(target){this.callback([{target,isIntersecting:true,intersectionRect:{width:240,height:150}}])}
    unobserve(){}
    disconnect(){}
  }
  t.after(()=>{globalThis.window=oldWindow;globalThis.IntersectionObserver=observer})
  const files=['board.png','key.png','bad.mp4'].map((path,i)=>({file_id:id(i+3),path,
    content_ref:{version_id:id(i+10),artifact_id:id(i+20),store_id:id(30)}}))
  const versions=['storyboard','keyframe','shot_video'].map((purpose,i)=>({
    key:purpose,purpose,label:purpose,review:{state:i===2?'rejected':'approved'},
    file_refs:[{...files[i],purpose:i===2?'video':'image'}]}))
  const shot={key:'SH1',title:'江边',versions,duration_seconds:5,reference_file_ids:[],
    selected_versions:versions.slice(0,2).map(v=>({purpose:v.purpose,version_key:v.key})),result_file_ids:[id(5)]}
  const episodes=[{key:'e',title:'上集',scenes:[{key:'s',title:'渡口',shots:[shot]}]}]
  const row={candidate:{value:id(5),file_version:id(12),human:true,version:id(8)}}
  const project={project_id:id(1),revision_id:id(2),head_revision_id:id(2),can_write:true,
    manifest:{category:'ai_short_drama',files,domain_documents:[{document_type:'project-content'}],
      extensions:{'studio.workbench':{'shot/e/s/SH1':row}}}}
  const reader={project,thumbnail:async id=>'blob:'+id,content:{ai_short_drama:{episodes,globals:[],deliverables:[],usages:[],continuity:[]}}}
  const ui=renderer()
  const page=await ui.mount('components/ProjectWorkbench.vue',{reader,page:'desk',focus:'shot/e/s/SH1',link:()=>'/projects'},'/projects',{routerView:true})
  t.after(()=>page.unmount())
  assert.match(page.html(), /计划 5 秒/)
  const images=page.html().match(/<button[^>]*image-open[^>]*><img [^>]*>/g) || []
  assert.equal(images.length,2)
  assert.ok(images.every(image=>image.includes('src="blob:'+id(4)+'"')))
  assert.ok(!page.html().includes('src="blob:'+id(3)+'"'))
  assert.doesNotMatch(page.html(),/▶ 播放视频|进入拍摄流程|生成视频/)
  assert.match(page.html(), /还没有拍摄视频/)
})

test('short drama previews the verified newer task, preserves the selection and ignores a delayed result after switching shots',async t=>{
  const prior=globalThis.window
  globalThis.window={localStorage:{getItem:()=>null}}
  t.after(()=>{globalThis.window=prior})
  const run={service_id:'video',run_id:'video_task_'+'a'.repeat(32)}
  const file={file_id:id(3),path:'clip.mp4',content_ref:{store_id:id(4),artifact_id:id(5),version_id:id(6)}}
  const project={project_id:id(1),revision_id:id(2),head_revision_id:id(2),
    manifest:{category:'ai_short_drama',name:'试片',files:[file],run_refs:[run],domain_documents:[{document_type:'project-content'}]}}
  const shot={key:'SH1',title:'江边',versions:[],selected_versions:[],reference_file_ids:[],result_file_ids:[file.file_id],selected_result_file_id:file.file_id,run_ref:run}
  const episodes=[{key:'e',title:'上集',scenes:[{key:'s',title:'渡口',shots:[shot,{key:'SH2',title:'山顶',versions:[],selected_versions:[],reference_file_ids:[],result_file_ids:[]}]}]}]
  const alternate={file_id:id(8),path:'alternate.mp4',content_ref:{store_id:id(4),artifact_id:id(9),version_id:id(10)}}
  const media=[]
  const reader={projectID:id(1),project,content:{ai_short_drama:{episodes,globals:[],deliverables:[],usages:[],continuity:[]}},
    media:async id=>{media.push(id);return id===alternate.file_id?'blob:alternate':'blob:old'},dispose(){}}
  let release,signal
  for(const mode of ['direct','manual','late','older']){
    media.length=0
    const files=mode==='manual'?[file,alternate]:[file]
    project.manifest.files=files
    shot.result_file_ids=files.map(f=>f.file_id)
    const ui=renderer({capability:async (name,input,opts)=>{
      if(input.project_video_run_id){
        signal=opts.signal
        if(mode==='late'||mode==='manual') await new Promise(resolve=>{release=resolve})
        return {status:'hit',mime:'video/mp4',artifact_id:'vfa1_'+id(7),size:3,sha256:'a'.repeat(64),video_window:mode==='older'?[1,2]:[30,40]}
      }
      return {mode:'metadata',version:{...input.content_ref,mime:'video/mp4'},video_window:[5,10]}
    }})
    const view=await ui.mount('pages/ProjectBrowser.vue',{testReader:reader},'/ai_short_drama/'+id(1)+'/desk',{routerView:true})
    try{
      if(mode==='late'){
        await view.click('shot-next')
        assert.ok(signal.aborted)
        release()
        await view.settle()
        assert.doesNotMatch(view.html(),/本镜回片|▶ 播放视频|最新视频/)
      }else if(mode==='manual'){
        assert.deepEqual(videoChoices(view).map(([key])=>key),['',alternate.file_id])
        await view.fill('preview-version',alternate.file_id)
        release()
        await view.settle()
        assert.match(view.html(),/blob:alternate/)
        await view.click('latest-film')
        assert.match(view.html(),/▶ 播放视频/)
      }else if(mode==='older'){
        assert.match(view.html(),/blob:old/)
        assert.deepEqual(videoChoices(view),[['','最新视频 · 已选用'],['run','本镜回片']])
        assert.doesNotMatch(view.html(),/▶ 播放视频/)
      }else{
        assert.match(view.html(),/最新视频/)
        assert.match(view.html(),/▶ 播放视频/)
        assert.deepEqual(media,[])
        assert.deepEqual(videoChoices(view),[['','最新视频'],[file.file_id,'已选用']])
        await view.fill('preview-version',file.file_id)
        assert.match(view.html(),/blob:old/)
      }
      assert.equal(shot.selected_result_file_id,file.file_id)
    }finally{view.unmount()}
  }
})

test('MV and legacy video desk and overview agree, ignoring a rejected and another shot’s take',async t=>{
  const prior=globalThis.window, observer=globalThis.IntersectionObserver
  globalThis.window={localStorage:{getItem:()=>null}}
  globalThis.IntersectionObserver=class {
    constructor(callback){this.callback=callback}
    observe(target){this.callback([{target,isIntersecting:true,intersectionRect:{width:240,height:150}}])}
    unobserve(){}
    disconnect(){}
  }
  t.after(()=>{globalThis.window=prior;globalThis.IntersectionObserver=observer})
  const files=[3,4,5,6].map(n=>({file_id:id(n),path:'clip'+n+'.mp4',content_ref:{store_id:id(7),artifact_id:id(n+10),version_id:id(n+20)}}))
  const takes=files.map((file,i)=>({key:'take'+i,file_id:file.file_id,shot_key:i===3?'b':'a',status:['selected','candidate','rejected','selected'][i]}))
  for(const category of ['creative_video','video']){
    const project={project_id:id(1),revision_id:id(2),head_revision_id:id(2),manifest:{category,name:'试片',files,domain_documents:[{document_type:'project-content'}]}}
    const content=category==='video'?{video:{storyboards:[{key:'a',title:'渡口',reference_file_ids:[],file_ids:[],fields:[],image_file_id:null,result_file_ids:[id(3),id(4)]}],cast:[]}}:
      {creative_video:{direction:'music_video',shots:[{key:'a',reference_file_ids:[],take_keys:takes.map(t=>t.key)}],takes,brief:{},sequences:[],edits:[],reviews:[],rights:[],packages:[],concepts:[]}}
    const posters=[],media=[],calls=[]
    const reader={project,content,media:async id=>{media.push(id);return 'blob:'+id},poster:async id=>{posters.push(id);return 'blob:'+id}}
    const ui=renderer({capability:async(name,input)=>{
      calls.push([name,input.mode,input.content_ref.version_id])
      return {mode:'metadata',version:{...input.content_ref,mime:'video/mp4'},video_window:input.content_ref.version_id===id(23)?[1,2]:[3,4]}
    }})
    const focus=category==='video'?'board/a':'shot/a'
    for(const desk of [true,false]){
      calls.length=0
      const view=await ui.mount(desk?'components/ProjectWorkbench.vue':'components/video/VideoOverview.vue',
        {reader,focus,link:()=>'/projects',...(desk?{page:'desk'}:{})},'/projects',{routerView:true})
      try{
        assert.deepEqual(calls,[23,24].map(n=>['artifact.read','metadata',id(n)]))
        if(desk){
          assert.deepEqual(media,[id(4)])
          assert.match(view.html(),/最新视频/)
          const choices=videoChoices(view)
          assert.deepEqual(choices.map(([key])=>key),['',id(3)])
          assert.equal(choices[0][1],'最新视频')
          if(category==='creative_video') assert.match(choices[1][1],/已选用/)
          await view.fill('preview-version',id(3))
          assert.equal(media.at(-1),id(3))
        }else assert.equal(posters.at(-1),id(4))
        assert.equal(takes[0].status,'selected')
      }finally{view.unmount()}
    }
  }
})

for (const drama of [false,true]) test((drama?'短剧':'MV')+' · 本镜采用图核对模型、时长、取消费用和回看独立视频',async t=>{
  const prior=globalThis.window,storage=globalThis.localStorage,observer=globalThis.IntersectionObserver
  globalThis.window={localStorage:{getItem:()=>null}}
  globalThis.localStorage=globalThis.window.localStorage
  globalThis.IntersectionObserver=class {
    constructor(callback){this.callback=callback}
    observe(target){this.callback([{target,isIntersecting:true,intersectionRect:{width:240,height:150}}])}
    unobserve(){}
    disconnect(){}
  }
  t.after(()=>{globalThis.window=prior;globalThis.localStorage=storage;globalThis.IntersectionObserver=observer})
  const object=drama?'shot/E/S/S2':'shot/S2',frame=object.replace(/^shot/,'frame')
  const files=['board.png','project-content.json','personal.mp4','other.mp4'].map((path,i)=>({
    path,file_id:id(i+3),content_ref:{version_id:id(i+10),store_id:id(30),artifact_id:id(i+20)}}))
  const pin={value:id(3),version:id(7),human:true,file_version:id(10)}
  const row={prompt:{value:'手持风灯慢慢走来',version:id(9),human:true}}
  const project={project_id:id(1),revision_id:id(2),head_revision_id:id(2),can_write:true,
    manifest:{category:drama?'ai_short_drama':'creative_video',name:'夜渡',files,domain_documents:[{document_type:'project-content',file_id:id(4)}],
      extensions:{'studio.workbench':{[object]:row,[frame]:{adopted:pin}}}}}
  const shot={key:'S2',title:'江边',duration_seconds:5,image_file_id:id(3),versions:[],selected_versions:[],result_file_ids:[],reference_file_ids:[]}
  const content=drama?{ai_short_drama:{episodes:[{key:'E',title:'夜渡',scenes:[{key:'S',title:'渡口',shots:[shot]}]}],globals:[],deliverables:[],usages:[],continuity:[]}}:
    {creative_video:{shots:[{key:'S2',storyboard_file_id:id(3),take_keys:[],planned_frames:96}],sequences:[],takes:[],edits:[],packages:[],reviews:[],rights:[],delivery_variants:[],concepts:[],brief:{}}}
  const reader={project,content,thumbnail:async id=>'blob:'+id,media:async id=>'blob:'+id}
  const calls=[]
  let allow=true
  const ui=renderer({capability:async (name,input)=>{
    assert.equal(name,'project.creation')
    assert.equal(input.object,object)
    calls.push(input.action)
    if(input.action==='catalog')return allow?['image_to_video','reference_to_video','text_to_video'].map(mode=>({
      label:'模型A',mode,model:mode,path:'sample',referenceCount:1,personalBlockers:[],aspectRatios:['16:9'],qualityProfiles:[],resolutions:[],
      durations:[4,6,8],seconds:{minimum:4,maximum:8}})):{status:'needs_review'}
    assert.equal(input.action,'quote')
    assert.equal(input.prompt,row.prompt.value)
    assert.equal(input.durationSeconds,drama?6:4)
    assert.equal(input.model,'image_to_video')
    return {status:'quoted',projectId:id(1),revisionId:id(2),uncertain:false,lines:['本次免费']}
  }})
  const mount=()=>ui.mount('components/ProjectWorkbench.vue',{reader,page:'desk',focus:object,link:()=>'/projects'},'/projects',{routerView:true})
  const page=await mount()
  try{
    await page.imageLoaded('本镜首帧')
    assert.match(page.html(),/分镜作首帧/)
    assert.match(page.html(),/分镜仅作参考/)
    assert.doesNotMatch(page.html(),/文生视频/)
    if(drama){
      assert.match(page.html(),/模型不支持计划时长/)
      await page.fill('generation-duration',6)
    }
    await page.click('generate')
    assert.match(page.html(),/本次免费/)
    await page.click('cancel-cost')
    assert.deepEqual(calls,['catalog','quote'])
    assert.doesNotMatch(page.html(),/确认生成/)
  }finally{page.unmount()}
  const stamp=[previewInputsFor(project,row),object,id(11),pin.version,pin.file_version].join('|')
  row.generation={human:true,value:'',version:id(16),candidate_inputs:{[id(12)]:stamp,[id(13)]:stamp.replace(object,'shot/other')}}
  row.candidate={human:true,value:id(5),file_version:id(12),version:id(17)}
  for(const stale of [false,true]){
    if(stale)row.prompt.version=id(22)
    allow=!stale
    const view=await mount()
    try{
      if(stale){
        assert.doesNotMatch(view.html(),/data-testid="generate"/)
        assert.match(view.html(),/上一版视频 · 拍摄要求已修改/)
        assert.deepEqual(videoChoices(view),[])
      }
      assert.ok(view.html().includes('blob:'+id(5)))
      assert.ok(!view.html().includes('blob:'+id(6)))
    }finally{view.unmount()}
  }
  // A changed frame never reuses the previous video as its default preview.
  pin.version=id(21)
  const changed=await mount()
  try{ assert.doesNotMatch(changed.html(),/shot-playback|上一版视频/) }finally{changed.unmount()}
  pin.version=id(7)
  row.prompt.version=id(9)
  allow=true
  if(drama) shot.result_file_ids=[id(6)]
  else {
    content.creative_video.shots[0].take_keys=['old']
    content.creative_video.takes=[{key:'old',shot_key:'S2',status:'candidate',file_id:id(6)}]
  }
  const both=await mount()
  try{
    assert.ok(both.html().includes('blob:'+id(5)))
    await both.fill('preview-version',id(6))
    await both.settle()
    assert.ok(both.html().includes('blob:'+id(6)))
    assert.match(both.html(),/分镜作首帧/)
  }finally{both.unmount()}
  allow=false
  row.selected={...row.candidate,version:id(25)}
  if(drama){
    shot.result_file_ids.push(id(5))
    shot.selected_result_file_id=id(5)
  }else{
    content.creative_video.shots[0].take_keys.push(id(25))
    content.creative_video.takes.push({key:id(25),shot_key:'S2',file_id:id(5),status:'selected'})
  }
  const picked=await mount()
  try{
    assert.match(picked.html(),/本镜已选好视频，可在「剪辑」中使用。/)
    assert.doesNotMatch(picked.html(),/未核实本人|data-testid="generate"/)
  }finally{picked.unmount()}
  row.selected.file_version=id(13)
  const mismatched=await mount()
  try{
    assert.doesNotMatch(mismatched.html(),/本镜已选好视频/)
    assert.match(mismatched.html(),/未核实本人/)
  }finally{mismatched.unmount()}
})

test('MV overview falls back to its own storyboard when the poster fails without downloading the movie',async t=>{
  const prior=globalThis.IntersectionObserver
  globalThis.IntersectionObserver=class {
    constructor(callback){this.callback=callback}
    observe(target){this.callback([{target,isIntersecting:true,intersectionRect:{width:240,height:150}}])}
    unobserve(){}
    disconnect(){}
  }
  t.after(()=>{globalThis.IntersectionObserver=prior})
  const calls=[]
  const files=[{file_id:id(3),path:'movie.mp4',content_ref:{version_id:id(5)}},{file_id:id(4),path:'frame.webp',content_ref:{version_id:id(6)}}]
  const project={project_id:id(1),revision_id:id(2),manifest:{category:'creative_video',files}}
  const content={creative_video:{direction:'music_video',shots:[{key:'a',storyboard_file_id:id(4),reference_file_ids:[],take_keys:['v']}],
    takes:[{key:'v',file_id:id(3),shot_key:'a',status:'selected'}],brief:{},sequences:[],edits:[],reviews:[],rights:[],packages:[],concepts:[]}}
  const reader={project,content,media:async id=>calls.push(['video',id]),poster:async id=>{calls.push(['poster',id]);throw Error()},
    thumbnail:async id=>{calls.push(['thumb',id]);return 'blob:frame'}}
  const page=await renderer().mount('components/video/VideoOverview.vue',{reader,link:()=>'/projects'})
  try{
    assert.deepEqual(calls,[['poster',id(3)],['thumb',id(4)]])
    assert.match(page.html(),/blob:frame.*播放视频 · 分镜参考/)
  }finally{page.unmount()}
})

test('reopening a shot between receipt and archive can only attach that result, then quote another take',async t=>{
  const prior=globalThis.localStorage, calls=[], writes=[]
  globalThis.localStorage={getItem:()=>null}
  t.after(()=>{globalThis.localStorage=prior})
  const object='shot/S2', version=id(6)
  const fields={prompt:{human:true,value:'向前走',version:id(3)}}
  const shotFrame={human:true,version:id(4),file_version:id(5)}
  const project={project_id:id(1),revision_id:id(2),manifest:{category:'creative_video',files:[
    {file_id:id(7),path:'project-content.json',content_ref:{version_id:id(8)}}],domain_documents:[{document_type:'project-content',file_id:id(7)}]}}
  const versions=[previewInputsFor(project,fields),object,id(8),shotFrame.version,shotFrame.file_version].join('|')
  const output={artifactId:'vfa1_'+version,sha256:'a'.repeat(64)}
  const receipt={status:'succeeded',intentId:id(10),taskId:'task-A',revision:id(2),versions,model:'A',outputs:[output]}
  fields.generation={version:id(11),human:true,value:JSON.stringify(receipt)}
  const view=renderer({capability:async(_,req)=>{
    calls.push(req.action)
    if(req.action==='catalog')return [{label:'A',mode:'image_to_video',model:'A',path:'sample',referenceCount:1,personalBlockers:[],aspectRatios:['16:9'],qualityProfiles:[],resolutions:[],durations:[5]}]
    assert.equal(req.action,'quote')
    return {status:'quoted',projectId:id(1),revisionId:id(2),uncertain:false,lines:['免费']}
  }})
  const mount=()=>view.mount('components/WorkbenchGeneration.vue',{object,project,fields,shotFrame,frameReady:true,medium:'video',disabled:false,onRecord:ops=>writes.push(ops)})
  const before=await mount()
  try{
    assert.deepEqual(writes,[])
    assert.match(before.html(),/存入本镜/)
    assert.doesNotMatch(before.html(),/data-testid="generate"/)
    await before.click('view-candidate-0')
    assert.deepEqual(writes,[[{action:'attach',object,field:'candidate',task_id:'task-A',value:output.artifactId,sha256:output.sha256,base:undefined}]])
  }finally{before.unmount()}
  fields.generation.candidate_inputs={[version]:versions}
  fields.candidate={value:id(13),file_version:version,version:id(12),human:true}
  project.manifest.files.push({file_id:id(13),path:'workbench/candidate/take.mp4',content_ref:{version_id:version}})
  const after=await mount()
  try{
    assert.doesNotMatch(after.html(),/存入本镜/)
    await after.click('generate')
    assert.match(after.html(),/确认生成/)
    await after.click('cancel-cost')
    assert.deepEqual(calls,['catalog','catalog','quote'])
    assert.equal(writes.length,1)
  }finally{after.unmount()}
})

import { hasShot, takeReloadShot } from '../src/platform/shot-navigation.ts'

test('refresh hands off only the last visible shot in this tab, before the host has acknowledged its URL', () => {
  const project = id(1)
  const path = '/projects?category=creative_video&project=' + project + '&tab=desk&target=shot/SH001'
  const key = 'current-user:shooting'
  const current = { project, path, focus: 'shot/SH003', at: Date.now() }
  const values = new Map<string, string>()
  const tab = { getItem: k => values.get(k) ?? null, removeItem: k => values.delete(k) } as Storage
  const save = (fields = {}) => values.set(key, JSON.stringify({ ...current, ...fields }))
  save({focus:'shot/SH002'})
  save()
  assert.equal(takeReloadShot(tab, 'other-user:shooting', project, path), undefined)
  assert.equal(takeReloadShot(tab, key, project, path), 'shot/SH003')
  assert.equal(takeReloadShot(tab, key, project, path), undefined)
  for (const changed of [{project:id(2)}, {path:path.replace('001','004')}, {focus:4}, {at:Date.now()-120000}]) {
    save(changed)
    assert.equal(takeReloadShot(tab, key, project, path), undefined)
    assert.equal(values.size,0)
  }
})

test('reload validates the exact shot in the newly read document, including episode, scene and original board type', () => {
  const scene = {key:'scene', shots:[{key:'SH002'}]}
  const content = {ai_short_drama:{episodes:[{key:'E2', scenes:[scene]}]}} as any
  assert.equal(hasShot(content,'shot/E2/scene/SH002'), true)
  assert.equal(hasShot(content,'shot/E1/scene/SH002'), false)
  assert.equal(hasShot(content,'shot/E2/other/SH002'), false)
  assert.equal(hasShot(content,'shot/SH002'), false)
  scene.shots.length = 0
  assert.equal(hasShot(content,'shot/E2/scene/SH002'), false)
  const modern = {creative_video:{shots:[{key:'SH002'}]}} as any
  const legacy = {video:{storyboards:[{key:'SH002'}]}} as any
  assert.equal(hasShot(modern,'shot/SH002'), true)
  assert.equal(hasShot(legacy,'board/SH002'), true)
  assert.equal(hasShot(modern,'board/SH002'), false)
  assert.equal(hasShot(legacy,'shot/SH002'), false)
  assert.equal(hasShot(null,'shot/SH002'), false)
})

import { personalVideos, filmPreviews, projectAspect } from '../src/platform/shot-video.ts'
import { shotPreviewOptions } from '../src/platform/shot-preview-options.ts'
import { projectAssets } from '../src/platform/workbench-assets.ts'

test('shot imports require a single human attachment to a complete shot address and exact version',()=>{
  const op={object:'shot/E1/C/S2',field:'imported_take',action:'attach',value:'vfa1_'+id(5),sha256:'b'.repeat(64)}
  for (const object of [op.object,'shot/S2','board/S2']) assert.deepEqual(orderWorkbench([{...op,object}]),[{...op,object}])
  for (const change of [{field:'original'},{object:'main'},{object:'shot/C/S2'},{object:'board/E1/C/S2'},{task_id:'foreign'},{action:'edit',sha256:undefined}])
    assert.throws(()=>orderWorkbench([{...op,...change}]))
  assert.throws(()=>orderWorkbench([op,{...op,object:'shot/E2/C/S2'}]))
  const files=[5,6,7].map(n=>({path:'workbench/imported_take/'+id(n)+'.mp4',role:'video',file_id:id(10+n),content_ref:{version_id:id(n)}}))
  const original={value:id(15),version:id(8),human:true,file_version:id(5),original_history:{[id(16)]:id(6),[id(17)]:id(9)}}
  const board={[op.object]:{imported_take:original}}
  const project={manifest:{category:'ai_short_drama',files,extensions:{'studio.workbench':board}}}
  verifyWorkbench(project,[op],id(8))
  assert.throws(()=>verifyWorkbench(project,[{...op,value:'vfa1_'+id(6)}],id(8)))
  const byID=new Map(files.map(f=>[f.file_id,f]))
  const {originals}=personalVideos(project,op.object,board,byID)
  assert.deepEqual(originals,[id(15),id(16)])
  assert.deepEqual(filmPreviews(undefined,[],originals),[id(15)])
  assert.deepEqual(filmPreviews(['a','b'],['c'],originals),['c','a','b'])
  const content={ai_short_drama:{globals:[],deliverables:[],usages:[],continuity:[],episodes:['E1','E2'].map(key=>({key,scenes:[{key:'C',shots:[{key:'S2',versions:[],reference_file_ids:[],result_file_ids:[]}]}]}))}}
  const objects=['E1','E2'].map(episode=>({key:'shot/'+episode+'/C/S2',name:episode,position:{episode,scene:'C',shot:'S2'},files:[],formal:true}))
  const options=objects.map(item=>shotPreviewOptions(project,content,item,board))
  assert.deepEqual([...options[0].values()].map(o=>o.label),['最近导入的原片','历史原片 1'])
  assert.equal(options[1].size,0)
  const assets=projectAssets(project,content,board,objects)
  assert.deepEqual(assets.filter(a=>a.uses.some(u=>u.object===op.object)).map(a=>a.file.file_id).sort(),originals)
})

for(const drama of [false,true]) test((drama?'短剧':'MV')+' · 原片留在本镜，优先播放最近一次导入，保留旧版',async t=>{
  const prior=globalThis.window,storage=globalThis.localStorage
  globalThis.window={localStorage:{getItem:()=>null}}
  globalThis.localStorage=globalThis.window.localStorage
  t.after(()=>{globalThis.window=prior;globalThis.localStorage=storage})
  const focus=drama?'shot/E/S/S2':'shot/S2'
  const files=['board.png','project-content.json','personal.mp4','older.mp4'].map((path,i)=>({
    path,file_id:id(i+3),content_ref:{version_id:id(i+10),store_id:id(30),artifact_id:id(i+20)}}))
  const original={value:id(5),version:id(7),human:true,file_version:id(12),original_history:{[id(6)]:id(13)}}
  const project={project_id:id(1),revision_id:id(2),head_revision_id:id(2),can_write:true,
    manifest:{category:drama?'ai_short_drama':'creative_video',name:'夜渡',files,domain_documents:[{document_type:'project-content',file_id:id(4)}],
      extensions:{'studio.workbench':{[focus]:{imported_take:original}}}}}
  const shot={key:'S2',title:'江边',duration_seconds:5,image_file_id:id(3),versions:[],selected_versions:[],result_file_ids:[],reference_file_ids:[]}
  const content=drama?{ai_short_drama:{episodes:[{key:'E',title:'夜渡',scenes:[{key:'S',title:'渡口',shots:[shot]}]}],globals:[],deliverables:[],usages:[],continuity:[]}}:
    {creative_video:{shots:[{key:'S2',storyboard_file_id:id(3),take_keys:[],planned_frames:96}],sequences:[],takes:[],edits:[],packages:[],reviews:[],rights:[],delivery_variants:[],concepts:[],brief:{}}}
  const media=[]
  const reader={project,content,thumbnail:async id=>'blob:'+id,media:async id=>{media.push(id);return 'blob:'+id}}
  const ui=renderer({capability:async()=>[]})
  const view=await ui.mount('components/ProjectWorkbench.vue',{page:'desk',reader,focus,link:()=>'/projects'},'/projects',{routerView:true})
  try{
    assert.match(view.html(),/导入本镜原片/)
    assert.deepEqual(videoChoices(view),[['','最近导入的原片'],[id(6),'历史原片 1']])
    assert.equal(media.at(-1),id(5))
    await view.fill('preview-version',id(6))
    assert.equal(media.at(-1),id(6))
    await view.fill('preview-version','')
    assert.equal(media.at(-1),id(5))
    assert.deepEqual(shot.result_file_ids,[])
  }finally{view.unmount()}
})

test('a recent original run locates just one shot on entry and never overrides a manual choice',async t=>{
  const old=globalThis.window
  globalThis.window={localStorage:{getItem:()=>null}}
  t.after(()=>{ globalThis.window=old })
  const run={service_id:'video',run_id:'vec-20270101054423-0384'}
  const project:any={project_id:id(1),revision_id:id(2),head_revision_id:id(2),latest_video_run_id:run.run_id,
    manifest:{name:'江边',category:'ai_short_drama',domain_documents:[{document_type:'project-content'}],run_refs:[run],files:[]}}
  const episodes=['E1','E2'].map((key,i)=>({key,title:'场景'+i,scenes:[{key:'S1',title:'渡口',shots:[
    {key:'SH001',title:i?'船靠岸':'出发',versions:[],selected_versions:[],reference_file_ids:[],result_file_ids:[],run_ref:i?run:null}
  ]}]}))
  const testReader={projectID:id(1),project,content:{ai_short_drama:{episodes,globals:[],deliverables:[],usages:[],continuity:[]}},dispose(){}}
  const requests=[]
  const ui=renderer({capability:async(name,args)=>{requests.push([name,args]);throw Error('not requested')}})
  async function open(){
    return ui.mount('pages/ProjectBrowser.vue',{testReader},'/ai_short_drama/'+id(1)+'/desk',{routerView:true})
  }
  const current=(view)=>view.html().match(/<button[^>]*data-testid="shot-current".*?<\/button>/)?.[0]??''
  const view=await open()
  try{
    assert.match(view.html(),/▶ 播放视频/)
    assert.match(current(view),/船靠岸/)
    assert.match(current(view),/有视频/)
    assert.doesNotMatch(current(view),/出发/)
    await view.change('shot-episode','E1')
    assert.match(current(view),/出发/)
    assert.doesNotMatch(view.html(),/▶ 播放视频/)
  }finally{view.unmount()}
  for(const change of [
    ()=>{project.latest_video_run_id='vec-20270101054423-0385'},
    ()=>{project.latest_video_run_id=run.run_id;project.manifest.run_refs=[]},
    ()=>{project.manifest.run_refs=[run,run]},
    ()=>{project.manifest.run_refs=[run];episodes[0].scenes[0].shots[0].run_ref=run},
    ()=>{episodes[0].scenes[0].shots[0].run_ref=null;delete project.latest_video_run_id},
  ]){
    change()
    const back=await open()
    try{assert.match(current(back),/出发/);assert.doesNotMatch(current(back),/船靠岸|有视频/)}finally{back.unmount()}
  }
  assert.equal(requests.length,0)
})

test('one fixed movie has one choice even when the selected file is a second alias, and references stay out',async t=>{
  const old=globalThis.window
  globalThis.window={localStorage:{getItem:()=>null}}
  t.after(()=>{globalThis.window=old})
  const files=[3,4,5,6].map(n=>({file_id:id(n),path:'video/'+n+'.mp4',
    content_ref:{store_id:id(7),artifact_id:id(n===4?13:n+10),version_id:id(n===4?23:n+20)}}))
  const project={project_id:id(1),revision_id:id(2),head_revision_id:id(2),
    manifest:{category:'ai_short_drama',name:'夜渡',files,domain_documents:[{document_type:'project-content'}]}}
  const shot={key:'SH1',title:'船',versions:[],selected_versions:[],reference_file_ids:[id(6)],
    result_file_ids:[id(3),id(4),id(5)],selected_result_file_id:id(4)}
  const episodes=[{key:'E',title:'夜',scenes:[{key:'S',title:'渡口',shots:[shot]}]}]
  const played=[]
  const reader={project,content:{ai_short_drama:{episodes,globals:[],deliverables:[],usages:[],continuity:[]}},
    media:async file=>{played.push(file);return 'blob:'+file}}
  const ui=renderer({capability:async()=>({})})
  const view=await ui.mount('components/ProjectWorkbench.vue',{reader,focus:'shot/E/S/SH1',page:'desk',link:()=>'/projects'},'/projects',{routerView:true})
  t.after(()=>view.unmount())
  assert.deepEqual(videoChoices(view),[['','已选用'],[id(5),'视频 1']])
  assert.equal(played.at(-1),id(4))
  await view.fill('preview-version',id(5))
  assert.equal(played.at(-1),id(5))
  await view.fill('preview-version','')
  assert.equal(played.at(-1),id(4))
  assert.equal(shot.selected_result_file_id,id(4))
})

test('shot lookup searches the full drama, scopes repeated numbers, and retains each unsaved direction', async t=>{
  const old=globalThis.window
  globalThis.window={localStorage:{getItem:()=>null}}
  t.after(()=>{globalThis.window=old})
  const files=[3,4].map(n=>({file_id:id(n),path:'clip'+n+'.mp4',content_ref:{store_id:id(6),artifact_id:id(n+10),version_id:id(n+20)}}))
  const project={project_id:id(1),revision_id:id(2),head_revision_id:id(2),can_write:true,
    manifest:{name:'夜渡',category:'ai_short_drama',files,domain_documents:[{document_type:'project-content'}]}}
  const episodes=['上集','下集'].map((title,i)=>({key:'E'+i,title,scenes:[{key:'S',title:'码头',shots:[
    {key:'SH003',title:i?'风灯熄灭':'风灯亮起',versions:[],selected_versions:[],reference_file_ids:[id(4)],result_file_ids:i?[id(3)]:[]},
    {key:'SH013',title:'船靠岸',versions:[],selected_versions:[],reference_file_ids:[],result_file_ids:[]},
  ]}]}))
  episodes[0].scenes[0].shots[1].result_file_ids=[id(4)]
  const media=[],calls=[]
  const testReader={projectID:id(1),project,content:{ai_short_drama:{episodes,globals:[],deliverables:[],usages:[],continuity:[]}},
    media:async key=>{media.push(key);return 'blob:'+key},dispose(){}}
  const ui=renderer({capability:async name=>{calls.push(name);throw Error('unexpected capability')}})
  const view=await ui.mount('pages/ProjectBrowser.vue',{testReader},'/ai_short_drama/'+id(1)+'/desk',{routerView:true})
  t.after(()=>view.unmount())
  const results=()=>view.html().match(/<div[^>]*role="listbox"[^>]*>(.*?)<\/div>/s)?.[1] || ''
  // The desk now opens on the first shot with a result. Move to the
  // empty namesake before testing search and its reference-only video.
  assert.match(view.html(),/data-testid="shot-current"[^>]*value="shot\/E0\/S\/SH013"/)
  assert.deepEqual(media,[id(4)])
  await view.click('shot-current')
  await view.click('pick-shot/E0/S/SH003')
  assert.deepEqual(media,[id(4)])
  media.length=0
  await view.input('workbench-input','上集留灯')
  await view.click('shot-current')
  assert.match(results(),/风灯亮起/)
  assert.doesNotMatch(results(),/风灯熄灭/)
  await view.input('shot-query','无此镜')
  assert.match(view.html(),/没有找到镜头/)
  for (const q of ['３','sh003','风灯','第 3 镜','ＳＨ-００３','S3']) {
    await view.input('shot-query',q)
    assert.match(results(),/上集/)
    assert.match(results(),/下集/)
    assert.match(results(),/码头/)
    assert.equal(results().match(/role="option"/g)?.length,2)
    assert.equal(results().match(/有视频/g)?.length,1)
    assert.doesNotMatch(results(),/船靠岸/)
  }
  assert.deepEqual(media,[])
  await view.click('pick-shot/E1/S/SH003')
  assert.doesNotMatch(view.html(),/上集留灯|data-testid="shot-query"/)
  assert.ok(view.html().includes('/production/shots/E1/S/SH003'))
  assert.deepEqual(media,[id(3)])
  await view.input('workbench-input','下集灭灯')
  await view.click('shot-current')
  await view.input('shot-query','亮起')
  assert.equal(results().match(/role="option"/g)?.length,1)
  await view.click('pick-shot/E0/S/SH003')
  assert.match(view.html(),/上集留灯/)
  await view.change('shot-episode','E1')
  assert.match(view.html(),/下集灭灯/)
  assert.deepEqual(calls,[])
  assert.equal(project.manifest.extensions,undefined)
})

for (const category of ['creative_video', 'video', 'ai_short_drama']) {
  test(category + ' opens on a movie when several later shots have one, without overriding an explicit empty shot', async t => {
    const prior = globalThis.window
    globalThis.window = {localStorage:{getItem:()=>null}}
    t.after(()=>{globalThis.window=prior})
    const drama = category === 'ai_short_drama'
    const key = (n:number) => (drama ? 'shot/E/S/' : category==='video' ? 'board/' : 'shot/') + 'S'+n
    const files = [2,3].map(n=>({path:'takes/'+n+'.mp4',file_id:id(n+10),
      content_ref:{version_id:id(n+20),store_id:id(30),artifact_id:id(n+40)}}))
    const shots = [1,2,3].map(n=>({key:'S'+n,title:'渡口'+n,versions:[],selected_versions:[],
      planned_frames:96,duration_seconds:4,reference_file_ids:n===1?[id(12)]:[],result_file_ids:[],take_keys:[]}))
    const board = Object.fromEntries([3,2].map(n=>[key(n),{imported_take:{
      value:id(n+10),version:id(n+50),human:true,file_version:id(n+20)}}]))
    const project={project_id:id(1),revision_id:id(2),head_revision_id:id(2),manifest:{
      name:'渡口',category,files,domain_documents:[{document_type:'project-content'}],extensions:{'studio.workbench':board}}}
    const content = {[category]:drama ? {episodes:[{key:'E',title:'夜渡',scenes:[{key:'S',title:'岸边',shots}]}],
      globals:[],deliverables:[],usages:[],continuity:[]} : category==='video' ? {storyboards:shots,cast:[],outputs:[]} :
      {shots,sequences:[{shot_keys:['S1','S3','S2']}],takes:[],edits:[],packages:[],reviews:[],rights:[],delivery_variants:[],concepts:[],brief:{}}}
    const ui=renderer({capability:async()=>[]})
    async function check(focus:string, expected:number) {
      const played:string[]=[]
      const reader={project,content,media:async (file:string)=>{played.push(file);return 'blob:'+file}}
      const view=await ui.mount('components/ProjectWorkbench.vue',{page:'desk',reader,focus,link:()=>'/projects'},'/projects',{routerView:true})
      try {
        if (drama) assert.equal(view.html().match(/data-testid="shot-current"[^>]*value="([^"]+)"/)?.[1],key(expected))
        else assert.equal(view.html().match(/data-testid="object-([^"]+)"[^>]*aria-pressed="true"/)?.[1],key(expected))
        if (!drama) assert.equal(view.html().match(/aria-label="有视频"/g)?.length ?? 0,Object.keys(board).length)
        if (expected===1) assert.deepEqual(played,[])
        else assert.deepEqual([...new Set(played)],[id(expected+10)])
      } finally { view.unmount() }
    }
    await check('', category==='creative_video' ? 3 : 2)
    await check(key(1),1)
    await check(key(3),3)
    if (drama) {
      board[key(3)].first={value:'1',human:true,version:id(63)}
      await check('',3)
    }
    delete board[key(2)]
    delete board[key(3)]
    await check('',1)
  })
}

for (const state of ['ready','missing','unrelated','oversize','duplicate','late','editing']) {
  test('a linked task and an imported shot share the player only after verification: '+state, async t=>{
    const old=globalThis.window
    globalThis.window={localStorage:{getItem:()=>null}}
    t.after(()=>{globalThis.window=old})
    const run={service_id:'video',run_id:'vec-20261230082111-0703'}
    const files=[3,4].map(n=>({path:'take'+n+'.mp4',file_id:id(n),
      content_ref:{version_id:id(n+10),store_id:id(20),artifact_id:id(n+20)}}))
    const focus='shot/E1/S1/S3'
    const original={value:id(3),version:id(9),human:true,file_version:id(13)}
    const project={project_id:id(1),revision_id:id(2),head_revision_id:id(2),can_write:state==='editing',manifest:{
      category:'ai_short_drama',name:'夜渡',files,domain_documents:[{document_type:'project-content'}],run_refs:[run],
      extensions:{'studio.workbench':{[focus]:{imported_take:original}}}}}
    const shot={key:'S3',title:'过桥',run_ref:run,versions:[],selected_versions:[],result_file_ids:[],reference_file_ids:[id(4)]}
    const episodes=[{key:'E1',title:'夜',scenes:[{key:'S1',title:'桥',shots:[shot,{...shot,key:'S4',title:'岸',run_ref:null}]}]}]
    const played:string[]=[],calls:unknown[]=[]
    const reader={projectID:id(1),project,content:{ai_short_drama:{episodes,globals:[],deliverables:[],usages:[],continuity:[]}},
      media:async (file:string)=>{played.push(file);return 'blob:'+file},dispose(){}}
    const gate=Promise.withResolvers<void>()
    const ui=renderer({capability:async(name,input)=>{
      calls.push([name,input])
      if (state==='late' || state==='editing') await gate.promise
      if (state==='missing') throw Error('CONTENT_DENIED')
      return {status:'hit',mime:'video/mp4',artifact_id:'vfa1_'+id(state==='duplicate'?13:state==='unrelated'?14:15),
        size:state==='oversize'?200*1024*1024:12,sha256:'a'.repeat(64),video_window:[10,10]}
    }})
    const view=await ui.mount('pages/ProjectBrowser.vue',{testReader:reader},'/ai_short_drama/'+id(1)+'/desk',{routerView:true})
    t.after(()=>view.unmount())
    assert.deepEqual(calls,[['artifact.read',{mode:'metadata',project_video_run_id:run.run_id,project_id:id(1),project_revision_id:id(2)}]])
    if(state==='late'){
      await view.click('shot-next')
      gate.resolve()
      await new Promise(r=>setImmediate(r))
      assert.doesNotMatch(view.html(),/播放视频|本镜回片|导入的原片/)
      assert.deepEqual(played,[])
    } else if (state==='editing') {
      await view.input('workbench-input','保留桥边的灯')
      assert.match(view.html(),/保留桥边的灯/)
      gate.resolve()
      await view.settle()
      assert.match(view.html(),/有新视频/)
      assert.match(view.html(),/保留桥边的灯/)
      assert.equal(played.at(-1),id(3))
      await view.click('latest-film')
      assert.match(view.html(),/▶ 播放视频/)
      assert.match(view.html(),/保留桥边的灯/)
      assert.doesNotMatch(view.html(),/有新视频/)
    } else if (state==='ready') {
      assert.deepEqual(videoChoices(view),[['','本镜回片'],[id(3),'最近导入的原片']])
      assert.deepEqual(played,[])
      await view.fill('preview-version',id(3))
      assert.equal(played.at(-1),id(3))
      await view.fill('preview-version','')
      assert.match(view.html(),/▶ 播放视频/)
    } else {
      assert.deepEqual(videoChoices(view),[])
      assert.doesNotMatch(view.html(),/▶ 播放视频|最新视频/)
      assert.match(view.html(),/最近导入的原片/)
      assert.deepEqual(played,[id(3)])
    }
    assert.equal(calls.length,1)
    assert.equal(shot.run_ref,run)
    assert.deepEqual(shot.result_file_ids,[])
  })
}

test('project aspect and edited seconds survive model changes, unsupported choices and reopening the same shot', async t=>{
  const old=globalThis.sessionStorage, data=new Map()
  globalThis.sessionStorage={getItem:k=>data.get(k)??null,setItem:(k,v)=>data.set(k,v)}
  t.after(()=>{globalThis.sessionStorage=old})
  const project={project_id:id(1),revision_id:id(2),manifest:{category:'ai_short_drama',files:[],domain_documents:[]}}
  const fields={prompt:{value:'走向江边',version:id(3),human:true}}
  const model={mode:'image_to_video',path:'sample',referenceCount:1,personalBlockers:[],aspectRatios:['16:9','9:16','1:1'],
    durations:[4,6,8],seconds:{minimum:4,maximum:8},qualityProfiles:[],resolutions:[]}
  const requests=[]
  const ui=renderer({capability:async(_,req)=>{
    if(req.action==='catalog')return [{...model,model:'A',label:'A'},{...model,model:'B',label:'B',aspectRatios:['16:9']},
      {...model,model:'C',label:'C',durations:[4],aspectRatios:['9:16','16:9','1:1']}]
    requests.push([req.action,req.object,req.aspectRatio,req.durationSeconds])
    return {status:'quoted',projectId:id(1),revisionId:id(2),uncertain:false,lines:['测试消耗']}
  }})
  const mount=(object='shot/E/S/S2',projectAspect='9:16',shotSeconds=4)=>ui.mount('components/WorkbenchGeneration.vue',{
    project,object,projectAspect,shotSeconds,medium:'video',fields,shotFrame:{version:id(6),file_version:id(7)},frameReady:true,disabled:false
  })
  const view=await mount()
  t.after(view.unmount)
  await view.click('generate')
  assert.deepEqual(requests.at(-1),['quote','shot/E/S/S2','9:16',4])
  await view.fill('generation-aspect','1:1')
  assert.doesNotMatch(view.html(),/确认生成/)
  await view.fill('generation-duration',6)
  await view.fill('generation-model',1)
  assert.match(view.html(),/不支持.*1:1/)
  await view.click('generate')
  assert.equal(requests.length,1)
  assert.match(view.html(),/data-testid="generation-aspect"/)
  await view.fill('generation-model',2)
  assert.match(view.html(),/不支持.*时长/)
  await view.fill('generation-model',0)
  await view.click('generate')
  assert.deepEqual(requests.at(-1),['quote','shot/E/S/S2','1:1',6])
  for(const [object,ratio,duration,want,seconds] of [
    ['shot/E/S/S2','9:16',4,'1:1',6],['shot/E2/S/S2','9:16',4,'9:16',4],
    ['shot/E/S/S2','16:9',8,'16:9',8]
  ]){
    const opened=await mount(object,ratio,duration)
    try{
      await opened.click('generate')
      assert.deepEqual(requests.at(-1),['quote',object,want,seconds])
    }finally{opened.unmount()}
  }
  assert.equal(requests.length,5)
})

test('a fractional shot plan stays intact until the user chooses whole seconds', async t => {
  const previous = Object.getOwnPropertyDescriptor(globalThis, 'document')
  Object.defineProperty(globalThis, 'document', {configurable:true, value:{activeElement:null}})
  t.after(() => previous ? Object.defineProperty(globalThis, 'document', previous) : Reflect.deleteProperty(globalThis, 'document'))
  const project = { project_id:id(1), revision_id:id(2), manifest:{ category:'creative_video', files:[], domain_documents:[] } }
  const requests = []
  const ui = renderer({ capability: async (_, input) => {
    if (input.action === 'catalog') return [{ model:'A', label:'A', mode:'image_to_video', path:'sample', referenceCount:1,
      personalBlockers:[], aspectRatios:['16:9'], resolutions:[], qualityProfiles:[], seconds:{minimum:4, maximum:15} }]
    requests.push([input.action, input.durationSeconds])
    return {status:'quoted', projectId:id(1), revisionId:id(2), uncertain:false, lines:['测试费用']}
  } })
  const view = await ui.mount('components/WorkbenchGeneration.vue', {
    project, object:'shot/SH001', shotSeconds:75/24, medium:'video',
    fields:{prompt:{value:'夜渡', human:true, version:id(3)}},
    shotFrame:{version:id(6), file_version:id(7)}, frameReady:true, disabled:false,
  })
  try {
    assert.match(view.html(), /4 至 15 之间的整数秒/)
    await view.click('generate')
    assert.deepEqual(requests, [])
    await view.fill('generation-seconds', 5)
    await view.click('generate')
    assert.deepEqual(requests, [['quote', 5]])
  } finally { view.unmount() }
})

test('storyboard generation uses the project aspect except for editing at original dimensions',async t=>{
  const project={project_id:id(1),revision_id:id(2),manifest:{category:'creative_video',files:[
    {file_id:id(3),path:'original.png',content_ref:{version_id:id(4)}}]}}
  const fields={prompt:{value:'雨中的渡口',version:id(5),human:true}}
  const quoted=[]
  const ui=renderer({capability:async(_,req)=>{
    if(req.action==='catalog')return [{mode:'generate',path:'sample',model:'A',label:'A',personalBlockers:[],
      aspectRatios:['16:9','9:16'],edit:{max:1,inheritAspect:true},qualityProfiles:[],resolutions:[]}]
    quoted.push(req)
    return {status:'quoted',projectId:id(1),revisionId:id(2),uncertain:false,lines:['费用']}
  }})
  for(const edit of [false,true]){
    if(edit)fields.reference={value:id(3),file_version:id(4)}
    const page=await ui.mount('components/WorkbenchGeneration.vue',{project,object:'frame/S2',medium:'image',
      fields,projectAspect:'9:16',disabled:false})
    try{
      await page.click('generate')
      assert.equal(quoted.at(-1).aspectRatio,edit?undefined:'9:16')
      assert.equal(quoted.at(-1).edit,edit?true:undefined)
    }finally{page.unmount()}
  }
})

test('video aspect reads explicit project proportions or consistent creative delivery sizes only',()=>{
  const variants=(...sizes)=>projectAspect({creative_video:{delivery_variants:sizes.map(([width,height])=>({width,height}))}})
  assert.equal(projectAspect({ai_short_drama:{aspect:' 9 ∶ 16 '}}),'9:16')
  assert.equal(projectAspect({video:{aspect:'2.39：1'}}),'2.39:1')
  assert.equal(projectAspect({video:{aspect:'横版或竖版'}}),undefined)
  assert.equal(projectAspect({ai_short_drama:{aspect:'0:9'}}),undefined)
  assert.equal(variants([1080,1920],[720,1280]),'9:16')
  assert.equal(variants([1080,1080]),'1:1')
  assert.equal(variants([720,1280],[1280,720]),undefined)
  assert.equal(variants([1080,1920],[0,0]),undefined)
  assert.equal(variants(),undefined)
})

test('shot polling pauses during unsaved edits and resumes the same task on revert', async t => {
  const { reactive, nextTick } = await import('vue')
  const storage = globalThis.localStorage, previous = globalThis.document
  globalThis.localStorage = {getItem:()=>null, setItem:()=>{}}
  globalThis.document = {hidden:false}
  t.after(() => {globalThis.localStorage=storage; globalThis.document=previous})
  const task = {status:'queued', intentId:id(3), taskId:'video-A', revision:id(2), model:'A'}
  const calls = []
  const ui = renderer({capability:async (_,req) => {
    if (req.action==='catalog') return []
    calls.push([req.action,req.intentId])
    return task
  }})
  const props = reactive({
    project:{project_id:id(1),revision_id:id(2),manifest:{category:'creative_video',files:[]}},
    object:'shot/S2',medium:'video',disabled:false,unsaved:false,frameReady:true,
    shotFrame:{version:id(6),file_version:id(7)},
    fields:{prompt:{value:'向前走',version:id(4)},generation:{value:JSON.stringify(task),version:id(5)}},
  })
  const view = await ui.mount('components/WorkbenchGeneration.vue',props)
  try {
    assert.deepEqual(calls,[])
    await view.click('query-generation')
    const lookup = ['status',task.intentId]
    assert.deepEqual(calls,[lookup])
    // Restart the timer under the test clock after the renderer has settled.
    props.disabled=true
    await nextTick()
    t.mock.timers.enable({apis:['setTimeout']})
    props.disabled=false
    await nextTick()
    props.unsaved=true
    await nextTick()
    t.mock.timers.tick(5000)
    await nextTick()
    assert.deepEqual(calls,[lookup])
    props.unsaved=false
    await nextTick()
    t.mock.timers.tick(4000)
    await nextTick()
    assert.deepEqual(calls,[lookup,lookup])
  } finally {view.unmount()}
})

test('accepted formal shot follows the project head without another shoot, even across the submitted revision', async t => {
  const oldWindow = globalThis.window
  globalThis.window = {localStorage:{getItem:()=>null}}
  t.after(()=>{globalThis.window=oldWindow})
  const calls=[], reads=[], saves=[]
  const {createHash}=await import('node:crypto')
  const file = (n,path) => ({file_id:id(n),path,content_ref:{version_id:id(n+10),store_id:id(40),artifact_id:id(n+20)}})
  const root='Production/S03/'+id(4)+'/'
  const frame=file(3,root+'start.png'), doc=file(6,'Production/project-content.json')
  const take=file(7,root+'take.mp4')
  let phase='submitted', mismatch=false
  const project={project_id:id(1),revision_id:id(2),head_revision_id:id(2),can_write:true,production_phase:'approved',
    manifest:{category:'creative_video',name:'风铃',domain_documents:[{document_type:'project-content',file_id:doc.file_id}],files:[doc,frame]}}
  const reader={project,content:{creative_video:{shots:[{key:'S03',storyboard_file_id:id(3),take_keys:[],planned_frames:144}],
    sequences:[],takes:[],edits:[],packages:[],reviews:[],rights:[],delivery_variants:[],concepts:[],direction:"music_video",brief:{key:"main",goal:"听风"}}},thumbnail:async()=> 'blob:frame'}
  let payload=''
  const before=globalThis.location
  globalThis.location=new URL('https://test.invalid/')
  t.after(()=>{globalThis.location=before})
  const fetchBefore=globalThis.fetch
  globalThis.fetch=async()=>new Response(payload)
  t.after(()=>{globalThis.fetch=fetchBefore})
  const ui=renderer({
    capability:async(_,input)=>{
      calls.push(input.action)
      if(input.action==='shoot_info')return {model:'minimax-h3-ref2va',prompt:'风铃晃动',seconds:6,status:'approved',
        frameFile:id(3),frameVersion:frame.content_ref.version_id,pending:true}
      return {status:'accepted'}
    },
    read:async (name,args)=>{
      reads.push([name,args])
      if (name==='artifact.read') {
        const film=structuredClone(reader.content.creative_video)
        if(phase==='archived') {
          film.shots[0].take_keys=[id(4)]
          film.takes=[{key:id(4),shot_key:mismatch?'S04':'S03',status:'candidate',file_id:take.file_id}]
        }
        payload=JSON.stringify({kind:'project-content',schema_version:1,category:'creative_video',creative_video:film})
        const sha256=createHash('sha256').update(payload).digest('hex')
        return {version:{...doc.content_ref,sha256,size:Buffer.byteLength(payload),mime:'application/json'},
          content_path:'/studio/media/'+'a'.repeat(64)+'/'+sha256+'/original-v1'}
      }
      const rev=id(phase==='submitted'?8:phase==='failed'?9:mismatch?10:11)
      const result=phase==='failed'?file(7,root+'failed.json'):take
      return {...project,production_phase:phase,revision_id:rev,head_revision_id:rev,
        manifest:{...project.manifest,files:phase==='submitted'?[doc,frame]:[doc,frame,result]}}
    },
  })
  const mount=()=>ui.mount('components/ProjectWorkbench.vue',{reader,onSaved:r=>saves.push(r),page:'desk',focus:'shot/S03',link:()=>'/projects'},'/projects',{routerView:true})
  const view=await mount()
  try {
    ui.lifecycle('hidden')
    const {nextTick}=await import('vue')
    await nextTick()
    t.mock.timers.enable({apis:['setTimeout']})
    t.mock.timers.tick(12000)
    assert.deepEqual(reads,[])
    ui.lifecycle('active')
    await nextTick()
    for (let i=1;i<=2;i++) {
      t.mock.timers.tick(10000)
      await nextTick()
      assert.equal(reads.length,i)
      assert.deepEqual(reads.at(-1),['project.open',{project_id:id(1)}])
    }
    assert.deepEqual(calls,['shoot_info'])
    assert.match(view.html(),/查询原任务/)
  } finally {view.unmount()}
  t.mock.timers.tick(20000)
  assert.equal(reads.length,2)
  t.mock.timers.reset()
  for (const scenario of ['wrong shot','failed','archived']) {
    phase=scenario==='failed'?'failed':'archived'
    mismatch=scenario==='wrong shot'
    const page=await mount()
    try {
      ui.lifecycle('hidden')
      const {nextTick}=await import('vue')
      await nextTick()
      t.mock.timers.enable({apis:['setTimeout']})
      ui.lifecycle('active')
      await nextTick()
      t.mock.timers.tick(4000)
      t.mock.timers.reset()
      await page.settle()
      assert.equal(saves.length,mismatch?0:1,scenario)
      if(!mismatch) {
        const saved=saves.pop()
        assert.equal(saved.project.production_phase,phase)
        assert.equal(saved.project.revision_id,saved.project.head_revision_id)
        saved.dispose()
      }
    } finally {page.unmount()}
  }
  assert.deepEqual(calls,Array(4).fill('shoot_info'))
})

for(const category of ['ai_short_drama','creative_video','video']){
  test(category+' keeps the same shot playable after another board changes without promoting its older receipt',async t=>{
    const old=globalThis.window
    globalThis.window={localStorage:{getItem:()=>null}}
    t.after(()=>{globalThis.window=old})
    const drama=category==='ai_short_drama', legacy=category==='video'
    const key=drama?'shot/E/S/B':legacy?'board/B':'shot/B'
    const files=['board.png','content.json','clip.mp4'].map((path,i)=>({file_id:id(3+i),path,content_ref:{version_id:id(10+i),store_id:id(20),artifact_id:id(30+i)}}))
    const pin={value:id(3),version:id(7),human:true,file_version:id(10)}
    const row={prompt:{value:'转身',version:id(9),human:true}}
    const board={[key]:row,[key.replace(/^[^/]+/,'frame')]:{adopted:pin}}
    const project={project_id:id(1),revision_id:id(2),head_revision_id:id(2),manifest:{name:'渡口',category,files,
      domain_documents:[{document_type:'project-content',file_id:id(4)}],extensions:{'studio.workbench':board}}}
    const shots=['A','B','C'].map(key=>({key,title:key,versions:[],selected_versions:[],reference_file_ids:[],result_file_ids:[],take_keys:[],
      duration_seconds:4,image_file_id:key==='B'?id(3):null,storyboard_file_id:key==='B'?id(3):null}))
    const content={[category]:drama?{episodes:[{key:'E',title:'江岸',scenes:[{key:'S',title:'入夜',shots}]}],globals:[],usages:[],continuity:[],deliverables:[]}:
      legacy?{storyboards:shots,cast:[],outputs:[]}:{shots,sequences:[],takes:[],edits:[],packages:[],reviews:[],rights:[],delivery_variants:[],concepts:[],brief:{}}}
    const stamp=[previewInputsFor(project,row),key,id(18),pin.version,pin.file_version].join('|')
    row.generation={value:'',version:id(13),human:true,candidate_inputs:{[id(12)]:stamp}}
    row.candidate={value:id(5),version:id(14),human:true,file_version:id(12)}
    const ui=renderer({capability:async()=>[]})
    const reader={project,content,media:async id=>'blob:'+id,thumbnail:async id=>'blob:'+id}
    async function render(page,focus=''){
      const overview=page==='panorama'&&!drama
      const view=await ui.mount(overview?'components/video/VideoOverview.vue':'components/ProjectWorkbench.vue',
        {...(overview?{}:{page}),reader,focus,link:()=>'/projects'},'/projects',{routerView:true})
      try{return view.html()}finally{view.unmount()}
    }
    const before=JSON.stringify(project)
    const desk=await render('desk')
    assert.ok(desk.includes('blob:'+id(5)))
    assert.match(desk,/上一版视频/)
    assert.doesNotMatch(desk,/最新视频|还没有拍摄视频/)
    assert.match(desk,/有视频/)
    const overview=await render('panorama')
    assert.match(overview,/video-open/)
    assert.match(overview,/上一版视频/)
    assert.deepEqual(personalVideos(project,key,board,new Map(files.map(f=>[f.file_id,f]))).current,[])
    assert.equal(JSON.stringify(project),before)
    assert.ok(!(await render('desk',key.slice(0,-1)+'A')).includes('blob:'+id(5)))
    shots[1].image_file_id=shots[1].storyboard_file_id=null
    assert.doesNotMatch(await render('panorama'),/video-open/)
    shots[1].image_file_id=shots[1].storyboard_file_id=pin.value
    pin.version=id(19)
    assert.doesNotMatch(await render('panorama'),/video-open/)
    assert.ok(!(await render('desk',key)).includes('blob:'+id(5)))
  })
}

test('first visit finds a later combined preview and keeps explicit empty targets',async t=>{
  const old=globalThis.window
  globalThis.window={localStorage:{getItem:()=>null}}
  t.after(()=>{globalThis.window=old})
  const field=value=>({value,version:id(3),human:true})
  const group={order:field('["B","C"]'),generation:{...field(''),candidate_inputs:{[id(5)]:'a'.repeat(64)}},candidate:{...field(id(4)),file_version:id(5)}}
  const project={project_id:id(1),revision_id:id(2),head_revision_id:id(2),manifest:{category:'ai_short_drama',name:'片',
    files:[{file_id:id(4),path:'sample.mp4',content_ref:{version_id:id(5),artifact_id:id(6),store_id:id(7)}}],
    domain_documents:[],extensions:{'studio.workbench':{'range/E2/S/B/C':group}}}}
  const content={ai_short_drama:{globals:[],usages:[],continuity:[],deliverables:[],episodes:['E1','E2'].map(key=>({key,title:key,scenes:[
    {key:'S',title:'河畔',shots:['A','B','C'].map(key=>({key,title:key,versions:[],selected_versions:[],reference_file_ids:[],result_file_ids:[]}))}]}))}}
  const ui=renderer({capability:async()=>[]})
  for(const focus of ['', 'shot/E1/S/B','shot/E2/S/A']){
    const view=await ui.mount('components/ProjectWorkbench.vue',{reader:{project,content,media:async id=>'blob:'+id},page:'desk',focus,link:()=>'/projects'},'/projects',{routerView:true})
    try{
      assert.equal(view.html().match(/data-testid="shot-current"[^>]*value="([^"]+)"/)?.[1],focus||'shot/E2/S/B')
      assert.equal(view.html().includes('合拍样片'),!focus)
    }finally{view.unmount()}
  }
})

for (const category of ['creative_video','ai_short_drama']) {
  test(category+' never restores a rejected take from workbench history on the desk or overview', async t=>{
    const old=globalThis.window
    globalThis.window={localStorage:{getItem:()=>null}}
    t.after(()=>{globalThis.window=old})
    const drama=category==='ai_short_drama'
    const key=drama?'shot/E/S/B':'shot/B'
    const files=['board.png','content.json','clip.mp4'].map((path,i)=>({file_id:id(3+i),path,
      content_ref:{version_id:id(10+i),store_id:id(20),artifact_id:id(30+i)}}))
    const pin={value:id(3),version:id(7),human:true,file_version:id(10)}
    const row={prompt:{value:'转身',version:id(9),human:true}}
    const board={[key]:row,[key.replace(/^shot/,'frame')]:{adopted:pin}}
    const project={project_id:id(1),revision_id:id(2),head_revision_id:id(2),manifest:{name:'渡口',category,files,
      domain_documents:[{document_type:'project-content',file_id:id(4)}],extensions:{'studio.workbench':board}}}
    const take={key:'t',shot_key:'B',file_id:id(5),status:'rejected'}
    const version={key:'v',label:'退回条次',purpose:'shot_video',review:{state:'rejected'},
      file_refs:[{purpose:'video',file_id:id(5),content_ref:files[2].content_ref}]}
    const shot={key:'B',title:'过桥',versions:[version],selected_versions:[],reference_file_ids:[],result_file_ids:[id(5)],
      take_keys:['t'],duration_seconds:4,image_file_id:id(3),storyboard_file_id:id(3)}
    const content=drama?{ai_short_drama:{episodes:[{key:'E',title:'江岸',scenes:[{key:'S',title:'入夜',shots:[shot]}]}],
      globals:[],usages:[],continuity:[],deliverables:[]}}:
      {creative_video:{shots:[shot],sequences:[],takes:[take],edits:[],packages:[],reviews:[],rights:[],delivery_variants:[],concepts:[],brief:{}}}
    row.candidate={value:id(5),version:id(14),human:true,file_version:id(12)}
    const ui=renderer({capability:async()=>[]})
    const reader={project,content,media:async id=>'blob:'+id,thumbnail:async id=>'blob:'+id}
    for (const doc of [id(18),id(11)]) {
      const stamp=[previewInputsFor(project,row),key,doc,pin.version,pin.file_version].join('|')
      row.generation={value:'',version:id(13),human:true,candidate_inputs:{[id(12)]:stamp}}
      const before=JSON.stringify(project)
      for (const page of ['desk','panorama']) {
        const overview=page==='panorama'&&!drama
        const view=await ui.mount(overview?'components/video/VideoOverview.vue':'components/ProjectWorkbench.vue',
          {...(overview?{}:{page}),reader,focus:key,link:()=>'/projects'},'/projects',{routerView:true})
        try {
          assert.ok(!view.html().includes('blob:'+id(5)),page)
          assert.doesNotMatch(view.html(),/video-open|上一版视频|shot-playback/)
          if(page==='desk')assert.match(view.html(),/还没有拍摄视频/)
        }finally{view.unmount()}
      }
      assert.equal(JSON.stringify(project),before)
    }
  })
}
