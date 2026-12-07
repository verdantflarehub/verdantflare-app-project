<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, shallowRef } from 'vue'
import type { RouteLocationRaw } from 'vue-router'
import { callTool } from '../platform/mcp'
import { useHost } from '../platform/host'
import VisibleThumbnail from './VisibleThumbnail.vue'
import { ALBUM_ITEM_LIMIT, appearanceTarget, cardDate, createGalleryController, currentGalleryEpoch, emptyGallery, galleryCacheKey, galleryCounts, galleryView, readCardCover, rememberGallery, restoredGallery, type CardCover, type CardsRead, type CharacterCard, type ExtFilter, type GalleryState } from '../platform/character-cards'

const props = defineProps<{
  projectId: string
  /** Character revision the gallery belongs to; part of the loaded-pages cache key. */
  revisionId: string
  filter: ExtFilter
  canWrite?: boolean
  filterLink: (filter: ExtFilter) => RouteLocationRaw
  albumLink: (key: string) => RouteLocationRaw
  /** Tests only: seed a settled state without a backend. */
  testState?: GalleryState
  /** Tests only: replace the character_cards reader. */
  testRead?: CardsRead
}>()
const emit = defineEmits<{ create: []; ready: [] }>()
const { appSDK } = useHost()
const scope = appSDK.context.get()
const cacheKey = galleryCacheKey([scope.userId, scope.organizationId, scope.stationId, scope.installationId, scope.contextRevision], props.projectId, props.revisionId)
const cached = props.testState ? undefined : restoredGallery(cacheKey)
const state = shallowRef<GalleryState>(props.testState || cached || emptyGallery())
const read: CardsRead = props.testRead || (args => callTool('project.character_cards', { ...args }))
// 缓存代次在挂载时固定：显式刷新、保存后重载或会话退出清空缓存后，本实例（含卸载时的取消）不再写回旧分页。
const epoch = currentGalleryEpoch()
let writable = !props.testState
const controller = createGalleryController(read, props.projectId, next => { state.value = next; if (writable) rememberGallery(cacheKey, next, epoch) }, cached)
async function loadFirst() { await controller.load(); if (alive) emit('ready') }
const counts = computed(() => galleryCounts(state.value))
const view = computed(() => galleryView(state.value, props.filter))
const filters: { key: ExtFilter; label: string }[] = [{ key: 'all', label: '全部' }, { key: 'album', label: '写真集' }, { key: 'appearance', label: '参演' }]
const urls = new Map<string, Promise<string>>(), created = new Set<string>()
let alive = true
function coverKey(cover: CardCover) { return `${cover.project_id}:${cover.revision_id}:${cover.file_id}` }
function loadCover(cover: CardCover) {
  const key = coverKey(cover)
  if (!urls.has(key)) urls.set(key, readCardCover((name, args) => callTool(name, args), cover).then(blob => { const url = URL.createObjectURL(blob); if (!alive) { URL.revokeObjectURL(url); throw new DOMException('页面已关闭。', 'AbortError') }; created.add(url); return url }).catch(error => { urls.delete(key); throw error }))
  return urls.get(key)!
}
function cardKey(card: CharacterCard) { return `${card.card_kind}:${card.source.project_id}:${card.source.unit_kind}:${card.source.unit_key}` }
function cardLink(card: CharacterCard): RouteLocationRaw | null { return card.card_kind === 'album' ? props.albumLink(card.source.unit_key) : appearanceTarget(card) }
function revisionText(card: CharacterCard) { return card.pinned_revision ? (card.pinned_revision.latest ? '引用修订 · 最新' : '引用修订 · 非最新') : '' }
// 已有保留分页时直接复用（详情返回、Tab 往返），不重读首页；否则读取两类第一页。
onMounted(() => { if (props.testState) return; if (cached) emit('ready'); else void loadFirst() })
const settled = () => state.value.album.loaded && state.value.appearance.loaded && !state.value.forbidden
const stop = appSDK.lifecycle.subscribe(event => {
  if (event === 'hidden' || event === 'dispose') controller.cancel()
  if (event === 'active' && !props.testState && !settled()) void loadFirst()
})
onBeforeUnmount(() => { alive = false; writable = false; controller.cancel(); stop(); created.forEach(url => URL.revokeObjectURL(url)); created.clear(); urls.clear() })
</script>

<template>
  <section class="character-gallery" data-testid="character-gallery">
    <div class="ext-toolbar">
      <div class="filter-group" role="group" aria-label="角色扩展分类">
        <RouterLink v-for="f in filters" :key="f.key" class="filter-chip" :to="filterLink(f.key)" replace :aria-pressed="filter === f.key ? 'true' : 'false'" :data-filter="f.key">{{ f.label }} <span v-if="counts[f.key]" class="count tabular-nums">{{ counts[f.key] }}</span></RouterLink>
      </div>
      <div class="ext-tools">
        <span v-if="counts[filter]" class="tabular-nums" role="status" data-testid="gallery-summary">共 {{ counts[filter] }} 项</span>
        <button v-if="canWrite" type="button" class="btn primary" data-testid="new-album" @click="emit('create')">新建写真集</button>
      </div>
    </div>
    <div v-if="state.forbidden" class="state error" role="alert">{{ state.album.error || '当前身份没有访问权限。' }}</div>
    <template v-else>
      <div v-for="message in view.errors" :key="message" class="state error" role="alert">{{ message }}<button class="btn" @click="filter === 'all' ? (controller.retry('album'), controller.retry('appearance')) : controller.retry(filter)">重试</button></div>
      <div v-if="view.empty" class="empty-box" data-testid="gallery-empty">
        <h3>{{ filter === 'album' ? '暂无单人写真集' : filter === 'appearance' ? '暂无可见参演作品' : '暂无写真集或参演记录' }}</h3>
        <p v-if="filter === 'album'">单人写真集归属当前角色项目，单本最多 {{ ALBUM_ITEM_LIMIT }} 张结果图，不混入外部剧目剧照。</p>
        <p v-else-if="filter === 'appearance'">仅展示你有权查看的同组织引用项目（短剧、创意视频与 MV 演员引用）。</p>
        <p v-else>可新建写真集收纳单人写真（单本上限 {{ ALBUM_ITEM_LIMIT }} 张）；有 MV、短剧或创意视频项目引用本角色后，参演卡片会出现在这里。</p>
        <button v-if="canWrite && filter !== 'appearance'" type="button" class="btn primary" @click="emit('create')">新建写真集</button>
      </div>
      <div v-else-if="view.cards.length" class="gallery-grid">
        <article v-for="card in view.cards" :key="cardKey(card)" class="uni-card" :data-card-kind="card.card_kind">
          <component :is="cardLink(card) ? 'RouterLink' : 'div'" class="uni-card-btn" :to="cardLink(card) || undefined" :aria-label="(card.card_kind === 'album' ? '打开写真集 ' : '跳转到参演项目 ') + card.title">
            <div class="uni-cover">
              <VisibleThumbnail v-if="card.cover" :cache-key="cardKey(card) + ':' + card.cover.revision_id + ':' + card.cover.file_id" :load="() => loadCover(card.cover!)" :label="card.title" />
              <span v-else class="cover-placeholder" aria-hidden="true">{{ card.card_kind === 'album' ? '◉' : card.badge === 'MV' ? '♫' : '▷' }}</span>
              <div class="uni-badges">
                <span class="type-pill">{{ card.card_kind === 'album' ? '写真集' : card.badge }}</span>
                <span v-if="card.card_kind === 'album'" class="tag-badge tabular-nums">{{ card.count ?? 0 }} 张</span>
                <span v-else-if="card.role_label" class="tag-badge muted">{{ card.role_label }}</span>
              </div>
            </div>
            <div class="uni-body">
              <div class="uni-title" :title="card.title">{{ card.title }}</div>
              <div class="uni-meta">
                <span v-if="card.card_kind === 'album'" class="tabular-nums">{{ card.count ?? 0 }} / {{ ALBUM_ITEM_LIMIT }} 张</span>
                <span v-else-if="card.access === 'unavailable'" class="rev-stale">单元已失效</span>
                <span v-else-if="card.pinned_revision" :class="card.pinned_revision.latest ? 'rev-latest' : 'rev-stale'" :title="card.pinned_revision.revision_id">{{ revisionText(card) }}</span>
                <span v-else />
                <span class="tabular-nums">{{ cardDate(card.updated_at) }}</span>
              </div>
            </div>
          </component>
        </article>
      </div>
      <div v-if="view.loading" class="gallery-foot" role="status">正在读取角色扩展…</div>
      <div v-else-if="view.more" class="gallery-foot"><button type="button" class="btn" data-testid="gallery-more" @click="controller.more(filter)">加载更多</button></div>
      <div v-else-if="view.cards.length" class="gallery-foot"><span>已全部加载</span></div>
      <p class="gallery-note">参演作品只读，只显示你有权查看的项目，点击进入原项目最新状态。</p>
    </template>
  </section>
</template>

<style scoped>
.character-gallery { min-width:0; }
.tabular-nums { font-variant-numeric:tabular-nums; }
.ext-toolbar { display:flex; justify-content:space-between; align-items:center; gap:12px; flex-wrap:wrap; margin-bottom:14px; }
.filter-group { display:flex; gap:6px; flex-wrap:wrap; align-items:center; }
.filter-chip { height:28px; padding:0 11px; border-radius:999px; font-size:12px; font-weight:500; background:var(--panel); border:1px solid var(--line); color:var(--muted); display:inline-flex; align-items:center; gap:5px; cursor:pointer; }
.filter-chip:hover { color:var(--ink); }
.filter-chip[aria-pressed="true"] { background:var(--soft, var(--subtle)); color:var(--accent); border-color:var(--accent); font-weight:600; }
.filter-chip .count { padding:0 5px; border-radius:999px; background:var(--subtle); font-size:11px; }
.ext-tools { display:flex; align-items:center; gap:12px; flex-wrap:wrap; font-size:12px; color:var(--muted); }
.gallery-grid { display:grid; grid-template-columns:repeat(6, minmax(0, 1fr)); gap:10px; }
@media (max-width:1600px) { .gallery-grid { grid-template-columns:repeat(4, minmax(0, 1fr)); } }
@media (max-width:760px) { .gallery-grid { grid-template-columns:repeat(2, minmax(0, 1fr)); } }
.uni-card { background:var(--panel); border:1px solid var(--line); border-radius:10px; overflow:hidden; display:flex; flex-direction:column; min-width:0; transition:transform .15s, border-color .15s; }
.uni-card:hover { border-color:var(--accent); transform:translateY(-2px); }
.uni-card-btn { display:flex; flex-direction:column; text-align:left; width:100%; height:100%; color:inherit; }
.uni-cover { position:relative; aspect-ratio:3 / 4; background:var(--aside, var(--subtle)); overflow:hidden; }
.uni-cover :deep(.visible-thumbnail) { height:100%; min-height:0; }
.uni-cover :deep(img) { width:100%; height:100%; object-fit:cover; object-position:top center; }
.cover-placeholder { display:grid; place-items:center; width:100%; height:100%; font-size:40px; color:var(--accent); background:var(--subtle); }
.uni-badges { position:absolute; top:6px; left:6px; right:6px; display:flex; justify-content:space-between; align-items:center; gap:4px; pointer-events:none; }
.type-pill { padding:2px 7px; border-radius:5px; background:rgba(20, 28, 24, .78); color:#f4f7f5; font-size:10px; font-weight:600; white-space:nowrap; }
.tag-badge { padding:2px 6px; border-radius:5px; font-size:10px; font-weight:700; white-space:nowrap; background:var(--accent); color:#fff; }
.tag-badge.muted { background:rgba(20, 28, 24, .6); }
.uni-body { padding:8px 10px 10px; display:flex; flex-direction:column; gap:4px; }
.uni-title { font-size:13px; font-weight:600; line-height:1.35; color:var(--ink); white-space:nowrap; overflow:hidden; text-overflow:ellipsis; }
.uni-meta { display:flex; justify-content:space-between; gap:6px; font-size:11px; color:var(--muted); white-space:nowrap; overflow:hidden; }
.rev-latest { color:var(--accent); font-weight:600; }
.rev-stale { color:var(--amber, var(--danger)); font-weight:600; }
.gallery-foot { margin-top:14px; display:flex; justify-content:center; align-items:center; gap:12px; font-size:12px; color:var(--muted); }
.gallery-note { margin-top:10px; font-size:11px; color:var(--muted); text-align:center; }
.empty-box { padding:48px 24px; text-align:center; border:1px dashed var(--line); border-radius:10px; background:var(--panel); color:var(--muted); }
.empty-box h3 { font-size:16px; color:var(--ink); margin-bottom:8px; }
.empty-box p { max-width:520px; margin:0 auto 14px; font-size:13px; }
.state { display:flex; align-items:center; gap:12px; flex-wrap:wrap; padding:20px; border:1px dashed var(--line); border-radius:10px; color:var(--muted); margin-bottom:14px; }
.error { color:var(--danger); }
</style>
