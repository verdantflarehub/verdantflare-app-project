import test from 'node:test'
import assert from 'node:assert/strict'
import { createReadClient, MCPRequestError } from '../src/platform/client.ts'
import { appearanceTarget, clearGalleryCache, currentGalleryEpoch, galleryCacheKey, rememberGallery, restoredGallery, createGalleryController, galleryCounts, galleryView, parseCardsPage, readCardPage, CARD_PAGE_LIMIT, ZERO_HIT_REQUEST_LIMIT, type CardsRequest, type GalleryState } from '../src/platform/character-cards.ts'
import type { AppSDK, Context, Json } from '../src/platform/types.ts'
import { renderer } from './vue-render.ts'

const id = (n: number) => `01900000-0000-7000-8000-${String(n).padStart(12, '0')}`
const CHARACTER = id(1)
function album(n: number, extra: Record<string, unknown> = {}) {
  return { card_kind: 'album', title: `00${n} · 晴子写真集`, cover: { project_id: CHARACTER, revision_id: id(2), file_id: id(100 + n) }, badge: null, count: 12, role_label: null, source: { project_id: CHARACTER, unit_kind: 'character_extension', unit_key: `ext${n}` }, pinned_revision: null, editable: true, action: 'open_local', access: 'ok', updated_at: '2026-12-06T08:00:00Z', ...extra }
}
function appearance(n: number, unit = 'music_mv', extra: Record<string, unknown> = {}) {
  return { card_kind: 'appearance', title: `参演作品 ${n}`, cover: null, badge: unit === 'music_mv' ? 'MV' : unit === 'drama_character' ? '短剧' : '创意视频', count: null, role_label: '主演', source: { project_id: id(500 + n), unit_kind: unit, unit_key: `unit${n}` }, pinned_revision: { revision_id: id(3), latest: n % 2 === 0 }, editable: false, action: 'open_source', access: 'ok', updated_at: '2026-12-07T08:00:00Z', ...extra }
}
const stale = (Error: typeof MCPRequestError = MCPRequestError) => new Error('服务暂时不可用，请重试。', 400, 'INVALID_ARGUMENT', { reason: 'cursor_stale' })
/** Scripted backend: responses per (card_kind, cursor); records every request. */
function backend(pages: Record<string, unknown | (() => unknown)>) {
  const calls: CardsRequest[] = []
  const read = async (args: CardsRequest) => {
    calls.push(args)
    const key = `${args.card_kind}:${args.cursor || ''}`
    if (!Object.hasOwn(pages, key)) throw Error('unexpected request ' + key)
    const value = pages[key]
    const result = typeof value === 'function' ? (value as () => unknown)() : value
    if (result instanceof Error) throw result
    return result
  }
  return { read, calls }
}
function control(read: (args: CardsRequest) => Promise<unknown>) {
  let state: GalleryState | undefined
  const controller = createGalleryController(read, CHARACTER, next => { state = next })
  return { controller, state: () => state! }
}

test('character_cards uses its dedicated read route and keeps the server error code and reason', async () => {
  const context: Context = { userId: 'user-a', organizationId: 'org-a', stationId: 'station-a', projectId: null, appId: 'project', installationId: 'installed-a', contextRevision: 'grant-a' }
  const paths: string[] = []
  let response: { status: number; data: Json } = { status: 200, data: { cards: [], next_cursor: null, total: 0 } }
  const sdk = {
    version: '1.1.0', context: { get: () => context, subscribe: () => () => {} }, lifecycle: { subscribe: () => () => {} },
    app: { request: async (input: { path: string }) => { paths.push(input.path); return { ...response, requestId: 'r' } } },
  } as unknown as AppSDK
  const client = createReadClient(sdk, 'project')
  await client.call('project.character_cards', { project_id: CHARACTER, card_kind: 'album', limit: CARD_PAGE_LIMIT })
  assert.deepEqual(paths, ['/api/v1/project/character_cards'])
  response = { status: 400, data: { code: 'INVALID_ARGUMENT', message: 'Project request failed', request_id: 'r', details: { reason: 'cursor_stale' } } }
  const error = await client.call('project.character_cards', { project_id: CHARACTER, card_kind: 'appearance', limit: 24, cursor: 'c' }).catch(e => e)
  assert(error instanceof MCPRequestError); assert.equal(error.status, 400); assert.equal(error.code, 'INVALID_ARGUMENT'); assert.equal(error.details.reason, 'cursor_stale')
  response = { status: 403, data: { code: 'PERMISSION_DENIED', message: 'Project request failed', request_id: 'r' } }
  const denied = await client.call('project.character_cards', { project_id: CHARACTER, card_kind: 'album', limit: 24 }).catch(e => e)
  assert.equal(denied.status, 403); assert.equal(denied.code, 'PERMISSION_DENIED'); assert.deepEqual(denied.details, {})
  client.dispose()
})

test('album pages require the exact total; appearance pages carry no total and stay read-only', () => {
  const page = parseCardsPage({ cards: [album(1)], next_cursor: 'a1', total: 30 }, 'album')
  assert.equal(page.total, 30); assert.equal(page.next_cursor, 'a1'); assert.equal(page.cards[0].editable, true)
  assert.throws(() => parseCardsPage({ cards: [album(1)], next_cursor: null }, 'album'), /返回内容不正确/)
  const appearances = parseCardsPage({ cards: [appearance(1)], next_cursor: '' }, 'appearance')
  assert.equal(appearances.total, null); assert.equal(appearances.next_cursor, null)
  assert.equal(appearances.cards[0].pinned_revision?.latest, false)
  assert.throws(() => parseCardsPage({ cards: [appearance(1, 'music_mv', { editable: true })], next_cursor: null }, 'appearance'), /返回内容不正确/)
  assert.throws(() => parseCardsPage({ cards: [appearance(1, 'music_mv', { action: 'open_local' })], next_cursor: null }, 'appearance'), /返回内容不正确/)
  assert.throws(() => parseCardsPage({ cards: [appearance(1)], next_cursor: null }, 'album', 24), /返回内容不正确/)
  assert.throws(() => parseCardsPage({ cards: [album(1, { cover: { project_id: CHARACTER, revision_id: 'x', file_id: id(9) } })], next_cursor: null, total: 1 }, 'album'), /返回内容不正确/)
  assert.throws(() => parseCardsPage({ cards: Array.from({ length: CARD_PAGE_LIMIT + 1 }, (_, i) => appearance(i)), next_cursor: null }, 'appearance'), /返回内容不正确/)
})

test('backend omitempty fields and a null cards slice read the same as explicit nulls', () => {
  const sparse = appearance(4) as Record<string, unknown>
  for (const key of ['badge', 'count', 'role_label', 'pinned_revision', 'updated_at']) delete sparse[key]
  const page = parseCardsPage({ cards: [sparse] }, 'appearance')
  assert.equal(page.next_cursor, null); assert.equal(page.total, null)
  const [c] = page.cards
  assert.equal(c.badge, 'MV', 'badge falls back by unit kind'); assert.equal(c.count, null); assert.equal(c.role_label, null)
  assert.equal(c.pinned_revision, null); assert.equal(c.updated_at, null)
  assert.deepEqual(parseCardsPage({ cards: null }, 'appearance').cards, [])
  assert.deepEqual(parseCardsPage({ total: 0 }, 'album'), { cards: [], next_cursor: null, total: 0 })
  assert.throws(() => parseCardsPage({ cards: {} }, 'appearance'), /返回内容不正确/)
})

test('album counts show the exact total, appearances show N+ while a cursor remains, and all shows N+ if either has more', async () => {
  const b = backend({
    'album:': { cards: [album(1), album(2)], next_cursor: 'a1', total: 3 },
    'album:a1': { cards: [album(3)], next_cursor: null, total: 3 },
    'appearance:': { cards: [appearance(1)], next_cursor: 'p1' },
    'appearance:p1': { cards: [appearance(2)], next_cursor: null },
  })
  const { controller, state } = control(b.read)
  await controller.load()
  assert.deepEqual(galleryCounts(state()), { album: '3', appearance: '1+', all: '3+' })
  await controller.more('appearance')
  assert.deepEqual(galleryCounts(state()), { album: '3', appearance: '2', all: '4+' }, 'all stays N+ while albums still have a next page')
  await controller.more('all')
  assert.deepEqual(galleryCounts(state()), { album: '3', appearance: '2', all: '5' })
  assert.deepEqual(galleryView(state(), 'all').cards.map(c => c.card_kind), ['album', 'album', 'album', 'appearance', 'appearance'], 'albums first, then appearances')
  assert.equal(galleryView(state(), 'all').more, false)
})

test('zero-hit pages auto-continue until one card or five consecutive requests; empty state only when the cursor is exhausted', async () => {
  const pages: Record<string, unknown> = { 'album:': { cards: [], next_cursor: null, total: 0 } }
  for (let i = 0; i < 4; i++) pages[`appearance:${i ? 'z' + i : ''}`] = { cards: [], next_cursor: 'z' + (i + 1) }
  pages['appearance:z4'] = { cards: [appearance(7)], next_cursor: 'z5' }
  const found = backend(pages)
  const page = await readCardPage(found.read, CHARACTER, 'appearance', null)
  assert.equal(page.requests, 5); assert.equal(page.cards.length, 1); assert.equal(page.next_cursor, 'z5')

  const never: Record<string, unknown> = { 'album:': { cards: [], next_cursor: null, total: 0 } }
  for (let i = 0; i < 12; i++) never[`appearance:${i ? 'n' + i : ''}`] = { cards: [], next_cursor: 'n' + (i + 1) }
  const dry = backend(never), g = control(dry.read)
  await g.controller.load()
  assert.equal(dry.calls.filter(c => c.card_kind === 'appearance').length, ZERO_HIT_REQUEST_LIMIT)
  let view = galleryView(g.state(), 'appearance')
  assert.equal(view.cards.length, 0); assert.equal(view.more, true, 'cursor still set: keep 加载更多'); assert.equal(view.empty, false)
  await g.controller.more('appearance')
  assert.equal(dry.calls.filter(c => c.card_kind === 'appearance').length, ZERO_HIT_REQUEST_LIMIT * 2)

  const partial = backend({ 'appearance:': { cards: [appearance(1), appearance(2), appearance(3)], next_cursor: 'p1' } })
  const short = await readCardPage(partial.read, CHARACTER, 'appearance', null)
  assert.equal(short.requests, 1, 'a short page that already has cards does not auto-continue')

  const done = backend({ 'album:': { cards: [], next_cursor: null, total: 0 }, 'appearance:': { cards: [], next_cursor: 'e1' }, 'appearance:e1': { cards: [], next_cursor: null } })
  const e = control(done.read)
  await e.controller.load()
  view = galleryView(e.state(), 'all')
  assert.equal(view.empty, true); assert.equal(view.more, false)
  assert.equal(galleryView(e.state(), 'album').empty, true)
})

test('cursor_stale discards appearance cards and silently reloads from the first page while albums stay', async () => {
  let reloaded = false
  const b = backend({
    'album:': { cards: [album(1)], next_cursor: 'a1', total: 2 },
    'appearance:': () => reloaded ? { cards: [appearance(3), appearance(1), appearance(2)], next_cursor: null } : { cards: [appearance(1), appearance(2)], next_cursor: 'p1' },
    'appearance:p1': () => { reloaded = true; return stale() },
  })
  const { controller, state } = control(b.read)
  await controller.load()
  const albums = state().album
  await controller.more('appearance')
  assert.deepEqual(b.calls.slice(-2).map(c => c.cursor ?? null), ['p1', null], 'stale page is followed by a first-page reload')
  assert.deepEqual(state().appearance.cards.map(c => c.title), ['参演作品 3', '参演作品 1', '参演作品 2'], 'no duplicates or leftovers')
  assert.equal(state().appearance.error, ''); assert.equal(state().appearance.cursor, null)
  assert.equal(state().album, albums, 'albums untouched')
  assert.equal(b.calls.filter(c => c.card_kind === 'album').length, 1)
})

test('a 403 shows no cards, no counts and no empty-state hint', async () => {
  const b = backend({ 'album:': new MCPRequestError('当前身份没有访问权限。', 403, 'PERMISSION_DENIED'), 'appearance:': { cards: [appearance(1)], next_cursor: null } })
  const { controller, state } = control(b.read)
  await controller.load()
  assert.equal(state().forbidden, true)
  assert.equal(state().album.cards.length + state().appearance.cards.length, 0)
  assert.deepEqual(galleryCounts(state()), { all: '', album: '', appearance: '' })
  assert.equal(galleryView(state(), 'all').empty, false)
  assert.match(state().album.error, /没有访问权限/)
})

test('loaded pages are kept per session, character and revision; forbidden or unfinished pages are not kept', async () => {
  clearGalleryCache()
  const b = backend({ 'album:': { cards: [album(1)], next_cursor: 'a1', total: 2 }, 'album:a1': { cards: [album(2)], next_cursor: null, total: 2 }, 'appearance:': { cards: [], next_cursor: null } })
  const key = galleryCacheKey(['user', 'org'], CHARACTER, id(2))
  const { controller, state } = control(b.read)
  await controller.load(); await controller.more('album')
  rememberGallery(key, state())
  assert.equal(restoredGallery(key)?.album.cards.length, 2)
  assert.equal(restoredGallery(galleryCacheKey(['user', 'org'], CHARACTER, id(5))), undefined, 'a new character revision reloads')
  assert.equal(restoredGallery(galleryCacheKey(['other-user', 'org'], CHARACTER, id(2))), undefined, 'another session never sees it')
  rememberGallery(key, { ...state(), album: { ...state().album, loading: true } })
  assert.equal(restoredGallery(key)?.album.cards.length, 2, 'an in-flight load keeps the last settled snapshot')
  rememberGallery(key, { ...state(), forbidden: true })
  assert.equal(restoredGallery(key), undefined, '403 is never kept')
  rememberGallery(key, state()); clearGalleryCache()
  assert.equal(restoredGallery(key), undefined, 'refresh / logout clears')
})

test('snapshots taken before a cache clear are never written back', async () => {
  clearGalleryCache()
  const b = backend({ 'album:': { cards: [album(1)], next_cursor: null, total: 1 }, 'appearance:': { cards: [], next_cursor: null } })
  const key = galleryCacheKey(['user', 'org'], CHARACTER, id(2))
  const { controller, state } = control(b.read)
  await controller.load()
  const before = currentGalleryEpoch()
  rememberGallery(key, state(), before)
  clearGalleryCache()
  rememberGallery(key, state(), before)
  assert.equal(restoredGallery(key), undefined, 'an older epoch cannot repopulate the cache')
  rememberGallery(key, state(), currentGalleryEpoch())
  assert.equal(restoredGallery(key)?.album.cards.length, 1, 'the current epoch still caches')
  clearGalleryCache()
})

test('full lifecycle: load, clear, unmount, remount requests the first pages again', async () => {
  const render = renderer(), cards = render.module('platform/character-cards.ts')
  const calls: string[] = []
  const props = { projectId: CHARACTER, revisionId: id(2), filter: 'all', filterLink: () => '/projects', albumLink: () => '/projects',
    testRead: async (args: CardsRequest) => { calls.push(`${args.card_kind}:${args.cursor || ''}`); return args.card_kind === 'album' ? { cards: [album(1)], total: 1 } : { cards: [] } } }
  const key = cards.galleryCacheKey(['test-user', 'test-org', 'test-station', 'test-installation', 1], CHARACTER, id(2))
  const first = await render.mount('components/CharacterGallery.vue', props)
  assert.equal(calls.length, 2); assert(cards.restoredGallery(key), 'settled pages are kept')
  cards.clearGalleryCache()
  first.unmount()
  assert.equal(cards.restoredGallery(key), undefined, 'unmount after a clear must not write the old pages back')
  const second = await render.mount('components/CharacterGallery.vue', props)
  assert.deepEqual(calls.slice(2).sort(), ['album:', 'appearance:'], 'remount re-requests both first pages')
  assert.match(second.html(), /001 · 晴子写真集/)
  second.unmount()
  assert(cards.restoredGallery(key), 'a normal unmount keeps the freshly loaded pages')
  const third = await render.mount('components/CharacterGallery.vue', props)
  assert.equal(calls.length, 4, 'without a clear, remount reuses the kept pages')
  third.unmount()
})

test('appearance cards open the source unit without revision or extFilter', () => {
  const at = (unit: string) => appearanceTarget(parseCardsPage({ cards: [appearance(1, unit)], next_cursor: null }, 'appearance').cards[0])!
  assert.deepEqual(at('drama_character'), { path: `/ai_short_drama/${id(501)}/materials/character/unit1` })
  assert.deepEqual(at('video_cast'), { path: '/projects', query: { category: 'video', project: id(501), tab: 'cast', item: 'unit1' } })
  assert.deepEqual(at('music_mv'), { path: '/projects', query: { category: 'music', project: id(501), tab: 'mvs', item: 'unit1' } })
  for (const unit of ['drama_character', 'video_cast', 'music_mv']) {
    const target = JSON.stringify(at(unit))
    assert.doesNotMatch(target, /revision|extFilter/)
  }
  assert.equal(appearanceTarget(parseCardsPage({ cards: [album(1)], next_cursor: null, total: 1 }, 'album').cards[0]), null)
})

test('gallery renders the v0.3 flat grid: albums first, typed badges, read-only appearance cards and clean source links', async () => {
  const render = renderer()
  const b = backend({
    'album:': { cards: [album(1)], next_cursor: null, total: 1 },
    'appearance:': { cards: [appearance(1, 'music_mv'), appearance(2, 'drama_character', { role_label: null })], next_cursor: 'p1' },
  })
  const view = await render.mount('components/CharacterGallery.vue', { projectId: CHARACTER, revisionId: id(10), filter: 'all', canWrite: true, filterLink: (f: string) => ({ path: '/projects', query: { extFilter: f === 'all' ? undefined : f } }), albumLink: (key: string) => ({ path: '/projects', query: { tab: 'extensions', item: key, extFilter: 'album' } }), testRead: b.read })
  const html = view.html()
  assert.match(html, /data-testid="new-album"[^>]*>新建写真集</)
  assert.match(html, /全部 <span[^>]*>3\+<\/span>/); assert.match(html, /写真集 <span[^>]*>1<\/span>/); assert.match(html, /参演 <span[^>]*>2\+<\/span>/)
  assert.match(html, /共 3\+ 项/)
  const kinds = [...html.matchAll(/data-card-kind="(\w+)"/g)].map(m => m[1])
  assert.deepEqual(kinds, ['album', 'appearance', 'appearance'])
  assert.match(html, /<span class="type-pill">写真集<\/span><span class="tag-badge tabular-nums">12 张<\/span>/)
  assert.match(html, /12 \/ 99 张/)
  assert.match(html, /<span class="type-pill">MV<\/span><span class="tag-badge muted">主演<\/span>/)
  assert.match(html, /<span class="type-pill">短剧<\/span>/)
  assert.match(html, /引用修订 · 非最新/); assert.match(html, /引用修订 · 最新/)
  assert.match(html, /2026-12-07/)
  const appearanceCards = html.split('data-card-kind="appearance"').slice(1)
  for (const card of appearanceCards) {
    assert.doesNotMatch(card.split('</article>')[0], /<button|编辑|删除|加入写真集/, 'appearance cards have no write actions')
  }
  const hrefs = [...html.matchAll(/href="([^"]+)"/g)].map(m => m[1].replaceAll('&amp;', '&'))
  const drama = hrefs.find(h => h.startsWith('/ai_short_drama/'))!, mv = hrefs.find(h => h.includes('tab=mvs'))!
  assert.equal(drama, `/ai_short_drama/${id(502)}/materials/character/unit2`)
  for (const href of [drama, mv]) assert.doesNotMatch(href, /revision|extFilter/)
  assert(hrefs.some(h => h.includes('item=ext1') && h.includes('extFilter=album')), 'album card keeps the active filter for breadcrumb return')
  assert.match(html, /data-testid="gallery-more"[^>]*>加载更多</)
  view.unmount()
})

test('mounted gallery reloads appearances silently on cursor_stale and keeps 加载更多 after five zero-hit requests', async () => {
  const render = renderer(), PageError = render.module('platform/client.ts').MCPRequestError as typeof MCPRequestError
  let reloaded = false
  const b = backend({
    'album:': { cards: [album(1)], next_cursor: null, total: 1 },
    'appearance:': () => reloaded ? { cards: [appearance(9)], next_cursor: null } : { cards: [appearance(1)], next_cursor: 'p1' },
    'appearance:p1': () => { reloaded = true; return stale(PageError) },
  })
  // Each mount uses its own character revision: same-revision remounts reuse loaded pages by design (F02).
  const props = { projectId: CHARACTER, revisionId: id(11), filter: 'appearance', filterLink: () => '/projects', albumLink: () => '/projects', testRead: b.read }
  const view = await render.mount('components/CharacterGallery.vue', props)
  assert.match(view.html(), /参演作品 1/)
  await view.click('gallery-more')
  const html = view.html()
  assert.match(html, /参演作品 9/); assert.doesNotMatch(html, /参演作品 1</)
  assert.doesNotMatch(html, /role="alert"/, 'no error toast for cursor_stale')
  assert.match(html, /写真集 <span[^>]*>1<\/span>/, 'album count unaffected')
  view.unmount()

  const dryPages: Record<string, unknown> = { 'album:': { cards: [], next_cursor: null, total: 0 } }
  for (let i = 0; i < 5; i++) dryPages[`appearance:${i ? 'n' + i : ''}`] = { cards: [], next_cursor: 'n' + (i + 1) }
  const dry = await render.mount('components/CharacterGallery.vue', { ...props, revisionId: id(12), testRead: backend(dryPages).read })
  assert.match(dry.html(), /data-testid="gallery-more"/)
  assert.doesNotMatch(dry.html(), /data-testid="gallery-empty"/)
  dry.unmount()

  const denied = await render.mount('components/CharacterGallery.vue', { ...props, revisionId: id(13), filter: 'all', testRead: backend({ 'album:': new PageError('x', 403, 'PERMISSION_DENIED'), 'appearance:': new PageError('x', 403, 'PERMISSION_DENIED') }).read })
  assert.match(denied.html(), /role="alert">当前身份没有访问权限。/)
  assert.doesNotMatch(denied.html(), /data-card-kind|gallery-empty|共 /)
  denied.unmount()
})
