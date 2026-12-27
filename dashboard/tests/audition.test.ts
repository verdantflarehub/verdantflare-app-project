import test from 'node:test'
import assert from 'node:assert/strict'
import { auditionRange, resumePosition } from '../src/platform/audition.ts'
import { renderer } from './vue-render.ts'

test('position is measured in seconds and loops retain their original bounds after switching', () => {
  assert.equal(resumePosition(31, 60), 31)
  assert.equal(resumePosition(31, 30), 29.85)
  assert.equal(resumePosition(1, 0.1), 0)
  assert.equal(resumePosition(26, 30, { start: 5, stop: 23 }), 5)
  assert.equal(resumePosition(6.5, 30, { start: 5, stop: 23 }), 6.5)
  assert.deepEqual(auditionRange(40, 30, 20, 36), { limit: 30, stop: 30, valid: true })
  assert.deepEqual(auditionRange(30, 40, 20, 36), { limit: 30, stop: 30, valid: true })
  assert.deepEqual(auditionRange(40, undefined, 20, 36), { limit: 40, stop: 36, valid: true })
  for (const [a, b] of [
    [-1, 2],
    [3, 3],
    [4, 2],
    [31, 36],
    [NaN, 20],
    [4, Infinity],
  ])
    assert.equal(auditionRange(40, 30, a, b).valid, false)
})

test('comparison reads only one authorized original and provides no write operation', async (t) => {
  const calls = []
  const reader = {
    media: async (...args) => {
      calls.push(args)
      return 'blob:version-b'
    },
  }
  const view = await renderer().mount('components/TrackAudition.vue', {
    reader,
    file: 'b',
    chosen: 'a',
    label: (id) => '版本' + id,
  })
  t.after(() => view.unmount())
  assert.deepEqual(calls, [['b', 'audio']])
  assert.equal(view.html().match(/<audio /g)?.length, 1)
  assert.match(view.html(), /A · 已选版/)
  assert.match(view.html(), /B · 试听版/)
  assert.doesNotMatch(view.html(), /选用当前版本/)
})

test('a single song has one central lyrics editor, albums and existing multi-track projects retain navigation', async (t) => {
  const previous = globalThis.window
  globalThis.window = { localStorage: { getItem: () => null } }
  t.after(() => {
    globalThis.window = previous
  })
  const ui = renderer({ capability: async () => [] })
  const id = '01900000-0000-7000-8000-000000000003'
  const main = { lyrics: { version: id, human: true, value: '测试文字' } }
  for (const [format, multiple] of [
    ['song', false],
    ['song', true],
    ['album', false],
    ['score', false],
  ]) {
    const project = {
      project_id: id,
      revision_id: id,
      head_revision_id: id,
      can_write: true,
      manifest: {
        category: 'music',
        domain_documents: [],
        files: [],
        extensions: {
          'studio.production_format': format,
          'studio.workbench': multiple
            ? { main, 'draft/2': { title: { version: id, human: true, value: '另一首' } } }
            : { main },
        },
      },
    }
    const props = { reader: { project }, page: 'desk', focus: 'main', link: () => '/projects' }
    const view = await ui.mount('components/ProjectWorkbench.vue', props, '/projects', { routerView: true })
    try {
      assert.equal(view.html().includes('data-testid="object-main"'), format !== 'song' || multiple)
      assert.equal(view.html().includes('data-testid="song-lyrics"'), format === 'song')
      if (format === 'song') {
        assert.match(view.html(), /测试文字/)
        await view.input('song-lyrics', '修改后的测试文字')
        assert.match(view.html(), /save-workbench/)
        assert.equal(main.lyrics.value, '测试文字')
      }
    } finally {
      view.unmount()
    }
  }
})
