import test from 'node:test'
import assert from 'node:assert/strict'
import { matchingAssets, projectAssets } from '../src/platform/workbench-assets.ts'
import { workObjects } from '../src/platform/workbench.ts'
import { renderer } from './vue-render.ts'

const id = (n) => '01900000-0000-7000-8000-' + String(n).padStart(12, '0')
const file = (n, path = 'same.jpg') => ({
  file_id: id(n),
  path,
  role: 'reference',
  content_ref: { store_id: id(90), artifact_id: id(91), version_id: id(92) },
})
function manifest(category, files) {
  return {
    project_id: id(1),
    revision_id: id(2),
    head_revision_id: id(2),
    can_write: true,
    manifest: { category, files, domain_documents: [], name: '测试资产' },
  }
}
const field = (value, n = 77) => ({ value, version: id(n), human: true })
const selected = (n, v = 92) => ({ ...field(id(n)), file_version: id(v) })
const find = (rows, n) => rows.find((r) => r.file?.file_id === id(n))
const assets = (project, board = {}, content = null) =>
  projectAssets(project, content, board, workObjects(content, board, '画面'))

test('file and version must both match even if a shot was relinked to the same artifact', () => {
  const project = manifest('image', [file(3, 'a/same.jpg'), file(4, 'b/same.jpg')])
  const rows = assets(project, {
    main: { reference: selected(3), candidate: selected(4, 93), selected: { ...selected(4), human: false } },
    'draft/a': { selected: selected(3) },
  })
  assert.equal(rows.length, 2)
  assert.deepEqual(
    find(rows, 3).uses.map((u) => u.object),
    ['main', 'draft/a'],
  )
  assert.equal(find(rows, 4).uses.length, 0)
  assert.notEqual(rows[0].key, rows[1].key)
})

test('a costume version links to only its fixed episode and shot, never every appearance', () => {
  const still = file(3)
  const other = file(4)
  const episodes = ['E1', 'E2'].map((e) => ({
    key: e,
    title: e,
    scenes: [
      {
        key: 'S1',
        title: '码头',
        shots: [
          {
            key: 'SH003',
            title: '接绳',
            reference_file_ids: [],
            result_file_ids: [],
            versions: [],
            selected_versions: [],
          },
        ],
      },
    ],
  }))
  const role = {
    key: 'costume',
    kind: 'wardrobe',
    name: '雨衣',
    file_ids: [],
    reference_file_ids: [],
    selected_versions: [],
    versions: [
      { key: 'v1', label: '雨中', file_refs: [still] },
      {
        key: 'v2',
        label: '雨后',
        file_refs: [{ ...other, content_ref: { ...other.content_ref, artifact_id: id(21) } }],
      },
    ],
  }
  const usages = episodes.map((e, i) => ({
    global_key: role.key,
    version_key: i === 1 ? 'v1' : null,
    target: { episode_key: e.key, scene_key: 'S1', shot_key: 'SH003' },
  }))
  const drama = { globals: [role], usages, episodes, deliverables: [] }
  const rows = assets(manifest('ai_short_drama', [still, other]), {}, { ai_short_drama: drama })
  assert.deepEqual(
    find(rows, 3).uses.map((u) => u.position),
    [
      { material: 'costume', version: 'v1' },
      { episode: 'E2', scene: 'S1', shot: 'SH003' },
    ],
  )
  assert.equal(find(rows, 4).uses.length, 0)
})

test('originals, distinct edit positions and delivery packages retain separate destinations', () => {
  const content = {
    creative_video: {
      shots: [{ key: 'SH003', storyboard_file_id: null }],
      takes: [{ key: 'takeB', shot_key: 'SH003', file_id: id(3) }],
      edits: ['wide', 'vertical'].map((key, i) => ({
        key,
        items: [{ take_key: 'takeB', timeline_in_frame: 24 + i }],
      })),
      delivery_variants: [{ key: 'v', width: 1080, height: 1920, channel: '竖版' }],
      packages: [{ key: 'export', variant_key: 'v', edit_key: 'vertical', media_file_id: id(4) }],
    },
  }
  const rows = assets(manifest('creative_video', [file(3, 'take.mp4'), file(4, 'final.mp4')]), {}, content)
  assert.deepEqual(
    find(rows, 3).uses.map((u) => u.position),
    [{ shot: 'SH003' }, { edit: 'wide' }, { edit: 'vertical' }],
  )
  assert.match(find(rows, 3).uses[2].label, /25 帧/)
  assert.deepEqual(find(rows, 4).uses[0].position, { variant: 'v', package: 'export' })
  assert.match(find(rows, 4).uses[0].label, /1080 × 1920/)
})

test('script assets filter on saved drafts, only an exact confirmed text is a final', async (t) => {
  const previous = globalThis.document
  globalThis.document = { activeElement: null }
  t.after(() => {
    if (previous) globalThis.document = previous
    else delete globalThis.document
  })
  const project = manifest('script', [])
  const rows = assets(project, {
    main: {
      title: field('改编稿'),
      prompt: field('原文没有更动'),
      final: field(id(77)),
      idea: field('新的切入点'),
    },
    'draft/2': { title: field('候选稿'), prompt: field('另一种结尾', 78), final: field(id(77)) },
  })
  assert.equal(rows.length, 3)
  assert.deepEqual(
    rows.map((r) => r.title),
    ['改编稿 · 定稿', '改编稿 · 故事起点', '候选稿 · 正文'],
  )
  const view = await renderer({ read: async () => ({ items: [] }) }).mount('components/WorkbenchAssets.vue', {
    reader: { project },
    rows,
    link: (tab) => '/' + tab,
    focus: 'main',
    referenceFiles: [],
  })
  t.after(() => view.unmount())
  await view.fill('asset-search', '候选稿')
  assert.match(view.html(), /另一种结尾/)
  assert.doesNotMatch(view.html(), /原文没有更动/)
  await view.fill('asset-search', '不存在')
  assert.match(view.html(), /没有匹配的资产/)
  assert.doesNotMatch(view.html(), /另一种结尾|原文没有更动/)
})

test('one master can feed multiple MVs, a newer master never inherits those links', async (t) => {
  const old = file(3, 'mix.wav'),
    fresh = { ...file(4, 'new.wav'), content_ref: { ...old.content_ref, version_id: id(93) } }
  const project = manifest('music', [old, fresh])
  const previous = {
    ...project,
    revision_id: id(5),
    manifest: {
      ...project.manifest,
      files: [old],
      extensions: { 'studio.workbench': { main: { selected: selected(3) } } },
    },
  }
  const items = [6, 7].map((n) => ({
    project_id: id(n),
    head_revision_id: id(8),
    category: 'creative_video',
    production_format: 'mv',
    name: '已关联' + n,
    music_uses: [],
    source_work: { project_id: id(1), revision_id: id(5), object: 'main' },
  }))
  let reads = 0
  const ui = renderer({
    read: async (tool, args) => {
      if (tool === 'project.list') {
        assert.equal(args.include_music_uses_of, project.project_id)
        return { items: args.category === 'creative_video' ? items : [] }
      }
      assert.equal(tool, 'project.open')
      assert.equal(args.revision_id, id(5))
      reads++
      return previous
    },
  })
  const rows = assets(project, { main: { selected: selected(4, 93) } })
  const props = {
    reader: { project },
    rows,
    link: (tab) => '/' + tab,
    focus: 'main',
    previous: { key: rows[0].key },
    referenceFiles: [],
  }
  const view = await ui.mount('components/WorkbenchAssets.vue', props)
  t.after(() => view.unmount())
  assert.match(view.html(), /已关联6/)
  assert.match(view.html(), /已关联7/)
  assert.equal(reads, 1)
  await view.click('asset-' + rows[1].key)
  assert.doesNotMatch(view.html().split('<article').at(-1), /已关联/)
  assert.equal(reads, 1)
  const denied = await renderer({
    read: async (tool, args) => {
      if (tool === 'project.list') {
        assert.equal(args.include_music_uses_of, project.project_id)
        return { items: args.category === 'creative_video' ? items : [] }
      }
      throw Error()
    },
  }).mount('components/WorkbenchAssets.vue', props)
  t.after(() => denied.unmount())
  assert.match(denied.html(), /暂时无法核对关联作品/)
  assert.doesNotMatch(denied.html(), /已关联/)
})

test('only the entry is the project description and generated filenames never replace a readable label', () => {
  const entry = { ...file(7, 'entry.md'), role: 'review' }
  const review = { ...file(8, 'review.md'), role: 'review' }
  const project = manifest('music', [
    entry,
    review,
    file(3, 'workbench/reference/' + id(92) + '.wav'),
    file(4, 'mix.wav'),
  ])
  project.manifest.entry_document_id = entry.file_id
  const rows = assets(project, {
    main: { title: field('归航'), reference: selected(3), selected: selected(3) },
  })
  assert.equal(find(rows, 7).source, '项目说明')
  assert.equal(find(rows, 8).source, '审核记录')
  assert.equal(find(rows, 3).title, '归航 · 当前选用 · WAV · 000092')
  assert.equal(find(rows, 4).title, 'mix.wav')
  assert.equal(find(rows, 3).file.path, project.manifest.files[2].path)
})

test('a batch shares only identical outline text, each link keeps the draft and version', () => {
  const drafts = Object.fromEntries(
    Array.from({ length: 20 }, (_, n) => [
      'draft/' + n,
      { title: field('第' + n + '稿'), outline: field('末班船', n + 1) },
    ]),
  )
  drafts['draft/6'].notes = field('改结尾')
  drafts['draft/9'].outline = field('末班船已开', 21)
  const rows = assets(manifest('script', []), drafts)
  assert.equal(rows.length, 3)
  const outline = rows.find((r) => r.text === '末班船')
  assert.equal(outline.uses.length, 19)
  assert.equal(outline.uses.find((u) => u.object === 'draft/6').textVersion, id(7))
  assert.equal(rows.find((r) => r.text === '改结尾').title, '第6稿 · 修改说明')
  assert.equal(rows.find((r) => r.text === '末班船已开').uses[0].object, 'draft/9')
})

function episodeAssets(path = 'board/same.png') {
  const still = file(3, path)
  const prompt = { ...file(4, 'notes/same.txt'), role: 'prompt' }
  const change = { ...file(5, 'change.txt'), role: 'document' }
  const other = { ...file(6, 'other/same.txt'), role: 'prompt' }
  const project = manifest('ai_short_drama', [still, prompt, change, other, file(7, 'edit.xml')])
  const episodes = ['接绳', '灭灯'].map((title, i) => ({
    key: 'E' + (i + 1),
    title: i ? '第二集' : '第一集',
    edit_file_id: i ? id(7) : null,
    scenes: [{
      key: 'S1', title: '甲板',
      shots: [{
        key: 'SH003', title, reference_file_ids: [], result_file_ids: [], selected_versions: [],
        versions: [{
          key: 'v2', label: '分镜第二版', file_refs: [still], purpose: 'storyboard',
          generation_record_file_ids: [prompt.file_id, id(99)],
          change_record_file_id: i ? change.file_id : null,
        }],
      }],
    }],
  }))
  const drama = { globals: [], usages: [], episodes, deliverables: [] }
  return { project, content: { ai_short_drama: drama }, rows: assets(project, {}, { ai_short_drama: drama }) }
}

test('a shared production record stays on its exact versions without adding missing or same-name files', () => {
  const { rows } = episodeAssets()
  assert.equal(rows.length, 5)
  assert.equal(find(rows, 4).source, '提示词')
  assert.deepEqual(find(rows, 4).uses.map(u => u.position), ['E1', 'E2'].map(episode => ({
    episode, scene:'S1', shot:'SH003', version:'v2',
  })))
  assert.equal(find(rows, 6).uses.length, 0)
  assert.equal(find(rows, 5).uses.length, 1)
  assert.equal(find(rows, 5).uses[0].position.episode, 'E2')
  assert.deepEqual(find(rows, 7).uses[0].position, {view:'editing',episode:'E2'})
})

test('the asset search pairs file purpose and title with one location, never two unrelated shots', async t => {
  const previous = globalThis.document
  globalThis.document = Object.assign(new EventTarget(), { activeElement: null })
  let view
  t.after(() => {
    view?.unmount()
    if (previous) globalThis.document = previous
    else delete globalThis.document
  })
  const { project, rows } = episodeAssets()
  view = await renderer({read:async()=>({items:[]})}).mount('components/WorkbenchAssets.vue', {
    reader: { project }, rows, focus:'main', referenceFiles:[],
    link:(tab,p)=>'/' + [tab,p?.episode,p?.scene,p?.shot,p?.version].filter(Boolean).join('/'),
  })
  await view.fill('asset-search','  接绳  提示词　分镜第二版  ')
  assert.match(view.html(),/notes\/same.txt/)
  assert.doesNotMatch(view.html(),/other\/same.txt|same.png/)
  assert.match(view.html(),/production\/E1\/S1\/SH003\/v2/)
  assert.match(view.html(),/production\/E2\/S1\/SH003\/v2/)
  await view.fill('asset-search','提示词 第一集 灭灯')
  assert.match(view.html(),/没有匹配的资产/)
  await view.fill('asset-search','提示词 e2 sh003')
  assert.match(view.html(),/notes\/same.txt/)
})

test('generated image titles cannot supply an episode for a different shot', () => {
  const { rows } = episodeAssets('workbench/reference/' + id(3) + '.webp')
  assert.match(find(rows, 3).title, /第一集/)
  assert.equal(matchingAssets(rows, '第一集 灭灯', '图片').length, 0)
  assert.equal(matchingAssets(rows, '第二集 灭灯 WEBP', '图片').length, 1)
})

test('identical text is searchable by each draft’s own version only', () => {
  const rows = assets(manifest('script', []), {
    'draft/a': { title: field('初稿'), outline: field('末班船', 51) },
    'draft/b': { title: field('改稿'), outline: field('末班船', 52) },
  })
  assert.equal(matchingAssets(rows, '改稿 ' + id(51)).length, 0)
  assert.equal(matchingAssets(rows, '改稿 ' + id(52)).length, 1)
  assert.equal(matchingAssets(rows, '末班船 ' + id(51)).length, 1)
})

test('file search uses one production position, with independent type and path filters', async () => {
  const { project, content } = episodeAssets()
  const render = renderer()
  const list = (term: string, type = 'document') => render.render(
    'components/ProjectShared.vue', { reader: { project, content }, tab: 'files' },
    '/ai_short_drama/' + project.project_id + '/files?q=' + encodeURIComponent(term) + '&fileType=' + type,
  )
  const result = await list('第二集　灭灯 提示词 notes/ 分镜第二版')
  assert.match(result, /notes\/same.txt/)
  assert.doesNotMatch(result, /other\/same.txt/)
  assert.match(await list('第一集 灭灯'), /0 \/ 0/)
  assert.match(await list('E2 SH003 分镜第二版', 'image'), /board\/same.png/)
  assert.match(await list('E2 SH003 分镜第二版', 'video'), /0 \/ 0/)
})

test('legacy projects retain file search when workbench data cannot be used', async () => {
  const project = manifest('video', [file(3, 'archive/still.webp'), file(4, 'archive/old.mov')])
  project.manifest.extensions = { 'studio.workbench': ['obsolete'] }
  const html = await renderer().render(
    'components/ProjectShared.vue', { reader: { project, content: null }, tab: 'files' },
    '/projects?find=' + encodeURIComponent('ARCHIVE 参考资料 still'),
  )
  assert.match(html, /archive\/still.webp/)
  assert.doesNotMatch(html, /old.mov/)
})

test('scoped pages share one music read and keep exact episode, edit and export destinations', async t => {
  const document = globalThis.document
  globalThis.document = { activeElement: null, addEventListener() {}, removeEventListener() {} }
  t.after(() => {
    if (document) globalThis.document = document
    else delete globalThis.document
  })
  const audio = file(3, 'old.wav')
  const project = manifest('music', [audio, file(4, 'new.wav')])
  const previous = manifest('music', [audio])
  previous.revision_id = id(5)
  previous.manifest.extensions = { 'studio.workbench': { main: { selected: selected(3) } } }
  const basis = { revision_id: id(5), file_id: id(3), content_ref: audio.content_ref }
  const video = {
    project_id: id(6), head_revision_id: id(16), category: 'creative_video', name: '旧混音',
    music_uses: [
      { ...basis, kind: 'edit', key: 'e1', number: 1 },
      { ...basis, kind: 'package', variant_key: 'v1', key: 'p1', state: 'candidate', number: 1 },
      { ...basis, kind: 'package', variant_key: 'v1', key: 'p2', state: 'delivered', number: 2 },
      { ...basis, kind: 'edit', key: 'e3', number: 3, content_ref: { ...basis.content_ref, store_id: id(30) } },
    ],
  }
  const drama = {
    project_id: id(7), head_revision_id: id(17), category: 'ai_short_drama', name: '归航',
    music_uses: [{ kind: 'score', revision_id: id(5), key: 'ending', song_key: 'main', name: '片尾', episodes: ['第三集'] }],
  }
  let reads = 0, lists = 0
  const ui = renderer({ read: async (tool, args) => {
    if (tool === 'project.list') {
      lists++
      assert.equal(args.include_music_uses_of, id(1))
      if (args.category === 'creative_video') return { items: [video] }
      return args.cursor === id(9) ? { items: [drama] } : { items: [], next_cursor: id(9) }
    }
    assert.equal(tool, 'project.open')
    assert.equal(args.project_id, id(1))
    assert.equal(args.revision_id, id(5))
    reads++
    return previous
  } })
  const rows = assets(project)
  const view = await ui.mount('components/WorkbenchAssets.vue', {
    reader: { project }, rows, link: tab => '/' + tab, focus: 'main', referenceFiles: [],
  })
  t.after(() => view.unmount())
  assert.match(view.html(), /归航 · 第三集 · 片尾/)
  assert.match(view.html(), /materials\/music\/ending/)
  assert.match(view.html(), /剪辑方案 1/)
  assert.match(view.html(), /导出 1 · 候选/)
  assert.match(view.html(), /导出 2 · 已交付/)
  assert.match(view.html(), /variant=v1.*package=p2/)
  assert.doesNotMatch(view.html(), /剪辑方案 3/)
  assert.match(view.html(), /部分关联作品暂时无法核对/)
  await view.click('asset-' + rows[1].key)
  await view.fill('asset-search', '归航 片尾')
  assert.match(view.html(), /旧混音/)
  assert.doesNotMatch(view.html(), /new.wav/)
  await view.fill('asset-search', '旧混音 片尾')
  assert.doesNotMatch(view.html(), /old.wav/)
  assert.equal(reads, 1)
  assert.equal(lists, 3)
})

test('Chinese ordinal queries use the stable shot number per episode, including repeated shots in different scenes',()=>{
  const {project,content}=episodeAssets()
  const ep=content.ai_short_drama.episodes[0]
  ep.title='渡口'
  const second=structuredClone(ep.scenes[0])
  second.key='E01-S02'
  second.shots[0].title='归港'
  second.shots[0].versions[0].generation_record_file_ids=[id(6)]
  ep.scenes.push(second)
  const rows=assets(project,{},content)
  const search=(q:string)=>matchingAssets(rows,q,'文件').map(r=>r.file.file_id)
  assert.deepEqual(search('第一集 第三镜 提示词'),[id(4),id(6)])
  assert.deepEqual(search('第01集第二场第3镜 提示词'),[id(6)])
  assert.deepEqual(search('第 1 集 第一场 第三镜 接绳 提示词'),[id(4)])
  assert.deepEqual(search('第一集 第二场 接绳 提示词'),[])
  assert.deepEqual(search('第一集 第十三镜'),[])
  assert.deepEqual(search('第十一集 第三镜'),[])
})

test('asset search binds the character name to a single version state even when labels are generic',()=>{
  const {project,content}=episodeAssets()
  const portrait=(n:number,state_key:string)=>({state_key,key:'v'+n,label:'定妆',file_refs:[file(n)]})
  content.ai_short_drama.globals.push({kind:'character',key:'hero',name:'船工',file_ids:[],reference_file_ids:[],
    states:[{key:'early',name:'青年 · 渡口'},{key:'late',name:'晚年 · 归乡'}],
    versions:[portrait(3,'early'),portrait(6,'late')],selected_versions:[]})
  const rows=assets(project,{},content)
  const search=(q:string)=>matchingAssets(rows,q).map(r=>r.file.file_id)
  assert.deepEqual(search('青年船工'),[id(3)])
  assert.deepEqual(search('船工 晚年'),[id(6)])
  assert.deepEqual(search('晚年 青年船工'),[])
})

test('the song desk resolves only the audible version on demand and ignores a delayed previous lookup', async t => {
  const windowBefore = globalThis.window
  globalThis.window = { localStorage: { getItem: () => null } }
  t.after(() => { globalThis.window = windowBefore })
  const old = file(3, 'mix.wav')
  const fresh = { ...file(4, 'mix.wav'), content_ref: { ...old.content_ref, version_id: id(93) } }
  const project = manifest('music', [old, fresh])
  project.manifest.extensions = {
    'studio.production_format': 'song',
    'studio.workbench': { main: { title: field('归航'), selected: selected(4, 93) } },
  }
  const previous = manifest('music', [old])
  previous.revision_id = id(5)
  previous.manifest.extensions = { 'studio.workbench': { main: { selected: selected(3) } } }
  const mv = {
    project_id: id(7), category: 'creative_video', name: '舞台版', head_revision_id: id(8),
    production_format: 'mv', source_work: { project_id: id(1), revision_id: id(5), object: 'main' },
    music_uses: [],
  }
  const drama = {
    project_id: id(9), category: 'ai_short_drama', name: '晨光', head_revision_id: id(10),
    music_uses: [{ kind: 'score', revision_id: id(2), key: 'outro', song_key: 'main', name: '片尾', episodes: ['第三集'] }],
  }
  const pending = Promise.withResolvers()
  let scoped = 0, delay = false
  const ui = renderer({ capability: async () => [], read: async (tool, args) => {
    if (tool === 'project.open') {
      assert.equal(args.revision_id, id(5))
      return delay ? pending.promise : previous
    }
    assert.equal(tool, 'project.list')
    if (!args.include_music_uses_of) return { items: [mv] }
    assert.equal(args.include_music_uses_of, id(1))
    scoped++
    return { items: args.category === 'creative_video' ? [mv] : [drama] }
  } })
  const reader = { project, content: null, media: async () => 'blob:audio' }
  const view = await ui.mount('components/ProjectWorkbench.vue',
    { reader, page: 'desk', focus: 'main', link: () => '/projects' }, '/projects', { routerView: true })
  t.after(() => view.unmount())
  const usage = () => view.html().split('data-testid="music-usage"')[1].split('</details>')[0]
  assert.equal(scoped, 0)
  await view.toggle('music-usage', true)
  assert.equal(scoped, 2)
  assert.match(usage(), /归航 · 当前选用/)
  assert.match(usage(), /晨光 · 第三集 · 片尾/)
  assert.doesNotMatch(usage(), /舞台版/)
  delay = true
  await view.fill('preview-version', old.file_id)
  assert.doesNotMatch(usage(), /第三集/)
  delay = false
  await view.fill('preview-version', '')
  pending.resolve(previous)
  await view.settle()
  assert.doesNotMatch(usage(), /舞台版/)
  await view.fill('preview-version', old.file_id)
  assert.match(usage(), /MV · 舞台版/)
  assert.doesNotMatch(usage(), /第三集/)
  await view.toggle('music-usage', false)
  assert.doesNotMatch(usage(), /舞台版/)
  const count = scoped
  await view.fill('preview-version', '')
  assert.equal(scoped, count)
})
