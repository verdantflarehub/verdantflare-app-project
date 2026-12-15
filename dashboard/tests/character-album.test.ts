import test from 'node:test'
import assert from 'node:assert/strict'
import { albumLimitRejection, createProjectEditor } from '../src/platform/project-edit.ts'
import { parseProjectContent, type ProjectOpen } from '../src/platform/project-content.ts'
import { projectSources } from '../src/platform/project-source.ts'
import { businessChanges } from '../src/platform/project-revision-diff.ts'
import type { AppSDK, Json } from '../src/platform/types.ts'
import type { MCPRequestError } from '../src/platform/client.ts'
import { renderer } from './vue-render.ts'

const id = (n: number) => `01900000-0000-7000-8000-${String(n).padStart(12, '0')}`
const CHARACTER = id(1), MUSIC = id(40)
const hrefs = (html: string) => [...html.matchAll(/href="([^"]+)"/g)].map(m => m[1].replaceAll('&amp;', '&'))
const crumb = (html: string, label: string) => {
  const match = html.match(new RegExp(`<a\\b[^>]*href="([^"]+)"[^>]*>${label}</a>`))
  assert.ok(match, 'missing breadcrumb ' + label)
  return new URL(match[1].replaceAll('&amp;', '&'), 'https://app.invalid')
}
function characterReader() {
  const project = { project_id: CHARACTER, revision_id: id(2), head_revision_id: id(2), can_write: true, manifest: { name: '晴子 v2 · 角色设计', category: 'character', files: [], domain_documents: [], asset_refs: [], run_refs: [] } }
  const content = { overview: '角色', character: { name: '晴子', portrait_file_id: null, portrait_prompt: null, sheet_file_id: null, sheet_prompt: null, fields: [], extensions: [{ key: 'ext1', title: '001 · 晴子日常写真集', overview: null, prompt: null, image_file_id: null, fields: [], reference_file_ids: [], result_file_ids: [], file_ids: [] }] } }
  return { projectID: CHARACTER, project, content, dispose: () => {} }
}
const card = (kind: 'album' | 'appearance', unit: string, key: string, project = CHARACTER) => ({ card_kind: kind, title: kind === 'album' ? '001 · 晴子日常写真集' : '晴子单曲 · 01 晴日练习室 MV', cover: null, badge: kind === 'album' ? null : 'MV', count: kind === 'album' ? 12 : null, role_label: kind === 'album' ? null : '主演', source: { project_id: project, unit_kind: unit, unit_key: key }, pinned_revision: kind === 'album' ? null : { revision_id: id(2), latest: true }, editable: kind === 'album', action: kind === 'album' ? 'open_local' : 'open_source', access: 'ok', updated_at: '2026-12-07T00:00:00Z' })
function cardsRead(name: string, args: Record<string, unknown>) {
  if (name === 'project.character_cards') return Promise.resolve(args.card_kind === 'album' ? { cards: [card('album', 'character_extension', 'ext1')], next_cursor: null, total: 1 } : { cards: [card('appearance', 'music_mv', 'mv1', MUSIC)], next_cursor: null })
  if (name === 'project.list') return Promise.resolve({ items: [{ project_id: CHARACTER, head_revision_id: id(2), category: 'character', name: '晴子 v2 · 角色设计', updated_at: '2026-12-07T00:00:00Z', can_write: true }], next_cursor: null })
  return Promise.reject(new Error('unexpected ' + name))
}

test('extFilter=album survives detail breadcrumb return; project name, project list and category crumbs drop it', async () => {
  const render = renderer(), reader = characterReader()
  const detail = await render.render('pages/ProjectBrowser.vue', { testReader: reader as never }, `/projects?category=character&project=${CHARACTER}&tab=extensions&item=ext1&extFilter=album`)
  const back = crumb(detail, '角色扩展')
  assert.equal(back.searchParams.get('extFilter'), 'album'); assert.equal(back.searchParams.get('item'), null); assert.equal(back.searchParams.get('tab'), 'extensions')
  assert.equal(back.searchParams.get('revision'), null)
  for (const label of ['晴子 v2 · 角色设计', '项目管理', '角色设计']) assert.equal(crumb(detail, label).searchParams.get('extFilter'), null, label + ' must clear extFilter')
  assert.equal(crumb(detail, '晴子 v2 · 角色设计').searchParams.get('tab'), null)

  const list = await render.render('pages/ProjectBrowser.vue', { testReader: reader as never }, back.pathname + back.search)
  assert.match(list, /data-testid="character-gallery"/)
  assert.match(list, /data-filter="album"[^>]*aria-pressed="true"|aria-pressed="true"[^>]*data-filter="album"/)
  assert.doesNotMatch(list, /placeholder="搜索名称或概述"/, 'gallery replaces the old extension search list')
  const chip = hrefs(list).find(h => h.includes('tab=extensions') && !h.includes('extFilter'))
  assert.ok(chip, '全部 chip clears extFilter')
  assert.doesNotMatch(list, /[?&]kind=/, 'extFilter never reuses kind')
})

test('mounted extensions tab links albums with extFilter and appearances without it; legacy list filters cannot surface archives in the works directory', async () => {
  const render = renderer({ read: cardsRead })
  const page = await render.mount('pages/ProjectBrowser.vue', { testReader: characterReader() as never }, `/projects?category=character&project=${CHARACTER}&tab=extensions&extFilter=album`)
  let links = hrefs(page.html())
  assert(links.some(h => h.includes('item=ext1') && h.includes('extFilter=album') && h.includes('tab=extensions') && !h.includes('revision=')), 'album opens detail and keeps the filter')
  page.unmount()
  const all = await render.mount('pages/ProjectBrowser.vue', { testReader: characterReader() as never }, `/projects?category=character&project=${CHARACTER}&tab=extensions`)
  links = hrefs(all.html())
  const mv = links.find(h => h.includes(`project=${MUSIC}`))
  assert.ok(mv); assert.match(mv, /category=music/); assert.match(mv, /tab=mvs/); assert.match(mv, /item=mv1/)
  assert.doesNotMatch(mv, /revision|extFilter/)
  assert.match(all.html(), /data-testid="new-album"/)
  all.unmount()
  const list = await render.mount('pages/ProjectBrowser.vue', {}, '/projects?category=character&extFilter=album')
  const open = hrefs(list.html()).find(h => h.includes(`project=${CHARACTER}`))
  assert.equal(open, undefined); assert.doesNotMatch(list.html(), /全部项目/); assert.match(list.html(), /影视剧制作/); assert.doesNotMatch(list.html(), /晴子 v2 · 角色设计/)
  list.unmount()
})

test('album limit rejection is shown verbatim instead of the generic unconfirmed-save message', async () => {
  const reason = '单本写真集最多 99 张结果图'
  const limit = { code: 'INVALID_ARGUMENT', message: 'Project request failed', request_id: 'r', details: { document_type: 'project-content', path: 'character/extensions/ext1/result_file_ids', reason } }
  assert.equal(albumLimitRejection(limit), reason)
  assert.equal(albumLimitRejection({ ...limit, details: { ...limit.details, path: 'globals/hero/character_source' } }), undefined)
  assert.equal(albumLimitRejection({ ...limit, code: 'DEPENDENCY_UNAVAILABLE' }), undefined)
  assert.equal(albumLimitRejection(null), undefined)
  for (const [data, message, state] of [[limit, reason, 'failed'], [{ ...limit, details: { path: 'project-content', reason: 'schema validation failed' } }, '未确认保存结果，请查询或恢复原保存。', 'failed']] as const) {
    const records = new Map<string, string>()
    const context = { userId: id(91), organizationId: id(92), stationId: id(93), projectId: null, appId: 'project', installationId: id(94), contextRevision: '1' }
    const sdk = { context: { get: () => context, subscribe: () => () => {} }, lifecycle: { subscribe: () => () => {} }, app: { request: async () => ({ status: 400, data: data as unknown as Json }) } } as unknown as AppSDK
    const storage = { getItem: (k: string) => records.get(k) ?? null, setItem: (k: string, v: string) => { records.set(k, v) }, removeItem: (k: string) => { records.delete(k) } }
    const editor = createProjectEditor(sdk, storage, CHARACTER)
    await editor.begin(id(2), { upsert_files: [{ file_id: id(3), path: 'project-content.json', role: 'domain', text: '{}', mime: 'application/json' }] })
    await assert.rejects(editor.submit(), (error: Error) => error.message === message)
    assert.equal(editor.state(), state)
    editor.dispose()
  }
})

test('new album dialog shows the 99-image limit', async () => {
  const g = globalThis as Record<string, unknown>, saved = { document: g.document, HTMLElement: g.HTMLElement }
  g.document = { activeElement: null }; g.HTMLElement = class {}
  try {
    const reader = characterReader()
    const html = await renderer().render('components/ProjectEditDialog.vue', { reader, mode: 'extension' })
    assert.match(html, /新建写真集/)
    assert.match(html, /data-testid="album-limit-hint"[^>]*>单本写真集最多 99 张结果图/)
    assert.doesNotMatch(await renderer().render('components/ProjectEditDialog.vue', { reader, mode: 'rename' }), /album-limit-hint/)
  } finally { g.document = saved.document; g.HTMLElement = saved.HTMLElement }
})

function mvProject(revision = id(42), parent?: string): ProjectOpen {
  return { project_id: MUSIC, revision_id: revision, head_revision_id: revision, ...(parent ? { parent_revision_id: parent } : {}), can_write: true, manifest: { name: '晴子单曲测试项目', category: 'music', files: [], domain_documents: [], asset_refs: [], run_refs: [] } }
}
function mvContent(cast: unknown, songCast?: unknown) {
  return JSON.stringify({ schema_version: 1, kind: 'project-content', category: 'music', music: { songs: [{ key: 'song1', title: '晴日', fields: [], ...(songCast ? { cast: songCast } : {}) }], mvs: [{ key: 'mv1', title: '01 晴日练习室 MV', fields: [], cast }] } })
}
const source = (revision = id(2)) => ({ project_id: CHARACTER, revision_id: revision, reference_file_ids: [id(70), id(71)] })

test('MV cast parses castMember strictly and only on music.mvs[]', () => {
  const parsed = parseProjectContent(mvContent([{ key: 'haruko', name: '晴子', role: 'lead', character_source: source() }, { key: 'extra', name: '路人', role: 'cameo', character_source: null }], [{ key: 'x', name: 'y', role: 'lead' }]), mvProject())
  const mv = parsed.music!.mvs[0]
  assert.deepEqual(mv.cast, [{ key: 'haruko', name: '晴子', role: 'lead', character_source: source() }, { key: 'extra', name: '路人', role: 'cameo', character_source: null }])
  assert.equal(parsed.music!.songs[0].cast, undefined, 'songs never carry cast')
  assert.equal(parseProjectContent(mvContent(null), mvProject()).music!.mvs[0].cast, undefined)
  const bad: unknown[] = [
    [{ key: 'a', name: '甲', role: 'hero', character_source: null }],
    [{ key: 'a', name: '甲', role: 'lead', character_source: null }, { key: 'a', name: '乙', role: 'support', character_source: null }],
    [{ key: 'a', name: '甲', role: 'lead', character_source: null, portrait_file_id: null }],
    [{ key: 'a', name: '甲', role: 'lead', character_source: { ...source(), reference_file_ids: [] } }],
    [{ key: 'a', name: '甲', role: 'lead', character_source: { ...source(), reference_file_ids: [id(70), id(70)] } }],
    [{ key: 'a', name: '甲', role: 'lead', character_source: { ...source(), revision_id: 'rev' } }],
    Array.from({ length: 101 }, (_, i) => ({ key: 'k' + i, name: 'n', role: 'support', character_source: null })),
  ]
  for (const cast of bad) assert.throws(() => parseProjectContent(mvContent(cast), mvProject()), Error, JSON.stringify(cast).slice(0, 80))
})

test('MV cast bindings appear as character sources and as per-actor revision changes', () => {
  const before = parseProjectContent(mvContent([{ key: 'haruko', name: '晴子', role: 'lead', character_source: source(id(2)) }]), mvProject())
  const [mvSource] = projectSources(before)
  assert.equal(mvSource.key, 'project:mvcast:mv1:haruko'); assert.equal(mvSource.category, 'character')
  assert.equal(mvSource.project_id, CHARACTER); assert.equal(mvSource.revision_id, id(2))
  assert.equal(mvSource.item, 'mv1'); assert.equal(mvSource.ownerGroup, 'mvs'); assert.match(mvSource.purpose, /MV 演员 · 主演/)
  assert.deepEqual(mvSource.sourceReferenceFileIds, [id(70), id(71)])
  assert.equal(projectSources(parseProjectContent(mvContent([{ key: 'extra', name: '路人', role: 'cameo', character_source: null }]), mvProject())).length, 0, 'unbound actors are not sources')
  assert.deepEqual(businessChanges(before, before), [])
  const upgraded = parseProjectContent(mvContent([{ key: 'haruko', name: '晴子', role: 'lead', character_source: source(id(5)) }]), mvProject())
  const changed = businessChanges(before, upgraded)
  assert.equal(changed.length, 1); assert.equal(changed[0].key, 'music/mvs/mv1/cast/haruko'); assert.match(changed[0].after!.label, /MV 演员 · 01 晴日练习室 MV · 晴子/)
  const added = businessChanges(parseProjectContent(mvContent([]), mvProject()), before)
  assert.equal(added.length, 1); assert.equal(added[0].before, undefined)
  const removed = businessChanges(before, parseProjectContent(mvContent([]), mvProject()))
  assert.equal(removed.length, 1); assert.equal(removed[0].after, undefined)
})

test('MV unit page shows each actor with the bound character project and pinned revision', async () => {
  const content = parseProjectContent(mvContent([{ key: 'haruko', name: '晴子', role: 'lead', character_source: source() }, { key: 'extra', name: '路人', role: 'cameo', character_source: null }]), mvProject())
  const reader = { projectID: MUSIC, project: mvProject(), content, dispose: () => {} }
  const characterOpen = { project_id: CHARACTER, revision_id: id(2), manifest: { name: '晴子 v2 · 角色设计', category: 'character', files: [], domain_documents: [] } }
  const opened: unknown[] = []
  const view = await renderer({ read: (name, args) => { opened.push([name, args]); return name === 'project.open' ? Promise.resolve(characterOpen) : Promise.reject(new Error('unexpected ' + name)) } })
    .mount('pages/ProjectBrowser.vue', { testReader: reader as never }, `/projects?category=music&project=${MUSIC}&tab=mvs&item=mv1`)
  const html = view.html()
  assert.match(html, /data-testid="mv-cast"/)
  const haruko = html.split('data-testid="mv-cast-haruko"')[1].split('</article>')[0]
  assert.match(haruko, /晴子/); assert.match(haruko, /主演/)
  assert.match(haruko, /晴子 v2 · 角色设计/, 'bound character project name')
  assert.match(haruko, new RegExp(id(2)), 'pinned revision')
  assert.match(haruko, /2 张/)
  assert.doesNotMatch(haruko, /来源不可访问/)
  assert.deepEqual(opened, [['project.open', { project_id: CHARACTER, revision_id: id(2) }]], 'reads exactly the pinned source revision')
  const extra = html.split('data-testid="mv-cast-extra"')[1].split('</article>')[0]
  assert.match(extra, /客串/); assert.match(extra, /未绑定角色项目/)
  const links = hrefs(haruko)
  assert(links.some(h => h.includes(`project=${CHARACTER}`) && h.includes(`revision=${id(2)}`) && h.includes('category=character')), 'opens the fixed character source')
  assert(links.some(h => h.includes('tab=references') && new URL(h, 'https://app.invalid').searchParams.get('reference') === 'project:mvcast:mv1:haruko'), 'links to the reference detail')
  view.unmount()
})

test('MV unit page shows 来源不可访问 for a revoked actor source and keeps the rest of the MV browsable', async () => {
  const content = parseProjectContent(mvContent([{ key: 'haruko', name: '晴子', role: 'lead', character_source: source() }]), mvProject())
  const reader = { projectID: MUSIC, project: mvProject(), content, dispose: () => {} }
  let PageError: typeof MCPRequestError | undefined
  const denied = renderer({ read: () => Promise.reject(new PageError!('当前身份没有访问权限。', 403, 'PERMISSION_DENIED')) })
  PageError = denied.module('platform/client.ts').MCPRequestError as typeof MCPRequestError
  const view = await denied.mount('pages/ProjectBrowser.vue', { testReader: reader as never }, `/projects?category=music&project=${MUSIC}&tab=mvs&item=mv1`)
  const html = view.html()
  const haruko = html.split('data-testid="mv-cast-haruko"')[1].split('</article>')[0]
  assert.match(haruko, /data-testid="mv-cast-unavailable"[^>]*>来源不可访问/)
  assert.match(haruko, /当前账号没有读取此内容的权限/)
  assert.match(haruko, new RegExp(id(2)), 'reference metadata kept')
  for (const kept of ['基本信息', '创作参考', '01 晴日练习室 MV']) assert.match(html, new RegExp(kept), kept + ' still rendered')
  view.unmount()
})

test('album detail breadcrumb return and a tab round trip keep loaded deep pages and restore the scroll position', async () => {
  const albumCard = (n: number) => ({ ...card('album', 'character_extension', `ext${n}`), title: `${String(n).padStart(3, '0')} · 深页写真集` })
  const calls: string[] = []
  let scroll = 0
  const restored: number[] = []
  const read = (name: string, args: Record<string, unknown>) => {
    if (name !== 'project.character_cards') return Promise.reject(new Error('unexpected ' + name))
    calls.push(`${args.card_kind}:${args.cursor || ''}`)
    if (args.card_kind === 'appearance') return Promise.resolve({ cards: [], next_cursor: null })
    return Promise.resolve(args.cursor === 'a24' ? { cards: [albumCard(25)], next_cursor: null, total: 25 } : { cards: Array.from({ length: 24 }, (_, i) => albumCard(i + 1)), next_cursor: 'a24', total: 25 })
  }
  const base = characterReader()
  const reader = { ...base, content: { ...base.content, character: { ...base.content.character, extensions: [{ ...base.content.character.extensions[0], key: 'ext25', title: '025 · 深页写真集' }] } } }
  const render = renderer({ read, scroll: { get: () => scroll, restore: top => { restored.push(top) } } })
  const page = await render.mount('pages/ProjectBrowser.vue', { testReader: reader as never }, `/projects?category=character&project=${CHARACTER}&tab=extensions&extFilter=album`, { routerView: true })
  await page.click('gallery-more')
  assert.match(page.html(), /025 · 深页写真集/)
  assert.deepEqual([...calls].sort(), ['album:', 'album:a24', 'appearance:'])

  scroll = 4321
  const detail = hrefs(page.html()).find(h => h.includes('item=ext25'))!
  await page.navigate(detail)
  assert.doesNotMatch(page.html(), /data-testid="character-gallery"/, 'detail unmounts the gallery')
  scroll = 0
  const back = crumb(page.html(), '角色扩展')
  assert.equal(back.searchParams.get('extFilter'), 'album')
  await page.navigate(back.pathname + back.search)
  assert.match(page.html(), /025 · 深页写真集/, 'deep page still shown after breadcrumb return')
  assert.equal(page.html().match(/data-card-kind="album"/g)?.length, 25)
  assert.equal(calls.length, 3, 'no first-page reload on return')
  assert.equal(restored.at(-1), 4321, 'scroll restored to the list position')

  scroll = 777
  await page.navigate(crumb(page.html(), '角色设定').pathname + crumb(page.html(), '角色设定').search)
  assert.doesNotMatch(page.html(), /data-testid="character-gallery"/)
  const tab = crumb(page.html(), '角色扩展')
  assert.equal(tab.searchParams.get('extFilter'), 'album', 'tab link restores the filter')
  scroll = 0
  await page.navigate(tab.pathname + tab.search)
  assert.equal(page.html().match(/data-card-kind="album"/g)?.length, 25, 'tab round trip keeps loaded pages')
  assert.equal(calls.length, 3)
  assert.equal(restored.at(-1), 777)
  page.unmount()
})

test('explicit refresh drops kept gallery pages: leaving and returning re-requests the first pages', async () => {
  const calls: string[] = []
  const read = (name: string, args: Record<string, unknown>) => {
    if (name !== 'project.character_cards') return Promise.reject(new Error('unexpected ' + name))
    calls.push(`${args.card_kind}:${args.cursor || ''}`)
    return Promise.resolve(args.card_kind === 'album' ? { cards: [card('album', 'character_extension', 'ext1')], next_cursor: null, total: 1 } : { cards: [], next_cursor: null })
  }
  const page = await renderer({ read }).mount('pages/ProjectBrowser.vue', { testReader: characterReader() as never }, `/projects?category=character&project=${CHARACTER}&tab=extensions`, { routerView: true })
  assert.equal(calls.length, 2)
  const roundTrip = async () => {
    const setting = crumb(page.html(), '角色设定'); await page.navigate(setting.pathname + setting.search)
    assert.doesNotMatch(page.html(), /data-testid="character-gallery"/)
    const back = crumb(page.html(), '角色扩展'); await page.navigate(back.pathname + back.search)
  }
  await roundTrip()
  assert.equal(calls.length, 2, 'plain tab round trip reuses kept pages')
  await page.click('project-refresh')
  await roundTrip()
  assert.equal(calls.length, 4, 'after 刷新 the gallery reloads instead of restoring the old pages')
  assert.deepEqual(calls.slice(2).sort(), ['album:', 'appearance:'])
  assert.match(page.html(), /001 · 晴子日常写真集/)
  page.unmount()
})

test('MV shows its bound character source, falls back to 来源不可访问 when revoked, and stays browsable', async () => {
  const content = parseProjectContent(mvContent([{ key: 'haruko', name: '晴子', role: 'lead', character_source: source() }]), mvProject())
  const reader = { projectID: MUSIC, project: mvProject(), content, dispose: () => {} }
  const at = `/projects?category=music&project=${MUSIC}&tab=references&reference=${encodeURIComponent('project:mvcast:mv1:haruko')}`
  const characterOpen = { project_id: CHARACTER, revision_id: id(2), manifest: { name: '晴子 v2 · 角色设计', category: 'character', files: [], domain_documents: [] } }
  const ok = renderer({ read: name => name === 'project.open' ? Promise.resolve(characterOpen) : Promise.reject(new Error('unexpected ' + name)) })
  const shown = await ok.mount('pages/ProjectBrowser.vue', { testReader: reader as never }, at)
  let html = shown.html()
  assert.match(html, /MV 演员 · 主演 · 01 晴日练习室 MV/)
  assert.match(html, /当前权限：已读取此固定修订/); assert.match(html, /晴子 v2 · 角色设计/)
  shown.unmount()

  // The revoked source answers 403; the error comes from the page's own module graph so readerError recognises it.
  let PageError: typeof MCPRequestError | undefined
  const denied = renderer({ read: () => Promise.reject(new PageError!('当前身份没有访问权限。', 403, 'PERMISSION_DENIED')) })
  PageError = denied.module('platform/client.ts').MCPRequestError as typeof MCPRequestError
  const view = await denied.mount('pages/ProjectBrowser.vue', { testReader: reader as never }, at)
  html = view.html()
  assert.match(html, /来源不可访问/)
  assert.match(html, /当前账号没有读取此内容的权限/)
  assert.match(html, /MV 演员 · 主演 · 01 晴日练习室 MV/, 'reference metadata kept')
  const usage = hrefs(html).find(h => h.includes('tab=mvs') && h.includes('item=mv1'))
  assert.ok(usage, 'link back to the MV unit remains')
  view.unmount()

  const mvList = await renderer({ read: () => Promise.reject(new Error('revoked')) }).mount('pages/ProjectBrowser.vue', { testReader: reader as never }, `/projects?category=music&project=${MUSIC}&tab=mvs`)
  assert.match(mvList.html(), /01 晴日练习室 MV/, 'the MV itself is still browsable')
  mvList.unmount()
})
