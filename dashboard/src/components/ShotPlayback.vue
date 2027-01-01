<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { accessStatus } from '../platform/client'
import { readerError, type ProjectReader } from '../platform/project-reader'
import { resumePosition } from '../platform/audition'
import type { ReviewShots } from '../platform/workbench'

const props = defineProps<{
  reader: ProjectReader
  shots: ReviewShots
  file: string
  label: string
  standalone?: boolean
  quiet?: boolean
  originals?: ReviewShots['current'][]
}>()
const emit = defineEmits<{ ready:[file:string]; denied: []; preview: [id: string]; sequence: [playing: boolean] }>()
const player = ref<HTMLVideoElement>()
const source = ref(''), problem = ref(''), hint = ref('')
const index = ref(-1)
const chosen = computed(() => props.shots.current.file?.file_id)
const alternate = ref('')
const clips = computed(() => {
  if (props.originals) return props.originals.map(c=>({id:c.file?.file_id,name:'原分镜 '+c.key}))
  const { previous, current, next } = props.shots
  return [
    ...(previous ? [{ id: previous.file?.file_id, name: '前镜 ' + previous.key }] : []),
    { id: props.file, name: '本镜 ' + current.key },
    ...(next ? [{ id: next.file?.file_id, name: '后镜 ' + next.key }] : []),
  ]
})
const missing = computed(() => clips.value.filter(c => !c.id).map(c => c.name).join('、'))
const active = computed(() => clips.value[index.value])
let position = 0, resume = false, serial = 0
function remember() {
  const el = player.value
  if (!el?.readyState || active.value) return
  position = el.currentTime
  resume = !el.paused && !el.ended
}
function stop() {
  emit('ready','')
  ++serial
  player.value?.pause()
  source.value = hint.value = problem.value = ''
}
async function show(step: number) {
  stop()
  index.value = step
  emit('sequence', step >= 0)
  const id = active.value ? active.value.id : props.file
  const request = serial
  try {
    if (!id) throw Error()
    const url = await props.reader.media(id, 'video')
    if (request !== serial) return
    source.value = url
  } catch (error) {
    if (request !== serial) return
    resume = false
    problem.value = readerError(error)
    if (accessStatus(error)) emit('denied')
  }
}
function toggle() {
  if (!active.value) remember()
  resume = false
  void show(active.value ? -1 : 0)
}
function loaded(event: Event) {
  const el = player.value
  if (!el || el !== event.currentTarget || !Number.isFinite(el.duration) || el.duration <= 0) return
  if (!active.value) {
    emit('ready',props.file)
    if (position >= el.duration) {
      hint.value = '此条较短，已停在片尾。'
      resume = false
    }
    el.currentTime = resumePosition(position, el.duration)
  }
  const request = serial
  if (active.value || resume) el.play().catch(() => {
    if (request === serial) hint.value = '请点播放继续。'
  })
}
function advance(event: Event) {
  if (player.value !== event.currentTarget || !active.value) return
  void show(index.value + 1 === clips.value.length ? -1 : index.value + 1)
}
// A neighbouring selection can change without changing our project revision.
watch(() => clips.value.map(c => c.id).join('|'), () => {
  if (index.value >= 0) void show(-1)
})
watch(() => props.file, id => {
  remember()
  if (id !== chosen.value) alternate.value = id
  void show(-1)
}, { immediate: true })
onBeforeUnmount(() => {
  stop()
  emit('sequence', false)
})
</script>
<template>
  <section class="playback" data-testid="shot-playback" aria-label="镜头审片">
    <div class="controls">
      <strong v-if="active">{{ active.name }}</strong>
      <slot v-else><strong>{{ label }}</strong></slot>
      <button v-if="!originals && !active && chosen && alternate && alternate !== chosen" class="btn" type="button"
        data-testid="switch-take" @click="emit('preview', file === chosen ? alternate : chosen)">
        {{ file === chosen ? '同位置看对照条' : '同位置看已选条' }}
      </button>
      <template v-if="!standalone && clips.length > 1">
        <small v-if="missing && !quiet">{{ missing }} 缺少选用原片，暂不能连播。</small>
        <button v-else-if="!missing" class="btn" type="button" data-testid="play-neighbours" @click="toggle">
          {{ originals ? (active ? '返回合拍版' : '连播原分镜') : active ? '返回本镜' : '连播相邻镜头' }}
        </button>
      </template>
    </div>
    <p v-if="problem" role="alert">{{ problem }} <button type="button" class="btn" @click="show(index)">重试</button></p>
    <video v-else-if="source" data-testid="playback-video" :key="serial" ref="player" controls playsinline preload="metadata"
      :src="source" :aria-label="active?.name || label" @loadedmetadata="loaded" @ended="advance"
      @error="($event.currentTarget === player) && (emit('ready',''), problem = '无法播放此条，请检查视频格式。')" />
    <p v-else role="status">正在读取视频…</p>
    <small v-if="hint" role="status">{{ hint }}</small>
  </section>
</template>
<style scoped>
.playback { display: grid; gap: 10px; min-width: 0 }
.controls { display: flex; align-items: center; flex-wrap: wrap; gap: 8px }
strong { margin-right: auto; overflow-wrap: anywhere }
video { width: 100%; max-height: 65vh; background: #111; border-radius: 12px }
</style>
