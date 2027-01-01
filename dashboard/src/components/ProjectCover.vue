<script setup lang="ts">
import { onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { ProjectReader, type ProjectItem } from '../platform/project-reader'
import { accessStatus } from '../platform/client'
import ProjectMedia from './ProjectMedia.vue'
import { useVisible } from '../platform/visible'
import { defaultCoverPosition, type CoverPosition } from '../platform/cover-position'
import { cardMovie, dramaPoster, dramaProgress, type CardMovie, type RecentTask } from '../platform/drama-card'
const status=ref(''), fill=ref(false)
const emit = defineEmits<{
  access: [item: ProjectItem, rights: Pick<ProjectItem, 'can_write' | 'can_delete'> | 401 | 403]
}>()
const props = defineProps<{ project: ProjectItem; recent?: RecentTask }>()
const movie = ref<CardMovie>()
const root = ref<HTMLElement | null>(null), visible = useVisible(root)
const reader = shallowRef<ProjectReader | null>(null), fileID = ref<string | null>(null)
const position = ref<CoverPosition>(defaultCoverPosition())
let generation = 0
watch(() => [props.project.project_id, props.project.head_revision_id], () => {
  generation++; reader.value?.dispose(); reader.value = null; fileID.value = null
  status.value=''; fill.value=false; movie.value=undefined
})
watch(() => [visible.value, props.project.project_id, props.project.head_revision_id], async () => {
  if (!visible.value || reader.value) return
  const current = ++generation, next = new ProjectReader(props.project.project_id, props.project.head_revision_id)
  reader.value = next
  try {
    await next.load()
    if (current !== generation) return
    emit('access', props.project, next.project!)
    if (props.project.category==='ai_short_drama') {
      const project=next.project!
      if (project.manifest.category!==props.project.category || (project.head_revision_id && project.head_revision_id!==project.revision_id)) {
        status.value='项目已更新，请刷新'
        return
      }
      const poster=dramaPoster(next.content,project.manifest.files)
      fileID.value=poster.file

      status.value=dramaProgress(next.content?.ai_short_drama,project.manifest.files)
      try { movie.value = cardMovie(next.content?.ai_short_drama, project, props.recent) }
      catch { /* Keep the cover and progress readable if workbench data is incomplete. */ }
    } else fileID.value = dramaPoster(next.content,next.project!.manifest.files).file
    fill.value=!!next.content?.cover_file_id && !!next.content.cover_position
    position.value = next.content?.cover_position || defaultCoverPosition()
  } catch (cause) { if (current === generation) {
      const denied = accessStatus(cause)
      if (denied && !next.project) emit('access', props.project, denied)
      next.dispose(); reader.value = null
      if (props.project.category==='ai_short_drama') status.value='进度暂不可用'
    } }
})
onBeforeUnmount(() => { generation++; reader.value?.dispose() })
</script>

<template>
  <div ref="root" class="project-cover">
    <ProjectMedia v-if="reader && fileID" :reader="reader" :file-id="fileID" kind="image"
      :label="project.name" thumbnail :edge="640" :contain="!fill" cover-preview
      :object-position="fill ? position : undefined" />
    <strong v-else aria-hidden="true">{{ project.name }}</strong>
  </div>
  <slot :movie="movie" :status="status">
    <small v-if="status">{{status}}</small>
  </slot>
</template>

<style scoped>
.project-cover {
  position:relative;
  aspect-ratio:16/10;
  display:grid;
  grid-template:minmax(0,1fr)/minmax(0,1fr);
  place-items:center;
  overflow:hidden;
  container-type:inline-size;
  background:linear-gradient(135deg, color-mix(in srgb, var(--accent) 12%, var(--subtle)), var(--subtle));
}
.project-cover > strong {
  padding-inline:9%;
  font-size:clamp(18px, 7cqw, 38px);
  font-weight:600;
  line-height:1.4;
  text-align:center;
  text-wrap:balance;
  overflow-wrap:anywhere;
  display:-webkit-box;
  -webkit-box-orient:vertical;
  -webkit-line-clamp:3;
  overflow:hidden;
}
.project-cover > :deep(.project-media) {
  width:100%;height:100%;aspect-ratio:16/10;min-height:0;
  border:0;border-radius:0;
}
</style>
