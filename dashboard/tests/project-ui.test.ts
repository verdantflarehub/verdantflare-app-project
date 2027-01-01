import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { parseProjectContent } from '../src/platform/project-content.ts'
import { renderer } from './vue-render.ts'

const id = (n: number) => `01900000-0000-7000-8000-${String(n).padStart(12, '0')}`
export function videoReader(empty = false) {
  return { projectID: id(1), project: { project_id: id(1), revision_id: id(2), can_write: true, manifest: { name: '短视频页面测试',category:'video',files:[],domain_documents:[] } }, content: { overview: '人物舞蹈与换装', video: {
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
  assert.doesNotMatch(overview,/成片预览/)
  assert.match(overview, /<ol[^>]*short-video-board-grid/)
  assert.match(overview, /item=a/)
  assert.match(overview, /01/); assert.match(overview, /5 秒/); assert.match(await render.render('components/video/ShortVideoProject.vue',{reader,tab:'delivery'}), /未添加视频/)
  const detail = await render.render('components/video/ShortVideoProject.vue', { reader, tab: 'storyboards' }, '/projects?item=a')
  assert.match(detail,/film-board-detail/)
  assert.match(detail,/返回分镜/)
  assert.match(detail,/target=board(?:%2F|\/)a/)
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
  assert.doesNotMatch(empty,/未添加主角|未添加配角/); assert.match(empty,/0 位角色/)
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

test('project characters stay local and only an explicit fixed World reference opens the person asset', async () => {
  const render = renderer(), reader = dramaReader()
  const person = reader.content.ai_short_drama!.globals.find(g => g.kind === 'character')!
  reader.project.can_write = true
  reader.project.head_revision_id = reader.project.revision_id
  const view = () => render.render('components/drama/ShortDramaProject.vue', {reader, tab:'materials'}, '/projects?material=' + person.key)
  assert.doesNotMatch(await view(), /bootstrap-character-design|查看数字世界中的人物形象/)
  person.asset_id = id(50)
  person.asset_version_id = id(51)
  reader.project.manifest.asset_refs = [{asset_id:id(50), asset_version_id:id(51), purpose:'当前人物身份'}] as never
  const linked = await view()
  assert.match(linked, /查看数字世界中的人物形象/)
  assert.doesNotMatch(linked, /bootstrap-character-design|从此人物建立角色设计/)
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
  assert.match(html, /剧情状态/); assert.match(html, /图片第二稿/); assert.doesNotMatch(html,/未审核 · 未选用候选/)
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
  assert.match(runs,/视频制作/)
  assert.doesNotMatch(runs.replace(/<[^>]*>/g,''),/native-run|MCP Token/)
  const run = await render.render('components/ProjectShared.vue', { reader, tab: 'runs' }, '/projects?run=video:native-run')
  assert.match(run, /制作进度/)
  assert.match(run, /视频制作/)
  const reference = await render.render('components/ProjectShared.vue', { reader, tab: 'references' }, `/projects?reference=${id(50)}:${id(51)}:${encodeURIComponent('角色身份')}`)
  assert.match(reference, /角色身份/); assert.match(reference,/打开来源详情/); assert(!reference.replace(/<[^>]+>/g,'').includes(id(51)))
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
  assert.match(runsHtml, /制作进度/)
  assert.doesNotMatch(runsHtml, /MCP Token/)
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
  const html = await render.render('components/video/ShortVideoProject.vue', { reader, tab: 'delivery' })
  for (const title of ['第三版粗剪', '第二版粗剪']) assert(html.includes(title))
  assert.doesNotMatch(html,/short-video-boards/)
  assert.match(html, /选择版本/); assert.match(html, /preview-stage/)
  assert.match(html, /当前版本/); assert.match(html, /舞台结尾/)
  assert.doesNotMatch(html, /带旁白/)
  assert.equal((html.match(/播放视频/g) || []).length, 1)
  reader.content.video.output_file_id = id(12)
  const unmatched = await render.render('components/video/ShortVideoProject.vue', { reader, tab: 'delivery' })
  assert.equal((unmatched.match(/播放视频/g) || []).length, 1)
  assert.match(unmatched, /aria-label="当前版本"/)
  reader.content.video.output_file_id = null
  const first = await render.render('components/video/ShortVideoProject.vue', { reader, tab: 'delivery' })
  assert.match(first, /带旁白/); assert.doesNotMatch(first, /舞台结尾/)
  assert.equal((first.match(/播放视频/g) || []).length, 1)
})

test('SSR renders image placeholders and auxiliary file entries without downloading previews or originals', async () => {
  const render = renderer(), base = dramaReader(), calls: string[] = []
  const reader = { ...base,
    file: (fileId: string) => ({ file_id: fileId, path: 'files/bath.png', content_ref: base.project.manifest.files[0].content_ref }),
    download: async () => { calls.push('download'); throw new Error('unexpected') },
    downloadOriginal: async () => { calls.push('export'); throw new Error('unexpected') },
    thumbnail: async () => { calls.push('thumbnail'); return 'blob:thumb' },
    media: async () => { calls.push('original'); return 'blob:original' },
  }
  const html = await render.render('components/drama/DramaFile.vue', { reader, fileId: id(10), label: '浴室一角', thumbnail: true })
  assert.deepEqual(calls, []); assert.doesNotMatch(html, /blob:thumb|blob:original/)
  reader.file = fileId => ({ file_id: fileId, path: 'files/scene.exr', content_ref: base.project.manifest.files[0].content_ref })
  const file = await render.render('components/drama/DramaFile.vue', { reader, fileId: id(10), label: '源工程', thumbnail: true })
  assert.deepEqual(calls, []); assert.match(file, /下载原件/)
  assert.doesNotMatch(file, /准备下载|href=/)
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
  assert.match(locListHtml, /href="\/ai_short_drama"[^>]*>影视剧制作<\/a>/)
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
  assert.match(emptySetHtml, /下载场景模型/)
  assert.doesNotMatch(emptySetHtml, /下载片场包/)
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
  for (const crumb of ['项目管理', '影视剧制作', '短剧页面测试', '场景', location.name, '白昼·完整片场', 'S03 · 广场比武']) {
    assert(setupDetailHtml.includes(crumb), `expected 7-level setup breadcrumb segment: ${crumb}`)
  }

  const navigation: { path:string; signal:AbortSignal }[] = []
  const client = renderer({capability:async (name,target,{signal})=>{
    assert.equal(name, 'navigation.openApp')
    navigation.push({path:(target as {path:string}).path,signal})
    await new Promise<void>(resolve=>signal.addEventListener('abort',()=>resolve(),{once:true}))
  }})
  const openSetup = () => client.mount('pages/ProjectBrowser.vue', { testReader: {...fullReader, dispose() {}} as never },
    `/ai_short_drama/${id(1)}/materials/location/${location.key}/day_full/setups/s03_whip`)
  const opened = await openSetup()
  await opened.click('setup-open-viewer')
  assert.equal(navigation[0].path, '/?project='+id(1)+'&revision='+id(2)+'&set=juxianzhuang&cam=C1')
  client.lifecycle('hidden')
  assert.equal(navigation[0].signal.aborted,true)
  await opened.settle()
  opened.unmount()
  const nextSetup = await openSetup()
  await nextSetup.click('setup-open-viewer')
  nextSetup.unmount()
  assert.equal(navigation[1].signal.aborted,true)

  // A missing explicit setup must not download an unrelated model from this revision.
  location.setups[0].set_package_id = 'absent'
  const missingSetup = await render.render(
    'pages/ProjectBrowser.vue',
    { testReader: fullReader as never },
    `/ai_short_drama/${id(1)}/materials/location/${location.key}/day_full/setups/s03_whip`,
  )
  assert.doesNotMatch(missingSetup, /data-testid="setup-download-package"/)
  const unavailable = await openSetup()
  await unavailable.click('setup-open-viewer')
  assert.match(unavailable.html(),/请核对固定片场包和机位/)
  assert.equal(navigation.length,2)
  unavailable.unmount()
  location.setups[0].set_package_id = null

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

test('biography stays in the script reader and only an editable current object has an MCP entry', async () => {
  const render = renderer(), reader = dramaReader()
  const person = reader.content.ai_short_drama!.globals.find(g => g.kind === 'character')!
  const base = '/ai_short_drama/' + reader.project.project_id
  const view = (tab: string, path: string) => render.render('components/drama/ShortDramaProject.vue',{reader,tab},base + path)
  const bio = () => view('script','/script/character/' + person.key)
  Object.assign(reader.project, {can_write:true})
  assert.doesNotMatch(await bio(), /MCP 对话/)
  Object.assign(reader.project, {head_revision_id:reader.project.revision_id, can_write:false})
  assert.doesNotMatch(await bio(), /MCP 对话/)
  Object.assign(reader.project, {can_write:true})
  const html = await bio()
  assert.match(html,/人物目录/)
  assert.match(html,/人物造型/)
  assert.match(html,/MCP 对话/)
  assert.doesNotMatch(await view('overview','/overview'),/MCP 对话/)
  assert.doesNotMatch(await view('script','/script/character'),/MCP 对话/)
  assert.doesNotMatch(await view('script','/script/character/missing'),/MCP 对话/)
  assert.doesNotMatch(await view('production','/production/shots'),/MCP 对话/)
})

test('manual delivery is available only on a writable current delivery list',async()=>{
  const render=renderer(),reader=dramaReader()
  const page=()=>render.render('components/drama/ShortDramaProject.vue',{reader,tab:'delivery'},'/ai_short_drama/'+reader.projectID+'/delivery')
  assert.doesNotMatch(await page(),/选择文件上传/)
  Object.assign(reader.project,{can_write:true,head_revision_id:reader.project.revision_id})
  const html=await page()
  assert.match(html,/选择文件上传/)
  assert.match(html,/后期工程/)
  assert.doesNotMatch(html,/送审|MCP 对话/)
  Object.assign(reader.project,{can_write:false})
  assert.doesNotMatch(await page(),/选择文件上传/)
})

test('an uploaded project file offers the original without a preview, selection or review gate',async()=>{
 const reader=dramaReader(),file=reader.project.manifest.files[0]
 const key='upload_'+id(9).replaceAll('-','')
 Object.assign(file,{role:'deliverable',path:'deliverables/project/'+id(9)+'/剪辑工程.prproj'})
 reader.content.ai_short_drama!.deliverables.push({key,title:'剪辑工程.prproj',description:null,episode_key:null,file_ids:[file.file_id],review:{state:'unreviewed',record_file_id:null},versions:[],selected_version_key:null,delivery_record_file_ids:[]})
 const html=await renderer().render('components/drama/ShortDramaProject.vue',{reader,tab:'delivery'},'/ai_short_drama/'+reader.projectID+'/delivery/'+key)
 assert.match(html,/下载原件/)
 assert.match(html,/后期工程/)
 assert.doesNotMatch(html,/准备下载|待审核|送审|查看交付包与回执|MCP 对话/)
})

test('explicit original export checks the current file and ignores a late response after leaving the delivery',async t=>{
 const reader=dramaReader(),file=reader.project.manifest.files[0], name='剪辑工程.prproj'
 const key='upload_'+id(9).replaceAll('-','')
 Object.assign(file,{role:'deliverable',path:'deliverables/project/'+id(9)+'/'+name})
 reader.content.ai_short_drama!.deliverables.push({key,title:name,description:null,episode_key:null,file_ids:[file.file_id],review:{state:'unreviewed',record_file_id:null},versions:[],selected_version_key:null,delivery_record_file_ids:[]})
 const clicks:string[]=[]
 const doc={body:{appendChild(){}},createElement:()=>({download:'',click(){clicks.push(this.download)},remove(){}})}
 for(const [k,value] of Object.entries({document:doc,location:{origin:'https://studio.test'}})){
  const saved=Object.getOwnPropertyDescriptor(globalThis,k)
  Object.defineProperty(globalThis,k,{value,configurable:true})
  t.after(()=>{if(saved)Object.defineProperty(globalThis,k,saved);else Reflect.deleteProperty(globalThis,k)})
 }
 const descriptor={content_path:'/studio/media/'+'a'.repeat(64)+'/'+'b'.repeat(64)+'/original-v1'}
 let resolve!:()=>void, resolveHidden!:()=>void
 const wait=new Promise<void>(done=>{resolve=done})
 const hidden=new Promise<void>(done=>{resolveHidden=done})
 let count=0
 Object.assign(reader,{file:()=>file,downloadOriginal:async(id:string)=>{
  assert.equal(id,file.file_id)
  count++
  if(count===2)await wait
  if(count===3)await hidden
  if(count===4)throw Object.assign(Error(),{status:403})
  return descriptor
 }})
 const view=renderer()
 const page=await view.mount('components/drama/ShortDramaProject.vue',{reader,tab:'delivery'},'/ai_short_drama/'+reader.projectID+'/delivery/'+key)
 try{
  await page.click('download-original')
  assert.deepEqual(clicks,[name])
  await page.click('download-original')
  await page.navigate('/ai_short_drama/'+reader.projectID+'/delivery')
  resolve()
  await page.settle()
  assert.equal(count,2)
  assert.deepEqual(clicks,[name])
  await page.navigate('/ai_short_drama/'+reader.projectID+'/delivery/'+key)
  await page.click('download-original')
  view.lifecycle('hidden')
  view.lifecycle('active')
  resolveHidden()
  await page.settle()
  assert.deepEqual(clicks,[name])
  await page.click('download-original')
  assert.match(page.html(),/权限/)
  assert.deepEqual(clicks,[name])
  assert.equal(count,4)
 }finally{resolve();resolveHidden();page.unmount()}
})

test('original manuscript opens its own local editor from the expanded script and respects read-only access',async t=>{
  const data=new Map<string,string>()
  const storage={getItem:(k:string)=>data.get(k)??null,setItem:(k:string,v:string)=>data.set(k,v),removeItem:(k:string)=>data.delete(k)}
  for(const [key,value] of Object.entries({window:{localStorage:storage,sessionStorage:storage},document:{activeElement:null}})){
    const old=Object.getOwnPropertyDescriptor(globalThis,key)
    Object.defineProperty(globalThis,key,{configurable:true,value})
    t.after(()=>{if(old)Object.defineProperty(globalThis,key,old);else Reflect.deleteProperty(globalThis,key)})
  }
  const reader=dramaReader(),file=reader.project.manifest.files[0]
  const calls:string[]=[]
  let status=200
  Object.assign(reader.project,{can_write:true,head_revision_id:reader.project.revision_id})
  Object.assign(file,{role:'script'})
  reader.content.ai_short_drama!.script_file_id=file.file_id
  reader.document=async()=>({text:'第一场\n灯光渐暗。',mime:'text/markdown'})
  const render=renderer({request:async args=>{
    calls.push(args.path)
    return {status,data:{project_id:reader.projectID,revision_id:reader.project.revision_id,available:false}}
  }})
  const path='/ai_short_drama/'+reader.projectID+'/script/script'
  const mount=()=>render.mount('components/drama/ShortDramaProject.vue',{reader,tab:'script'},path)
  const page=await mount()
  await page.click('read-source')
  await page.click('edit-source')
  await page.click('direct-text')
  await page.fill('manual-draft','第一场\n灯光熄灭。')
  await page.click('preview-text')
  assert.match(page.html(),/灯光熄灭/)
  assert.match(page.html(),/采用到当前对象/)
  assert.equal(calls.length,1)
  await page.click('toggle-text')
  status=403
  await page.click('edit-source')
  assert.doesNotMatch(page.html(),/edit-source|采用到当前对象|MCP 对话/)
  assert.match(page.html(),/重新打开项目/)
  page.unmount()
  Object.assign(reader.project,{can_write:false})
  const locked=await mount()
  assert.doesNotMatch(locked.html(),/MCP 对话|read-source|edit-source/)
  locked.unmount()
})

test('drama overview shows only the caller’s current grants, no delete or redundant back button',async()=>{
  const view=renderer(), reader=dramaReader()
  const page=()=>view.render('pages/ProjectBrowser.vue',{testReader:reader},'/ai_short_drama/'+reader.projectID+'/overview')
  Object.assign(reader.project,{head_revision_id:reader.project.revision_id,can_write:true,can_delete:true,access_sources:[{kind:'ownership',role:'owner'}]})
  const owner=await page()
  assert.match(owner,/我的权限 · 所有者/)
  assert.doesNotMatch(owner,/删除项目|返回上一页|MCP 对话/)
  Object.assign(reader.project,{can_delete:false,access_sources:[{kind:'direct',role:'reader'},{kind:'group',role:'editor',name:'后期组'}]})
  const editor=await page()
  assert.match(editor,/直接邀请 · 可查看/)
  assert.match(editor,/后期组 · 可编辑/)
  assert.match(editor,/我的权限 · 可编辑/)
  Object.assign(reader.project,{can_write:false})
  const readerPage=await page()
  assert.doesNotMatch(readerPage,/后期组 · 可编辑|删除项目|重命名/)
  assert.match(readerPage,/我的权限 · 可查看/)
  Object.assign(reader.project,{access_sources:undefined})
  assert.match(await page(),/未返回授权来源/)
})

function lookReader() {
  const reader = dramaReader()
  Object.assign(reader.project, {can_write:true, head_revision_id:reader.project.revision_id})
  const owner = reader.content.ai_short_drama!.globals[0]
  Object.assign(owner,{kind:'character',key:'lead',name:'主角',description:'人物经历',versions:[],selected_versions:[],
    states:['young','adult'].map((key,i)=>({key,name:i?'22岁':'11岁',definition_refs:[],marks:[]}))
  })
  return {reader, owner, base:'/ai_short_drama/'+reader.projectID}
}

test('current material state exposes only scoped edits across the six preparation menus',async()=>{
  const view = renderer()
  for (const tab of ['character','wardrobe','prop','location','sound','music']) {
    const {reader,owner,base} = lookReader()
    Object.assign(owner,{kind:tab})
    const render=(suffix:string)=>view.render('components/drama/ShortDramaProject.vue',{reader,tab},base+'/materials/'+tab+'/lead/'+suffix)
    assert.match(await render('young'),/MCP 对话/,tab)
    assert.doesNotMatch(await render('missing'),/MCP 对话/)
    assert.doesNotMatch(await render('adult?version=old'),/MCP 对话/)
    reader.project.head_revision_id=id(4)
    assert.doesNotMatch(await render('young'),/MCP 对话/)
    Object.assign(reader.project,{can_write:false,head_revision_id:reader.project.revision_id})
    assert.doesNotMatch(await render('young'),/MCP 对话/)
  }
})

test('new look and switching ages keep local edits separate even if a text service is advertised', async t=>{
  const data=new Map<string,string>()
  const storage={getItem:(k:string)=>data.get(k)??null,setItem:(k:string,v:string)=>data.set(k,v),removeItem:(k:string)=>data.delete(k)}
  for(const [key,value] of Object.entries({window:{localStorage:storage,sessionStorage:storage},document:{activeElement:null,addEventListener(){},removeEventListener(){}}})){
    const old=Object.getOwnPropertyDescriptor(globalThis,key)
    Object.defineProperty(globalThis,key,{configurable:true,value})
    t.after(()=>{if(old)Object.defineProperty(globalThis,key,old);else Reflect.deleteProperty(globalThis,key)})
  }
  const {reader,base}=lookReader(), calls:string[]=[]
  const view=renderer({request:async args=>{
    calls.push(args.path)
    return {status:200,data:{project_id:reader.projectID,revision_id:reader.project.revision_id,available:true}}
  }})
  const component='components/drama/ShortDramaProject.vue'
  const bio=await view.mount(component,{reader,tab:'script'},base+'/script/character/lead')
  await bio.click('add-look')
  await bio.fill('manual-draft','11岁')
  await bio.click('preview-text')
  assert.match(bio.html(),/名称已存在/)
  await bio.fill('manual-draft','17岁')
  await bio.click('preview-text')
  assert.match(bio.html(),/采用到当前对象/)
  bio.unmount()
  const path=base+'/materials/character/lead'
  const page=await view.mount(component,{reader,tab:'character'},path)
  assert.match(page.router.currentRoute.value.path,/lead\/young$/)
  await page.click('toggle-text')
  await page.fill('edit-object','1')
  await page.fill('request-draft','改为：双辫')
  await page.click('preview-text')
  assert.match(page.html(),/双辫/)
  assert.doesNotMatch(page.html(),/小传摘要|发送至已配置/)
  await page.navigate(path+'/adult')
  await page.click('toggle-text')
  await page.fill('edit-object','1')
  await page.click('preview-text')
  assert.doesNotMatch(page.html(),/双辫|采用到当前对象/)
  await page.navigate(path+'/young')
  await page.click('toggle-text')
  await page.fill('edit-object','1')
  await page.click('preview-text')
  assert.match(page.html(),/双辫/)
  page.unmount()
  assert.deepEqual(calls,Array(4).fill('/api/v1/project/drama_rewrite_available'))
})

test('overview offers eight labeled graphic links with actual counts and no full-page dialog',async()=>{
  const reader=dramaReader()
  const html=await renderer().render('components/drama/ShortDramaProject.vue',{reader,tab:'overview'},'/ai_short_drama/'+reader.projectID+'/overview')
  const grid=html.split('class="document-grid"')[1].split('</div>')[0]
  assert.equal((grid.match(/<svg/g)||[]).length,8)
  assert.equal((grid.match(/section-count/g)||[]).length,8)
  assert.match(grid,/script\/character/)
  assert.match(grid,/materials\/wardrobe/)
  assert.doesNotMatch(html,/doc-symbol|MCP 对话/)
})

test('approved production navigation opens eight distinct stages and preserves access to nested menus',async t=>{
  const prev = globalThis.window
  globalThis.window = {localStorage:{getItem:()=>null}} as unknown as Window & typeof globalThis
  t.after(()=>{globalThis.window=prev})
  const view=renderer(),reader=dramaReader()
  const base='/ai_short_drama/'+reader.projectID
  const render=(url:string)=>view.render('pages/ProjectBrowser.vue',{testReader:reader},url)
  const page=await render(base)
  const nav=page.split('aria-label="影视剧制作阶段"')[1].split('</nav>')[0]
  const paths=Array.from(nav.matchAll(/href="([^"]+)"/g),m=>m[1])
  assert.equal(new Set(paths).size,8)
  assert.equal((nav.match(/<svg/g)||[]).length,8)
  for(const path of paths) {
    const stage=await render(path)
    const current=stage.split('aria-label="影视剧制作阶段"')[1].split('</nav>')[0]
    assert.equal((current.match(/aria-current="step"/g)||[]).length,1)
    assert.ok(current.includes('href="'+base+'/panorama"'))
    assert.ok(current.includes('href="'+base+'/desk"'))
    assert.doesNotMatch(current,/项目资产|拍摄单/)
    if(path.endsWith('/editing'))assert.match(stage,/剪辑表与后期工程/)
    if(path.endsWith('/delivery')){assert.match(stage,/文件/);assert.doesNotMatch(stage,/>运行<|>资产引用</)}
    if(path.endsWith('/script/body'))assert.match(stage,/人物小传/)
    if(path.endsWith('/materials/character')) {
      assert.match(stage,/服装造型.*道具.*场景.*声音/s)
      assert.doesNotMatch(stage.split('aria-label="阶段内容"')[1].split('</nav>')[0],/配乐/)
    }
    if(!path.includes('/script/'))assert.doesNotMatch(stage,/MCP 对话/)
  }
})

test('writable screenplay never starts a score, editing owns music and preserves the existing cue path', async () => {
  const view=renderer(), reader=dramaReader()
  Object.assign(reader.project,{can_write:true,head_revision_id:reader.project.revision_id})
  const render=(path:string)=>view.render('pages/ProjectBrowser.vue',{testReader:reader},'/ai_short_drama/'+reader.projectID+path)
  for (const path of ['/script/body','/script/character','/materials/character']) {
    assert.doesNotMatch(await render(path),/open-score|继续配乐|开始配乐/)
  }
  const editing=await render('/production/editing')
  assert.match(editing,/materials\/music[^>]*>项目配乐/)
  const score=await render('/materials/music')
  assert.match(score,/data-testid="open-score"/)
  assert.match(score,/aria-current="step"[^>]*>.*剪辑/s)
  assert.match(score,/aria-current="page"[^>]*>项目配乐/)
})

test('empty drama cast never requests the shared character catalogue',async()=>{
  const reader=dramaReader()
  reader.content.ai_short_drama!.globals=[]
  const calls:string[]=[]
  const view=renderer({read:async name=>{calls.push(name);return {items:[]}}})
  const page=await view.render('pages/ProjectBrowser.vue',{testReader:reader},'/ai_short_drama/'+reader.projectID+'/materials/character')
  assert.doesNotMatch(page,/character-designs|已有角色设计|MCP 对话|open-score/)
  assert.ok(!calls.includes('project.list'))
})

test('large file lists search all paths and purposes without rendering every row', async () => {
  const render = renderer(), reader = dramaReader()
  const original = reader.project.manifest.files[0]
  reader.project.manifest.files = Array.from({length:121},(_,i)=>({
    ...original,file_id:id(1000+i),path:'source/'+i+'.md',role:i===120?'character_bio':'review'
  }))
  const base='/ai_short_drama/'+id(1)+'/files'
  const first = await render.render('components/ProjectShared.vue',{reader,tab:'files'},base)
  assert.match(first,/60 \/ 121/); assert.match(first,/审核记录/);assert.match(first,/显示更多文件/)
  assert.doesNotMatch(first,/source\/60.md|>review</)
  const more=await render.render('components/ProjectShared.vue',{reader,tab:'files'},base+'?shown=120')
  assert.match(more,/source\/119.md/);assert.doesNotMatch(more,/source\/120.md/)
  const last=await render.render('components/ProjectShared.vue',{reader,tab:'files'},base+'?q='+encodeURIComponent('小传'))
  assert.match(last,/人物小传/); assert.match(last,/source\/120.md/)
  assert.doesNotMatch(last,/character_bio|显示更多文件|source\/0.md/)
})

test('PhotoCraft outputs share a group across filters and keep internal paths out of the list', async () => {
  const render = renderer(), reader = dramaReader()
  const original = reader.project.manifest.files[0]
  const a = 'photocraft/pcop_' + 'a'.repeat(19) + '/'
  const b = 'photocraft/pcop_' + 'b'.repeat(19) + '/'
  reader.project.manifest.files = [a+'result.png', b+'result.psd',a+'comparison_ab.png',a+'result.psd',
    'other/result.psd', a+'other.png', 'photocraft/pcop_short/result.psd'].map((path,i)=>({
      ...original,file_id:id(1000+i),path,role:'asset'
    }))
  const files = (q: string) => render.render('components/ProjectShared.vue',{reader,tab:'files'},
    '/ai_short_drama/'+id(1)+'/files?q='+encodeURIComponent(q))
  const list = await files('图像后期')
  assert.match(list,/第 1 组 · 效果图/)
  assert.match(list,/第 1 组 · 前后对比/)
  assert.match(list,/第 2 组 · 分层工程/)
  assert.doesNotMatch(list,/pcop_|other.png|other\/result.psd/)
  assert.match(list,/4 \/ 4/)
  const psd = await files('分层工程')
  assert.match(psd,/2 \/ 2/)
  assert.match(psd,/第 2 组 · 分层工程/)
  assert.match(psd,/第 1 组 · 分层工程/)
  assert.match(psd,/result.psd/)
  assert.match(await files(b),/第 2 组 · 分层工程/)
  assert.match(await files('other'),/2 \/ 2/)
  assert.match(await files('short'),/制作素材/)
})

test('speech labels distinguish complete takes by episode and keep ambiguous files searchable',async()=>{
  const render=renderer(),reader=dramaReader(),source=reader.project.manifest.files[0]
  let n=0
  function take(dir:string,legacy=false) {
    return ['original.wav','editing.wav','report.json','generation.json'].map((name,i)=>({
      ...source,file_id:id(2000+n++),path:dir+'/'+name,
      role:legacy?'reference':['audio','audio','report','metadata'][i]
    }))
  }
  const a='episodes/E01/production-v3/audio/takes/'
  const b='episodes/E02/production-v1/model-motion-v2/'
  const ambiguous=take(a+'duplicate'),bad=take(a+'wrong')
  bad[2].role='script'
  reader.project.manifest.files=[...take(a+'take-one'),...take(a+'partial').slice(0,3),
    ...take(b+'voice-validation-v1/take-one',true),...take(a+'take-two',true),...take('outside/take'),
    ...ambiguous,{...ambiguous[1],file_id:id(3000)},...bad]
  const files=(q:string)=>render.render('components/ProjectShared.vue',{reader,tab:'files'},
    '/ai_short_drama/'+id(1)+'/files?q='+encodeURIComponent(q))
  const editing=await files('剪辑副本')
  assert.match(editing,/3 \/ 3/)
  for(const label of ['第 1 集 · 第 1 组','第 1 集 · 第 2 组','第 2 集 · 第 1 组'])
    assert.ok(editing.includes(label+' · 剪辑副本'))
  assert.doesNotMatch(editing,/take-one|take-two|outside|wrong|duplicate|partial/)
  assert.match(await files('take-two'),/第 1 集 · 第 2 组 · 配音原声/)
  assert.match(await files('editing.wav'),/8 \/ 8/)
  assert.match(await files('配音报告'),/3 \/ 3/)
  assert.match(await files('生成记录'),/3 \/ 3/)
  assert.match(await files('partial'),/partial\/editing.wav/)
})

function storyboardFixture() {
  const reader = dramaReader(), drama = reader.content.ai_short_drama!
  const ep = drama.episodes[0], sc = ep.scenes[0], source = sc.shots[0]
  sc.shots = ['看货', '接绳', '灯灭'].map((title, i) => ({
    ...source, key: 'SH00' + (i + 2), title, overview: title + '的原始说明',
    duration_seconds: [2, null, 3.5][i], segments: [], versions: [], selected_versions: [],
  }))
  const path = '/ai_short_drama/' + id(1) + '/production/'
  const where = ep.key + '/' + sc.key + '/'
  const value = (text: string) => ({ value: text, version: id(34), human: true })
  Object.assign(reader.project.manifest, {extensions: {'studio.workbench': {
    ['shot/' + where + 'SH003']: { first: value('1'), priority: value('绳结必须接上'), board: value('接住绳子再回头'), camera: value('低机位跟拍'), lighting: value('风灯亮着'), retake: value('保留手写走位') },
    ['shot/other/' + sc.key + '/SH003']: { lighting: value('另一集的指示') },
  }}})
  const r = renderer()
  const view = (suffix: string) => r.render('components/drama/ShortDramaProject.vue', {reader,tab:'production'}, path + suffix)
  return {path, where, sc, view, r, reader}
}

test('review and editing headers do not claim the entry shot script duration for a combined take', async t => {
  const prev = globalThis.window
  globalThis.window = {localStorage:{getItem:()=>null}} as unknown as Window & typeof globalThis
  t.after(()=>{globalThis.window=prev})
  const {reader, r, where, path} = storyboardFixture()
  for (const [mode, title] of [['quality','选片'], ['editing','剪辑'], ['shots','灯灭']]) {
    const html = await r.render('pages/ProjectBrowser.vue', {testReader:reader}, path + mode + '/' + where + 'SH004')
    const heading = html.match(/<div class="heading-left"[^>]*>(.*?)<\/div>/s)?.[1] || ''
    assert.ok(heading.includes(title), heading)
    assert.equal(heading.includes('3.5 秒'), mode === 'shots', heading)
  }
})

test('shooting retains the scene, draft and human direction across the panorama and boards', async t => {
  const prev = globalThis.window
  let exits = 0
  globalThis.window = {localStorage:{getItem:()=>null},confirm:()=>{ exits++; return false }} as unknown as Window & typeof globalThis
  t.after(()=>{ globalThis.window = prev })
  const {reader, r, where, sc} = storyboardFixture()
  Object.assign(reader.project,{can_write:true, head_revision_id: reader.project.revision_id})
  Object.assign(reader,{dispose() {}})
  const ep = reader.content.ai_short_drama!.episodes[0]
  reader.content.ai_short_drama!.episodes = [ep]
  ep.scenes.push({...sc, key:'empty', shots:[]}, {...sc, key:'second', shots:[sc.shots[0]]})
  const root = '/ai_short_drama/' + reader.project.project_id
  const page = await r.mount('pages/ProjectBrowser.vue',{testReader:reader},root+'/desk',{routerView:true})
  t.after(()=>page.unmount())
  assert.doesNotMatch(page.html(), /data-testid="shot-episode"/)
  assert.match(page.html(), /disabled[^>]*value="empty"/)
  assert.match(page.html(), /低机位跟拍 · 接住绳子再回头/)
  assert.doesNotMatch(page.html(), /分镜与动作 · 接住绳子再回头/)
  assert.ok(page.html().includes('/production/shots/'+where+'SH003'))
  assert.match(page.html(), /请先在分镜中为本镜采用一张图片/)
  assert.doesNotMatch(page.html(), /data-testid="generate"|data-testid="confirm-cost"/)
  assert.doesNotMatch(page.html(), /进入拍摄流程|按原拍摄流程继续/)
  await page.input('workbench-input','留住灯影')
  await page.change('shot-scene','second')
  assert.doesNotMatch(page.html(), /留住灯影/)
  for (const button of ['previous','next']) assert.match(page.html(), new RegExp('data-testid="shot-'+button+'"[^>]*disabled'))
  await page.change('shot-scene',sc.key)
  await page.navigate(root+'/panorama')
  assert.ok(page.html().includes('/production/boards/'+where+'SH003'))
  await page.navigate(root+'/production/boards/'+where+'SH003')
  await page.navigate(root+'/desk')
  assert.match(page.html(),/留住灯影/)
  assert.equal(exits,0)
  await page.click('shot-next')
  await page.navigate('/ai_short_drama')
  assert.equal(exits,1)
  await page.click('shot-previous')
  assert.match(page.html(),/留住灯影/)
})

test('storyboard selection keeps scene order and human directions on both sides of the shooting link', async () => {
  const {where, sc, view, r} = storyboardFixture()
  sc.shots[1].segments = [{key:'b',order:2,label:'回头看'}, {key:'a',order:1,label:'手接绳'}]
  const board = await view('boards/' + where + 'SH003')
  const wall=await view('boards')
  assert.match(wall, /shot-wall-grid/)
  assert.doesNotMatch(wall,/进入拍摄|frame-prompt/)
  assert.doesNotMatch(board,/shot-wall-grid/)
  assert.match(board,/返回分镜/)
  assert.match(r.css(), /dialog[^{}]*\{[^}]*position:\s*fixed[^}]*margin:\s*auto/)
  assert.match(wall, /关键镜[^]*首拍/)
  assert.match(board, /frame-view/)
  assert.match(board, /进入拍摄/)
  assert.match(board, /href="[^"]+\/desk"[^>]*>进入拍摄/)
  assert.match(board, /前镜[^]*看货[^]*后镜[^]*灯灭/)
  assert.match(board, /手接绳[^]*回头看/)
  assert.match(r.css(), /repeat\(3, minmax\(0, 1fr\)\)/)
  const shoot = await view('shots/' + where + 'SH003')
  assert.match(shoot, /本场镜头/)
  assert.ok(shoot.includes('production/boards/' + where + 'SH003'))
  for (const html of [board, shoot]) {
    for (const text of ['接住绳子再回头','低机位跟拍','风灯亮着','保留手写走位','绳结必须接上','本场首拍']) assert.ok(html.includes(text), text)
    assert.doesNotMatch(html, /另一集的指示/)
  }
})

test('storyboard timings distinguish incomplete and unknown scenes', async () => {
  const {sc, view} = storyboardFixture()
  assert.match(await view('boards'), /已知 5.5 秒 · 1 镜时长未定/)
  sc.shots.forEach(s => s.duration_seconds = null)
  const unknown = await view('boards')
  assert.match(unknown, /3 镜时长未定/)
  assert.doesNotMatch(unknown, /0 秒预算|计划 0 秒/)
  sc.shots.forEach(s => s.duration_seconds = 2)
  assert.match(await view('boards'), /计划 6 秒/)
})

test('storyboard filters and invalid deep links never open another shot in place of the requested one', async () => {
  const {where, view} = storyboardFixture()
  const missing = await view('boards/' + where + 'gone')
  assert.match(missing, /没有这个镜头/)
  assert.doesNotMatch(missing, /进入拍摄/)
  const filtered = await view('boards/' + where + 'SH003?q=灯灭')
  assert.doesNotMatch(filtered, /风灯亮着|进入拍摄/)
  const fixed = await view('boards/' + where + 'SH003?version=absent')
  assert.match(fixed, /没有此镜头制作版本/)
  assert.doesNotMatch(fixed, /进入拍摄|风灯亮着/)
})

test('workbench shot returns from a fixed version, scopes choices and preserves the production link', async t => {
  const previous = { window: globalThis.window, document: globalThis.document }
  globalThis.window = { localStorage: { getItem: () => null } }
  globalThis.document = Object.assign(new EventTarget(), { activeElement:null })
  let page
  t.after(() => {
    page?.unmount()
    for (const key of ['window','document']) {
      if (previous[key]) globalThis[key] = previous[key]
      else delete globalThis[key]
    }
  })
  const {where,sc,r,reader} = storyboardFixture()
  const {project}=reader
  const frame = (n:number) => ({
    file_id: id(n), path: 'frame/' + n + '.png', role: 'image',
    content_ref: {store_id:id(120),artifact_id:id(130+n),version_id:id(230+n)},
  })
  const [old, recent, unrelated] = [41,42,43].map(frame)
  project.manifest.files.push(old,recent,unrelated)
  Object.assign(project,{can_write:true,head_revision_id:project.revision_id})
  Object.assign(reader,{dispose(){},media:async (key:string)=>'blob:'+key,thumbnail:async(key:string)=>'blob:'+key})
  const shot=sc.shots[1]
  const make=(key,label,f)=>({key,label,purpose:'storyboard',basis_revision_id:id(50),change_note:'版本说明',
    file_refs:[{...f,purpose:'image'}],generation_record_file_ids:[],review:{state:'unreviewed',record_file_id:null}})
  shot.versions=[make('v1','原分镜',old),make('v2','夜景稿',recent),make('v3','同图不同方案',recent)]
  shot.selected_versions=[{purpose:'storyboard',version_key:'v1'}]
  sc.shots[0].versions=[make('v2','他镜版本',unrelated)]
  const before=JSON.stringify([project,reader.content])
  const root='/ai_short_drama/'+project.project_id
  const detail=root+'/production/shots/'+where+'SH003'
  page=await r.mount('pages/ProjectBrowser.vue',{testReader:reader},detail+'?version=v2',{routerView:true})
  assert.match(page.html(),/夜景稿/)
  await page.navigate(root+'/desk')
  const options=()=>page.html().match(/<select[^>]*data-testid="preview-version"[^>]*>(.*?)<\/select>/s)?.[1]||''
  assert.match(options(),/原分镜 · 项目选用/)
  assert.match(options(),/夜景稿 · 未选用/)
  assert.doesNotMatch(options(),/他镜版本|43.png/)
  assert.ok(page.html().includes(detail+'?version=v2'))
  await page.fill('preview-version','version:v3:'+recent.file_id+':'+recent.content_ref.version_id)
  assert.ok(page.html().includes(detail+'?version=v3'))
  await page.click('shot-current')
  await page.click('pick-shot/'+where+'SH002')
  assert.match(options(),/他镜版本/)
  assert.doesNotMatch(options(),/夜景稿|同图不同方案/)
  assert.doesNotMatch(page.html(),/选用当前版本|生成视频|生成模型/)
  await page.navigate(detail+'?version=missing')
  await page.navigate(root+'/desk')
  assert.match(page.html(),/当前修订没有此版原件/)
  assert.doesNotMatch(page.html(),/按原拍摄流程继续|生成视频|生成模型/)
  await page.fill('preview-version','version:v1:'+old.file_id+':'+old.content_ref.version_id)
  assert.ok(page.html().includes(detail+'?version=v1'))
  assert.equal(JSON.stringify([project,reader.content]),before)
})

test('drama score detail opens the exact fixed source, not the full reference list', async () => {
  const reader = dramaReader()
  const cue = reader.content.ai_short_drama!.globals.find(item => item.kind === 'music' && item.key === 'theme')!
  cue.music_source = { project_id: id(90), revision_id: id(91), song_key: 'main' }
  const base = '/ai_short_drama/' + reader.projectID
  const html = await renderer().render('pages/ProjectBrowser.vue', { testReader: reader }, base + '/materials/music/theme')
  assert.ok(decodeURIComponent(html).includes(base + '/references?reference=project:music:theme'))
})

test('episode handoff keeps masters separate from whole-show files, edits and customer receipts',async()=>{
  const reader=dramaReader(), body=reader.content.ai_short_drama!
  const view=renderer(), base='/ai_short_drama/'+reader.projectID+'/delivery'
  const render=(path='')=>view.render('components/drama/ShortDramaProject.vue',{reader,tab:'delivery'},base+path)
  Object.assign(reader.project,{can_write:true,head_revision_id:reader.project.revision_id})
  const ep=body.episodes[0]
  body.episodes=['E01','E02','E03'].map((key,i)=>({...ep,key,title:'第'+(i+1)+'集',output_file_id:i===0?id(11):null}))
  body.world_candidates=[]
  body.deliverables=['master','master','master','project'].map((kind,i)=>{
    const file_id=id(40+i), commit=id(70+i)
    const title=i<2?'同名.mp4':i===2?'全集.mp4':'工程.xml'
    reader.project.manifest.files.push({...reader.project.manifest.files[0],file_id,role:'deliverable',path:'deliverables/'+kind+'/'+commit+'/'+title})
    return {key:'upload_'+commit.replaceAll('-',''),title,episode_key:['E02','E02',null,'E03'][i],file_ids:[file_id],
      description:null,review:{state:'unreviewed',record_file_id:null},versions:[],selected_version_key:null,delivery_record_file_ids:[]}
  })
  const list=await render()
  assert.match(list,/已有成片 2 \/ 3 集/)
  assert.match(list,/delivery\/episode\/E02\/master/)
  assert.match(list,/全集.mp4/)
  assert.match(list,/工程.xml/)
  assert.doesNotMatch(list,/已交付|尚无入库候选|同名.mp4/)
  const page=await render('/episode/E02/master')
  assert.match(page,/第 2 次上传 · 同名.mp4/)
  assert.match(page,/第 1 次上传/)
  assert.match(page,/上传成片/)
  assert.doesNotMatch(page,/成果所属范围|成果用途|已交付|工程.xml|全集.mp4/)
  assert.match(await render('/episode/E03/master'),/本集尚未上传成片/)
  assert.match(await render('/episode/E01/master'),/原分集成片/)
  assert.doesNotMatch(await render('/episode/missing/master'),/上传成片|下载原件|同名.mp4/)
  Object.assign(reader.project,{can_write:false})
  const readOnly=await render('/episode/E02/master')
  assert.match(readOnly,/下载原件/)
  assert.doesNotMatch(readOnly,/上传成片|type="file"/)
  Object.assign(reader.project,{can_write:true,head_revision_id:id(99)})
  assert.doesNotMatch(await render('/episode/E02/master'),/上传成片|type="file"/)
})

test('single films keep the original output page and never offer a second episode upload path',async()=>{
  const reader=dramaReader()
  reader.content.ai_short_drama!.episodes=reader.content.ai_short_drama!.episodes.slice(0,1)
  Object.assign(reader.project.manifest,{extensions:{'studio.production_format':'short_film'}})
  const view=renderer()
  const html=await view.render('components/drama/ShortDramaProject.vue',{reader,tab:'delivery'},'/ai_short_drama/'+reader.projectID+'/delivery')
  assert.doesNotMatch(html,/分集交片|delivery\/episode\//)
})

test('delivery and package downloads follow the displayed version even with identical filenames', async t=>{
  const reader=dramaReader(), body=reader.content.ai_short_drama!
  const base='/ai_short_drama/'+reader.projectID+'/delivery/film'
  const files=['first','next'].map((key,i)=>({...reader.project.manifest.files[i],path:key+'/正片.mp4'}))
  const versions=files.map((file,i)=>({
    key:i?'v2':'v1',label:i?'再剪版':'原剪辑',change_note:'剪辑',basis_revision_id:id(2),parent_version_key:null,
    change_record_file_id:id(12),composition_file_id:id(12),generation_record_file_ids:[],
    file_refs:[{file_id:file.file_id,content_ref:file.content_ref,purpose:'video'}],
    review:{state:'unreviewed' as const,record_file_id:null}
  }))
  body.deliverables=[{...body.deliverables[0],key:'film',versions,selected_version_key:'v1',file_ids:[files[0].file_id],delivery_record_file_ids:[id(12)]}]
  const clicks:string[]=[],requests:string[]=[]
  const doc={addEventListener(){},removeEventListener(){},body:{appendChild(){}},createElement:()=>({href:'',click(){clicks.push(this.href)},remove(){}})}
  for(const [k,value] of Object.entries({document:doc,location:{origin:'https://studio.test'}})){
    const saved=Object.getOwnPropertyDescriptor(globalThis,k)
    Object.defineProperty(globalThis,k,{value,configurable:true})
    t.after(()=>{if(saved)Object.defineProperty(globalThis,k,saved);else Reflect.deleteProperty(globalThis,k)})
  }
  const deferred=Promise.withResolvers<void>()
  const paths=['a','b'].map(c=>'/studio/media/'+'d'.repeat(64)+'/'+c.repeat(64)+'/original-v1')
  Object.assign(reader,{file:(id:string)=>files.find(f=>f.file_id===id),downloadOriginal:async(id:string)=>{
    requests.push(id)
    if(requests.length===2)await deferred.promise
    return {content_path:paths[files.findIndex(f=>f.file_id===id)]}
  }})
  const view=renderer()
  const headline=async (path:string)=>{
    const html=await view.render('pages/ProjectBrowser.vue',{testReader:reader as never},path)
    return html.match(/class="heading-left"[^>]*>.*?<p[^>]*>([^<]*)<\/p>/s)?.[1]
  }
  assert.equal(await headline(base),'项目选用 · 原剪辑')
  for(const path of [base,base+'/package']){
    assert.match(await headline(path+'?version=v2') || '',/^正在查看 · 再剪版.*项目选用 · 原剪辑$/)
    assert.equal(await headline(path+'?version=missing'),'当前修订没有此成果版本')
  }
  const page=await renderer().mount('components/drama/ShortDramaProject.vue',{reader,tab:'delivery'},base)
  try{
    assert.equal(requests.length,0)
    await page.click('download-media')
    assert.deepEqual(clicks,[paths[0]])
    await page.click('download-media')
    await page.navigate(base+'?version=v2')
    deferred.resolve()
    await page.settle()
    assert.deepEqual(clicks,[paths[0]])
    assert.match(page.html(),/交付记录 1/)
    await page.click('download-media')
    await page.navigate(base+'/package?version=v2')
    await page.click('download-media')
    assert.deepEqual(requests,[id(10),id(10),id(11),id(11)])
    assert.deepEqual(clicks,[paths[0],paths[1],paths[1]])
    for(const url of [base+'?version=missing',base+'/package?version=missing']){
      await page.navigate(url)
      assert.doesNotMatch(page.html(),/download-media|正片.mp4/)
    }
    assert.equal(body.deliverables[0].selected_version_key,'v1')
  }finally{deferred.resolve();page.unmount()}
})

test('legacy delivery outputs are retrieved individually without duplicate actions on uploads or documents',async()=>{
  const reader=dramaReader(), body=reader.content.ai_short_drama!
  const files=reader.project.manifest.files
  files[0].path='参考说明.md'
  files[1].path='第一场.mp4'
  files[2].path='封面.jpg'
  const commit=id(52),key='upload_'+commit.replaceAll('-','')
  const upload={...files[1],file_id:id(51),role:'deliverable',path:'deliverables/master/'+commit+'/第一场.mp4'}
  files.push(upload)
  const old={...body.deliverables[0],key:'preview',file_ids:files.slice(0,3).map(f=>f.file_id),versions:[],selected_version_key:null}
  body.deliverables=[old,{...old,key,title:'第一场.mp4',file_ids:[upload.file_id]}]
  Object.assign(reader,{file:(id:string)=>files.find(f=>f.file_id===id)})
  const render=(path:string)=>renderer().render('components/drama/ShortDramaProject.vue',{reader,tab:'delivery'},'/ai_short_drama/'+reader.projectID+'/delivery/'+path)
  for (const path of ['preview','preview/package']){
    const html=await render(path)
    assert.equal(html.match(/data-testid="download-media"/g)?.length,2)
    assert.equal(html.match(/data-testid="download-file"/g)?.length,1)
  }
  assert.doesNotMatch(await render('preview/package?version=unknown'),/download-media|download-file/)
  const html=await render(key)
  assert.match(html,/download-original/)
  assert.doesNotMatch(html,/download-media/)
})

test('the video overview plays the same shot as the desk and bypasses the old progress page', async () => {
  const reader = videoReader()
  const shot = reader.content.video.storyboards[0]
  const movie = {file_id:id(7),path:'original.mp4',content_ref:{store_id:id(8),artifact_id:id(9),version_id:id(10)}}
  reader.project.manifest.files.push(movie)
  shot.result_file_ids.push(movie.file_id)
  const link=(key,position)=>'/projects?tab='+key+(position?'&target='+position.target:'')
  const render = renderer()
  const html=await render.render('components/video/VideoOverview.vue',{reader,link})
  assert.match(html,/video-open/)
  assert.match(html,/tab=desk.*target=board(?:%2F|\/)a/)
  assert.doesNotMatch(html,/tab=shots/)
})

test('MV and legacy catalog, stage menu and previous overview links land on the business overview with playable shots',async t=>{
  const previous=globalThis.window
  globalThis.window={localStorage:{getItem:()=>null}}
  t.after(()=>{globalThis.window=previous})
  const view=renderer()
  for(const category of ['creative_video','video']){
    const reader=videoReader()
    reader.project.manifest.category=category
    const movie={file_id:id(7),path:'original.mp4',content_ref:{store_id:id(8),artifact_id:id(9),version_id:id(10)}}
    reader.project.manifest.files.push(movie)
    if(category==='video')reader.content.video.storyboards[0].result_file_ids.push(movie.file_id)
    else reader.content={creative_video:{brief:{goal:'江面来船'},rights:[],sequences:[],shots:[{key:'a',take_keys:['t']}],
      takes:[{key:'t',shot_key:'a',file_id:id(7),status:'candidate'}],edits:[],packages:[]}}
    for(const tab of ['overview','panorama','assets']){
      const path='/projects?category='+category+'&project='+id(1)+'&tab='+tab
      const html=await view.render('pages/ProjectBrowser.vue',{testReader:reader},path)
      assert.ok(html.includes('video-map')&&html.includes('overview-shots')&&html.includes('video-open'),category+' '+tab)
      assert.doesNotMatch(html,/还没有过程稿|制作过程|imported_take/)
      assert.match(html,category==='video'?/target=board(?:%2F|\/)a/:/target=shot(?:%2F|\/)a/)
    }
  }
})

test('a shot-only portrait or costume stays in history without becoming the shared look', async t => {
  const previous = globalThis.IntersectionObserver
  globalThis.IntersectionObserver = class {
    constructor(private done: Function) {}
    observe(target: unknown) {
      this.done([{target, isIntersecting:true, intersectionRect:{width:300,height:400}}])
    }
    unobserve() {}
    disconnect() {}
  } as any
  t.after(() => { globalThis.IntersectionObserver = previous })
  const ui = renderer()
  for (const kind of ['wardrobe','character']) {
    const {reader,owner,base} = lookReader()
    const adult = owner.states[1]
    const local = 'look_'+'a'.repeat(32)
    const image = (key:string, n:number, state_key='young') => ({
      key, state_key, label:key===local?'本镜试拍':'共用形象', purpose:'image',
      file_refs:[{purpose:'image',file_id:id(n)}], generation_record_file_ids:[], review:{state:'unreviewed'},
    })
    const files = reader.project.manifest.files
    for (const f of files) f.path = f.path.replace('.md','.png')
    Object.assign(reader, {file:(key:string)=>files.find(f=>f.file_id===key), thumbnail:async(key:string)=>'blob:'+key})
    Object.assign(owner,{kind,states:owner.states.slice(0,1),versions:[image(local,11)],file_ids:[id(10)],reference_file_ids:[]})
    const path=base+'/materials/'+kind+'/lead/young'
    const check = async (url:string, expected?:number, localAvailable=true) => {
      const before=JSON.stringify(reader.content)
      const page=await ui.mount('components/drama/ShortDramaProject.vue',{reader,tab:kind},url,{routerView:true})
      try {
        const html=page.html()
        const images=Array.from(html.matchAll(/class="image-open"[^>]*><img src="blob:([^"]+)"/g),m=>m[1])
        assert.deepEqual(images,expected?[id(expected)]:[],kind+' '+url)
        if (localAvailable) assert.match(html,/本镜试拍/)
        else assert.doesNotMatch(html,/本镜试拍/)
        assert.equal(JSON.stringify(reader.content),before)
      } finally { page.unmount() }
    }
    await check(path,10)
    await check(path+'?version='+local,11)
    await check(path+'?version=missing')
    owner.file_ids=[]
    await check(path)
    Object.assign(owner,{versions:[image('shared',12),image(local,11)]})
    await check(path,12)
    Object.assign(owner,{selected_versions:[{purpose:'image',state_key:'young',version_key:local}]})
    await check(path,11)
    owner.states.push(adult)
    Object.assign(owner,{versions:[image('shared',12),image(local,11,'adult')],selected_versions:[]})
    await check(path,12,false)
    await check(path.replace('/young',''),12,false)
    await check(path.replace('/young','/adult'))
    await check(path.replace('/young','/adult')+'?version='+local,11)
    await check(path+'?version='+local,undefined,false)
    const heading = async (url:string) => {
      const html = await ui.render('pages/ProjectBrowser.vue',{testReader:reader},url)
      return html.match(/class="heading-left"[^>]*>.*?<p[^>]*>([^<]*)<\/p>/s)?.[1]
    }
    assert.match(await heading(path+'?version='+local) || '',/11岁.*当前造型没有此版本/)
    assert.match(await heading(path.replace('/young','')+'?version='+local) || '',/22岁.*本镜试拍/)
  }
})
