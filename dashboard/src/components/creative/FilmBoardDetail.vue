<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import type { ProjectReader } from '../../platform/project-reader'
import { boardImages } from '../../platform/shot-board'
import { dramaDocumentVersion, workbench } from '../../platform/workbench'
import ProjectMedia from '../ProjectMedia.vue'
import ShotPreparation from '../drama/ShotPreparation.vue'

const props = defineProps<{
  reader: ProjectReader
  shot: string
  title: string
  description?: string | null
  adopted: string | null
}>()
const emit = defineEmits<{ updated: [reader: ProjectReader]; saved: [] }>()
const route = useRoute()
const project = computed(() => props.reader.project!)
const object = computed(() => 'frame/' + props.shot)
const doc = computed(() => dramaDocumentVersion(project.value))
const pin = computed(() => workbench(project.value)[object.value] || {})
const files = computed(() => new Map(project.value.manifest.files.map(f => [f.file_id, f])))
const images = computed(() => boardImages({ image_file_id: props.adopted, versions: [] }, files.value, pin.value))
const base = ref<string>()
const locked = ref(false)
const shown = computed(() => base.value !== undefined && (!base.value || images.value.includes(base.value))
  ? base.value : images.value[0] || '')
const gallery = computed(() => ({
  id: project.value.project_id + '/' + object.value,
  index: images.value.indexOf(shown.value),
  items: images.value.map((fileId, i) => ({ fileId, label: props.title + ' · ' + (i + 1) })),
}))
const writable = computed(() => project.value.can_write && project.value.head_revision_id === project.value.revision_id &&
  !project.value.production_phase && !!doc.value)
const frameLabel = computed(() => pin.value.adopted?.human || project.value.production_phase ? '拍摄用图' : '本镜原图')
const wall = computed(() => ({ path: route.path, query: { ...route.query, shot: undefined, item: undefined, target: undefined } }))
const shoot = computed(() => ({ path: route.path, query: { ...wall.value.query, tab: 'desk',
  category: project.value.manifest.category, target: (project.value.manifest.category === 'video' ? 'board/' : 'shot/') + props.shot } }))
watch([object, doc, () => project.value.project_id], () => { base.value = undefined; locked.value = false })
function show(id: string) { if (!locked.value) base.value = id }
</script>

<template>
  <div class="film-detail" data-testid="film-board-detail">
    <header>
      <RouterLink class="btn" :to="wall" replace>返回分镜</RouterLink>
      <h2>{{ title }}</h2>
      <RouterLink class="btn" :to="shoot">进入拍摄</RouterLink>
    </header>
    <div class="board-view">
      <ProjectMedia v-if="shown" class="main-frame" :reader="reader" :file-id="shown" kind="image" thumbnail
        contain :edge="640" :label="title" :gallery="gallery" @gallery-pick="show" />
      <div v-else class="main-frame empty">{{ images.length ? '从头画' : writable ? '画第一张分镜图' : '暂无分镜图' }}</div>
      <div v-if="images.length > 1 || (!shown && images.length)" class="strip" aria-label="本镜候选">
        <button v-for="(id, i) in images" :key="id" :data-testid="'film-candidate-'+i" :disabled="locked" :aria-pressed="shown === id" @click="show(id)">
          <ProjectMedia inert :reader="reader" :file-id="id" kind="image" thumbnail contain :label="'候选 ' + (i + 1)" />
          {{ id === adopted ? frameLabel : '候选 ' + (i + 1) }}
        </button>
      </div>
      <small v-else-if="shown && shown === adopted">{{ frameLabel }}</small>
    </div>
    <aside>
      <template v-if="writable">
        <button v-if="shown" data-testid="film-redraw" class="btn" :disabled="locked" @click="show('')">从头画</button>
        <ShotPreparation :key="JSON.stringify([project.project_id,doc,object,shown])" :reader="reader"
          :frame="{shot, original: shown || null}" :adopted="adopted || ''" :description="description || ''"
          @locked="locked=$event" @candidate="base=$event" @updated="emit('updated',$event)" @saved="emit('saved')" />
      </template>
      <p v-else>{{ description }}</p>
      <small v-if="project.production_phase">此镜已进入正式制作，请按当前拍摄方案核对。</small>
    </aside>
  </div>
</template>

<style scoped>
.film-detail { display:grid;grid-template-columns:minmax(0,1fr) minmax(300px,32%);gap:20px;min-width:0 }
header {grid-column:1/-1;display:flex;align-items:center;flex-wrap:wrap;gap:12px}
h2 {font-size:18px;margin:0;flex:1;overflow-wrap:anywhere}
.board-view,aside {min-width:0;display:grid;align-content:start;gap:14px}
aside {background:var(--panel);border:1px solid var(--line);border-radius:14px;padding:18px}
aside > button {justify-self:end}
.main-frame {width:100%;max-width:100%;height:clamp(280px,54vh,730px);aspect-ratio:auto;background:#101112;border-radius:12px}
.main-frame:deep(.image-open),.main-frame:deep(img) {width:100%;height:100%;max-height:100%;min-height:0;object-fit:contain;background:#101112}
.main-frame:deep(.image-open) {grid-template:minmax(0,1fr)/minmax(0,1fr)}
.empty {display:grid;place-items:center;color:#eee}
.strip {display:flex;gap:10px;overflow:auto;padding:2px}
.strip button {flex:0 0 108px;border:2px solid transparent;border-radius:10px;padding:4px;background:var(--panel);color:inherit;cursor:pointer}
.strip button[aria-pressed=true] {border-color:var(--accent)}
.strip :deep(.project-media) {pointer-events:none}
.strip :deep(.image-open) {grid-template:minmax(0,1fr)/minmax(0,1fr)}
.strip :deep(img) {min-height:0;object-fit:contain}
@media(max-width:820px){.film-detail{grid-template-columns:minmax(0,1fr);gap:12px}.main-frame{height:clamp(220px,40vh,460px)}}
</style>
