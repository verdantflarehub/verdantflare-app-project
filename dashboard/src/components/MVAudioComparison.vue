<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef } from 'vue'
import { accessStatus } from '../platform/client'
import { ProjectReader, readerError, type SourceWork } from '../platform/project-reader'
import type { MVAudioChange } from '../platform/project-edit'
import { selectedAudio, workbench } from '../platform/workbench'
import { useHost } from '../platform/host'

const props = defineProps<{
  source: SourceWork
  disabled: boolean
  shots: string[]
  editCount: number
}>()
const emit = defineEmits<{ confirm: [change: MVAudioChange]; cancel: []; denied: [] }>()
const loading = ref(true), error = ref(''), unchanged = ref(false)
const players = shallowRef<HTMLAudioElement[]>([])
const readers = [new ProjectReader(props.source.project_id, props.source.revision_id), new ProjectReader(props.source.project_id)]
const tracks = ref<{ path: string; url: string; duration: number; beat?: number }[]>([])
const change = shallowRef<MVAudioChange>()
const usable = computed(() => tracks.value.length === 2 && tracks.value.every(t => Number.isFinite(t.duration) && t.duration > 0))
let closed = false
function close() {
  if (closed) return
  closed = true
  players.value.forEach(p => { p.pause(); p.removeAttribute('src'); p.load() })
  readers.forEach(reader => reader.dispose())
  tracks.value = []
  change.value = undefined
}
function cancel() { close(); emit('cancel') }
const unsubscribe = useHost().appSDK.lifecycle.subscribe(event => {
  if (event === 'hidden' || event === 'dispose') cancel()
})
onBeforeUnmount(() => { unsubscribe(); close() })

async function load() {
  try {
    await Promise.all(readers.map(r => r.load()))
    if (closed) return
    const files = readers.map(r => {
      const project = r.project!
      const file = selectedAudio(project, workbench(project)[props.source.object])
      if (!file) throw Error('原曲没有可核对的选用音频。')
      return file
    })
    const to = readers[1].project!.revision_id
    const a = files[0].content_ref, b = files[1].content_ref
    if (to === props.source.revision_id || (a.store_id === b.store_id && a.artifact_id === b.artifact_id && a.version_id === b.version_id)) {
      unchanged.value = true
      return
    }
    const urls = await Promise.all(readers.map((r, i) => r.media(files[i].file_id, 'audio')))
    if (closed) return
    tracks.value = files.map((f, i) => ({ path: f.path, url: urls[i], duration: 0 }))
    change.value = { project_id: props.source.project_id, object: props.source.object, from_revision_id: props.source.revision_id, to_revision_id: to }
  } catch (cause) {
    if (closed) return
    close()
    if (accessStatus(cause)) emit('denied')
    else error.value = readerError(cause)
  } finally { loading.value = false }
}
void load()

function remember(el: unknown, i: number) {
  if (el) players.value[i] = el as HTMLAudioElement
}
function mark(i: number) {
  const player = players.value[i]
  if (!player || !usable.value) return
  player.pause()
  tracks.value[i].beat = player.currentTime
}
function failed() {
  if (closed) return
  close()
  error.value = '无法播放这两版音频，原音源不变。'
}
const beatDifference = computed(() => {
  const [a,b] = tracks.value
  if (a?.beat == null || b?.beat == null) return ''
  return '所标拍点' + delta(b.beat - a.beat, '晚', '早')
})
function delta(n: number, more: string, less: string) {
  return Math.abs(n) < 0.005 ? '相同' : (n > 0 ? more : less) + Math.abs(n).toFixed(2) + ' 秒'
}
function confirm() {
  if (closed || props.disabled || !usable.value || !change.value) return
  emit('confirm', change.value)
  cancel()
}
</script>

<template>
  <section class="compare-audio" aria-label="更换音源">
    <p v-if="loading" role="status">正在核对同一首歌的两版音源…</p>
    <p v-else-if="error" role="alert">{{ error }}</p>
    <p v-else-if="unchanged" role="status">原曲选用的音源没有变化。</p>
    <template v-else>
      <div class="tracks">
        <div v-for="(track, i) in tracks" :key="track.url">
          <strong>{{ i ? '歌曲新选用' : '本片正在使用' }}</strong>
          <p>{{ track.path }}</p>
          <audio :data-testid="'mix-' + i" :ref="el => remember(el, i)" controls preload="metadata" :aria-label="i ? '歌曲新选用' : '本片正在使用'"
            :src="track.url" @play="players[1 - i]?.pause()" @error="failed"
            @loadedmetadata="track.duration = ($event.currentTarget as HTMLAudioElement).duration" />
          <button type="button" class="btn" :data-testid="'beat-' + i" :disabled="!usable" @click="mark(i)">{{ track.beat == null ? '标记拍点' : '更新拍点 · ' + track.beat.toFixed(2) + ' 秒' }}</button>
        </div>
      </div>
      <p v-if="usable" role="status">新版时长{{ delta(tracks[1].duration - tracks[0].duration, '增加', '缩短') }}。{{ beatDifference || '可在两版的同一拍分别标记，核对偏移' }}。</p>
      <details v-if="shots.length"><summary>换源后需复核的镜头 · {{ shots.length }}</summary>
        <ol><li v-for="(name, i) in shots" :key="i">{{ name }}</li></ol>
      </details>
      <p>仅用于本片后续制作。{{ editCount ? '已有 ' + editCount + ' 版剪辑保留原音源。' : '' }}其他作品不变。混入新剪辑前需重新核对授权。</p>
    </template>
    <div class="actions">
      <button type="button" class="btn" data-testid="cancel-mix" @click="cancel">{{ unchanged || error ? '关闭' : '取消' }}</button>
      <button v-if="change" type="button" class="btn primary" :disabled="disabled || !usable" data-testid="confirm-mix" @click="confirm">仅替换本片音源</button>
    </div>
  </section>
</template>
<style scoped>
.compare-audio { display:grid; gap:12px; margin:12px 0; overflow-wrap:anywhere; }
.tracks { display:grid; gap:16px; grid-template-columns:repeat(auto-fit,minmax(min(260px,100%),1fr)); }
.tracks > div { min-width:0; }
audio { width:100%; display:block; margin:8px 0; }
p { margin:0; line-height:1.6; }
summary { cursor:pointer; }
ol { max-height:160px; overflow:auto; }
.actions { display:flex; gap:8px; flex-wrap:wrap; }
[role=alert] { color:var(--danger); }
</style>
