import assert from 'node:assert/strict'
import test from 'node:test'
import { ProjectReader } from '../src/platform/project-reader.ts'

test('only prepare the one requested creative shot descriptor, never fetch original bytes', async t => {
  const reader = new ProjectReader('p')
  const take = { key: 'T1', shot_key: 'S01', status: 'candidate', file_id: 'f1' }
  const takes = [take, { ...take, key: 'T2', shot_key: 'S02', file_id: 'f2' }]
  reader.content = { creative_video: { takes } } as typeof reader.content
  const ids: string[] = []
  t.mock.method(reader, 'download', async (id: string) => { ids.push(id); throw Error('offline') })
  const fetch = t.mock.method(globalThis, 'fetch', () => { throw Error('unexpected download') })
  reader.prepareShot('')
  reader.prepareShot('missing')
  reader.prepareShot('S01')
  take.status = 'failed'
  reader.prepareShot('S01')
  take.status = 'candidate'
  takes.push({ ...take, key: 'T3', file_id: 'f3' })
  reader.prepareShot('S01')
  reader.dispose()
  reader.prepareShot('S02')
  assert.deepEqual(ids, ['f1'])
  assert.equal(fetch.mock.callCount(), 0)
})

test('only stream MP4 with authenticated fixed path and matching strong ETag, otherwise verify the blob', async t => {
  const old = Object.getOwnPropertyDescriptor(globalThis, 'location')
  const origin = 'https://studio.test'
  Object.defineProperty(globalThis, 'location', { configurable: true, value: { origin } })
  t.after(() => { if (old) Object.defineProperty(globalThis, 'location', old); else Reflect.deleteProperty(globalThis, 'location') })
  const path = '/studio/media/' + 'a'.repeat(64) + '/' + 'b'.repeat(64) + '/original-v1'
  const bytes = new Uint8Array([1,2,3])
  const sha = Buffer.from(await crypto.subtle.digest('SHA-256', bytes)).toString('hex')
  const version = { mime:'video/mp4', size:3, sha256:sha }
  let status = 200, tag = '"' + sha + '"'
  const calls: string[] = []
  t.mock.method(globalThis, 'fetch', async (input: string, options: RequestInit) => {
    calls.push(options.method || 'GET')
    assert.equal(options.credentials,'same-origin')
    assert.equal(options.redirect,'error')
    assert.equal(input,path)
    if (options.method !== 'HEAD') return new Response(bytes)
    return new Response(null,{status,headers:{'Content-Type':'video/mp4','Content-Length':'3','ETag':tag,'Accept-Ranges':'bytes'}})
  })
  const make = () => {
    const reader = new ProjectReader('p')
    reader.content = { creative_video: { takes: [{shot_key:'S01',file_id:'file',status:'candidate'}] } } as typeof reader.content
    t.mock.method(reader,'download',async () => ({version, content_path:path}))
    reader.prepareShot('S01')
    t.after(()=>reader.dispose())
    return reader
  }
  assert.equal(await make().media('file','video'),origin+path)
  status = 403
  await assert.rejects(make().media('file','video'), /权限/)
  status = 200; tag = '"different"'
  await assert.rejects(make().media('file','video'), /不匹配/)
  assert.deepEqual(calls,['HEAD','HEAD','HEAD'])
  status = 405
  assert.match(await make().media('file','video'),/^blob:/)
  assert.deepEqual(calls.slice(-2),['HEAD','GET'])
})
