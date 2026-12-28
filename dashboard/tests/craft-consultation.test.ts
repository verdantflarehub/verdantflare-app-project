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
async function workbenchView(t, read, retake?: string, setup?: (project, episodes) => void, head=revisionId) {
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
    { key:'SH003', title:'接绳', result_file_ids:[], reference_file_ids:[], versions:[], selected_versions:[] },
  ] }] }))
  setup?.(project, episodes)
  const props = { page:'desk', reader:{ project, content:{ ai_short_drama:{ episodes, globals:[], usages:[], deliverables:[] } } }, focus:shot, link:()=>'/projects' }
  const ui = renderer({ read: async (name, args, scope) => {
    if (name==='project.open' && args.project_id===projectId && !args.revision_id && scope===projectId)
      return {...project,revision_id:head,head_revision_id:head}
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

async function mountCheck(t, load, props = {}) {
  const prepared = []
  const ui = renderer({ read: async () => ({
    project_id: projectId, head_revision_id: revisionId, items: await load(),
  }) })
  const view = await ui.mount('components/WorkbenchContinuity.vue', {
    project: projectId, revision: revisionId, files: [], position: { episode:'E2', scene:'S1', shot:'SH003' },
    hasRetake: false, disabled: false, onPrepare: note => prepared.push(note), ...props,
  })
  t.after(() => view.unmount())
  return { ui, view, prepared }
}

test('a late reply is visible on return without copying it, and disappears after losing task access', async t => {
  let stage = 'assigned'
  const { ui, view, prepared } = await mountCheck(t, () => {
    if (stage === 'denied') throw { status:403 }
    return stage === 'assigned' ? [{ ...advice, phase:stage, opinion:undefined }] : [advice]
  })
  assert.match(view.html(), /正在等待本镜接戏意见/)
  ui.lifecycle('hidden')
  stage = 'working'
  ui.lifecycle('active')
  await view.settle()
  assert.match(view.html(), /接绳后再熄灯/)
  ui.lifecycle('hidden')
  await view.settle()
  assert.doesNotMatch(view.html(), /接绳后再熄灯/)
  stage = 'denied'
  ui.lifecycle('active')
  await view.settle()
  assert.doesNotMatch(view.html(), /接绳后再熄灯/)
  assert.match(view.html(), /没有读取接戏意见的权限/)
  assert.deepEqual(prepared, [])
})

test('older revisions, incomplete pins and a different take are comparison only', async t => {
  const file = { file_id:'a', path:'a.mp4', content_ref:{ version_id:'take-A' } }
  const other = { file_id:'b', path:'b.mp4', content_ref:{ version_id:'take-B' } }
  const ref = { file_id:'a', version_id:'take-A' }
  const pins = { input_count:1, input_files:[ref] }
  const previous = [
    {input_revision_id:'01900000-0000-7000-8000-000000000009'},
    {input_count:1}, {input_count:2, input_files:[ref, ref]},
    {input_count:1, input_files:[{...ref, version_id:'old'}]},
    {input_count:1, input_files:[{file_id:'b', version_id:'take-B'}]},
  ].map((scope, i) => ({ ...advice, ...scope, task_id:'old'+i }))
  let rows = previous
  const { ui, view, prepared } = await mountCheck(t, () => rows, {
    files:[file, other], shots:{current:{key:'SH003', file}},
  })
  assert.match(view.html(), /旧版意见 · 5/)
  assert.doesNotMatch(view.html(), /本镜接戏意见|准备补拍/)
  rows = [...previous, { ...advice, ...pins, opinion:{ generation:'round', note:'这次只改手势' } }]
  ui.lifecycle('hidden')
  ui.lifecycle('active')
  await view.settle()
  await view.click('prepare-retake')
  assert.deepEqual(prepared, ['这次只改手势'])
})

test('a revoked preparation round cannot overwrite a later opinion or emit a draft on wake', async t => {
  const late = Promise.withResolvers()
  let reads = 0
  const { ui, view, prepared } = await mountCheck(t, () => {
    reads++
    if (reads === 2) return late.promise
    return reads === 1 ? [advice] : [{ ...advice, opinion:{ generation:'round', note:'新意见' } }]
  })
  await view.click('prepare-retake')
  ui.lifecycle('hidden')
  ui.lifecycle('active')
  await view.settle()
  late.resolve([advice])
  await view.settle()
  assert.match(view.html(), /新意见/)
  assert.doesNotMatch(view.html(), /接绳后再熄灯/)
  assert.deepEqual(prepared, [])
})

test('a stale note cannot become a retake when an input is withdrawn during confirmation', async t => {
  const file = { file_id:'a', path:'a.mp4', content_ref:{ version_id:'v' } }
  let reads = 0
  const { view, prepared } = await mountCheck(t, () => [{
    ...advice, input_count:1, input_files: ++reads === 1 ? [{file_id:'a', version_id:'v'}] : [],
  }], { files:[file], shots:{current:{key:'SH003',file}} })
  assert.match(view.html(), /本镜接戏意见/)
  await view.click('prepare-retake')
  assert.match(view.html(), /旧版意见 · 1/)
  assert.doesNotMatch(view.html(), /data-testid="prepare-retake"/)
  assert.deepEqual(prepared, [])
})

test('comparison never fills a retake even when a saved draft was deliberately cleared', async t => {
  const view = await workbenchView(t, () => ({items:[{...advice,input_count:1}]}), '')
  await openCheck(view)
  assert.match(view.html(), /查看我的补拍要求/)
  await view.click('prepare-retake')
  assert.doesNotMatch(view.html(), /接绳后再熄灯/)
})

test('copied continuity work pins the saved shot and deduplicates shared takes with their purposes', async t => {
  const prior = Object.getOwnPropertyDescriptor(navigator, 'clipboard')
  let copied = ''
  Object.defineProperty(navigator, 'clipboard', { configurable:true, value:{ writeText: async text => { copied = text } } })
  t.after(() => {
    if (prior) Object.defineProperty(navigator, 'clipboard', prior)
    else Reflect.deleteProperty(navigator, 'clipboard')
  })
  const file_id = '01900000-0000-7000-8000-000000000008'
  const version_id = '01900000-0000-7000-8000-000000000009'
  const view = await workbenchView(t, () => ({items:[]}), undefined, (project, episodes) => {
    project.manifest.files = [{ file_id, path:'turn.mp4', content_ref:{store_id:projectId,artifact_id:revisionId,version_id} }]
    project.manifest.extensions['studio.workbench'][shot].continuity = { value:'只核对转身时点', human:true, version:revisionId }
    const shots = episodes[1].scenes[0].shots
    shots[0].selected_result_file_id = file_id
    shots.push({ ...shots[0], key:'SH004', title:'回头' })
  })
  await openCheck(view)
  await view.click('copy-handoff')
  assert.match(copied, /只核对转身时点/)
  assert.match(copied, /"episode_key":"E2","scene_key":"S1"/)
  assert.match(copied, /"target_kind":"shot","target_key":"SH003"/)
  assert.ok(copied.includes(JSON.stringify([{file_id,version_id,purpose:'本镜、后镜对照'}])))
  assert.doesNotMatch(copied, /worker_id|lease_|collector_id/)
  assert.match(view.html(), /尚未派发/)
})

test('a newer revision prevents copying stale instructions without discarding the request',async t=>{
  const view=await workbenchView(t,()=>({items:[]}),undefined,(project)=>{
    project.manifest.extensions['studio.workbench'][shot].continuity={value:'只核对转身时点',human:true,version:revisionId}
  },'01900000-0000-7000-8000-000000000006')
  await openCheck(view)
  await view.click('copy-handoff')
  assert.match(view.html(),/项目已变化，请读取当前稿/)
  assert.match(view.html(),/读取当前稿/)
  assert.doesNotMatch(view.html(),/已复制委托/)
})

const clip = (key: string) => ({
  file_id:'clip-'+key, path:key+'.mp4', content_ref:{store_id:projectId,artifact_id:revisionId,version_id:'v-'+key},
})
function shooting(key: string, target = 'SH003') {
  return {
    task_id:'take-'+key, kind:'crew', stage:'shooting', phase:'selected', generation:'shoot-'+key,
    selected_event_id:'adopt-'+key, selection_event_id:'selection-'+key,
    episode_key:'E2', scene_key:'S1', target_kind:'shot', target_key:target,
    input_count:1, input_files:[{file_id:'clip-first',version_id:'v-first'}], input_revision_id:revisionId, production_revision_id:revisionId,
    selected_file:{file_id:clip(key).file_id, version_id:clip(key).content_ref.version_id},
  }
}
function checkFootage(project, episodes) {
  project.manifest.files = ['first','second','last','combined'].map(clip)
  project.manifest.extensions['studio.workbench'][shot].continuity = { value:'保留手势', human:true, version:revisionId }
  const shots = episodes[1].scenes[0].shots
  shots.push({...shots[0], key:'SH004'}, {...shots[0], key:'SH005'})
  shots[0].result_file_ids = ['clip-first','clip-second']
}
function captureCopy(t) {
  const prior = Object.getOwnPropertyDescriptor(navigator, 'clipboard')
  const copies: string[] = []
  Object.defineProperty(navigator, 'clipboard', {configurable:true, value:{writeText:async text=>copies.push(text)}})
  t.after(()=>{
    if (prior) Object.defineProperty(navigator, 'clipboard', prior)
    else Reflect.deleteProperty(navigator, 'clipboard')
  })
  return copies
}
test('a new selection in the same revision stops handoff and keeps the saved retake', async t=>{
  const copies = captureCopy(t)
  let chosen = 'first'
  const view = await workbenchView(t, ()=>({items:[shooting(chosen)]}), '我的补拍要求', checkFootage)
  await openCheck(view)
  assert.match(view.html(), /本镜 SH003 · first.mp4/)
  chosen = 'second'
  await view.click('copy-handoff')
  assert.deepEqual(copies, [])
  assert.match(view.html(), /本镜 SH003 · second.mp4/)
  assert.match(view.html(), /用片已变化/)
  await view.click('prepare-retake')
  assert.match(view.html(), /我的补拍要求/)
  assert.match(view.html(), /本镜 SH003 · second.mp4/)
  await view.click('copy-handoff')
  assert.equal(copies.length, 1)
  assert.match(copies[0], /v-second/)
  assert.doesNotMatch(copies[0], /v-first/)
})
test('continuity recognises the chosen combined take and skips its tail in playback and handoff',async t=>{
  const copies = captureCopy(t)
  const range = {...shooting('combined'), target_kind:'shot_range', shot_keys:['SH003','SH004']}
  const reply = {...advice, input_count:2, input_files:[range.selected_file,shooting('last','SH005').selected_file]}
  const view = await workbenchView(t, ()=>({items:[range,shooting('last','SH005'),reply]}), undefined, checkFootage)
  await openCheck(view)
  assert.match(view.html(), /本镜 SH003.*combined.mp4/)
  assert.match(view.html(), /仅对照 SH005 · last.mp4/)
  assert.match(view.html(), /本镜接戏意见/)
  await view.click('copy-handoff')
  assert.equal(copies.length,1)
  assert.equal(copies[0].split('v-combined').length,2)
  assert.match(copies[0], /v-last/)
  assert.doesNotMatch(copies[0], /仅对照 SH004/)
})
test('divergent project and crew choices never supply a handoff',async t=>{
  const copies = captureCopy(t)
  const view = await workbenchView(t, ()=>({items:[shooting('second')]}), undefined,(p,eps)=>{
    checkFootage(p,eps)
    eps[1].scenes[0].shots[0].selected_result_file_id = 'clip-first'
  })
  await openCheck(view)
  await view.click('copy-handoff')
  assert.deepEqual(copies,[])
  assert.match(view.html(),/不同选用记录/)
})

test('same opinion cannot prefill a retake when the selected clip changes during confirmation',async t=>{
  let chosen = 'first'
  const view = await workbenchView(t, ()=>({items:[shooting(chosen),
    {...advice, input_count:1, input_files:[shooting(chosen).selected_file]}]}), undefined, checkFootage)
  await openCheck(view)
  chosen='second'
  await view.click('prepare-retake')
  assert.match(view.html(), /用片已变化/)
  assert.doesNotMatch(view.html(), /value="接绳后再熄灯"/)
})

test('a workbench video is retained for a neighbour outside the combined take',async t=>{
  const copies = captureCopy(t)
  const range = {...shooting('combined'), target_kind:'shot_range', shot_keys:['SH003','SH004']}
  const view = await workbenchView(t, ()=>({items:[range]}), undefined,(p,eps)=>{
    checkFootage(p,eps)
    p.manifest.extensions['studio.workbench']['shot/E2/S1/SH005'] = {
      selected:{human:true,value:'clip-last',file_version:'v-last',version:revisionId},
    }
  })
  await openCheck(view)
  await view.click('copy-handoff')
  assert.equal(copies.length,1)
  assert.match(copies[0], /v-last/)
})

test('a conflicting manual video choice blocks automatic use of the crew choice',async t=>{
  const copies = captureCopy(t)
  const view = await workbenchView(t, ()=>({items:[shooting('second')]}), undefined,(p,eps)=>{
    checkFootage(p,eps)
    p.manifest.extensions['studio.workbench'][shot].selected =
      {human:true,value:'clip-first',file_version:'v-first',version:revisionId}
  })
  await openCheck(view)
  await view.click('copy-handoff')
  assert.deepEqual(copies,[])
  assert.match(view.html(),/不同选用记录/)
})

test('only opinions covering every distinct selected video may fill a retake', async t=>{
  const first = shooting('first'), last = shooting('last','SH004')
  const rows = [first,last,advice,
    {...advice, task_id:'partial', input_count:1, input_files:[last.selected_file]},
    {...advice, task_id:'all', input_count:2, input_files:[last.selected_file,first.selected_file],
      opinion:{generation:'round',note:'核对过两个镜头'}}]
  const view = await workbenchView(t,()=>({items:rows}),undefined,checkFootage)
  await openCheck(view)
  assert.match(view.html(),/旧版意见 · 2/)
  await view.click('prepare-retake')
  assert.match(view.html(),/value="核对过两个镜头"/)
})
