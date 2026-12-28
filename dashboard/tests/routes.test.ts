import test from 'node:test'
import assert from 'node:assert/strict'
import { canonicalRoute, legacyStudioTarget, nativeRunTarget, projectTarget, worldTarget, useAssetTarget } from '../src/platform/route-links.ts'
import { continuityTargets, dramaBreadcrumb, dramaBrowserTarget, parseDramaPath, rememberDramaListContext } from '../src/platform/drama-route.ts'
import { reviewPath } from '../src/platform/set-review.ts'
const a = '01900000-0000-7000-8000-000000000001', b = '01900000-0000-7000-8000-000000000002'
test('fixed review path is canonical before host echo and keeps state outside the reserved review suffix', () => {
  const path = reviewPath({kind:'project',project_id:a,content_revision_id:b,material_key:'street',state_key:'day',version_key:'v1'},'a'.repeat(64))
  assert.equal(canonicalRoute('project',path),path)
  assert.equal(parseDramaPath(path)?.review,true)
  assert.equal(parseDramaPath(path)?.state,'day')
})
test('short-drama music source selection survives legacy links and host route canonicalization without revision', () => {
  const reference = 'project:music:music_control'
  const fixed = `/ai_short_drama/${a}/references?reference=${encodeURIComponent(reference)}`
  const legacy = `/projects?category=ai_short_drama&project=${a}&tab=references&revision=${b}&reference=${reference}`
  assert.equal(canonicalRoute('project', legacy), fixed)
  assert.equal(canonicalRoute('project', fixed), fixed)
  const crumbs = dramaBreadcrumb(parseDramaPath(fixed)!, {})
  assert.deepEqual(crumbs.slice(-3).map(row => row.label), ['剪辑', '项目配乐', '本剧使用的版本'])
  assert.equal(crumbs.at(-2)?.to.material, 'music_control')
  assert.equal(canonicalRoute('project', fixed.replace('/references?', '/materials/music?')), `/ai_short_drama/${a}/materials/music`)
})
test('legacy bookmarks preserve filters and app route while stripping drama revision', () => {
  const path = `/projects?project=${a}&revision=${b}&category=video&q=summer&tab=cast&item=lead`
  assert.deepEqual(legacyStudioTarget(path), { appId: 'project', path })
  assert.deepEqual(legacyStudioTarget(`/projects?mode=world&asset=${a}&version=${b}&asset_type=music-work`), { appId: 'world', path: `/?asset=${a}&version=${b}&asset_type=music-work` })
  assert.deepEqual(legacyStudioTarget('/projects?view=files'), { appId: 'project', path: '/projects' })
  assert.deepEqual(legacyStudioTarget('/projects?view=files&project=' + a), { appId: 'project', path: '/workspace?project=' + a })
  assert.deepEqual(legacyStudioTarget('/projects?mode=world&view=files&asset=' + a), { appId: 'world', path: '/?asset=' + a })
  assert.equal(canonicalRoute('project', '/use-asset?asset=' + a + '&version=' + b), '/use-asset?asset=' + a + '&version=' + b)
  assert.equal(canonicalRoute('project', '/?category=music'), '/projects?category=music')
  for (const category of ['image', 'character', 'music', 'video', 'creative_video']) assert.equal(canonicalRoute('project', '/' + category), '/projects?category=' + category)
  assert.equal(canonicalRoute('project', '/ai_short_drama'), '/ai_short_drama')
  assert.equal(canonicalRoute('project', `/projects?category=ai_short_drama&project=${a}&revision=${b}&tab=location&material=bath&state=day&find=room`), `/ai_short_drama/${a}/materials/location/bath/day?q=room`)
  assert.equal(canonicalRoute('project', `/ai_short_drama?project=${a}&revision=${b}&tab=location&material=bath&state=day&returnMaterial=x&compare=v1`), `/ai_short_drama/${a}/materials/location/bath/day`)
})
test('drama breadcrumbs match top-level business tabs, include historical version/package/continuity/shared detail and recall list filters', () => {
  const listView = parseDramaPath(`/ai_short_drama/${a}/materials/location?revision=${b}&q=bath&status=ready`)!
  rememberDramaListContext(listView)
  assert.deepEqual(dramaBreadcrumb(listView, { work: '密室样片' }).map(c => c.label), ['项目管理', '影视剧制作', '密室样片', '场景'])

  for (const [kind, label] of [['character', '人物'], ['wardrobe', '服装造型'], ['prop', '道具'], ['location', '场景'], ['sound', '声音']] as const) {
    const kView = parseDramaPath(`/ai_short_drama/${a}/materials/${kind}?revision=${b}`)!
    assert.deepEqual(dramaBreadcrumb(kView, { work: '密室样片' }).map(c => c.label), ['项目管理', '影视剧制作', '密室样片', label])
  }

  for (const [path, labels] of [['music',['剪辑','项目配乐']]] as const) {
    const url = `/ai_short_drama/${a}/materials/${path}`
    assert.equal(canonicalRoute('project',url),url)
    assert.deepEqual(dramaBreadcrumb(parseDramaPath(url)!, {}).slice(-2).map(item => item.label), labels)
  }
  const detailView = parseDramaPath(`/ai_short_drama/${a}/materials/location/bath/day?revision=${b}&version=v2`)!
  const crumbs = dramaBreadcrumb(detailView, { work: '密室样片', material: '废弃浴室', state: '日景', version: 'V2' })
  assert.deepEqual(crumbs.map(c => c.label), ['项目管理', '影视剧制作', '密室样片', '场景', '废弃浴室', '日景', 'V2'])
  assert.equal(crumbs[3].to.query.q, 'bath')
  assert.equal(crumbs[3].to.query.status, 'ready')
  assert.equal(crumbs[4].to.state, undefined)

  const setupView = parseDramaPath(`/ai_short_drama/${a}/materials/location/anxi/morning/setups/s03_whip?revision=${b}`)!
  assert.equal(setupView.setup, 's03_whip')
  assert.equal(canonicalRoute('project', `/ai_short_drama/${a}/materials/location/anxi/morning/setups/s03_whip?revision=${b}`), `/ai_short_drama/${a}/materials/location/anxi/morning/setups/s03_whip`)
  const setupCrumbs = dramaBreadcrumb(setupView, { work: '张飞鞭督邮', material: '安喜县临河街区', state: '清晨自然光', setup: 'S03 马桩鞭打' })
  assert.deepEqual(setupCrumbs.map(c => c.label), ['项目管理', '影视剧制作', '张飞鞭督邮', '场景', '安喜县临河街区', '清晨自然光', 'S03 马桩鞭打'])
  assert.equal(setupCrumbs[5].to.setup, undefined)

  const pkgView = parseDramaPath(`/ai_short_drama/${a}/delivery/trailer/package?revision=${b}`)!
  assert.deepEqual(dramaBreadcrumb(pkgView, { work: '密室样片', deliverable: '样片预告' }).map(c => c.label), ['项目管理', '影视剧制作', '密室样片', '成果与交付', '样片预告', '交付包'])

  const contListView = parseDramaPath(`/ai_short_drama/${a}/script/continuity?revision=${b}`)!
  assert.deepEqual(dramaBreadcrumb(contListView, { work: '密室样片' }).map(c => c.label), ['项目管理', '影视剧制作', '密室样片', '连续性'])
  const contView = parseDramaPath(`/ai_short_drama/${a}/script/continuity/sh01?revision=${b}`)!
  assert.deepEqual(dramaBreadcrumb(contView, { work: '密室样片', shot: '镜头一' }).map(c => c.label), ['项目管理', '影视剧制作', '密室样片', '连续性', '镜头一'])

  const scriptRootView = parseDramaPath(`/ai_short_drama/${a}/script/body?revision=${b}`)!
  assert.deepEqual(dramaBreadcrumb(scriptRootView, { work: '密室样片', episode: '第一集' }).map(c => c.label), ['项目管理', '影视剧制作', '密室样片', '剧本正文'])
  const scriptSceneView = parseDramaPath(`/ai_short_drama/${a}/script/body/ep01/sc01?revision=${b}`)!
  const scriptSceneCrumbs = dramaBreadcrumb(scriptSceneView, { work: '密室样片', episode: '第一集', scene: '第一场' })
  assert.deepEqual(scriptSceneCrumbs.map(c => c.label), ['项目管理', '影视剧制作', '密室样片', '剧本正文', '第一集', '第一场'])
  assert.equal(scriptSceneCrumbs[4].to.scene, undefined)

  const prodRootView = parseDramaPath(`/ai_short_drama/${a}/production/shots?revision=${b}`)!
  assert.deepEqual(dramaBreadcrumb(prodRootView, { work: '密室样片', episode: '第一集' }).map(c => c.label), ['项目管理', '影视剧制作', '密室样片', '镜头制作'])
  const spacesView = parseDramaPath(`/ai_short_drama/${a}/production/spaces?revision=${b}`)!
  assert.deepEqual(dramaBreadcrumb(spacesView, { work: '密室样片', episode: '第一集' }).map(c => c.label), ['项目管理', '影视剧制作', '密室样片', '镜头制作', '场景白模与灯光'])

  const filesDetailView = parseDramaPath(`/ai_short_drama/${a}/files?revision=${b}&file=f1`)!
  assert.deepEqual(dramaBreadcrumb(filesDetailView, { work: '密室样片', detail: 'script.md' }).map(c => c.label), ['项目管理', '影视剧制作', '密室样片', '文件', 'script.md'])
})
test('short-drama project tabs keep the work instead of falling back to character and omit revision', () => {
  const here = `/ai_short_drama/${a}?revision=${b}`
  const cleared = Object.fromEntries(['item', 'episode', 'scene', 'shot', 'material', 'state', 'version', 'compare', 'deliverable', 'kind', 'find', 'fileType', 'status', 'view', 'purpose', 'segment', 'continuity', 'returnMaterial', 'file', 'fixed', 'run', 'reference', 'candidate', 'lighting', 'package'].map(key => [key, undefined]))
  const location = dramaBrowserTarget(here, { ...cleared, tab: 'location' })
  assert.deepEqual(location, { path: `/ai_short_drama/${a}/materials/location`, query: {} })
  assert.equal(location?.path.includes('/projects'), false)
  assert.deepEqual(dramaBrowserTarget(here, { ...cleared, tab: 'tasks' }), { path: `/ai_short_drama/${a}/production/shots`, query: {} })
  assert.deepEqual(dramaBrowserTarget(here, { ...cleared, tab: 'production' }), { path: `/ai_short_drama/${a}/production/shots`, query: {} })
  assert.deepEqual(dramaBrowserTarget(`/ai_short_drama/${a}/production/shots?revision=${b}`, { status: 'previs' }), { path: `/ai_short_drama/${a}/production/shots`, query: { status: 'previs' } })
  assert.deepEqual(dramaBrowserTarget(here, { ...cleared, tab: 'script' }), { path: `/ai_short_drama/${a}/script/body`, query: {} })
  assert.deepEqual(dramaBrowserTarget(`/ai_short_drama/${a}/materials/location?revision=${b}`, { q: '浴室', shown: undefined }), { path: `/ai_short_drama/${a}/materials/location`, query: { q: '浴室' } })
  assert.deepEqual(dramaBrowserTarget(here, { project: undefined, category: 'ai_short_drama', tab: undefined, revision: undefined }), { path: '/ai_short_drama', query: {} })
  assert.equal(dramaBrowserTarget('/projects?category=character&project=' + a, { tab: 'setting' }), undefined)
  assert.deepEqual(dramaBrowserTarget('/ai_short_drama', { project: a, revision: b, tab: undefined }), { path: `/ai_short_drama/${a}`, query: {} })
})
test('cross application targets contain only app identity and fixed business version', () => {
  assert.deepEqual(projectTarget(a, b), { appId: 'project', path: `/projects?project=${a}&revision=${b}` })
  assert.deepEqual(worldTarget(a, b), { appId: 'world', path: `/?asset=${a}&version=${b}` })
  assert.deepEqual(useAssetTarget(a, b), { appId: 'project', path: `/use-asset?asset=${a}&version=${b}` })
  assert.throws(() => useAssetTarget(a, 'head'))
  assert.throws(() => projectTarget(a, 'head'))
  assert.throws(() => worldTarget(a, 'latest'))
  for (const path of ['//outside.example/projects', '/projects?project=x&project=y', '/projects#other', '/projects/../world']) assert.throws(() => canonicalRoute('project', path))
})
test('native runs keep original IDs and only expose verified media task routes', () => {
  assert.deepEqual(nativeRunTarget('video', 'video_task_original'), { appId: 'video-mcp', path: '/dashboard/tasks/video_task_original' })
  assert.deepEqual(nativeRunTarget('image', 'imgtask-original'), { appId: 'image-mcp', path: '/dashboard/tasks/imgtask-original' })
  for (const [service, id] of [['music', 'unknown'], ['video', '../new'], ['image', 'id?submit=true'], ['video', '']]) assert.equal(nativeRunTarget(service, id), null)
})

test('file detail returns to the filtered batch without leaking its search into the project catalog',()=>{
  const path='/ai_short_drama/'+a+'/files?file=demo&shown=120&q=sample&fileType=document'
  const crumbs=dramaBreadcrumb(parseDramaPath(path)!,{detail:'sample'})
  const files=crumbs.find(item=>item.to.tab==='files')!.to.query
  assert.equal(files.q,'sample');assert.equal(files.shown,'120');assert.equal(files.fileType,'document')
  assert.notEqual(crumbs[1].to.query.q,'sample')
})

test('continuity links preserve episode and scene while normalizing to the current project', () => {
  const base = `/ai_short_drama/${a}/script/continuity`
  const legacy = `${base}/SH003?revision=${b}`
  assert.equal(canonicalRoute('project', legacy), base + '/SH003')
  for (const [episode, scene] of [['E1', 'S1'], ['E2', 'S1'], ['E2', 'S2']]) {
    const path = `${base}/${episode}/${scene}/SH003`
    const full = path + '?revision=' + b
    assert.equal(canonicalRoute('project', full), path)
    const view = parseDramaPath(full)!
    assert.deepEqual([view.episode, view.scene, view.continuity, view.query.revision], [episode, scene, 'SH003', b])
    assert.deepEqual(dramaBrowserTarget(legacy, { episode, scene }), {path, query:{}})
    assert.equal(dramaBrowserTarget(full, {tab:'production', shot:'SH003', continuity:undefined})?.path,
      `/ai_short_drama/${a}/production/shots/${episode}/${scene}/SH003`)
  }
})

test('incomplete or invalid continuity scopes never become legacy shot links', () => {
  const base = `/ai_short_drama/${a}/script/continuity`
  for (const suffix of ['E2/SH003', 'E2/S2/SH003/more', 'E2/S%2F2/SH003', 'E2/' + 's'.repeat(65) + '/SH003']) {
    assert.equal(parseDramaPath(base + '/' + suffix)?.continuity, undefined)
  }
  assert.equal(dramaBrowserTarget(base + '/SH003', {episode:'E2'})?.path, base)
})

test('continuity headings and chapters share the same matches including unlinked shots', () => {
  const shot = (episode: string, scene: string, title: string, key = 'SH003') =>
    ({episode:{key:episode}, scene:{key:scene}, key, title})
  const rows = [shot('E1','S1','放绳'), shot('E2','S1','接绳'), shot('E2','S2','收绳'), shot('E2','S3','无章节'), shot('E2','S1','灯灭','SH004')]
  for (const row of rows) assert.deepEqual(continuityTargets(rows, row.key, row.episode.key, row.scene.key), [row])
  assert.equal(continuityTargets(rows, 'SH003', '', '').length, 4)
  assert.deepEqual(continuityTargets(rows, 'SH004', '', ''), [rows[4]])
  assert.deepEqual(continuityTargets(rows, 'SH003', 'E2', ''), [])
  assert.deepEqual(continuityTargets(rows, 'SH003', 'E1', 'S2'), [])
})
