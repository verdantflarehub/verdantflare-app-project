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
