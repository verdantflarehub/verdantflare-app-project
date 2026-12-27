<script setup lang="ts">
import { onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { fixedReplayAudio } from '../../platform/creative-cut'
import { useHost } from '../../platform/host'
import { ProjectReader, readerError, type CreativeMusicSource, type ProjectOpen } from '../../platform/project-reader'
import { mediaKind } from '../../platform/workbench'
import ProjectMedia from '../ProjectMedia.vue'

const props = defineProps<{
  owner: ProjectOpen
  source: Extract<CreativeMusicSource, { kind: 'project_file' }>
}>()
const active = ref(true)
const retry = ref(0)
const error = ref('')
const ready = shallowRef<{ reader: ProjectReader; path: string }>()
const stop = useHost().appSDK.lifecycle.subscribe(event => {
  if (event === 'hidden' || event === 'dispose') active.value = false
  if (event === 'active') active.value = true
})
onBeforeUnmount(stop)

watch([() => props.owner, () => props.source, active, retry], async ([owner, source], _, cleanup) => {
  ready.value = undefined
  error.value = ''
  if (!active.value) return
  const reader = new ProjectReader(source.project_id, source.revision_id)
  let cancelled = false
  cleanup(() => { cancelled = true; reader.dispose() })
  try {
    await reader.load()
    if (cancelled) return
    const file = reader.file(fixedReplayAudio(owner, source, reader.project!))
    if (mediaKind(file.path) !== 'audio') throw Error('固定文件不是可试听的音频。')
    ready.value = { reader, path: file.path }
  } catch (cause) {
    if (!cancelled) error.value = readerError(cause)
  }
}, { immediate: true, flush: 'sync' })

function denied() {
  ready.value?.reader.dispose()
  ready.value = undefined
  error.value = '来源不可访问，请核对读取权限。'
}
</script>

<template>
  <div v-if="active" class="material-audio">
    <strong>任务书音源</strong>
    <div v-if="error" role="alert">{{ error }} <button type="button" class="btn" @click="retry++">重试</button></div>
    <template v-else-if="ready">
      <p>{{ source.project_id === owner.project_id ? '本片导入' : '音乐项目 · ' + ready.reader.project!.manifest.name }} · {{ ready.path }}</p>
      <ProjectMedia :reader="ready.reader" :file-id="source.file_id" :label="ready.path" kind="audio" @denied="denied" />
      <details><summary>查看固定版本</summary>项目　{{ source.project_id }}<br>修订　{{ source.revision_id }}<br>文件版本　{{ source.content_ref.version_id }}</details>
    </template>
    <span v-else role="status">正在核对音源…</span>
  </div>
</template>

<style scoped>
.material-audio { display: grid; gap: 8px; overflow-wrap: anywhere; margin-block: 12px; }
details { color: var(--muted); font-size: 12px; }
summary { cursor: pointer; }
[role=alert] { color: var(--danger); }
</style>
