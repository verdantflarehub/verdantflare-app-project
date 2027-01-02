import test from 'node:test'
import { createHash } from 'node:crypto'
import assert from 'node:assert/strict'
import {
  checkReplayMusic,
  fixedReplayAudio,
  musicRightKey,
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

function reorderedFilm() {
  const reader = deliveryFixture()
  const prepared: string[] = []
  const film = reader.content.creative_video
  Object.assign(film, {
    concepts: [{ key: 'secret-concept', status: 'selected', file_id: null }],
    selected_concept_key: 'secret-concept',
    shots: [
      { key: 'a', planned_frames: 30, take_keys: ['ta'] },
      { key: 'b', planned_frames: 60, take_keys: ['tb'] },
    ],
    sequences: [{ key: 'start', shot_keys: ['b', 'a'] }],
    takes: [
      { key: 'ta', shot_key: 'a', status: 'candidate', file_id: null, run_ref: null },
      { key: 'tb', shot_key: 'b', status: 'candidate', file_id: null, run_ref: null, input_file_ids: [id(3)] },
    ],
  })
  reader.project.manifest.files.push({ ...media(10, 'domain'), path: 'project-content.json' })
  return {
    ...reader,
    prepared,
    projectID: reader.project.project_id,
    prepareShot: (key: string) => prepared.push(key),
    document: async () => ({
      text: JSON.stringify({ schema_version: 1, kind: 'project-content', category: 'creative_video', creative_video: film }),
    }),
  }
}

const filmPage = 'components/creative/CreativeVideoProject.vue'
test('shooting and quality reject missing, empty and repeated shot addresses', async () => {
  for (const tab of ['shots', 'quality']) {
    const reader = reorderedFilm()
    const view = await renderer().mount(filmPage, { reader, tab })
    try {
      for (const query of ['shot=gone', 'shot=', 'shot', 'shot=a&shot=b']) {
        await view.navigate('/projects?' + query)
        assert.match(view.html(), /请重新选择镜头/)
        if (tab === 'shots') assert.match(view.html(), /shot=b/)
        else assert.match(view.html(), /返回选片/)
        assert.doesNotMatch(view.html(), /新增镜头素材|尚无分镜画面|工艺咨询/)
        assert.equal(reader.prepared.at(-1), '')
      }
      await view.navigate('/projects?shot=a')
      if (tab === 'shots') assert.match(view.html(), /尚无分镜画面/)
      else {
        assert.match(view.html(), /本镜还没有拍摄视频/)
        assert.match(decodeURIComponent(view.html()), /target=shot\/a/)
        assert.doesNotMatch(view.html(), /0 个候选|尚无分镜画面/)
      }
    } finally {
      view.unmount()
    }
  }
})

test('invalid cut links do not replay, export or edit the first plan', async () => {
  const view = await renderer().mount(filmPage, { reader: reorderedFilm(), tab: 'edit' })
  try {
    for (const query of ['edit=gone', 'edit=', 'edit', 'edit=cut-a&edit=cut-b']) {
      await view.navigate('/projects?' + query)
      assert.match(view.html(), /请重新选择剪辑方案/)
      assert.match(view.html(), /edit=cut-b/)
      assert.doesNotMatch(view.html(), /回放方案|导出|编辑剪辑方案|时间线/)
    }
    await view.navigate('/projects?edit=cut-b')
    assert.match(view.html(), /回放方案 2/)
  } finally {
    view.unmount()
  }
})

test('cut picker numbers shots in shooting order and counts unselected takes', async () => {
  const reader = reorderedFilm()
  Object.assign(reader.content.creative_video, {
    takes: [...reader.content.creative_video.takes, { key: 'b2', shot_key: 'b', status: 'selected', file_id: id(5) }],
  })
  const view = await renderer().mount('components/creative/CreativeEditEditor.vue', { reader })
  try {
    assert.match(view.html(), /第 1 镜 · 素材 2/)
  } finally {
    view.unmount()
  }
})

function planningHarness(t: import('node:test').TestContext) {
  const storage = new Map<string, string>()
  const doc = Object.getOwnPropertyDescriptor(globalThis, 'document')
  Object.defineProperty(globalThis, 'document', { configurable: true, value: { activeElement: null, addEventListener() {}, removeEventListener() {} } })
  t.after(() => doc ? Object.defineProperty(globalThis, 'document', doc) : Reflect.deleteProperty(globalThis, 'document'))
  const old = Object.getOwnPropertyDescriptor(globalThis, 'window')
  Object.defineProperty(globalThis, 'window', {
    configurable: true,
    value: { localStorage: {
      getItem: (key: string) => storage.get(key) ?? null,
      setItem: (key: string, value: string) => storage.set(key, value),
      removeItem: (key: string) => storage.delete(key),
    } },
  })
  t.after(() => old ? Object.defineProperty(globalThis, 'window', old) : Reflect.deleteProperty(globalThis, 'window'))
  const writes: any[] = []
  const ui = renderer({ request: async (args: any) => {
    if (args.path === '/api/v1/project/edit') writes.push(args.body)
    throw Error('offline')
  } })
  return { ui, storage, writes }
}

test('plans, groups and shots are added without typing internal keys or replacing existing records', async (t) => {
  const { ui, writes } = planningHarness(t)
  const reader = reorderedFilm()
  const view = await ui.mount('components/creative/CreativePlanningEditor.vue', { reader, view: 'story' })
  try {
    assert.doesNotMatch(view.html().replace(/<[^>]*>/g, ''), /方案键|序列键|镜头键|secret-concept|selected/)
    await view.fill('shot-group', 'start')
    await view.fill('planned-frames', 75)
    await view.click('add-shot')
    assert.equal(writes.length, 1)
    const film = JSON.parse(writes[0].changes.upsert_files[0].text).creative_video
    assert.deepEqual(film.sequences, [{ key: 'start', shot_keys: ['b', 'a', film.shots[2].key] }])
    assert.equal(film.shots[2].planned_frames, 75)
    assert.match(film.shots[2].key, /^SH[0-9]+$/)
    assert.deepEqual(film.concepts, reader.content.creative_video.concepts)
  } finally { view.unmount() }
})

test('the first planned shot can be quoted without changing the default duration', async t => {
  const { ui, writes } = planningHarness(t)
  const reader = reorderedFilm()
  Object.assign(reader.content.creative_video, { shots: [], sequences: [], takes: [] })
  const view = await ui.mount('components/creative/CreativePlanningEditor.vue', { reader, view: 'story' })
  try {
    await view.click('add-shot')
    const film = JSON.parse(writes[0].changes.upsert_files[0].text).creative_video
    const [shot] = film.shots
    assert.deepEqual(film.sequences[0].shot_keys, [shot.key])
    const requests: number[] = []
    const desk = renderer({ capability: async (_, input) => {
      if (input.action === 'catalog') return [{ model: 'A', label: 'A', mode: 'image_to_video', path: 'sample',
        referenceCount: 1, personalBlockers: [], aspectRatios: ['16:9'], resolutions: [], qualityProfiles: [],
        durations: [4, 6, 8], seconds: { minimum: 4, maximum: 8 } }]
      assert.equal(input.action, 'quote')
      requests.push(input.durationSeconds)
      return {status: 'quoted', projectId: id(1), revisionId: id(2), uncertain: false, lines: ['测试费用']}
    } })
    const model = await desk.mount('components/WorkbenchGeneration.vue', {
      project: reader.project, object: 'shot/' + shot.key, shotSeconds: shot.planned_frames / 24,
      medium: 'video', fields: { prompt: { value: '夜渡', human: true, version: id(83) } },
      shotFrame: { version: id(84), file_version: id(85) }, frameReady: true, disabled: false,
    })
    try {
      assert.doesNotMatch(model.html(), /模型不支持计划时长/)
      await model.click('generate')
      assert.deepEqual(requests, [6])
    } finally { model.unmount() }
  } finally { view.unmount() }
})

test('switching shots keeps independent drafts and writes only the displayed shot on disconnect', async (t) => {
  const { ui, writes, storage } = planningHarness(t)
  const reader = reorderedFilm()
  const run = { service_id: 'video', run_id: id(19) }
  Object.assign(reader.project.manifest, { run_refs: [run] })
  const view = await ui.mount(filmPage, { reader, tab: 'shots' })
  try {
    assert.equal(reader.prepared.at(-1), 'b')
    assert.match(view.html(), /第 1 镜 · 素材 1 媒体文件/)
    assert.doesNotMatch(view.html().replace(/<[^>]*>/g, ''), /候选键|candidate|01900000-/)
    await view.fill('take-file', id(5))
    await view.fill('take-run', 'video:' + id(19))
    await view.navigate('/projects?shot=a')
    assert.match(view.html(), /第 2 镜 · 素材 1 媒体文件/)
    assert.doesNotMatch(view.html(), /第 1 镜 · 素材 1 媒体文件/)
    await view.fill('take-file', id(4))
    await view.navigate('/projects?shot=b')
    await view.click('add-take')
    assert.equal(writes.length, 1)
    const film = JSON.parse(writes[0].changes.upsert_files[0].text).creative_video
    const key = film.takes.at(-1).key
    assert.match(key, /^[0-9a-f-]{36}$/)
    assert.deepEqual(film.takes.at(-1), {
      key, shot_key: 'b', status: 'candidate', file_id: id(5), run_ref: run,
    })
    assert.deepEqual(film.takes[1].input_file_ids, [id(3)])
    assert.deepEqual(film.shots.map((s: any) => s.take_keys), [['ta'], ['tb', key]])
    assert.deepEqual(film.sequences[0].shot_keys, ['b', 'a'])
    assert.match(view.html(), /恢复原提交/)
    assert.equal(JSON.parse([...storage.values()][0]).request.commit_id, writes[0].commit_id)
  } finally {
    view.unmount()
  }
})

test('replay rejects gaps and overlaps instead of moving the next beat to the wrong frame', () => {
  const p = fixture()
  const { doc, edit } = first(p)
  const film = doc.creative_video as Parameters<typeof replayCut>[1]
  for (const frame of [0, 19, 21]) {
    edit.items[1].timeline_in_frame = frame
    assert.throws(() => replayCut(p, film, edit.key), /时间轴/)
  }
})

test('music follows the cut timeline, independently of the source in-points and later song choice', async () => {
  const p = fixture('mv')
  const { doc, edit } = cutDocument(
    p,
    creativeDraft(
      'music_video',
      '对拍',
      {
        client: '',
        audience: '',
        message: '',
        action: '',
      },
      null,
    ),
    [a, b],
    { num: 30000, den: 1001 },
    null,
  )
  const history = replayCut(p, doc.creative_video as Parameters<typeof replayCut>[1], edit.key)
  assert.deepEqual(history.offsets, [0, (20 * 1001) / 30000])
  assert.equal(edit.music_source, null)
  const source = {
    kind: 'project_file' as const,
    project_id: id(30),
    revision_id: id(31),
    file_id: id(32),
    content_ref: { store_id: id(33), artifact_id: id(34), version_id: id(35) },
  }
  const origin: ProjectOpen = {
    ...fixture(),
    project_id: id(30),
    revision_id: id(31),
    head_revision_id: id(90),
    manifest: {
      ...p.manifest,
      category: 'music',
      files: [{ file_id: id(32), path: 'mix.wav', content_ref: { ...source.content_ref } }],
    },
  }
  assert.equal(fixedReplayAudio(p, source, origin), id(32))
  for (const key of ['store_id', 'artifact_id', 'version_id']) {
    const wrong = structuredClone(origin)
    wrong.manifest.files[0].content_ref[key] = id(99)
    assert.throws(() => fixedReplayAudio(p, source, wrong), /原件/)
  }
  assert.throws(() => fixedReplayAudio(p, source, { ...origin, revision_id: origin.head_revision_id! }))
  const key = createHash('sha256')
    .update(['project_file', id(30), id(31), '', '', id(32), id(33), id(34), id(35)].join('|'))
    .digest('hex')
  assert.equal(await musicRightKey(source), key)
  const right = {
    subject_kind: 'music',
    subject_key: key,
    status: 'cleared',
    evidence_file_id: id(3),
    uses: ['music_sync'],
    channels: ['studio'],
    territories: ['internal'],
    expires_on: null,
  }
  assert.equal(await checkReplayMusic(p, source, [right]), source)
  for (const change of [
    { subject_key: 'old' },
    { status: 'expired' },
    { evidence_file_id: id(98) },
    { uses: ['play'] },
    { channels: ['web'] },
    { territories: ['external'] },
    { expires_on: '2020-01-01' },
    { expires_on: '2099-02-31' },
  ])
    await assert.rejects(checkReplayMusic(p, source, [{ ...right, ...change }]), /许可/)
})

for (const local of [false, true]) {
  test('shooting materials read only the pinned ' + (local ? 'film import' : 'song') + ' and clear stale audio', async t => {
    const reader = reorderedFilm()
    const project = local ? reader.project.project_id : id(30)
    const file = { ...media(32), path: '拍点.wav' }
    const source = { kind: 'project_file', project_id: project, revision_id: id(31), file_id: file.file_id, content_ref: file.content_ref }
    Object.assign(reader.content.creative_video, { music_source: source, rights: [] })
    const ui = renderer(), opened: string[][] = []
    let replaced = false
    ui.module('platform/project-reader.ts').ProjectReader.prototype.load = async function () {
      opened.push([this.projectID, this.revisionID])
      this.project = { project_id: project, revision_id: id(31), head_revision_id: id(90),
        manifest: { name: '原项目', category: local ? 'creative_video' : 'music',
          files: [replaced ? { ...file, content_ref: { ...file.content_ref, version_id: id(88) } } : file] } }
    }
    const view = await ui.mount(filmPage, { reader, tab: 'cast' })
    t.after(() => view.unmount())
    assert.deepEqual(opened, [[project, id(31)]])
    assert.match(view.html(), local ? /本片导入/ : /音乐项目/)
    assert.match(view.html(), /拍点.wav/)
    assert.match(view.html(), /播放音频/)
    assert.doesNotMatch(view.html(), /打开来源音乐项目|tab=songs/)
    ui.lifecycle('hidden')
    await view.settle()
    assert.doesNotMatch(view.html(), /播放音频|拍点.wav|原项目/)
    replaced = true
    ui.lifecycle('active')
    await view.settle()
    assert.match(view.html(), /重试/)
    assert.doesNotMatch(view.html(), /播放音频|拍点.wav|原项目/)
    assert.deepEqual(opened, [[project, id(31)], [project, id(31)]])
  })
}

test('creative boards open just the requested shot, redraw, return and hand off to its shooting desk', async t => {
  const { ui } = planningHarness(t)
  const reader = reorderedFilm()
  const manifest = reader.project.manifest
  const work = manifest.extensions['studio.workbench']
  for (const n of [41,42,43]) manifest.files.push({...media(n),path:'board/'+n+'.png'})
  reader.content.creative_video.shots[0].storyboard_file_id=id(41)
  reader.content.creative_video.shots[1].storyboard_file_id=id(42)
  work['frame/b']={upload:{value:id(43),version:id(51),human:true,file_version:id(53)}}
  work['shot/b']={board:{value:'蓝色手提箱',version:id(60),human:true}}
  const page=await ui.mount(filmPage,{reader,tab:'storyboards'})
  try {
    assert.match(page.html(),/shot=b/)
    assert.doesNotMatch(page.html(),/frame-prompt/)
    await page.navigate('/projects?tab=storyboards&shot=b')
    assert.match(page.html(),/film-board-detail/)
    assert.match(page.html(),/target=shot(?:%2F|\/)b/)
    assert.match(page.html(),/film-candidate-1/)
    assert.doesNotMatch(page.html(),/film-candidate-2/)
    assert.equal(page.inputValue('frame-prompt'),'蓝色手提箱')
    await page.fill('frame-prompt','保持人物动作')
    await page.click('film-candidate-1')
    assert.match(page.html(),/用这张分镜图/)
    await page.click('film-redraw')
    assert.match(page.html(),/画面描述/)
    await page.click('film-candidate-0')
    await page.navigate('/projects?tab=storyboards&shot=a')
    assert.doesNotMatch(page.html(),/film-candidate-|蓝色手提箱/)
    await page.navigate('/projects?tab=storyboards&shot=gone')
    assert.match(page.html(),/返回分镜/)
    assert.doesNotMatch(page.html(),/frame-prompt/)
    await page.navigate('/projects?tab=storyboards')
    assert.match(page.html(),/分镜顺序/)
  } finally {page.unmount()}
})

test('a repeated board keeps its film number across sections, detail and desk without counting drafts', async t => {
  const {ui}=planningHarness(t)
  const reader=reorderedFilm(), work=reader.content.creative_video
  work.shots.push({key:'c',planned_frames:45,take_keys:[]})
  for(const shot of work.shots)shot.storyboard_file_id=null
  reader.project.manifest.extensions['studio.workbench'].main={title:{value:'试拍',human:true,version:id(92)}}
  work.sequences=[{key:'intro',shot_keys:['b']},{key:'bridge',shot_keys:['a','b']}]
  Object.assign(work,{brief:{goal:'测试'},rights:[]})
  reader.project.manifest.extensions['studio.workbench']['shot/a']={title:{value:'书页翻动',human:true,version:id(91)}}
  const view=await ui.mount(filmPage,{reader,tab:'storyboards'})
  try {
    assert.deepEqual([...view.html().matchAll(/查看分镜 (\d+)/g)].map(m=>m[1]),['1','2','1','3'])
    assert.deepEqual([...view.html().matchAll(/第 (\d+) 镜 · \d+ 帧/g)].map(m=>m[1]),['1','2','1','3'])
    await view.navigate('/projects?tab=storyboards&shot=a')
    assert.match(view.html(),/第 2 镜 · 书页翻动/)
    assert.match(view.html(),/target=shot(?:%2F|\/)a/)
    await view.navigate('/projects?tab=storyboards&shot=c')
    assert.match(view.html(),/第 3 镜/)
  } finally {view.unmount()}
  reader.project.can_write=false
  const desk=await ui.mount('components/ProjectWorkbench.vue',{reader,focus:'shot/a',page:'desk',link:()=>'/projects'})
  try{
    assert.match(desk.html(),/第 2 镜 · 书页翻动/)
    assert.match(desk.html(),/第 3 镜/)
    assert.match(desk.html(),/试拍/)
    assert.doesNotMatch(desk.html(),/第 4 镜/)
    assert.match(desk.html(),/data-testid="object-shot\/a"[^>]*aria-pressed="true"/)
  }finally{desk.unmount()}
})

test('active formal shots keep view and shoot links without ordinary planning controls',async t=>{
  const {ui}=planningHarness(t)
  for(const phase of ['planned','preview','approved','submitted']){
    const reader=reorderedFilm()
    reader.project.production_phase=phase
    reader.content.creative_video.brief={goal:'清晨',key:'main'}
    for(const tab of ['storyboards','brief']){
      const view=await ui.mount(filmPage,{reader,tab})
      try {
        assert.doesNotMatch(view.html(),/编辑任务书|编辑创意与分镜|>排镜<|MCP 对话|画第一张图/)
        if(tab==='storyboards'){
          assert.match(view.html(),/查看分镜 1/)
          assert.match(view.html(),/进入拍摄/)
        }else assert.match(view.html(),/清晨/)
      }finally{view.unmount()}
    }
  }
})

test('ambiguous delivery addresses cannot expose a different export', async () => {
  const view = await renderer().mount('components/creative/CreativeDelivery.vue', {
    reader: deliveryFixture(), writable: true,
  })
  try {
    for (const key of ['package', 'variant']) {
      for (const query of [key, key + '=', key + '=x&' + key + '=y']) {
        await view.navigate('/projects?' + query)
        assert.match(view.html(), /请重新选择交付版/)
        assert.doesNotMatch(view.html(), /下载成片|播放视频|编辑交付与审核/)
      }
    }
    await view.navigate('/projects')
    assert.match(view.html(), /下载成片/)
  } finally {
    view.unmount()
  }
})

for (const replay of [false,true]) {
  test((replay ? 'saved playback' : 'clip picker') + ' uses the same shot and take numbers as the timeline', async t => {
    const {ui} = planningHarness(t)
    const old = Object.getOwnPropertyDescriptor(globalThis,'cancelAnimationFrame')
    Object.defineProperty(globalThis,'cancelAnimationFrame',{configurable:true,value:()=>{}})
    t.after(()=>old ? Object.defineProperty(globalThis,'cancelAnimationFrame',old) : Reflect.deleteProperty(globalThis,'cancelAnimationFrame'))
    const reader = reorderedFilm()
    const film = reader.content.creative_video
    const file = reader.project.manifest.files.find(f=>f.file_id===id(5))!
    const take = {key:id(83),shot_key:'b',status:'selected',file_id:file.file_id}
    film.takes.push(take)
    film.shots[1].take_keys.push(take.key)
    const edit = {key:'old-cut',fps,items:[{take_key:take.key,timeline_in_frame:0,source_in_frame:1,source_out_frame:50,
      media_ref:{file_id:take.file_id,content_ref:file.content_ref,basis_revision_id:id(2)}}]}
    Object.assign(film,{edits:[edit]})
    const view = await ui.mount('components/creative/CreativeCutPlayer.vue',{
      reader:{...reader,media:async()=> 'blob:sample'},
      ...(replay ? {editKey:edit.key} : {file:take.file_id}),
    })
    try {
      assert.match(view.html(), /第 1 镜 · 素材 2/)
      assert.ok(!view.html().includes(take.key))
    } finally {
      view.unmount()
    }
  })
}
