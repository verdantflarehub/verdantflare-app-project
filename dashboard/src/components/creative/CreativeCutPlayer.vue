<script setup lang="ts">
import { computed, onMounted, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { accessStatus } from '../../platform/client'
import { useHost } from '../../platform/host'
import {
  ProjectReader,
  readerError,
  isProjectID,
  type SourceWork,
  type CreativeMusicSource,
} from '../../platform/project-reader'
import { selectedAudio, workbench, importedTrack } from '../../platform/workbench'
import { takeTitles } from '../../platform/shot-order'
import { createCreativeSaver } from '../../platform/creative-save'
import {
  checkReplayMusic,
  fixedReplayAudio,
  cutDocument,
  cutSources,
  framesAt,
  rates,
  replayCut,
  secondsAt,
  validClip,
  type CutClip,
  type CutSource,
} from '../../platform/creative-cut'

const props = defineProps<{
  reader: ProjectReader
  file?: string
  editKey?: string
  label?: (file: string) => string
}>()
const emit = defineEmits<{ close: []; saved: [key: string]; denied: [] }>()
const { appSDK, dashboardHost } = useHost()
const project = props.reader.project!
const film = props.reader.content?.creative_video
const replay = !!props.editKey
const sources = cutSources(project, film)
const soundtrack = replay ? film?.edits.find((e) => e.key === props.editKey)?.music_source : null
const audio = ref<HTMLAudioElement>()
let musicReader: ProjectReader | undefined
let offsets: number[] = []
const dialog = ref<HTMLDialogElement>()
const video = ref<HTMLVideoElement>()
const clips = ref<CutClip[]>([])
const index = ref(0),
  fps = ref(rates[1]),
  current = computed(() => clips.value[index.value])
const chosen = computed(() =>
  sources.findIndex((s) => s.file === current.value?.file && s.take === current.value?.take),
)
const loaded = ref(false),
  saving = ref(false),
  waiting = ref(false),
  changed = ref(false)
const playback = ref(false),
  error = ref(''),
  position = ref(0)
const raw = shallowRef<Record<string, unknown>>()
const total = computed(() => clips.value.reduce((sum, c) => sum + c.end - c.start, 0))
const complete = computed(() => clips.value.length > 0 && clips.value.every(validClip))
const newSources = computed(() => new Set(clips.value.filter((c) => !c.take).map((c) => c.file)).size)
let writer: ReturnType<typeof createCreativeSaver> | undefined
let disposed = false,
  serial = 0,
  frame = 0
const titles = film && takeTitles(film)
function describe(s: CutSource) {
  if (s.take) return titles?.get(s.take) || '待核对素材'
  return props.label?.(s.file) || '原片 ' + (sources.findIndex((item) => item.file === s.file) + 1)
}
function fail(e: unknown) {
  if (disposed) return
  if (accessStatus(e)) emit('denied')
  error.value = readerError(e)
  stop()
}
function pauseMedia() {
  audio.value?.pause()
  cancelAnimationFrame(frame)
  video.value?.pause()
}
function stop() {
  playback.value = false
  pauseMedia()
  const el = audio.value
  if (el?.hasAttribute('src')) {
    el.removeAttribute('src')
    el.load()
  }
  musicReader?.dispose()
  musicReader = undefined
}
async function beginPlayback() {
  stop()
  playback.value = true
  error.value = ''
  const request = ++serial
  try {
    if (soundtrack) {
      const work = raw.value!.creative_video as { rights?: unknown }
      const fixed = await checkReplayMusic(project, soundtrack, work.rights)
      if (disposed || request !== serial || !playback.value) return
      const reader = (musicReader = new ProjectReader(fixed.project_id, fixed.revision_id))
      await reader.load()
      if (disposed || request !== serial || !playback.value) return
      const url = await reader.media(fixedReplayAudio(project, fixed, reader.project!), 'audio')
      if (disposed || request !== serial || !playback.value) return
      audio.value!.src = url
    }
    await show(0, true)
  } catch (e) {
    if (request === serial && playback.value) {
      fail(accessStatus(e) ? Error('无法读取这版配乐，请核对来源权限。仍可单看原片。') : e)
    }
  }
}
function musicError() {
  if (playback.value && audio.value?.hasAttribute('src')) fail(Error('此版配乐无法解码，请核对原件。'))
}
function timelineTime(seconds: number) {
  return offsets[index.value] + Math.max(0, seconds - secondsAt(current.value.start, fps.value))
}
function syncMusic() {
  const el = video.value,
    track = audio.value
  if (!playback.value || !loaded.value || !track?.hasAttribute('src') || !el || el.paused || el.seeking)
    return
  const time = timelineTime(el.currentTime)
  // A short soundtrack can finish just before or after the video clock reaches
  // its duration. Let it finish naturally and never restart it on later cuts.
  if (track.ended || time >= track.duration) return
  // A seek restarts audio decoding. Avoid repeated seeks for small clock differences.
  if (track.paused || (!track.seeking && Math.abs(track.currentTime - time) > 0.15)) track.currentTime = time
  if (track.currentTime >= offsets[index.value] && track.muted !== el.muted) track.muted = el.muted
  if (track.volume !== el.volume) track.volume = el.volume
  if (track.playbackRate !== el.playbackRate) track.playbackRate = el.playbackRate
  if (track.paused) {
    const request = serial
    track.play().catch((e) => {
      if (request === serial && playback.value && e.name !== 'AbortError') fail(Error('无法播放这版配乐。'))
    })
  }
}
function advance() {
  if (!playback.value || !loaded.value) return
  if (index.value + 1 < clips.value.length) void show(index.value + 1, true)
  else stop()
}
function tick() {
  const el = video.value
  if (!el || !loaded.value) return
  const c = current.value
  position.value = framesAt(el.currentTime, fps.value)
  if (!playback.value) return
  if (el.currentTime >= secondsAt(c.end, fps.value) - 0.001 || el.ended) advance()
  else {
    if (el.readyState >= 3 && !el.seeking) syncMusic()
    else audio.value?.pause()
    frame = requestAnimationFrame(tick)
  }
}
async function play() {
  const el = video.value!
  // While the audio clock warms up, keep the picture inside the first frame.
  const halfFrame = Math.min(0.02, secondsAt(0.5, fps.value))
  el.currentTime = secondsAt(current.value.start, fps.value) + (soundtrack && !index.value ? halfFrame : 0)
  const request = serial
  try {
    const track = audio.value
    const start = offsets[index.value]
    if (
      track &&
      track.hasAttribute('src') &&
      !track.ended &&
      (isNaN(track.duration) || start < track.duration)
    ) {
      // On a cut the decoder needs a short preroll after seeking. Keep it
      // inaudible until we reach the new segment's exact timeline offset.
      track.currentTime = Math.max(0, start - 0.12)
      track.muted = start > 0 || el.muted
      track.volume = el.volume
      track.playbackRate = el.playbackRate
      await track.play()
      // The first clock reading may stay frozen while the output device starts.
      // Keep the in-frame visible until the clock is actually moving.
      const began = performance.now()
      const warmed = Math.max(0, start - halfFrame)
      let previous = track.currentTime
      while (!track.paused && performance.now() - began < 500) {
        if (disposed || request !== serial || !playback.value) return
        if (
          start > 0 ? track.currentTime >= warmed : track.currentTime > previous && track.currentTime >= 0.04
        )
          break
        previous = track.currentTime
        await new Promise(requestAnimationFrame)
      }
      if (disposed || request !== serial || !playback.value) return
      if (track.currentTime < warmed) track.currentTime = start
      if (track.currentTime >= start) track.muted = el.muted
    }
    if (disposed || request !== serial || !playback.value) return
    await el.play()
    if (request === serial && playback.value) tick()
  } catch {
    if (request === serial && playback.value) fail(Error('无法连播，请检查原片和配乐格式。'))
  }
}
async function show(i: number, auto = false) {
  if (auto) pauseMedia()
  else stop()
  const request = ++serial
  index.value = i
  error.value = ''
  loaded.value = false
  position.value = 0
  const c = clips.value[i]
  try {
    const url = await props.reader.media(c.file, 'video')
    if (disposed || request !== serial) return
    const el = video.value!
    el.onloadedmetadata = () => {
      if (disposed || request !== serial) return
      c.frames = framesAt(el.duration, fps.value)
      if (!Number.isSafeInteger(c.frames) || c.frames <= 0) {
        fail(Error('无法读取原片时长。'))
        return
      }
      if (!replay && c.end === -1) c.end = c.frames
      if (replay && !validClip(c)) {
        fail(Error('片段超出原片范围，已停止连播。'))
        return
      }
      loaded.value = true
      if (auto && playback.value) void play()
      else if (validClip(c)) el.currentTime = secondsAt(c.start, fps.value)
    }
    el.onerror = () => {
      if (request === serial) fail(Error('无法播放该原片，请检查文件或访问权限。'))
    }
    el.src = url
    el.load()
  } catch (e) {
    if (request === serial) fail(e)
  }
}
function seek(side: 'start' | 'end') {
  const c = current.value
  if (loaded.value && validClip(c)) {
    stop()
    video.value!.currentTime = secondsAt(c[side], fps.value)
  }
}
function mark(side: 'start' | 'end') {
  stop()
  tick()
  current.value[side] = position.value
  changed.value = true
}
function setRate(i: number) {
  stop()
  const c = current.value
  const prev = fps.value
  fps.value = rates[i]
  const convert = (n: number) => framesAt(secondsAt(n, prev), fps.value)
  c.start = convert(c.start)
  c.end = c.end === c.frames ? framesAt(video.value!.duration, fps.value) : convert(c.end)
  c.frames = framesAt(video.value!.duration, fps.value)
  tick()
  changed.value = true
}
function append() {
  changed.value = true
  add(current.value)
}
function add(s: CutSource) {
  clips.value.push({ file: s.file, take: s.take, start: 0, end: -1, frames: 0 })
  void show(clips.value.length - 1)
}
function replace(i: number) {
  const s = sources[i]
  clips.value[index.value] = { file: s.file, take: s.take, start: 0, end: -1, frames: 0 }
  changed.value = true
  void show(index.value)
}
function remove() {
  const i = index.value
  clips.value.splice(i, 1)
  changed.value = true
  void show(Math.min(i, clips.value.length - 1))
}
function leave() {
  if (saving.value || (!replay && changed.value && !waiting.value && !window.confirm('放弃未保存的剪点？')))
    return
  emit('close')
}
async function musicSource(): Promise<CreativeMusicSource | null> {
  if (raw.value || project.manifest.extensions?.['studio.production_format'] !== 'mv') return null
  const local = importedTrack(project)
  if (local)
    return {
      kind: 'project_file',
      project_id: project.project_id,
      revision_id: project.revision_id,
      file_id: local.file_id,
      content_ref: local.content_ref,
    }
  const song = project.manifest.extensions?.['studio.source_work'] as SourceWork | undefined
  if (!song) return null
  if (!isProjectID(song.project_id) || !isProjectID(song.revision_id) || !song.object)
    throw Error('无法核对来源歌曲。')
  const reader = new ProjectReader(song.project_id, song.revision_id)
  try {
    await reader.load()
    const p = reader.project!
    const file = selectedAudio(p, workbench(p)[song.object])
    if (!file || p.revision_id !== song.revision_id) throw Error('无法核对所选音频版本。')
    return {
      kind: 'project_file',
      project_id: p.project_id,
      revision_id: p.revision_id,
      file_id: file.file_id,
      content_ref: file.content_ref,
    }
  } finally {
    reader.dispose()
  }
}
async function save() {
  if (!writer || saving.value || disposed || replay) return
  stop()
  saving.value = true
  error.value = ''
  try {
    let key = ''
    if (waiting.value) await writer.resume(project)
    else {
      const music = await musicSource()
      if (disposed) return
      const { doc, edit } = cutDocument(project, raw.value, clips.value, fps.value, music)
      await writer.beginDocument(project, doc)
      key = edit.key
    }
    if (!disposed) emit('saved', key)
  } catch (e) {
    fail(e)
    try {
      waiting.value = !!writer.pending()
    } catch {
      writer = undefined
    }
  } finally {
    saving.value = false
  }
}
onMounted(async () => {
  dialog.value!.showModal()
  try {
    const doc = project.manifest.domain_documents.find((d) => d.document_type === 'project-content')
    if (doc) raw.value = JSON.parse((await props.reader.document(doc.file_id)).text)
    if (disposed) return
    if (props.editKey) {
      const history = replayCut(
        project,
        raw.value!.creative_video as Parameters<typeof replayCut>[1],
        props.editKey,
      )
      offsets = history.offsets
      clips.value = history.clips
      fps.value = history.fps
      await show(0)
    } else {
      writer = createCreativeSaver(appSDK, project.project_id, window.localStorage)
      waiting.value = !!writer.pending()
      const src = sources.find((s) => s.file === props.file)
      if (!src) throw Error('请先选用需要试剪的素材。')
      add(src)
    }
  } catch (e) {
    fail(e)
  }
})
watch(changed, (v) => {
  if (!replay) dashboardHost.setDirty(v)
})
const unsubscribe = appSDK.lifecycle.subscribe((event) => {
  if (event === 'hidden' || event === 'dispose') stop()
})
function onVisibility() {
  if (document.hidden) stop()
}
onMounted(() => document.addEventListener('visibilitychange', onVisibility))
onBeforeUnmount(() => {
  unsubscribe()
  document.removeEventListener('visibilitychange', onVisibility)
  disposed = true
  serial++
  stop()
  dialog.value?.close()
  if (!replay) dashboardHost.setDirty(false)
})
</script>

<template>
  <dialog ref="dialog" aria-label="原片试剪" @cancel.prevent="leave">
    <header>
      <strong>{{ replay ? '试剪回放' : '原片试剪' }}</strong
      ><button class="btn" :disabled="saving" @click="leave">关闭</button>
    </header>
    <p v-if="error" role="alert">{{ error }}</p>
    <audio v-if="soundtrack" ref="audio" preload="auto" @error="musicError" />
    <video
      ref="video"
      :controls="!playback"
      playsinline
      preload="auto"
      @timeupdate="!playback && tick()"
      @waiting="audio?.pause()"
      @pause="audio?.pause()"
      @ended="advance"
    />
    <template v-if="current">
      <div class="tools">
        <span v-if="replay"
          >{{ describe(current) }} · {{ Number((fps.num / fps.den).toFixed(3)) }} 帧/秒</span
        >
        <template v-else>
          <select
            aria-label="片段原片"
            :disabled="saving || playback || waiting"
            :value="chosen"
            @change="replace(Number(($event.target as HTMLSelectElement).value))"
          >
            <option v-for="(s, i) in sources" :key="s.take + s.file" :value="i">{{ describe(s) }}</option>
          </select>
          <select
            aria-label="剪辑帧率"
            :disabled="!loaded || clips.length > 1 || saving || playback || waiting"
            :value="rates.findIndex((r) => r.num === fps.num && r.den === fps.den)"
            @change="setRate(Number(($event.target as HTMLSelectElement).value))"
          >
            <option v-for="(r, i) in rates" :key="i" :value="i">
              {{ Number((r.num / r.den).toFixed(3)) }} 帧/秒
            </option>
          </select>
        </template>
        <span v-if="loaded">原片第 {{ position }} 帧 / {{ current.frames }}</span>
        <span v-if="loaded && replay">
          {{
            position >= current.start && position < current.end
              ? '试剪 ' + timelineTime(secondsAt(position, fps)).toFixed(2) + ' 秒'
              : '当前画面在剪点之外'
          }}
        </span>
      </div>
      <fieldset v-if="!replay" :disabled="!loaded || saving || waiting || playback" @input="changed = true">
        <button class="btn" @click="mark('start')">设为入点</button>
        <input
          aria-label="入点帧"
          @change="seek('start')"
          v-model.number="current.start"
          type="number"
          min="0"
          :max="current.frames - 1"
        />
        <button class="btn" @click="mark('end')">设为出点</button>
        <input
          aria-label="出点帧"
          @change="seek('end')"
          v-model.number="current.end"
          type="number"
          min="1"
          :max="current.frames"
        />
        <small>出点帧不计入片段</small>
      </fieldset>
      <p v-if="loaded && !validClip(current)" role="alert">出点须在入点之后，且不能超出原片。</p>
      <div class="strip">
        <button
          class="btn"
          v-for="(clip, i) in clips"
          :key="i"
          :disabled="saving || playback"
          :aria-pressed="i === index"
          @click="show(i)"
        >
          {{ i + 1 }} · {{ clip.end < 0 ? '读取中' : clip.start + ' – ' + clip.end + ' 帧' }}
        </button>
        <button
          v-if="!replay"
          class="btn"
          :disabled="!loaded || !complete || saving || waiting || playback"
          @click="append"
        >
          ＋ 片段
        </button>
        <button
          v-if="!replay && clips.length > 1"
          class="btn"
          :disabled="saving || waiting || playback"
          @click="remove"
        >
          移除此段
        </button>
      </div>
      <p v-if="!replay && newSources">
        保存时将 {{ newSources }} 份原片分别登记为新镜头并选用，已有镜头不变。
      </p>
      <p v-if="!replay && !film">保存后进入拍摄流程，新回片在拍摄页管理。</p>
      <footer>
        <span v-if="complete"
          >{{ clips.length }} 段 · 共 {{ total }} 帧{{ soundtrack ? ' · 连播含固定配乐' : '' }}</span
        >
        <button
          class="btn"
          :disabled="!playback && (!loaded || !complete || saving)"
          @click="playback ? stop() : beginPlayback()"
        >
          {{ playback ? '停止连播' : '连播试剪' }}
        </button>
        <button
          v-if="!replay"
          class="btn primary"
          :disabled="saving || (!waiting && (!loaded || !complete || playback))"
          @click="save"
        >
          {{ waiting ? '恢复原提交' : '保存试剪' }}
        </button>
      </footer>
    </template>
  </dialog>
</template>

<style scoped>
dialog {
  width: min(940px, 94vw);
  max-height: 94dvh;
  overflow: auto;
  background: var(--panel);
  color: var(--ink);
  border: 1px solid var(--line);
  padding: 18px;
  border-radius: 12px;
  margin: auto;
}
dialog::backdrop {
  background: #080c13a6;
}
video {
  display: block;
  width: 100%;
  height: clamp(180px, 42vh, 550px);
  background: #101216;
  object-fit: contain;
  border-radius: 8px;
}
header,
footer,
fieldset,
.tools,
.strip {
  display: flex;
  align-items: center;
  gap: 9px;
  flex-wrap: wrap;
  min-width: 0;
  border: 0;
  padding: 0;
  margin: 10px 0;
}
header {
  justify-content: space-between;
  margin-top: 0;
}
footer {
  justify-content: flex-end;
  margin-bottom: 0;
}
.strip {
  overflow-x: auto;
  flex-wrap: nowrap;
  padding: 5px 0;
}
.strip button {
  white-space: nowrap;
  flex: none;
}
[aria-pressed='true'] {
  box-shadow: inset 0 0 0 2px var(--accent, currentColor);
}
select,
input {
  color: inherit;
  background: var(--panel);
  border: 1px solid var(--line);
  border-radius: 6px;
  padding: 7px;
  min-width: 0;
  max-width: 100%;
}
input {
  width: 90px;
}
.tools select:first-child {
  flex: 1 1 180px;
}
p,
small,
span {
  font-size: 13px;
  overflow-wrap: anywhere;
  color: var(--muted);
}
[role='alert'] {
  color: var(--danger);
}
@media (max-width: 560px) {
  dialog {
    padding: 10px;
  }
  fieldset {
    display: grid;
    grid-template-columns: 1fr 1fr;
  }
  fieldset small {
    grid-column: 1/-1;
  }
}
</style>
