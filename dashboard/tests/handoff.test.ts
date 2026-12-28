import test from 'node:test'
import assert from 'node:assert/strict'
import { renderer } from './vue-render.ts'

const id = (n: number) => '01900000-0000-7000-8000-' + String(n).padStart(12, '0')
const field = (value: string, n = 7) => ({ value, human: true, version: id(n) })
const ref = { project_id: id(1), revision_id: id(2), object: 'song/track2' }
const file = {
  file_id: id(4),
  path: 'mix/master.wav',
  content_ref: { store_id: id(5), artifact_id: id(6), version_id: id(8) },
}
const chosen = { ...field(file.file_id), file_version: file.content_ref.version_id }
function song() {
  return {
    project_id: id(1),
    revision_id: id(2),
    head_revision_id: id(22),
    manifest: {
      category: 'music',
      name: '回声',
      files: [file],
      domain_documents: [],
      extensions: {
        'studio.workbench': {
          'song/track1': { title: field('只有候选'), candidate: chosen },
          'song/track2': { title: field('第二首'), selected: chosen },
          'song/track3': { title: field('已失效'), selected: { ...chosen, file_version: id(9) } },
          'song/track4': { title: field('未确认'), selected: { ...chosen, human: false } },
        },
      },
    },
  }
}
function host(t, read) {
  const store = new Map<string, string>()
  const storage = {
    getItem: (k) => store.get(k) ?? null,
    setItem: (k, v) => store.set(k, v),
    removeItem: (k) => store.delete(k),
  }
  for (const [name, value] of Object.entries({
    window: { localStorage: storage },
    document: {
      activeElement: null,
      visibilityState: 'visible',
      addEventListener() {},
      removeEventListener() {},
    },
  })) {
    const old = Object.getOwnPropertyDescriptor(globalThis, name)
    Object.defineProperty(globalThis, name, { value, configurable: true })
    t.after(() => {
      if (old) Object.defineProperty(globalThis, name, old)
      else Reflect.deleteProperty(globalThis, name)
    })
  }
  const sent = []
  const ui = renderer({
    read,
    request: async (args) => {
      if (args.path === '/api/v1/project/list')
        return { status: 200, data: { creation_groups: [], can_create_personal: true } }
      sent.push(args)
      return { status: 503, data: {} }
    },
  })
  return { ui, store, sent }
}
function listOrSong(tool, args) {
  if (tool === 'project.list') {
    assert.equal(args.category, 'music')
    return { items: [{ project_id: id(1), head_revision_id: id(2), category: 'music', name: '回声' }] }
  }
  assert.equal(tool, 'project.open')
  assert.deepEqual(args, { project_id: id(1), revision_id: id(2) })
  return song()
}
async function choose(view) {
  await view.fill('mv-source-mode', true)
  await view.settle()
  assert.match(view.html(), /mv-source-project/)
  await view.fill('mv-source-project', id(1))
  await view.settle()
  assert.match(view.html(), /第二首/)
  assert.doesNotMatch(view.html(), /只有候选|已失效|未确认/)
  await view.change('mv-source-track', ref.object)
  assert.match(view.html(), /mix\/master.wav/)
}
test('MV creation pins an explicitly chosen track, even when the source head has changed', async (t) => {
  const { ui, sent, store } = host(t, listOrSong)
  const view = await ui.mount(
    'pages/CreateProjectPage.vue',
    { modal: true, initialCategory: 'creative_video' },
    '/projects?format=mv',
    { routerView: true },
  )
  t.after(() => view.unmount())
  await view.fill('project-name', '回声现场')
  await view.fill('mv-source-mode', true)
  await view.submit('submit-project')
  assert.equal(sent.length, 0)
  await choose(view)
  await view.submit('submit-project')
  assert.equal(sent.length, 1)
  assert.equal(sent[0].body.production_format, 'mv')
  assert.deepEqual(sent[0].body.source_work, ref)
  assert.deepEqual(JSON.parse([...store.values()][0]).request, sent[0].body)
})
test('switching format or suspending the creation form clears the song until explicitly selected again', async (t) => {
  const { ui, sent } = host(t, listOrSong)
  const view = await ui.mount(
    'pages/CreateProjectPage.vue',
    { modal: true, initialCategory: 'creative_video' },
    '/projects?format=mv',
    { routerView: true },
  )
  t.after(() => view.unmount())
  await view.fill('project-name', '回声现场')
  await choose(view)
  ui.lifecycle('hidden')
  await view.settle()
  assert.doesNotMatch(view.html(), /mix\/master.wav/)
  ui.lifecycle('active')
  await view.settle()
  await view.submit('submit-project')
  assert.equal(sent.length, 0)
  await choose(view)
  await view.fill('production-format', 'dance')
  await view.submit('submit-project')
  assert.equal(sent.length, 1)
  assert.equal(sent[0].body.production_format, 'dance')
  assert.ok(!('source_work' in sent[0].body))
})
test('MV brief loads the exact handed-off version and stops when the audio is no longer readable', async (t) => {
  let denied = false
  const { ui, sent } = host(t, (tool, args) => {
    if (denied) throw Error('denied')
    return listOrSong(tool, args)
  })
  const project = {
    project_id: id(11),
    revision_id: id(12),
    manifest: {
      category: 'creative_video',
      files: [],
      domain_documents: [],
      extensions: { 'studio.production_format': 'mv', 'studio.source_work': ref },
    },
  }
  const open = () => ui.mount('components/creative/CreativeVideoEditor.vue', { reader: { project } })
  const view = await open()
  try {
    assert.ok(view.html().includes(ref.revision_id), view.html().slice(0, 900))
    assert.match(view.html(), /第二首 · mix\/master.wav/)
    assert.doesNotMatch(view.html(), /选择音乐项目|解除候选/)
  } finally {
    view.unmount()
  }
  denied = true
  const second = await open()
  try {
    assert.match(second.html(), /无法核对 MV/)
    assert.doesNotMatch(second.html(), /master.wav|第二首/)
    assert.equal(sent.length, 0)
  } finally {
    second.unmount()
  }
})

const draftKey = 'draft/story2'
const source = { project_id: id(51), revision_id: id(52), object: draftKey }
const script = (revision: number, content: number) => {
  const final = {
    prompt: field('渡口对白 ' + content, content),
    final: field(id(content), content + 10),
    characters: field('船夫'),
    scenes: field('渡口 ' + content),
  }
  return {
    project_id: id(51),
    revision_id: id(revision),
    head_revision_id: id(59),
    can_write: true,
    manifest: {
      name: '渡口',
      category: 'script',
      files: [],
      domain_documents: [],
      extensions: { 'studio.workbench': { main: { prompt: field('另一稿') }, [draftKey]: final } },
    },
  }
}
test('a film is reused for the same final text across unrelated revisions, while a new final may start a new production', async (t) => {
  let allowed = true
  const { ui, sent } = host(t, (name, args) => {
    if (name === 'project.list')
      return {
        items: [
          {
            project_id: id(60),
            head_revision_id: id(61),
            name: '原作短片',
            category: 'ai_short_drama',
            source_work: source,
          },
        ],
      }
    if (!allowed) throw Error('denied')
    assert.deepEqual(args, { project_id: id(51), revision_id: id(52) })
    return script(52, 70)
  })
  for (const [current, readable] of [
    [70, true],
    [71, true],
    [72, false],
  ]) {
    allowed = readable
    const project = script(59, current)
    const view = await ui.mount('components/ProjectHandoff.vue', {
      project,
      object: draftKey,
      fields: project.manifest.extensions['studio.workbench'][draftKey],
      disabled: false,
    })
    try {
      assert.match(view.html(), /打开影视剧 · 原作短片/)
      assert.equal(view.html().includes('begin-handoff'), current === 71)
      if (!allowed) assert.match(view.html(), /关联定稿暂时无法核对/)
    } finally {
      view.unmount()
    }
  }
  assert.equal(sent.length, 0)
})
test('film source shows exactly the fixed script, compares changed sections on request and never changes the film', async (t) => {
  const reads = []
  const { ui, sent } = host(t, (name, args) => {
    assert.equal(name, 'project.open')
    reads.push(args)
    return args.revision_id ? script(52, 70) : script(59, 71)
  })
  const project = {
    project_id: id(60),
    revision_id: id(61),
    manifest: { category: 'ai_short_drama', extensions: { 'studio.source_work': source } },
  }
  const view = await ui.mount('components/ProjectHandoff.vue', {
    project,
    object: 'main',
    fields: {},
    disabled: false,
  })
  t.after(() => view.unmount())
  assert.match(view.html(), /渡口对白 70/)
  assert.doesNotMatch(view.html(), /渡口对白 71|另一稿/)
  assert.ok(view.html().includes('target=draft/story2') || view.html().includes('target=draft%2Fstory2'))
  await view.click('compare-script')
  assert.match(view.html(), /分场变化/)
  assert.match(view.html(), /正文变化/)
  assert.doesNotMatch(view.html(), /人物小传变化/)
  assert.match(view.html(), /最新稿　渡口对白 71/)
  assert.deepEqual(reads, [{ project_id: id(51), revision_id: id(52) }, { project_id: id(51) }])
  assert.equal(sent.length, 0)
})
test('returning to a script from a film focuses the original draft even when it is not the first', async (t) => {
  const { ui, sent } = host(t, (name, args) => (name === 'project.list' ? { items: [] } : script(59, 71)))
  const view = await ui.mount(
    'pages/ProjectBrowser.vue',
    {},
    '/projects?category=script&project=' + id(51) + '&tab=desk&target=draft%2Fstory2',
    { routerView: true },
  )
  t.after(() => view.unmount())
  assert.match(view.html(), /渡口对白 71/)
  assert.doesNotMatch(view.html(), /另一稿/)
  assert.ok(
    sent.every((item) => item.path !== '/api/v1/project/create' && item.path !== '/api/v1/project/edit'),
  )
})

test('direct MV imports remain a project audio source, not an extra shot or model image', async (t) => {
  const { ui, sent } = host(t, () => {
    throw Error('must not load a separate music project')
  })
  const image = {
    file_id: id(30),
    path: 'frame.png',
    content_ref: { store_id: id(31), artifact_id: id(32), version_id: id(33) },
  }
  const project = {
    project_id: id(40),
    revision_id: id(41),
    head_revision_id: id(41),
    can_write: true,
    manifest: {
      category: 'creative_video',
      name: '现场',
      files: [file, image],
      domain_documents: [],
      extensions: {
        'studio.production_format': 'mv',
        'studio.workbench': {
          'mv/soundtrack': { reference: chosen },
          main: { prompt: field('近景'), reference: { ...field(image.file_id), file_version: id(33) } },
        },
      },
    },
  }
  const reader = { project }
  const mount = (page) =>
    ui.mount(
      'components/ProjectWorkbench.vue',
      { reader, page, focus: 'main', link: () => '/projects' },
      '/projects',
      { routerView: true },
    )
  const desk = await mount('desk')
  try {
    assert.match(desk.html(), /本片音源/)
    const refs = desk.html().match(/参考资料<select[^>]*>(.*?)<\/select>/)?.[1] || ''
    assert.match(refs, /frame[.]png/)
    assert.doesNotMatch(refs, /master[.]wav/)
    assert.match(desk.html(), /预览项目原件.*master[.]wav/)
    assert.match(desk.html(), /accept="image\/jpeg,image\/png,image\/webp"/)
    assert.doesNotMatch(desk.html(), /object-mv|导入本片音频|原参考已变化|该参考仅供/)
  } finally {
    desk.unmount()
  }
  const assets = await mount('assets')
  try {
    assert.match(assets.html(), /MV 本片音源/)
  } finally {
    assets.unmount()
  }
  const editor = await ui.mount('components/creative/CreativeVideoEditor.vue', { reader })
  try {
    assert.match(editor.html(), /已固定本片修订/)
    assert.match(editor.html(), /master.wav/)
    assert.doesNotMatch(editor.html(), /选择音乐项目|解除候选/)
  } finally {
    editor.unmount()
  }
  assert.equal(sent.length, 0)
})
for (const kind of ['script', 'music'] as const) {
  test(kind + ' handoff keeps its fixed source while the parent shows the busy state', async (t) => {
    const { ui, sent } = host(t, () => ({ items: [] }))
    const project = kind === 'script' ? script(59, 71) : song()
    const object = kind === 'script' ? draftKey : ref.object
    const view = await ui.mount(
      'components/ProjectHandoff.vue',
      { project, object, fields: project.manifest.extensions['studio.workbench'][object], disabled: false },
      '/projects',
      { routerView: true },
    )
    t.after(() => view.unmount())
    await view.click('begin-handoff')
    await view.fill('project-name', '渡口')
    await view.submit('submit-project')
    assert.equal(sent.length, 1)
    assert.equal(sent[0].body.category, kind === 'script' ? 'ai_short_drama' : 'creative_video')
    assert.deepEqual(sent[0].body.source_work, {
      project_id: project.project_id,
      revision_id: project.revision_id,
      object,
    })
  })
}

test('previewing a different mix keeps existing MVs reachable but cannot silently create one from the old mix', async (t) => {
  const project = song()
  project.head_revision_id = project.revision_id
  project.can_write = true
  const other = { file_id: id(14), path: 'mix/demo.wav', content_ref: { ...file.content_ref, version_id: id(15) } }
  project.manifest.files.push(other)
  const { ui, sent } = host(t, () => ({ items: [{
    category: 'creative_video', production_format: 'mv', name: '舞台版',
    project_id: id(50), head_revision_id: id(51), source_work: ref,
  }] }))
  const reader = { project, media: async () => 'blob:audio' }
  const view = await ui.mount('components/ProjectWorkbench.vue',
    { reader, page: 'desk', focus: ref.object, link: () => '/projects' }, '/projects', { routerView: true })
  t.after(() => view.unmount())
  assert.match(view.html(), /再制作一个 MV/)
  // The other track references the very same file. Object identity still matters.
  await view.fill('compare-object', 'song/track1')
  assert.match(view.html(), /打开 MV · 舞台版/)
  assert.match(view.html(), /对比试听 · 只有候选/)
  assert.equal(view.html().match(/<audio /g)?.length, 1)
  assert.doesNotMatch(view.html(), /begin-handoff|download-selected|preview-version|track-start/)
  await view.click('object-song/track2')
  assert.match(view.html(), /再制作一个 MV/)
  await view.fill('preview-version', other.file_id)
  assert.match(view.html(), /打开 MV · 舞台版/)
  assert.doesNotMatch(view.html(), /begin-handoff/)
  assert.match(view.html(), /回到已选版/)
  await view.fill('preview-version', '')
  await view.click('begin-handoff')
  const dialog = view.html().split('<dialog').at(-1)
  assert.match(dialog, /第二首.*master.wav/)
  assert.doesNotMatch(dialog, /create-category|production-format|mv-source-mode/)
  assert.match(dialog, /制作 MV/)
  assert.equal(sent.length, 0)
})

test('an open MV form cannot retarget to a changed source revision before submission', async (t) => {
  const { shallowReactive } = await import('vue')
  const project = shallowReactive(song())
  const { ui, sent } = host(t, () => ({ items: [] }))
  const view = await ui.mount('components/ProjectHandoff.vue',
    { project, object: ref.object, fields: project.manifest.extensions['studio.workbench'][ref.object], disabled: false },
    '/projects', { routerView: true })
  t.after(() => view.unmount())
  await view.click('begin-handoff')
  await view.fill('project-name', '试看片')
  project.revision_id = id(32)
  await view.settle()
  await view.submit('submit-project')
  assert.match(view.html(), /来源已变化/)
  assert.match(view.html(), /type="submit" disabled/)
  assert.equal(sent.length, 0)
})

function linkedMV() {
  return {
    project_id: id(40), revision_id: id(41), head_revision_id: id(41), can_write: true,
    manifest: { name: '舞台版', category: 'creative_video', files: [], domain_documents: [],
      extensions: { 'studio.production_format': 'mv', 'studio.source_work': ref } },
  }
}

test('only an editable MV can compare mixes, and changes to other songs never offer a replacement', async t => {
  const project = linkedMV()
  const { ui, sent } = host(t, (tool, args) => {
    assert.equal(tool, 'project.open')
    return { ...song(), revision_id: args.revision_id || id(22) }
  })
  for (const state of [{can_write: false}, {production_phase:'approved'}, {head_revision_id:id(99)}, {}]) {
    const view = await ui.mount('components/ProjectHandoff.vue', {
      project: { ...project, ...state }, fields: {}, object: 'main', disabled: false,
    })
    try {
      if (Object.keys(state).length) assert.doesNotMatch(view.html(), /更换音源/)
      else {
        await view.click('replace-audio')
        assert.match(view.html(), /原曲选用的音源没有变化/)
        assert.doesNotMatch(view.html(), /仅替换本片音源/)
        ui.lifecycle('hidden')
        await view.settle()
        assert.doesNotMatch(view.html(), /第二首|更换音源/)
        ui.lifecycle('active')
        await view.settle()
        assert.match(view.html(), /第二首/)
        assert.doesNotMatch(view.html(), /仅替换本片音源/)
      }
    } finally { view.unmount() }
  }
  assert.equal(sent.length, 0)
})

test('MV recovery binds both revisions, target song, parent and brief', async () => {
  const ui = renderer()
  const { orderedEdit, verifyEditReadback, editHash } = ui.module('platform/project-edit.ts')
  const project = linkedMV()
  const audio = { project_id: ref.project_id, object: ref.object, from_revision_id: ref.revision_id, to_revision_id: id(22) }
  const req = { project_id: project.project_id, expected_revision_id: project.revision_id, commit_id: id(44), changes: { set_mv_audio: audio } }
  assert.deepEqual(orderedEdit(req), req)
  const { createHash } = await import('node:crypto')
  assert.equal(await editHash(req), createHash('sha256').update(JSON.stringify(req)).digest('hex'))
  for (const patch of [{project_id:req.project_id}, {object:'../a'}, {object:''}, {from_revision_id:id(22)}, {extra:true}]) {
    assert.throws(() => orderedEdit({ ...req, changes:{ set_mv_audio: {...audio, ...patch} } }))
  }
  assert.throws(() => orderedEdit({ ...req, changes:{ ...req.changes, set_metadata:{name:'other'} } }))
  const updated = { ...project, parent_revision_id: req.expected_revision_id, revision_id:id(43) }
  await assert.rejects(verifyEditReadback(req, updated), /本片音源/)
  updated.manifest.extensions['studio.source_work'] = { ...ref, revision_id:id(22) }
  await verifyEditReadback(req, updated)
  await assert.rejects(verifyEditReadback(req, { ...updated, parent_revision_id:id(91) }), /本片音源/)
  updated.manifest.domain_documents = [{ document_type:'project-content',file_id:id(51) }]
  const document = async () => ({text:JSON.stringify({
    schema_version:1,kind:'project-content',category:'creative_video',
    creative_video:{direction:'music_video',brief:{key:'main',file_id:null,goal:'拍摄'},rights:[],concepts:[],selected_concept_key:null,
      sequences:[],shots:[],takes:[],edits:[],delivery_variants:[],reviews:[],packages:[],
      music_source:{kind:'project_file',project_id:ref.project_id,revision_id:ref.revision_id,file_id:file.file_id,content_ref:file.content_ref}},
  })})
  await assert.rejects(verifyEditReadback(req, updated, document), /任务书音源/)
})

test('a late take from the old mix is retained but cannot be selected against the new mix', () => {
  const { previewSelectable, previewInputsFor, inputVersions } = renderer().module('platform/workbench.ts')
  const project=linkedMV()
  const row={prompt:field('按副歌摇镜')}
  const candidate={...file,path:'workbench/candidate/shot.mp4'}
  project.manifest.files=[candidate]
  const basis=previewInputsFor(project,row)
  const stamps = {[file.content_ref.version_id]:inputVersions('creative_video',row)}
  const board={main:{...row,generation:{candidate_inputs:stamps}}}
  assert.equal(previewSelectable(project,board,'main',file.file_id),true)
  stamps[file.content_ref.version_id]=basis
  assert.equal(previewSelectable(project,board,'main',file.file_id),true)
  project.manifest.extensions['studio.source_work']={...ref,revision_id:id(22)}
  assert.equal(previewSelectable(project,board,'main',file.file_id),false)
  assert.equal(project.manifest.files[0],candidate)
})

test('MV workbench compares pinned audio, cancels cleanly and recovers the exact human switch', async t => {
  const { ui, sent, store } = host(t, (name, args) => {
    assert.equal(name, 'project.open')
    assert.equal(args.project_id, ref.project_id)
    const next = structuredClone(song())
    if (args.revision_id === ref.revision_id) return next
    assert.equal(args.revision_id, undefined)
    next.revision_id = id(22)
    next.manifest.files[0].content_ref.version_id = id(33)
    next.manifest.extensions['studio.workbench'][ref.object].selected.file_version = id(33)
    return next
  })
  const requested = []
  ui.module('platform/project-reader.ts').ProjectReader.prototype.media = async function (key) {
    requested.push([this.project.revision_id, key])
    return 'blob:' + this.project.revision_id
  }
  const project = linkedMV()
  project.manifest.extensions['studio.workbench'] = { main: {title: field('副歌 · 侧面近景')} }
  const view = await ui.mount('components/ProjectWorkbench.vue', { reader:{project}, page:'desk', focus:'main', link:()=>'/projects' }, '/projects', {routerView:true})
  try {
    await view.click('replace-audio')
    assert.deepEqual(requested, [[ref.revision_id,file.file_id],[id(22),file.file_id]])
    await view.click('confirm-mix')
    assert.equal(sent.length,0)
    await view.mediaMetadata('mix-0',5,1)
    await view.mediaMetadata('mix-1',3,1.25)
    await view.click('beat-0')
    await view.click('beat-1')
    assert.match(view.html(), /缩短2.00 秒.*拍点晚0.25 秒/)
    assert.match(view.html(), /换源后需复核的镜头.*副歌 · 侧面近景/)
    await view.click('cancel-mix')
    assert.equal(sent.length,0)
    assert.equal(store.size,0)
    await view.click('replace-audio')
    await view.mediaMetadata('mix-0',5)
    await view.mediaMetadata('mix-1',3)
    await view.click('confirm-mix')
    assert.equal(sent.length,1)
    assert.equal(sent[0].path,'/api/v1/project/edit')
    const request=sent[0].body
    assert.equal(request.project_id,project.project_id)
    assert.equal(request.expected_revision_id,project.revision_id)
    assert.deepEqual(request.changes,{set_mv_audio:{project_id:ref.project_id,object:ref.object,from_revision_id:ref.revision_id,to_revision_id:id(22)}})
    assert.match(view.html(),/查询原单/)
    await view.click('query-save')
    assert.equal(sent[1].path,'/api/v1/project/commit_status')
    assert.deepEqual(sent[1].body,{project_id:project.project_id,commit_id:request.commit_id})
    assert.equal(sent.filter(r=>r.path.endsWith('/edit')).length,1)
    assert.equal(project.manifest.extensions['studio.source_work'].revision_id,ref.revision_id)
  } finally { view.unmount() }
})
