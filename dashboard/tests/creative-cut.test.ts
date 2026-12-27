import test from 'node:test'
import assert from 'node:assert/strict'
import {
  cutDocument,
  cutSources,
  framesAt,
  replayCut,
  secondsAt,
  validClip,
} from '../src/platform/creative-cut.ts'
import { workbench, workObjects, originalVideoObject } from '../src/platform/workbench.ts'
import { creativeDraft } from '../src/platform/creative-save.ts'
import {
  defaultCreativeDirection,
  parseProjectContent,
  type ProjectOpen,
} from '../src/platform/project-content.ts'
import { projectAssets } from '../src/platform/workbench-assets.ts'

const id = (n: number) => '01900000-0000-7000-8000-' + String(n).padStart(12, '0')
const media = (n: number, role = 'reference') => ({
  file_id: id(n),
  role,
  path: 'workbench/' + role + '/' + id(n + 10) + '.mp4',
  content_ref: { store_id: id(100), artifact_id: id(n + 20), version_id: id(n + 10) },
})
function fixture(form = 'ad'): ProjectOpen {
  return {
    project_id: id(1),
    revision_id: id(2),
    head_revision_id: id(2),
    can_write: true,
    manifest: {
      project_id: id(1),
      category: 'creative_video',
      name: '广告测试',
      extensions: {
        'studio.production_format': form,
        'studio.workbench': {
          [originalVideoObject + '/' + 'a'.repeat(64)]: {
            reference: { value: id(4), version: id(72), file_version: id(14), human: true },
          },
          [originalVideoObject]: {
            reference: { value: id(3), version: id(71), file_version: id(13), human: true },
          },
        },
      },
      files: [media(3), media(4), media(5, 'candidate')],
      domain_documents: [],
    },
  }
}
const a = { file: id(3), take: '', start: 5, end: 25, frames: 75 }
const b = { ...a, start: 40, end: 65 }
const fps = { num: 25, den: 1 }
const first = (p = fixture()) => cutDocument(p, undefined, [a, b], fps, null)
test('direct cut persists two ranges as a single chosen original and two asset uses', () => {
  const p = fixture(),
    prior = structuredClone(p)
  const { doc, edit } = first(p)
  const content = parseProjectContent(JSON.stringify(doc), p)
  const film = content.creative_video!
  assert.deepEqual(p, prior)
  assert.equal(film.shots.length, 1)
  assert.equal(film.takes.length, 1)
  assert.equal(film.takes[0].status, 'selected')
  assert.equal(film.edits[0].state, 'rough')
  assert.deepEqual(
    edit.items.map((i) => i.timeline_in_frame),
    [0, 20],
  )
  assert.deepEqual(edit.items[1].media_ref.content_ref, p.manifest.files[0].content_ref)
  const board = workbench(p),
    items = workObjects(content, board, '镜头')
  assert.equal(items.length, 1)
  const asset = projectAssets(p, content, board, items).find((r) => r.file?.file_id === a.file)!
  assert.equal(asset.uses.filter((u) => u.position?.edit === edit.key).length, 2)
})
test('new version can mix selected takes and new originals without changing earlier records or shot order', () => {
  const p = fixture(),
    { doc, edit } = first(p)
  const old = structuredClone(doc)
  const next = cutDocument(
    p,
    doc,
    [
      { ...a, take: edit.items[0].take_key },
      { ...b, file: id(4) },
    ],
    fps,
    null,
  )
  assert.deepEqual(doc, old)
  assert.notEqual(edit.key, next.edit.key)
  const v = parseProjectContent(JSON.stringify(next.doc), p).creative_video!
  assert.equal(v.shots.length, 2)
  assert.equal(v.edits.length, 2)
  assert.equal(v.shots[0].take_keys[0], edit.items[0].take_key)
  assert.equal(v.edits[1].items[1].timeline_in_frame, 20)
})
test('changing the selected take cannot silently change the old edit or re-admit its rejected source', () => {
  const p = fixture(),
    { doc, edit } = first(p)
  const film = doc.creative_video as Parameters<typeof replayCut>[1]
  const old = film.takes[0]
  old.status = 'rejected'
  film.takes.push({ ...old, key: 'B', status: 'selected', file_id: id(4) })
  film.shots[0].take_keys.push('B')
  assert.deepEqual(cutSources(p, film), [{ file: id(4), take: 'B' }])
  assert.throws(() => cutDocument(p, doc, [a], fps, null))
  const history = replayCut(p, film, edit.key)
  assert.equal(history.clips[0].file, id(3))
  assert.equal(history.clips[1].start, 40)
  p.manifest.files[0].content_ref = { ...p.manifest.files[0].content_ref, version_id: id(88) }
  assert.throws(() => replayCut(p, film, edit.key))
})
test('draft, out of range, candidate, old revision and active production cannot become direct edits', () => {
  const p = fixture()
  for (const c of [
    { ...a, start: 25 },
    { ...a, start: -1 },
    { ...a, end: 76 },
    { ...a, start: 1.5 },
    { ...a, end: NaN },
  ]) {
    assert(!validClip(c))
    assert.throws(() => cutDocument(p, undefined, [c], fps, null))
  }
  assert.throws(() => cutDocument(p, undefined, [{ ...a, file: id(5) }], fps, null))
  assert.throws(() => first({ ...p, can_write: false }))
  assert.throws(() => first({ ...p, production_phase: 'shoot' }))
  assert.throws(() => first({ ...p, head_revision_id: id(8) }))
  assert.throws(() => first(fixture('mv')))
  assert.throws(() => cutDocument(p, undefined, [a], { num: 0, den: 1 }, null))
})
test('fractional frame rates round-trip and end is exclusive', () => {
  const rate = { num: 30000, den: 1001 }
  assert.equal(framesAt(1.001, rate), 30)
  for (const n of [0, 1, 30, 600, 6000]) assert.equal(framesAt(secondsAt(n, rate), rate), n)
  assert(validClip({ ...a, start: 74, end: 75 }))
})
test('project forms initialize the brief and first cut consistently without rewriting saved directions', () => {
  for (const [form, direction] of Object.entries({
    mv: 'music_video',
    dance: 'dance',
    talk: 'talk',
    ad: 'advertisement',
    legacy: 'promo',
  })) {
    const p = fixture(form)
    assert.equal(defaultCreativeDirection(form), direction)
    if (form !== 'mv')
      assert.equal(parseProjectContent(JSON.stringify(first(p).doc), p).creative_video!.direction, direction)
    const brief = { client: '', action: '', message: '', audience: '' }
    for (const saved of [direction, 'promo', 'brand_film']) {
      const doc = creativeDraft(saved, '原任务书', brief, null)
      const edit = cutDocument(p, doc, [a], fps, null)
      const film = parseProjectContent(JSON.stringify(edit.doc), p).creative_video!
      assert.equal(film.direction, saved)
      assert.equal(film.brief.goal, '原任务书')
    }
    assert.throws(() => creativeDraft('constructor', '创作要求', brief, null))
  }
})
test('only human imports pinned to a current video version are originals, ordinary references stay separate', () => {
  const p = fixture()
  const board = workbench(p)
  const key = originalVideoObject + '/' + 'b'.repeat(64)
  board[key] = board[originalVideoObject]
  delete board[originalVideoObject]
  p.manifest.files.push(media(6))
  board.main = { reference: { value: id(6), version: id(73), file_version: id(16), human: true } }
  p.manifest.extensions!['studio.workbench'] = board
  const objects = workObjects(null, board, '镜头')
  assert(!objects.some((o) => o.key.startsWith(originalVideoObject)))
  const assets = projectAssets(p, null, board, objects)
  assert.equal(assets.filter((r) => r.source === '原片' && r.title.startsWith('原片 · MP4')).length, 2)
  assert.equal(assets.find((r) => r.file?.file_id === id(6))?.source, '参考资料')
  assert.deepEqual(
    cutSources(p).map((s) => s.file),
    [id(3), id(4)],
  )
  board[key].reference.human = false
  assert.deepEqual(
    cutSources(p).map((s) => s.file),
    [id(4)],
  )
  board[key].reference.human = true
  board[key].reference.file_version = id(91)
  assert.deepEqual(
    cutSources(p).map((s) => s.file),
    [id(4)],
  )
})
test('original shots keep stable identifiers, prefer human titles and are not named like normal shots', () => {
  const p = fixture()
  const content = parseProjectContent(JSON.stringify(first(p).doc), p)
  const board = workbench(p)
  const shot = workObjects(content, board, '镜头')[0]
  assert.equal(shot.key, 'shot/source-1')
  assert.equal(shot.name, '原片镜头 1')
  board[shot.key] = { title: { value: '窗边的灯', version: id(50), human: true } }
  assert.equal(workObjects(content, board, '镜头')[0].name, '窗边的灯')
})

import { renderer } from './vue-render.ts'

test('saved export versions remain downloadable from a read-only edit and follow the chosen format', async () => {
  const project = { ...fixture(), can_write: false }
  const edit = { key: 'cut-1' }
  const content = {
    creative_video: {
      edits: [edit],
      packages: [
        { key: 'first', edit_key: edit.key, variant_key: 'wide', media_file_id: id(3) },
        { key: 'other', edit_key: 'other-cut', variant_key: 'other', media_file_id: id(5) },
        { key: 'second', edit_key: edit.key, variant_key: 'vertical', media_file_id: id(4) },
      ],
      delivery_variants: [
        { key: 'wide', width: 1280, height: 720, target_frames: 45 },
        { key: 'vertical', width: 720, height: 1280, target_frames: 45 },
      ],
    },
  }
  const reader = {
    project,
    content,
    file: (key: string) => project.manifest.files.find((f) => f.file_id === key),
  }
  const view = await renderer().mount('components/creative/CreativeExport.vue', {
    reader,
    edit,
    title: '方案 1',
  })
  try {
    assert.doesNotMatch(view.html(), /export-cut|第 3 版/)
    assert.match(view.html(), /download-export/)
    assert.match(view.html(), /成片 · 720 × 1280/)
    await view.change('export-version', 'first')
    assert.match(view.html(), /成片 · 1280 × 720/)
    assert.match(view.html(), /下载成片/)
  } finally {
    view.unmount()
  }
})

function deliveryFixture() {
  const project = fixture()
  project.manifest.domain_documents = [{ document_type: 'project-content', file_id: id(10) }]
  const creative_video = {
    edits: [
      { key: 'cut-a', state: 'rough', items: [] },
      { key: 'cut-b', state: 'picture_locked', items: [] },
    ],
    delivery_variants: ['cut-a', 'cut-b'].map((edit_key, i) => ({
      key: id(50 + i),
      edit_key,
      width: i ? 1280 : 720,
      height: i ? 720 : 1280,
      target_frames: 45,
      channel: 'studio',
      territory: 'internal',
      language: 'und',
    })),
    packages: [0, 1, 1].map((v, i) => ({
      key: id(60 + i),
      edit_key: v ? 'cut-b' : 'cut-a',
      variant_key: id(50 + v),
      media_file_id: id(3 + i),
      state: 'candidate',
      review_keys: [id(70 + i)],
    })),
    reviews: [0, 1, 2].map((i) => ({
      key: id(70 + i),
      target_kind: 'package',
      target_key: id(60 + i),
      kind: ['creative', 'technical', 'client'][i],
      state: 'pending',
    })),
    takes: [],
    shots: [],
  }
  return {
    project,
    content: { creative_video },
    file: (key: string) => project.manifest.files.find((f) => f.file_id === key),
    document: async () => ({ text: JSON.stringify({ category: 'creative_video', creative_video }) }),
  }
}

test('delivery keeps the exact package on a shared variant and rejects mismatched links', async () => {
  const reader = deliveryFixture()
  const view = await renderer().mount(
    'components/creative/CreativeDelivery.vue',
    { reader, writable: false },
    '/projects?variant=' + id(51) + '&package=' + id(61),
  )
  try {
    assert.match(view.html(), /成片 · 技术 · 待审核/)
    assert.doesNotMatch(view.html(), /成片 · 客户|编辑交付与审核|studio · und/)
    assert.match(view.html(), /下载成片/)
    assert.match(view.html(), /回到剪辑 · 方案 2/)
    assert.doesNotMatch(view.html(), /<a[^>]*aria-current="page"[^>]*>回到剪辑/)
    assert.equal(view.html().match(/aria-current="page"/g)?.length, 2)
    await view.navigate('/projects?variant=' + id(50) + '&package=' + id(61))
    assert.match(view.html(), /请重新选择交付版/)
    assert.doesNotMatch(view.html(), /下载成片|播放视频/)
    await view.navigate('/projects?package=' + id(60))
    assert.match(view.html(), /成片 · 创意 · 待审核/)
    assert.match(view.html(), /竖版/)
    await view.navigate('/projects')
    assert.match(view.html(), /成片 · 客户 · 待审核/)
    assert.doesNotMatch(view.html(), /成片 · 技术/)
  } finally {
    view.unmount()
  }
})

test('manual delivery follows the displayed package and exposes only locked cuts for registration', async () => {
  const reader = deliveryFixture()
  const path = '/projects?variant=' + id(50) + '&package=' + id(60)
  const view = await renderer().mount(
    'components/creative/CreativeDelivery.vue',
    { reader, writable: true },
    path,
  )
  try {
    const text = () => view.html().replace(/<[^>]*>/g, '')
    assert.match(text(), /可下载，交付前请先在剪辑页锁片/)
    assert.doesNotMatch(text(), /登记导出|标记待交付|审核键|交付键|导出键|candidate|pending|01900000-/)
    assert.match(text(), /创意审核/)
    await view.navigate('/projects?variant=' + id(51) + '&package=' + id(61))
    assert.match(text(), /登记导出/)
    assert.match(text(), /技术审核/)
    assert.doesNotMatch(text(), /客户审核 · 第|可下载，交付前请先在剪辑页锁片|标记待交付/)
    assert.match(text(), /尚需通过创意、权利、技术、客户审核/)
  } finally {
    view.unmount()
  }
})

test('edit status identifies plans by order without requiring a typed internal key', async () => {
  const view = await renderer().mount('components/creative/CreativeEditEditor.vue', {
    reader: deliveryFixture(),
  })
  try {
    const text = view.html().replace(/<[^>]*>/g, '')
    assert.match(text, /方案 1 · 试剪/)
    assert.match(text, /方案 2 · 已锁片/)
    assert.doesNotMatch(text, /版本键|cut-a|cut-b|rough|picture_locked|01900000-/)
  } finally {
    view.unmount()
  }
})
