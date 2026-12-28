import test from 'node:test'
import assert from 'node:assert/strict'
import { parseProjectContent, type ProjectOpen } from '../src/platform/project-content.ts'
import { musicReturnRoute, musicSourceEntry, musicVersionRoute } from '../src/platform/music-production.ts'
import { projectSources, projectSourceRoute } from '../src/platform/project-source.ts'
import { businessChanges } from '../src/platform/project-revision-diff.ts'
import { renderer } from './vue-render.ts'
const id = (n: number) => `018ef89a-0000-7000-8000-${String(n).padStart(12, '0')}`
function fixture() {
  const project: ProjectOpen = { project_id: id(1), revision_id: id(2), head_revision_id: id(2), can_write: true, manifest: { name: '专辑', category: 'music', domain_documents: [], files: [{ file_id: id(10), path: 'demo.wav', content_ref: { store_id: id(20), artifact_id: id(21), version_id: id(22) } }] } }
  const v = { key: 'demo1', label: 'Demo 第一版', kind: 'demo', basis_revision_id: id(3), parent_version_key: null as string | null, change_note: '调整第二段歌词', review: { state: 'unreviewed', record_file_id: null }, file_refs: [{ file_id: id(10), content_ref: { ...project.manifest.files[0].content_ref }, purpose: 'output' }], sources: [] as any[] }
  const raw = { schema_version: 1, kind: 'project-content', category: 'music', music: { songs: [{ key: 'song', title: '第一首', lyrics: '第一段\n第二段', production: { versions: [v], selected_version_key: null as string | null } }] } }
  return { project, raw, v, parse: () => parseProjectContent(JSON.stringify(raw), project) }
}
test('music production rejects stale bytes, cycles, foreign files, missing selections and wrong kinds', () => {
  for (const mutate of [
    (f: ReturnType<typeof fixture>) => { f.v.file_refs[0].content_ref.version_id = id(99) },
    (f: ReturnType<typeof fixture>) => { f.v.parent_version_key = 'demo1' },
    (f: ReturnType<typeof fixture>) => { f.v.file_refs[0].file_id = id(99) },
    (f: ReturnType<typeof fixture>) => { f.raw.music.songs[0].production.selected_version_key = 'absent' },
    (f: ReturnType<typeof fixture>) => { f.v.kind = 'video' },
    (f: ReturnType<typeof fixture>) => { f.v.file_refs[0].purpose = 'sample' },
    (f: ReturnType<typeof fixture>) => { f.v.sources.push({ project_id: id(9), revision_id: id(8), item_key: 'song', kind: 'song', version_key: 'one', file_id: null }) },
  ]) { const f = fixture(); mutate(f); assert.throws(f.parse, /音乐制作版本/) }
  const f = fixture(); assert.equal(f.parse().music!.songs[0].production!.versions[0].label, 'Demo 第一版')
})
test('source ownership, fixed version and external return route are validated independently', () => {
  const f = fixture(), source = { project_id: id(1), revision_id: id(2), kind: 'song' as const, item_key: 'song', version_key: 'demo1', file_id: null }
  assert.equal(musicSourceEntry(f.parse().music, source).key, 'song')
  assert.throws(() => musicSourceEntry(f.parse().music, { ...source, version_key: 'missing' }), /不属于/)
  const route = musicVersionRoute({ q: '专辑', sort: 'name' }, source)
  assert.equal(route.query.revision, id(2)); assert.equal(route.query.version, 'demo1')
  const fileTarget = musicVersionRoute({}, { ...source, version_key: null, file_id: id(10) })
  assert.equal(fileTarget.query.tab, 'files'); assert.equal(fileTarget.query.file, id(10)); assert.equal(fileTarget.query.item, undefined)
  for (const bad of ['https://evil.invalid/projects', '//evil.invalid/projects', '/projects?category=video', '/projects?category=music&project=no']) assert.equal(musicReturnRoute(bad), undefined)
  const back = `/projects?category=music&project=${id(1)}&revision=${id(2)}&tab=mvs&item=mv&version=one&fromMusic=old`
  assert.equal(new URL(musicReturnRoute(back)!, 'https://example.invalid').searchParams.has('fromMusic'), false)
})
test('music references and revision comparison use the registered version, not the latest source', () => {
  const f = fixture()
  f.v.sources.push({ project_id: id(5), revision_id: id(6), kind: 'model', item_key: 'voice', version_key: null, file_id: id(7) })
  const parsed = f.parse(), sources = projectSources(parsed)
  assert.equal(sources.length, 1); assert.equal(sources[0].ownerGroup, 'songs'); assert.equal(sources[0].ownerVersion, 'demo1')
  const route = projectSourceRoute(f.project, sources[0], { q: '专辑' })
  assert.equal(route.query.revision, id(6)); assert.equal(route.query.tab, 'files'); assert.equal((route.query as Record<string, unknown>).file, id(7)); assert.equal(route.query.fromCategory, 'music')
  assert.equal(route.query.fromReference, sources[0].key)
  const before = structuredClone(parsed); before.music!.songs[0].production!.versions = []
  assert.equal(businessChanges(before, parsed)[0].key, 'music/songs/song/version/demo1')
  parsed.music!.songs[0].production!.selected_version_key = 'demo1'
  assert.ok(businessChanges(f.parse(), parsed).some(c => c.key === 'music/songs/song/selected'))
})
test('version detail distinguishes browsing, adoption, master and absent fixed versions', async () => {
  const f = fixture(), detail = f.parse().music!.songs[0], render = renderer(), reader = { project: f.project, file: () => f.project.manifest.files[0] }
  const html = await render.render('components/MusicProduction.vue', { reader, detail, group: 'songs' })
  assert.match(html, /Demo 第一版/); assert.match(html, /实际选用：未选定/); assert.match(html, /未添加母带/); assert.match(html, /调整第二段歌词/); assert.match(html, /选用当前版本/)
  const absent = await render.render('components/MusicProduction.vue', { reader, detail, group: 'songs' }, '/projects?version=absent')
  assert.match(absent, /没有此制作版本/); assert.doesNotMatch(absent, /选用当前版本/); assert.doesNotMatch(absent, /调整第二段歌词/)
  delete detail.production
  const legacy = await render.render('components/MusicProduction.vue', { reader, detail, group: 'songs' })
  assert.match(legacy, /尚未登记制作版本/); assert.match(legacy, /未添加母带/); assert.doesNotMatch(legacy, /选用当前版本/)
})

test('viewing a master keeps actual adoption separate and displays only its own review and note', async () => {
  const f = fixture()
  f.raw.music.songs[0].production.versions.push({ ...structuredClone(f.v), key: 'master1', label: '母带第一版', kind: 'master', parent_version_key: 'demo1', change_note: '母带响度调整' })
  f.raw.music.songs[0].production.selected_version_key = 'demo1'
  const detail = f.parse().music!.songs[0], reader = { project: f.project, file: () => f.project.manifest.files[0] }
  const html = await renderer().render('components/MusicProduction.vue', { reader, detail, group: 'songs' }, '/projects?version=master1')
  assert.match(html, /实际选用：Demo 第一版/); assert.match(html, /母带响度调整/); assert.match(html, /未审核/)
  assert.doesNotMatch(html, /调整第二段歌词/); assert.doesNotMatch(html, /未添加母带/)
  assert.equal(detail.production!.selected_version_key, 'demo1')
})

test('rejected versions stay in history but disappear from current listening and fixed links do not substitute', async () => {
  const { currentMusicOutput, visibleMusicVersions } = await import('../src/platform/music-production.ts')
  const f = fixture()
  f.v.review.state = 'rejected'; f.v.label = 'Archived candidate'
  f.raw.music.songs[0].production.versions.push({ ...structuredClone(f.v), key: 'demo2', label: 'V9 试听', parent_version_key: 'demo1', change_note: '新伴奏', review: { state: 'unreviewed', record_file_id: null } })
  f.raw.music.songs[0].production.selected_version_key = 'demo1'
  const detail = f.parse().music!.songs[0], reader = { project: f.project, file: () => f.project.manifest.files[0] }, render = renderer()
  assert.equal(detail.production!.versions.length, 2)
  assert.deepEqual(visibleMusicVersions(detail.production).map(v => v.key), ['demo2'])
  assert.equal(currentMusicOutput(detail), id(10))
  const html = await render.render('components/MusicProduction.vue', { reader, detail, group: 'songs' })
  assert.match(html, /V9 试听/); assert.doesNotMatch(html, /Archived candidate/); assert.match(html, /实际选用：未选定/)
  const archived = await render.render('components/MusicProduction.vue', { reader, detail, group: 'songs' }, '/projects?version=demo1')
  assert.match(archived, /已归档/); assert.doesNotMatch(archived, /新伴奏|选用当前版本/)
  detail.production!.versions[1].review.state = 'rejected'
  detail.result_file_ids = [id(10)]
  assert.equal(currentMusicOutput(detail), undefined)
  const empty = await render.render('components/MusicProduction.vue', { reader, detail, group: 'songs' })
  assert.match(empty, /暂无可试听版本/); assert.doesNotMatch(empty, /历史成果|尚未登记制作版本|Archived candidate/)
  assert.equal(detail.production!.versions.length, 2)
})

for (const entry of ['MusicFixedSource', 'ProjectSourceDetail']) {
  test(entry + ' keeps a historical song on the source revision, then clears on denied reopen', async t => {
    const f = fixture(), ui = renderer()
    const source = { project_id: id(1), revision_id: id(2), kind: 'song', item_key: 'song', version_key: 'demo1', file_id: null }
    const opened = []
    let denied = false
    const Reader = ui.module('platform/project-reader.ts').ProjectReader
    Reader.prototype.load = async function () {
      opened.push([this.projectID, this.revisionID])
      if (denied) throw Error('来源不可访问')
      this.project = { ...f.project, head_revision_id: id(8) }
      this.content = f.parse()
    }
    const props = entry === 'MusicFixedSource' ? { source } : {
      reader: { project: { ...f.project, project_id: id(6) } },
      source: { ...source, category: 'music', key: 'ref', name: '片尾', purpose: '音乐来源', musicInput: source },
    }
    const view = await ui.mount('components/' + entry + '.vue', props)
    t.after(() => view.unmount())
    assert.deepEqual(opened, [[id(1), id(2)]])
    assert.match(view.html(), /Demo 第一版/)
    assert.match(view.html(), /demo.wav/)
    assert.match(view.html(), /播放音频/)
    assert.doesNotMatch(view.html(), /查看固定来源|打开来源详情|选用当前版本/)
    ui.lifecycle('hidden')
    await view.settle()
    assert.doesNotMatch(view.html(), /播放音频|第一首|demo.wav/)
    denied = true
    ui.lifecycle('active')
    await view.settle()
    assert.match(view.html(), /重试/)
    assert.doesNotMatch(view.html(), /播放音频|第一首|demo.wav/)
    assert.deepEqual(opened, [[id(1), id(2)], [id(1), id(2)]])
  })
}

test('fixed music sources never use model output as a sample or substitute for an archived version', async t => {
  const f = fixture(), ui = renderer()
  const model = { ...f.v, kind: 'model', key: 'voice1', label: '演唱样例' }
  const song = f.parse().music!.songs[0]
  const source = { project_id: id(1), revision_id: id(2), kind: 'model', item_key: 'voice', version_key: 'voice1', file_id: null }
  ui.module('platform/project-reader.ts').ProjectReader.prototype.load = async function () {
    this.project = f.project
    this.content = { music: { voice: { models: [{ ...song, key: 'voice', production: { versions: [model] } }] } } }
  }
  const view = await ui.mount('components/MusicFixedSource.vue', { source })
  t.after(() => view.unmount())
  assert.match(view.html(), /未登记可试听/)
  assert.doesNotMatch(view.html(), /播放音频/)
  const sample = { ...f.project.manifest.files[0], file_id: id(30), path: 'sample.wav' }
  f.project.manifest.files.push(sample)
  model.file_refs.push({ file_id: sample.file_id, content_ref: sample.content_ref, purpose: 'sample' })
  ui.lifecycle('active')
  await view.settle()
  assert.equal(view.html().match(/播放音频/g)?.length, 1)
  assert.match(view.html(), /sample.wav/)
  model.review.state = 'rejected'
  ui.lifecycle('active')
  await view.settle()
  assert.match(view.html(), /此版本已归档/)
  assert.doesNotMatch(view.html(), /播放音频|下载原件|sample.wav/)
})

test('song version usage retries failed reads, and legacy audio keeps its own lookup', async t => {
  const f = fixture()
  const content = f.parse()
  const detail = content.music!.songs[0]
  const reader = { project: f.project, content, file: () => f.project.manifest.files[0] }
  let offline = true
  const ui = renderer({ read: async (tool, args) => {
    assert.equal(tool, 'project.list')
    if (offline) throw Error('offline')
    return { items: args.category === 'creative_video' ? [{
      project_id: id(6), head_revision_id: id(7), category: 'creative_video', name: '夜航',
      music_uses: [{ kind: 'edit', key: 'cut', number: 1, revision_id: id(2),
        file_id: id(10), content_ref: f.project.manifest.files[0].content_ref }],
    }] : [] }
  } })
  const view = await ui.mount('components/MusicProduction.vue', { reader, detail, group: 'songs' })
  t.after(() => view.unmount())
  await view.toggle('music-usage', true)
  assert.match(view.html(), /暂时无法核对关联作品/)
  assert.doesNotMatch(view.html(), /未找到这版音频/)
  offline = false
  await view.click('retry-usage')
  assert.match(view.html(), /夜航 · 剪辑方案 1/)
  assert.match(view.html(), /tab=edit.*edit=cut/)
  const legacy = { ...detail, production: undefined, result_file_ids: [id(10)] }
  const render = (group: string) => ui.render('components/MusicProduction.vue', { reader, detail: legacy, group })
  assert.match(await render('songs'), /这版音频的使用位置/)
  assert.doesNotMatch(await render('voice'), /这版音频的使用位置/)
})
