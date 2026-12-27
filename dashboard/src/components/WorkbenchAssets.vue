<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { RouteLocationRaw } from 'vue-router'
import { matchingAssets, type AssetEntry, type AssetView } from '../platform/workbench-assets'
import { collectProjects } from '../platform/project-management'
import { ProjectReader, isProjectID, type ProjectItem } from '../platform/project-reader'
import { callTool } from '../platform/mcp'
import { musicDestinations, type Destination } from '../platform/music-uses'
import { mediaKind, workbench } from '../platform/workbench'
import ProjectMedia from './ProjectMedia.vue'

const props = defineProps<{
  reader: ProjectReader
  rows: AssetEntry[]
  link: (tab: string, position?: Record<string, string>) => RouteLocationRaw
  focus: string
  previous?: AssetView
  referenceTarget?: string
  referenceFiles: string[]
}>()
const emit = defineEmits<{
  denied: []
  remember: [view: AssetView]
  open: [object: string, fileId?: string]
  reuse: [row: AssetEntry]
}>()

const saved = props.previous
const filter = ref(saved?.kind || '')
const search = ref(saved?.search || '')
const selected = ref(saved?.key)
const kinds = computed(() => [...new Set(props.rows.map((r) => r.kind))])
const links = ref(new Map<string, Destination[]>())
const matching = computed(() => matchingAssets(props.rows, search.value, filter.value, links.value))
const current = computed(
  () =>
    matching.value.find((r) => r.key === selected.value) ||
    matching.value.find((r) => r.uses.some((u) => u.object === props.focus)) ||
    matching.value.find((r) => r.kind !== '文件') ||
    matching.value[0],
)

watch(
  kinds,
  (list) => {
    if (filter.value && !list.includes(filter.value)) filter.value = ''
  },
  { immediate: true },
)
watch([selected, filter, search, current], rememberSelection)
function rememberSelection() {
  emit('remember', { kind: filter.value, search: search.value, key: current.value?.key ?? selected.value })
}
const canReuse = computed(
  () =>
    props.referenceTarget &&
    current.value?.file &&
    props.referenceFiles.includes(current.value.file.file_id) &&
    mediaKind(current.value.file.path) === 'image',
)
// Resolve handoffs against the pinned source revision. A new master or a
// different screenplay draft must never inherit an older work's destinations.
const destinations = computed(() => links.value.get(current.value?.file?.file_id || current.value?.key || '') || [])
const looking = ref(false),
  incomplete = ref(false)
const lookup = computed(() => {
  const category = props.reader.project?.manifest.category
  if (category === 'music' && props.rows.some(row => row.kind === '音频')) return 'music'
  return category === 'script' && current.value?.scriptObject ? current.value.key : ''
})
watch(
  [lookup, () => props.reader],
  async ([key, reader], _, cleanup) => {
    links.value = new Map()
    incomplete.value = looking.value = false
    const project = reader.project
    const entry = current.value
    if (!key || !project) return
    let active = true
    const controller = new AbortController()
    let history: ProjectReader | undefined
    cleanup(() => {
      active = false
      controller.abort()
      history?.dispose()
    })
    looking.value = true
    try {
      if (key === 'music') {
        const result = await musicDestinations(reader, () => active, controller.signal)
        if (active) {
          links.value = result.links
          incomplete.value = result.incomplete
        }
        return
      }
      if (!entry) return
      const script = entry.scriptObject
      const target = 'ai_short_drama'
      const items = await collectProjects(
        target,
        (args) => callTool('project.list', args),
        () => active,
      )
      if (!active) return
      const revisions = new Map<string, ProjectItem[]>()
      for (const item of items) {
        const src = item.source_work
        if (
          item.category !== target ||
          src?.project_id !== project.project_id ||
          src.object !== script
        )
          continue
        if (!isProjectID(src.revision_id)) continue
        const group = revisions.get(src.revision_id) || []
        group.push(item)
        revisions.set(src.revision_id, group)
      }
      const linked: ProjectItem[] = []
      for (const [revision, children] of revisions) {
        let original = project
        if (revision !== project.revision_id) {
          history = new ProjectReader(project.project_id, revision)
          await history.load()
          if (!active) return
          original = history.project!
          history.dispose()
          history = undefined
        }
        if (
          original.project_id !== project.project_id ||
          original.revision_id !== revision ||
          original.manifest.category !== project.manifest.category
        )
          throw Error()
        const rows = workbench(original)
        for (const child of children) {
          const fields = rows[child.source_work!.object]
          if (
            script &&
            fields?.final?.human &&
            fields.final.value === entry.version &&
            fields.prompt?.version === entry.version
          )
            linked.push(child)
        }
      }
      if (active) links.value.set(entry.key, linked.map(item => ({
        key: item.project_id,
        label: '影视剧 · ' + item.name,
        to: { path: '/projects', query: { category: item.category, project: item.project_id, tab: 'desk' } },
      })))
    } catch {
      if (active) incomplete.value = true
    } finally {
      history?.dispose()
      if (active) looking.value = false
    }
  },
  { immediate: true },
)
</script>
<template>
  <section aria-label="项目资产" class="inventory">
    <header>
      <h2>归档与引用</h2>
      <RouterLink :to="link('references')" class="btn"
        >查看引用来源 · {{ reader.project?.manifest.asset_refs?.length || 0 }}</RouterLink
      >
      <RouterLink :to="link('files')" class="btn">工程与文件</RouterLink>
    </header>
    <div v-if="rows.length" class="toolbar">
      <select v-model="filter" aria-label="资产类型" data-testid="asset-kind">
        <option value="">全部资产 · {{ rows.length }}</option>
        <option v-for="kind in kinds" :key="kind" :value="kind">{{ kind }}</option>
      </select>
      <input
        v-model="search"
        aria-label="查找资产"
        data-testid="asset-search"
        type="search"
        placeholder="搜索名称、正文、版本或使用位置"
      />
    </div>
    <div v-if="current" class="inventory-body">
      <div class="shelf" role="group" aria-label="资产清单">
        <button
          v-for="r in matching"
          :key="r.key"
          type="button"
          :data-testid="'asset-' + r.key"
          :aria-pressed="r.key === current.key"
          @click="selected = r.key"
        >
          <span>{{ r.kind }} · {{ r.source }}</span>
          <strong>{{ r.title }}</strong>
          <small v-if="r.file && links.get(r.file.file_id)?.length">{{ links.get(r.file.file_id)?.[0].label }}</small>
          <small v-else>{{
            r.text?.slice(0, 48) ||
            (r.uses.length > 1
              ? r.uses.length + ' 个项目内使用位置'
              : r.uses[0]?.label && !r.title.startsWith(r.uses[0].label)
                ? r.uses[0].label
                : '')
          }}</small>
        </button>
      </div>
      <article :key="current.key" data-testid="asset-preview">
        <span v-if="current.text && current.uses.length > 1">同文稿件各自保留版本</span>
        <span v-else
          >{{ current.source }} · 版本
          <code :title="current.version">{{ current.version.slice(-12) }}</code></span
        >
        <h2>{{ current.title }}</h2>
        <ProjectMedia
          v-if="current.file"
          :reader="reader"
          :file-id="current.file.file_id"
          :kind="mediaKind(current.file.path)"
          :label="current.title"
          contain
          @denied="emit('denied')"
        />
        <p v-if="current.text" class="manuscript">{{ current.text }}</p>
        <details v-if="current.file">
          <summary>项目文件路径</summary>
          <code>{{ current.file.path }}</code>
        </details>
        <button
          v-if="canReuse"
          type="button"
          data-testid="reuse-image"
          class="btn"
          @click="emit('reuse', current)"
        >
          用作「{{ referenceTarget }}」的参考
        </button>
        <h3>使用位置</h3>
        <p v-if="looking" role="status">正在核对关联作品…</p>
        <p v-else-if="incomplete">{{ destinations.length ? '部分关联作品暂时无法核对。' : '暂时无法核对关联作品。' }}</p>
        <p v-else-if="!current.uses.length && !destinations.length">当前修订未登记使用位置。</p>
        <div class="uses" @click="rememberSelection">
          <RouterLink
            v-for="item in destinations"
            :key="item.key"
            :to="item.to"
          >
            {{ item.label }} ›
          </RouterLink>
          <RouterLink
            v-for="(use, i) in current.uses"
            :key="i"
            :to="link(use.tab || 'desk', use.position)"
            @click="use.object && emit('open', use.object, current.file?.file_id)"
            >{{ use.label }}
            <small v-if="use.textVersion && current.uses.length > 1">· {{ use.textVersion.slice(-8) }}</small>
            ›</RouterLink
          >
        </div>
      </article>
    </div>
    <p v-else-if="looking" role="status">正在核对关联作品…</p>
    <p v-else-if="incomplete">暂时无法核对关联作品。</p>
    <p v-else-if="rows.length">没有匹配的资产，试试其他名称或分类。</p>
    <p v-else>项目还没有素材。可在工作台导入文件或保存稿件。</p>
  </section>
</template>
<style scoped>
.inventory {
  color: var(--ink);
}
.inventory,
article,
.shelf,
.uses {
  display: grid;
  min-width: 0;
  align-content: start;
  gap: 14px;
}
header,
.toolbar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
}
header h2 {
  margin-right: auto;
}
.toolbar input {
  flex: 1 1 250px;
  min-width: 0;
}
.inventory-body {
  display: grid;
  grid-template-columns: minmax(240px, 1fr) minmax(0, 2fr);
  gap: 20px;
  align-items: start;
}
.shelf {
  gap: 6px;
  max-height: 72vh;
  overflow: auto;
}
.shelf button,
article {
  border: 1px solid var(--line);
  border-radius: 12px;
  background: var(--subtle);
  color: inherit;
  text-align: left;
  padding: 16px;
  overflow-wrap: anywhere;
}
.shelf button {
  display: grid;
  gap: 6px;
  cursor: pointer;
  min-width: 0;
}
.shelf button:hover,
.shelf button[aria-pressed='true'] {
  border-color: var(--accent);
  color: var(--accent);
}
.shelf button[aria-pressed='true'] {
  background: color-mix(in srgb, var(--accent) 8%, var(--subtle));
}
small,
span {
  color: var(--muted);
  font-size: 13px;
}
.shelf small {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  min-width: 0;
}
article {
  padding: clamp(16px, 2vw, 30px);
}
article .btn {
  justify-self: start;
  white-space: normal;
}
h2,
h3,
p {
  margin: 0;
}
.manuscript {
  white-space: pre-wrap;
  line-height: 1.85;
  max-height: 52vh;
  overflow: auto;
}
.uses a {
  color: var(--accent);
  overflow-wrap: anywhere;
}
@media (max-width: 1000px) {
  .inventory-body {
    grid-template-columns: minmax(0, 1fr);
    gap: 12px;
  }
  .shelf {
    max-height: 27vh;
  }
  .shelf button {
    padding: 10px;
  }
}
</style>
