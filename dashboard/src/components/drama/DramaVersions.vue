<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useVisible } from '../../platform/visible'
import { shotDisplayFiles } from '../../platform/drama-presentation'
import { useRoute, useRouter } from 'vue-router'
import { ProjectReader, type DramaVersion, type DramaSelection } from '../../platform/project-reader'
import DramaProse from './DramaProse.vue'
import DramaDocument from './DramaDocument.vue'
import DramaFile from './DramaFile.vue'
const props = defineProps<{ reader: ProjectReader; versions: DramaVersion[]; selections?: DramaSelection[]; selectedKey?: string | null; boardFile?:string|null; sharedLook?:string|null; selectionUnknown?: boolean; combinedSelected?: boolean; previewKey?: string; playingFile?: string; materialMode?: boolean; downloadable?: boolean; fixed?: boolean }>()
const route = useRoute(), router = useRouter()
const purposeName: Record<string, string> = { whitebox: '白模工程', lighting: '环境与灯光方案', storyboard: '分镜图', keyframe: '关键帧', segment_video: '片段视频', shot_video: '整镜视频', video: '视频', image: '图像', preview: '预览', audio: '音频', project: '可编辑工程', subtitle: '字幕', text_layer: '后期字层' }
const selectedKeys = computed(() => new Set([props.selectedKey, ...(props.selections || []).map(s => s.version_key)].filter(Boolean)))
const version = computed(() => {
  if(route.query.version)return props.versions.find(v=>v.key===route.query.version)
  if(props.boardFile!==undefined || props.sharedLook!==undefined)return
  if(props.previewKey)return props.versions.find(v=>v.key===props.previewKey)
  if(props.materialMode)return props.versions.at(-1)
  if(props.selectedKey)return props.versions.find(v=>v.key===props.selectedKey)
  const chosen=props.versions.filter(v=>selectedKeys.value.has(v.key))
  return chosen.find(v=>v.purpose==='shot_video')??chosen.find(v=>v.purpose==='keyframe')??chosen[0]??props.versions.at(-1)
})
const showSharedLook = computed(() => props.sharedLook !== undefined && !route.query.version)
const promptFiles = computed(()=>new Set(props.reader.project?.manifest.files.filter(f=>f.role==='prompt').map(f=>f.file_id)))
function recordName(v:DramaVersion, id:string, index:number) {
  if (!promptFiles.value.has(id)) return '制作记录 '+(index+1)
  const prompts = v.generation_record_file_ids.filter(key=>promptFiles.value.has(key))
  return '本版提示词' + (prompts.length>1 ? ' '+(prompts.indexOf(id)+1) : '')
}
const displayed = computed(() => version.value ? [version.value] : [])
const fileBatchSize = 12, visibleCount = ref(fileBatchSize)
const sentinel = ref<HTMLElement | null>(null), nearEnd = useVisible(sentinel, '200px')
watch([() => props.reader, version], () => { visibleCount.value = fileBatchSize })
// The main review player already displays this file. Keep supporting
// files and the full history, without a second player or take selector.
const files = computed(() => version.value ? shotDisplayFiles(version.value).filter(f=>f.file_id !== props.playingFile) : [])
const visibleFiles = computed(() => files.value.slice(0, visibleCount.value))
const galleryItems = computed(() => files.value.map(f => ({ fileId: f.file_id, label: `${version.value!.label} · ${purposeName[f.purpose] || '成果文件'}` })) || [])
watch([nearEnd, visibleCount], async () => {
  await nextTick()
  const bounds = sentinel.value?.getBoundingClientRect()
  if (nearEnd.value && bounds && bounds.top < window.innerHeight + 200 && bounds.bottom > 0) showMoreFiles()
}, { flush: 'post' })
// A string ref inside v-for becomes an array; the observer needs one actual element.
function setSentinel(element: unknown) { sentinel.value = element as HTMLElement | null }
function showMoreFiles() { visibleCount.value = Math.min(visibleCount.value + fileBatchSize, files.value.length) }
const reviewName = (state: string) => ({ unreviewed: '未审核', in_review: '审核中', approved: '此版已有审核记录', rejected: '需修改' }[state] || '未审核')
function selectionName(v:DramaVersion, history=false) {
  if (props.selectionUnknown && v.purpose==='shot_video') return '选用待核对'
  if (selectedKeys.value.has(v.key)) return props.combinedSelected && v.purpose==='shot_video'
    ? '原分镜 · 恢复后使用' : '项目选用'
  return history ? '未选用' : '未选用候选'
}
function versionNote(v:DramaVersion) {
  if (v.purpose==='shot_video' && v.key.startsWith('take-') && v.change_note==='拍摄交回，待审看')
    return '收片时记录 · '+v.change_note
  return v.change_note
}
function reviewStatus(v:DramaVersion) {
  return v.purpose==='shot_video' && v.key.startsWith('take-') && v.review.state==='unreviewed'
    ? '尚无正式审核记录' : reviewName(v.review.state)
}
function select(field: string, value: string) { void router.push({ path: route.path, query: { ...route.query, publish: undefined, publication: undefined, [field]: value || undefined, ...(field === 'version' ? { compare: undefined } : {}) } }) }
</script>
<template>
  <section class="panel" :class="{ 'material-mode': materialMode, delivery: downloadable }">
    <h2>{{ materialMode ? '剧情状态' : '制作成果' }}</h2><slot />
    <p v-if="boardFile===undefined && !versions.length" class="muted">尚未登记制作版本。已有文件保留原记录，不自动视为第一版或已批准成果。</p>
    <template v-else>
      <p v-if="boardFile===null" role="alert">本镜分镜图不可用，请核对版本。</p>
      <p v-else-if="!showSharedLook && boardFile===undefined && !version" class="muted">当前修订或状态没有指定的版本，请重新选择。</p>
      <div v-if="!fixed && !playingFile && (versions.length > 1 || ((boardFile!==undefined || sharedLook!==undefined) && versions.length))" class="toolbar"><label>当前查看版本<select :value="version?.key || ''" @change="select('version', ($event.target as HTMLSelectElement).value)"><option v-if="sharedLook!==undefined" value="">{{sharedLook?'共用原图':'暂无共用图'}}</option><option v-if="boardFile!==undefined" disabled value="">{{boardFile?'本镜分镜图 · 已选用':'本镜分镜图 · 待核对'}}</option><option v-for="v in versions" :key="v.key" :value="v.key">{{ v.label }}{{ selectedKeys.has(v.key) ? ' · '+selectionName(v) : '' }}{{ v.purpose ? ' · ' + (purposeName[v.purpose] || '制作成果') : '' }}</option></select></label></div>
      <div v-if="showSharedLook && sharedLook" class="thumb-grid">
        <DramaFile :reader="reader" :file-id="sharedLook" label="共用原图" thumbnail hide-label />
      </div>
      <DramaFile v-if="boardFile" :reader="reader" :file-id="boardFile" label="本镜选用分镜图" :hide-label="!!versions.length" />
      <p v-if="!playingFile && versions.length && !(downloadable && fixed)" class="muted">切换查看不会更改项目选用。</p>
      <div class="version-grid"><article v-for="v in displayed" :key="v.key" :class="{ 'delivery-film': downloadable && files.length === 1 && files[0].purpose === 'video' }"><h3 v-if="!materialMode">{{ v.label }} <span class="muted">{{ selectionName(v) }}</span></h3><figure v-if="files.length || materialMode" class="material-preview"><div class="thumb-grid"><DramaFile thumbnail :downloadable="downloadable" :hide-label="materialMode" v-for="(f, index) in visibleFiles" :key="f.file_id" :reader="reader" :file-id="f.file_id" :label="`${v.label} · ${purposeName[f.purpose] || '成果文件'}`" :gallery="{ id: `version-${v.key}`, items: galleryItems, index }" /></div>
        <div v-if="files.length > fileBatchSize" class="file-pagination">
          <span class="muted" role="status">已显示 {{ visibleFiles.length }} / {{ files.length }} 个文件</span>
          <span v-if="visibleFiles.length < files.length" :ref="setSentinel" class="file-sentinel" aria-hidden="true" />
        </div>
        <figcaption v-if="materialMode && (versions.length>1 || versionNote(v))"><template v-if="versions.length>1">{{v.label}}<span v-if="v.review.state==='approved' || v.review.state==='rejected'"> · {{reviewStatus(v)}}</span></template><DramaProse :text="versionNote(v)" :drama="reader.content?.ai_short_drama" /></figcaption></figure><div v-if="!materialMode" class="version-info"><DramaProse v-if="!materialMode" :text="versionNote(v)" :drama="reader.content?.ai_short_drama" /><RouterLink v-if="!playingFile" class="basis-link" :to="{ path: route.path, query: { ...route.query, revision: v.basis_revision_id, version: undefined, compare: undefined } }">查看本版制作依据 →</RouterLink><p class="muted">{{ reviewStatus(v) }}{{ v.parent_version_key ? ' · 基于 ' + (versions.find(p => p.key === v.parent_version_key)?.label || '此前版本') : '' }}</p><p v-if="(v.purpose === 'whitebox' || v.file_refs.some(f => f.purpose === 'whitebox')) && !v.file_refs.some(f => f.purpose === 'preview' || f.purpose === 'image')" class="muted">本版预览待生成；旧版预览不会代替本版。</p><DramaDocument v-if="v.change_record_file_id" :reader="reader" :file-id="v.change_record_file_id" :title="playingFile && v.key.startsWith('take-') ? '回片记录' : '完整修改记录'" /><DramaDocument v-if="v.lighting_record_file_id" :reader="reader" :file-id="v.lighting_record_file_id" title="场景状态与灯光方案" /><DramaDocument v-if="v.spatial_record_file_id" :reader="reader" :file-id="v.spatial_record_file_id" title="白模空间与相机说明" /><DramaDocument v-if="v.composition_file_id" :reader="reader" :file-id="v.composition_file_id" title="固定剪辑来源" /><DramaDocument v-if="v.review.record_file_id" :reader="reader" :file-id="v.review.record_file_id" title="此版审核记录" /><DramaDocument v-for="(id, index) in v.generation_record_file_ids" :key="id" :reader="reader" :file-id="id" :title="recordName(v,id,index)" /></div></article></div>
      <details v-if="!fixed && versions.length>1" class="version-history"><summary>已登记成果 · {{ versions.length }} 版</summary><div v-for="v in versions" :key="v.key" class="history-row"><RouterLink :to="{ path: route.path, query: { ...route.query, version: v.key, compare: undefined } }"><strong>{{ v.label }}</strong> · {{ selectionName(v,true) }} · {{ reviewStatus(v) }} →</RouterLink><DramaProse :text="versionNote(v)" :drama="reader.content?.ai_short_drama" /></div></details>
    </template>
  </section>
</template>
<style scoped>
.thumb-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(340px, 1fr)); gap: 16px; align-items: start; }
@media (max-width: 720px) { .thumb-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
.thumb-grid :deep(.drama-file) { min-width: 0; min-height: 0; }
.file-sentinel { display: block; width: 100%; height: 2px; }
.file-pagination { display: flex; align-items: center; justify-content: center; flex-wrap: wrap; gap: 12px; padding: 16px; }
.version-grid :deep(.image-open img) { max-height: 570px; object-fit: contain; }
.version-grid.comparing :deep(.image-open img) { height: 260px; object-fit: contain; }
.version-history { border-top: 1px solid var(--line); margin-top: 22px; padding-top: 16px; font-size: 13px; }
summary { cursor: pointer; color: var(--muted); }.history-row { border-top: 1px solid var(--line); padding-top: 12px; margin-top: 14px; }.history-row a { color: var(--accent); display: block; margin-bottom: 8px; }

.panel { background: var(--shell-panel); border: 1px solid var(--line); border-radius: 8px; padding: 20px; min-width: 0; }h2 { font-size: 15px; margin-bottom: 14px; }h3 { font-size: 15px; margin: 18px 0 10px; }.muted { color: var(--muted); font-size: 13px; line-height: 1.85; }.prose { white-space: pre-wrap; line-height: 1.85; }.toolbar { margin-top:16px; display: flex; flex-wrap: wrap; gap: 16px; margin-bottom: 12px; }label { display: grid; gap: 6px; max-width: 100%; }select { max-width: 100%; min-width: 180px; border: 1px solid var(--line); border-radius: 8px; padding: 9px; background: var(--panel); color: var(--ink); }.version-grid, .outputs { display: grid; gap: 18px; min-width: 0; }.version-grid > *, .outputs > * { min-width: 0; }.comparing { grid-template-columns: repeat(2, minmax(0, 1fr)); }.outputs { margin: 18px 0; }@media(max-width:800px) { .comparing { grid-template-columns: minmax(0, 1fr); } }
.material-preview { margin:0; }.material-mode .material-preview { border:1px solid var(--line); border-radius:8px; overflow:hidden; background:var(--shell-panel); }.material-mode .outputs { margin:0; }.material-mode :deep(.project-media.image) { border-radius:0; }.material-mode figcaption { padding:12px 18px; font-size:12px; color:var(--muted); }.material-mode figcaption :deep(.drama-prose) { font-size:12px; }.material-mode .toolbar { gap:10px; margin:18px 0; }.material-mode label { font-size:12px; color:var(--muted); }.material-mode select { border-radius:6px; padding:9px 11px; font:inherit; color:var(--ink); }.material-mode .version-grid { gap:14px; }.basis-link { display:block; color:var(--accent); font-size:12px; margin:14px 0; }
.version-info { display: contents; }
.material-mode .thumb-grid { grid-template-columns: repeat(auto-fit,minmax(min(100%,300px),1fr)); }
.material-mode :deep(.tile:only-child .review-frame) { aspect-ratio:auto; height:clamp(280px,50vh,560px); }
.material-mode :deep(.review-frame .project-media) { aspect-ratio:auto; min-width:0; }
.delivery .thumb-grid { grid-template-columns: repeat(auto-fit, minmax(min(100%, 340px), 1fr)); }
.delivery .delivery-film .thumb-grid { grid-template-columns: minmax(0, 1fr); }
@media (min-width: 901px) {
  .delivery-film { display: grid; grid-template-columns: minmax(0, 2fr) minmax(260px, 1fr); align-items: start; column-gap: 24px; }
  .delivery-film h3 { grid-column: 1 / -1; }
  .delivery-film .version-info { display: block; min-width: 0; }
}
</style>
