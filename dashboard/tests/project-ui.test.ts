import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { parseProjectContent } from '../src/platform/project-content.ts'
import { renderer } from './vue-render.ts'

const id = (n: number) => `01900000-0000-7000-8000-${String(n).padStart(12, '0')}`
export function videoReader(empty = false) {
  return { projectID: id(1), project: { project_id: id(1), revision_id: id(2), can_write: true, manifest: { name: '短视频页面测试' } }, content: { overview: '人物舞蹈与换装', video: {
    output_file_id: null, duration_seconds: 15, aspect: '9:16',
    storyboards: empty ? [] : [{ key: 'a', title: '第一段', overview: '动作说明', duration_seconds: 5, fields: [], reference_file_ids: [], result_file_ids: [], file_ids: [], prompt: '保持人物一致', image_file_id: null }],
    cast: empty ? [] : [{ key: 'hero', name: '主角甲', role: 'lead', project_id: id(3), revision_id: id(4), portrait_file_id: null }, { key: 'partner', name: '配角乙', role: 'support', project_id: null, revision_id: null, portrait_file_id: null }],
  } } }
}
export function dramaReader() {
  const frontend = resolve(dirname(fileURLToPath(import.meta.url)), '..')
  const design = process.env.VERDANTFLARE_DESIGN_ROOT || resolve(frontend, '../..')
  const raw = JSON.parse(readFileSync(resolve(design, 'docs/design/contracts/drafts/examples/ai-short-drama-globals.json'), 'utf8'))
  const project = { project_id: id(1), revision_id: id(2), head_revision_id: id(3), manifest: { name: '短剧页面测试', category: 'ai_short_drama', files: [10, 11, 12].map(n => ({ file_id: id(n), path: `files/${n}.md`, content_ref: { store_id: id(100), artifact_id: id(n + 20), version_id: id(n + 21) } })), domain_documents: [], asset_refs: [], run_refs: [] } }
  const content = parseProjectContent(JSON.stringify(raw), project)
  return { projectID: project.project_id, project, content, download: async () => ({ version: { mime: 'text/markdown' } }), document: async () => ({ text: '固定资料', mime: 'text/markdown' }) }
}

test('video overview and standalone detail render the approved hierarchy with honest missing media', async () => {
  const render = renderer(), reader = videoReader()
  const overview = await render.render('components/video/ShortVideoProject.vue', { reader, tab: 'storyboards' })
  assert(overview.indexOf('成片预览') < overview.indexOf('short-video-boards'))
  assert.match(overview, /<ol[^>]*short-video-board-grid/)
  assert.match(overview, /item=a/)
  assert.match(overview, /01/); assert.match(overview, /5 秒/); assert.match(overview, /未添加视频/)
  const detail = await render.render('components/video/ShortVideoProject.vue', { reader, tab: 'storyboards' }, '/projects?item=a')
  assert(detail.indexOf('概述') < detail.indexOf('参考图'))
  assert(detail.indexOf('参考图') < detail.indexOf('提示词'))
  assert(detail.indexOf('提示词') < detail.indexOf('结果视频'))
  assert.doesNotMatch(detail, /<details[^>]*\bopen\b|business-tabs/)
  assert.match(detail, /<dt[^>]*>时长<\/dt>/)
  assert.match(detail, /工艺咨询/)
  assert.match(detail, /复制提问上下文/)
  assert.match(detail, /本镜意见/)
  assert.match(await render.render('components/video/ShortVideoProject.vue', { reader, tab: 'storyboards' }, '/projects?item=missing'), /没有这项故事板/)
})

test('video cast separates lead and supporting roles and pins character navigation', async () => {
  const render = renderer(), reader = videoReader()
  const html = await render.render('components/video/ShortVideoProject.vue', { reader, tab: 'cast' }, '/projects?category=video&q=summer')
  assert(html.indexOf('主角甲') < html.indexOf('配角乙'))
  assert.match(html, /本片角色：主角/); assert.match(html, /本片角色：配角/)
  assert(html.includes('item=hero')); assert(html.includes('q=summer'))
  const detail = await render.render('components/video/ShortVideoProject.vue', { reader, tab: 'cast' }, '/projects?category=video&q=summer&item=hero')
  for (const value of [id(3), id(4), `from=${id(1)}`, `fromRevision=${id(2)}`, 'q=summer']) assert(detail.includes(value))
  assert.match(detail, /打开来源角色固定版本/)
  const local = await render.render('components/video/ShortVideoProject.vue', { reader, tab: 'cast' }, '/projects?item=partner')
  assert.match(local, /尚未关联来源角色项目/)
  const empty = await render.render('components/video/ShortVideoProject.vue', { reader: videoReader(true), tab: 'cast' })
  assert.match(empty, /未添加主角/); assert.match(empty, /未添加配角/)
})

test('drama missing deep links stay recoverable and material detail returns to its own category', async () => {
  const render = renderer(), reader = dramaReader()
  const missing = await render.render('components/drama/ShortDramaProject.vue', { reader, tab: 'materials' }, '/projects?material=missing&state=missing')
  assert.match(missing, /当前修订没有这项资料/)
  const prop = reader.content.ai_short_drama!.globals.find(g => g.kind === 'prop')!
  const detail = await render.render('components/drama/ShortDramaProject.vue', { reader, tab: 'materials' }, `/projects?material=${prop.key}&kind=character&find=ring&status=ready`)
  assert.doesNotMatch(detail, /返回/)
  assert.match(detail, /面包屑/)
  assert.match(detail, new RegExp('/ai_short_drama/' + id(1) + '/materials/prop'))
  assert.match(detail, /入库到数字世界/)
})

test('drama character identity shows linked looks and preserves source-version ownership', async () => {
  const render = renderer(), reader = dramaReader(), drama = reader.content.ai_short_drama!
  const character = drama.globals.find(g => g.kind === 'character')!, look = drama.globals.find(g => g.kind === 'wardrobe')!
  look.input_global_keys = [character.key]
  const before = JSON.stringify(reader.content)
  const html = await render.render('components/drama/ShortDramaProject.vue', { reader, tab: 'materials' }, `/projects?material=${character.key}`)
  assert.match(html, /剧情造型与状态/); assert(html.includes(look.name)); assert(html.includes(`/materials/wardrobe/${look.key}`)); assert.doesNotMatch(html, /returnMaterial=/)
  const list = await render.render('components/drama/ShortDramaProject.vue', { reader, tab: 'materials' }, '/projects?kind=character')
  assert.match(list, /此历史版本尚未登记制作素材/)
  assert.equal(JSON.stringify(reader.content), before)
})

test('authored Markdown tables render as readable labels and values, with escaped markup', async () => {
  const html = await renderer().render('components/drama/DramaProse.vue', { text: '| 场景 | 灯光 |\n| --- | --- |\n| 船舱 | <script>unsafe</script> |\n\n| 单独内容 | 必须保留 |' })
  assert.match(html, /场景：/); assert.match(html, /灯光：/); assert.match(html, /单独内容/)
  assert.match(html, /&lt;script&gt;/); assert.doesNotMatch(html, /<script>|---/)
})

test('material version comparison excludes a different output purpose without changing selection', async () => {
  const reader = dramaReader()
  const version = (key: string, label: string, purpose: string) => ({ key, label, state_key: 'night', purpose: 'image', segment_key: null, basis_revision_id: id(2), parent_version_key: null, change_note: '版本说明', file_refs: [{ file_id: id(10), purpose, content_ref: reader.project.manifest.files[0].content_ref }], generation_record_file_ids: [], review: { state: 'unreviewed', record_file_id: null } })
  const versions = [version('v1', '图片第一稿', 'image'), version('engine', '工程稿', 'project'), version('v2', '图片第二稿', 'image')]
  const selections = [{ purpose: 'image', version_key: 'v1', state_key: 'night' }]
  const render = renderer()
  const html = await render.render('components/drama/DramaVersions.vue', { reader, versions, selections, materialMode: true }, '/projects?version=v2&compare=engine')
  assert.doesNotMatch(html, /与同用途版本比较/)
  assert.match(html, /剧情状态/); assert.match(html, /未选用候选/)
  assert.match(html, /thumb-grid/); assert.match(html, /drama-file tile/)
  assert.match(render.css(), /minmax\(340px, 1fr\)/)
  assert.equal(selections[0].version_key, 'v1')
})

test('all drama business pages render and scene, lighting and package deep links reject missing identities', async () => {
  const render = renderer(), reader = dramaReader(), drama = reader.content.ai_short_drama!
  for (const tab of ['script', 'character', 'wardrobe', 'prop', 'location', 'continuity', 'sound', 'music', 'production', 'delivery']) {
    const html = await render.render('components/drama/ShortDramaProject.vue', { reader, tab }, `/projects?tab=${tab}`)
    assert.match(html, /workspace-body/, tab)
    assert.doesNotMatch(html, /<nav[^>]*category-rail/, 'business must use the common project menus')
    if (tab === 'character') {
      assert.match(html, /material-grid/)
      assert.match(html, /kind-character/)
      assert.match(render.css(), /minmax\(220px,1fr\)/)
      assert.match(render.css(), /aspect-ratio:3\/4/)
    }
  }
  const location = drama.globals.find(g => g.kind === 'location')!
  assert(location)
  location.reference_file_ids = [id(10)]
  const references = await render.render('components/drama/ShortDramaProject.vue', { reader, tab: 'location' }, `/projects?material=${location.key}`)
  assert.match(references, /本素材参考资料/); assert.match(references, /thumb-grid/); assert.match(references, /drama-file tile/)
  location.states = [{ key: 'night', name: '夜晚', definition_refs: [], marks: [] }]
  const state = location.states[0]
  const locationStateDetail = await render.render('components/drama/ShortDramaProject.vue', { reader, tab: 'materials' }, `/projects?material=${location.key}&state=${state.key}`)
  assert.doesNotMatch(locationStateDetail, /查看环境与灯光/)
  const lighting = `/projects?tab=location&material=${location.key}&lighting=${state.key}`
  const valid = await render.render('components/drama/ShortDramaProject.vue', { reader, tab: 'location' }, lighting)
  assert(valid.includes(state.name)); assert.match(valid, /环境与灯光/)
  const invalid = await render.render('components/drama/ShortDramaProject.vue', { reader, tab: 'location' }, `/projects?material=${location.key}&lighting=missing&state=${state.key}`)
  assert.match(invalid, /没有此场景状态/); assert.doesNotMatch(invalid, /场景状态依据/)
  const version = await render.render('components/drama/ShortDramaProject.vue', { reader, tab: 'location' }, lighting + '&version=missing')
  assert.match(version, /没有指定的制作版本/)
  const deliverable = drama.deliverables[0]
  assert(deliverable)
  const delivery = await render.render('components/drama/ShortDramaProject.vue', { reader, tab: 'delivery' }, `/projects?deliverable=${deliverable.key}&package=${deliverable.key}`)
  assert.match(delivery, /实际交付记录/)
  const wrongPackage = await render.render('components/drama/ShortDramaProject.vue', { reader, tab: 'delivery' }, `/projects?deliverable=${deliverable.key}&package=missing`)
  assert.match(wrongPackage, /没有此成果或交付包/); assert.doesNotMatch(wrongPackage, /实际交付记录/)
  const missingScene = await render.render('components/drama/ShortDramaProject.vue', { reader, tab: 'script' }, '/projects?scene=missing')
  assert.match(missingScene, /没有此剧本场次/)
})

test('common lists and object details use the fixed manifest and reject absent references', async () => {
  const render = renderer(), reader = dramaReader()
  reader.project.manifest.run_refs = [{ service_id: 'video', run_id: 'native-run' }] as never
  reader.project.manifest.asset_refs = [{ asset_id: id(50), asset_version_id: id(51), purpose: '角色身份' }] as never
  const files = await render.render('components/ProjectShared.vue', { reader, tab: 'files' }, '/projects?find=10&fileType=document')
  assert.match(files, /files\/10.md/); assert.doesNotMatch(files, /files\/11.md/)
  const missingFile = await render.render('components/ProjectShared.vue', { reader, tab: 'files' }, '/projects?file=missing')
  assert.match(missingFile, /文件不在当前项目修订/)
  const runs = await render.render('components/ProjectShared.vue', { reader, tab: 'runs' })
  assert.match(runs, /native-run/)
  const run = await render.render('components/ProjectShared.vue', { reader, tab: 'runs' }, '/projects?run=video:native-run')
  assert.match(run, /原生服务查询/)
  const reference = await render.render('components/ProjectShared.vue', { reader, tab: 'references' }, `/projects?reference=${id(50)}:${id(51)}:${encodeURIComponent('角色身份')}`)
  assert.match(reference, /角色身份/); assert(reference.includes(id(51)))
  const missingReference = await render.render('components/ProjectShared.vue', { reader, tab: 'references' }, '/projects?reference=missing')
  assert.match(missingReference, /资产引用不在当前修订/)
})

test('shot and deliverable versions have single-version details without version switching or comparison', async () => {
  const render = renderer(), reader = dramaReader(), drama = reader.content.ai_short_drama!
  const episode = drama.episodes[0], scene = episode.scenes[0], shot = scene.shots[0], delivery = drama.deliverables[0]
  const version = (key: string, label: string) => ({ key, label, basis_revision_id: id(2), parent_version_key: null, change_note: label + '修改', file_refs: [], generation_record_file_ids: [], review: { state: 'unreviewed' as const, record_file_id: null } })
  shot.versions = [version('v1', '整镜第一版'), version('v2', '整镜第二版')]
  delivery.versions = [version('v1', '成果第一版'), version('v2', '成果第二版')]
  const shotPath = `/projects?tab=production&episode=${episode.key}&scene=${scene.key}&shot=${shot.key}`
  const html = await render.render('components/drama/ShortDramaProject.vue', { reader, tab: 'production' }, shotPath + '&version=v2&compare=v1')
  assert.match(html, /镜头制作版本/); assert.match(html, /整镜第二版/)
  assert.doesNotMatch(html, /整镜第一版|<select|完整版本与修改历史/)
  const missing = await render.render('components/drama/ShortDramaProject.vue', { reader, tab: 'production' }, shotPath + '&version=missing')
  assert.match(missing, /没有此镜头制作版本/)
  const result = await render.render('components/drama/ShortDramaProject.vue', { reader, tab: 'delivery' }, `/projects?tab=delivery&deliverable=${delivery.key}&version=v2`)
  assert.match(result, /成果版本/); assert.match(result, /成果第二版/)
  assert.doesNotMatch(result, /成果第一版|<select|完整版本与修改历史/)
})

test('asset details show only usage mappings for the exact fixed asset version', async () => {
  const reader = dramaReader(), drama = reader.content.ai_short_drama!, material = drama.globals[0]
  material.asset_id = id(50); material.asset_version_id = id(51)
  reader.project.manifest.asset_refs = [{ asset_id: id(50), asset_version_id: id(51), purpose: '角色身份' }] as never
  drama.usages = [{ key: 'use', global_key: material.key, target: { episode_key: 'ep', scene_key: 'scene', shot_key: 'shot' }, description: '固定来源使用', state_key: null, version_key: null, segment: null }]
  const path = `/projects?reference=${id(50)}:${id(51)}:${encodeURIComponent('角色身份')}`
  const render = renderer(), html = await render.render('components/ProjectShared.vue', { reader, tab: 'references' }, path)
  for (const text of ['本项目使用位置', material.name, '固定来源使用', '许可与适配']) assert(html.includes(text))
  material.asset_version_id = id(52)
  const other = await render.render('components/ProjectShared.vue', { reader, tab: 'references' }, path)
  assert.match(other, /未登记业务对象与此资产版本/); assert.doesNotMatch(other, /固定来源使用/)
})

test('candidate details preserve review, fixed source and missing scope without substituting another revision', async () => {
  const reader = dramaReader(), owner = reader.content.ai_short_drama!.globals[0]
  owner.versions = [{ key: 'candidate_v1', label: '候选制作版本', basis_revision_id: id(2), parent_version_key: null, change_note: '制作说明', file_refs: [{ file_id: id(10), content_ref: reader.project.manifest.files[0].content_ref, purpose: 'project' }], generation_record_file_ids: [], review: { state: 'unreviewed', record_file_id: null } }]
  const candidate = { key: 'audit', name: '待审候选', source: { kind: 'global', key: owner.key }, description: '候选说明', publication_record_file_id: null, review: { state: 'unreviewed', record_file_id: null }, registration_request: null, registration_status: null }
  const original = JSON.stringify(reader)
  const render = renderer(), html = await render.render('components/ProjectCandidateDetail.vue', { reader, candidate }, '/projects?tab=references&candidate=audit')
  for (const text of ['待审候选', '候选说明', '尚未入库', '未审核', '候选制作版本', '尚未固定本次入库文件范围', '暂不存储']) assert(html.includes(text))
  assert.equal(JSON.stringify(reader), original)
  const archived = { ...candidate, registration_request: { source_project_id: id(1), source_revision_id: id(99), file_ids: [id(10)] } }
  const fixed = await render.render('components/ProjectCandidateDetail.vue', { reader, candidate: archived }, '/projects?tab=references&candidate=audit')
  assert(fixed.includes(id(99))); assert.match(fixed, /候选使用另一固定修订/)
  assert.doesNotMatch(fixed, /候选制作版本|files\/10.md/)
})

test('interaction physics tokens, honest audio placeholder, lightbox affine zoom and 4-column revision diff render cleanly', async () => {
  const render = renderer(), reader = dramaReader()
  reader.project.manifest.run_refs = [{ service_id: 'video', run_id: 'native-run' }] as never
  const runsHtml = await render.render('components/ProjectShared.vue', { reader, tab: 'runs' })
  assert.match(runsHtml, /MCP Token 即调用授权/)
  const css = render.css()
  for (const token of ['--vf-hairline-outer', '--vf-hairline-inner', '--vf-shadow-card', '--vf-shadow-card-hover', '--vf-ease-spring', '--vf-ease-out', '--vf-shimmer', 'tabular-nums']) {
    assert(css.includes(token), `expected ${token} in compiled CSS`)
  }
  const audioHtml = await render.render('components/ProjectMedia.vue', { reader, fileId: id(10), kind: 'audio', label: '人声干声' })
  assert.doesNotMatch(audioHtml, /data-gamma|waveform-bar|<audio/)
  assert.match(audioHtml, /播放音频/)
  const imageHtml = await render.render('components/ProjectMedia.vue', { reader, fileId: id(10), kind: 'image', label: '角色设定图' })
  assert.match(imageHtml, /zoom-stage/); assert.match(imageHtml, /zoom-readout/); assert.match(imageHtml, /1:1/)
  const mediaCalls: Array<[string, string]> = []
  const videoReader = { ...reader, media: async (fileId: string, kind: string) => { mediaCalls.push([fileId, kind]); return 'blob:video-preview' } }
  const videoThumb = await render.render('components/ProjectMedia.vue', { reader: videoReader, fileId: id(10), kind: 'video', label: '机位预演', thumbnail: true })
  assert.deepEqual(mediaCalls, [])
  assert.match(videoThumb, /播放视频/); assert.match(videoThumb, /video-dialog/); assert.match(videoThumb, /播放机位预演/)
  assert.doesNotMatch(videoThumb, /<video\b|autoplay/)
  const parent = structuredClone(reader.project)
  const current = structuredClone(reader.project)
  current.revision_id = id(3); current.parent_revision_id = parent.revision_id
  current.manifest.files[0].path = 'files/10-updated.md'
  const diffHtml = await render.render('components/ProjectRevisionDetail.vue', { revision: current, parent, historyBusy: false })
  assert.match(diffHtml, /diff-viewer/); assert.match(diffHtml, /diff-ln/); assert.match(diffHtml, /diff-sign/); assert.match(diffHtml, /diff-cell/)
})

test('full-film selector defaults to current with only one centered preview', async () => {
  const render = renderer(), reader: any = videoReader()
  reader.content.video.output_file_id = id(11)
  reader.content.video.outputs = [
    { key: 'v3', title: '第三版粗剪', overview: '带旁白', duration_seconds: 120, result_file_ids: [id(10)] },
    { key: 'v2', title: '第二版粗剪', overview: '舞台结尾', duration_seconds: 120, result_file_ids: [id(11)] },
  ]
  const html = await render.render('components/video/ShortVideoProject.vue', { reader, tab: 'storyboards' })
  for (const title of ['第三版粗剪', '第二版粗剪']) assert(html.indexOf(title) < html.indexOf('short-video-boards'))
  assert.match(html, /选择版本/); assert.match(html, /preview-stage/)
  assert.match(html, /当前版本/); assert.match(html, /舞台结尾/)
  assert.doesNotMatch(html, /带旁白/)
  assert.equal((html.match(/播放视频/g) || []).length, 1)
  reader.content.video.output_file_id = id(12)
  const unmatched = await render.render('components/video/ShortVideoProject.vue', { reader, tab: 'storyboards' })
  assert.equal((unmatched.match(/播放视频/g) || []).length, 1)
  assert.match(unmatched, /aria-label="当前版本"/)
  reader.content.video.output_file_id = null
  const first = await render.render('components/video/ShortVideoProject.vue', { reader, tab: 'storyboards' })
  assert.match(first, /带旁白/); assert.doesNotMatch(first, /舞台结尾/)
  assert.equal((first.match(/播放视频/g) || []).length, 1)
})

test('SSR renders image placeholders and auxiliary file entries without downloading previews or originals', async () => {
  const render = renderer(), base = dramaReader(), calls: string[] = []
  const reader = { ...base,
    file: (fileId: string) => ({ file_id: fileId, path: 'files/bath.png', content_ref: base.project.manifest.files[0].content_ref }),
    download: async () => { calls.push('download'); throw new Error('unexpected') },
    thumbnail: async () => { calls.push('thumbnail'); return 'blob:thumb' },
    media: async () => { calls.push('original'); return 'blob:original' },
  }
  const html = await render.render('components/drama/DramaFile.vue', { reader, fileId: id(10), label: '浴室一角', thumbnail: true })
  assert.deepEqual(calls, []); assert.doesNotMatch(html, /blob:thumb|blob:original/)
  reader.file = fileId => ({ file_id: fileId, path: 'files/scene.exr', content_ref: base.project.manifest.files[0].content_ref })
  const file = await render.render('components/drama/DramaFile.vue', { reader, fileId: id(10), label: '源工程', thumbnail: true })
  assert.deepEqual(calls, []); assert.match(file, /准备下载/)
})

test('drama production view renders 16:9 storyboard wall, 4-tier camera previs fallback, single-line 36px toolbar and scene filter', async () => {
  const render = renderer(), reader = dramaReader(), drama = reader.content.ai_short_drama!
  const ep = drama.episodes[0], sc1 = ep.scenes[0], sh1 = sc1.shots[0]
  sh1.duration_seconds = 5
  sh1.overview = '**画面：** 荧光灯管频闪点亮，俯拍整间废弃浴室。\n**动作：** 铁链拖地声回荡。'
  sh1.reference_file_ids = [id(10)]
  reader.project.manifest.files[0].path = 'previs/s01_c1.mp4'
  ep.scenes.push({
    key: 'scene02',
    title: '第二场 · 原始演员表演',
    overview: '第二场说明',
    definition_refs: [],
    shots: [{
      key: 'shot02',
      title: 'S09 C6',
      overview: '戈登抓起钢锯怒吼。',
      script_anchor: null,
      duration_seconds: 3,
      image_file_id: null,
      reference_file_ids: [],
      result_file_ids: [],
      selected_result_file_id: null,
      continuity_keys: [],
      run_ref: null,
      review: { state: 'unreviewed', record_file_id: null },
      definition_refs: [],
      generation_record_file_ids: [],
      segments: [],
      versions: [],
      selected_versions: [],
    }],
  })
  const mediaReader = {
    ...reader,
    file: (fileId: string) => reader.project.manifest.files.find(f => f.file_id === fileId)!,
    media: async () => 'blob:previs-video',
  }

  const wallHtml = await render.render('components/drama/ShortDramaProject.vue', { reader: mediaReader, tab: 'production' }, `/ai_short_drama/${id(1)}/production/shots`)
  assert.match(wallHtml, /shot-wall-grid/)
  assert.match(wallHtml, /shot-stage/)
  assert.match(wallHtml, /机位预演/)
  assert.match(wallHtml, /荧光灯管频闪点亮/)
  assert.match(wallHtml, /戈登抓起钢锯怒吼/)
  assert.match(wallHtml, /aria-label="分集"/)
  assert.match(wallHtml, /aria-label="场次筛选"/)
  assert.match(wallHtml, /aria-label="制作筛选"/)
  assert.match(wallHtml, /场景白模与灯光/)
  assert.doesNotMatch(wallHtml, /<h2>镜头制作<\/h2>/)
  assert.match(render.css(), /minmax\(280px, 1fr\)/)
  assert.match(render.css(), /aspect-ratio: 16 \/ 9/)

  // Scene filter path only renders the selected scene in the storyboard wall (while keeping scene options in the select)
  const sceneFiltered = await render.render('components/drama/ShortDramaProject.vue', { reader: mediaReader, tab: 'production' }, `/ai_short_drama/${id(1)}/production/shots/${ep.key}/${sc1.key}`)
  assert.match(sceneFiltered, /<h3[^>]*>雨夜船舱<\/h3>/)
  assert.doesNotMatch(sceneFiltered, /<h3[^>]*>第二场 · 原始演员表演<\/h3>|S09 C6/)

  // Status filter previs only shows shots with camera previs / whitebox
  const previsFiltered = await render.render('components/drama/ShortDramaProject.vue', { reader: mediaReader, tab: 'production' }, `/ai_short_drama/${id(1)}/production/shots?status=previs`)
  assert.match(previsFiltered, /铜戒特写/)
  assert.doesNotMatch(previsFiltered, /S09 C6/)

  // Location material list breadcrumb shows 场景 directly without 剧本 or 素材, and material cards do not pollute URL with ?version=
  const location = drama.globals.find(g => g.kind === 'location')!
  location.states = [{ key: 'lit_cold', name: '灯亮 · 冷绿荧光', definition_refs: [], marks: [] }]
  location.versions = [{
    key: 'whitebox_v5',
    label: 'V5 白模·灯亮',
    state_key: 'lit_cold',
    purpose: 'whitebox',
    segment_key: null,
    basis_revision_id: id(2),
    parent_version_key: null,
    change_note: '白模',
    file_refs: [{ file_id: id(10), purpose: 'preview', content_ref: reader.project.manifest.files[0].content_ref }],
    generation_record_file_ids: [],
    review: { state: 'approved', record_file_id: null },
  }]
  const locListHtml = await render.render('components/drama/ShortDramaProject.vue', { reader: mediaReader, tab: 'location' }, `/ai_short_drama/${id(1)}/materials/location`)
  assert.match(locListHtml, /<span aria-current="page"[^>]*>场景<\/span>/)
  assert.match(locListHtml, /href="\/ai_short_drama"[^>]*>短剧制作<\/a>/)
  assert.doesNotMatch(locListHtml, />剧本<\/a>|<span>\/<\/span><a[^>]*>素材<\/a>|version=whitebox_v5/)
})

test('location and setup details enforce single h1 ownership, 7-level setup breadcrumbs, single-state tab collapse, adaptive empty-set showcase and collapsed spec drawers', async () => {
  const render = renderer(), reader = dramaReader(), drama = reader.content.ai_short_drama!
  const location = drama.globals.find(g => g.kind === 'location')!
  assert(location)
  location.description = '聚贤庄前广场与正厅相连，青石地面配木构门楼，供群雄集会与比武调度。'

  const contentRef = reader.project.manifest.files[0].content_ref
  reader.project.manifest.files.push(
    { file_id: id(30), path: 'sets/juxianzhuang/set.json', content_ref: contentRef },
    { file_id: id(31), path: 'sets/juxianzhuang/scene.glb', content_ref: contentRef },
    { file_id: id(32), path: 'sets/juxianzhuang/preview.png', content_ref: contentRef },
    { file_id: id(33), path: 'docs/juxianzhuang-spec.md', content_ref: contentRef },
  )

  location.states = [{
    key: 'day_full',
    name: '白昼·完整片场',
    definition_refs: [{ file_id: id(33), content_ref: contentRef, anchor: 'spec' }],
    marks: [],
  }]
  location.setups = []
  location.versions = [{
    key: 'whitebox_v1',
    label: 'v1 完整片场白模',
    state_key: 'day_full',
    purpose: 'whitebox',
    segment_key: null,
    basis_revision_id: id(2),
    parent_version_key: null,
    change_note: '主轴院落白模',
    file_refs: [
      { file_id: id(30), purpose: 'project', content_ref: contentRef },
      { file_id: id(31), purpose: 'project', content_ref: contentRef },
      { file_id: id(32), purpose: 'preview', content_ref: contentRef },
    ],
    generation_record_file_ids: [],
    review: { state: 'unreviewed', record_file_id: null },
  }]
  location.selected_versions = [{ purpose: 'whitebox', state_key: 'day_full', version_key: 'whitebox_v1' }]

  const fullReader = {
    ...reader,
    file: (fileId: string) => reader.project.manifest.files.find(f => f.file_id === fileId),
    thumbnail: async () => 'blob:location-thumb',
    media: async () => 'blob:location-media',
  }

  // 1. Single-state + 0 setups on full ProjectBrowser hierarchy
  const emptySetHtml = await render.render(
    'pages/ProjectBrowser.vue',
    { testReader: fullReader as never },
    `/ai_short_drama/${id(1)}/materials/location/${location.key}/day_full`,
  )
  assert.equal((emptySetHtml.match(/<h1\b/g) || []).length, 1, 'must render strictly one h1 across ProjectBrowser + ShortDramaProject + DramaMaterialDetail')
  assert.match(emptySetHtml, new RegExp(`<h1[^>]*>\\s*${location.name}\\s*<\\/h1>`))
  assert.doesNotMatch(emptySetHtml, /data-testid="location-state-tabs"/, 'single state must auto-collapse state tabs')
  assert.match(emptySetHtml, /data-testid="empty-set-showcase"/)
  assert.match(emptySetHtml, /data-testid="location-spec-panel"/)
  assert.doesNotMatch(emptySetHtml, /\bclass="set-layer-grid\b/)
  assert.match(emptySetHtml, /data-testid="location-download-package"/)
  assert.match(emptySetHtml, /下载片场包/)
  assert.doesNotMatch(emptySetHtml, /准备下载片场包/)
  assert.doesNotMatch(emptySetHtml, /globals\[kind=location\]|setups\[\]|污损或破损标记/)
  assert.equal(emptySetHtml.split(location.description).length - 1, 1, 'material.description must appear once without duplication')
  assert.match(emptySetHtml, /aria-expanded="false"[^>]*>[\s\S]*?场景状态与空间规范 · spec/)
  assert.doesNotMatch(emptySetHtml, /document-reader-box/, 'engineering spec drawer must stay collapsed by default')

  // 2. Multi-state + setups renders state tabs and 16:9 setup card grid, and setup detail renders 7-level breadcrumbs + single h1
  location.states.push({ key: 'night_battle', name: '夜战·火把通明', definition_refs: [], marks: [] })
  location.setups = [{
    key: 's03_whip',
    label: 'S03 · 广场比武',
    state_key: 'day_full',
    description: '广场中轴摆设兵器架与酒坛，封锁后厅通道。',
    scene_refs: [],
    set_package_id: null,
    poster_file_id: id(32),
    primary_camera_key: 'C1',
    camera_keys: ['C1', 'C2'],
    cast: [],
    review: { state: 'unreviewed', record_file_id: null },
  }]

  const multiSetHtml = await render.render(
    'pages/ProjectBrowser.vue',
    { testReader: fullReader as never },
    `/ai_short_drama/${id(1)}/materials/location/${location.key}/day_full`,
  )
  assert.equal((multiSetHtml.match(/<h1\b/g) || []).length, 1)
  assert.match(multiSetHtml, /data-testid="location-state-tabs"/)
  assert.match(multiSetHtml, /\bclass="set-layer-grid\b/)
  assert.match(multiSetHtml, /data-testid="setup-card-s03_whip"/)
  assert.doesNotMatch(multiSetHtml, /data-testid="empty-set-showcase"/)

  const setupDetailHtml = await render.render(
    'pages/ProjectBrowser.vue',
    { testReader: fullReader as never },
    `/ai_short_drama/${id(1)}/materials/location/${location.key}/day_full/setups/s03_whip`,
  )
  assert.equal((setupDetailHtml.match(/<h1\b/g) || []).length, 1)
  assert.match(setupDetailHtml, /<h1[^>]*>\s*S03 · 广场比武\s*<\/h1>/)
  for (const crumb of ['项目管理', '短剧制作', '短剧页面测试', '场景', location.name, '白昼·完整片场', 'S03 · 广场比武']) {
    assert(setupDetailHtml.includes(crumb), `expected 7-level setup breadcrumb segment: ${crumb}`)
  }

  // 3. Category list views do not duplicate h2 section headings under ProjectBrowser h1
  const categoryListHtml = await render.render(
    'pages/ProjectBrowser.vue',
    { testReader: fullReader as never },
    `/ai_short_drama/${id(1)}/materials/location`,
  )
  assert.equal((categoryListHtml.match(/<h1\b/g) || []).length, 1)
  assert.match(categoryListHtml, /场景白模与灯光 →/)
  assert.doesNotMatch(categoryListHtml, /<h2[^>]*>\s*场景\s*<\/h2>|项目共用素材/)

  const deliveryListHtml = await render.render(
    'pages/ProjectBrowser.vue',
    { testReader: fullReader as never },
    `/ai_short_drama/${id(1)}/delivery`,
  )
  assert.equal((deliveryListHtml.match(/<h1\b/g) || []).length, 1)
  assert.doesNotMatch(deliveryListHtml, /<h2[^>]*>\s*成果与交付\s*<\/h2>/)
})

test('character extension detail breadcrumb clears item and strips revision when returning to extensions list', async () => {
  const render = renderer()
  const project = {
    project_id: id(1),
    revision_id: id(2),
    head_revision_id: id(3),
    can_write: true,
    manifest: { name: '晴子 v2 · 角色设计', category: 'character', files: [], domain_documents: [], asset_refs: [], run_refs: [] },
  }
  const content = {
    overview: '角色设计测试',
    character: {
      name: '晴子',
      portrait_file_id: null,
      portrait_prompt: null,
      sheet_file_id: null,
      sheet_prompt: null,
      fields: [],
      extensions: [
        { key: 'ext011', title: '011 · 夜间热带绿植与湿发系带露肩白衣直闪写真', overview: '扩展说明', prompt: null, image_file_id: null, fields: [], reference_file_ids: [], result_file_ids: [], file_ids: [] },
      ],
    },
  }
  const reader = { projectID: id(1), project, content, dispose: () => {} }
  const detailHtml = await render.render(
    'pages/ProjectBrowser.vue',
    { testReader: reader as never },
    `/projects?category=character&project=${id(1)}&revision=${id(2)}&tab=extensions&item=ext011`,
  )
  assert.doesNotMatch(detailHtml, /class="business-tabs"/)
  assert.doesNotMatch(detailHtml, /正在查看历史版本/)
  const crumbMatch = detailHtml.match(/<a\b[^>]*href="([^"]+)"[^>]*>角色扩展<\/a>/)
  assert.ok(crumbMatch, 'expected 角色扩展 breadcrumb link on extension detail page')
  const returnHref = crumbMatch[1].replaceAll('&amp;', '&')
  const returnUrl = new URL(returnHref, 'https://app.invalid')
  assert.equal(returnUrl.pathname, '/projects')
  assert.equal(returnUrl.searchParams.get('category'), 'character')
  assert.equal(returnUrl.searchParams.get('project'), id(1))
  assert.equal(returnUrl.searchParams.get('revision'), null)
  assert.equal(returnUrl.searchParams.get('tab'), 'extensions')
  assert.equal(returnUrl.searchParams.get('item'), null)

  const listHtml = await render.render('pages/ProjectBrowser.vue', { testReader: reader as never }, returnHref)
  assert.match(listHtml, /class="business-tabs"/)
  assert.doesNotMatch(listHtml, />版本<\/a>/)
  // T3.3: the extensions tab is the character_cards flat gallery; cards load from the server after mount.
  assert.match(listHtml, /data-testid="character-gallery"/)
  assert.match(listHtml, /data-testid="new-album"[^>]*>新建写真集</)
})
