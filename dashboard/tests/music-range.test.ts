import test from 'node:test'
import assert from 'node:assert/strict'
import { rangeLabel, rangeProblem, rangeValue, savedRange } from '../src/platform/music-range.ts'

const file = { file_id: 'a', content_ref: { version_id: 'v1' } }
const selection = { file: 'a', duration: 90, start: 18.75, end: 35 }
const row = () => ({
  selected: { human: true, value: 'a', version: 'choice', file_version: 'v1' },
  voice: { human: true, value: '保留原人声', version: 'voice' },
  revision_request: { human: true, value: '只改副歌伴奏', version: 'request' },
})

test('region excludes an undecoded file, the comparison take, invalid bounds and whole-track redraw', () => {
  assert(rangeProblem(undefined, selection))
  assert(rangeProblem(file))
  for (const change of [
    { file: 'b' }, { start: '' }, { start: NaN }, { start: -1 }, { end: Infinity }, { duration: NaN },
    { start: 0, end: 5, duration: 5 }, { end: 18.75 }, { end: 18.84 }, { end: 78.76 },
    { start: 32, end: 91 }, { start: 9, end: 7 },
  ]) {
    assert(rangeProblem(file, { ...selection, ...change }))
    assert.equal(rangeValue(file, { ...selection, ...change }, row(), false), undefined)
  }
  assert.equal(rangeProblem(file, { ...selection, end: 78.75 }), '')
  assert.equal(rangeProblem(file, { ...selection, end: 18.85 }), '')
})

test('saving the request and selection together pins their common commit and returns exact seconds', () => {
  const track = row()
  delete track.revision_request
  const value = rangeValue(file, selection, track, true)
  assert.equal(rangeLabel(value), '18.75 – 35 秒')
  track.redraw_range = { human: true, value, version: 'commit' }
  assert.equal(savedRange(track, file), undefined)
  track.revision_request = { human: true, value: '保留人声', version: 'commit' }
  assert.deepEqual(savedRange(track, file), { start: 18.75, end: 35 })
  track.revision_request.version = 'changed'
  assert.equal(savedRange(track, file), undefined)
})

test('a changed voice, lyric, mix, request, source or selection invalidates only the old scope', () => {
  const track = row()
  track.redraw_range = { human: true, value: rangeValue(file, selection, track, false), version: 'segment' }
  for (const field of ['selected','reference','lyrics','prompt','structure','voice','mix','revision_request']) {
    const next = structuredClone(track)
    next[field] = { ...next[field], version: 'changed' }
    assert.equal(savedRange(next, file), undefined, field)
  }
  assert.equal(savedRange(track, { ...file, file_id: 'b' }), undefined)
  assert.equal(savedRange(track, { ...file, content_ref: { version_id: 'v2' } }), undefined)
  assert.deepEqual(savedRange({ ...track, title: { version: 'renamed' } }, file), { start: 18.75, end: 35 })
  assert.equal(track.voice.value, '保留原人声')
})

test('missing fields, unconfirmed intervals and invalid historic data cannot become an instruction', () => {
  const track = row()
  const value = rangeValue(file, selection, track, false)
  track.redraw_range = { human: false, value, version: 'old' }
  assert.equal(savedRange(track, file), undefined)
  for (const text of ['null', 'invalid', '{"start":0,"end":700}', '{}']) {
    track.redraw_range = { human: true, value: text, version: 'old' }
    assert.equal(savedRange(track, file), undefined)
    assert.equal(rangeLabel(text), '请重新核对选段')
  }
})
