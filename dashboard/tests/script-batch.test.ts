import test from 'node:test'
import assert from 'node:assert/strict'
import { renderer } from './vue-render.ts'
import { batchDrafts, slot } from '../src/platform/script-batch.ts'
import { orderWorkbench, type Workbench, type WorkbenchChange } from '../src/platform/workbench.ts'
import { reactive } from 'vue'

const id = (n: number) => '01900000-0000-7000-8000-' + String(n).padStart(12, '0')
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
  Object.defineProperty(globalThis, 'window', { configurable: true, value: { confirm: () => true } })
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
