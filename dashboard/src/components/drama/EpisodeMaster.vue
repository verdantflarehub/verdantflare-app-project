<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { DramaDeliverable, DramaEpisode } from '../../platform/project-content'
import type { ProjectReader } from '../../platform/project-reader'
import { useOriginalDownload } from '../../platform/original-download'
import DeliveryImport from './DeliveryImport.vue'

const props = defineProps<{
  reader: ProjectReader
  episode: DramaEpisode
  uploads: DramaDeliverable[]
  writable: boolean
}>()
const emit = defineEmits<{ saved: [] }>()
const films = computed(() => {
  const rows = props.uploads.map((d, i) => ({
    id: d.file_ids[0], name: d.title, label: '第 ' + (i + 1) + ' 次上传',
  })).reverse()
  const id = props.episode.output_file_id
  if (id && !rows.some(row => row.id === id)) {
    const path = props.reader.project!.manifest.files.find(f => f.file_id === id)?.path
    rows.push({ id, name: path?.split('/').pop() || '成片', label: '原分集成片' })
  }
  return rows
})
const selected = ref('')
const film = computed(() => selected.value ? films.value.find(f => f.id === selected.value) : films.value[0])
const { downloading, downloadProblem, downloadOriginal, cancelDownload } = useOriginalDownload()
const src = ref(''), error = ref('')
watch([() => props.reader, film], async ([reader, item], _, cleanup) => {
  let live = true
  cleanup(() => { live = false })
  cancelDownload()
  src.value = error.value = ''
  if (!item) return
  try {
    const url = await reader.media(item.id, 'video')
    if (live) src.value = url
  } catch {
    if (live) error.value = '暂时无法播放这份成片，请核对原件。'
  }
}, { immediate: true })
</script>

<template>
  <section class="master" :class="{ empty: !film }" aria-label="本集交片">
    <div v-if="film" class="player">
      <p v-if="error" role="alert">{{ error }}</p>
      <video v-else-if="src" :key="film.id" controls playsinline preload="metadata" :src="src" :aria-label="film.name"
        @error="error='浏览器无法播放这份成片。'" />
      <p v-else role="status">正在读取成片…</p>
    </div>
    <div class="info">
      <h2>{{ episode.title }}</h2>
      <template v-if="film">
        <p>{{film.label}} · {{film.name}}</p>
        <button type="button" class="btn" data-testid="download-original" :disabled="downloading"
          @click="downloadOriginal(reader,film.id)">{{downloading?'正在取回…':'下载原件'}}</button>
        <p v-if="downloadProblem" role="alert">{{downloadProblem}}</p>
      </template>
      <p v-else>本集尚未上传成片。</p>
      <DeliveryImport v-if="writable" master :initial-episode="episode.key" :reader="reader" @saved="emit('saved')" />
      <small v-if="writable">单个视频最大 64 MiB，保留同名原件。</small>
      <div v-if="films.length > 1" class="versions">
        <h3>本集成片</h3>
        <button v-for="row of films" :key="row.id" :aria-pressed="film===row" @click="selected=row.id">
          <span>{{row.name}}</span><small>{{row.label}}</small>
        </button>
      </div>
    </div>
  </section>
</template>

<style scoped>
.master{display:grid;grid-template-columns:minmax(0, 2fr) minmax(276px, 1fr);align-items:start;gap:24px;margin-top:24px}
.master.empty{grid-template-columns:1fr}
.player{display:grid;place-items:center;background:#101112;color:white;border-radius:10px;min-height:180px;overflow:hidden}
video{display:block;width:100%;max-height:68vh;object-fit:contain}
.info{min-width:0;overflow-wrap:anywhere}
h2{font-size:21px;margin:0 0 12px}
p{font-size:14px;line-height:1.6;margin:0 0 16px}
.info p,small{color:var(--muted)}
.info :deep(.import-output){margin:12px 0;padding:0;border:0;background:transparent}
.versions{margin-top:26px}
h3{font-size:15px;margin:0 0 8px}
.versions button{display:flex;justify-content:space-between;align-items:center;gap:12px;padding:14px 0;width:100%;color:var(--ink);font:inherit;text-align:left;background:none;cursor:pointer;border:none;border-bottom:1px solid var(--line)}
.versions button[aria-pressed=true]{color:var(--accent);font-weight:600}
small{flex-shrink:0}
@media(max-width:900px){.master{grid-template-columns:1fr;gap:16px}}
</style>
