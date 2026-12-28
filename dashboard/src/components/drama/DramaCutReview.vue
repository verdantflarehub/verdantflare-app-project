<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { accessStatus } from '../../platform/client'
import { cutChapters, type SavedCut } from '../../platform/drama-cut-review'
import type { ProjectReader } from '../../platform/project-reader'

const props = defineProps<{reader: ProjectReader; cut: SavedCut}>()
const emit = defineEmits<{close: []; denied: []}>()
const dialog = ref<HTMLDialogElement>(), video = ref<HTMLVideoElement>()
const src = ref(''), text = ref(''), duration = ref(0), frame = ref(0)
const error = ref(''), notice = ref('')
let closed = false
const chapters = computed(() => {
  if (!text.value || !duration.value) return []
  try { return cutChapters(props.cut, text.value, duration.value) }
  catch { return [] }
})
function fail(media: boolean, reason?: unknown) {
  if (closed) return
  if (accessStatus(reason)) return emit('denied')
  if (media) error.value = '暂时无法播放这版候审片，请核对原件后重试。'
  else notice.value = '未能读取本版时间线，仍可播放候审片。'
}
function locate(at: number) {
  if (!video.value) return
  video.value.currentTime = at / 24
  frame.value = at
}
function follow() {
  if (video.value) frame.value = Math.floor(video.value.currentTime * 24 + 0.001)
}
onMounted(() => {
  dialog.value!.showModal()
  props.reader.media(props.cut.film, 'video').then(url => {
    if (!closed) src.value = url
  }).catch(e => fail(true, e))
  if (!props.cut.timeline) return fail(false)
  props.reader.document(props.cut.timeline).then(doc => {
    if (closed) return
    if (doc.text) text.value = doc.text
    else fail(false)
  }).catch(e => fail(false, e))
})
onBeforeUnmount(() => {
  closed = true
  video.value?.pause()
  dialog.value?.close()
})
</script>

<template>
  <dialog ref="dialog" aria-label="试剪回放" @cancel.prevent="emit('close')">
    <header><strong>{{cut.title}}</strong>
      <button type="button" class="btn" data-testid="cut-close" @click="emit('close')">关闭</button>
    </header>
    <p v-if="error" role="alert">{{error}}</p>
    <section v-else>
      <nav v-if="chapters.length" aria-label="原剪点">
        <button v-for="(part,i) in chapters" :key="part.at" :data-testid="'chapter-'+i"
          :aria-current="frame>=part.at && (frame<part.end || i===chapters.length-1) ? 'true':undefined"
          type="button" @click="locate(part.at)">
          <small>{{part.location}} · {{Number((part.at/24).toFixed(3))}} 秒</small>
          <strong>{{part.label}}</strong>
        </button>
      </nav>
      <video v-if="src" :src="src" ref="video" controls playsinline preload="metadata"
        data-testid="cut-film" :aria-label="cut.title" @error="fail(true)"
        @loadedmetadata="duration=video?.duration || 0" @seeked="follow" @timeupdate="follow" />
      <p v-else role="status">正在读取候审片…</p>
    </section>
    <p v-if="!error && (notice || (text && duration && !chapters.length))" role="status">
      {{notice || '本版时间线与候审片不符，暂不能按镜定位。'}}
    </p>
  </dialog>
</template>
<style scoped>
dialog{width:min(96vw,1680px);max-width:96vw;max-height:94vh;box-sizing:border-box;background:var(--shell-panel);color:var(--ink);border:1px solid var(--line);padding:18px;border-radius:14px;margin:auto}
dialog::backdrop{background:#000b}
header{display:flex;align-items:center;gap:12px;justify-content:space-between;margin-bottom:14px}
strong{overflow-wrap:anywhere}
section{display:flex;align-items:flex-start;gap:16px}
video{flex:1;min-width:0;width:100%;max-height:76vh;background:#111;border-radius:10px}
nav{width:clamp(196px,22%,300px);display:grid;gap:8px;max-height:76vh;overflow:auto}
nav button{padding:14px;background:transparent;color:inherit;text-align:left;display:grid;gap:6px;border:1px solid var(--line);border-radius:10px;cursor:pointer}
nav button[aria-current=true],nav button:hover{border-color:var(--accent);background:var(--subtle)}
small{color:var(--muted);overflow-wrap:anywhere}
@media(max-width:760px){dialog{padding:12px}section{flex-direction:column-reverse}nav{display:flex;width:100%;overflow:auto}nav button{min-width:165px}video{flex:auto;max-height:55vh}}
</style>
