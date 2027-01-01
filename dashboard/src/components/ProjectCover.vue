<script setup lang="ts">
import { onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { ProjectReader, type ProjectItem } from '../platform/project-reader'
import { accessStatus } from '../platform/client'
import ProjectMedia from './ProjectMedia.vue'
import { useVisible } from '../platform/visible'
import { defaultCoverPosition, type CoverPosition } from '../platform/cover-position'
import { cardMovie, dramaPoster, dramaProgress, type CardMovie, type RecentTask } from '../platform/drama-card'
import DramaIcon from './drama/DramaIcon.vue'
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
    <ProjectMedia
      v-if="reader && fileID"
      :reader="reader"
      :file-id="fileID"
      kind="image"
      :label="project.name"
      thumbnail
      :edge="640"
      :contain="!fill"
      :object-position="fill ? position : undefined"
    />
    <DramaIcon v-else-if="project.category==='ai_short_drama'" kind="film" class="placeholder"/>
    <span v-else aria-hidden="true">{{
      project.category === "music"
        ? "♫"
        : project.category === "video"
          ? "▷"
          : "◉"
    }}</span>

    <slot />
    <slot v-if="movie && $slots.movie" name="movie" :movie="movie" />
    <small v-else-if="status" class="cover-progress" data-testid="card-progress">{{status}}</small>
  </div>
</template>

<style scoped>
.project-cover .placeholder { width:38px; height:38px; color:var(--muted) }
.cover-progress {
  position:absolute; z-index:1; left:10px; background:rgba(12,16,22,.82); color:#fafafa;
  padding:5px 9px; font-size:12px; line-height:1.4; border-radius:6px;
  max-width:calc(100% - 20px); white-space:nowrap; text-overflow:ellipsis; overflow:hidden;
  font-variant-numeric:tabular-nums; pointer-events:none;
}
.cover-progress {bottom:10px}
:slotted(.play-card) {
  position:absolute; bottom:10px; left:10px; z-index:1; max-width:calc(100% - 20px);
  background:rgba(12,16,22,.86); color:white; padding:8px 10px; border-radius:7px;
  font-size:13px; line-height:1.4; overflow:hidden; white-space:nowrap; text-overflow:ellipsis;
}
:slotted(.play-card:hover), :slotted(.play-card:focus-visible) { text-decoration:underline; background:#0c1016 }

.project-cover {
  position:relative;
  aspect-ratio: 16 / 10;
  display: grid;
  place-items: center;
  background: var(--subtle);
  border-bottom: 1px solid var(--line);
}
.project-cover > span {
  font-size: 56px;
  line-height: 1;
  color: var(--accent);
}
.project-cover > :deep(.project-media) {
  width:100%;height:100%;aspect-ratio:16/10;min-height:0;
  border-radius: 0;
}
.project-cover :deep(.image-open) {grid-template:minmax(0,1fr)/minmax(0,1fr)}
.project-cover :deep(.image-open img) {height:100%;max-height:100%;width:100%;min-height:0}
</style>
