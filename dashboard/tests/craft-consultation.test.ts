import test from 'node:test'
import assert from 'node:assert/strict'
import { reactive } from 'vue'
import { renderer } from './vue-render.ts'

const component = 'components/creative/CreativeCraftConsultation.vue'
const reader = () => reactive({
  projectID: 'project', project: { revision_id: 'revision', can_write: true, manifest: { name: '接戏' } },
})
const task = {
  task_id: 'check', generation: 'round4', input_revision_id: 'revision', brief: '检查接戏',
  phase: 'working', target_kind: 'shot', target_key: 'SH004',
}
const prior = { event_id: 'old', generation: 'round3', note: '第三镜保留风灯', created_at: '2026-12-26T12:00:00Z' }
const current = { event_id: 'new', generation: 'round4', note: '第四镜接绳', created_at: '2026-12-27T12:00:00Z' }

test('a previous assignment never appears as advice for the new shot, even on a legacy host', async t => {
  const ui = renderer({ read: async (name, args) => {
    if (name === 'project.crew_task_list') return { items: [{ ...task, opinion: prior }] }
    assert.equal(name, 'project.crew_task_opinions')
    assert.equal(args.task_id, task.task_id)
    return args.cursor ? { items: [current] } : { items: [prior], next_cursor: 'next' }
  } })
  const view = await ui.mount(component, { reader: reader(), shotKey: 'SH004' })
  t.after(() => view.unmount())
  assert.doesNotMatch(view.html(), /第三镜保留风灯|已有专家意见/)
  assert.match(view.html(), /等待专家意见/)
  await view.click('history-check')
  assert.match(view.html(), /委托历史[\s\S]*第四镜接绳[\s\S]*其他轮次[\s\S]*第三镜保留风灯/)
  assert.doesNotMatch(view.html().split('委托历史')[0], /第三镜保留风灯/)
})

test('new shot can open task history before its first reply and loses cached advice on denial', async t => {
  let denied = false
  const ui = renderer({ read: async name => {
    if (name === 'project.crew_task_list') return { items: [task] }
    if (denied) throw Object.assign(Error('无权读取'), { status: 403 })
    return { items: [prior] }
  } })
  const view = await ui.mount(component, { reader: reader(), shotKey: 'SH004' })
  t.after(() => view.unmount())
  await view.click('history-check')
  assert.match(view.html(), /其他轮次[\s\S]*第三镜保留风灯/)
  denied = true
  await view.click('history-check')
  assert.doesNotMatch(view.html(), /第三镜保留风灯|检查接戏/)
  assert.match(view.html(), /无权读取/)
})

test('loss of write access clears current notes and ignores pending opinion pages', async t => {
  const source = reader(), pending = Promise.withResolvers()
  const ui = renderer({ read: async name => name === 'project.crew_task_list'
    ? { items: [{ ...task, opinion: current }] }
    : pending.promise })
  const view = await ui.mount(component, { reader: source, shotKey: 'SH004' })
  t.after(() => view.unmount())
  assert.match(view.html(), /第四镜接绳/)
  await view.click('history-check')
  source.project.can_write = false
  await view.settle()
  pending.resolve({ items: [prior] })
  await view.settle()
  assert.match(view.html(), /当前项目为只读/)
  assert.doesNotMatch(view.html(), /第四镜接绳|第三镜保留风灯|检查接戏/)
})

const projectId = '01900000-0000-7000-8000-000000000001'
const revisionId = '01900000-0000-7000-8000-000000000002'
const shot = 'shot/E2/S1/SH003'
const advice = {
  task_id: 'check', generation: 'round', input_revision_id: revisionId, phase: 'working',
  kind: 'craft', input_count: 0, specialists: ['continuity'], target_kind: 'shot',
  episode_key: 'E2', scene_key: 'S1', target_key: 'SH003', opinion: { generation: 'round', note: '接绳后再熄灯' },
}
async function workbenchView(t, read, retake?: string) {
  const old = globalThis.window
  globalThis.window = { localStorage: { getItem: () => null } }
  t.after(() => { globalThis.window = old })
  const project = {
    project_id: projectId, revision_id: revisionId, head_revision_id: revisionId, can_write: true,
    manifest: { category: 'ai_short_drama', files: [], domain_documents: [], extensions: {
      'studio.production_format': 'series',
      'studio.workbench': { [shot]: retake === undefined ? {} : {
        retake: { value: retake, version: '01900000-0000-7000-8000-000000000003', human: true },
      } },
    } },
  }
  const episodes = ['E1','E2'].map(key => ({ key, title: key, scenes: [{ key:'S1', title:'渡口', shots:[
    { key:'SH003', title:'接绳', result_file_ids:[], reference_file_ids:[] },
  ] }] }))
  const props = { page:'desk', reader:{ project, content:{ ai_short_drama:{ episodes } } }, focus:shot, link:()=>'/projects' }
  const ui = renderer({ read: async (name, args, scope) => {
    if (name !== 'project.crew_task_list' || args.project_id !== projectId || !args.include_production || scope !== projectId)
      throw Error('unexpected request')
    return { project_id:projectId, head_revision_id:revisionId, ...await read(args) }
  } })
  const view = await ui.mount('components/ProjectWorkbench.vue', props, '/projects', { routerView:true })
  t.after(() => view.unmount())
  return view
}
async function openCheck(view) {
  await view.fill('choose-skill','检查前后镜')
  await view.settle()
}

test('continuity prefill uses a single verified reply from the exact episode, scene and shot', async t => {
  let pages = 0
  const view = await workbenchView(t, args => {
    pages++
    if (args.cursor === 'next') return { items: [advice] }
    const ignore = [{ episode_key:'E1' }, { scene_key:'elsewhere' }, { episode_key:undefined },
      { target_key:'SH002' }, { kind:'crew' }, { input_revision_id:'past' }, { timed_out:true },
      { generation:'reassigned' }, { specialists:['lighting'] }, { phase:'cancelled' }]
    return { items: ignore.map((changes,i) => ({...advice, ...changes, task_id:'other'+i,
      opinion:{generation:'round', note:'不属于本镜'} })), next_cursor:'next' }
  })
  assert.equal(pages,0)
  await openCheck(view)
  assert.match(view.html(),/本镜接戏意见[\s\S]*接绳后再熄灯/)
  assert.doesNotMatch(view.html(), /不属于本镜|value="接绳后再熄灯"/)
  await view.click('prepare-retake')
  assert.equal(pages,4)
  assert.match(view.html(), /value="接绳后再熄灯"/)
})

for (const retake of ['保留原手势', '']) {
  test('continuity respects saved human retake ' + (retake ? 'text' : 'clear'), async t => {
    const view = await workbenchView(t, () => ({ items:[advice] }), retake)
    await openCheck(view)
    assert.match(view.html(), /接绳后再熄灯/)
    await view.click('prepare-retake')
    assert.doesNotMatch(view.html(), /接绳后再熄灯/)
    if (retake) assert.match(view.html(), /value="保留原手势"/)
  })
}

test('continuity keeps an unsaved hand edit when switching back from checking', async t => {
  const view = await workbenchView(t, () => ({ items:[advice] }))
  await view.fill('choose-skill','补拍这一镜')
  await view.input('workbench-input','保留原机位')
  await openCheck(view)
  await view.click('prepare-retake')
  assert.match(view.html(), /value="保留原机位"/)
  assert.doesNotMatch(view.html(), /value="接绳后再熄灯"/)
})

test('an assignment changed between reading and preparing cannot supply a draft', async t => {
  let reads=0
  const view = await workbenchView(t, () => ({ items:++reads===1 ? [advice] : [] }))
  await openCheck(view)
  await view.click('prepare-retake')
  assert.match(view.html(),/接戏意见已变化/)
  assert.doesNotMatch(view.html(),/接绳后再熄灯/)
})

test('several valid replies are displayed without silently selecting one', async t => {
  const view = await workbenchView(t, () => ({ items:[advice,
    { ...advice, task_id:'other', opinion:{generation:'round',note:'核对手势'} }] }))
  await openCheck(view)
  assert.match(view.html(), /有多条意见/)
  assert.match(view.html(), /核对手势/)
  await view.click('prepare-retake')
  assert.doesNotMatch(view.html(), /value="接绳后再熄灯"|value="核对手势"/)
})

test('a project revision change during preparation clears the note without changing the draft', async t => {
  let reads=0
  const view = await workbenchView(t, () => ++reads===1 ? {items:[advice]} : {head_revision_id:'changed', items:[advice]})
  await openCheck(view)
  await view.click('prepare-retake')
  assert.match(view.html(),/无法核对本镜接戏意见/)
  assert.doesNotMatch(view.html(),/接绳后再熄灯/)
})
