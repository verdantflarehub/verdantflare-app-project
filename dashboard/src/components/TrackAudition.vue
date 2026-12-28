<script setup lang="ts">
import { computed, inject, onBeforeUnmount, ref, watch } from 'vue'
import { accessStatus } from '../platform/client'
import { readerError, type ProjectReader } from '../platform/project-reader'
import { auditionRange, resumePosition } from '../platform/audition'
import type { MusicRange, PlayingRange } from '../platform/music-range'

const props = defineProps<{
  reader: ProjectReader
  file: string
  chosen?: string
  track?: string
  otherTrack?: { key: string; name: string }
  initial?: MusicRange
  label: (id: string) => string
}>()
const emit = defineEmits<{ denied: []; preview: [id: string] }>()
const audio = ref<HTMLAudioElement>()
const source = ref(''),
  problem = ref(''),
  hint = ref('')
const alternate = ref('')
const lengths = ref(new Map<string, number>())
const duration = computed(() => lengths.value.get(props.file) || 0)
const comparison = computed(() =>
  props.chosen && alternate.value
    ? lengths.value.get(props.file === props.chosen ? alternate.value : props.chosen)
    : undefined,
)
const start = ref(props.initial?.start ?? 0),
  end = ref(props.initial?.end ?? 0),
  looping = ref(false)
const range = computed(() => auditionRange(duration.value, comparison.value, start.value, end.value))
const decoded = ref('')
const selection = computed<PlayingRange | undefined>(() =>
  !props.otherTrack && decoded.value === props.file && source.value && !problem.value && duration.value > 0
    ? { start: start.value, end: end.value, file: props.file, duration: duration.value }
    : undefined,
)
defineExpose({ selection })
// The project browser owns these seconds. A new session or another fixed file starts fresh.
const positions = inject<Map<string, number> | undefined>('auditionPositions', undefined)
const bookmark = computed(() => {
  const project = props.reader.project
  if (props.otherTrack || !project || !props.track || !props.chosen || props.file !== props.chosen) return
  const file = project.manifest.files.find(item => item.file_id === props.chosen)
  if (!file) return
  const ref = file.content_ref
  return JSON.stringify([project.project_id, props.track, file.file_id, ref.store_id, ref.artifact_id, ref.version_id])
})
function remember(el: HTMLAudioElement) {
  const key = bookmark.value
  if (!positions || !key || decoded.value !== props.file || el !== audio.value || problem.value) return
  positions.delete(key)
  if (!el.ended && Number.isFinite(el.currentTime) && el.currentTime > 0) positions.set(key, el.currentTime)
  if (positions.size > 80) positions.delete(positions.keys().next().value!)
}
let position = (bookmark.value && positions?.get(bookmark.value)) || 0,
  playing = false
watch(
  [() => props.reader, () => props.file, () => props.otherTrack?.key],
  async ([reader, id, other], previous, cleanup) => {
    let active = true
    cleanup(() => {
      active = false
    })
    const el = audio.value
    // Only A/B takes of the same song share time and playback state.
    if (el && el.readyState && !previous?.[2]) {
      position = el.currentTime
      playing = !el.paused && !el.ended
    }
    el?.pause()
    if (other) {
      playing = looping.value = false
    } else if (id !== props.chosen) alternate.value = id
    decoded.value = hint.value = problem.value = source.value = ''
    try {
      const url = await reader.media(id, 'audio')
      if (active) source.value = url
    } catch (e) {
      if (!active) return
      playing = false
      if (accessStatus(e)) emit('denied')
      problem.value = readerError(e)
    }
  },
  { immediate: true },
)
function loaded(event: Event) {
  const el = event.currentTarget as HTMLAudioElement
  if (el !== audio.value || !Number.isFinite(el.duration) || el.duration <= 0) return
  if (props.otherTrack) return
  decoded.value = props.file
  lengths.value.set(props.file, el.duration)
  if (!end.value) end.value = el.duration
  if (looping.value && !range.value.valid) {
    looping.value = false
    playing = false
    hint.value = '选段超出这一版，已暂停循环。'
  } else if (position >= el.duration) hint.value = '此版较短，已定位到末尾。'
  el.currentTime = resumePosition(
    position,
    el.duration,
    looping.value ? { start: start.value, stop: range.value.stop } : undefined,
  )
  if (playing) play(el)
}
function play(el: HTMLAudioElement) {
  el.play().catch(() => {
    if (el === audio.value) hint.value = '请点播放继续试听。'
  })
}
onBeforeUnmount(() => audio.value?.pause())
function repeat(event: Event) {
  const el = event.currentTarget as HTMLAudioElement
  if (props.otherTrack || el !== audio.value || el.seeking) return
  remember(el)
  if (!looping.value || !range.value.valid) return
  const ended = el.ended
  if (ended || el.currentTime >= range.value.stop || el.currentTime < start.value) {
    el.currentTime = start.value
    if (ended) play(el)
  }
}
function toggleLoop() {
  looping.value = !looping.value
  if (looping.value && audio.value) {
    audio.value.currentTime = start.value
    play(audio.value)
  }
}
</script>
<template>
  <section class="listen" aria-label="段落试听" data-testid="track-audition">
    <strong v-if="otherTrack">对比试听 · {{ otherTrack.name }}</strong>
    <strong v-else>{{ file === chosen ? '正在试听已选版' : '正在试听' }} · {{ label(file) }}</strong>
    <div v-if="!otherTrack && chosen && alternate && alternate !== chosen" class="switch">
      <button class="btn" type="button" :aria-pressed="file === chosen" @click="emit('preview', chosen)">
        A · 已选版
      </button>
      <button
        class="btn"
        type="button"
        :aria-pressed="file === alternate"
        @click="emit('preview', alternate)"
      >
        B · 试听版
      </button>
    </div>
    <p v-if="problem" role="alert">{{ problem }}</p>
    <span v-else-if="!source">正在读取音频…</span>
    <template v-else>
      <audio
        :key="JSON.stringify([otherTrack?.key, file])"
        ref="audio"
        data-testid="track-audio"
        :src="source"
        controls
        preload="metadata"
        :aria-label="otherTrack?.name || label(file)"
        @loadedmetadata="loaded"
        @seeked="repeat"
        @timeupdate="repeat"
        @ended="repeat"
        @error="problem = '无法播放此版本，请检查原件。'"
      ></audio>
      <div v-if="!otherTrack && duration" class="switch">
        <label
          >从
          <input
            v-model.number="start"
            data-testid="track-start"
            aria-label="循环起点"
            type="number"
            min="0"
            :max="duration"
            step="0.01"
            @input="looping = false"
          />
          秒</label
        >
        <label
          >到
          <input
            v-model.number="end"
            aria-label="循环终点"
            type="number"
            min="0"
            :max="duration"
            step="0.01"
            @input="looping = false"
          />
          秒</label
        >
        <button
          type="button"
          class="btn"
          :disabled="!range.valid"
          :aria-pressed="looping"
          @click="toggleLoop"
        >
          {{ looping ? '结束循环' : '循环试听' }}
        </button>
      </div>
      <small v-if="!otherTrack && comparison && comparison !== duration"
        >共同试听范围 0 – {{ +range.limit.toFixed(3) }} 秒，按原速播放。</small
      >
      <small v-if="!otherTrack && duration && !range.valid">请在可听范围内设置起点，终点须晚于起点。</small>
      <small v-else-if="!otherTrack && duration && end > range.stop"
        >本次循环至 {{ +range.stop.toFixed(3) }} 秒，保留原选段。</small
      >
      <small v-if="hint" role="status">{{ hint }}</small>
    </template>
  </section>
</template>
<style scoped>
.listen {
  display: grid;
  gap: 12px;
  grid-template-columns: minmax(0, 1fr);
}
audio {
  min-width: 0;
  max-width: 100%;
  width: 100%;
}
.switch {
  display: flex;
  gap: 8px;
  align-items: center;
  flex-wrap: wrap;
}
input {
  width: 6.5em;
  max-width: 100%;
}
button[aria-pressed='true'] {
  border-color: var(--accent);
  color: var(--accent);
}
</style>
