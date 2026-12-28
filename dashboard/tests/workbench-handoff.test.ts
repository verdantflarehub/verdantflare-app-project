import test from 'node:test'
import assert from 'node:assert/strict'
import { renderer } from './vue-render.ts'
import { rangeValue } from '../src/platform/music-range.ts'

const id = (n: number) => '01900000-0000-7000-8000-' + String(n).padStart(12, '0')
const head = { project_id:id(1), revision_id:id(2), head_revision_id:id(2), can_write:true }

async function openWork(t, category: 'image' | 'music', latest: () => Promise<unknown>, album = false) {
  const oldWindow = globalThis.window
  const prior = Object.getOwnPropertyDescriptor(navigator, 'clipboard')
  const copies: string[] = []
  Object.defineProperty(navigator, 'clipboard', {configurable:true, value:{writeText:async text => copies.push(text)}})
  globalThis.window = {localStorage:{getItem:()=>null}}
  t.after(()=>{
    globalThis.window = oldWindow
    if (prior) Object.defineProperty(navigator, 'clipboard', prior)
    else Reflect.deleteProperty(navigator,'clipboard')
  })
  const song = category === 'music'
  const file = {file_id:id(4),path:song?'master.wav':'source.png',
    content_ref:{store_id:id(6),artifact_id:id(7),version_id:id(5)}}
  const row = {
    revision_request:{human:true,value:song?'保留原人声':'只看灯光',version:id(3)},
    [song?'selected':'reference']:{human:true,value:file.file_id,file_version:id(5),version:id(3)},
  }
  if (song) row.redraw_range = {human:true,version:id(8),
    value:rangeValue(file,{file:file.file_id,start:18.75,end:35,duration:90}, row, false)}
  const tracks = album ? {
    'draft/2':{title:{value:'窗外',human:true,version:id(10)},selected:row.selected},
    'draft/3':{title:{value:'未录制',human:true,version:id(10)},lyrics:{value:'这里只核对文字',human:true,version:id(10)}},
  } : {}
  const project = {...head,manifest:{category,domain_documents:[],files:[file],extensions:{
    'studio.production_format': album?'album':song?'song':'single','studio.workbench':{main:row,...tracks},
  }}}
  const reads = []
  const ui = renderer({ capability:async()=>[],read:async(name,args,scope)=>{
    if (name === 'project.list') return {items:[]}
    reads.push([name,args,scope])
    return latest()
  }})
  const reader = {project,media:async()=> 'blob:original'}
  const view = await ui.mount('components/ProjectWorkbench.vue',
    {reader,page:'desk',focus:'main',link:()=>'/projects'},'/projects',{routerView:true})
  t.after(()=>view.unmount())
  await view.fill('choose-skill',song?'重做副歌':'提取造型和光线')
  if (song) await view.mediaMetadata('track-audio',90)
  assert.match(view.html(),song?/已保存 · 18.75 – 35 秒/:/只读取本图参考/)
  return {view,copies,reads}
}

for (const category of ['image','music'] as const) {
  test(category+' handoff rechecks the saved revision and copies only the fixed source', async t=>{
    const {view,copies,reads} = await openWork(t,category,async()=>head)
    await view.click('copy-handoff')
    assert.deepEqual(reads,[['project.open',{project_id:id(1)},id(1)]])
    assert.equal(copies.length,1)
    assert.ok(copies[0].includes(id(4)) && copies[0].includes(id(5)))
    assert.match(copies[0],category==='music'?/18.75 – 35 秒[\s\S]*保留原人声/:/只看灯光/)
    assert.match(view.html(),/尚未派发/)
  })
  test(category+' handoff keeps the request when a different client has replaced the source',async t=>{
    const {view,copies} = await openWork(t,category,async()=>({...head,revision_id:id(9),head_revision_id:id(9)}))
    await view.click('copy-handoff')
    assert.equal(copies.length,0)
    assert.match(view.html(),/项目已变化，请读取当前稿/)
    assert.match(view.html(),category==='music'?/保留原人声/:/只看灯光/)
  })
}

test('a moved audition range while awaiting the head cannot become an unrestricted music handoff',async t=>{
  const pending = Promise.withResolvers()
  const {view,copies} = await openWork(t,'music',()=>pending.promise)
  await view.click('copy-handoff')
  // Vue's numeric v-model checks focus when the value changes.
  const oldDocument = globalThis.document
  globalThis.document = { activeElement:null }
  t.after(()=>{
    if (oldDocument) globalThis.document = oldDocument
    else Reflect.deleteProperty(globalThis,'document')
  })
  await view.fill('track-start',20)
  pending.resolve(head)
  await view.settle()
  assert.equal(copies.length,0)
  assert.match(view.html(),/委托内容已变化/)
  assert.match(view.html(),/本次选段 · 20 – 35 秒/)
})

test('a failed source check allows a retry but never copies or dispatches on failure',async t=>{
  let offline = true
  const {view,copies} = await openWork(t,'image',async()=>{
    if (offline) throw Error('offline')
    return head
  })
  await view.click('copy-handoff')
  assert.equal(copies.length,0)
  assert.match(view.html(),/暂时无法核对当前稿/)
  offline=false
  await view.click('copy-handoff')
  assert.equal(copies.length,1)
})

test('switching skill while waiting drops the old image request',async t=>{
  const pending = Promise.withResolvers()
  const {view,copies} = await openWork(t,'image',()=>pending.promise)
  await view.click('copy-handoff')
  await view.fill('choose-skill','检查人物一致性')
  pending.resolve(head)
  await view.settle()
  assert.equal(copies.length,0)
  assert.doesNotMatch(view.html(),/已复制委托/)
})

test('read-only project state cannot supply a fresh handoff even with an unchanged revision',async t=>{
  const {view,copies} = await openWork(t,'music',async()=>({...head,can_write:false}))
  await view.click('copy-handoff')
  assert.equal(copies.length,0)
  assert.match(view.html(),/读取当前稿/)
})

test('album comparison interrupts pending copy even for a shared master and leaves the saved range intact', async t => {
  const pending = Promise.withResolvers()
  const { view, copies } = await openWork(t, 'music', () => pending.promise, true)
  await view.click('copy-handoff')
  await view.fill('compare-object', 'draft/2')
  await view.mediaMetadata('track-audio', 12)
  pending.resolve(head)
  await view.settle()
  await view.click('copy-handoff')
  assert.equal(copies.length, 0)
  assert.match(view.html(), /返回本曲核对选段/)
  assert.doesNotMatch(view.html(), /track-start|保存本段|循环试听/)
  await view.fill('compare-object', 'draft/3')
  await view.mediaMetadata('track-audio', 90)
  assert.equal(view.html().match(/<audio /g)?.length, 1)
  assert.match(view.html(), /这里只核对文字/)
  assert.match(view.html(), /已保存 · 18.75 – 35 秒/)
  await view.fill('compare-object', '')
  await view.click('copy-handoff')
  assert.equal(copies.length, 1)
  assert.match(copies[0], /18.75 – 35 秒/)
})

test('a quick return from another song never revives an old clipboard request', async t => {
  const pending = Promise.withResolvers()
  const { view, copies } = await openWork(t, 'music', () => pending.promise, true)
  await view.click('copy-handoff')
  await view.fill('compare-object', 'draft/2')
  await view.fill('compare-object', '')
  await view.mediaMetadata('track-audio', 90)
  pending.resolve(head)
  await view.settle()
  assert.match(view.html(), /已保存 · 18.75 – 35 秒/)
  assert.equal(copies.length, 0)
})
