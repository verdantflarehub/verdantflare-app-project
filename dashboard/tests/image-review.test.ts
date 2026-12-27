import test from 'node:test'
import assert from 'node:assert/strict'
import { imageReview } from '../src/platform/image-review.ts'

const file = (id, path = id + '.jpg') => ({
  file_id: id, content_ref: { version_id: 'version-' + id }, path,
})
const bound = (id) => ({ value: id, human: true, file_version: 'version-' + id })
const review = imageReview({ manifest: { files: [
  file('a'), file('b'), file('ref'), file('song', 'song.wav'),
  file('c', 'workbench/candidate/c.png'), file('d', 'workbench/candidate/d.webp'),
] } })
const work = {
  display_version_key: 'b',
  versions: ['a', 'b'].map(id => ({
    key: id, label: id.toUpperCase(), file_refs: [
      { ...file('ref'), purpose: 'intermediate' },
      { ...file(id), purpose: 'output' },
    ],
  })),
}
test('a designated display version opens ahead of the first output, without implying selection', () => {
  const picture = review({}, work)
  assert.equal(picture.initial, 'b')
  assert.equal(picture.summary, '2 个制作版本　展示版 · B')
  assert.equal(picture.compare, undefined)
  assert.deepEqual([...picture.items], [['a', 'A'], ['b', '展示版 · B']])
  const unlisted = review({}, { ...work, display_version_key: null })
  assert.equal(unlisted.initial, undefined)
  assert.equal(unlisted.summary, '2 个制作版本　未指定展示版')
  assert.equal(review({}).summary, '')
})
test('an explicit choice wins and only this picture’s candidates enter its strip', () => {
  const fields = {
    reference: bound('ref'), selected: bound('a'), candidate: bound('c'),
    generation: { candidate_inputs: { 'version-c': 'v1', 'version-d': 'v0', 'version-song': 'v2' } },
  }
  const picture = review(fields, work)
  assert.equal(picture.initial, 'a')
  assert.equal(picture.compare.file_id, 'a')
  assert.equal(picture.reference.file_id, 'ref')
  assert.deepEqual([...picture.items.keys()], ['a', 'ref', 'c', 'b', 'd'])
  assert.deepEqual([...review({ reference: bound('b') }).items.keys()], ['b'])
})
test('the saved picture reference is distinct from the preview and anchors comparison before selection', () => {
  const view = review({ reference: bound('ref'), candidate: bound('c') })
  assert.equal(view.initial, 'c')
  assert.equal(view.compare.file_id, 'ref')
  assert.equal(view.reference.content_ref.version_id, 'version-ref')
  assert.equal(review({ reference: bound('ref'), selected: bound('ref') }).items.size, 1)
})
test('missing, non-image, cleared and replaced references never fall back to a displayed or adjacent file', () => {
  for (const reference of [undefined, bound('missing'), bound('song'), bound(''), { ...bound('a'), file_version: 'old' }]) {
    const view = review({ reference, selected: { ...bound('a'), human: false } }, work)
    assert.equal(view.initial, 'b')
    assert.equal(view.reference, undefined)
    assert.equal(view.compare, undefined)
  }
  const changed = structuredClone(work)
  changed.versions[1].file_refs[1].content_ref.version_id = 'old'
  assert.equal(review({}, changed).items.has('b'), false)
})
