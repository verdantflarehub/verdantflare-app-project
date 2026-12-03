<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ProjectReader, type DramaCharacterSource } from '../../platform/project-reader'
import { approvedCharacterReferenceIds, dramaCharacterSourceRoute } from '../../platform/project-source'
import { useHost } from '../../platform/host'
import ProjectMedia from '../ProjectMedia.vue'

const props = defineProps<{
  source: DramaCharacterSource | null | undefined
  canEdit: boolean
  dramaRevision?: string
  compact?: boolean
}>()

const emit = defineEmits<{
  pick: []
  bootstrap: []
}>()

const route = useRoute()
const { appSDK } = useHost()
const sourceReader = shallowRef<ProjectReader>()
const loading = ref(false)
const inaccessible = ref(false)
let generation = 0, alive = true, hidden = false

function clear() {
  generation++
  sourceReader.value?.dispose()
  sourceReader.value = undefined
  loading.value = false
}

async function loadSource() {
  clear()
  inaccessible.value = false
  if (!props.source || hidden || !alive) return
  const token = generation
  const next = new ProjectReader(props.source.project_id, props.source.revision_id)
  loading.value = true
  sourceReader.value = next
  try {
    await next.load()
    if (!alive || token !== generation) { next.dispose(); return }
    if (next.project?.manifest.category !== 'character') throw new Error('来源不可访问')
  } catch {
    next.dispose()
    if (alive && token === generation) {
      sourceReader.value = undefined
      inaccessible.value = true
    }
  } finally {
    if (alive && token === generation) loading.value = false
  }
}

watch(() => [props.source?.project_id, props.source?.revision_id, props.source?.reference_file_ids.join(',')], () => {
  void loadSource()
}, { immediate: true })

const stop = appSDK.lifecycle.subscribe(event => {
  if (event === 'hidden') { hidden = true; clear() }
  if (event === 'active') { hidden = false; void loadSource() }
  if (event === 'dispose') { alive = false; clear() }
})

onBeforeUnmount(() => { alive = false; clear(); stop() })

const sourceLink = computed(() => props.source ? dramaCharacterSourceRoute(props.source, route.fullPath, props.dramaRevision) : undefined)
const primaryFileId = computed(() => props.source?.reference_file_ids[0] || null)
const approvedSet = computed(() => sourceReader.value?.project ? approvedCharacterReferenceIds(sourceReader.value.project, sourceReader.value.content) : new Set<string>())
const reviewCount = computed(() => sourceReader.value?.content?.character?.reference_reviews?.length || 0)
</script>

<template>
  <div v-if="compact" class="char-source-thumb" data-testid="drama-character-source-thumb">
    <ProjectMedia
      v-if="sourceReader?.project && primaryFileId"
      :reader="sourceReader"
      :file-id="primaryFileId"
      kind="image"
      :label="sourceReader.project.manifest.name"
      thumbnail
      :edge="640"
    />
    <span v-else-if="inaccessible" class="inaccessible-thumb" data-testid="source-inaccessible">来源不可访问</span>
    <span v-else class="inaccessible-thumb">{{ loading ? '读取中…' : '人' }}</span>
  </div>

  <section v-else class="panel char-source-panel" data-testid="drama-character-source-panel">
    <h2>角色设计来源</h2>

    <template v-if="source">
      <p v-if="loading" class="muted" role="status">正在按固定修订读取角色设计…</p>

      <div v-else-if="inaccessible" class="inaccessible-box" role="alert" data-testid="character-source-inaccessible">
        <strong>来源不可访问</strong>
        <p class="muted">已保留历史定位，本剧其他资料仍可继续查看与编辑。</p>
        <dl class="locator-kv">
          <dt>来源项目</dt><dd class="mono">{{ source.project_id }}</dd>
          <dt>固定修订</dt><dd class="mono">{{ source.revision_id }}</dd>
          <dt>所选参考</dt><dd class="tabular-nums">{{ source.reference_file_ids.length }} 张</dd>
        </dl>
        <button type="button" class="btn" @click="loadSource">重试读取</button>
      </div>

      <template v-else-if="sourceReader?.project">
        <div class="source-preview-grid">
          <ProjectMedia
            v-for="(fid, idx) in source.reference_file_ids"
            :key="fid"
            :reader="sourceReader"
            :file-id="fid"
            kind="image"
            :label="idx === 0 ? `${sourceReader.project.manifest.name} · 主定妆` : `参考图 ${idx + 1}`"
            thumbnail
            :edge="640"
          />
        </div>
        <dl class="locator-kv">
          <dt>角色设计</dt><dd>{{ sourceReader.project.manifest.name }}</dd>
          <dt>来源项目</dt><dd class="mono">{{ source.project_id }}</dd>
          <dt>固定修订</dt><dd class="mono">{{ source.revision_id }}</dd>
          <dt>审定状态</dt>
          <dd>
            {{ source.reference_file_ids.every(id => approvedSet.has(id)) ? `已审定（${reviewCount} 条记录）` : '固定修订参考' }}
          </dd>
        </dl>
        <div class="source-actions">
          <RouterLink v-if="sourceLink" class="btn" data-testid="view-character-design" :to="sourceLink">查看角色设计</RouterLink>
        </div>
      </template>
    </template>

    <p v-else class="muted">尚未选用项目内角色设计；可从已有角色设计选用已审定妆，或从此人物建立角色设计。</p>

    <div v-if="canEdit" class="source-actions">
      <button type="button" class="btn primary" data-testid="pick-character-design" @click="emit('pick')">
        {{ source ? '更换角色设计' : '选用角色设计' }}
      </button>
      <button type="button" class="btn" data-testid="bootstrap-character-design" @click="emit('bootstrap')">
        从此人物建立角色设计
      </button>
    </div>
  </section>
</template>

<style scoped>
.char-source-thumb { width: 100%; height: 100%; display: flex; align-items: center; justify-content: center; }
.inaccessible-thumb { font-size: 12px; color: var(--muted); text-align: center; padding: 12px; }
.char-source-panel { display: grid; gap: 12px; }
.source-preview-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(110px, 1fr)); gap: 8px; }
.source-preview-grid :deep(.project-media) { border-radius: 8px; overflow: hidden; }
.locator-kv { display: grid; grid-template-columns: 64px minmax(0, 1fr); gap: 6px 8px; margin: 0; font-size: 12px; }
.locator-kv dt { color: var(--muted); }
.locator-kv dd { margin: 0; overflow-wrap: anywhere; }
.mono { font-family: monospace; font-size: 11px; }
.inaccessible-box { padding: 12px; border: 1px dashed var(--danger, #c64b4b); border-radius: 8px; display: grid; gap: 8px; }
.source-actions { display: flex; flex-wrap: wrap; gap: 8px; }
</style>
