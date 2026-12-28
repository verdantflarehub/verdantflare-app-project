<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { accessStatus } from '../../platform/client'
import { cutChapters, splicePreview, type CutChapter, type ShotSplice, type SavedCut } from '../../platform/drama-cut-review'
import { useHost } from '../../platform/host'
import { createProjectEditor, verifyEditReadback } from '../../platform/project-edit'
import { replacementOptions } from '../../platform/drama-editing'
import type { WorkItem } from '../../platform/production-board'
import { ProjectReader, readerError } from '../../platform/project-reader'

const props = defineProps<{reader: ProjectReader; cut: SavedCut; tasks: WorkItem[]; writable: boolean}>()
const emit = defineEmits<{close: []; denied: []; saved: []}>()
const dialog = ref<HTMLDialogElement>(), video = ref<HTMLVideoElement>()
const src = ref(''), text = ref(''), duration = ref(0), frame = ref(0)
const error = ref(''), notice = ref('')
let closed = false
const chapters = computed(() => {
  if (!text.value || !duration.value) return []
  try { return cutChapters(props.cut, text.value, duration.value) }
  catch { return [] }
})
const {appSDK,dashboardHost} = useHost()
const project = props.reader.project!
const part = ref<CutChapter>()
const editing = computed(()=>!!part.value)
const current = computed(() => chapters.value.find(c=>frame.value>=c.at && frame.value<c.end) || chapters.value.at(-1))
const options = computed(() => {
  const chapter = part.value || current.value
  if (!props.writable || !chapter?.selection) return []
  return replacementOptions(props.reader.content!.ai_short_drama!.episodes, project.manifest.files, props.tasks,
    project.revision_id, chapter)
})
const choice = ref(''), chosen = computed(()=>options.value.find(o=>o.task_id===choice.value))
const input = ref<number|''>(''), output = ref<number|''>('')
const asFrame = (v: number|'')=> v==='' ? NaN : Math.round(v*24)
const seconds = (n:number)=>Number((n/24).toFixed(3))
const start = computed(()=>asFrame(input.value)), end = computed(()=>asFrame(output.value))
const other = ref<HTMLVideoElement>(), source = ref(''), available = ref(0)
const sequence = computed(()=>part.value ? splicePreview(part.value,start.value,end.value,available.value,Math.round(duration.value*24)) : [])
const playing = ref(false), replacement = ref(false), watched = ref(false)
const message = ref(''), busy = ref(false), pending = ref<ShotSplice>(), terminal = ref(false), retry = ref(false)
const editorRef = shallowRef<ReturnType<typeof createProjectEditor>>()
let request=0, animation=0, step=0, returnTo=0
function stop() {
  request++
  if(animation)cancelAnimationFrame(animation)
  video.value?.pause()
  other.value?.pause()
  if (playing.value && video.value && !video.value.error) video.value.currentTime=returnTo
  playing.value=replacement.value=false
}
function begin() {
  if (!current.value || !options.value.length) return
  stop()
  part.value=current.value
  choice.value=options.value[0].task_id
  input.value=output.value=''
}
function cancel() {
  stop()
  part.value=undefined
  message.value=choice.value=''
}
watch([input,output,choice],()=>{watched.value=false; if(playing.value) stop()},{flush:'sync'})
watch(chosen,async (take,_,cleanup)=>{
  let live=true
  cleanup(()=>{live=false})
  source.value=''
  available.value=0
  if (!take) return
  message.value=''
  try {
    const url=await props.reader.media(take.file_id,'video')
    if (live && !closed) source.value=url
  } catch(e) {
    if (!live || closed) return
    if (accessStatus(e)) emit('denied')
    else message.value='补拍原片不可用，请重新核对选用。'
  }
})
function setTime(side:'in'|'out',event:Event){
  const n=(event.target as HTMLInputElement).valueAsNumber
  const value=Number.isFinite(n)?n:''
  if(side==='in')input.value=value
  else output.value=value
}
function mark(side:'in'|'out') {
  if (!video.value) return
  video.value.pause()
  const t=seconds(Math.round(video.value.currentTime*24))
  if(side==='in') input.value=t
  else output.value=t
}
function playPart() {
  const piece=sequence.value[step]
  if(!piece){stop();watched.value=true;return}
  const player=piece.replacement?other.value:video.value
  if (!player){stop();return}
  replacement.value=piece.replacement
  const run=++request
  player.currentTime=piece.from/24
  function tick() {
    if (closed || run!==request || !player) return
    if (!player.seeking && (player.ended || player.currentTime>=piece.to/24-0.001)) {
      player.pause()
      step++
      playPart()
    } else animation=requestAnimationFrame(tick)
  }
  player.play().then(tick).catch(()=>{
    if (run===request){stop();message.value='无法连播，请检查原片是否可用。'}
  })
}
function preview(){
  if(playing.value){stop();return}
  if(!sequence.value.length || !video.value || !other.value) return
  stop()
  returnTo=video.value.currentTime
  step=0
  watched.value=false
  playing.value=true
  message.value=''
  playPart()
}
function restore() {
  if (!props.writable || editorRef.value) return
  try{
    editorRef.value=createProjectEditor(appSDK,window.localStorage,project.project_id)
    const op=editorRef.value.pending()?.request.changes.replace_shot
    if(op?.edit_id===props.cut.key)pending.value=op
  }catch{message.value='无法读取保存记录，请检查本机存储。'}
}
watch(()=>props.writable,restore)
async function save(){
  const editor = editorRef.value
  if (!editor || busy.value || !props.writable) return
  stop()
  busy.value=true
  dashboardHost.setDirty(true)
  try {
    if (terminal.value) {await editor.clearTerminal();emit('saved');return}
    const old=editor.pending()?.request
    if (!pending.value) {
      if (old){message.value='请先核对上次未完成的保存。';return}
      const take=chosen.value
      if (!take || !part.value?.selection || !watched.value || !sequence.value.length) return
      const {task_id, candidate_event_id, file_id, version_id}=take
      const op={edit_id:props.cut.key,selection_event_id:part.value.selection,task_id,candidate_event_id,
        file_id,version_id,in_frame:start.value,out_frame:end.value}
      await editor.begin(project.revision_id,{replace_shot:op})
      if (closed) return
      pending.value=op
    }
    const stale=!!old && old.expected_revision_id!==project.revision_id
    const query=old && (!retry.value || stale)
    retry.value=false
    const receipt=await (query?editor.status(stale):editor.submit())
    if (closed) return
    if (receipt.state!=='committed'||!receipt.revision) {
      terminal.value=['failed','conflict'].includes(receipt.state)
      retry.value=!stale && receipt.state==='preparing'
      message.value=terminal.value?'本次替换未完成，原试剪保留。':'正在确认导出结果。'
      return
    }
    const check=new ProjectReader(project.project_id,receipt.revision)
    try{
      await check.load()
      await verifyEditReadback(editor.pending()!.request,check.project!,id=>check.document(id))
    }finally{check.dispose()}
    if(closed)return
    await editor.clearTerminal()
    emit('saved')
  }catch(e){
    if(closed)return
    if(e instanceof Error && e.name==='ProjectAccessChanged'){emit('denied');return}
    terminal.value=['failed','conflict'].includes(editor.state())
    retry.value=e instanceof Error && e.name==='EditNotReceived' && !terminal.value
    message.value=terminal.value?'补拍或选用已变化，或原片不符合剪辑要求。原工程保留。':readerError(e)
  }finally{if(!closed){busy.value=false;dashboardHost.setDirty(false)}}
}
function fail(media: boolean, reason?: unknown) {
  if (closed) return
  if (accessStatus(reason)) return emit('denied')
  if (media) { stop(); error.value = '暂时无法播放这版候审片，请核对原件后重试。' }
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
  restore()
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
  stop()
  editorRef.value?.dispose()
  if(busy.value)dashboardHost.setDirty(false)
  dialog.value?.close()
})
</script>

<template>
  <dialog ref="dialog" aria-label="试剪回放" @cancel.prevent="!busy && emit('close')">
    <header><strong>{{cut.title}}</strong>
      <button type="button" class="btn" data-testid="cut-close" :disabled="busy" @click="emit('close')">关闭</button>
    </header>
    <p v-if="error" role="alert">{{error}}</p>
    <section v-else>
      <nav v-if="chapters.length" aria-label="原剪点">
        <button v-for="(part,i) in chapters" :key="part.at" :disabled="editing || !!pending" :data-testid="'chapter-'+i"
          :aria-current="frame>=part.at && (frame<part.end || i===chapters.length-1) ? 'true':undefined"
          type="button" @click="locate(part.at)">
          <small>{{part.location}} · {{Number((part.at/24).toFixed(3))}} 秒</small>
          <strong>{{part.label}}</strong>
          <small v-if="part.replaced">{{part.replaced.shot}} 补拍 · {{seconds(part.replaced.start)}}–{{seconds(part.replaced.end)}} 秒</small>
        </button>
      </nav>
      <video v-if="src" :hidden="replacement" :src="src" ref="video" :controls="!playing" playsinline preload="metadata"
        data-testid="cut-film" :aria-label="cut.title" @error="fail(true)"
        @loadedmetadata="duration=video?.duration || 0" @seeked="follow" @timeupdate="follow" />
      <p v-else role="status">正在读取候审片…</p>
      <video v-if="source" :hidden="!replacement" :key="source" :src="source" ref="other" preload="metadata"
        aria-label="补拍原片" playsinline @loadedmetadata="available=Math.round((other?.duration || 0)*24)"
        @error="stop();available=0;message='补拍原片无法播放。'"/>
    </section>
    <div v-if="pending" class="actions">
      <span>单镜替换 · {{seconds(pending.in_frame)}}–{{seconds(pending.out_frame)}} 秒</span>
      <button type="button" class="btn" data-testid="splice-recover" :disabled="busy" @click="save">
        {{busy?'正在另存候审片…':terminal?'重新读取':retry?'重试原提交':'核对保存结果'}}
      </button>
    </div>
    <template v-else-if="!error && writable">
      <div v-if="part" class="splice">
        <div class="actions">
          <label>补拍片
            <select v-model="choice" :disabled="playing || busy" aria-label="补拍片">
              <option v-for="opt in options" :key="opt.task_id" :value="opt.task_id">{{opt.label}}</option>
            </select>
          </label>
          <label v-for="side in (['in','out'] as const)" :key="side">
            <button type="button" class="btn" :disabled="playing || busy" @click="mark(side)">{{side==='in'?'标入点':'标出点'}}</button>
            <input type="number" step="0.001" :min="seconds(part.at)" :max="seconds(part.end)" :disabled="playing || busy"
              :aria-label="side==='in'?'入点（秒）':'出点（秒）'" :value="side==='in'?input:output"
              @input="setTime(side,$event)" /> 秒
          </label>
        </div>
        <div class="actions">
          <small v-if="sequence.length">替换第 {{start}} 至 {{end-1}} 帧（{{seconds(start)}}–{{seconds(end)}} 秒）· 另存新试剪，原版保留</small>
          <small v-else>在 {{seconds(part.at)}}–{{seconds(part.end)}} 秒内选一部分，补拍从片头取，最长 {{seconds(available)}} 秒。</small>
          <button type="button" class="btn" :disabled="busy" @click="cancel">取消</button>
          <button type="button" class="btn" data-testid="splice-play" :disabled="!sequence.length || busy" @click="preview">
            {{playing?'停止预览':'连播接点'}}
          </button>
          <button type="button" class="btn primary" data-testid="splice-save" :disabled="!watched || playing || busy || !sequence.length" @click="save">确认替换</button>
        </div>
      </div>
      <div v-else-if="current?.selection" class="actions">
        <button v-if="options.length && editorRef" type="button" class="btn" data-testid="splice-open" @click="begin">预览单镜替换</button>
        <small v-else-if="!options.length">当前合拍与本镜补拍片都选用后，可在这里预览单镜替换。</small>
      </div>
    </template>
    <p v-if="message" role="status">{{message}}</p>
    <p v-if="!error && (notice || (text && duration && !chapters.length))" role="status">
      {{notice || '本版时间线与候审片不符，暂不能按镜定位。'}}
    </p>
  </dialog>
</template>
<style scoped>
dialog{width:min(96vw,1680px);max-width:96vw;max-height:94vh;box-sizing:border-box;background:var(--shell-panel);color:var(--ink);border:1px solid var(--line);padding:18px;border-radius:14px;margin:auto}
.actions,.actions label{display:flex;align-items:center;gap:10px;flex-wrap:wrap;min-width:0}
.actions{margin-top:12px}
.actions small{margin-right:auto}
.actions input,.actions select{padding:8px;background:var(--subtle);border:1px solid var(--line);color:inherit;border-radius:8px;max-width:100%}
.actions input{width:90px}
.actions select{max-width:min(36vw,360px)}
dialog:has(.splice) video{max-height:56vh}
dialog::backdrop{background:#000b}
header{display:flex;align-items:center;gap:12px;justify-content:space-between;margin-bottom:14px}
strong{overflow-wrap:anywhere}
section{display:flex;align-items:flex-start;gap:16px}
video[hidden]{display:none}
video{flex:1;min-width:0;width:100%;max-height:76vh;background:#111;border-radius:10px}
nav{width:clamp(196px,22%,300px);display:grid;gap:8px;max-height:76vh;overflow:auto}
nav button{padding:14px;background:transparent;color:inherit;text-align:left;display:grid;gap:6px;border:1px solid var(--line);border-radius:10px;cursor:pointer}
nav button:disabled{opacity:1;cursor:default}
nav button[aria-current=true],nav button:enabled:hover{border-color:var(--accent);background:var(--subtle)}
small{color:var(--muted);overflow-wrap:anywhere}
@media(max-width:760px){dialog{padding:12px}section{flex-direction:column-reverse}nav{display:flex;width:100%;overflow:auto}nav button{min-width:165px}video{flex:auto;max-height:55vh}
.splice .actions{gap:8px;justify-content:flex-end}
.splice label:first-child,.splice small{width:100%}
.splice label:not(:first-child){flex:1;gap:4px}
.splice input{flex:1;width:56px;min-width:0}
.splice select{flex:1;max-width:80%}}
</style>
