<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { RouteLocationRaw } from 'vue-router'
import { ProjectReader, projectContentView } from '../../platform/project-reader'
import { useOriginalDownload } from '../../platform/original-download'
import DramaDocument from './DramaDocument.vue'
import DramaFile from './DramaFile.vue'
import DramaVersions from './DramaVersions.vue'
import DramaTips from './DramaTips.vue'
import DramaPublication from './DramaPublication.vue'

import {importedOutputs} from '../../platform/production-board'
import { singleFilm } from '../../platform/work-structure'
import EpisodeMaster from './EpisodeMaster.vue'
import DeliveryImport from './DeliveryImport.vue'
import {outputKinds,type OutputKind} from '../../platform/delivery-import'
import type {DramaDeliverable} from '../../platform/project-content'
const emit=defineEmits<{saved:[]}>()
const props = defineProps<{
  reader: ProjectReader
  q: (key: string) => string
  link: (change: Record<string, string | undefined>) => RouteLocationRaw
  target: string
}>()

const project = computed(() => props.reader.project!)
const drama = computed(() => projectContentView(project.value, props.reader.content)!.ai_short_drama!)
const delivery = computed(() => drama.value.deliverables.find(d => d.key === props.q('deliverable')))
const candidates = computed(() => drama.value.world_candidates.filter(c => delivery.value ? c.source.kind === 'deliverable' && c.source.key === delivery.value.key : true))
const outputs=computed(()=>importedOutputs(drama.value.deliverables,project.value.manifest.files))
const episodic = computed(()=>drama.value.episodes.length > 0 &&
  !singleFilm(project.value.manifest.extensions?.['studio.production_format'],drama.value.episodes))
const episode = computed(()=>drama.value.episodes.find(e=>e.key===props.q('episode')))
const episodeUploads = computed(()=>drama.value.deliverables.filter(d=>
  d.episode_key===episode.value?.key && outputs.value.kinds.get(d.key)==='master'))
const hasFilm = (e: {key:string;output_file_id:string|null}) => !!e.output_file_id || outputs.value.films.has(e.key)
const moreUploads = ref<HTMLDetailsElement>()
const writable = computed(()=>!!project.value.can_write && project.value.revision_id===project.value.head_revision_id && !!props.reader.content?.ai_short_drama)
const otherOutputs = computed(()=>drama.value.deliverables.filter(d=>!episodic.value || !d.episode_key ||
  outputs.value.kinds.get(d.key)!=='master' || d.versions.length || d.delivery_record_file_ids.length))
function source(d:DramaDeliverable){
 const kind=outputs.value.kinds.get(d.key)
 return kind?outputKinds[kind as OutputKind]:''
}
function scope(d:DramaDeliverable){
 return drama.value.episodes.find(e=>e.key===d.episode_key)?.title||'全剧'
}
const { downloading, downloadProblem, downloadOriginal, cancelDownload } = useOriginalDownload()
watch([()=>props.reader,delivery,()=>props.q('version'),()=>props.q('package')],cancelDownload,{flush:'sync'})
</script>

<template>
  <template v-if="q('view')==='master'">
    <EpisodeMaster v-if="episode && episodic" :key="project.revision_id+episode.key" :reader="reader"
      :episode="episode" :writable="writable"
      :uploads="episodeUploads"
      @saved="emit('saved')" />
    <p v-else class="empty">当前修订没有这集，请返回分集清单重新选择。</p>
  </template>
  <template v-else-if="q('deliverable') && q('version') && !q('package')">
    <template v-if="delivery && delivery.versions.some(v => v.key === q('version'))">
      <p class="muted">成果版本 · {{ delivery.title }}</p>
      <DramaVersions downloadable fixed :reader="reader" :versions="delivery.versions" :selected-key="delivery.selected_version_key" />
      <section class="panel">
        <h2>实际交付回执</h2>
        <p class="muted">下列记录属于此成果项；仅有回执明确指向本版本时，才表示该版本已经交付。</p>
        <DramaDocument v-for="(id, i) in delivery.delivery_record_file_ids" :key="id" :reader="reader" :file-id="id" :title="'交付记录 ' + (i + 1)" />
        <p v-if="!delivery.delivery_record_file_ids.length" class="empty">尚未登记实际交付回执。</p>
      </section>
    </template>
    <p v-else class="empty">当前修订没有此成果版本。</p>
  </template>

  <template v-else-if="q('package')">
    <section v-if="delivery && q('package') === delivery.key" class="panel">
      <p class="muted">固定成果版本与实际交付回执分别核对。</p>
      <DramaVersions downloadable v-if="delivery.versions.length" :reader="reader" :versions="delivery.versions" :selected-key="delivery.selected_version_key" />
      <div v-else-if="!q('version') && delivery.file_ids.length" class="thumb-grid">
        <DramaFile v-for="(id, i) in delivery.file_ids" :key="id" thumbnail downloadable :reader="reader" :file-id="id" :label="`成果文件 ${i + 1}`" />
      </div>
      <p v-else-if="q('version')" class="empty">当前修订没有此成果版本。</p>
      <h3>实际交付记录</h3>
      <DramaDocument v-for="(id, i) in delivery.delivery_record_file_ids" :key="id" :reader="reader" :file-id="id" :title="'交付记录 ' + (i + 1)" />
      <p v-if="!delivery.delivery_record_file_ids.length" class="empty">尚未登记实际交付回执。</p>
    </section>
    <p v-else class="empty">当前修订没有此成果或交付包。</p>
  </template>

  <template v-else-if="q('deliverable')">
    <template v-if="delivery">
      <div class="section-head">
        <button v-if="source(delivery) && !delivery.versions.length" data-testid="download-original" class="btn primary" :disabled="downloading" @click="downloadOriginal(reader, delivery.file_ids[0])">{{downloading?'正在取回…':'下载原件'}}</button>
        <RouterLink v-if="!source(delivery)||delivery.delivery_record_file_ids.length" class="btn" :to="link({ package: delivery.key })">查看交付包与回执</RouterLink>
      </div>
      <p v-if="downloadProblem" role="alert">{{downloadProblem}}</p>
      <p v-if="source(delivery)" class="muted">{{scope(delivery)}} · {{source(delivery)}} · 本地上传</p>
      <p class="prose">{{ delivery.description }}</p>
      <DramaVersions downloadable v-if="delivery.versions.length" :reader="reader" :versions="delivery.versions" :selected-key="delivery.selected_version_key" />
      <section v-if="!source(delivery)||delivery.delivery_record_file_ids.length" class="panel">
        <h2>实际交付记录</h2>
        <p v-if="!delivery.delivery_record_file_ids.length" class="muted">尚未登记实际交付。导出或下载不代表客户已收到。</p>
        <DramaDocument v-for="(id, i) in delivery.delivery_record_file_ids" :key="id" :reader="reader" :file-id="id" :title="`交付记录 ${i + 1}`" />
      </section>
      <section v-if="!delivery.versions.length && (!source(delivery)||/\.(mp4|webm|mov|jpg|jpeg|png|webp|gif|wav|aac|flac|mp3|m4a)$/i.test(delivery.title))" class="panel">
        <h2>已有文件</h2>
        <div class="thumb-grid">
          <DramaFile v-for="(id, i) in delivery.file_ids" :key="id" thumbnail :downloadable="!source(delivery)" :reader="reader" :file-id="id" :label="`成果文件 ${i + 1}`" />
        </div>
      </section>
      <DramaTips :project-id="project.project_id" :revision-id="project.revision_id" :target="target" />
    </template>
    <p v-else class="empty">当前修订没有这项成果。</p>
  </template>

  <template v-else>
    <section v-if="episodic" class="deliveries" aria-label="分集交片">
      <header><h2>分集交片</h2><span>已有成片 {{ drama.episodes.filter(hasFilm).length }} / {{ drama.episodes.length }} 集</span></header>
      <RouterLink v-for="e in drama.episodes" :key="e.key" :to="link({view:'master',episode:e.key,version:undefined})">
        <strong>{{e.title}}</strong><span>{{hasFilm(e)?'查看成片':writable?'待上传成片':'暂无成片'}}　→</span>
      </RouterLink>
    </section>
    <details v-if="writable && episodic" ref="moreUploads" class="more-uploads">
      <summary>上传全剧成片、工程或其他文件</summary>
      <DeliveryImport :key="project.revision_id" :reader="reader" @pending="moreUploads?.setAttribute('open','')" @saved="emit('saved')" />
    </details>
    <DeliveryImport v-else-if="writable" :key="project.revision_id" :reader="reader" @saved="emit('saved')" />
    <div class="material-grid">
      <RouterLink v-for="d in otherOutputs" :key="d.key" class="production-card" :to="link({ deliverable: d.key, version: undefined, compare: undefined })">
        <small v-if="source(d)" class="muted">{{scope(d)}} · {{source(d)}}</small>
        <h3>{{ d.title }}</h3>
        <p class="prose">{{ d.description }}</p>
        <p v-if="source(d)" class="muted">本地上传 · {{d.delivery_record_file_ids.length?'有交付记录':'已归档'}}</p>
        <p v-else class="muted">{{ d.versions.find(v => v.key === d.selected_version_key)?.label || '当前选用未整理' }} · {{ d.delivery_record_file_ids.length ? '有交付记录' : '尚无交付记录' }}</p>
      </RouterLink>
    </div>
    <p v-if="!episodic && !drama.deliverables.length" class="empty">尚未登记成果项。</p>
    <section v-for="e in drama.episodes.filter(e => (!episodic && e.output_file_id) || e.edit_file_id)" :key="e.key" class="panel">
      <h3>{{ e.title }} · 已有分集文件</h3>
      <DramaFile v-if="!episodic && e.output_file_id" :reader="reader" :file-id="e.output_file_id" label="成片" />
      <DramaFile v-if="e.edit_file_id" :reader="reader" :file-id="e.edit_file_id" label="编辑工程" />
    </section>
  </template>

  <DramaPublication v-if="candidates.length && q('view')!=='master' && !(q('deliverable') && q('version') && !q('package'))" :reader="reader" :candidates="candidates" />
</template>

<style scoped>
.more-uploads summary {cursor:pointer;color:var(--muted);font-size:14px;margin-bottom:14px}
.deliveries {margin:8px 0 26px}
.deliveries header,.deliveries a {display:flex;align-items:center;justify-content:space-between;gap:18px;padding:18px 0}
.deliveries h2 {margin:0;font-size:19px}
.deliveries a {border-bottom:1px solid var(--line);color:var(--ink);text-decoration:none;overflow-wrap:anywhere}
.deliveries a:hover {color:var(--accent)}
.deliveries span {color:var(--muted);font-size:14px;flex-shrink:0}

.thumb-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, max(320px, calc((100% - 32px) / 3))), 1fr)); gap: 16px; align-items: start; }
@media (max-width: 720px) { .thumb-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
.thumb-grid :deep(.drama-file) { min-width: 0; min-height: 0; }
.thumb-grid :deep(.drama-file.movie) { order: -1; }
@media (max-width: 720px) { .thumb-grid :deep(.drama-file.movie), .thumb-grid :deep(.drama-file.document) { grid-column: 1 / -1; } }
.panel { background: var(--shell-panel); border: 1px solid var(--line); border-radius: 8px; padding: 20px; min-width: 0; }
h2 { font-size: 18px; line-height: 1.35; margin: 0 0 10px; }
.panel h2 { font-size: 15px; }
h3 { font-size: 15px; margin: 8px 0; }
.muted { color: var(--muted); font-size: 12px; line-height: 1.85; }
.prose { white-space: pre-wrap; font-size: 14px; line-height: 1.85; }
.empty { color: var(--muted); padding: 0; border: 0; font-size: 13px; line-height: 1.8; }
.btn { justify-self: start; font-size: 14px; border-radius: 8px; padding: 8px 12px; min-height: 35px; }
.material-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(220px, 1fr)); gap: 16px; align-items: stretch; margin: 16px 0; }
.production-card { display: block; min-width: 0; border: 1px solid var(--line); border-radius: 8px; background: var(--shell-panel); padding: 20px; }
.production-card:hover { border-color: var(--accent); }
.production-card h3 { font-size: 15px; margin: 10px 0; }
.production-card p { font-size: 13px; color: var(--muted); line-height: 1.85; margin: 14px 0; }
@media (max-width: 800px) {
  .material-grid { grid-template-columns: repeat(auto-fill, minmax(160px, 1fr)); gap: 12px; }
  .panel { padding: 16px; }
}
</style>
