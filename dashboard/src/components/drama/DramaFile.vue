<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ProjectReader } from '../../platform/project-reader'
import { useOriginalDownload } from '../../platform/original-download'
import ProjectMedia, { type MediaGallery } from '../ProjectMedia.vue'
const props = defineProps<{ reader: ProjectReader; fileId: string; label: string; hideLabel?: boolean; thumbnail?: boolean; downloadable?: boolean; gallery?: MediaGallery }>()
const kind = ref<'image' | 'audio' | 'video' | 'file' | null>(null), error = ref('')
const { downloading, downloadProblem, downloadOriginal, cancelDownload } = useOriginalDownload()
watch([() => props.reader, () => props.fileId, () => props.downloadable], cancelDownload, { flush: 'sync' })
const caption = computed(() => {
  try {
    const path = props.reader.file(props.fileId).path
    if (props.hideLabel) return props.label
    return path.split('/').pop() || props.label
  } catch { return props.label }
})
function inferKindFromPath(fileId: string): 'image' | 'audio' | 'video' | null {
  try {
    const ext = props.reader.file(fileId).path.split('.').pop()?.toLowerCase() || ''
    if (['png', 'jpg', 'jpeg', 'webp', 'gif', 'avif'].includes(ext)) return 'image'
    if (['mp4', 'webm', 'mov'].includes(ext)) return 'video'
    if (['mp3', 'wav', 'flac', 'm4a', 'aac'].includes(ext)) return 'audio'
  } catch { /* Keep an explicit file entry. */ }
  return null
}
async function inspect() {
  kind.value = null; error.value = ''
  const inferred = inferKindFromPath(props.fileId)
  if (inferred) {
    kind.value = inferred
    return
  }
  // Auxiliary and unknown formats remain explicit file entries; never probe every file.
  kind.value = 'file'
}
watch(() => [props.reader, props.fileId], inspect, { immediate: true })
</script>
<template>
  <div class="drama-file" :class="{ tile: thumbnail, output: downloadable, movie: kind === 'video', document: kind === 'file' }">
    <p v-if="!hideLabel && !thumbnail" class="muted">{{ label }}</p>
    <div v-if="thumbnail && kind" class="review-frame">
      <ProjectMedia :reader="reader" :file-id="fileId" :kind="kind" :label="caption" :thumbnail="kind === 'image' || kind === 'video'" contain :edge="640" :gallery="kind === 'image' ? gallery : undefined" />
    </div>
    <ProjectMedia v-else-if="kind" :reader="reader" :file-id="fileId" :kind="kind" :label="label" :gallery="kind === 'image' ? gallery : undefined" />
    <p v-else-if="error" role="alert">{{ error }} <button class="btn" @click="inspect">重试</button></p>
    <p v-else role="status">正在读取文件信息…</p>
    <div v-if="thumbnail && kind && !(downloadable && kind === 'file')" class="file-row">
      <p v-if="!hideLabel" class="tile-caption" :title="caption">{{ caption }}</p>
      <button v-if="downloadable && kind !== 'file'" type="button" class="original" data-testid="download-media"
        :aria-label="'下载原件 · ' + caption" :disabled="downloading" @click="downloadOriginal(reader, fileId)">
        {{ downloading ? '正在取回…' : '下载原件' }}
      </button>
    </div>
    <p v-if="downloadProblem" role="alert">{{ downloadProblem }}</p>
  </div>
</template>
<style scoped>
.drama-file { min-width: 0; }
.muted { color: var(--muted); margin-bottom: 8px; }
.tile { display: grid; gap: 6px; min-width: 0; min-height: 0; }
.review-frame :deep(.image-open) { grid-template: minmax(0,1fr) / minmax(0,1fr); }
.review-frame { width: 100%; grid-template: minmax(0,1fr) / minmax(0,1fr); aspect-ratio: 4 / 3; min-height: 0; overflow: hidden; display: grid; place-items: center; background: var(--subtle); border: 1px solid var(--line); border-radius: 8px; }
.review-frame :deep(.project-media),
.review-frame :deep(.media-state),
.review-frame :deep(.thumb-frame) { width: 100%; height: 100%; min-height: 0; max-height: 100%; }
.review-frame :deep(.project-media.video .media-state),
.review-frame :deep(.project-media.file .media-state),
.review-frame :deep(.project-media.image .media-state) { min-height: 0; height: 100%; aspect-ratio: auto; padding: 8px; }
.review-frame :deep(img),
.review-frame :deep(video) { width: 100%; height: 100%; max-height: 100%; object-fit: contain; object-position: center; }
.output.movie .review-frame :deep(.image-open) { grid-template: minmax(0,1fr) / minmax(0,1fr); }
.review-frame { width: 100%; grid-template: minmax(0,1fr) / minmax(0,1fr); aspect-ratio: 16 / 9; background: #101112; }
.output.movie :deep(.video-open) { padding: 0; color: white; background: #101112; }
.output.movie :deep(.video-open-badge) { position: absolute; left: 12px; bottom: 12px; padding: 6px 10px; background: #000a; color: white; border-radius: 6px; }
.output.document .review-frame :deep(.image-open) { grid-template: minmax(0,1fr) / minmax(0,1fr); }
.review-frame { width: 100%; grid-template: minmax(0,1fr) / minmax(0,1fr); aspect-ratio: auto; }
.output.document :deep(.project-media.file .media-state) { min-height: 56px; height: auto; justify-content: space-between; padding: 10px 14px; }
.output.document :deep(.project-media.file .media-state span) { min-width: 0; flex: 1; }
.file-row { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 0 8px; min-width: 0; }
.original { padding: 5px 0; color: var(--accent); cursor: pointer; font: inherit; font-size: 13px; background: none; border: 0; }
.original:hover { text-decoration: underline; }
.original:disabled { color: var(--muted); cursor: wait; }
.tile-caption { margin: 0; font-size: 12px; line-height: 1.4; color: var(--muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
</style>
