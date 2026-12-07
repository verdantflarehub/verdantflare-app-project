import { MCPRequestError } from './client.ts'

/**
 * 「角色扩展」平铺画廊：写真集与参演卡片的读取、分页与计数。
 * 契约见专题设计第 4.1 节、第 6.3 节 `character_cards` 与第 6.4 节前端行为。
 * 本模块不依赖 Vue，便于以模拟响应覆盖分页、游标失效与续载规则。
 */
export type CardKind = 'album' | 'appearance'
export type ExtFilter = 'all' | CardKind
export type UnitKind = 'character_extension' | 'drama_character' | 'video_cast' | 'music_mv'
export interface CardCover { project_id: string; revision_id: string; file_id: string }
export interface CardSource { project_id: string; unit_kind: UnitKind; unit_key: string }
export interface PinnedRevision { revision_id: string; latest: boolean }
export interface CharacterCard {
  card_kind: CardKind; title: string; cover: CardCover | null; badge: string | null; count: number | null
  role_label: string | null; source: CardSource; pinned_revision: PinnedRevision | null
  editable: boolean; action: 'open_local' | 'open_source' | 'preview'; access: 'ok' | 'unavailable'; updated_at: string | null
}
export interface CardsPage { cards: CharacterCard[]; next_cursor: string | null; total: number | null }
export interface CardsRequest { project_id: string; card_kind: CardKind; limit: number; cursor?: string }
export type CardsRead = (args: CardsRequest) => Promise<unknown>

export const CARD_PAGE_LIMIT = 24
/** 零命中页自动续载：同一次加载最多连续请求 5 次（独立架构核验 LOW 项）。 */
export const ZERO_HIT_REQUEST_LIMIT = 5
/** 单次用户动作内 `cursor_stale` 重载上限，防止前缀持续变化时无限重试。 */
export const STALE_RELOAD_LIMIT = 3
export const ALBUM_ITEM_LIMIT = 99

const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/
const unitKey = /^[A-Za-z0-9_-]{1,128}$/
const unitKinds: readonly UnitKind[] = ['character_extension', 'drama_character', 'video_cast', 'music_mv']
const badgeFallback: Record<UnitKind, string> = { character_extension: '写真集', drama_character: '短剧', video_cast: '创意视频', music_mv: 'MV' }

export function extFilter(value: unknown): ExtFilter { return value === 'album' || value === 'appearance' ? value : 'all' }

/** `INVALID_ARGUMENT` 且原因码为 `cursor_stale`：参演快照前缀已变化。 */
export function isCursorStale(error: unknown): boolean {
  return error instanceof MCPRequestError && error.code === 'INVALID_ARGUMENT' && (error.details.reason === 'cursor_stale' || error.details.reason_code === 'cursor_stale')
}

export function cardsError(error: unknown): string {
  if (error instanceof MCPRequestError && error.status === 403) return '当前身份没有访问权限。'
  if (error instanceof MCPRequestError && error.status === 401) return '当前会话已失效，请登录后重试。'
  return error instanceof Error && error.message ? error.message : '角色扩展暂不可用，请重试。'
}

function invalid(): never { throw new Error('角色扩展返回内容不正确。') }
const object = (value: unknown): Record<string, unknown> => value && typeof value === 'object' && !Array.isArray(value) ? value as Record<string, unknown> : invalid()
const optionalText = (value: unknown, max = 512): string | null => value == null ? null : typeof value === 'string' && value.length <= max ? value : invalid()

function parseCover(value: unknown): CardCover | null {
  if (value == null) return null
  const c = object(value)
  if (![c.project_id, c.revision_id, c.file_id].every(v => typeof v === 'string' && uuid.test(v))) invalid()
  return { project_id: c.project_id as string, revision_id: c.revision_id as string, file_id: c.file_id as string }
}

function parseCard(value: unknown, kind: CardKind): CharacterCard {
  const c = object(value)
  if (c.card_kind !== kind) invalid()
  const title = optionalText(c.title, 1024)
  if (!title?.trim()) invalid()
  const s = object(c.source)
  if (typeof s.project_id !== 'string' || !uuid.test(s.project_id) || !unitKinds.includes(s.unit_kind as UnitKind) || typeof s.unit_key !== 'string' || !unitKey.test(s.unit_key)) invalid()
  const unit = s.unit_kind as UnitKind
  if ((kind === 'album') !== (unit === 'character_extension')) invalid()
  let pinned: PinnedRevision | null = null
  if (c.pinned_revision != null) {
    const p = object(c.pinned_revision)
    if (typeof p.revision_id !== 'string' || !uuid.test(p.revision_id) || typeof p.latest !== 'boolean') invalid()
    pinned = { revision_id: p.revision_id, latest: p.latest }
  }
  const count = c.count == null ? null : Number.isSafeInteger(c.count) && (c.count as number) >= 0 ? c.count as number : invalid()
  const action = c.action === 'open_local' || c.action === 'open_source' || c.action === 'preview' ? c.action : invalid()
  const access = c.access === 'unavailable' ? 'unavailable' : c.access == null || c.access === 'ok' ? 'ok' : invalid()
  if (typeof c.editable !== 'boolean') invalid()
  // 参演卡恒为只读，服务端若误标可编辑也不提供任何写操作。
  if (kind === 'appearance' && (c.editable || action === 'open_local')) invalid()
  const updated = optionalText(c.updated_at, 64)
  return {
    card_kind: kind, title, cover: parseCover(c.cover), badge: optionalText(c.badge, 32) || badgeFallback[unit], count,
    role_label: optionalText(c.role_label, 32), source: { project_id: s.project_id, unit_kind: unit, unit_key: s.unit_key },
    pinned_revision: kind === 'appearance' ? pinned : null, editable: kind === 'album' && c.editable === true, action, access,
    updated_at: updated && Number.isFinite(Date.parse(updated)) ? updated : null,
  }
}

/**
 * 写真集响应必须带准确 `total`；参演响应不带总数（设计第 6.3 节“响应计数”）。
 * 兼容口径：后端以 `omitempty` 省略的字段（`next_cursor`、参演 `total`、`badge`、`count`、`role_label`、
 * `pinned_revision`、`updated_at`）与显式 `null` 等价；`cards` 缺省或为 `null`（Go 空切片）视为空页。
 */
export function parseCardsPage(raw: unknown, kind: CardKind, limit = CARD_PAGE_LIMIT): CardsPage {
  const page = object(raw)
  const cards = page.cards == null ? [] : page.cards
  if (!Array.isArray(cards) || cards.length > limit) invalid()
  const next = page.next_cursor == null || page.next_cursor === '' ? null : typeof page.next_cursor === 'string' && page.next_cursor.length <= 4096 ? page.next_cursor : invalid()
  let total: number | null = null
  if (kind === 'album') total = Number.isSafeInteger(page.total) && (page.total as number) >= 0 ? page.total as number : invalid()
  return { cards: (cards as unknown[]).map(card => parseCard(card, kind)), next_cursor: next, total }
}

export interface KindState { cards: CharacterCard[]; cursor: string | null; total: number | null; loaded: boolean; loading: boolean; error: string }
export interface GalleryState { album: KindState; appearance: KindState; forbidden: boolean }
export const emptyKind = (): KindState => ({ cards: [], cursor: null, total: null, loaded: false, loading: false, error: '' })
export const emptyGallery = (): GalleryState => ({ album: emptyKind(), appearance: emptyKind(), forbidden: false })

/**
 * 读取一页；本次累计零卡且仍有游标时自动续载，直到凑到至少 1 张卡或连续请求满 5 次。
 * 连续 5 次后游标仍不为空时原样返回游标，由页面保留「加载更多」。
 */
export async function readCardPage(read: CardsRead, projectID: string, kind: CardKind, cursor: string | null, active: () => boolean = () => true): Promise<CardsPage & { requests: number }> {
  const cards: CharacterCard[] = [], seen = new Set<string>(cursor ? [cursor] : [])
  let next = cursor, total: number | null = null, requests = 0
  do {
    const raw = await read({ project_id: projectID, card_kind: kind, limit: CARD_PAGE_LIMIT, ...(next ? { cursor: next } : {}) })
    if (!active()) throw new DOMException('查询已取消。', 'AbortError')
    requests++
    const page = parseCardsPage(raw, kind)
    cards.push(...page.cards); total = page.total ?? total
    if (page.next_cursor && seen.has(page.next_cursor)) throw new Error('角色扩展分页没有继续，请刷新后重试。')
    if (page.next_cursor) seen.add(page.next_cursor)
    next = page.next_cursor
  } while (!cards.length && next && requests < ZERO_HIT_REQUEST_LIMIT)
  return { cards, next_cursor: next, total, requests }
}

/**
 * 画廊控制器：两类卡片各自持有游标；`cursor_stale` 只丢弃并静默重载参演卡，写真集不受影响；
 * 无权（403）时清空两类卡片且不展示任何计数。
 */
export function createGalleryController(read: CardsRead, projectID: string, changed: (state: GalleryState) => void, initial?: GalleryState) {
  let state = initial || emptyGallery(), generation = 0
  const publish = () => changed(state)
  const set = (kind: CardKind, patch: Partial<KindState>) => { state = { ...state, [kind]: { ...state[kind], ...patch } }; publish() }
  async function run(kind: CardKind, more: boolean) {
    const token = generation, active = () => token === generation
    if (state.forbidden || state[kind].loading || (more && !state[kind].cursor)) return
    set(kind, { loading: true, error: '' })
    let cursor = more ? state[kind].cursor : null, keep = more ? state[kind].cards : [], stale = 0
    try {
      for (;;) {
        try {
          const page = await readCardPage(read, projectID, kind, cursor, active)
          if (!active()) return
          set(kind, { cards: [...keep, ...page.cards], cursor: page.next_cursor, total: kind === 'album' ? page.total : null, loaded: true, loading: false })
          return
        } catch (error) {
          if (!active()) return
          if (kind === 'appearance' && isCursorStale(error) && stale < STALE_RELOAD_LIMIT) {
            stale++; cursor = null; keep = []
            set('appearance', { cards: [], cursor: null, loaded: false })
            continue
          }
          throw error
        }
      }
    } catch (error) {
      if (!active() || (error as Error)?.name === 'AbortError') { if (active()) set(kind, { loading: false }); return }
      if (error instanceof MCPRequestError && [401, 403].includes(error.status)) {
        generation++
        state = { album: { ...emptyKind(), error: cardsError(error) }, appearance: { ...emptyKind(), error: cardsError(error) }, forbidden: true }
        publish(); return
      }
      set(kind, { loading: false, error: cardsError(error) })
    }
  }
  return {
    state: () => state,
    /** 首屏同时读取两类第一页，供筛选标签显示各自计数。 */
    load: () => { generation++; state = emptyGallery(); publish(); return Promise.all([run('album', false), run('appearance', false)]).then(() => undefined) },
    /** 全部视图先续载写真集、后续载参演，与同一网格“先写真集后参演”的顺序一致。 */
    more: (filter: ExtFilter) => {
      const kind: CardKind | undefined = filter !== 'all' ? filter : state.album.cursor ? 'album' : state.appearance.cursor ? 'appearance' : undefined
      return kind ? run(kind, true) : Promise.resolve()
    },
    retry: (kind: CardKind) => run(kind, !!state[kind].cards.length && !!state[kind].cursor),
    cancel: () => { generation++; for (const kind of ['album', 'appearance'] as const) if (state[kind].loading) state = { ...state, [kind]: { ...state[kind], loading: false } }; publish() },
  }
}

/**
 * 已加载分页的会话内保留：进入写真集详情、切换业务 Tab 后画廊组件会卸载，返回时按
 * （会话身份, 角色项目, 角色修订）恢复两类卡片与游标，不退回首页，供滚动位置恢复使用。
 * 角色项目产生新修订、刷新或会话变化时键随之变化或被清空；无权（403）结果不保留。
 */
const galleryCache = new Map<string, GalleryState>()
const GALLERY_CACHE_LIMIT = 20
/** 每次清空递增；清空前挂载的画廊持有旧代次，其后续（含卸载时）状态一律不得写回。 */
let galleryCacheEpoch = 0
export function galleryCacheKey(scope: readonly unknown[], projectID: string, revisionID: string) { return JSON.stringify([...scope, projectID, revisionID]) }
export function currentGalleryEpoch() { return galleryCacheEpoch }
export function rememberGallery(key: string, state: GalleryState, epoch = galleryCacheEpoch) {
  if (epoch !== galleryCacheEpoch) return
  // 续载进行中保留上一份已完成快照；无权或尚未完成首页时不保留。
  if (state.album.loading || state.appearance.loading) return
  galleryCache.delete(key)
  if (state.forbidden || !state.album.loaded || !state.appearance.loaded) return
  galleryCache.set(key, state)
  while (galleryCache.size > GALLERY_CACHE_LIMIT) galleryCache.delete(galleryCache.keys().next().value!)
}
export function restoredGallery(key: string): GalleryState | undefined { return galleryCache.get(key) }
export function clearGalleryCache() { galleryCacheEpoch++; galleryCache.clear() }

/** 写真集显示准确总数；参演显示已加载数，有下一页时为「N+」；全部视图任一类有下一页都显示「N+」。 */
export function galleryCounts(state: GalleryState): Record<ExtFilter, string> {
  const { album, appearance } = state
  if (state.forbidden) return { all: '', album: '', appearance: '' }
  const plus = (more: boolean) => more ? '+' : ''
  return {
    album: album.loaded ? String(album.total ?? album.cards.length) : '',
    appearance: appearance.loaded ? `${appearance.cards.length}${plus(!!appearance.cursor)}` : '',
    all: album.loaded && appearance.loaded ? `${album.cards.length + appearance.cards.length}${plus(!!album.cursor || !!appearance.cursor)}` : '',
  }
}

/** 全部视图同一网格先排写真集、后排参演。 */
export function visibleCards(state: GalleryState, filter: ExtFilter): CharacterCard[] {
  return [...(filter !== 'appearance' ? state.album.cards : []), ...(filter !== 'album' ? state.appearance.cards : [])]
}

export function galleryView(state: GalleryState, filter: ExtFilter) {
  const kinds: CardKind[] = filter === 'all' ? ['album', 'appearance'] : [filter]
  const cards = visibleCards(state, filter)
  const loading = kinds.some(k => state[k].loading)
  const more = kinds.some(k => !!state[k].cursor)
  const errors = [...new Set(kinds.map(k => state[k].error).filter(Boolean))]
  const settled = kinds.every(k => state[k].loaded && !state[k].loading)
  // 只有相关类别的 next_cursor 都为空时才显示空状态。
  return { cards, loading, more, errors, empty: !state.forbidden && settled && !cards.length && !more && !errors.length }
}

/** 参演卡跳转原项目对应单元：不带 `revision`，不带 `extFilter`，进入原项目最新浏览态。 */
export function appearanceTarget(card: CharacterCard): { path: string; query?: Record<string, string> } | null {
  const { project_id: project, unit_kind: unit, unit_key: key } = card.source
  if (card.card_kind !== 'appearance' || !uuid.test(project) || !unitKey.test(key)) return null
  if (unit === 'drama_character') return { path: `/ai_short_drama/${project}/materials/character/${encodeURIComponent(key)}` }
  if (unit === 'video_cast') return { path: '/projects', query: { category: 'video', project, tab: 'cast', item: key } }
  if (unit === 'music_mv') return { path: '/projects', query: { category: 'music', project, tab: 'mvs', item: key } }
  return null
}

export function cardDate(value: string | null): string {
  if (!value) return ''
  const date = new Date(value)
  return Number.isFinite(date.getTime()) ? `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}` : ''
}

/** 封面直接用 `cover` 三元组调用受控接口 `project.thumbnail`，由服务端按该项目读权开图。 */
export async function readCardCover(read: (name: 'project.thumbnail', args: Record<string, unknown>) => Promise<unknown>, cover: CardCover, edge: 320 | 640 = 640): Promise<Blob> {
  const raw = object(await read('project.thumbnail', { project_id: cover.project_id, revision_id: cover.revision_id, file_id: cover.file_id, edge }))
  if (raw.mime !== 'image/webp' || typeof raw.data !== 'string' || !raw.data || raw.data.length > 8 * 1024 * 1024) throw new Error('封面暂不可用。')
  const binary = atob(raw.data), bytes = new Uint8Array(binary.length)
  for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i)
  return new Blob([bytes], { type: 'image/webp' })
}
