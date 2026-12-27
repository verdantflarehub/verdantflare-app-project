<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import ProjectMedia from './ProjectMedia.vue'
import { mediaKind } from '../platform/workbench'
import { ProjectReader, readerError } from '../platform/project-reader'
import { musicSourceEntry, musicVersionKinds, musicReview, type MusicSource } from '../platform/music-production'
import { useHost } from '../platform/host'
const props = defineProps<{ source: MusicSource }>()
const { appSDK } = useHost(), reader = shallowRef<ProjectReader>(), busy = ref(false), error = ref('')
let epoch = 0, alive = true, hidden = false
const entry = computed(() => reader.value?.content?.music && musicSourceEntry(reader.value.content.music, props.source))
const version = computed(() => entry.value?.production?.versions.find(v => v.key === props.source.version_key))
const files = computed(() => {
  if (!reader.value || !entry.value || version.value?.review.state === 'rejected') return []
  const refs = version.value?.file_refs ?? (props.source.file_id ? [{ file_id: props.source.file_id, purpose: 'legacy' }] : [])
  return refs.map(ref => {
    const file = reader.value!.file(ref.file_id)
    const playable = props.source.kind === 'model' ? ref.purpose === 'sample' : ref.purpose === 'output' || ref.purpose === 'legacy'
    return { file, audio: playable && mediaKind(file.path) === 'audio' }
  })
})
function denied() { clear(); error.value = '来源不可访问，请核对读取权限。' }
function clear() { epoch++; reader.value?.dispose(); reader.value = undefined; busy.value = false }
async function load() {
  clear(); error.value = ''; if (!alive || hidden) return
  const token = epoch, next = new ProjectReader(props.source.project_id, props.source.revision_id); busy.value = true
  try {
    await next.load()
    if (next.project?.manifest.category !== 'music') throw Error('来源不是音乐项目。')
    if (!alive || token !== epoch) { next.dispose(); return }
    const row = musicSourceEntry(next.content?.music, props.source)
    const fixed = row.production?.versions.find(v => v.key === props.source.version_key)
    if (fixed) fixed.file_refs.forEach(ref => next.file(ref.file_id))
    else next.file(props.source.file_id!)
    reader.value = next
  } catch (cause) { next.dispose(); if (alive && token === epoch) error.value = readerError(cause) }
  finally { if (alive && token === epoch) busy.value = false }
}
watch(() => props.source, () => void load(), { immediate: true })
const stop = appSDK.lifecycle.subscribe(event => {
  if (event === 'hidden') { hidden = true; clear() }
  if (event === 'active') { hidden = false; void load() }
  if (event === 'dispose') { alive = false; clear() }
})
onBeforeUnmount(() => { alive = false; clear(); stop() })
</script>
<template>
  <article class="music-source">
    <p v-if="busy" role="status">正在读取固定来源…</p>
    <div v-else-if="error" role="alert">{{ error }} <button class="btn" @click="load">重试</button></div>
    <template v-else-if="reader?.project && entry">
      <strong>{{ entry.title }}</strong><p class="muted">{{ reader.project.manifest.name }} · {{ source.kind === 'recording' ? '干声录音' : source.kind === 'model' ? '人声模型' : '歌曲' }}</p>
      <p v-if="version">{{ version.label }} · {{ musicVersionKinds[version.kind] }} · {{ musicReview(version.review) }}</p>
      <p v-else class="muted">历史文件，未登记制作版本与审核。{{ source.kind === 'song' ? '不能据此确认母带或已批准音乐。' : '' }}</p>
      <p v-if="version?.review.state === 'rejected'" class="muted">此版本已归档，不作为当前试听。</p>
      <template v-else>
        <p v-if="source.kind === 'model' && !files.some(item => item.audio)" class="muted">此模型未登记可试听的样例。</p>
        <div v-for="{ file, audio } in files" :key="file.file_id">
          <p v-if="audio">{{ file.path }}</p>
          <ProjectMedia :reader="reader" :file-id="file.file_id" :label="file.path" :kind="audio ? 'audio' : 'file'" @denied="denied" />
        </div>
      </template>
      <details>
        <summary>查看来源编号</summary>
        <p>来源项目　{{ source.project_id }}</p>
        <p>固定修订　{{ source.revision_id }}</p>
        <p>来源对象　{{ source.item_key }}</p>
      </details>
    </template>
  </article>
</template>
<style scoped>
.music-source { padding:16px 0; border-top:1px solid var(--line); display:grid; gap:8px; overflow-wrap:anywhere; }.muted,details { color:var(--muted); }details { font-size:12px; }summary { cursor:pointer; }.btn { justify-self:start; }[role=alert] { color:var(--danger); }
</style>
