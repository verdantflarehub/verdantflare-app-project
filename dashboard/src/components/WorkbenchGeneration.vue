<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { shotInputs } from '../platform/shot-video'
import { useHost } from '../platform/host'
import { commitID } from '../platform/asset-import'
import type { Json } from '../platform/types'
import type { ProjectOpen } from '../platform/project-content'
import { filmFrameKey, creationAccessHint, previewInputsFor, samePreviewBatch, generationPrompt, type WorkField, type WorkbenchChange } from '../platform/workbench'

type Model = {
  promptLimit?: number
  label: string
  path: string
  model: string
  mode: string
  revision?: string
  personalBlockers: string[]
  aspectRatios: string[]
  resolutions: string[]
  qualityProfiles: string[]
  seconds?: { minimum: number; maximum: number }
  durations?: number[]
  edit?: {max:number;inheritAspect:boolean}
  maxImages?: number
  acceptsUpload?: boolean
  referenceCount: number
  inpaint?: boolean
  nativeCandidates?: number
}
type Receipt = {
  versions: string
  status: string
  intentId: string
  taskId?: string
  orderId?: string
  revision: string
  model: string
  outputs?: { artifactId: string; sha256: string }[]
}
const props = defineProps<{
  project: ProjectOpen
  object: string
  medium: string
  disabled: boolean
  shotFrame?: WorkField
  sampleSelected?: boolean
  shotSeconds?: number
  projectAspect?: string
  frameReady?: boolean
  selecting?: boolean
  selectionValid?: boolean
  unsaved?: boolean
  prepare?: () => Promise<boolean>
  fields: Record<string, WorkField>
}>()
const emit = defineEmits<{ record: [ops: WorkbenchChange[]]; pending: [busy: boolean]; inpaint:[available:boolean] }>()
const { appSDK } = useHost()
const models = ref<Model[]>([]),
  selected = ref(0),
  resolution = ref(''),
  quality = ref(''),
  defaultSeconds = ref(5)
const music = computed(() => props.medium === 'music'),
  video = computed(() => props.medium === 'video')
const combined = computed(()=>video.value && props.object.startsWith('range/'))
const rangeSpec = ref<{seconds:number;versions:string;prompt:string;imageCount:number}>()
const personal = computed(() => combined.value || video.value && !!props.shotFrame && /^(shot|board)\//.test(props.object))
const reviewOnly = ref(false)
const musicBounds = ref<{ min: number; max: number }>()
const frame = computed(()=>props.medium==='image' && (props.project.manifest.category==='ai_short_drama'
  ? /^(frame|look)\//.test(props.object)
  : ['video','creative_video'].includes(props.project.manifest.category) && filmFrameKey.test(props.object)))
const selecting = computed(()=>frame.value && !!props.selecting)
watch(()=>models.value.some(m=>m.inpaint && !m.personalBlockers.length),available=>emit('inpaint',available))
const imageCount = computed(() => frame.value && props.fields.guide?.value ? 2 : 1)
function editing(m:Model) {
  return frame.value && !!props.fields.reference?.value && (m.edit?.max || 0) >= imageCount.value
}
const choices = computed(() =>
  models.value.filter(
    (m) =>
      !m.personalBlockers.length &&
      (video.value
        ? personal.value || props.fields.reference?.value
          ? m.mode !== 'text_to_video' && m.referenceCount === 1
          : m.mode === 'text_to_video'
        : selecting.value ? !!m.inpaint : frame.value
          ? !props.fields.reference?.value || editing(m) || (m.maxImages || 0) >= imageCount.value
          : !props.fields.reference?.value || m.maxImages || m.acceptsUpload),
  ),
)
function modelLabel(m: Model) {
  const mode = selecting.value ? '局部重绘' : frame.value ? (!props.fields.reference?.value?'文字生成':editing(m)?'原图编辑':'参考生成') : video.value && videoModes.get(m.mode)
  const role = personal.value ? (m.mode==='image_to_video' ? '分镜作首帧' : '分镜仅作参考') : mode
  return [role, m.label, m.path].filter(Boolean).join(' · ')
}
const videoModes = new Map([
  ['text_to_video', '文生视频'],
  ['image_to_video', '图生视频'],
  ['reference_to_video', '参考生视频'],
])
const option = computed(() => choices.value[selected.value])
const exempt = computed(() => props.medium === 'image' && option.value?.path === 'codex')
const message = ref(''),
  busy = ref(false),
  loading = ref(true),
  unavailable = ref(false),
  accessHint = ref(''),
  result = ref<Receipt>()
let active = true
const abort = new AbortController()
onBeforeUnmount(() => {
  active = false
  abort.abort()
})
const category = computed(() => props.project.manifest.category)
const prompt = computed(() => rangeSpec.value?.prompt ?? generationPrompt(category.value, (k) => props.fields[k]?.value || ''))
const versions = computed(() => combined.value ? rangeSpec.value?.versions || '' : props.shotFrame ? shotInputs(props.project,props.object,props.fields,props.shotFrame)
  : previewInputsFor(props.project, props.fields))
const musicLimits = ref<{ style: number; lyrics: number }>()
const key =
  'project.generation:' +
  JSON.stringify([
    appSDK.context.get().stationId,
    appSDK.context.get().installationId,
    appSDK.context.get().organizationId,
    appSDK.context.get().userId,
    props.project.project_id,
    props.object,
  ])
// Store only explicit choices, never a model default or an order. Each
// stage has its own object key. A change of plan retires its old preference.
const shotSettings = personal.value || (frame.value && props.object.startsWith('frame/'))
const formatKey = key+'.format'
const chosenAspect = ref<string>()
const chosenSeconds = ref<number>()
if(shotSettings){
  try{
    const saved=JSON.parse(sessionStorage.getItem(formatKey) || 'null')
    if(saved && saved.projectAspect===props.projectAspect && typeof saved.aspect==='string' && saved.aspect)
      chosenAspect.value=saved.aspect
    if(personal.value && !combined.value && saved?.planned===props.shotSeconds && Number.isInteger(saved?.seconds) && saved.seconds>0)
      chosenSeconds.value=saved.seconds
  }catch{ /* Preferences are optional. */ }
  watch(()=>props.projectAspect,()=>{chosenAspect.value=undefined})
  watch(()=>props.shotSeconds,()=>{chosenSeconds.value=undefined})
  watch([chosenAspect,chosenSeconds],([aspect,seconds])=>{
    try{
      sessionStorage.setItem(formatKey,JSON.stringify({projectAspect:props.projectAspect,planned:props.shotSeconds,aspect,seconds}))
    }catch{ /* Keep this edit in memory. */ }
  },{flush:'sync'})
}
const aspect = computed({
  get:()=>chosenAspect.value ?? props.projectAspect ?? option.value?.aspectRatios[0] ?? '',
  set:(value:string)=>{chosenAspect.value=value}
})
const seconds = computed({
  get:()=>chosenSeconds.value ?? (personal.value ? props.shotSeconds : undefined) ?? defaultSeconds.value,
  set:(value:number)=>{chosenSeconds.value=value}
})
const inheritAspect = computed(()=>selecting.value || (option.value && editing(option.value) && option.value.edit?.inheritAspect))
const incompatibleAspect = computed(()=>!!option.value && !inheritAspect.value && !!aspect.value &&
  !option.value.aspectRatios.includes(aspect.value))
const invalid = computed(() => {
  if (selecting.value) {
    if (!props.selectionValid || !props.fields.region?.value) return '请在原图上圈选修改范围。'
    if (!props.fields.guide?.value) return '请再上传或选择一张图片，点「用作参考图」。'
  }
  if(incompatibleAspect.value)return '当前模型不支持 '+aspect.value+' 画幅，请调整画幅或更换模型。'
  const ref = props.fields.reference
  if (personal.value && !combined.value) {
    if (ref?.value && (ref.value!==props.shotFrame?.value || ref.file_version!==props.shotFrame?.file_version))
      return '当前模型只使用已采用分镜。请先在参考资料中选择「不使用参考」。'
    if (!props.frameReady) return '本镜分镜图显示后即可生成。'
    if (!props.fields.prompt?.value.trim()) return '请填写本镜拍摄要求。'
    if (option.value?.durations?.length && !option.value.durations.includes(seconds.value)) return chosenSeconds.value===undefined ? '模型不支持计划时长，请选择秒数。' : '模型不支持所选时长，请选择秒数。'
  }
  if (ref?.value) {
    const file = props.project.manifest.files.find((f) => f.file_id === ref.value)
    if (!file || file.content_ref.version_id !== ref.file_version) return '原参考已变化，请重新选择。'
    if (music.value) return 'Music3 仅使用歌词和编配。生成前请在「参考资料」中选择「不使用参考」，原件仍保留在项目中。'
    if (!/[.](jpe?g|png|webp)$/i.test(file.path))
      return '该参考仅供项目内查看，生成前请切换为支持的图片或不使用参考。'
  }
  if (music.value) {
    const limits = musicLimits.value
    if (!limits) return ''
    const lyrics = props.fields.lyrics?.value || ''
    const style = props.fields.prompt?.value?.trim()
    if (!lyrics.trim()) return style
      ? '编配可单独保存。用 Music3 生成歌曲还需填写歌词。'
      : '用 Music3 生成歌曲需要填写歌词和「音乐风格与编配」。'
    if (!style) return '用 Music3 生成歌曲还需填写「音乐风格与编配」。'
    const maxLyrics = Math.min(5000, limits.lyrics)
    if (Array.from(lyrics).length > maxLyrics) return `歌词过长，请缩短至 ${maxLyrics} 字以内。`
    if (prompt.value.length > limits.style) return `编配说明过长，请将风格、段落、人声和混音要求合计缩短至 ${limits.style} 字以内。`
    if (
      musicBounds.value &&
      (!Number.isInteger(seconds.value) ||
        seconds.value < musicBounds.value.min ||
        seconds.value > musicBounds.value.max)
    )
      return `最长秒数请填写 ${musicBounds.value.min} 至 ${musicBounds.value.max} 之间的整数。`
  } else if (
    option.value &&
    Array.from(prompt.value).length > Math.min(5000, option.value.promptLimit || 2000)
  )
    return '要求超出模型长度，请缩短后再生成。'
  if (
    video.value &&
    option.value?.seconds &&
    (!Number.isInteger(seconds.value) ||
      seconds.value < option.value.seconds.minimum ||
      seconds.value > option.value.seconds.maximum)
  )
    return `视频时长请输入 ${option.value.seconds.minimum} 至 ${option.value.seconds.maximum} 之间的整数秒。`
  return ''
})
// The host reopens a personal shot before exposing its model choices.
const direct = computed(() => !video.value || personal.value || /^(main|draft\/[a-z0-9_-]+)$/.test(props.object))
const ready = computed(
  () =>
    direct.value &&
    !loading.value &&
    !unavailable.value &&
    !props.disabled &&
    (!props.unsaved || !!props.prepare) &&
    !busy.value &&
    !invalid.value &&
    (combined.value ? !!rangeSpec.value : props.fields.prompt?.value.trim()) &&
    (music.value ? musicBounds.value && props.fields.lyrics?.value.trim() : option.value),
)
// Keep the pre-submit field version local. A lost second submission may
// supersede that exact receipt, never a later task written by another editor.
let baseVersion: string | undefined
const recorded = computed(() => !!result.value && props.fields.generation?.value === JSON.stringify(result.value))
const stale = computed(() => result.value && result.value.versions !== versions.value &&
  !(recorded.value && samePreviewBatch(props.project, props.fields, result.value.versions)))
function finished(r: Receipt) {
  return ['busy', 'failed', 'canceled', 'cancelled'].includes(r.status) ||
    (['completed', 'succeeded'].includes(r.status) && !!r.outputs?.length)
}
// A saved receipt alone is not a saved clip. Keep the original recoverable
// until attachment is verified, even if the tab was closed between writes.
function attached(artifactId:string) {
  if (!artifactId.startsWith('vfa1_')) return false
  const version=artifactId.slice(5)
  return props.fields.generation?.candidate_inputs?.[version]===result.value?.versions &&
    !!result.value?.versions && props.project.manifest.files.some(f=>f.content_ref.version_id===version)
}
const pendingClip=computed(()=>personal.value && recorded.value && result.value?.outputs?.length===1 &&
  !attached(result.value.outputs[0].artifactId))
const outstanding = computed(() => result.value && (!finished(result.value) || !recorded.value || pendingClip.value))
const compared = computed(() => (frame.value || personal.value) && recorded.value && result.value?.outputs?.length === 1 &&
  (personal.value ? !pendingClip.value : props.fields.candidate?.file_version === result.value.outputs[0].artifactId.slice(5)))
// Pause the timer whenever a status lookup would discard unsaved shot edits.
// Reopening still requires an explicit lookup before polling can resume.
const pauseLookup = computed(() => props.unsaved && !frame.value)
const following = ref('')
let checks = 0
watch(() => {
  const task = result.value
  return (frame.value || personal.value) && task && following.value === task.intentId && recorded.value &&
    !props.disabled && !pauseLookup.value && !busy.value && !message.value && !finished(task) &&
    ['accepted','queued','pending','processing','running','collecting'].includes(task.status)
}, (ready, _, cleanup) => {
  if (!ready) return
  if (checks >= 12) { following.value = ''; return }
  const timer = setTimeout(() => {
    if (!active || document.hidden) { following.value = ''; return }
    checks++
    void run(false)
  }, checks < 3 ? 4000 : 10000)
  cleanup(() => clearTimeout(timer))
})
const statusLabel = computed(() => {
  const receipt = result.value
  if (!receipt) return ''
  if (['completed', 'succeeded'].includes(receipt.status) && !receipt.outputs?.length) return '待取回结果'
  return statusNames[receipt.status] || receipt.status
})
const statusNames: Record<string, string> = {
  busy: '服务繁忙，未受理',
  accepted: '已受理',
  processing: '处理中',
  collecting: '归档中',
  canceled: '已取消',
  unknown: '结果待确认',
  running: '生成中',
  queued: '排队中',
  pending: '等待中',
  waiting: '等待中',
  warming: '准备中',
  partial: '部分完成',
  canceling: '正在取消',
  cancelling: '正在取消',
  succeeded: '已生成',
  completed: '已生成',
  failed: '生成失败',
  cancelled: '已取消',
}
watch(option, (m) => {
  if(!shotSettings)chosenAspect.value=undefined
  if(!personal.value)chosenSeconds.value=undefined
  resolution.value = m?.resolutions[0] || ''
  quality.value = m?.qualityProfiles[0] || ''
  defaultSeconds.value = m?.durations?.[0] ?? m?.seconds?.minimum ?? 5
})
const modelKey = (m: Model) => JSON.stringify([m.model, m.path, m.mode, m.revision])
function rememberModel() {
  if ((!frame.value && !personal.value) || !option.value) return
  try { sessionStorage.setItem(key+'.model', modelKey(option.value)) } catch { /* Optional preference. */ }
}
watch(choices, available => {
  selected.value = 0
  if (!frame.value && !personal.value) return
  try {
    const saved = sessionStorage.getItem(key+'.model')
    const index = available.findIndex(m => modelKey(m) === saved)
    if (index >= 0) selected.value = index
  } catch { /* Keep the first supported model. */ }
})
function call(args: Record<string, unknown>) {
  return appSDK.capabilities.call(
    'project.creation',
    {
      projectId: props.project.project_id,
      revisionId: props.project.revision_id,
      medium: props.medium,
      object: props.object,
      ...args,
    } as Json,
    { signal: abort.signal },
  )
}
async function load() {
  loading.value = true
  reviewOnly.value = false
  unavailable.value = false
  accessHint.value = ''
  try {
    const raw = await call({ action: 'catalog' })
    if (!active) return
    if (personal.value && (raw as {status?:string})?.status==='needs_review') {
      reviewOnly.value=true
      models.value=[]
      return
    }
    if (combined.value) {
      const spec=raw as {models:Model[];seconds:number;versions:string;prompt:string;imageCount:number}
      if (!Array.isArray(spec.models) || spec.seconds!==props.shotSeconds || !spec.prompt?.trim() ||
          !/^[a-f0-9]{64}$/.test(spec.versions) || !Number.isInteger(spec.imageCount) || spec.imageCount<1) throw Error()
      rangeSpec.value=spec
      models.value=spec.models
      return
    }
    if (music.value) {
      const spec = raw as {
        style: number
        lyrics: number
        accepting: boolean
        seconds: { min: number; max: number }
      }
      if (!spec.accepting) throw Error()
      musicLimits.value = spec
      musicBounds.value = spec.seconds
      seconds.value = Math.min(spec.seconds.max, Math.max(60, spec.seconds.min))
    } else if (Array.isArray(raw)) models.value = raw as unknown as Model[]
    else throw Error()
  } catch (error) {
    unavailable.value = true
    accessHint.value = creationAccessHint(error)
  } finally {
    loading.value = false
  }
}
function parseReceipt(value?: string | null): Receipt | undefined {
  if (!value) return
  try {
    const r = JSON.parse(value)
    if (
      !r || typeof r.status !== 'string' || typeof r.model !== 'string' ||
      typeof r.intentId !== 'string' || !/^[-0-9a-f]{36}$/.test(r.intentId) ||
      typeof r.revision !== 'string' ||
      (r.outputs !== undefined &&
        (!Array.isArray(r.outputs) || r.outputs.some((o: Record<string, unknown>) =>
          !o || typeof o.artifactId !== 'string' || typeof o.sha256 !== 'string')))
    ) return
    return r
  } catch {
    return
  }
}
function journal() {
  return JSON.stringify({ ...result.value, baseVersion })
}
function clearLocal(intent: string) {
  try {
    if (parseReceipt(localStorage.getItem(key))?.intentId === intent) localStorage.removeItem(key)
  } catch {
    // The project copy is already durable.
  }
}
watch(recorded, (saved) => {
  if (saved && result.value) clearLocal(result.value.intentId)
})
onMounted(() => {
  const field = props.fields.generation
  const stored = parseReceipt(field?.value)
  result.value = stored
  try {
    const raw = localStorage.getItem(key)
    const pending = parseReceipt(raw)
    if (pending && raw) {
      const { baseVersion: base, ...local } = JSON.parse(raw)
      if (stored?.intentId === pending.intentId && (finished(stored) || !finished(pending))) {
        clearLocal(pending.intentId)
      } else if (!stored || !finished(pending) || stored.intentId === pending.intentId || field.version === base) {
        result.value = local
        baseVersion = base ?? (!field ? '' : undefined)
      }
    } else if (raw || (field?.value && !stored)) message.value = '无法读取上次生成记录。'
  } catch {
    if (!stored) message.value = '无法读取上次生成记录。'
  }
  if (direct.value) void load()
})
// Archived boards are available in the shot strip. Viewing them again
// should never create another project revision.
function archivedBoard(artifactId:string) {
  const version=artifactId.slice(5)
  return props.object.startsWith('frame/') && props.fields.generation?.verified_outputs?.includes(version) &&
    props.project.manifest.files.some(file=>file.content_ref.version_id===version)
}
const lookOutputs=computed(()=>props.object.startsWith('look/') && recorded.value && (result.value?.outputs?.length||0)>1 ? result.value?.outputs : undefined)
function pickLook(event:Event){
  const select=event.target as HTMLSelectElement
  const output=lookOutputs.value?.find(o=>o.artifactId===select.value)
  select.value=''
  if(output)useOutput(output.artifactId,output.sha256)
}
function useOutput(artifactId: string, sha256: string) {
  if (!recorded.value || !result.value?.taskId || (props.unsaved && !frame.value) || props.disabled || busy.value || !artifactId.startsWith('vfa1_')) return
  emit('record', [
    {
      object: props.object,
      field: 'candidate',
      action: 'attach',
      value: artifactId,
      sha256,
      task_id: result.value.taskId,
      base: props.fields.candidate?.version,
    },
  ])
}
// Only a single result from an operation started or resumed here is
// auto-archived. Reopening a page alone must never issue a write.
let archived = ''
watch(() => {
  const r=result.value
  if (!personal.value || !r || !recorded.value || props.disabled || props.unsaved ||
      busy.value || compared.value || following.value!==r.intentId || r.outputs?.length!==1) return
  return r
}, r => {
  if (!r || archived===r.intentId) return
  archived=r.intentId
  const output=r.outputs![0]
  useOutput(output.artifactId,output.sha256)
}, {flush:'post'})
function draftRequest(action: 'quote'|'submit', intentId: string) {
  const m = option.value
  return music.value
        ? {
            action,
            intentId,
            lyrics: props.fields.lyrics.value,
            style: prompt.value,
            seconds: seconds.value,
            candidate: 1,
          }
        : {
            action,
            intentId,
            prompt: prompt.value,
            model: m.model,
            path: m.path,
            revision: m.revision,
            ...(selecting.value ? {inpaint:true} : editing(m) ? {edit:true} : {}),
            ...(inheritAspect.value ? {} : {aspectRatio: aspect.value}),
            ...(resolution.value && m.path !== 'midjourney' ? { resolution: resolution.value } : {}),
            ...(video.value
              ? {
                  durationSeconds: seconds.value,
                  ...(quality.value ? { qualityProfile: quality.value } : {}),
                }
              : {}),
          }
}
const cost = ref<{ detail:string; lines:string[]; uncertain:boolean; signature:string }>()
let epoch = 0
function cancelQuote() { epoch++; cost.value = undefined }
// Preparing a frame writes fresh field versions. Compare the actual confirmed
// inputs across that write and use the new revision for the request.
function confirmedDraft() {
  const inputs = frame.value ? ['reference','guide','region'].map(k => {
    const value = props.fields[k]?.value || ''
    return [value, k==='region' ? '' : props.project.manifest.files.find(f=>f.file_id===value)?.content_ref.version_id]
  }) : versions.value
  return JSON.stringify([props.project.project_id, props.object, inputs, draftRequest('submit','')])
}
function signature() {
  return JSON.stringify([props.project.project_id, props.project.revision_id, props.medium, props.object, versions.value,
    props.fields.generation?.version, draftRequest('quote','')])
}
watch([option,aspect,resolution,quality,seconds,versions,prompt,selecting,() => props.unsaved,() => props.disabled,
  () => props.project.revision_id,() => props.object,() => props.fields.generation?.version],cancelQuote,{flush:'sync'})
let session = 0
function invalidateSession() { session++; cancelQuote() }
const stopQuote = appSDK.lifecycle.subscribe(event => { if (event !== 'active') invalidateSession() })
const stopIdentity = appSDK.context.subscribe(invalidateSession)
onBeforeUnmount(() => { cancelQuote(); stopIdentity(); stopQuote() })
async function run(submit: boolean, confirmCost = false) {
  if (busy.value || props.disabled || (submit ? !ready.value || outstanding.value : pauseLookup.value)) return
  const startingVersion = props.fields.generation?.version
  const previous = result.value
  const m = option.value
  if (submit) {
    const detail = music.value
      ? 'Music3 · ' + seconds.value + ' 秒'
      : selecting.value ? modelLabel(m) : [video.value ? modelLabel(m) : m.label, inheritAspect.value ? '沿用原画幅' : aspect.value, resolution.value, quality.value, video.value ? seconds.value + ' 秒' : '']
          .filter(Boolean)
          .join(' · ')
    const directImage = exempt.value
    if (directImage && confirmCost) return
    if (props.unsaved && (confirmCost || !window.confirm(directImage
      ? '保存修改并使用 ' + detail + ' 生成图片？'
      : '先保存修改，再查询 ' + detail + ' 的消耗？本次不会生成。'))) return
    if (props.unsaved) {
      const currentSession = session
      const draft = confirmedDraft()
      busy.value = true
      try {
        if (!(await props.prepare?.())) return
      } finally {
        busy.value = false
      }
      if (!active || props.unsaved || !ready.value || outstanding.value || option.value !== m ||
          props.fields.generation?.version !== startingVersion) return
      if (directImage && (session !== currentSession || !exempt.value ||
          draft !== confirmedDraft())) return
    }
    const snapshot = signature()
    if (!directImage && !confirmCost) {
      cancelQuote()
      const current = epoch
      busy.value = true
      message.value = ''
      try {
        const reply = await call(draftRequest('quote',commitID())) as Record<string,unknown>
        if (!active || epoch !== current || signature() !== snapshot) return
        if (reply?.status !== 'quoted' || reply.projectId !== props.project.project_id ||
            reply.revisionId !== props.project.revision_id || typeof reply.uncertain !== 'boolean' ||
            !Array.isArray(reply.lines) || !reply.lines.length || reply.lines.some(v => typeof v !== 'string' || !v.trim())) throw Error()
        cost.value = { detail, signature:snapshot, lines:reply.lines, uncertain:reply.uncertain }
      } catch (error) {
        if (active && current === epoch) message.value = error instanceof Error && error.message === 'QUOTE_OPTION_UNAVAILABLE'
          ? '当前渠道不支持所选型号或规格。输入已保留，请调整后重新查询。'
          : '未能核对本次消耗，请重新查询。尚未提交。'
      } finally { busy.value = false }
      return
    }
    if (!directImage && (!cost.value || snapshot !== cost.value.signature)) { cancelQuote(); return }
    cancelQuote()
    checks = 0
    baseVersion = props.fields.generation?.version ?? ''
    result.value = {
      versions: versions.value,
      intentId: commitID(),
      model: detail,
      status: 'unknown',
      revision: props.project.revision_id,
    }
  }
  if (!result.value) return
  const intentId = result.value.intentId
  busy.value = true
  emit('pending', true)
  message.value = ''
  try {
    if (submit) {
      const original = journal()
      try {
        localStorage.setItem(key, original)
        if (localStorage.getItem(key) !== original) throw Error()
      } catch {
        result.value = previous
        message.value = '无法保存原单，请检查浏览器存储。尚未提交。'
        return
      }
    }
    const request = submit ? draftRequest('submit',intentId) : { action: 'status', intentId }
    const raw =
      !submit && music.value && result.value.status === 'completed' && result.value.taskId
        ? result.value
        : ((await call(request)) as unknown as Receipt)
    if (raw?.status === 'not_sent') {
      const saved = parseReceipt(props.fields.generation?.value)
      if (raw.intentId !== intentId || raw.taskId || result.value.taskId ||
          result.value.status !== 'unknown' || saved?.intentId === intentId) throw Error()
      result.value = saved
      message.value = '未提交。请核对当前稿、权限和模型规格后再生成。'
      clearLocal(intentId)
      return
    }
    if (!active) return
    if (
      !raw?.status ||
      raw.status === 'idle' ||
      (raw.intentId && raw.intentId !== intentId) ||
      (result.value.taskId && result.value.taskId !== raw.taskId)
    )
      throw Error()
    if ((frame.value && submit) || personal.value) following.value = intentId
    result.value = { ...result.value, status: raw.status, ...(raw.taskId ? { taskId: raw.taskId } : {}) }
    localStorage.setItem(key, journal())
    if (['completed', 'succeeded'].includes(raw.status)) {
      const output = (await call(
        music.value ? { action: 'result', taskId: raw.taskId } : { action: 'result', intentId },
      )) as unknown as Receipt & { artifact?: string; sha256?: string }
      if (!active || !output.taskId || output.taskId !== result.value.taskId) throw Error()
      if (result.value.orderId && output.orderId !== result.value.orderId) throw Error()
      if (output.orderId) result.value.orderId = output.orderId
      result.value.outputs =
        output.artifact && output.sha256
          ? [{ artifactId: output.artifact, sha256: output.sha256 }]
          : output.outputs
      if (!result.value.outputs?.length) throw Error()
      localStorage.setItem(key, journal())
    }
    const current = props.fields.generation
    const saved = parseReceipt(current?.value)
    if (
      current?.version !== startingVersion ||
      (saved?.intentId !== intentId && (current?.version ?? '') !== baseVersion)
    ) {
      message.value = '项目已有更新的任务，本次只查询原单。'
      if (finished(result.value)) {
        clearLocal(intentId)
        result.value = saved
      }
      return
    }
    if (recorded.value) {
      clearLocal(intentId)
      return
    }
    emit('record', [
      {
        action: 'edit',
        object: props.object,
        field: 'generation',
        base: props.fields.generation?.version,
        value: JSON.stringify(result.value),
      },
    ])
  } catch (error) {
    message.value = creationAccessHint(error) || '未能核实任务结果，请先查询原单。'
  } finally {
    busy.value = false
    emit('pending', false)
  }
}
</script>
<template>
  <div class="generate" :class="{appearance:object.startsWith('look/')}">
    <small v-if="!direct">当前镜头不能直接生成。试拍请点「＋ 镜头」。</small>
    <small v-else-if="loading" role="status">正在读取可用模型…</small>
    <small v-else-if="reviewOnly && sampleSelected && !combined" role="status">本镜已选好视频，可在「剪辑」中使用。</small>
    <small v-else-if="reviewOnly" role="status">{{combined?'请核对各镜的拍摄用图、造型和已有任务。已进入制作的镜头沿用原拍摄流程。':'未核实本人的分镜采用记录，或本镜已进入制作流程。请核对分镜和原任务。'}}</small>
    <div v-else-if="unavailable">
      <small v-if="accessHint" role="status">{{ accessHint }}</small>
      <template v-else>
        暂时无法读取可用模型，请稍后重试。
        <button class="btn" data-testid="reload-models" @click="load">重新检查</button>
      </template>
    </div>
    <template v-else-if="music && musicBounds">
      <label>模型　Music3</label
      ><label
        >最长秒数 <input type="number" v-model.number="seconds" :min="musicBounds.min" :max="musicBounds.max"
      /></label>
    </template>
    <template v-else-if="option">
      <span v-if="choices.length === 1">{{ modelLabel(option) }}</span>
      <select v-else data-testid="generation-model" aria-label="生成模型" v-model="selected" @change="rememberModel">
        <option v-for="(m, i) in choices" :key="i" :value="i">{{ modelLabel(m) }}</option>
      </select>
      <span v-if="inheritAspect">沿用原画幅</span>
      <span v-else-if="option.aspectRatios.length === 1 && !incompatibleAspect">{{ aspect }}</span>
      <select v-else-if="option.aspectRatios.length" data-testid="generation-aspect" v-model="aspect" aria-label="画幅">
        <option v-if="incompatibleAspect" :value="aspect" disabled>{{ aspect }}（不支持）</option>
        <option v-for="v in option.aspectRatios" :key="v">{{ v }}</option>
      </select>
      <span v-if="option.resolutions.length === 1">{{ resolution }}</span>
      <select data-testid="generation-resolution" v-else-if="option.resolutions.length" v-model="resolution" aria-label="分辨率">
        <option v-for="v in option.resolutions" :key="v">{{ v }}</option>
      </select>
      <span v-if="option.qualityProfiles.length === 1">{{ quality }}</span>
      <select v-else-if="option.qualityProfiles.length" v-model="quality" aria-label="画质">
        <option v-for="v in option.qualityProfiles" :key="v">{{ v }}</option>
      </select>
      <span v-if="combined">{{ seconds }} 秒 · {{ rangeSpec?.imageCount }} 张参考图</span>
      <span v-else-if="option.durations?.length === 1 && (!personal || seconds===option.durations[0])">{{ seconds }} 秒</span>
      <select data-testid="generation-duration" v-else-if="option.durations?.length" v-model.number="seconds" aria-label="时长">
        <option v-if="personal && !option.durations.includes(seconds)" :value="seconds" disabled>{{ chosenSeconds===undefined?'计划':'已选' }} {{ seconds }} 秒</option>
        <option v-for="n in option.durations" :key="n" :value="n">{{ n }} 秒</option>
      </select>
      <label v-else-if="option.seconds"
        >秒数
        <input
          type="number"
          data-testid="generation-seconds"
          :min="option.seconds.minimum"
          :max="option.seconds.maximum"
          v-model.number="seconds"
      /></label>
    </template>
    <small v-else-if="combined && rangeSpec">当前没有能按 {{ rangeSpec.seconds }} 秒、{{ rangeSpec.imageCount }} 张参考图合拍的模型。请调整选镜范围。</small>
    <small v-else-if="selecting">当前没有可用的局部重绘模型，选区已保留。</small>
    <small v-else-if="imageCount===2">当前没有支持两张图片的模型，请移除参考或直接替换{{object.startsWith('look/')?'造型图':'分镜'}}。</small>
    <small v-else>当前没有匹配参考和规格的可用模型。</small>
    <small v-if="frame && fields.reference?.value && !selecting && option && !editing(option)">按原图参考生成，画面其他部分也可能变化。</small>
    <small v-if="!reviewOnly && !unavailable && invalid && (!music || musicBounds) && (!selecting || (option && selectionValid))" role="status">{{ invalid }}</small>
    <template v-if="cost">
      <p role="status">{{ cost.detail }} · {{ cost.lines.join('，') }}</p>
      <button class="btn" data-testid="cancel-cost" @click="cancelQuote">取消</button>
      <button class="btn primary" :disabled="!ready" data-testid="confirm-cost" @click="run(true,true)">
        {{ cost.uncertain ? '费用未确定，仍确认生成' : '确认生成' }}
      </button>
    </template>
    <button
      v-else-if="direct && !loading && !unavailable && !outstanding && (music ? musicBounds : option)"
      class="btn primary"
      :disabled="!ready"
      data-testid="generate"
      @click="run(true)"
    >
      {{ personal ? '生成视频 · 查看消耗' : object.startsWith('frame/') ? (exempt ? '生成分镜图' : '生成分镜图 · 查看消耗') : exempt ? (unsaved ? '保存并生成图片' : '生成图片') : (unsaved ? '保存并查看消耗' : '查看消耗') }}
    </button>
    <p v-if="result && !compared">
      {{ result.model }} · {{ statusLabel }}
      <button v-if="(!frame && !personal) || (outstanding && !pendingClip && (message || !following || !recorded))" class="btn" :disabled="busy || disabled || pauseLookup" data-testid="query-generation" @click="run(false)">
        查询原单
      </button>
    </p>
    <p v-if="stale && !frame && (!personal || !compared)">当前稿与生成时不同，旧任务只能作为候选查看。</p>
    <small v-if="result && !busy && !disabled && !recorded && finished(result)">待存入项目，请查询原单确认。</small>
    <small v-if="pendingClip" role="status">视频已生成，存入本镜后可继续拍摄。</small>
    <small v-else-if="!frame && !compared && recorded && result?.outputs?.length">查看候选会将原件归档至项目，保留当前选用。</small>
    <select v-if="lookOutputs" aria-label="查看造型候选" data-testid="look-output" :disabled="disabled || busy" @change="pickLook">
      <option value="" disabled selected>查看候选（{{lookOutputs.length}}）</option>
      <option v-for="(o,i) in lookOutputs" :key="o.artifactId" :value="o.artifactId" :disabled="fields.candidate?.file_version===o.artifactId.slice(5)">
        候选 {{i+1}}{{fields.candidate?.file_version===o.artifactId.slice(5)?' · 已归档':''}}
      </option>
    </select>
    <template
      v-for="(output, i) in recorded && !compared && !lookOutputs ? result?.outputs : []"
      :key="output.artifactId"
    >
      <button
        v-if="!archivedBoard(output.artifactId)"
        class="btn"
        :disabled="
          disabled ||
          (unsaved && !frame) ||
          busy ||
          !output.artifactId.startsWith('vfa1_') ||
          (personal ? attached(output.artifactId) : fields.candidate?.file_version === output.artifactId.slice(5))
        "
        :data-testid="'view-candidate-'+i"
        @click="useOutput(output.artifactId, output.sha256)"
      >
        {{ pendingClip ? '存入本镜' : '查看候选 '+(i+1) }}
      </button>
    </template>
    <small role="status">{{ message }}</small>
  </div>
</template>
<style scoped>
.generate {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
}
select {max-width:100%}
.appearance select {
  border: 1px solid var(--line);
  background: var(--shell-panel);
  border-radius: 8px;
  padding: 7px;
  color: inherit;
  font: inherit;
}
input {
  width: 70px;
  padding: 6px;
}
p,
small {
  width: 100%;
  color: var(--muted);
}
</style>
