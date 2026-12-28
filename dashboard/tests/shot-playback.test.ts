import { reactive } from 'vue'
import test from 'node:test'
import assert from 'node:assert/strict'
import { reviewShots, shotContext } from '../src/platform/workbench.ts'
import { renderer } from './vue-render.ts'

const files = ['a', 'b', 'c', 'd'].map(file_id => ({
  file_id, path: file_id + '.mp4', content_ref: { version_id: file_id + '-version' },
}))
const project = { manifest: { files } }
const current = { key: 'shot/2', position: { shot: '2' } }
const takes = files.map(({file_id}, i) => ({
  file_id, shot_key: ['1', '2', '3', '2'][i], status: i === 3 ? 'candidate' : 'selected',
}))
const sequences = [{ shot_keys: ['3', '2', '1'] }]
const content = { creative_video: { takes, sequences } }
const rows = { 'shot/2': { selected: { value: 'd', human: true, file_version: 'd-version' } } }
const shots = reviewShots(content, current, project, rows)

test('authored neighbours use formal selected takes, never stale workbench decisions or rejected takes', () => {
  assert.deepEqual([shots.previous, shots.current, shots.next].map(c => c.file.file_id), ['c', 'b', 'a'])
  assert.doesNotMatch(shotContext(content, current, project, rows), /d\.mp4/)
  const rejected = takes.map(t => ({ ...t, status: 'rejected' }))
  const empty = reviewShots({creative_video:{takes:rejected,sequences}},current,project,rows)
  assert.equal(empty.current.file, undefined)
  assert.equal(empty.next.file, undefined)
  for (const groups of [[], [...sequences, ...sequences], [{ shot_keys: ['2', '3', '2'] }]]) {
    const res = reviewShots({creative_video:{takes, sequences:groups}},current,project,rows)
    assert.equal(res.previous, undefined)
    assert.equal(res.next, undefined)
    assert.equal(res.current.file.file_id, 'b')
  }
})

test('only the requested episode and scene contribute neighbouring shots even with shared filenames', () => {
  const scene = (id:string) => ({key:'S',shots:['X','Y','Z'].map(key => ({key,selected_result_file_id:id}))})
  const content = { ai_short_drama: {episodes:[{key:'1',scenes:[scene('b')]},{key:'2',scenes:[scene('c')]}]} }
  const target = {key:'shot/2/S/Y',position:{episode:'2',scene:'S',shot:'Y'}}
  const result = reviewShots(content, target, project, { 'shot/2/S/Z': {selected:{human:true,value:'a',file_version:'old'}} })
  assert.equal(result.previous.file.file_id,'c')
  assert.equal(result.current.file.file_id,'c')
  assert.equal(result.next.file,undefined)
})

test('returning from neighbour playback ignores late loads and comparison requests only preview', async t => {
  const calls = [], events = []
  let finish
  const reader = { media: async (id, kind) => {
    calls.push([id,kind])
    if (id === 'c') return new Promise(resolve => { finish = resolve })
    return 'blob:' + id
  }}
  const view = await renderer().mount('components/ShotPlayback.vue', {
    reader, file:'d', label:'补拍条', shots, onPreview:id => events.push(id),
  })
  t.after(view.unmount)
  await view.click('switch-take')
  assert.deepEqual(events,['b'])
  await view.click('play-neighbours')
  assert.match(view.html(), /前镜 3/)
  assert.doesNotMatch(view.html(), /switch-take|blob:d/)
  await view.click('play-neighbours')
  finish('blob:c')
  await view.settle()
  assert.match(view.html(), /blob:d/)
  assert.doesNotMatch(view.html(), /blob:c/)
  assert.deepEqual(calls,[['d','video'],['c','video'],['d','video']])
})

test('missing selection and unrelated project previews cannot bridge a gap', async t => {
  for (const standalone of [true, false]) {
    const view = await renderer().mount('components/ShotPlayback.vue', {
      reader:{media: async ()=>'blob:d'}, file:'d', label:'补拍条', standalone,
      shots:standalone ? shots : {...shots,previous:{key:'3'}},
    })
    t.after(view.unmount)
    assert.doesNotMatch(view.html(), /play-neighbours/)
    if (!standalone) assert.match(view.html(),/前镜 3 缺少选用原片/)
  }
})

test('a denied neighbour never falls through to the following clip', async t => {
  const calls = []
  let denied = 0
  const view = await renderer().mount('components/ShotPlayback.vue', {
    reader:{media: async id => {
      calls.push(id)
      if(id==='c')throw {status:403}
      return 'blob:d'
    }},file:'d',label:'补拍条',shots,onDenied:()=>denied++,
  })
  t.after(view.unmount)
  await view.click('play-neighbours')
  assert.equal(denied,1)
  assert.match(view.html(), /role="alert"/)
  assert.doesNotMatch(view.html(),/blob:d/)
  assert.deepEqual(calls,['d','c'])
})

test('compare a range in story order and return to the combined take without changing the selection',async t=>{
  const media:string[]=[]
  const reader={media:async(id:string)=>{media.push(id);return 'blob:'+id}}
  const originals=[shots.previous,shots.current,shots.next]
  const range={reader,file:'d',label:'合拍版',shots:{current:{key:'3–1',file:undefined}}}
  const panel=await renderer().mount('components/ShotPlayback.vue',{...range,originals})
  t.after(panel.unmount)
  assert.match(panel.html(),/连播原分镜/)
  await panel.click('play-neighbours')
  assert.match(panel.html(),/原分镜 3/)
  await panel.click('play-neighbours')
  assert.deepEqual(media,['d','c','d'])
  const missing=await renderer().mount('components/ShotPlayback.vue',{...range,originals:[shots.previous,{key:'2'},shots.next]})
  t.after(missing.unmount)
  assert.match(missing.html(),/原分镜 2 缺少选用原片/)
  assert.doesNotMatch(missing.html(),/连播原分镜/)
})

test('replacing a neighbour stops the old sequence and returns to the current shot', async t=>{
  const live = reactive({...shots})
  const events = []
  const view = await renderer().mount('components/ShotPlayback.vue', {
    reader:{media:async id=>'blob:'+id}, file:'b', label:'本镜', shots:live, onSequence:value=>events.push(value),
  })
  t.after(view.unmount)
  await view.click('play-neighbours')
  assert.match(view.html(), /blob:c/)
  live.previous = {key:'3',file:files[3]}
  await view.settle()
  assert.match(view.html(), /blob:b/)
  assert.doesNotMatch(view.html(), /blob:c|blob:d/)
  assert.equal(events.at(-1),false)
})
