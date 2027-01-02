<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { onBeforeRouteLeave, onBeforeRouteUpdate, useRouter, type RouteLocationRaw } from 'vue-router'
import { editingSources, editNeighbours, unselectedTake } from '../platform/drama-editing'
import { readShotTasks, rangeVideos, originalShots } from '../platform/shot-selection'
import { useProductionWatch } from '../platform/production-watch'
import type { WorkItem } from '../platform/production-board'
import { savedSample, selectableSample } from '../platform/shot-samples'
import { shotPreviewOptions } from '../platform/shot-preview-options'
import { callTool } from '../platform/mcp'
import { useHost } from '../platform/host'
import { useOriginalDownload } from '../platform/original-download'
import { ProjectReader, type ProjectOpen, isProjectID } from '../platform/project-reader'
import { projectMenus } from '../platform/project-management'
import { deliveryUploader, uploadAccessDenied } from '../platform/delivery-import'
import { commitID } from '../platform/asset-import'
import { createProjectEditor, verifyEditReadback, type MVAudioChange } from '../platform/project-edit'
import {
  creationAccessHint,
  generationPrompt,
  importedTrack,
  previewSelectable,
  selectedAudio,
  mvAudioObject,
  originalVideoObject,
  mediaKind,
  types,
  workbench,
  workObjects,
  reviewContext,
  type ReviewShots,
  reviewShots,
  type TextSelection,
  type Proposal,
  type WorkbenchChange,
  type WorkbenchDraft,
  type WorkObject,
} from '../platform/workbench'
import { shotFrames } from '../platform/shot-work'
import { shotLookSummary } from '../platform/shot-looks'
import { firstShotChanges, shotPlanFps } from '../platform/shot-order'
import { accessStatus } from '../platform/client'
import { shotNavigation } from '../platform/shot-navigation'
import { shotSummary, stagePreview } from '../platform/drama-presentation'
import DramaShotNav from './drama/DramaShotNav.vue'
import ProductionBoard from './drama/ProductionBoard.vue'
import { projectContentView } from '../platform/project-content'
import { singleFilm } from '../platform/work-structure'
import ProjectCrewProgress from './ProjectCrewProgress.vue'
import WorkbenchAssets from './WorkbenchAssets.vue'
import { slot, candidateText } from '../platform/script-batch'
import { projectAssets, type AssetView, type AssetEntry } from '../platform/workbench-assets'
import ShotCardMedia from './ShotCardMedia.vue'
import {useShotFilms} from '../platform/use-shot-films'
import {projectAspect,originalLabel,personalVideos,rejectedVideos,filmCandidates,filmPreviews,linkedVideo,shotVideo,shotVideoChoices} from '../platform/shot-video'
import DramaEditPanel from './drama/DramaEditPanel.vue'
import ShotRunVideo from './drama/ShotRunVideo.vue'
import ShotPlayback from './ShotPlayback.vue'
import { imageReview } from '../platform/image-review'
import VisibleThumbnail from './VisibleThumbnail.vue'
import { rangeLabel, rangeProblem, rangeText, rangeValue, savedRange } from '../platform/music-range'
import TrackAudition from './TrackAudition.vue'
import MusicUsage from './MusicUsage.vue'
import ProjectMedia from './ProjectMedia.vue'
import ProjectHandoff from './ProjectHandoff.vue'
import ScriptWriting from './ScriptWriting.vue'
import CreativeCutPlayer from './creative/CreativeCutPlayer.vue'
import { cutSources } from '../platform/creative-cut'
import WorkbenchContinuity from './WorkbenchContinuity.vue'
import WorkbenchGeneration from './WorkbenchGeneration.vue'

const props = defineProps<{
  reader: ProjectReader
  page: string
  link: (tab: string, position?: Record<string, string>) => RouteLocationRaw
  focus: string
  suspended?: WorkbenchDraft
  shotDrafts?: Map<string, WorkbenchDraft>
  assetView?: AssetView
  shotVersion?: string
}>()
const emit = defineEmits<{
  resumed: []
  'update:assetView': [AssetView]
  saved: [reader: ProjectReader]
  denied: []
  'update:focus': [string]
}>()
const { appSDK, dashboardHost } = useHost()
const project = computed(() => props.reader.project!)
const category = computed(() => project.value.manifest.category)
const config = computed(() => types[category.value])
const writer = computed(
  () =>
    !project.value.production_phase &&
    project.value.can_write === true &&
    project.value.revision_id === project.value.head_revision_id,
)
const form = computed(() => project.value.manifest.extensions?.['studio.production_format'])
const prompts: Record<string, string> = {
  film: '场景、人物动作、关键镜头和镜头目的',
  short_drama: '本集冲突、人物动作和结尾悬念',
  series: '本集场次、人物关系与前后场衔接',
  short_film: '这一镜的转折、动作和画面落点',
  mv: '乐段、起止时间、拍点与画面变化',
  dance: '舞步、队形、节拍与镜头轨迹',
  ad: '产品、卖点和关键展示动作',
  talk: '口播内容、出镜动作和对应画面',
  song: '曲风、速度、乐器与演唱方式',
  album: '专辑风格、本曲位置与编配',
  score: '使用场景、情绪转折与配器',
  poster: '标题位置、主体、留白和投放规格',
  art: '叙事瞬间、主体与画风',
  photo: '主体、镜头、光线与需要保留的细节',
}
const localTrack = computed(() => importedTrack(project.value))
const placeholder = computed(() => prompts[String(form.value)] || '输入' + config.value.prompt)
const video = computed(() => ['video', 'creative_video', 'ai_short_drama'].includes(category.value))
const script = computed(() => category.value === 'script')
const song = computed(() => category.value === 'music' && form.value === 'song')
const batch = computed(
  () => script.value && (form.value === 'batch' || Object.keys(data.value).some((k) => slot(k))),
)
const candidateFilter = ref('全部')
const context = appSDK.context.get()
const filterKey = JSON.stringify([
  'script-filter',
  context.stationId,
  context.organizationId,
  context.userId,
  project.value.project_id,
])
if (script.value) {
  try {
    const last = window.sessionStorage.getItem(filterKey)
    if (last === '未完成' || last === '入围') candidateFilter.value = last
  } catch {
    /* Filtering can remain local to this view. */
  }
  watch(candidateFilter, (value) => {
    try {
      window.sessionStorage.setItem(filterKey, value)
    } catch {
      /* Optional preference. */
    }
  })
}
const sections = computed(() => config.value.sections.filter(([key]) => !song.value || key !== 'lyrics'))
const data = computed(() => workbench(project.value))
const objects = computed(() => {
  const items = workObjects(props.reader.content || null, data.value, config.value.noun)
  // A collaborator may add the first draft while the initial text is still local.
  if (props.focus === 'main' && !items.some((item) => item.key === 'main')) {
    items.unshift({ key: 'main', name: config.value.noun + ' 1', files: [] })
  }
  if (batch.value) {
    items.sort((a, b) => {
      const left = slot(a.key),
        right = slot(b.key)
      if (!left || !right) return Number(!!left) - Number(!!right)
      return a.key.localeCompare(b.key)
    })
  }
  return items
})
const candidates = computed(() => objects.value.filter((o) => slot(o.key)))
const batchNumbers = computed(() => {
  const groups = new Set(candidates.value.map((o) => o.key.split('/')[1]))
  return new Map([...groups].map((group, i) => [group, i + 1]))
})
// Only formal film shots participate in the same numbering as the board.
const filmNames = computed(() => {
  const names = new Map<string, string>()
  if (category.value === 'creative_video') {
    for (const item of objects.value) {
      if (!item.formal) continue
      const title = item.name === item.position?.shot ? '' : item.name
      names.set(item.key, ['第 ' + (names.size + 1) + ' 镜', title].filter(Boolean).join(' · '))
    }
  }
  return names
})
function draftName(o: { key: string; name: string }) {
  const filmName = filmNames.value.get(o.key)
  if (filmName) return filmName
  const n = batchNumbers.value.get(o.key.split('/')[1])
  return batch.value && n && batchNumbers.value.size > 1 ? '第 ' + n + ' 批 · ' + o.name : o.name
}
const unfinished = computed(() => candidates.value.filter((o) => !candidateText(data.value, o.key)?.trim()))
const shortlisted = computed(() =>
  candidates.value.filter((o) => data.value[o.key]?.shortlist?.value === '入围'),
)
const visibleItems = computed(() => {
  if (!batch.value || candidateFilter.value === '全部') return objects.value
  return candidateFilter.value === '入围' ? shortlisted.value : unfinished.value
})
const shotFiles=computed(()=>new Map(project.value.manifest.files.map(f=>[f.file_id,f])))
const personal = computed(() => {
  const rejected = rejectedVideos(props.reader.content,shotFiles.value)
  return new Map(objects.value.filter(o=>o.formal).map(o=>
    [o.key,personalVideos(project.value,o.key,data.value,shotFiles.value,rejected.get(o.key))]))
})
const previousClips = computed(()=>{
  const prior=new Map<string,{file:string;label:string}>()
  for (const item of objects.value) {
    const clip=personal.value.get(item.key)
    if(!clip?.previous || !clip.previousLabel || data.value[item.key]?.selected?.value===clip.previous)continue
    const pin=data.value[item.key.replace(/^[^/]+/,'frame')]?.adopted
    if(pin?.human && pin.value===shootingFrame(item))prior.set(item.key,{file:clip.previous,label:clip.previousLabel})
  }
  return prior
})
const rangeRows = shallowRef<WorkItem[]>([])
const ranges=computed(()=>rangeVideos(props.reader.content?.ai_short_drama?.episodes ?? [],project.value,rangeRows.value))
const filmVideos = computed(() => {
  const clips=filmCandidates(props.reader.content,shotFiles.value)
  for (const [key,{current,originals}] of personal.value) {
    if (current.length || originals.length) clips.set(key,filmPreviews(clips.get(key),current,originals))
  }
  return clips
})
// Inspect the open revision only. A task ID by itself is not evidence of a movie.
const dramaFilms = computed(() => {
  const clips = new Set<string>()
  const hint = project.value.latest_video_run_id
  const matches: string[] = []
  for (const ep of props.reader.content?.ai_short_drama?.episodes || []) {
    for (const sc of ep.scenes) for (const sh of sc.shots) {
      const key = ['shot',ep.key,sc.key,sh.key].join('/')
      const personalClips = personal.value.get(key)
      if (hint && sh.run_ref?.run_id === hint && linkedVideo(project.value,sh) === hint) matches.push(key)
      if (shotVideo(sh,shotFiles.value) || personalClips?.current.length || personalClips?.originals.length ||
          previousClips.value.has(key) || ranges.value.has(key))
        clips.add(key)
    }
  }
  return { clips, recent: matches.length === 1 ? matches[0] : undefined }
})
const played = ref(new Set<string>())
watch(project, () => played.value.clear(), {flush:'sync'})
const markedShots = computed(() => {
  const {clips,recent} = dramaFilms.value
  const marked = new Set([...clips, ...played.value])
  if (recent) marked.add(recent)
  return marked
})
// Imports have no cross-shot production clock. Use the displayed shot order
// when the normal starting shot is empty, never file or upload order.
const initialFilm = computed(() => {
  if (props.focus || props.page !== 'desk' || !video.value || props.reader.content?.ai_short_drama) return
  return objects.value.find(item => item.formal && (filmVideos.value.get(item.key)?.length || previousClips.value.has(item.key)))?.key
})
const navigation = computed(() => {
  const episodes = props.reader.content?.ai_short_drama?.episodes
  if (!episodes) return
  const nav = shotNavigation(episodes, data.value, props.focus)
  if (!nav || props.focus || props.page !== 'desk') return nav
  const { clips, recent } = dramaFilms.value
  if (clips.has(nav.active.key)) return nav
  const target = clips.values().next().value || recent
  return target ? shotNavigation(episodes, data.value, target) : nav
})
const byKey = computed(() => new Map(objects.value.map(o => [o.key, o])))
const current = computed(() => byKey.value.get(props.focus) ||
  byKey.value.get(navigation.value?.active.key || initialFilm.value || '') || objects.value[0])
watch(() => navigation.value?.active.key, key => {
  if (key && !props.focus && props.page === 'desk') emit('update:focus', key)
}, { immediate: true })
// Legacy workbench entries such as shot/SH003 are independent drafts.
const scopedShot = (key: string) => /^shot\/[^/]+\/[^/]+\/[^/]+$/.test(key)
const looseDrafts = computed(() => objects.value.filter(o => !o.formal && !scopedShot(o.key)))
const panoramaItems = computed(() => navigation.value
  ? [...navigation.value.sample.map(item => byKey.value.get(item.key)!), ...looseDrafts.value]
  : objects.value)
const missingShot = computed(() =>
  !!drama.value && scopedShot(props.focus) && !byKey.value.get(props.focus)?.formal,
)
const boardPosition = computed(() => ({
  view: 'boards', ...byKey.value.get(navigation.value?.active.key || '')?.position,
}))
const fields = computed(() => data.value[current.value.key] || {})
const changes = ref<Record<string, string>>({})
const bases = ref<WorkbenchDraft['bases']>({})
const fileVersions = ref<WorkbenchDraft['files']>({})
const fileVersion = (value: string) =>
  project.value.manifest.files.find((f) => f.file_id === value)?.content_ref.version_id
function fileChanged(field: string) {
  return (
    ['reference', 'selected'].includes(field) &&
    !!changes.value[field] &&
    (!fileVersions.value[field] || fileVersions.value[field] !== fileVersion(changes.value[field]))
  )
}
const needsReview = (field: string) =>
  bases.value[field] !== fields.value[field]?.version || fileChanged(field)
const unresolved = computed(() => Object.keys(changes.value).some(needsReview))
const dirty = computed(() => Object.keys(changes.value).length > 0)
// Validate the visible draft. The host receives only the revision read back after saving.
const generationFields = computed(() => {
  if (!dirty.value) return fields.value
  const draft = { ...fields.value }
  for (const [key, value] of Object.entries(changes.value)) {
    draft[key] = { value, version: '', human: true, file_version: fileVersions.value[key] }
  }
  return draft
})
const media = computed(() => project.value.manifest.files.filter((f) => mediaKind(f.path) !== 'file'))
const shotImagesOnly = computed(() => form.value === 'mv')
const referenceTypes = computed(() =>
  shotImagesOnly.value
    ? 'image/jpeg,image/png,image/webp'
    : 'image/jpeg,image/png,image/webp,audio/mpeg,audio/wav,video/mp4',
)
const references = computed(() =>
  shotImagesOnly.value
    ? media.value.filter(
        (file) => /[.](jpe?g|png|webp)$/i.test(file.path) || file.file_id === read('reference'),
      )
    : media.value,
)
const fileName = (id: string) =>
  project.value.manifest.files.find((f) => f.file_id === id)?.path || '原版本已移出当前修订'
const preview = ref(''),
  compare = ref(''),
  skill = ref(''),
  note = ref(''),
  busy = ref(false),
  conflict = ref(false)
const generating = ref(false)
const selection = ref<TextSelection>()
function selectText(e: Event) {
  const el = e.target as HTMLTextAreaElement
  const start = el.selectionStart,
    end = el.selectionEnd,
    text = el.value.slice(start, end)
  selection.value = text.trim() ? { start, end, text } : undefined
}
const editor = createProjectEditor(appSDK, window.localStorage, project.value.project_id)
function pendingWork() {
  const edits = editor.pending()?.request.changes
  return !!(edits?.workbench || edits?.set_mv_audio)
}
const recovery = ref(pendingWork())
const drama = computed(() =>
  category.value === 'ai_short_drama'
    ? projectContentView(project.value, props.reader.content)?.ai_short_drama
    : undefined,
)
function stageLink({ tab, view, episode, scene, shot }: Record<string, string | undefined>) {
  const position: Record<string, string> = {}
  if (view) position.view = view
  if (episode) position.episode = episode
  if (scene) position.scene = scene
  if (shot) position.shot = shot
  return props.link(tab || 'production', position)
}
const menu = computed(() =>
  projectMenus(category.value).filter((m) =>
    drama.value
      ? ['location', 'wardrobe', 'prop', 'sound', 'music', 'continuity'].includes(m.key)
      : !['desk', 'references', 'files', 'runs'].includes(m.key),
  ),
)
const labels = computed<Record<string, string>>(() =>
  Object.fromEntries([
    ['prompt', config.value.prompt],
    ['idea', '故事起点'],
    ['source', '原作片段'],
    ['reference', '参考资料'],
    ['candidate', '最近预览'],
    ['selected', '选用版本'],
    ['requirement', '本次要求'],
    ['continuity', '检查前后镜'],
    ['check_request', '检查要求'],
    ['revision_request', '修改要求'],
    ['redraw_range', '副歌选段'],
    ['plan', '导演安排'],
    ['priority', '关键镜 · 优先理由'],
    ['first', '首拍安排'],
    ['generation', '生成任务'],
    ['final', '剧本定稿'],
    ['title', '名称'],
    ['direction', '固定条件与可变方向'],
    ['shortlist', '入围状态'],
    ...config.value.sections,
  ]),
)
const firstScope = computed(() => {
  const pos = current.value.position
  if (!pos?.shot || !['creative_video', 'ai_short_drama'].includes(category.value)) return []
  return objects.value.filter(o => o.position?.shot && o.position.episode === pos.episode &&
    o.position.scene === pos.scene).map(o => o.key)
})
const previousFirst = computed(() => firstScope.value
  .filter(k => k !== current.value.key && data.value[k]?.first?.value === '1')
  .map(k => k.split('/').at(-1)).join('、'))
const proposals = computed(() =>
  Object.entries(fields.value).flatMap(([field, f]) =>
    (f.suggestions || []).map((s) => ({
      field,
      s,
      old:
        s.base !== f.version ||
        (field === 'first' && (!firstScope.value.length || !['1', ''].includes(s.value))) ||
        (field === 'selected' && (!selectable(s.value) || fileVersion(s.value) !== s.file_version)),
    })),
  ),
)
const requestField = computed(() =>
  ['检查前后镜', '补拍这一镜'].includes(skill.value)
    ? skill.value === '补拍这一镜'
      ? 'retake'
      : 'continuity'
    : skill.value === '导演安排' || script.value
      ? 'requirement'
      : skill.value === config.value.skills[0][0]
        ? 'revision_request'
        : 'check_request',
)
const read = (field: string) => changes.value[field] ?? fields.value[field]?.value ?? ''
watch([() => current.value.key, () => read('prompt')], () => {
  selection.value = undefined
})
const selected = computed(() => read('selected'))
const outputKind = computed(() => (video.value ? 'video' : category.value === 'music' ? 'audio' : 'image'))
const selectable = (id: string) => previewSelectable(project.value, data.value, current.value.key, id)
const previewMatchesKind = computed(
  () => preview.value && mediaKind(fileName(preview.value)) === outputKind.value,
)
const continuity = ref<InstanceType<typeof WorkbenchContinuity>>()
const reviewRows = shallowRef<WorkItem[]>()
// The same production snapshot supplies every member of a combined take.
const rangeProject = computed(() => (props.page==='desk' || props.page==='panorama') &&
  navigation.value && project.value.can_write && project.value.revision_id===project.value.head_revision_id &&
  project.value.manifest.files.some(f=>mediaKind(f.path)==='video') ? project.value : undefined)
let requestRanges:AbortController | undefined
function acceptRows(rows:WorkItem[]) {
  requestRanges?.abort()
  if(rangeProject.value) rangeRows.value=rows
}
async function loadRanges() {
  const owner=rangeProject.value
  if (!owner || props.page!=='desk' || pagePaused.value) return
  requestRanges?.abort()
  const op=requestRanges=new AbortController()
  try {
    const rows=await readShotTasks(props.reader,op.signal)
    if (!op.signal.aborted && owner===rangeProject.value) rangeRows.value=rows ?? []
  } catch {
    if(!op.signal.aborted) rangeRows.value=[]
  }
}
const pagePaused=useProductionWatch(loadRanges,()=>requestRanges?.abort(),false)
watch([rangeProject,()=>props.page],()=>{
  requestRanges?.abort()
  rangeRows.value=[]
  void loadRanges()
})
const checking = computed(() => skill.value === '检查前后镜' || skill.value === '补拍这一镜')
const checkDrama = computed(() => checking.value && !!props.reader.content?.ai_short_drama && !!current.value.position?.shot)
const shotReview = computed<ReviewShots | undefined>(() => {
  if (!video.value) return
  const base = reviewShots(props.reader.content, current.value, project.value, data.value)
  const pos = current.value.position
  const episodes = props.reader.content?.ai_short_drama?.episodes
  const tasks = reviewRows.value
  if (!checkDrama.value || !tasks || !episodes || !pos?.shot) return base
  const {revision_id, manifest} = project.value
  if (!tasks.some(row => row.phase === 'selected' && row.production_revision_id === revision_id)) return base
  const group = editingSources(episodes, manifest.files, tasks, revision_id).find(g => g.episode.key === pos.episode)
  const picked = group && editNeighbours(group, pos.scene, pos.shot)
  if (!picked) return base
  // Only an unselected shot may use a workbench preview. Never hide a conflicting decision.
  for (const clip of [picked.previous, picked.current, picked.next]) {
    if (!clip || clip.keys.length > 1) continue
    const choice = data.value[['shot', pos.episode, pos.scene, clip.key].join('/')]?.selected
    const manual = choice?.human && choice.file_version
      ? manifest.files.find(f => f.file_id === choice.value && f.content_ref.version_id === choice.file_version)
      : undefined
    const video = manual && mediaKind(manual.path) === 'video' ? manual : undefined
    if (clip.issue === unselectedTake) {
      clip.file = video
      clip.issue = ''
    } else if (clip.file && video && video.file_id !== clip.file.file_id) {
      clip.file = undefined
      clip.issue = '有不同选用记录，请核对本镜'
    }
  }
  return picked
})
const reviewConflict = computed(() => [shotReview.value?.previous, shotReview.value?.current, shotReview.value?.next].some(clip => clip?.issue))
const reviewFile = computed(() => checkDrama.value && reviewRows.value ? shotReview.value?.current.file : undefined)
const shotOptions = computed(() => {
  const options=shotPreviewOptions(project.value, props.reader.content, current.value, data.value, reviewFile.value?.file_id)
  const group=ranges.value.get(current.value.key)
  group?.forEach(({key,label,file,selected},index)=>{
    const suffix=selected ? ' · 已选用' : group.length>1 ? ' · 候选 '+(index+1) : ' · 候选'
    options?.set(key,{file,selected,label:label+suffix})
  })
  return options
})
const canSelect = computed(() => previewMatchesKind.value && selectable(preview.value))
watch(
  () => [current.value.key, fields.value.candidate?.file_version] as const,
  ([key, version], [before, oldVersion]) => {
    if (version && key === before && version !== oldVersion && !current.value.formal && !shotOptions.value)
      preview.value = fields.value.candidate.value
  },
)
const fromProductionVersion = !!props.shotVersion && current.value.key === props.focus
if (fromProductionVersion && shotOptions.value) {
  preview.value = [...shotOptions.value].find(([, item]) => item.version === props.shotVersion)?.[0] || 'version:missing'
}
function previewTake(file: string) {
  // The player emits a file ID. The version picker uses a distinct key for each take.
  preview.value = file === reviewFile.value?.file_id ? '' :
    [...(shotOptions.value || [])].find(([, item]) => item.file === file)?.[0] || file
}
const shownVersion = computed(() => shotOptions.value?.get(preview.value))
const missingVersion = computed(() => !!shotOptions.value && /^(version|range):/.test(preview.value) && !shownVersion.value)
const filmShot = computed(() => video.value && !navigation.value && !!current.value.formal)
const shooting = computed(() => !!navigation.value || filmShot.value)
const available = computed(() => {
  if (shotOptions.value) return [...new Set([...shotOptions.value.values()].map(item => item.file))]
  const ids = new Set(media.value.map(f => f.file_id))
  if (filmShot.value) {
    const clips = new Set(filmVideos.value.get(current.value.key))
    return [...new Set([...current.value.files.filter(id => ids.has(id) && (mediaKind(fileName(id)) === 'image' || clips.has(id))),
      ...(personal.value.get(current.value.key)?.history || []), ...(personal.value.get(current.value.key)?.originals || [])])]
  }
  return [...new Set([...current.value.files.filter(id => ids.has(id)), ...ids])]
})
const continuePosition = computed(() => {
  const version = shownVersion.value?.version
  return version ? { ...current.value.position, version } : current.value.position || {}
})
const pictureViews = computed(() => {
  if (category.value !== 'image') return
  const works = new Map(props.reader.content?.image?.works.map(w => ['image/' + w.key, w]))
  const review = imageReview(project.value)
  return new Map(objects.value.map(o => [o.key, review(data.value[o.key] || {}, works.get(o.key))]))
})
const pictures = computed(() => pictureViews.value?.get(current.value.key))
// Use only verified outputs of this shot. A reference may be inspected separately.
function shotFor(item: WorkObject){
  return props.reader.content?.ai_short_drama?.episodes.find(ep => ep.key === item.position?.episode)
    ?.scenes.find(scene => scene.key === item.position?.scene)?.shots.find(shot => shot.key === item.position?.shot)
}
function shootingFrame(item: WorkObject){
  const shot=shotFor(item)
  if(shot){
    const pin=data.value[item.key.replace(/^shot\//,'frame/')]?.adopted
    const frames=shotFrames(shot,shotFiles.value,pin)
    return frames.length===1 ? frames[0].file : undefined
  }
  return props.reader.content?.creative_video?.shots.find(t=>t.key===item.position?.shot)?.storyboard_file_id ??
    props.reader.content?.video?.storyboards.find(t=>t.key===item.position?.item)?.image_file_id
}
const firstFrame=computed(()=>shootingFrame(current.value))
const personalFrame=computed(()=>{
  if (!shooting.value || !writer.value || !firstFrame.value || !current.value.formal) return
  const pin=data.value[current.value.key.replace(/^[^/]+\//,'frame/')]?.adopted
  if (pin?.human && pin.value===firstFrame.value && pin.file_version===fileVersion(pin.value)) return pin
})
const shotSeconds=computed(()=>{
  const item=current.value
  const planned=props.reader.content?.creative_video?.shots.find(t=>t.key===item.position?.shot)?.planned_frames
  return shotFor(item)?.duration_seconds || (planned ? planned / shotPlanFps :
    props.reader.content?.video?.storyboards.find(t=>t.key===item.position?.item)?.duration_seconds)
})
const reviewedProject=computed(()=>category.value==='creative_video' && /^shot\/[^/]+$/.test(current.value.key) &&
  project.value.can_write && project.value.revision_id===project.value.head_revision_id &&
  ['preview','approved','submitted'].includes(project.value.production_phase||''))
const shootStatus=ref(''), checkAttempt=ref(false), retryShoot=ref(false)
type ShotInfo = {model:string;seconds:number;prompt:string;pending:boolean;status:string;frameFile:string;frameVersion:string}
const shotInfo=ref<ShotInfo>()
const frameReady=ref(false)
const needsFrame=computed(()=>!checkAttempt.value && shotInfo.value?.status!=='submitted' && !frameReady.value)
watch([firstFrame,()=>current.value.key,()=>personalFrame.value?.file_version || project.value.revision_id,skill,()=>props.page],()=>{frameReady.value=false})
const shootHint=computed(()=>{
  if (shootStatus.value) return shootStatus.value
  if (!project.value.can_write || project.value.revision_id!==project.value.head_revision_id) return '只读'
  switch (project.value.production_phase) {
    case 'planned': return '已排好镜头，等待本镜拍摄稿。'
    case 'failed': return '拍摄未成功，需核对原任务。'
    case 'archived': return filmVideos.value.has(current.value.key) ? '' : '本镜尚未收到视频。'
    case 'cut': return '已进入剪辑。'
  }
  if (shooting.value && !firstFrame.value && !project.value.manifest.files.some(f=>f.path.startsWith('Production/'))) return '请先在分镜中为本镜采用一张图片。'
  if (category.value==='ai_short_drama') return firstFrame.value ? '' : '请在分镜中采用本镜图片。'
  if (category.value==='video') return '旧版项目暂不能直接拍摄。可保存本镜要求。'
  return '本镜暂无可核对的拍摄稿。可保存拍摄要求。'
})
watch([reviewedProject,()=>current.value.key,project,firstFrame,()=>props.page],async(_,__,cleanup)=>{
  shootStatus.value=''
  checkAttempt.value=retryShoot.value=false
  shotInfo.value=undefined
  if(!reviewedProject.value || props.page!=='desk')return
  const op=new AbortController()
  cleanup(()=>op.abort())
  shootStatus.value='正在核对本镜拍摄稿…'
  try {
    const info=await appSDK.capabilities.call('project.creation',{
      action:'shoot_info',medium:'video',object:current.value.key,projectId:project.value.project_id,revisionId:project.value.revision_id
    },{signal:op.signal}) as ShotInfo
    if(op.signal.aborted)return
    if(info?.status==='other_shot'){
      shootStatus.value='当前拍摄稿属于另一镜，本镜尚未签发。'
      return
    }
    if(!info?.model || !info.prompt || !Number.isInteger(info.seconds) || info.status!==project.value.production_phase ||
       typeof info.pending!=='boolean')throw Error('INVALID_SHOT')
    if(!firstFrame.value || info.frameFile!==firstFrame.value || !info.frameVersion ||
       info.frameVersion!==fileVersion(firstFrame.value)){
      shootStatus.value='首帧与当前分镜不一致，请重新核对拍摄稿。'
      retryShoot.value=true
      return
    }
    shotInfo.value=info
    checkAttempt.value=info.pending
    shootStatus.value=''
  } catch {
    if(op.signal.aborted)return
    shootStatus.value='暂时无法核对本镜拍摄稿。'
    retryShoot.value=true
  }
},{immediate:true})
async function shoot(){
  const info=shotInfo.value
  if(!info || needsFrame.value || generating.value || dirty.value || busy.value || retryShoot.value)return
  const object=current.value.key, {project_id:projectId,revision_id:revisionId}=project.value
  const action=info.status==='preview'?'shoot_approve':checkAttempt.value || info.status==='submitted'?'shoot_status':'shoot'
  generating.value=true
  try{
    const result=await appSDK.capabilities.call('project.creation',{projectId,revisionId,object,medium:'video',action}) as {status:string}
    if(!alive || info!==shotInfo.value)return
    if(result.status==='cancelled'){shootStatus.value='已取消，未提交。';return}
    if(result.status==='reviewed' || result.status==='archived' || result.status==='submitted' || result.status==='failed'){
      retryShoot.value=true
      shootStatus.value='请刷新核对最新进度。'
      await refresh()
      return
    }
    if(action==='shoot_approve')throw Error('INVALID_REVIEW')
    checkAttempt.value=result.status!=='approved'
    if(result.status==='approved'){shootStatus.value='未提交，可重新核对费用。';return}
    shootStatus.value=['accepted','running','collecting'].includes(result.status)?'已受理，正在拍摄。':'请核对原任务，未重复提交。'
  }catch{
    if(alive && info===shotInfo.value){
      retryShoot.value=true
      shootStatus.value='未能核对结果，请刷新确认。'
      await refresh()
    }
  }finally{generating.value=false}
}
// Video writes a new Project revision when the approved attempt is submitted
// and another when it is archived. Never repeat approval or submission here.
const watchingMovie = ref(false)
watch([() => current.value.key, project, () => props.page], () => { watchingMovie.value=false })
watch(() => checkAttempt.value && !retryShoot.value && !generating.value && !busy.value &&
    !pagePaused.value && !watchingMovie.value && !preview.value && !compare.value && !skill.value &&
    !dirty.value ? shotInfo.value : undefined, (info, _, cleanup) => {
  if (!info || info.status==='preview') return
  const original = project.value
  const shot = current.value.key.slice(5)
  const frame = shotFiles.value.get(info.frameFile)
  const draft = frame?.path.split('/')[2]
  if (!draft || !isProjectID(draft) || frame?.path!=='Production/'+shot+'/'+draft+'/start.png') return
  const root = 'Production/'+shot+'/'+draft+'/'
  let stopped = false, checks = 0
  let next: ProjectReader | undefined
  const check = async () => {
    try {
      const head = await callTool<ProjectOpen>('project.open', {project_id:original.project_id}, original.project_id)
      if (stopped) return
      if (head.project_id!==original.project_id || !head.can_write || head.revision_id!==head.head_revision_id) return
      if (head.revision_id===original.revision_id || head.production_phase==='submitted') {
        if (++checks<12) timer=setTimeout(check, checks<3 ? 4000 : 10000)
        return
      }
      const failed = head.production_phase==='failed'
      if (!failed && head.production_phase!=='archived') return
      const receipt = head.manifest.files.find(f=>f.path===root+(failed?'failed.json':'take.mp4'))
      if (!receipt || original.manifest.files.some(f=>f.file_id===receipt.file_id)) return
      next = new ProjectReader(original.project_id, head.revision_id)
      await next.load()
      if (stopped || !next.project?.can_write || next.project.head_revision_id!==head.revision_id ||
          next.project.production_phase!==head.production_phase) return
      const film = next.content?.creative_video
      const board = film?.shots.find(s=>s.key===shot)
      if (!board || board.storyboard_file_id!==info.frameFile ||
          next.file(info.frameFile).content_ref.version_id!==info.frameVersion ||
          next.file(receipt.file_id).content_ref.version_id!==receipt.content_ref.version_id) return
      if (!failed && (!board.take_keys.includes(draft) || !film?.takes.some(t=>t.key===draft &&
          t.shot_key===shot && t.file_id===receipt.file_id && t.status==='candidate'))) return
      const reader=next
      next=undefined
      emit('saved',reader)
      if (!failed) preview.value=receipt.file_id
    } catch {
      // A manual lookup remains available even when the read side is offline.
    } finally { next?.dispose() }
  }
  let timer = setTimeout(check, 4000)
  cleanup(() => { stopped=true; clearTimeout(timer); next?.dispose() })
})
function runFor(item:WorkObject,id?:string){
  if(!item.formal || !item.position?.shot || (id && mediaKind(fileName(id))==='video'))return
  return linkedVideo(project.value,shotFor(item))
}
function defaultShotMedia(item: WorkObject, options: ReturnType<typeof shotPreviewOptions>) {
  if (!options) return
  const choices = [...options.values()]
  const take = reviewShots(props.reader.content, item, project.value, data.value).current.file
  const candidate = data.value[item.key]?.candidate
  const frame = shotFor(item)
  if (!frame) return
  const valid = new Set(choices.map(o => o.file))
  const path = (id: string) => valid.has(id) ? fileName(id) : undefined
  const group = ranges.value.get(item.key)
  if (group?.[0].selected) return group[0].file
  const clips=personal.value.get(item.key)
  if (clips?.current.length && !frame.selected_result_file_id && !take) return clips.current[0]
  const movie = shotVideo(frame,shotFiles.value,take?.file_id)
  if (movie) return movie
  if (clips?.current.length) return clips.current[0]
  if (candidate?.file_version && candidate.file_version === fileVersion(candidate.value) && valid.has(candidate.value) && !clips?.history.includes(candidate.value) &&
      mediaKind(fileName(candidate.value))==='video' &&
      !frame.versions?.some(v=>v.purpose==='shot_video' && v.file_refs.some(r=>r.file_id===candidate.value))) return candidate.value
  if (group?.length) return group[0].file
  if (clips?.originals.length) return clips.originals[0]
  const previous=previousClips.value.get(item.key)
  if(previous && !linkedVideo(project.value,frame))return previous.file
  const selectedFrame = shootingFrame(item)
  if (selectedFrame) return selectedFrame
  // Ambiguous or broken selections cannot silently turn another image into the shooting frame.
  if (data.value[item.key.replace(/^shot\//,'frame/')]?.adopted?.human || frame.image_file_id ||
      frame.selected_versions?.some(s=>s.purpose==='keyframe' || s.purpose==='storyboard')) return
  return stagePreview(frame, 'boards', path).fileId || undefined
}
const covers = computed(() => new Map(panoramaItems.value.filter(o => o.formal && navigation.value).map(o => [
  o.key, defaultShotMedia(o, shotPreviewOptions(project.value, props.reader.content, o, data.value)),
])))
function cover(item: WorkObject) {
  if (pictureViews.value) return pictureViews.value.get(item.key)?.initial
  if (navigation.value && item.formal) {
    if (covers.value.has(item.key)) return covers.value.get(item.key)
    return defaultShotMedia(item, shotPreviewOptions(project.value, props.reader.content, item, data.value))
  }
  return filmVideos.value.get(item.key)?.[0] || previousClips.value.get(item.key)?.file || (item.formal && video.value
    ? item.files.find(id => mediaKind(fileName(id)) === 'image') : item.files[0])
}
const shotCaption = computed(() => {
  const nav = navigation.value
  if (!nav || !current.value.formal || !drama.value) return ''
  const shot = nav.active.shot
  return [read('camera'), shot.duration_seconds && shot.duration_seconds + ' 秒',
    changes.value.board ?? fields.value.board?.value ?? shotSummary(shot.overview, drama.value)]
    .filter(Boolean).join(' · ')
})
const extractLook = computed(() => category.value === 'image' && skill.value === '提取造型和光线')
const lookSource = computed(() => extractLook.value && !dirty.value ? pictures.value?.reference : undefined)
function filmSource(item: WorkObject) {
  const shot = shotFor(item)
  if (!shot) return {key:item.key,ids: filmVideos.value.get(item.key) || []}
  const {ids} = shotVideoChoices(shot,shotFiles.value)
  const run = linkedVideo(project.value,shot)
  const excluded = (shot.versions || []).flatMap(v => v.file_refs.filter(r => r.purpose === 'video').map(r => r.content_ref?.version_id))
  for (const id of shot.reference_file_ids || []) {
    const ref = shotFiles.value.get(id)?.content_ref
    if (ref) excluded.push(ref.version_id)
  }
  const clips=personal.value.get(item.key)
  if (clips) for (const id of clips.current) if (!ids.includes(id)) ids.push(id)
  const candidate = data.value[item.key]?.candidate
  if (candidate?.file_version && !clips?.history.includes(candidate.value) && candidate.file_version === fileVersion(candidate.value) &&
      mediaKind(fileName(candidate.value)) === 'video' && !excluded.includes(candidate.file_version) && !ids.includes(candidate.value))
    ids.push(candidate.value)
  const combined=ranges.value.get(item.key)
  for (const take of combined ?? []) if(!ids.includes(take.file)) ids.push(take.file)
  const fallback = cover(item)
  // A task ID alone must not hide an imported movie. Compare only the
  // verified receipt, never the upload time of the personal copy.
  const imported = !!run && !ids.length && !!fallback && fallback === clips?.originals[0]
  if (imported) ids.push(fallback)
  return {key:item.key,ids,run,excluded,fallback,imported,ranges:combined?.map(({file,label})=>({file,label}))}
}
const cardSources = computed(() => new Map(props.page === 'panorama' && video.value ?
  panoramaItems.value.filter(o => o.formal).map(o => [o.key,filmSource(o)]) : []))
const deskSource = computed(() => props.page === 'desk' && shooting.value && current.value.formal ? filmSource(current.value) : undefined)
const inSequence = ref(false)
const { latest, extra:extraFilm, waiting, pending, hold, showLatest } = useShotFilms(
  () => project.value, () => shotFiles.value, () => deskSource.value,
  () => !!preview.value || checking.value || dirty.value || !!compare.value || inSequence.value,
)
function openLatest() {
  showLatest()
  preview.value = ''
}
const previousFile = computed(()=>{
  if (props.page!=='desk' || !shooting.value || checking.value ||
      deskSource.value?.ids.length || deskSource.value?.run) return
  return previousClips.value.get(current.value.key)?.file
})
// The empty value returns to automatic playback. Resolve it independently
// of the current preview so the menu stays stable while comparing takes.
const defaultFile = computed(() => {
  if (reviewConflict.value || reviewFile.value) return reviewFile.value?.file_id
  if (previousFile.value) return previousFile.value
  if (!checking.value && latest.value && latest.value !== 'run') return latest.value
  return shotOptions.value ? defaultShotMedia(current.value, shotOptions.value) : cover(current.value)
})
const defaultRun = computed(() => !checking.value && (latest.value === 'run'
  ? extraFilm.value?.run : runFor(current.value,defaultFile.value)))
const visibleMedia = computed(() =>
  missingVersion.value ? undefined :
  shownVersion.value ? shownVersion.value.file :
  shotOptions.value ? defaultFile.value :
  filmShot.value ? (available.value.includes(preview.value) ? preview.value : defaultFile.value) :
  pictures.value ? (available.value.includes(preview.value) ? preview.value : pictures.value.initial) :
  [preview.value, filmVideos.value.get(current.value.key)?.[0] || '', shotReview.value?.current.file?.file_id || '', selected.value,
    read('candidate'), ...current.value.files, read('reference')].find((id) =>
    available.value.includes(id),
  ),
)
const playingRange=computed(()=>{
  if (checking.value || !visibleMedia.value) return
  const group=ranges.value.get(current.value.key)
  if(preview.value)return group?.find(t=>t.key===preview.value)
  return group?.find(t=>t.file===visibleMedia.value)
})
const originals=computed(()=>{
  const row=playingRange.value?.row
  if(!row?.episode_key || !row.scene_key)return
  const clips=originalShots(props.reader.content!.ai_short_drama!.episodes,project.value,rangeRows.value,row.episode_key,row.scene_key)
  return row.shot_keys?.map(key=>clips.get(key) ?? {key,file:undefined})
})
const playingRun = computed(() => preview.value === 'run' && !checking.value
  ? extraFilm.value?.run : !preview.value ? defaultRun.value : undefined)
const filmChoices = computed(() => {
  if (!shotOptions.value && !filmShot.value) return []
  const clips = personal.value.get(current.value.key)
  const ids = new Set([...(deskSource.value?.ids ?? []), ...(clips?.history ?? []), ...(clips?.originals ?? [])])
  const main = defaultRun.value ? 'run' : defaultFile.value
  const selected = shotReview.value?.current.file?.file_id
  const newest = !checking.value && !deskSource.value?.imported && latest.value
  const primaryRange = ranges.value.get(current.value.key)?.find(r => r.file === main)
  const fixed = (file?:string) => file && (shotFiles.value.get(file)?.content_ref.version_id || file)
  const selectedVersion = fixed(selected)
  const newestVersion = fixed(newest || undefined)
  const rows: {key:string; label:string; primary:boolean}[] = []
  const seen = new Set<string>()
  let index = 0
  function add(key:string, file:string, title?:string, chosen=false) {
    const primary = file === main && (!primaryRange || key === primaryRange.key) && !rows.some(r => r.primary)
    const pos = clips?.originals.indexOf(file) ?? -1
    const adopted = chosen || selectedVersion === fixed(file)
    const name = title || (pos >= 0 ? originalLabel(pos) : '')
    const status = file === reviewFile.value?.file_id ? '本次用片'
      : fixed(file) === newestVersion ? '最新视频' : file === previousClips.value.get(current.value.key)?.file ? '上一版视频' : ''
    const label = [status, name, adopted && !key.startsWith('range:') && '已选用'].filter(Boolean).join(' · ')
    rows.push({key, primary, label: label || '视频 ' + (++index)})
  }
  if (defaultRun.value) add('run','run',newest === 'run' ? '' : '本镜回片')
  const options = shotOptions.value
  // Prefer the actual playback key when another file aliases the same original.
  const keys = options ? [...options.keys()] : available.value
  const preferred = primaryRange?.key ?? main
  const ordered = preferred && keys.includes(preferred) ? [preferred,...keys.filter(k => k !== preferred)] : keys
  for (const key of ordered) {
    const item = options?.get(key)
    const file = item?.file || key
    const range = key.startsWith('range:')
    if ((!ids.has(file) && file !== reviewFile.value?.file_id) || mediaKind(fileName(file)) !== 'video') continue
    if (item?.version && !item.movie) continue
    // Keep distinct production versions and ranges navigable even when they reuse a file.
    const version = fixed(file)!
    if (!range && !item?.version && seen.has(version)) continue
    seen.add(version)
    add(key,file,range ? item?.label : item?.movie,item?.selected)
  }
  if (!defaultRun.value && extraFilm.value && !checking.value) add('run','run','本镜回片')
  // An explicit production link keeps its version context, including two
  // plans that share a frame. Ordinary shooting never lists stills as takes.
  if (options && (fromProductionVersion || missingVersion.value)) {
    for (const [key,item] of options) {
      if (item.version && !rows.some(r => r.key === key)) rows.push({key,label:item.label,primary:false})
    }
  }
  if (!rows.some(r => r.primary) && (rows.length || missingVersion.value)) {
    rows.unshift({key:'',primary:true,label:'本镜预览'})
  }
  return rows
})
const filmChoice = computed({
  get: () => filmChoices.value.some(r => r.primary && r.key === preview.value) ? '' : preview.value,
  set: (key:string) => { preview.value = key },
})
const runPoster = computed(() => {
  const file = firstFrame.value || visibleMedia.value
  return file && mediaKind(fileName(file)) === 'image' ? file : undefined
})
const chosenFile = computed(() => {
  const chosen = fields.value.selected
  if (!chosen?.value || !chosen.file_version || !chosen.human) return
  return media.value.find(
    (f) =>
      f.file_id === chosen.value &&
      f.content_ref.version_id === chosen.file_version &&
      mediaKind(f.path) === outputKind.value,
  )
})
const { downloading, downloadProblem, downloadOriginal, cancelDownload } = useOriginalDownload(() =>
  emit('denied'),
)
watch([chosenFile, () => props.reader, () => current.value.key], cancelDownload)
const assetRows = computed(() =>
  projectAssets(project.value, props.reader.content, data.value, objects.value),
)
const fileLabels = computed(
  () =>
    new Map(
      assetRows.value.flatMap((row) =>
        row.file && row.generatedPath ? [[row.file.file_id, row.title] as const] : [],
      ),
    ),
)
const audioLabel = computed(() => {
  const file = chosenFile.value
  if (category.value !== 'music' || !file) return
  const name = current.value.name
  // A generated title may describe another song that shares the same file.
  const label = fileLabels.value.has(file.file_id)
    ? [file.path.split('.').pop()?.toUpperCase(), file.content_ref.version_id.slice(-6)].join(' · ')
    : fileName(file.file_id)
  return [name, label].join(' · ')
})
const fileLabel = (id: string) =>
  id === chosenFile.value?.file_id && audioLabel.value && fileLabels.value.has(id)
    ? audioLabel.value
    : fileLabels.value.get(id) || fileName(id)
const router = useRouter()
const referenceTarget = computed(() =>
  writer.value &&
  !script.value &&
  !formal.value &&
  !busy.value &&
  !generating.value &&
  !dirty.value &&
  !conflict.value &&
  !recovery.value
    ? current.value.name
    : undefined,
)
const pendingReference = ref<{ file: string; previous: string }>()
watch(
  () => changes.value.reference,
  (id) => {
    if (pendingReference.value?.file !== id) pendingReference.value = undefined
  },
)
function cancelReference() {
  const before = pendingReference.value
  if (!before || busy.value || recovery.value || conflict.value) return
  delete changes.value.reference
  delete bases.value.reference
  delete fileVersions.value.reference
  if (preview.value === before.file) preview.value = before.previous
  pendingReference.value = undefined
  note.value = ''
}
async function reuseImage(row: AssetEntry) {
  const file = row.file
  if (
    !referenceTarget.value ||
    !file ||
    mediaKind(file.path) !== 'image' ||
    !references.value.some((f) => f.file_id === file.file_id) ||
    row.version !== fileVersion(file.file_id) ||
    file.file_id === read('reference')
  )
    return
  const revision = project.value.revision_id,
    key = current.value.key
  if (await router.push(props.link('desk'))) return
  await nextTick()
  if (
    !alive ||
    props.page !== 'desk' ||
    !referenceTarget.value ||
    current.value.key !== key ||
    revision !== project.value.revision_id ||
    row.version !== fileVersion(file.file_id)
  )
    return
  skill.value = ''
  pendingReference.value = { file: file.file_id, previous: preview.value }
  preview.value = file.file_id
  edit('reference', file.file_id)
  note.value = '仅修改「' + current.value.name + '」的参考。保存后生效。'
}
async function openAssetUse(key: string, fileId?: string) {
  choose(key)
  await nextTick()
  if (!alive || current.value.key !== key) return
  if (fileId && available.value.includes(fileId)) preview.value = fileId
}
const appearances = computed(() => shotLookSummary(props.reader.content?.ai_short_drama, current.value.position))
const basis = computed(() => generationPrompt(category.value, key =>
  shotCaption.value && (key === 'camera' || key === 'board') ? '' : read(key),
).trim())
const second = computed(() => objects.value.find((o) => o.key === compare.value))
const secondFile = computed(() => second.value && cover(second.value))
const generationMedium = computed(() => (video.value ? 'video' : category.value))
const formal = computed(
  () =>
    video.value &&
    (current.value.formal ||
      project.value.manifest.domain_documents.some((d) => d.document_type === 'project-content')),
)
const audition = computed(
  () =>
    category.value === 'music' && visibleMedia.value && mediaKind(fileName(visibleMedia.value)) === 'audio',
)
const otherTrack = computed(() =>
  category.value === 'music' && secondFile.value && mediaKind(fileName(secondFile.value)) === 'audio'
    ? second.value : undefined,
)
const listeningFile = computed(() => otherTrack.value ? secondFile.value : audition.value ? visibleMedia.value : undefined)
const secondText = computed(() => {
  const item = second.value
  if (!item) return ''
  const lyrics = category.value === 'music' && data.value[item.key]?.lyrics?.value
  return lyrics || candidateText(data.value, item.key) || item.description
})
const showSecond = computed(() => !!second.value && (!otherTrack.value || !!secondText.value))
const trackPlayer = ref<InstanceType<typeof TrackAudition>>()
const redraw = computed(() => category.value === 'music' && skill.value === '重做副歌')
const storedRange = computed(() => category.value === 'music' ? savedRange(fields.value, chosenFile.value) : undefined)
const rangeState = computed(() => {
  if (!redraw.value) return
  if (otherTrack.value) return { message: '请先返回本曲核对选段。' }
  const source = chosenFile.value, playing = trackPlayer.value?.selection, old = storedRange.value
  const problem = rangeProblem(source, playing)
  if (problem || !source || !playing) return { message: problem }
  const text = rangeText(playing)
  if (!read('revision_request').trim()) return { message: text + ' · 请填写本段修改要求。' }
  if (!changes.value.revision_request && !fields.value.revision_request?.human)
    return { message: '请先核对并填写本段修改要求。' }
  if (Object.keys(changes.value).some(k => k !== 'revision_request'))
    return { message: '请先保存其他修改，再确认本段。' }
  if (!dirty.value && old && old.start === playing.start && old.end === playing.end)
    return { message: '已保存 · ' + text, ready: true }
  const value = rangeValue(source, playing, fields.value, !!changes.value.revision_request)
  return { message: '本次选段 · ' + text, value }
})
const rangeEdit = computed(() => writer.value && rangeState.value?.value)
function saveInput() {
  const ops = edits()
  if (rangeEdit.value) ops.push({
    object: current.value.key, field: 'redraw_range', action: 'edit',
    base: fields.value.redraw_range?.version, value: rangeEdit.value,
  })
  if (ops.length) void save(ops)
}
const reviewHost = ref<HTMLElement>()
const playableFile = ref('')
const sampleSelected = computed(() => {
  const pin = fields.value.selected
  const content = props.reader.content
  return !!(content && pin?.human && pin.file_version && pin.file_version === fileVersion(pin.value) &&
    savedSample(content, current.value.key, pin.value, pin.version))
})
const sampleToSelect = computed(() => {
  const file = visibleMedia.value
  if (!personalFrame.value || !file || file !== playableFile.value || playingRun.value || playingRange.value ||
      checking.value || inSequence.value || !playback.value || !selectableSample(project.value, props.reader.content, current.value.key, file)) return
  return { object:current.value.key, field:'selected', action:'edit' as const, value:file, base:fields.value.selected?.version }
})
function selectSample() {
  if (!sampleToSelect.value || busy.value || dirty.value || generating.value || recovery.value || conflict.value) return
  void save([sampleToSelect.value])
}
const playerChoice = computed(() => {
  if (playingRange.value && !playingRange.value.row) return
  const pos = current.value.position
  const shot = shotFor(current.value)
  if (playingRun.value || !shot || !pos?.episode || !pos.scene || !writer.value || checking.value || inSequence.value ||
      !visibleMedia.value || playableFile.value!==visibleMedia.value || (!playingRange.value && !shot.result_file_ids.includes(visibleMedia.value)) || !playback.value) return
  if (!preview.value && playingRange.value && !playingRange.value.selected &&
      (ranges.value.get(current.value.key)?.filter(r=>r.file===visibleMedia.value).length ?? 0)>1) return
  return {target:{kind:'shot' as const,episode:pos.episode,scene:pos.scene,key:shot.key},label:shot.title,original:shot.overview || ''}
})
const playback = computed(() =>
  visibleMedia.value && mediaKind(fileName(visibleMedia.value)) === 'video'
    ? shotReview.value
    : undefined,
)
const playbackLabel = computed(()=>{
  const prior=previousClips.value.get(current.value.key)
  if (prior && visibleMedia.value===prior.file && !playingRange.value) return prior.label
  if (playingRange.value) return playingRange.value.label
  const chosen=playback.value?.current.file?.file_id===visibleMedia.value
  if (navigation.value) return navigation.value.active.shot.title + (chosen && fields.value.selected?.value===visibleMedia.value ? ' · 已选用' : '')
  if (filmShot.value) return chosen ? '本镜视频 · 已选用' : '本镜视频'
  return (chosen ? '已选用 · ' : '预览 · ') + fileLabel(visibleMedia.value || '')
})
const comparisonFile = computed(() => pictures.value?.compare || chosenFile.value)
const comparisonTitle = computed(() => chosenFile.value ? '已选用' : '本图参考')
const compareSelected = computed(
  () =>
    !second.value &&
    !audition.value &&
    !playback.value &&
    !script.value &&
    comparisonFile.value &&
    visibleMedia.value &&
    visibleMedia.value !== comparisonFile.value.file_id &&
    mediaKind(fileName(visibleMedia.value)) === outputKind.value,
)
let alive = true
function captureDraft(): WorkbenchDraft | undefined {
  if (!dirty.value || !writer.value) return
  return {
    project: project.value.project_id,
    object: current.value.key,
    skill: skill.value,
    values: { ...changes.value },
    bases: { ...bases.value },
    files: { ...fileVersions.value },
  }
}
defineExpose({ captureDraft })
// Drafts belong to this open project only. Preserve the original bases so that
// a collaborator's edits still require field-by-field review on return.
const shotDrafts = props.shotDrafts || new Map<string, WorkbenchDraft>()
function restoreDraft(draft?: WorkbenchDraft) {
  if (!writer.value || draft?.project !== project.value.project_id || draft.object !== current.value.key) return
  changes.value = { ...draft.values }
  bases.value = { ...draft.bases }
  fileVersions.value = { ...draft.files }
  skill.value = draft.skill
  note.value = '已恢复未保存的输入。'
}
restoreDraft(shotDrafts.get(current.value.key) || props.suspended)
if (props.suspended) emit('resumed')
watch([changes, bases, fileVersions, skill], () => {
  if (!navigation.value || !writer.value) return
  const draft = captureDraft()
  if (draft) shotDrafts.set(draft.object, draft)
  else shotDrafts.delete(current.value.key)
}, { deep: true })
function resolveField(k: string, keepInput: boolean) {
  if (busy.value || recovery.value || !writer.value) return
  if (keepInput) {
    if (fileChanged(k)) return
    bases.value[k] = fields.value[k]?.version
  } else delete changes.value[k]
}
function edit(k: string, value: string) {
  if (!writer.value || busy.value || recovery.value) return
  // Deleting the first draft is also an explicit human decision. Keep it
  // distinct from a never-written field when another editor supplies a value.
  const clearedDraft = value === '' && !fields.value[k] && Object.hasOwn(changes.value, k)
  if (!clearedDraft && value === (fields.value[k]?.value ?? '')) delete changes.value[k]
  else {
    if (!dirty.value && props.focus !== current.value.key) emit('update:focus', current.value.key)
    if (!Object.hasOwn(changes.value, k)) bases.value[k] = fields.value[k]?.version
    if (k === 'reference' || k === 'selected') fileVersions.value[k] = fileVersion(value)
    changes.value[k] = value
  }
  note.value = ''
}
function input(key: string, event: Event) {
  edit(key, (event.target as HTMLInputElement).value)
}
watch(() => dirty.value || !!shotDrafts.size, v => dashboardHost.setDirty(v), { immediate: true })
watch(
  () => current.value.key,
  () => {
    preview.value = compare.value = skill.value = ''
    note.value = ''
    if (navigation.value) {
      changes.value = {}
      bases.value = {}
      fileVersions.value = {}
      restoreDraft(shotDrafts.get(current.value.key))
    }
  },
  { flush: 'sync' },
)
const switchingLocked = computed(() =>
  !!(busy.value || generating.value || trimming.value || conflict.value || recovery.value),
)
function canLeave() {
  if (navigation.value && props.shotDrafts) return !busy.value && !generating.value && !trimming.value
  if (busy.value || generating.value || trimming.value) return false
  if (!dirty.value) return true
  if (!window.confirm('还有未保存的修改，放弃这些修改并离开？')) return false
  changes.value = {}
  return true
}
onBeforeRouteUpdate(canLeave)
onBeforeRouteLeave(canLeave)
onBeforeUnmount(() => {
  alive = false
  editor.dispose()
  dashboardHost.setDirty(!!props.shotDrafts?.size)
})
function choose(key: string) {
  if (category.value === 'music' && key === current.value.key) compare.value = ''
  if (key !== current.value.key && (navigation.value ? !switchingLocked.value : canLeave())) emit('update:focus', key)
}
function reset() {
  shotDrafts.delete(current.value.key)
  changes.value = {}
  note.value = ''
}
async function refresh() {
  const next = new ProjectReader(project.value.project_id)
  try {
    await next.load()
    if (!alive) {
      next.dispose()
      return
    }
    if (!next.project?.can_write) {
      next.dispose()
      emit('denied')
      return
    }
    if (
      dirty.value &&
      current.value.key !== 'main' &&
      !workObjects(next.content, workbench(next.project), config.value.noun).some(
        (o) => o.key === current.value.key,
      )
    ) {
      next.dispose()
      note.value = '当前对象已移除。请先复制保留未保存的输入。'
      return
    }
    emit('saved', next)
    await nextTick()
    conflict.value = false
    note.value = '已读取当前稿，核对差异后再保存。'
  } catch (e) {
    next.dispose()
    if (accessStatus(e)) emit('denied')
    else note.value = '暂时无法读取当前稿。'
  }
}
function edits(): WorkbenchChange[] {
  return Object.entries(changes.value).map(([field, value]) => ({
    object: current.value.key,
    field,
    value,
    action: 'edit',
    base: bases.value[field],
  }))
}
async function save(ops: WorkbenchChange[] = edits(), mode: 'save' | 'query' | 'retry' = 'save', audio?: MVAudioChange) {
  if (
    busy.value ||
    (!writer.value && mode !== 'query') ||
    conflict.value ||
    (mode === 'save' && (unresolved.value || (audio && (dirty.value || recovery.value || generating.value))))
  )
    return false
  busy.value = true
  note.value = '正在保存…'
  try {
    if (mode === 'save') await editor.begin(project.value.revision_id, audio ? { set_mv_audio: audio } : { workbench: ops })
    const original = editor.pending()?.request
    if (!original || (!original.changes.workbench && !original.changes.set_mv_audio)) throw Error('请先在项目中恢复原操作。')
    const r =
      mode === 'query'
        ? await editor.status(project.value.revision_id !== original.expected_revision_id)
        : await editor.submit()
    if (!alive) return false
    if (r.state !== 'committed' || !r.revision)
      throw Error(r.state === 'preparing' ? '正在处理，请稍后查询原单。' : '请核对原提交。')
    const next = new ProjectReader(project.value.project_id, r.revision)
    try {
      await next.load()
      await verifyEditReadback(original, next.project!, (id) => next.document(id))
      if (!alive) {
        next.dispose()
        return false
      }
      await editor.clearTerminal()
      // A query after a lost reply must also release the matching upload slot.
      const op = original.changes.workbench?.[0]
      if (op?.field === 'imported_take' && op.action === 'attach') {
        const uploader = deliveryUploader(appSDK, localStorage, original.project_id, fetch, 'original/' + op.object)
        const saved = uploader.pending()
        if (saved && saved.artifact_id === op.value && saved.sha256 === op.sha256) uploader.clear(saved)
      }
    } catch (e) {
      next.dispose()
      throw e
    }
    reset()
    emit('saved', next)
    await nextTick()
    note.value = '已保存'
    if (next.project?.revision_id !== next.project?.head_revision_id) {
      await refresh()
      note.value = '已保存，但项目又有更新。请核对当前稿后继续。'
      return false
    }
    return true
  } catch (e) {
    if (!alive) return false
    if (accessStatus(e) || (e instanceof Error && e.name === 'ProjectAccessChanged')) {
      emit('denied')
      return false
    }
    note.value = e instanceof Error ? e.message : '请查询原保存结果。'
    if (['conflict', 'failed'].includes(editor.state())) {
      conflict.value = editor.state() === 'conflict'
      if (conflict.value) note.value = '项目有更新，输入已保留。请读取当前稿并核对。'
      try {
        await editor.clearTerminal()
      } catch {
        note.value = '无法清理上次保存记录，请检查浏览器存储。'
      }
    }
    return false
  } finally {
    busy.value = false
    recovery.value = pendingWork()
  }
}
async function saveBeforeAction() {
  if (!writer.value || busy.value || conflict.value || recovery.value || unresolved.value) return false
  const target = current.value.key
  const id = project.value.project_id
  if (dirty.value && !(await save())) return false
  return alive && writer.value && !dirty.value && !recovery.value && !conflict.value &&
    current.value.key === target && project.value.project_id === id
}
async function add(count = 1) {
  if (dirty.value || busy.value) return
  const ops: WorkbenchChange[] = Array.from({ length: count }, (_, i) => ({
    object: 'draft/' + commitID(),
    field: 'title',
    action: 'edit',
    value: config.value.noun + ' ' + (objects.value.length + i + 1),
  }))
  if (!data.value.main && current.value.key === 'main')
    ops.push({ object: 'main', field: 'title', value: current.value.name, action: 'edit' })
  if (await save(ops)) choose(ops[0].object)
}
function decide(field: string, s: Proposal, action: 'adopt' | 'keep') {
  if (
    dirty.value ||
    generating.value ||
    recovery.value ||
    (action === 'adopt' && s.base !== fields.value[field].version)
  )
    return
  if (field === 'first' && action === 'adopt') {
    try {
      void save(firstShotChanges(data.value, firstScope.value, current.value.key, s.value === '1', s))
    } catch {
      note.value = '首拍建议已变化，请重读项目后核对。'
    }
    return
  }
  void save([
    { object: current.value.key, field, action, base: fields.value[field].version, suggestion: s.id },
  ])
}
function selectVersion() {
  if (!canSelect.value || dirty.value || busy.value || generating.value || !writer.value || recovery.value)
    return
  if (!window.confirm('确认当前版本符合现稿要求并选用？原版本会保留。')) return
  edit('selected', preview.value)
  void save()
}
function savePlan() {
  if (allowPlanCopy.value || planBase.value !== project.value.revision_id || dirty.value || generating.value || !plan.value) return
  edit('plan', plan.value)
  if (dirty.value) void save()
}
function showValue(field: string, value: string) {
  if (field === 'redraw_range') return rangeLabel(value)
  if (field === 'first') return value === '1' ? '首拍' : value ? '请核对首拍安排' : '不首拍'
  if (field === 'final') return '保留在确认时的修订中'
  if (field === 'generation') {
    try {
      const r = JSON.parse(value)
      return [r.model, r.status].filter(Boolean).join(' · ') || '请核对原任务'
    } catch {
      return '请核对原任务'
    }
  }
  return value
    ? ['reference', 'selected', 'candidate'].includes(field)
      ? fileLabel(value)
      : value
    : '（清空）'
}
const trimming = ref('')
const savedCut = ref('')
const cutFile = computed(() => {
  if (category.value !== 'creative_video' || !writer.value || !visibleMedia.value) return
  return cutSources(project.value, props.reader.content?.creative_video).find(
    (s) => s.file === visibleMedia.value,
  )?.file
})
async function cutSaved(key: string) {
  trimming.value = ''
  busy.value = true
  try {
    await refresh()
    if (alive && props.reader.content?.creative_video?.edits.some((e) => e.key === key)) {
      savedCut.value = key
      note.value = '试剪已保存，原片未改动。'
    }
  } finally {
    busy.value = false
  }
}
async function upload(event: Event, song = false, original = false) {
  const picker = event.target as HTMLInputElement,
    file = picker.files?.[0]
  picker.value = ''
  if (
    !file ||
    !writer.value ||
    (dirty.value && (song || original)) ||
    busy.value ||
    generating.value ||
    recovery.value ||
    conflict.value
  )
    return
  if (song) {
    if (
      localTrack.value ||
      form.value !== 'mv' ||
      formal.value ||
      project.value.manifest.extensions?.['studio.source_work']
    )
      return
    if (!['audio/wav', 'audio/mpeg'].includes(file.type) || file.size > 64 * 1024 * 1024 || file.size < 1) {
      note.value = '请使用 64 MiB 以内的 WAV 或 MP3 音频。'
      return
    }
    if (!window.confirm('将「' + file.name + '」固定为本片音源？不会改动各镜的参考图。')) return
  }
  const shot = original && shooting.value && current.value.formal ? current.value.key : ''
  if (original && ((!shot && category.value !== 'creative_video') || file.type !== 'video/mp4')) {
    note.value = '请选择 MP4 原片。'
    return
  }
  if (!original && !song && !referenceTypes.value.split(',').includes(file.type)) {
    note.value = shotImagesOnly.value ? 'MV 镜头参考请使用 JPG、PNG 或 WebP 图片。' : '暂不支持该文件类型。'
    return
  }
  if (dirty.value && !(await saveBeforeAction())) return
  const slot = song ? mvAudioObject : original ? (shot ? 'original/' + shot : originalVideoObject) : current.value.key
  const uploader = deliveryUploader(appSDK, localStorage, project.value.project_id, fetch, slot)
  generating.value = true
  note.value = '正在核对原件…'
  try {
    const pending = uploader.pending()
    if (pending && (pending.filename !== file.name.normalize('NFC') || pending.size !== file.size))
      throw Error('有待处理的原件，请先选择原文件。')
    if (pending?.artifact_id) {
      const digest = Array.from(
        new Uint8Array(await crypto.subtle.digest('SHA-256', await file.arrayBuffer())),
        (v) => v.toString(16).padStart(2, '0'),
      ).join('')
      if (digest !== pending.sha256 || file.type !== pending.mime) throw Error('文件内容已变化，请选择原件。')
    }
    const fileRef = pending?.artifact_id
      ? pending
      : await uploader.transfer(file, pending?.expected_revision_id || project.value.revision_id, 'other', '')
    if (!alive || !fileRef.artifact_id) return
    if (
      fileRef.expected_revision_id !== project.value.revision_id &&
      !window.confirm(
        original
          ? '项目已经更新，仍要导入此前上传的原片？'
          : '项目已经更新，仍将此前上传的原件用作当前参考？',
      )
    )
      return
    if (shot && current.value.key !== shot) {
      note.value = '已切换镜头，请回到上传的镜头继续导入。'
      return
    }
    const object = shot || (original ? slot + '/' + fileRef.sha256 : slot)
    const field = shot ? 'imported_take' : 'reference'
    if (
      await save([
        {
          object,
          field,
          action: 'attach',
          base: data.value[object]?.[field]?.version,
          value: fileRef.artifact_id,
          sha256: fileRef.sha256,
        },
      ])
    ) {
      if (!shot) uploader.clear(fileRef)
      if (original && (!shot || current.value.key === shot)) {
        savedCut.value = ''
        const id=data.value[object]?.[field]?.value || ''
        if (shot) {
          if (id === cover(current.value) && !deskSource.value?.run) preview.value = ''
          else previewTake(id)
        }
        else preview.value = id
        note.value = shot ? '原片已加入本镜，尚未选用。' : '原片已加入项目，可直接试剪。'
      }
    }
  } catch (e) {
    if (uploadAccessDenied(e)) emit('denied')
    else note.value = e instanceof Error ? e.message : '上传失败，请核对原文件。'
  } finally {
    generating.value = false
    uploader.dispose()
  }
}
function prepareRetake(advice?: string) {
  if (!writer.value || skill.value !== '检查前后镜' || busy.value || generating.value || recovery.value)
    return
  if (advice && !dirty.value && !fields.value.retake && !Object.hasOwn(changes.value, 'retake')) {
    edit('retake', advice)
  }
  skill.value = '补拍这一镜'
}
const shotScope = computed(() =>
  checking.value && shotReview.value
    ? reviewContext(shotReview.value)
    : '',
)
const allowPlanCopy = ref(false)
const plan = ref(''),
  planBase = ref('')
// Match the same authored coordinates and selected takes used by the reply reader.
const continuityScope = computed(() => {
  const position = current.value.position
  const target = position?.shot || position?.item
  if (!checking.value || !target || !position) return []
  const shots = shotReview.value
  const clips = new Map<string, { file_id: string; version_id: string; purpose: string }>()
  for (const [purpose, shot] of [['本镜', shots?.current], ['前镜对照', shots?.previous], ['后镜对照', shots?.next]] as const) {
    const file = shot?.file
    if (!file) continue
    const prior = clips.get(file.file_id)
    if (prior) prior.purpose += '、' + purpose
    else clips.set(file.file_id, { file_id: file.file_id, version_id: file.content_ref.version_id, purpose })
  }
  const originals = clips.size ? ['按以下固定原片核对，保留文件号、版本和用途 ' + JSON.stringify([...clips.values()])] : []
  if (skill.value === '补拍这一镜') return checkDrama.value ? originals : []
  const scope = {
    kind: 'craft', specialists: ['continuity'], target_kind: 'shot', target_key: target,
    episode_key: position.episode, scene_key: position.scene, input_revision_id: project.value.revision_id,
  }
  return [
    '请原导演按此范围检查接戏，仅交回本轮意见，不补拍。回传时核对任务与轮次。范围 ' + JSON.stringify(scope),
    ...originals,
  ]
})
const handoff = computed(() =>
  [
    '请处理本次 VF 工作「' +
      skill.value +
      '」。请先读取以下项目和修订，核对当前稿与岗位权限。未经本人确认不提交生成、不选用、不发布。',
    '项目 ' +
      project.value.project_id +
      '，修订 ' +
      project.value.revision_id +
      '，对象 ' +
      current.value.key,
    '仅处理本对象。已手改或清空的内容以现稿为准。有冲突只提出建议，列明原值、原因和影响。' + (video.value ? '接手、开拍和重试前按集场镜重读当前项目，核对分镜、出场人、本镜造型、关联参考和拍法。保留本镜手改与固定版本。执行中有变化时只交回旧结果供对照，沿用原审核条件。' : ''),
    ...(redraw.value && rangeState.value?.ready && storedRange.value && chosenFile.value ? [
      '只处理已选音频 ' + chosenFile.value.file_id + '，固定版本 ' + chosenFile.value.content_ref.version_id,
      '按原时间轴处理 ' + rangeText(storedRange.value) + '。不能缩短选段、重做整曲或修改原件、选用及关联 MV。',
      '先检查当前修订、音源权限、局部重绘能力和格式。缺少依据请停止并告知，不将试听版用作母带。',
      ...['voice', 'mix'].map(k => fields.value[k] ? labels.value[k] + ' · ' + (read(k) || '已明确清空') : '').filter(Boolean),
    ] : []),
    ...(lookSource.value ? [
      '仅提取本图参考的造型和光线，交回可编辑描述，不出图、不改稿。若文件或版本不一致，请停止并提示重选。',
      '参考文件 ' + lookSource.value.file_id + '，固定版本 ' + lookSource.value.content_ref.version_id,
    ] : []),
    ...(shotScope.value ? [shotScope.value] : []),
    ...continuityScope.value,
    ...(appearances.value ? ['出场人物与服装', appearances.value] : []),
    '要求 ' + read(requestField.value),
  ].join('\n'),
)
async function copyHandoff() {
  if (otherTrack.value) return
  if (redraw.value && (!rangeState.value?.ready || conflict.value || !storedRange.value)) return
  if (extractLook.value && !lookSource.value) return
  if (!writer.value || dirty.value || busy.value || generating.value || recovery.value || !read(requestField.value).trim()) return
  if (conflict.value || unresolved.value || reviewConflict.value) return
  const { project_id:id, revision_id:revision } = project.value
  const key = current.value.key, mode = skill.value, seen = handoff.value
  // Returning to the original song must not revive an earlier clipboard request.
  let switchedTrack = false
  const stop = watch(otherTrack, () => { switchedTrack = true }, { once: true })
  const stillHere = () => alive && project.value.project_id === id && project.value.revision_id === revision &&
    !switchedTrack && !otherTrack.value && current.value.key === key && skill.value === mode && !dirty.value && writer.value && !conflict.value && !recovery.value
  busy.value = true
  try {
    const head = await callTool<{ project_id:string; revision_id:string; head_revision_id:string; can_write:boolean; production_phase?:string }>(
      'project.open', { project_id:id }, id,
    )
    if (!stillHere()) return
    if (head.project_id !== id || head.head_revision_id !== revision || head.revision_id !== revision ||
        head.can_write !== true || head.production_phase) {
      conflict.value = true
      note.value = '项目已变化，请读取当前稿并核对后再委托。'
      return
    }
    if (checkDrama.value) {
      const ok = await continuity.value?.refresh()
      if (!stillHere()) return
      if (!ok || !reviewRows.value || reviewConflict.value || handoff.value !== seen) {
        note.value = ok ? '用片已变化，请核对后再复制委托。' : '暂时无法核对用片，未复制委托。'
        return
      }
    }
    // Playback controls remain live while the project is being checked.
    if (handoff.value !== seen) {
      note.value = '委托内容已变化，请核对后再复制。'
      return
    }
  } catch {
    if (stillHere()) note.value = '暂时无法核对当前稿，未复制委托。'
    return
  } finally {
    stop()
    busy.value = false
  }
  try {
    await navigator.clipboard.writeText(seen)
    note.value = '已复制委托内容，可交给有项目权限的 VF 智能体。尚未派发。'
  } catch {
    note.value = '暂时无法复制，请检查剪贴板权限。'
  }
}
watch([() => current.value.key, skill, dirty, () => project.value.revision_id], () => {
  plan.value = ''
  allowPlanCopy.value = false
})
const stageNames: Record<string, string> = {
  story: '剧本', board: '分镜', frame: '关键帧', shoot: '拍摄', review: '审看', consult: '工艺咨询',
}
const roleNames: Record<string, string> = {
  'craft-acting': '表演工艺专家',
  'craft-camera': '摄影工艺专家',
  'craft-character': '角色造型工艺专家',
  'craft-dialogue': '叙事工艺专家',
  'craft-editing': '剪辑工艺专家',
  'craft-lighting': '光影工艺专家',
  'craft-sound': '声音工艺专家',
  'craft-stage': '舞台工艺专家',
  'craft-music': '音乐工艺专家',
  'director-film': '电影总导演',
  'director-commercial': '广告总导演',
  'director-mv': '音乐 MV 导演',
  'director-drama': '短剧总导演',
  'director-dance': '舞蹈总导演',
  'director-explainer': '解说与口播短视频总导演',
  'director-episode': '本集执行导演',
  'director-stage': '舞台执行导演',
  'director-sequence': '剧情执行导演',
  'director-game': '游戏过场总导演',
  'crew-storyboard': '分镜与关键帧设计专员',
  'crew-movement': '运镜设计专员',
  'crew-camera': '摄影与机位设计专员',
  'crew-continuity': '连续性与专业审片专员',
  'crew-lighting': '光影设计专员',
  'crew-editing': '剪辑与后期专员',
  'crew-acting': '表演设计专员',
  'crew-story': '剧本与叙事设计专员',
  'crew-screenwriting': '影视编剧',
  'crew-directing': '影视导演与分镜',
  'crew-videoedit': '影视与创意视频剪辑',
  'crew-choreography': '舞蹈编排与提示词专员',
  'crew-shot': '单镜制作专员',
  'crew-character': '角色设计专员',
  'crew-costume': '服装与妆造设计专员',
  'crew-dialogue': '台词指导专员',
  'crew-props': '道具设计专员',
  'crew-set': '场景与数字片场设计专员',
  'crew-sound': '声音与音乐设计专员',
  'crew-style': '视觉风格设计专员',
}
async function requestPlan() {
  if (generating.value || !video.value || skill.value !== '导演安排' || !read('requirement').trim()) return
  if (!(await saveBeforeAction()) || generating.value || skill.value !== '导演安排') return
  const key = current.value.key,
    revision = project.value.revision_id
  plan.value = ''
  allowPlanCopy.value = false
  planBase.value = ''
  generating.value = true
  note.value = '正在查询分工建议…'
  try {
    const result = (await appSDK.capabilities.call('project.creation', {
      projectId: project.value.project_id,
      revisionId: revision,
      medium: 'video',
      object: key,
      action: 'plan',
    })) as { director: string; tasks: { question: string; role: string; stage: string; routine?: boolean }[] }
    if (!alive || skill.value !== '导演安排' || current.value.key !== key || revision !== project.value.revision_id) return
    const proposed = result.tasks.some(t => !t.routine)
    const lines = result.tasks.map((t, i) => {
      const stage = stageNames[t.stage] || t.stage
      const role = roleNames[t.role] || t.role
      return [i + 1, t.routine && '例行检查', stage, role].filter(Boolean).join(' · ') + '　' + t.question
    })
    planBase.value = proposed ? revision : ''
    plan.value = lines.length ? [roleNames[result.director] || result.director, ...lines].join('\n') : ''
    allowPlanCopy.value = !proposed
    note.value = proposed ? '分工建议，尚未派发。'
      : lines.length ? '仅返回例行检查，原安排不变。' : '没有匹配的分工建议，请补充本次要求。'
  } catch (error) {
    if (!alive || skill.value !== '导演安排' || current.value.key !== key || revision !== project.value.revision_id) return
    const hint = creationAccessHint(error)
    const tooLong = error instanceof Error && error.message === 'SCOPE_TOO_LARGE'
    allowPlanCopy.value = tooLong || (!!error && typeof error === 'object' && 'code' in error && error.code === 'CAPABILITY_DENIED')
    note.value = tooLong ? '本次要求或已确认的拍摄内容超过分工建议的 240 字限制。原稿已保留，未发送。'
      : hint || '未取得导演分工，请核对服务与要求。原稿已保留。'
  } finally {
    generating.value = false
  }
}
function exportText() {
  const url = URL.createObjectURL(new Blob([read('prompt')], { type: 'text/plain;charset=utf-8' }))
  const a = document.createElement('a')
  a.href = url
  a.download = current.value.name + '.txt'
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
</script>

<template>
  <section class="workbench" :aria-label="config.noun + '工作台'">
    <ProjectHandoff
      v-if="
        page === 'desk' &&
        (script || category === 'music' || project.manifest.extensions?.['studio.source_work'])
      "
      :project="project"
      :object="current.key"
      :preview-file="visibleMedia"
      :comparing-track="!!otherTrack"
      :audio-label="audioLabel"
      :fields="fields"
      :disabled="!writer || busy || dirty || conflict || generating || recovery"
      :shots="form === 'mv' ? objects.filter(item => item.position?.shot || data[item.key]).map(item => item.name) : undefined"
      :edit-count="reader.content?.creative_video?.edits.length"
      @replace-audio="save([], 'save', $event)"
      @record="save($event)"
    />
    <div
      v-if="
        form === 'mv' &&
        !project.manifest.extensions?.['studio.source_work'] &&
        (page === 'desk' || page === 'panorama')
      "
      class="row"
    >
      <template v-if="localTrack">
        <strong>本片音源</strong>
        <ProjectMedia
          :reader="reader"
          :file-id="localTrack.file_id"
          kind="audio"
          label="本片音源"
          @denied="emit('denied')"
        />
      </template>
      <label v-else-if="page === 'desk' && writer && !formal" class="btn"
        >导入本片音频
        <input
          hidden
          type="file"
          accept="audio/mpeg,audio/wav"
          :disabled="dirty || busy || generating || recovery || conflict"
          @change="upload($event, true)"
        />
      </label>
    </div>
    <WorkbenchAssets
      v-if="page === 'assets'"
      :reader="reader"
      :rows="assetRows"
      :link="link"
      :focus="current.key"
      :previous="assetView"
      :reference-target="referenceTarget"
      :reference-files="references.filter((f) => f.file_id !== read('reference')).map((f) => f.file_id)"
      @remember="emit('update:assetView', $event)"
      @denied="emit('denied')"
      @open="openAssetUse"
      @reuse="reuseImage"
    />
    <template v-else-if="page === 'panorama'">
      <div class="row">
        <h2>制作过程</h2>
        <RouterLink class="btn" :to="link('runs')"
          >任务与进度 · {{ project.manifest.run_refs?.length || 0 }}</RouterLink
        >
      </div>
      <template v-if="drama">
        <div class="tiles story-links">
          <RouterLink class="box stage" :to="link('character')">
            人物 · {{ drama.globals.filter((g) => g.kind === 'character').length }} <span>›</span>
          </RouterLink>
          <RouterLink class="box stage" :to="link('location')">场景 · {{ drama.globals.filter(g=>g.kind==='location').length }} <span>›</span></RouterLink>
          <RouterLink class="box stage" :to="link('production', boardPosition)">
            整场分镜 · {{ drama.episodes.reduce((n, e) => n + e.scenes.length, 0) }} 场 <span>›</span>
          </RouterLink>
        </div>
        <ProductionBoard
          @tasks="acceptRows"
          :single="singleFilm(form, drama.episodes)"
          :reader="reader"
          :body="drama"
          :files="project.manifest.files"
          :link="stageLink"
          :project-id="project.project_id"
          :revision="project.revision_id"
          :authorized="!!project.can_write && project.revision_id === project.head_revision_id"
          @refresh="refresh"
        />
      </template>
      <ProjectCrewProgress
        v-else
        :project="project"
        :content="reader.content"
        :link="link"
        @denied="emit('denied')"
      />
      <div v-if="!drama && menu.length" class="tiles">
        <RouterLink v-for="m in menu" :key="m.key" :to="link(m.key)" class="box stage"
          >{{ m.label }} <span>›</span></RouterLink
        >
      </div>
      <DramaShotNav v-if="navigation" :nav="navigation" :current="current.key" :drafts="looseDrafts"
        :disabled="switchingLocked" :can-add="false" panorama @choose="choose">
        <RouterLink class="btn" data-testid="scene-boards" :to="link('production', boardPosition)">
          展开 {{ navigation.shots.length }} 镜
        </RouterLink>
      </DramaShotNav>
      <div class="tiles" :class="{ 'shot-cards': navigation }">
        <article v-for="o in panoramaItems" :key="o.key" class="box" :class="{ 'picture-card': !!pictureViews }">
          <RouterLink :to="link('desk')" @click="choose(o.key)"
            ><h3>{{ o.name }} ›</h3></RouterLink
          >
          <ShotRunVideo v-if="runFor(o,cover(o))" :excluded="cardSources.get(o.key)?.excluded" :project="project" :task="runFor(o,cover(o))!" :label="o.name" compact>
            <ProjectMedia v-if="cover(o)" :reader="reader" :file-id="cover(o)" kind="image" thumbnail contain :label="o.name"/>
          </ShotRunVideo>
          <ShotCardMedia v-else-if="cardSources.get(o.key)?.ids.length && cover(o) && mediaKind(fileName(cover(o)!))==='video'"
            :source="cardSources.get(o.key)!" :poster="shootingFrame(o)" :fallback="cover(o)!" :reader="reader" :files="shotFiles" :label="o.name" @denied="emit('denied')"/>
          <ProjectMedia
            v-else-if="cover(o) && mediaKind(fileName(cover(o)!)) !== 'file'"
            :reader="reader"
            :file-id="cover(o)"
            :kind="mediaKind(fileName(cover(o)!))"
            :label="o.name"
            :thumbnail="!!navigation"
            contain
            @denied="emit('denied')"
          />
          <small v-if="previousClips.has(o.key) && cover(o)===previousClips.get(o.key)?.file">{{ previousClips.get(o.key)?.label }}</small>
          <p v-if="o.description && !(navigation && data[o.key]?.board)">{{ navigation && drama ? shotSummary(o.description, drama) : o.description }}</p>
          <dl v-for="(v, k) in (navigation ? {} : data[o.key])" :key="k">
            <dt>{{ labels[k] || k }} {{ v.human ? '· 人工确认' : '' }}</dt>
            <dd>{{ showValue(k, v.value) }}<template
              v-if="k === 'redraw_range' && !savedRange(data[o.key], selectedAudio(project, data[o.key]))"
            > · 待重新确认</template></dd>
            <small v-if="v.suggestions?.length">{{ v.suggestions.length }} 条建议</small>
          </dl>
          <p v-if="pictureViews?.get(o.key)?.summary">{{ pictureViews.get(o.key)?.summary }}</p>
          <p v-else-if="!navigation && !data[o.key] && !o.description && !cover(o)">还没有过程稿</p>
        </article>
      </div>
    </template>
    <div v-else-if="missingShot" role="alert" class="row">
      当前镜头已不在分镜中。
      <RouterLink class="btn" :to="link('production', { view: 'boards' })">回分镜重选</RouterLink>
    </div>
    <template v-else>
      <DramaShotNav v-if="navigation" :nav="navigation" :current="current.key" :drafts="looseDrafts"
        :disabled="switchingLocked" :can-add="writer && !dirty" :marked="markedShots" :panorama="false" @choose="choose" @add="add()" />
      <div v-else-if="!song || objects.length > 1" class="row scroll">
        <select
          v-if="batch && candidates.length"
          v-model="candidateFilter"
          aria-label="筛选稿件"
          class="draft-filter"
        >
          <option value="全部">全部稿件</option>
          <option value="未完成">未完成 {{ unfinished.length }}</option>
          <option value="入围">入围 {{ shortlisted.length }}</option>
        </select>
        <small v-if="!visibleItems.length">暂无{{ candidateFilter }}稿件</small>
        <button
          v-for="o in visibleItems"
          :key="o.key"
          class="btn"
          :data-testid="'object-' + o.key"
          :aria-pressed="o.key === current.key"
          @click="choose(o.key)"
        >
          <span v-if="video && o.formal && (filmVideos.get(o.key)?.length || previousClips.has(o.key))" aria-label="有视频">▶ </span>{{ draftName(o) }}<template v-if="data[o.key]?.first?.value === '1'"> · 首拍</template>
          <template v-if="batch && slot(o.key)">
            {{ data[o.key]?.shortlist?.value === '入围' ? '★' : ''
            }}{{ candidateText(data, o.key)?.trim() ? '' : ' · 未完成' }}</template
          >
        </button>
        <button v-if="writer" class="btn" :disabled="dirty || busy || recovery || generating" @click="add()">
          ＋ {{ config.noun }}
        </button>
      </div>
      <div class="desk" :class="{ writing: script }">
        <div class="stageview box">
          <div class="row">
            <input
              v-if="writer && !current.formal"
              class="item-name"
              :aria-label="config.noun + '名称'"
              maxlength="128"
              :disabled="busy || generating || recovery"
              :value="changes.title ?? current.name"
              @input="input('title', $event)"
            />
            <h2 v-else-if="navigation && current.formal">{{ navigation.active.shot.title }}{{ navigation.active.first ? ' · 首拍' : '' }}</h2>
            <h2 v-else>{{ filmNames.get(current.key) || current.name }}</h2>
            <button
              v-if="batch && writer && slot(current.key) && candidateText(data, current.key)?.trim()"
              class="btn"
              :disabled="dirty || busy || recovery || generating || conflict"
              :aria-pressed="read('shortlist') === '入围'"
              @click="
                save([
                  {
                    object: current.key,
                    action: 'edit',
                    field: 'shortlist',
                    base: fields.shortlist?.version,
                    value: read('shortlist') === '入围' ? '未入围' : '入围',
                  },
                ])
              "
            >
              {{ read('shortlist') === '入围' ? '取消入围' : '入围' }}
            </button>
            <button v-if="pending && pending !== visibleMedia && !checking && !inSequence" class="btn" type="button"
              data-testid="latest-film" @click="openLatest">有新视频</button>
            <select v-if="filmChoices.length > 1 || missingVersion" v-model="filmChoice" data-testid="preview-version" aria-label="本镜版本">
              <option v-if="missingVersion" :value="preview" disabled>原版本不可用</option>
              <option v-for="item in filmChoices" :key="item.key" :value="item.primary ? '' : item.key">{{ item.label }}</option>
            </select>
            <small v-else-if="filmChoices.length && !playingRun && !previousFile">{{ filmChoices[0].label }}</small>
            <small v-if="shooting && !preview && !playingRun && (!visibleMedia || mediaKind(fileName(visibleMedia))!=='video')">还没有拍摄视频</small>
            <select
              v-if="objects.length > 1"
              v-model="compare"
              data-testid="compare-object"
              :aria-label="category === 'music' ? '对比曲目' : '对比对象'"
            >
              <option value="">{{ second && category === 'music' ? '返回本曲' : '对比' + config.noun }}</option>
              <option v-for="o in objects.filter((x) => x.key !== current.key)" :key="o.key" :value="o.key">
                {{ draftName(o) }}
              </option>
            </select>
          </div>
          <p v-if="current.description && !shooting">{{ current.description }}</p>
          <p v-if="otherTrack">点上方「{{ current.name }}」返回本曲，继续编辑选段或制作 MV。</p>
          <div class="preview" @play.capture="watchingMovie=true" @pause.capture="watchingMovie=false" @ended.capture="watchingMovie=false" :class="{ pair: showSecond || compareSelected, pictures: !!pictures, shooting }">
            <div>
              <h3 v-if="compareSelected" :title="fileLabel(visibleMedia!)">预览 · {{ fileLabel(visibleMedia!) }}</h3>
              <h3 v-else-if="(pictures || navigation) && second">{{ current.name }}</h3>
              <TrackAudition
                ref="trackPlayer"
                :track="current.key"
                :initial="storedRange"
                v-if="listeningFile"
                :other-track="otherTrack"
                :key="[project.project_id, project.revision_id, current.key].join('/')"
                :reader="reader"
                :file="listeningFile"
                :chosen="chosenFile?.file_id"
                :label="fileLabel"
                @preview="preview = $event"
                @denied="emit('denied')"
              />
              <p v-else-if="waiting && !preview && !checking" role="status">正在读取视频…</p>
              <ShotRunVideo v-else-if="playingRun" :project="project" @playing.capture="played.add(current.key)"
                  :task="playingRun" :excluded="deskSource?.excluded" :artifact="extraFilm?.artifact" :label="current.name">
                <ProjectMedia v-if="runPoster" inert :reader="reader" :file-id="runPoster" kind="image" thumbnail :edge="640" contain :label="current.name + ' · 分镜参考'"/>
              </ShotRunVideo>
              <ShotPlayback
                v-else-if="playback && visibleMedia"
                :key="JSON.stringify([project.project_id, project.revision_id, current.key])"
                :reader="reader"
                :shots="playback"
                :standalone="!playingRange && visibleMedia !== playback.current.file?.file_id && !current.files.includes(visibleMedia)"
                :originals="originals" :quiet="!checking && !playingRange"
                @play.capture="hold" @pointerdown.capture="hold"
                @ready="playableFile=$event" @sequence="inSequence = $event"
                :file="visibleMedia"
                :label="playbackLabel"
                @preview="previewTake"
                @denied="emit('denied')"
              />
              <ProjectMedia
                v-else-if="visibleMedia && !script"
                :key="visibleMedia"
                :reader="reader"
                :file-id="visibleMedia"
                :kind="mediaKind(fileName(visibleMedia))"
                :label="fileLabel(visibleMedia)"
                contain
                @denied="emit('denied')"
              />
              <button v-if="sampleToSelect" class="btn primary" data-testid="select-sample" type="button"
                :disabled="busy || dirty || generating || recovery || conflict" @click="selectSample">选用这条</button>
              <div ref="reviewHost" />
              <DramaEditPanel v-if="playerChoice && reviewHost && !dirty && !busy && !generating && !recovery && !conflict"
                :key="JSON.stringify([project.revision_id,current.key,visibleMedia,playingRange?.key])" :reader="reader" player-only shot-detail
                :choices="[playerChoice]" :review-host="reviewHost" :playing-take="visibleMedia" :playing-range="playingRange?.key" @tasks="acceptRows" @saved="refresh"/>
              <p v-if="shotCaption && !visibleMedia && !playingRun" class="shot-caption">{{ shotCaption }}</p>
              <MusicUsage v-if="listeningFile" :reader="reader" :file-id="listeningFile" />
              <p v-if="pictures && pictures.items.size && !visibleMedia">尚未指定展示版，请选择图片预览。</p>
              <div v-if="batch && slot(current.key)?.story && read('scenes') && !read('prompt')" class="copy">
                {{ read('scenes') }}
              </div>
              <strong v-if="otherTrack && (basis || song || read('lyrics'))">本曲 · {{ current.name }}</strong>
              <label v-if="script" class="manuscript"
                >剧本正文<textarea
                  aria-label="剧本正文"
                  @select="selectText"
                  @click="selectText"
                  @keyup="selectText"
                  :disabled="!writer || busy || generating || recovery"
                  rows="18"
                  :value="read('prompt')"
                  @input="input('prompt', $event)"
                  placeholder="从第一场开始写，或在左侧按大纲试写。"
                />
              </label>
              <label v-else-if="song" class="song-lyrics">
                歌词
                <textarea
                  data-testid="song-lyrics"
                  aria-label="歌词"
                  :disabled="!writer || busy || generating || recovery"
                  :rows="audition ? 8 : 15"
                  :value="read('lyrics')"
                  placeholder="按段落写歌词。只保存编配时可留空。"
                  @input="input('lyrics', $event)"
                />
              </label>
              <p v-else-if="(!shooting || (!visibleMedia && !playingRun && !shotCaption)) && (!otherTrack || basis) && (!pictures || (!visibleMedia && !pictures.items.size)) && (!checkDrama || !visibleMedia || basis)" class="copy">{{ basis || '输入创作要求后，这里会显示最新预览。' }}</p>
              <p v-if="appearances" data-testid="shot-appearances" class="copy"><strong>出场人物与服装</strong><br />{{ appearances }}</p>
            </div>
            <div v-if="second && showSecond">
              <h3>{{ second.name }}</h3>
              <ProjectMedia
                v-if="secondFile && !otherTrack"
                :reader="reader"
                :file-id="secondFile"
                :kind="mediaKind(fileName(secondFile))"
                :label="second.name"
                contain
                @denied="emit('denied')"
              />
              <p v-if="!pictures || !secondFile" class="copy">{{ secondText || '暂无正文' }}</p>
            </div>
            <div v-else-if="compareSelected && comparisonFile">
              <h3 :title="fileLabel(comparisonFile.file_id)">{{ comparisonTitle }} · {{ fileLabel(comparisonFile.file_id) }}</h3>
              <ProjectMedia
                :reader="reader"
                :file-id="comparisonFile.file_id"
                :kind="outputKind"
                :label="fileLabel(comparisonFile.file_id)"
                contain
                @denied="emit('denied')"
              />
            </div>
          </div>
          <nav v-if="pictures && pictures.items.size > 1" aria-label="本图版本" class="picture-strip">
            <button
              v-for="[id, label] in pictures.items"
              :key="id"
              type="button"
              :aria-pressed="visibleMedia === id"
              :title="fileLabel(id)"
              @click="preview = id"
            >
              <VisibleThumbnail
                :cache-key="[project.project_id, project.revision_id, id].join('/')"
                :load="eligible => reader.thumbnail(id, 320, eligible)"
                :label="label"
              />
              <span>{{ label }}</span>
            </button>
          </nav>
          <p v-if="missingVersion" role="alert">当前修订没有此版原件，请重新选择本镜版本。</p>
          <div v-if="(available.length || missingVersion) && !script && !otherTrack" class="row">
            <select v-if="!shotOptions && !filmShot" v-model="preview" data-testid="preview-version" aria-label="预览版本">
              <option value="">
                {{ chosenFile ? '已选用 · ' + fileLabel(chosenFile.file_id) : '预览项目原件' }}
              </option>
              <option v-for="id in available" :key="id" :value="id">{{ fileLabel(id) }}</option>
            </select>
            <small v-if="!formal && previewMatchesKind && preview !== selected && !canSelect">
              生成依据已变化或无法核对，此版本仅供对照。当前选用保持不变。
            </small>
            <button
              v-if="writer && !inSequence && !formal && canSelect && preview !== selected"
              class="btn"
              :disabled="busy || dirty || generating || recovery || conflict"
              @click="selectVersion"
            >
              选用当前版本
            </button>
            <button
              v-if="cutFile && !inSequence"
              class="btn"
              data-testid="cut-source"
              :disabled="busy || dirty || generating || recovery || conflict"
              @click="trimming = cutFile"
            >
              原片试剪
            </button>
            <RouterLink v-if="savedCut" :to="link('edit', { edit: savedCut })">查看试剪</RouterLink>
            <CreativeCutPlayer
              v-if="trimming"
              :key="project.revision_id"
              :reader="reader"
              :file="trimming"
              :label="fileLabel"
              @close="trimming = ''"
              @denied="emit('denied')"
              @saved="cutSaved"
            />
            <button
              v-if="chosenFile"
              data-testid="download-selected"
              class="btn"
              :disabled="downloading"
              :title="chosenFile.path"
              @click="downloadOriginal(reader, chosenFile.file_id)"
            >
              {{ downloading ? '正在取回…' : '下载选用版' }}
            </button>
            <small v-if="downloadProblem" role="alert">{{ downloadProblem }}</small>
          </div>
          <p v-if="category === 'music' && !song && read('lyrics')" class="copy">{{ read('lyrics') }}</p>
          <button v-if="script && read('prompt')" class="btn" @click="exportText">下载正文</button>
        </div>
        <div class="box editor">
          <div class="row">
            <h3>{{ skill ? '本次要求' : script ? '故事起点' : shooting ? '拍摄要求' : config.prompt }}</h3>
            <small v-if="shooting && shotSeconds && !skill && !shotInfo">计划 {{ Number(shotSeconds.toFixed(2)) }} 秒</small>
            <select :disabled="generating" v-model="skill" data-testid="choose-skill" aria-label="VF 技能">
              <option value="">VF 技能</option>
              <option v-for="[name] in config.skills" :key="name">{{ name }}</option>
            </select>
          </div>
          <div v-if="firstFrame && !skill" class="shoot-frame">
            <ProjectMedia :key="project.revision_id + current.key + firstFrame" :reader="reader" :file-id="firstFrame" kind="image" label="本镜首帧"
              thumbnail contain @image-size="(width,height)=>frameReady=width>0 && height>0" @denied="emit('denied')"/>
            <span>{{ personalFrame ? '已采用分镜' : '首帧' }}</span>
          </div>
          <fieldset v-if="!project.production_phase || skill" :disabled="busy || generating || !writer || recovery">
            <template v-if="script && !skill">
              <label v-if="form === 'adapt'"
                >原作片段<textarea rows="5" :value="read('source')" @input="input('source', $event)" />
              </label>
              <label
                >一句话故事<textarea rows="4" :value="read('idea')" @input="input('idea', $event)" />
              </label>
            </template>
            <textarea
              v-else
              data-testid="workbench-input"
              :aria-label="skill ? '本次要求' : config.prompt"
              :rows="script ? 14 : 6"
              :value="read(skill ? requestField : 'prompt')"
              @input="input(skill ? requestField : 'prompt', $event)"
              :placeholder="skill ? '说明希望处理的范围和要求' : shooting ? (read('board') || current.description || placeholder) : placeholder"
            />
            <div v-if="skill" class="help">
              {{ config.skills.find((x) => x[0] === skill)?.[1] }} · {{ current.name
              }}<template v-if="skill === '导演安排'">
                <button
                  class="btn"
                  v-if="!allowPlanCopy"
                  data-testid="director-plan"
                  :disabled="generating || conflict || unresolved || !read('requirement').trim()"
                  @click="requestPlan"
                >
                  {{ dirty ? '保存并请导演建议分工' : '请导演建议分工' }}
                </button>
                <template v-else>
                  <p>可把本次要求交给有项目权限的 VF 智能体。尚未派发。</p>
                  <button class="btn" data-testid="copy-plan" :disabled="dirty || !read('requirement').trim()" @click="copyHandoff">复制委托</button>
                </template>
                <p v-if="plan" class="copy">{{ plan }}</p>
                <button
                  v-if="plan && !allowPlanCopy && planBase === project.revision_id"
                  class="btn"
                  :disabled="generating || dirty"
                  @click="savePlan"
                >
                  保存本次安排
                </button>
              </template>
              <template v-else-if="!script"
                ><p v-if="shotScope" class="copy">{{ shotScope }}</p>
                <template v-if="redraw">
                  <p v-if="fields.redraw_range && !storedRange" data-testid="previous-range">
                    原选段 {{ rangeLabel(fields.redraw_range.value) }} · 音源或要求已变化，请重新确认。
                  </p>
                  <p data-testid="range-state">{{ rangeState?.message }}</p>
                </template>
                <p v-if="extractLook" data-testid="picture-source">
                  {{ dirty ? '请先保存本次修改。' : lookSource ? '只读取本图参考 · ' + fileLabel(lookSource.file_id) : '请返回创作，重新选择并保存本图的参考图片。' }}
                </p>
                <p v-if="(!extractLook || lookSource) && (!redraw || rangeState?.ready)">尚未连接自动派单。可保存要求并将委托交给有权限的 VF 智能体。</p>
                <button class="btn" data-testid="copy-handoff" :disabled="!!otherTrack || busy || conflict || reviewConflict || dirty || !read(requestField).trim() || (extractLook && !lookSource) || (redraw && (!rangeState?.ready || conflict))" @click="copyHandoff">
                  复制委托
                </button>
                <WorkbenchContinuity
                  v-if="(skill === '检查前后镜' || checkDrama) && writer"
                  ref="continuity"
                  :retake-only="skill === '补拍这一镜'"
                  @tasks="reviewRows = $event"
                  :key="JSON.stringify([project.project_id, project.revision_id, current.key])"
                  :project="project.project_id"
                  :revision="project.revision_id"
                  :position="current.position"
                  :disabled="busy || generating || !!recovery"
                  :files="project.manifest.files"
                  :shots="shotReview"
                  :has-retake="!!fields.retake || dirty"
                  @prepare="prepareRetake"
                  @denied="emit('denied')"
              /></template>
            </div>
            <template v-else>
              <label v-if="!script && (!personalFrame || read('reference')) && (references.length || read('reference'))"
                >参考资料<select :value="read('reference')" @change="input('reference', $event)">
                  <option value="">不使用参考</option>
                  <option v-for="f in references" :key="f.file_id" :value="f.file_id">
                    {{ fileLabel(f.file_id) }}
                  </option>
                </select></label
              >
              <label v-if="!script && writer && !personalFrame" class="btn"
                >{{ dirty ? '保存并添加参考' : '＋ 本机参考' }}<input
                  type="file"
                  hidden
                  :accept="referenceTypes"
                  :disabled="unresolved || conflict"
                  @change="upload"
              /></label>
              <details :open="script || category === 'music'">
                <summary>
                  {{
                    video
                      ? '调整拍法'
                      : script
                        ? '故事与分场'
                        : category === 'image'
                          ? '画面设计'
                          : '词曲与编配'
                  }}
                </summary>
              <label v-if="(shooting || category === 'creative_video') && writer" class="btn"
                >{{ shooting ? '导入本镜原片' : '导入原片' }}
                <input
                  type="file"
                  hidden
                  accept="video/mp4"
                  data-testid="import-original"
                  :disabled="dirty || busy || generating || !!recovery || conflict"
                  @change="upload($event, false, true)"
                />
              </label>
                <label v-if="script && (batch || read('outline').trim())"
                  >固定条件与可变方向
                  <textarea
                    rows="2"
                    maxlength="3500"
                    :value="read('direction')"
                    @input="input('direction', $event)"
                    placeholder="例如保留人物和地点，改变视角、冲突与结局"
                  />
                </label>
                <label v-for="[k, label] in sections" :key="k"
                  >{{ label }}<textarea rows="2" :value="read(k)" @input="input(k, $event)" />
                </label>
              </details>
            </template>
          </fieldset>
          <div class="row" aria-live="polite">
            <button v-if="conflict" class="btn" @click="refresh">读取当前稿</button>
            <template v-else-if="recovery"
              ><button class="btn" data-testid="query-save" :disabled="busy" @click="save([], 'query')">查询原单</button
              ><button class="btn" :disabled="busy" @click="save([], 'retry')">恢复原提交</button></template
            >
            <button
              v-else-if="dirty || rangeEdit"
              class="btn"
              :class="{ primary: script || (!!skill && skill !== '导演安排') }"
              data-testid="save-workbench"
              :disabled="busy || generating || !writer || unresolved"
              @click="saveInput"
            >
              {{ rangeEdit ? (dirty ? '保存选段与要求' : '确认选段') : '保存修改' }}
            </button>
            <button
              v-if="pendingReference && !conflict && !recovery"
              class="btn"
              data-testid="cancel-reuse"
              :disabled="busy || generating"
              @click="cancelReference"
            >
              取消换用
            </button>
            <small v-if="!project.production_phase && (!writer || note)">{{ writer ? note : '只读' }}</small>
          </div>
          <div v-for="(value, k) in changes" :key="k" class="prior">
            <p v-if="fields[k] || needsReview(k)">已保存的{{ labels[k] || k }} · {{ showValue(k, fields[k]?.value || '') }}</p>
            <template v-if="needsReview(k) && !recovery">
              <p v-if="fileChanged(k)">原件已变化，请重新选择。</p>
              <p v-else>这一处已更新。我的输入 · {{ showValue(k, value) }}</p>
              <div class="row">
                <button
                  v-if="!fileChanged(k)"
                  :data-testid="'keep-input-' + k"
                  class="btn"
                  @click="resolveField(k, true)"
                >
                  保留我的输入
                </button>
                <button :data-testid="'use-current-' + k" class="btn" @click="resolveField(k, false)">
                  使用已保存内容
                </button>
              </div>
            </template>
          </div>
          <ScriptWriting
            v-if="script && writer"
            :selection="selection"
            :skill="skill"
            :project="project"
            :object="current.key"
            :data="data"
            :disabled="busy || dirty || recovery || conflict"
            :save="save"
            @busy="generating = $event"
            @edit="edit"
            @denied="emit('denied')"
          />
          <div v-for="{ s, field, old } in proposals" :key="field + s.id" class="suggest">
            <h3>{{ labels[field] || field }} · {{ old ? '旧稿建议' : '待决定' }}</h3>
            <small>{{ s.reason }} · {{ s.impact }}</small>
            <p>现稿　{{ showValue(field, fields[field].value) }}</p>
            <p>建议　{{ showValue(field, s.value) }}</p>
            <p v-if="!old && field === 'first' && s.value === '1' && previousFirst">
              采用后，{{ current.position?.shot }} 将接替 {{ previousFirst }} 首拍。播放顺序不变。
            </p>
            <div v-if="writer" class="row">
              <button
                class="btn"
                :disabled="busy || dirty || generating || recovery"
                @click="decide(field, s, 'keep')"
              >
                {{ old ? '忽略旧建议' : '保留现稿' }}</button
              ><button
                v-if="!old"
                class="btn"
                :disabled="busy || dirty || generating || recovery"
                @click="decide(field, s, 'adopt')"
              >
                {{ field === 'first' && s.value === '1' ? '改由 ' + current.position?.shot + ' 首拍' : '采用这一处' }}
              </button>
            </div>
          </div>
          <div v-if="!script && !missingVersion && (writer || project.production_phase)" :hidden="!!skill">
            <div v-if="(formal && !personalFrame) || project.production_phase" class="shoot-approved">
              <template v-if="shotInfo">
                <p>{{ shotInfo.prompt.replace(/^<Picture 1>\s*/, '') }}</p>
                <p>{{ shotInfo.model }} · {{ shotInfo.seconds }} 秒 · {{ shotInfo.status==='preview'?'待确认':'已审稿' }}</p>
                <small v-if="needsFrame">首帧显示后即可确认。</small>
                <button v-if="!retryShoot" class="btn primary" data-testid="shoot-action" :disabled="generating || dirty || busy || needsFrame" @click="shoot">
                  {{ generating?'核对中…':shotInfo.status==='preview'?'确认拍摄稿':checkAttempt || shotInfo.status==='submitted'?'查询原任务':'生成视频' }}
                </button>
              </template>
              <small v-if="shootHint && (shootStatus || !shotInfo)" role="status">{{ shootHint }}</small>
              <button v-if="retryShoot" class="btn" :disabled="generating || busy" @click="refresh">刷新拍摄稿</button>
              <RouterLink v-else-if="navigation" :to="link('production', continuePosition)">查看本镜详情</RouterLink>
            </div>
            <WorkbenchGeneration
              v-else
              :key="current.key"
              :project="project"
              :object="current.key"
              :medium="generationMedium"
              :shot-frame="personalFrame"
              :sample-selected="sampleSelected"
              :project-aspect="personalFrame ? projectAspect(reader.content) : undefined"
              :shot-seconds="shotSeconds || undefined"
              :frame-ready="frameReady"
              :disabled="!!skill || busy || recovery || conflict || unresolved"
              :unsaved="dirty"
              :prepare="saveBeforeAction"
              :fields="generationFields"
              @pending="generating = $event"
              @record="save($event)"
            />
          </div>
        </div>
      </div>
    </template>
  </section>
</template>

<style scoped>
.shoot-frame {display:flex;align-items:center;gap:10px;margin:8px 0}
.shoot-frame :deep(.project-media){width:94px;height:72px;flex:none}
.shoot-approved {display:grid;gap:12px}
.workbench {
  color: var(--ink);
  container: project-workbench / inline-size;
}
.stageview,
.editor {
  grid-template-columns: minmax(0, 1fr);
}
.preview,
.preview > div {
  min-width: 0;
}
.workbench,
.box,
fieldset {
  display: grid;
  gap: 16px;
  min-width: 0;
  align-content: start;
}
.desk,
.tiles,
.pair {
  display: grid;
  gap: 18px;
  grid-template-columns: repeat(3, minmax(0, 1fr));
}
.desk {
  grid-template-columns: minmax(0, 1.85fr) minmax(340px, 1fr);
}
.desk.writing {
  grid-template-columns: minmax(320px, 1fr) minmax(0, 1.65fr);
}
.writing .editor {
  grid-area: 1/1;
}
.writing .preview {
  background: transparent;
  padding: 0;
}
.song-lyrics {
  display: grid;
  gap: 8px;
  margin-top: 12px;
}
.song-lyrics textarea {
  line-height: 1.8;
  background: var(--panel);
}
.manuscript textarea {
  border: 0;
  border-top: 1px solid var(--line);
  border-radius: 0;
  font-family: Georgia, 'Songti SC', serif;
  font-size: 17px;
  line-height: 2;
  background: transparent;
}
.writing .stageview > .btn {
  justify-self: end;
}
.pair {
  grid-template-columns: repeat(2, minmax(0, 1fr));
}
.box {
  padding: 20px;
  background: var(--subtle);
  border: 1px solid var(--line);
  border-radius: 14px;
  overflow-wrap: anywhere;
}
.stage,
.row {
  display: flex;
  gap: 10px;
  flex-wrap: wrap;
  align-items: center;
}
.stage {
  justify-content: space-between;
  font-weight: 600;
}
.workbench > .board {
  margin: 0;
}
.stage:hover,
.btn[aria-pressed='true'] {
  color: var(--accent);
  border-color: var(--accent);
}
.scroll {
  flex-wrap: nowrap;
  overflow: auto;
  padding: 3px;
}
.draft-filter {
  position: sticky;
  left: 0;
  width: auto;
  flex: none;
  background: var(--panel);
}
.scroll button {
  white-space: nowrap;
}
.stageview {
  min-height: 52vh;
}
.preview.shooting { --shot-height: min(50dvh, 640px); min-height: 0; }
.shooting.pair h3 { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; margin: 0 0 8px; }
.shooting :deep(.shot-run) { height: var(--shot-height); grid-template: minmax(0,1fr) / minmax(0,1fr); }
.shooting :deep(.shot-run video) { height: 100%; min-height: 0; }
.shooting :deep(.shot-run .project-media.image) { width: 100%; display: grid; grid-template: minmax(0,1fr) / minmax(0,1fr); }
.shooting :deep(.project-media.image) { height: var(--shot-height); }
.shooting :deep(video) { max-height: var(--shot-height); object-fit: contain; }
.shot-cards :deep(.shot-run.compact),
.shot-cards :deep(.project-media.thumbnail.contain) {
  width: min(100%, 384px);
  aspect-ratio: 16 / 9;
  margin-inline: auto;
  display: grid;
  grid-template: minmax(0, 1fr) / minmax(0, 1fr);
}
.shot-cards :deep(.media-state), .shooting :deep(.media-state) { min-height: 0; }
.shoot-frame :deep(.image-open),
.shot-cards :deep(.video-open),
.shot-cards :deep(.image-open),
.shooting :deep(.image-open) {
  grid-template: minmax(0, 1fr) / minmax(0, 1fr);
}
.shoot-frame :deep(.image-open img),
.shot-cards :deep(.video-poster),
.shot-cards :deep(.image-open img),
.shooting :deep(.image-open img) {
  width: 100%;
  height: 100%;
  min-height: 0;
  object-fit: contain;
  object-position: center;
}
.shot-caption { margin: 12px 0 0; line-height: 1.65; white-space: pre-wrap; }
.pictures.pair {
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}
.pictures.pair h3 {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  margin: 0 0 8px;
}
.pictures :deep(.project-media.image) {
  height: clamp(180px, 50vh, 700px);
}
.picture-card :deep(.project-media.image) {
  height: clamp(160px, 34vh, 440px);
}
.pictures :deep(.image-open img),
.picture-card :deep(.image-open img) {
  height: 100%;
  min-height: 0;
  object-fit: contain;
}
.pictures :deep(.image-open),
.picture-card :deep(.image-open) {
  grid-template: minmax(0, 1fr) / minmax(0, 1fr);
}
.picture-strip {
  display: flex;
  gap: 10px;
  overflow-x: auto;
  padding: 3px;
  min-width: 0;
}
.picture-strip button {
  flex: 0 0 112px;
  min-width: 0;
  overflow: hidden;
  border: 1px solid var(--line);
  border-radius: 8px;
  background: var(--bg);
  color: inherit;
  padding: 4px;
  cursor: pointer;
}
.picture-strip button[aria-pressed=true] { outline: 2px solid currentColor; }
.picture-strip .visible-thumbnail { height: 80px; }
.picture-strip button > span:last-child {
  display: block;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  margin-top: 4px;
}
.preview {
  padding: 16px;
  min-height: 36vh;
  background: var(--bg);
  border-radius: 10px;
}
.copy,
dd,
.suggest p,
.prior {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.copy {
  line-height: 1.9;
  padding: 10px;
}
.editor .row {
  justify-content: space-between;
}
h2 {
  font-size: 19px;
}
h3 {
  font-size: 15px;
}
fieldset {
  border: none;
}
summary {
  cursor: pointer;
}
label {
  display: grid;
  gap: 6px;
  margin: 8px 0;
}
small,
dt,
.prior,
.help {
  color: var(--muted);
  font-size: 13px;
}
.suggest {
  border-left: 3px solid var(--accent);
  padding: 10px;
  display: grid;
  gap: 9px;
  background: var(--panel);
}
.workbench :deep(select),
.workbench :deep(input),
textarea {
  max-width: 100%;
  min-width: 0;
  color: var(--ink);
  background: var(--shell-panel);
  border: 1px solid var(--line);
  border-radius: 8px;
  padding: 9px;
}
textarea {
  width: 100%;
  resize: vertical;
}
.workbench .item-name {
  background: transparent;
  border-color: transparent;
  font-size: 19px;
  font-weight: 600;
  width: clamp(130px, 55%, 500px);
}
.workbench .item-name:hover,
.workbench .item-name:focus {
  border-color: var(--line-strong);
}
@container project-workbench (max-width: 960px) {
  .desk,
  .desk.writing {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
@container project-workbench (max-width: 740px) {
  .desk,
  .desk.writing,
  .pair {
    grid-template-columns: minmax(0, 1fr);
  }
  .preview.shooting { --shot-height: min(40dvh, 360px); }
  .writing .editor {
    grid-area: auto;
  }
  .writing .manuscript textarea {
    height: clamp(240px, 47vh, 540px);
  }
  .stageview {
    min-height: 0;
  }
  .preview {
    min-height: 120px;
  }
}
@media (max-width: 960px) {
  .tiles {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
@media (max-width: 740px) {
  .tiles {
    grid-template-columns: minmax(0, 1fr);
  }
}
.tiles.story-links {
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 138px), 1fr));
  gap: 10px;
}
.story-links .stage {
  padding: 16px 12px;
  gap: 4px;
}
</style>
