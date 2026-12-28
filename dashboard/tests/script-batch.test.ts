import test from 'node:test'
import assert from 'node:assert/strict'
import { renderer } from './vue-render.ts'
import { batchDrafts, slot } from '../src/platform/script-batch.ts'
import { orderWorkbench, type Workbench, type WorkbenchChange } from '../src/platform/workbench.ts'
import { reactive } from 'vue'

const id = (n: number) => '01900000-0000-7000-8000-' + String(n).padStart(12, '0')
function session() {
  const entries = new Map<string, string>()
  const localStorage = {
    getItem: (k: string) => entries.get(k) ?? null,
    setItem: (k: string, v: string) => entries.set(k, v),
    removeItem: (k: string) => entries.delete(k),
  }
  return { confirm: () => true, localStorage, entries }
}
const field = (value: string) => ({ value, human: true, version: id(3) })
test('batch snapshots the source independently of the title and polish instructions', () => {
  const source = {
    outline: field('大纲'),
    idea: field('故事'),
    characters: field('站长'),
    direction: field('视角'),
    requirement: field('精修'),
    prompt: field('别稿'),
  }
  const { keys, ops } = batchDrafts(id(4), 20, true, source)
  assert.equal(new Set(keys).size, 20)
  assert.deepEqual([...keys].sort(), keys)
  assert.deepEqual(slot(keys[6]), { number: 7, story: true })
  assert.equal(slot('draft/' + id(3)), undefined)
  assert.equal(orderWorkbench(ops).length, 100)
  assert.deepEqual(
    ops.filter((x) => x.object === keys[6]).map((x) => x.value),
    ['故事方案 7', '大纲', '视角', '故事', '站长'],
  )
})

test('mounted writer keeps the seventh instruction across a failure, rename, reopen and single retry', async (t) => {
  const old = Object.getOwnPropertyDescriptor(globalThis, 'window')
  Object.defineProperty(globalThis, 'window', { configurable: true, value: session() })
  t.after(() => {
    if (old) Object.defineProperty(globalThis, 'window', old)
    else Reflect.deleteProperty(globalThis, 'window')
  })
  const project = reactive({
    project_id: id(1),
    revision_id: id(2),
    manifest: { extensions: { 'studio.production_format': 'batch' } },
  })
  const data = reactive<Workbench>({
    main: { outline: field('大纲'), direction: field('不同人物视角'), requirement: field('精修时删去一句') },
  })
  const calls: any[] = []
  const view = renderer({
    request: async (req: any) => {
      const b = req.body
      if (req.path.endsWith('_available')) return { status: 200, data: { ...b, available: true } }
      calls.push(b)
      if (calls.length === 7) return { status: 429 }
      return { status: 200, data: { ...b, revision_id: b.expected_revision_id, text: '稿件' + calls.length } }
    },
  })
  let rev = 10
  const save = async (ops: WorkbenchChange[]) => {
    for (const op of orderWorkbench(ops)) {
      const obj = (data[op.object] ??= {})
      assert(!obj[op.field])
      obj[op.field] = field(op.value!)
    }
    project.revision_id = id(++rev)
    return true
  }
  const mount = (object: string) =>
    view.mount('components/ScriptWriting.vue', { project, data, object, save, disabled: false, skill: '' })
  let writer = await mount('main')
  await writer.click('write-batch')
  // Under concurrent test load the initial render can settle before all twenty asynchronous writes finish.
  const deadline = Date.now() + 5000
  while (!writer.html().includes('19 稿，1 稿未完成') && Date.now() < deadline) await writer.settle(1)
  assert.equal(calls.length, 20)
  assert.match(writer.html(), /19 稿，1 稿未完成/)
  const key = calls[6].target.key
  assert.equal(data[key].prompt, undefined)
  assert.match(calls[6].instruction, /第 7 稿。不同人物视角$/)
  assert(!calls[6].instruction.includes('精修'))
  writer.unmount()
  data[key].title = field('站长的回信')
  data.main.direction = field('后来的修改')
  const other = () => JSON.stringify(Object.entries(data).filter(([k]) => k !== key))
  const saved = other()
  writer = await mount(key)
  assert.match(writer.html(), /重试此稿/)
  assert.doesNotMatch(writer.html(), /按大纲批量试写/)
  await writer.click('write-current')
  assert.equal(calls.length, 21)
  assert.equal(calls[20].instruction, calls[6].instruction)
  assert.equal(data[key].prompt?.value, '稿件21')
  assert.equal(other(), saved)
  writer.unmount()
  const story = batchDrafts(id(100), 1, true, data.main)
  await save(story.ops)
  writer = await mount(story.keys[0])
  await writer.click('write-current')
  assert.equal(calls[21].target.kind, 'script_outline')
  assert.match(writer.html(), /展开成稿/)
  await writer.click('write-current')
  assert.equal(calls[22].target.kind, 'script_draft')
  assert.equal(data[story.keys[0]].scenes.value, '稿件22')
  assert.equal(data[story.keys[0]].prompt.value, '稿件23')
  writer.unmount()
})

test('recover an unconfirmed operation after reopening, issue a new one only after a duplicate was rejected', async (t) => {
  const old = Object.getOwnPropertyDescriptor(globalThis, 'window')
  const browser = session()
  Object.defineProperty(globalThis, 'window', { configurable: true, value: browser })
  t.after(() => {
    if (old) Object.defineProperty(globalThis, 'window', old)
    else Reflect.deleteProperty(globalThis, 'window')
  })
  const project = reactive({
    project_id: id(1),
    revision_id: id(2),
    manifest: { extensions: { 'studio.production_format': 'original' } },
  })
  const data = reactive<Workbench>({ main: { outline: field('固定大纲'), direction: field('人物视角') } })
  const calls: any[] = []
  const view = renderer({
    request: async (req: any) => {
      const b = req.body
      if (req.path.endsWith('_available')) return { status: 200, data: { ...b, available: true } }
      calls.push(b)
      if (calls.length === 1) throw Error('offline')
      if (calls.length === 2) return { status: 422, data: { code: 'DUPLICATE_SCRIPT_DRAFT' } }
      return { status: 200, data: { ...b, revision_id: b.expected_revision_id, text: '新一稿' } }
    },
  })
  const save = async (ops: WorkbenchChange[]) => {
    for (const op of ops) (data[op.object] ??= {})[op.field] = field(op.value!)
    project.revision_id = id(42)
    return true
  }
  const mount = (object: string) =>
    view.mount('components/ScriptWriting.vue', { project, data, object, save, disabled: false, skill: '' })
  let writer = await mount('main')
  await writer.click('write-batch')
  assert.match(writer.html(), /已暂停/)
  assert.equal(calls.length, 1)
  const target = calls[0].target.key
  writer.unmount()
  assert.equal(browser.entries.size, 1)
  assert(!JSON.stringify([...browser.entries]).includes('人物视角'))
  writer = await mount(target)
  await writer.click('write-current')
  assert.deepEqual(calls[1], calls[0])
  assert.match(writer.html(), /重复/)
  assert(!data[target].prompt)
  assert.equal(browser.entries.size, 0)
  await writer.click('write-current')
  assert.notEqual(calls[2].operation_id, calls[1].operation_id)
  assert.equal(data[target].prompt.value, '新一稿')
  assert.equal(browser.entries.size, 0)
  writer.unmount()
})

test('polish compares edited text with the selected occurrence, rejects stale revisions and allows discard', async (t) => {
  const doc = Object.getOwnPropertyDescriptor(globalThis, 'document')
  Object.defineProperty(globalThis, 'document', { configurable: true, value: { activeElement: null } })
  t.after(() => {
    if (doc) Object.defineProperty(globalThis, 'document', doc)
    else Reflect.deleteProperty(globalThis, 'document')
  })
  const old = Object.getOwnPropertyDescriptor(globalThis, 'window')
  Object.defineProperty(globalThis, 'window', { configurable: true, value: session() })
  t.after(() => {
    if (old) Object.defineProperty(globalThis, 'window', old)
    else Reflect.deleteProperty(globalThis, 'window')
  })
  const project = reactive({
    project_id: id(4),
    revision_id: id(5),
    manifest: { extensions: { 'studio.production_format': 'polish' } },
  })
  const data = reactive<Workbench>({ main: { prompt: field('旅客：留下。站长：留下。') } })
  const edits: any[] = []
  const view = renderer({
    request: async (req: any) => {
      const b = req.body
      if (req.path.endsWith('_available')) return { status: 200, data: { ...b, available: true } }
      return { status: 200, data: { ...b, revision_id: b.expected_revision_id, text: '留下。' } }
    },
  })
  const writer = await view.mount('components/ScriptWriting.vue', {
    project,
    data,
    object: 'main',
    selection: { text: '留下。', start: 9, end: 12 },
    skill: '精修选段',
    disabled: false,
    save: async () => assert.fail(),
    onEdit: (...v: unknown[]) => edits.push(v),
  })
  await writer.click('write-current')
  assert.match(writer.html(), /建议与原文相同/)
  await writer.click('adopt-suggestion')
  assert.equal(edits.length, 0)
  await writer.fill('rewrite-suggestion', '不要走。')
  await writer.click('reject-suggestion')
  assert.equal(edits.length, 0)
  assert.match(writer.html(), /已退回/)
  await writer.click('write-current')
  await writer.fill('rewrite-suggestion', '等等我。')
  await writer.click('adopt-suggestion')
  assert.deepEqual(edits, [['prompt', '旅客：留下。站长：等等我。']])
  await writer.click('write-current')
  await writer.fill('rewrite-suggestion', '别走。')
  project.revision_id = id(6)
  await writer.settle()
  await writer.click('adopt-suggestion')
  assert.equal(edits.length, 1)
  assert.match(writer.html(), /原稿已更新/)
  writer.unmount()
})

test('stopping future drafts keeps the in-flight result but sends no following request', async (t) => {
  const old = Object.getOwnPropertyDescriptor(globalThis, 'window')
  Object.defineProperty(globalThis, 'window', { configurable: true, value: session() })
  t.after(() => {
    if (old) Object.defineProperty(globalThis, 'window', old)
    else Reflect.deleteProperty(globalThis, 'window')
  })
  const project = reactive({
    project_id: id(1),
    revision_id: id(2),
    manifest: { extensions: { 'studio.production_format': 'batch' } },
  })
  const data = reactive<Workbench>({ main: { outline: field('故事') } })
  let finish: () => void = () => assert.fail()
  const ids: string[] = []
  const view = renderer({
    request: async (req: any) => {
      const b = req.body
      if (req.path.endsWith('_available')) return { status: 200, data: { ...b, available: true } }
      ids.push(b.target.key)
      await new Promise<void>((resolve) => {
        finish = resolve
      })
      return { status: 200, data: { ...b, revision_id: b.expected_revision_id, text: '正在写的这一稿' } }
    },
  })
  const save = async (ops: WorkbenchChange[]) => {
    for (const op of ops) (data[op.object] ??= {})[op.field] = field(op.value!)
    return true
  }
  const writer = await view.mount('components/ScriptWriting.vue', {
    project,
    data,
    object: 'main',
    save,
    disabled: false,
    skill: '',
  })
  await writer.click('write-batch')
  await writer.click('stop-batch')
  finish()
  await writer.settle()
  assert.equal(ids.length, 1)
  assert.equal(data[ids[0]].prompt.value, '正在写的这一稿')
  assert.match(writer.html(), /已停止。已保存 1 稿，19 稿未完成/)
  writer.unmount()
})

test('the seventh result survives a failed handoff to project save and reopening without a second generation', async t => {
  const old = Object.getOwnPropertyDescriptor(globalThis, 'window')
  const browser = session()
  Object.defineProperty(globalThis, 'window', { configurable: true, value: browser })
  t.after(() => {
    if (old) Object.defineProperty(globalThis, 'window', old)
    else Reflect.deleteProperty(globalThis, 'window')
  })
  const project = reactive({
    project_id: id(1), revision_id: id(2),
    manifest: { extensions: { 'studio.production_format': 'batch' } },
  })
  const data = reactive<Workbench>({ main: { outline: field('渡船'), direction: field('站长视角') } })
  const replies = new Map<string,string>()
  const calls: any[] = []
  const view = renderer({
    request: async (req: any) => {
      const b = req.body
      if (req.path.endsWith('_available')) return { status: 200, data: { ...b, available: true } }
      calls.push(b)
      if (!replies.has(b.operation_id)) replies.set(b.operation_id, '生成正文' + (replies.size + 1))
      return { status: 200, data: { ...b, revision_id: b.expected_revision_id, text: replies.get(b.operation_id) } }
    },
  })
  let rev = 20
  let interrupted = false
  const save = async (ops: WorkbenchChange[]) => {
    if (!interrupted && ops.length === 1 && slot(ops[0].object)?.number === 7) {
      interrupted = true
      return false // browser could not create the project's recovery record
    }
    for (const op of ops) {
      const row = (data[op.object] ??= {})
      assert(!row[op.field])
      row[op.field] = field(op.value!)
    }
    project.revision_id = id(++rev)
    return true
  }
  const mount = (object: string) =>
    view.mount('components/ScriptWriting.vue', { project, data, object, save, disabled: false, skill: '' })
  const batch = await mount('main')
  await batch.click('write-batch')
  const deadline = Date.now() + 5000
  while (!batch.html().includes('已保存 6 稿') && Date.now() < deadline) await batch.settle(1)
  assert.match(batch.html(), /已保存 6 稿，14 稿未完成/)
  batch.unmount()
  assert.equal(calls.length, 7)
  const seventh = calls[6].target.key
  assert(!data[seventh].prompt)
  assert.doesNotMatch(JSON.stringify([...browser.entries]), /渡船|站长视角|生成正文/)
  const retry = await mount(seventh)
  await retry.click('write-current')
  retry.unmount()
  assert.equal(calls.length, 8)
  assert.deepEqual(calls[7], calls[6])
  assert.equal(replies.size, 7)
  assert.equal(data[seventh].prompt?.value, '生成正文7')
  assert.equal(browser.entries.size, 0)
  assert.equal(Object.values(data).filter(row => row.prompt).length, 7)
})
