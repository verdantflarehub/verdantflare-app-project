<script setup lang="ts">
import {shotSamples} from '../../platform/shot-samples'
import {shotVideo,linkedVideo} from '../../platform/shot-video'
import ShotRunVideo from './ShotRunVideo.vue'
import {boardImages} from '../../platform/shot-board'
import {workMedia} from '../../platform/production-board'
import {readShotChoices} from '../../platform/shot-selection'
import {useProductionWatch} from '../../platform/production-watch'
import {framePin, shotFrames} from '../../platform/shot-work'
import {fixedFrame, shotRange, throughShot, type ShotPick} from '../../platform/shot-range'
import ShotPreparation from './ShotPreparation.vue'
import ShotChanges from './ShotChanges.vue'
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter, type RouteLocationRaw } from 'vue-router'
import { useHost } from '../../platform/host'
import { reviewPath } from '../../platform/set-review'
import { spaceReviewTarget } from '../../platform/drama-set-review'
import { rememberReviewContext, reviewContextKey } from '../../platform/set-review-memory'
import { ProjectReader, projectContentView, type DramaGlobal, type DramaScene, type DramaShot } from '../../platform/project-reader'
import { dramaText, materialPreview, stagePreview, shotSummary, type ShotPreview } from '../../platform/drama-presentation'
import { dramaDocumentVersion, workbench } from '../../platform/workbench'
import ShotOrder from '../ShotOrder.vue'
import ShotLook from './ShotLook.vue'
import DramaDocument from './DramaDocument.vue'
import { searchTerms, shotLocations } from '../../platform/drama-search'
import { duplicateNames, defaultLookImpact, defaultLookVersion } from '../../platform/shot-looks'
import DramaProse from './DramaProse.vue'
import ProjectMedia from '../ProjectMedia.vue'

const props = defineProps<{
  reader: ProjectReader
  q: (key: string) => string
  link: (change: Record<string, string | undefined>) => RouteLocationRaw
  materialLink: (g: DramaGlobal, version?: string, state?: string) => RouteLocationRaw
  shotLink: (sceneKey: string, shotKey: string, tab?: string) => RouteLocationRaw
}>()

const emit = defineEmits<{returnTo:[path:string,scroll:number];shoot:[key:string];saved:[];updated:[reader:ProjectReader]}>()
const router = useRouter(), route = useRoute(), { appSDK, dashboardHost } = useHost()
const reviewVersions = ref<Record<string, string>>({})
const reviewTarget = (g: DramaGlobal) => spaceReviewTarget(project.value.project_id, project.value.revision_id, g, reviewVersions.value[g.key])
function openSetReview(g: DramaGlobal) {
  const target = reviewTarget(g)
  if (!target) return
  rememberReviewContext(reviewContextKey(appSDK.context.get(), project.value.project_id), route.fullPath, dashboardHost.getScroll(), undefined, undefined, project.value.manifest.name, g.name)
  void router.push(reviewPath(target))
}
const project = computed(() => props.reader.project!)
const drama = computed(() => projectContentView(project.value, props.reader.content)!.ai_short_drama!)
const episode = computed(() => props.q('episode') ? drama.value.episodes.find(e => e.key === props.q('episode')) : drama.value.episodes[0])
const activeScene = computed(() => props.q('scene') ? episode.value?.scenes.find(s => s.key === props.q('scene')) : undefined)
const scopedScenes = computed(() => props.q('scene') ? (activeScene.value ? [activeScene.value] : []) : (episode.value?.scenes || []))
const scopedShots = computed(() => scopedScenes.value.flatMap(s => s.shots))
const matches = (text: string) => !props.q('find') || text.toLocaleLowerCase().includes(props.q('find').toLocaleLowerCase())
const locations = computed(() => drama.value.globals.filter(g => g.kind === 'location' && matches(g.name + ' ' + (g.description || ''))))
const human = (text?: string | null) => dramaText(text, drama.value).replace(/\*\*/g, '').replace(/^\s*\||\|\s*$/g, '').replace(/\s*\|\s*/g, ' · ').trim()

function filePath(fileId: string): string | undefined {
  try { return props.reader.file(fileId).path } catch { return project.value.manifest.files.find(f => f.file_id === fileId)?.path }
}

const paused=useProductionWatch(()=>{},()=>{},false)
const currentWall=computed(()=>{
  const view=props.q('view'), p=project.value
  return (!view || view==='quality') && p.can_write && p.head_revision_id===p.revision_id &&
    (scopedShots.value.some(sh=>sh.result_file_ids?.length) || p.manifest.files.some(f=>workMedia(f.path)==='video'))
})
const choices=ref<Awaited<ReturnType<typeof readShotChoices>>>()
watch([currentWall,paused,()=>props.reader,()=>project.value.revision_id],async (_,__,cleanup)=>{
  choices.value=undefined
  if (!currentWall.value || paused.value) return
  const op=new AbortController()
  cleanup(()=>op.abort())
  try {
    const lookup=await readShotChoices(props.reader,op.signal)
    if (!op.signal.aborted) choices.value=lookup
  } catch { /* Show unverified status until the next refresh. */ }
},{immediate:true})
const wallChoices=computed(()=>new Map(scopedScenes.value.flatMap(scene=>scene.shots.map(sh=>
  [sh,choices.value?.(episode.value!.key,scene.key,sh)] as const))))

const samples = computed(() => {
  const clips = shotSamples(project.value,props.reader.content)
  return new Map(scopedScenes.value.flatMap(scene => scene.shots.map(shot =>
    [shot,clips.get(['shot',episode.value?.key,scene.key,shot.key].join('/'))?.[0]] as const)))
})

function previewOf(sh: DramaShot): ShotPreview {
  const match=found.value?.get(sh) || sh
  if(props.q('view')==='quality' && !wallChoices.value.get(sh)?.range){
    const wait=currentWall.value && (!wallChoices.value.get(sh) || wallChoices.value.get(sh)?.single.conflict)
    const fileId=shotVideo(sh,files.value,wallChoices.value.get(sh)?.single.file)
    const sample = !fileId && !linkedVideo(project.value,sh) && samples.value.get(sh)
    if (sample) return {tier:'ready',kind:'video',fileId:sample.file,selected:false,badge:sample.label}
    const selected=!!fileId && (wallChoices.value.get(sh)?.single.file || sh.selected_result_file_id)===fileId
    return {tier:fileId?'ready':'missing',kind:fileId?'video':null,fileId,selected,badge:wait?'选用待核对':selected?'整镜已选用':'待选'}
  }
  const result=currentWall.value ? wallChoices.value.get(sh) : undefined
  if (currentWall.value && !result)
    return {...stagePreview(sh,props.q('view'),filePath),selected:false,badge:'选用待核对'}
  const range=result?.range
  if (range==='unverified') return {tier:'missing',kind:null,selected:false,badge:'合拍待核对'}
  if (range) return {tier:'ready',kind:'video',fileId:range.file,selected:range.selected,
    badge:range.changed?'原合拍已选用 · 参考已改':range.selected?'合拍已选用':'合拍待选'}
  // A version-specific search previews exactly that version, never the
  // standalone image. Preparing a range uses the original shots below.
  if (match===sh && (board.value || (!props.q('view') && !sh.result_file_ids?.length))) {
    const pin=framePin(sh,adoptions.value.get(sh),files.value)
    if (pin===null) return {tier:'missing',kind:null,selected:false,badge:'请核对版本'}
    if (pin) return {tier:'ready',kind:'image',fileId:pin,selected:true,badge:'已选用'}
  }
  if (result && sh.result_file_ids?.length) {
    const choice=result.single
    if (choice.conflict || (choice.file && !sh.result_file_ids.includes(choice.file))) {
      return {...stagePreview(sh,props.q('view'),filePath),selected:false,badge:'选用待核对'}
    }
    if (choice.file && filePath(choice.file))
      return {tier:'ready',kind:'video',fileId:choice.file,selected:true,badge:'整镜已选用'}
  }
  const preview=stagePreview(match,props.q('view'),filePath)
  if (match!==sh && preview.version && !preview.selected) preview.badge='仅查看 · 未选用'
  return preview
}

const searchDraft = ref(props.q('find'))
const isImeComposing = ref(false)
const activeCardIndex = ref(0)
watch(() => props.q('find'), value => { searchDraft.value = value })

function search() {
  if (isImeComposing.value) return
  void router.replace(props.link({ shot: undefined, find: searchDraft.value.trim() || undefined }))
}
function onSearchCompositionEnd() {
  isImeComposing.value = false
}
function onSearchKeydown(e: KeyboardEvent) {
  if (e.isComposing || e.keyCode === 229) return
}

const board = computed(() => props.q('view') === 'boards')
const savedWork=computed(()=>workbench(project.value))
const work = computed(() => board.value ? savedWork.value : {})
const notes = computed(() => new Map(scopedScenes.value.flatMap(s => s.shots.map(sh =>
  [sh, work.value[['shot', episode.value?.key, s.key, sh.key].join('/')]] as const))))
const files=computed(()=>new Map(project.value.manifest.files.map(f=>[f.file_id,f])))
const adoptions=computed(()=>new Map(scopedScenes.value.flatMap(s=>s.shots.map(sh=>
  [sh,savedWork.value[['frame',episode.value?.key,s.key,sh.key].join('/')]?.adopted] as const))))
// Index once per episode. Keep the original board text separate from the live cast.
const recasts = computed(()=>{
  const labels=new Map<DramaShot,string>()
  if(!episode.value)return labels
  const byKey=new Map(episode.value.scenes.flatMap(s=>s.shots.map(sh=>[s.key+'/'+sh.key,sh] as const)))
  const cast=new Map(drama.value.globals.filter(g=>g.kind==='character').map(g=>[g.key,g]))
  const duplicates=duplicateNames(cast.values())
  for(const u of drama.value.usages || []){
    if(!u.replaces_global_key || u.target.episode_key!==episode.value.key)continue
    const shot=byKey.get(u.target.scene_key+'/'+u.target.shot_key), g=cast.get(u.global_key)
    if(!shot || !g)continue
    const name=duplicates.has(g.name)?g.name+'（'+g.key+'）':g.name
    const state=g.states.find(s=>s.key===u.state_key)?.name
    labels.set(shot,[labels.get(shot),[name,state].filter(Boolean).join(' · ')].filter(Boolean).join('、'))
  }
  for(const [object,row] of Object.entries(work.value)){
    if(!row.adopted?.human || !/^look\/[^/]+\/[^/]+$/.test(object))continue
    const [,material,state]=object.split('/')
    const g=drama.value.globals.find(g=>g.key===material)
    if(!g)continue
    const version=defaultLookVersion(g,state)
    const v=g.versions.find(v=>v.key===version)
    if(!v)continue
    for(const {target} of defaultLookImpact(drama.value,material,state).update){
      if(target.episode!==episode.value.key)continue
      const shot=byKey.get(target.scene+'/'+target.shot)
      if(shot)labels.set(shot,[labels.get(shot),g.name+' · '+v.label].filter(Boolean).join('、'))
    }
  }
  return labels
})
const locationsByShot = computed(() => episode.value
  ? shotLocations(episode.value,drama.value.episodes.indexOf(episode.value)) : new Map<DramaShot,string>())
const terms = computed(() => searchTerms(props.q('find')))
const promptFiles = computed(() => new Set(project.value.manifest.files.filter(f=>f.role==='prompt').map(f=>f.file_id)))
const prompts = (v: DramaShot['versions'][number]) =>
  (v.generation_record_file_ids || []).filter(id=>promptFiles.value.has(id))
// Scope matches by version, so a query for an older draft shows that draft's
// picture and records together. Selecting a search result never changes the shot.
const found = computed(() => {
  if (!terms.value.length) return
  const matches = new Map<DramaShot,DramaShot>()
  for (const sh of scopedShots.value) {
    const row = board.value ? notes.value.get(sh) : undefined
    const text = searchTerms([locationsByShot.value.get(sh), recasts.value.get(sh), row?.board?.value,
      row?.camera?.value, human(sh.overview), shotSummary(sh.overview, drama.value)].join(' ')).join(' ')
    const missing = terms.value.filter(term=>!text.includes(term))
    if (!missing.length) {
      matches.set(sh,sh)
    } else if (board.value) {
      const versions = sh.versions.filter(v=>{
        if (v.purpose!=='storyboard' && v.purpose!=='keyframe') return false
        const versionText = searchTerms([v.key,v.label,prompts(v).length?'提示词':''].join(' ')).join(' ')
        return missing.every(term=>versionText.includes(term))
      })
      if (versions.length) matches.set(sh,{...sh,versions,image_file_id:null})
    }
  }
  return matches
})
function shotMatches(sh: DramaShot) {
  if (found.value && !found.value.has(sh)) return false
  const preview = previewOf(sh)
  if(props.q('view')==='quality')return !!preview.fileId || !!wallChoices.value.get(sh)?.range || !!linkedVideo(project.value,sh)
  const status = props.q('status') || 'all'
  if (['boards','quality'].includes(props.q('view'))) {
    if(status==='ready')return preview.tier==='ready'
    if(status==='missing')return preview.tier==='missing'
    return true
  }
  if (status === 'ready') return preview.tier === 'ready' || sh.versions.length > 0
  if (status === 'previs') return preview.tier === 'previs'
  if (status === 'missing') return preview.tier === 'missing' && !sh.versions.some(v => v.purpose === 'whitebox')
  return true
}

const visibleScenes = computed(() => scopedScenes.value.filter(s => s.shots.some(shotMatches)))
function orderedShots(scene:DramaScene){
  const matches=scene.shots.filter(shotMatches)
  return props.q('view')==='quality' ? matches.sort((a,b)=>Number(previewOf(a).selected)-Number(previewOf(b).selected)) : matches
}
function posterOf(shot:DramaShot){
  const pin=framePin(shot,adoptions.value.get(shot),files.value)
  return pin===undefined ? stagePreview(shot,'boards',filePath).fileId : pin
}
const flatVisibleShotKeys = computed(() => visibleScenes.value.flatMap(s => orderedShots(s).map(sh => `${s.key}:${sh.key}`)))

const picked = computed(() => {
  if (!board.value || !props.q("shot")) return
  const requested = props.q('shot')
  const scene = requested ? activeScene.value : visibleScenes.value[0]
  if (!scene) return
  const shot = requested ? scene.shots.find(s => s.key === requested) : scene.shots.find(shotMatches)
  if (!shot || (terms.value.length && !found.value?.has(shot))) return
  const index = scene.shots.indexOf(shot)
  const neighbors = [scene.shots[index - 1], scene.shots[index + 1]]
  const versions = shot.versions.filter(v => v.purpose === 'storyboard' || v.purpose === 'keyframe')
  const preview = previewOf(shot)
  return {scene, shot, neighbors, versions, preview}
})
const writable=computed(()=>!project.value.production_phase && !!project.value.can_write && project.value.revision_id===project.value.head_revision_id && !!props.reader.content?.ai_short_drama)
const multi=ref(false), preparing=ref(false)
const picks=ref<ShotPick[]>([])
const drafts=ref<Record<string,string>>({})
watch(()=>project.value.revision_id,()=>{drafts.value={}})
const selection=computed(()=>shotRange(drama.value,episode.value?.key||'',picks.value,work.value))
const rangeRows=computed(()=>selection.value.rows?.map(row=>({
  ...row,frames:preparing.value ? shotFrames(row.shot,files.value,adoptions.value.get(row.shot)) : []
})))
const startScene=computed(()=>episode.value?.scenes.find(s=>s.key===picks.value[0]?.scene))
const includesShot=(scene:string,shot:string)=>picks.value.some(p=>p.scene===scene && p.shot===shot)
function toggleShot(scene:string,shot:string){
  if(preparing.value)return
  picks.value=includesShot(scene,shot)?picks.value.filter(p=>p.scene!==scene || p.shot!==shot):[...picks.value,{scene,shot}]
}
function toggleMulti(){
  preparing.value=false
  multi.value=!multi.value
  picks.value=[]
}
function chooseThrough(event:Event){
  const end=(event.target as HTMLSelectElement).value
  if(end && startScene.value)picks.value=throughShot(startScene.value,picks.value[0].shot,end)
}
watch([()=>project.value.project_id,()=>props.q('view'),()=>episode.value?.key,()=>props.q('scene'),()=>props.q('shot'),()=>props.q('find'),()=>props.q('status')],()=>{
  multi.value=false;preparing.value=false;picks.value=[]
})
const frameKey=computed(()=>['frame',episode.value?.key,picked.value?.scene.key,picked.value?.shot.key].join('/'))
const frameLabel=computed(()=>work.value[frameKey.value]?.adopted?.human || project.value.production_phase ||
  (picked.value && fixedFrame(picked.value.shot)) ? '拍摄用图' : '本镜原图')
const images=computed(()=>picked.value ? boardImages(picked.value.shot,files.value,work.value[frameKey.value]) : [])
const base=ref<string>(),locked=ref(false)
const shown=computed(()=>base.value!==undefined && (!base.value || images.value.includes(base.value)) ? base.value :
  images.value.find(id=>id===picked.value?.preview.fileId) || images.value[0] || '')
const gallery=computed(()=>({
  id:project.value.project_id+'/'+frameKey.value,index:images.value.indexOf(shown.value),
  items:images.value.map((fileId,i)=>({fileId,label:picked.value!.shot.title+' · '+(i+1)}))
}))
watch([frameKey,()=>project.value.project_id],()=>{base.value=undefined;locked.value=false})
function showFrame(id:string){if(!locked.value)base.value=id}
const wall=ref<{path:string;scroll:number}>()
function rememberWall(){
  wall.value={path:route.fullPath,scroll:dashboardHost.getScroll()}
  if(props.q('view')==='quality')emit('returnTo',wall.value.path,wall.value.scroll)
}
watch(()=>route.fullPath,path=>{
  if(path===wall.value?.path)dashboardHost.restoreScroll(wall.value.scroll)
},{flush:'post'})
const groups=computed(()=>{
  const here=picked.value
  if(!here || !episode.value)return []
  const prefix='range/'+episode.value.key+'/'+here.scene.key+'/'
  return Object.entries(work.value).flatMap(([key,row])=>{
    if(!key.startsWith(prefix)||!row.order?.human)return []
    try{
      const keys:unknown=JSON.parse(row.order.value)
      if(!Array.isArray(keys)||!keys.every(k=>typeof k==='string')||!keys.includes(here.shot.key))return []
      const list=keys.map(shot=>({scene:here.scene.key,shot}))
      const current=shotRange(drama.value,episode.value!.key,list,work.value)
      return [{key,list,clip:!!row.candidate?.file_version,label:keys[0]+' – '+keys.at(-1),valid:current.object===key && current.order===row.order.value}]
    }catch{return []}
  })
})
watch([flatVisibleShotKeys, picked], ([keys, selected]) => {
  const current = selected && keys.indexOf(selected.scene.key + ':' + selected.shot.key)
  activeCardIndex.value = current != null && current >= 0 ? current : 0
}, { immediate:true })

function shotFlatIndex(sceneKey: string, shotKey: string): number {
  const idx = flatVisibleShotKeys.value.indexOf(`${sceneKey}:${shotKey}`)
  return idx >= 0 ? idx : 0
}

function slateHint(shot:DramaShot) {
  if (previewOf(shot).tier==='previs') return '白模工程已登记 · 待渲染画面'
  if (board.value) return '文字分镜'
  const result=wallChoices.value.get(shot)
  return currentWall.value && (!result || result.range==='unverified') ? '查看镜头' : '待生成镜头画面 · 查看镜头'
}

function shotNumber(scene:DramaScene, shot:DramaShot) {
  return '第 '+(scene.shots.indexOf(shot)+1)+' 镜'
}

function sceneStats(s: DramaScene): string {
  const known = s.shots.flatMap(sh => sh.duration_seconds == null ? [] : [sh.duration_seconds])
  const missing = s.shots.length - known.length
  const total = Number(known.reduce((sum, seconds) => sum + seconds, 0).toFixed(6))
  const timing = missing ? (known.length ? `已知 ${total} 秒 · ` : '') + `${missing} 镜时长未定` : `计划 ${total} 秒`
  if (terms.value.length) return '找到 '+s.shots.filter(shotMatches).length+' 镜 · 本场共 '+s.shots.length+' 镜'
  const visualCount = s.shots.filter(sh => previewOf(sh).tier !== 'missing').length
  return `${s.shots.length} 镜 · ${timing} · ${visualCount}/${s.shots.length} 已有画面`
}

function onCardHover(event: MouseEvent, playing: boolean) {
  const card = event.currentTarget as HTMLElement | null
  const video = card?.querySelector<HTMLVideoElement>('video.thumb-video')
  if (!video) return
  if (playing) {
    void video.play().catch(() => {})
  } else {
    video.pause()
    try { video.currentTime = 0.001 } catch { /* Ignore unready media */ }
  }
}

function onGridKeydown(e: KeyboardEvent) {
  if (e.isComposing || e.keyCode === 229) return
  if (!['ArrowRight', 'ArrowLeft', 'ArrowDown', 'ArrowUp', 'Home', 'End'].includes(e.key)) return
  const grid = e.currentTarget as HTMLElement | null
  if (!grid) return
  const cards = Array.from(grid.querySelectorAll<HTMLElement>('.roving-item'))
  const current = (e.target as HTMLElement | null)?.closest<HTMLElement>('.roving-item')
  const idx = current ? cards.indexOf(current) : activeCardIndex.value
  if (idx < 0 || !cards.length) return
  e.preventDefault()
  const firstRect = cards[0]?.getBoundingClientRect()
  let cols = 1
  if (firstRect && firstRect.width > 0) {
    cols = Math.max(1, cards.filter(c => Math.abs(c.getBoundingClientRect().top - firstRect.top) < 8).length)
  } else {
    cols = Math.max(1, getComputedStyle(grid).gridTemplateColumns.split(' ').filter(Boolean).length || 3)
  }
  let next = idx
  if (e.key === 'ArrowRight') next = Math.min(cards.length - 1, idx + 1)
  else if (e.key === 'ArrowLeft') next = Math.max(0, idx - 1)
  else if (e.key === 'ArrowDown') next = Math.min(cards.length - 1, idx + cols)
  else if (e.key === 'ArrowUp') next = Math.max(0, idx - cols)
  else if (e.key === 'Home') next = 0
  else if (e.key === 'End') next = cards.length - 1
  activeCardIndex.value = next
  cards[next]?.focus()
}
</script>

<template>
  <template v-if="q('view') === 'spaces'">
    <div class="production-toolbar" role="toolbar" aria-label="场景白模与灯光工具栏">
      <form class="search toolbar-search" @submit.prevent="search">
        <input
          v-model="searchDraft"
          type="search"
          aria-label="搜索场景空间"
          placeholder="搜索场景名称或状态"
          @compositionstart="isImeComposing = true"
          @compositionend="onSearchCompositionEnd"
          @keydown="onSearchKeydown"
        >
        <button class="btn toolbar-btn" type="submit">搜索</button>
      </form>
      <RouterLink class="btn toolbar-btn spaces-btn" :to="link({ view: undefined, find: undefined })">镜头制作分镜墙</RouterLink>
    </div>

    <div class="production-grid shot-wall-grid" data-roving-grid="true" @keydown="onGridKeydown">
      <article v-for="(g, idx) in locations" :key="g.key" class="production-card shot-card">
        <div class="shot-stage">
          <ProjectMedia v-if="materialPreview(g, filePath).fileId" :reader="reader" :file-id="materialPreview(g, filePath).fileId" kind="image" :label="g.name" thumbnail :edge="640" />
          <RouterLink v-else class="shot-slate" :to="materialLink(g)" tabindex="-1" :aria-label="g.name">
            <span class="slate-code">SPACE · {{ g.key.toUpperCase() }}</span>
            <span class="slate-hint">场景空间白模与灯光设定</span>
          </RouterLink>
          <span class="hud-pill hud-tl">场景空间</span>
          <span class="hud-pill hud-tr tabular-nums" :class="g.versions.some(v => v.purpose === 'whitebox') ? 'tier-ready' : 'tier-previs'">
            <i class="hud-dot" aria-hidden="true" />{{ g.versions.some(v => v.purpose === 'whitebox') ? '已有白模版本' : '白模待补充' }}
          </span>
        </div>
        <RouterLink class="shot-body roving-item" :tabindex="idx === activeCardIndex ? 0 : -1" :to="materialLink(g)" @focus="activeCardIndex = idx">
          <div class="shot-head">
            <h3>{{ g.name }}</h3>
            <span class="shot-segment-count tabular-nums">{{ g.states.length }} 状态</span>
          </div>
          <p class="shot-summary">{{ g.states.length ? `${g.states.length} 种场景状态 · ${g.states.map(s => s.name).join('、')}` : human(g.description) || '查看场景空间、白模工程与灯光状态设定。' }}</p>
        </RouterLink>
        <select v-if="g.versions.length > 1" v-model="reviewVersions[g.key]" :aria-label="g.name + ' 的审阅版本'">
          <option :value="undefined">{{ materialPreview(g, filePath).version ? '当前预览版本' : '选择审阅版本' }}</option>
          <option v-for="v in g.versions" :key="v.key" :value="v.key">{{ g.states.find(s => s.key === v.state_key)?.name || '场景状态' }} · {{ v.label }}</option>
        </select>
        <button class="btn" :disabled="!reviewTarget(g)" @click="openSetReview(g)">片场审阅 →</button>
      </article>
    </div>
    <p v-if="!locations.length" class="empty">暂无匹配的场景空间。</p>
  </template>

  <template v-else>
    <div v-if="!picked || multi" class="production-toolbar" role="toolbar" aria-label="镜头制作筛选工具栏">
      <select
        aria-label="分集"
        class="toolbar-select"
        :value="episode?.key"
        @change="router.replace(link({ episode: ($event.target as HTMLSelectElement).value, scene: undefined, shot: undefined }))"
      >
        <option v-for="e in drama.episodes" :key="e.key" :value="e.key">{{ e.title }}</option>
      </select>

      <select
        aria-label="场次筛选"
        class="toolbar-select"
        :value="q('scene') || ''"
        @change="router.replace(link({ episode: episode?.key, scene: ($event.target as HTMLSelectElement).value || undefined, shot: undefined }))"
      >
        <option value="">全部场次 ({{ episode?.scenes.length ?? 0 }})</option>
        <option v-for="s in episode?.scenes" :key="s.key" :value="s.key">{{ s.title }} ({{ s.shots.length }})</option>
      </select>

      <select
        v-if="q('view')!=='quality'" aria-label="制作筛选"
        class="toolbar-select"
        :value="q('status') || 'all'"
        @change="router.replace(link({ shot: undefined, status: ($event.target as HTMLSelectElement).value === 'all' ? undefined : ($event.target as HTMLSelectElement).value }))"
      >
        <option value="all">全部镜头 ({{ scopedShots.length }})</option>
        <option value="ready">已有制作成果</option>
        <option v-if="!['boards','quality'].includes(q('view'))" value="previs">机位预演与白模</option>
        <option value="missing">{{q('view')==='quality'?'尚无镜头结果':q('view')==='boards'?'待补分镜':'白模待补充'}}</option>
      </select>

      <form class="search toolbar-search" @submit.prevent="search">
        <input
          v-model="searchDraft"
          type="search"
          aria-label="搜索镜头"
          :placeholder="board ? '搜索镜号、镜名或提示词' : '搜索镜号、机位或画面动作'"
          @compositionstart="isImeComposing = true"
          @compositionend="onSearchCompositionEnd"
          @keydown="onSearchKeydown"
        >
        <button class="btn toolbar-btn" type="submit">搜索</button>
      </form>

      <button v-if="board && writable && visibleScenes.length" class="btn toolbar-btn" data-testid="range-toggle" :disabled="locked" :aria-pressed="multi" @click="toggleMulti">{{multi?'退出多选':'多选'}}</button>
      <RouterLink v-if="!board && q('view')!=='quality'" class="btn toolbar-btn spaces-btn" :to="link({ view: 'spaces', find: undefined })">场景白模与灯光</RouterLink>
    </div>

    <p v-if="q('scene') && !activeScene" class="empty">当前修订没有此场次，请切换全部场次查看。</p>

    <p v-else-if="board && q('shot') && !activeScene?.shots.some(sh => sh.key === q('shot'))" class="empty">当前修订没有这个镜头。
      <RouterLink :to="link({ shot: undefined })">返回整场分镜</RouterLink>
    </p>
    <div v-else-if="visibleScenes.length || picked" :class="{ storyboard: board, 'changing-frame': picked && !multi, multi }">
    <section v-if="picked && !multi" class="frame-view">
      <header>
        <RouterLink class="btn" :to="wall?.path || link({shot:undefined,version:undefined})" replace>返回分镜</RouterLink>
        <strong>{{picked.shot.key}} · {{picked.shot.title}}</strong>
        <span v-if="shown && shown===picked.shot.image_file_id">{{frameLabel}}</span>
      </header>
      <ProjectMedia v-if="shown" class="frame-main" :reader="reader" kind="image" :file-id="shown" thumbnail contain :edge="640"
        :label="picked.shot.title" :gallery="gallery" @gallery-pick="showFrame"/>
      <div v-else class="frame-main empty">{{images.length?'从头画':'画第一张分镜图'}}<p>{{shotSummary(picked.shot.overview,drama)}}</p></div>
      <div v-if="images.length>1 || (!shown && images.length)" class="frame-strip" aria-label="本镜候选">
        <button v-for="(id,i) in images" :key="id" :data-testid="'frame-candidate-'+i" :disabled="locked" :aria-pressed="shown===id" @click="showFrame(id)">
          <ProjectMedia inert :reader="reader" kind="image" :file-id="id" thumbnail contain :label="'候选 '+(i+1)"/>
          {{id===picked.shot.image_file_id?frameLabel:'候选 '+(i+1)}}
        </button>
      </div>
    </section>
    <div v-else class="shot-wall" data-roving-grid="true" @keydown="onGridKeydown">
      <section v-for="s in visibleScenes" :key="s.key" class="scene-section">
        <header class="scene-group-head">
          <h3 class="scene-title">{{ s.title }}</h3>
          <span class="scene-stats tabular-nums">{{ sceneStats(s) }}</span>
        </header>

        <div class="production-grid shot-wall-grid">
          <article
            v-for="sh in orderedShots(s)"
            :key="sh.key"
            class="production-card shot-card"
            :class="{ picked: multi ? includesShot(s.key,sh.key) : picked?.shot === sh }"
            @mouseenter="onCardHover($event, true)"
            @mouseleave="onCardHover($event, false)"
          >
            <div class="shot-stage" :inert="board">
              <ShotRunVideo v-if="q('view')==='quality' && !previewOf(sh).fileId && linkedVideo(project,sh)" :project="project" :task="linkedVideo(project,sh)!" :label="sh.title" compact>
                <ProjectMedia v-if="posterOf(sh)" inert :reader="reader" :file-id="posterOf(sh)" kind="image" :label="sh.title" thumbnail contain/>
              </ShotRunVideo>
              <ProjectMedia
                v-else-if="previewOf(sh).fileId && previewOf(sh).kind"
                :reader="reader"
                :file-id="previewOf(sh).fileId"
                :kind="previewOf(sh).kind!"
                :label="sh.title"
                thumbnail
                contain
                :edge="640"

              />
              <button v-else-if="multi" class="shot-slate" :disabled="preparing" :aria-pressed="includesShot(s.key,sh.key)" tabindex="-1" @click="toggleShot(s.key,sh.key)">{{sh.title}}</button>
              <RouterLink v-else class="shot-slate" :to="shotLink(s.key, sh.key)" tabindex="-1" :aria-label="sh.title">
                <svg class="slate-reticle" viewBox="0 0 160 90" aria-hidden="true">
                  <rect x="14" y="12" width="132" height="66" rx="4" fill="none" stroke="currentColor" stroke-width="0.75" stroke-dasharray="4 3" opacity="0.45" />
                  <line x1="80" y1="28" x2="80" y2="62" stroke="currentColor" stroke-width="0.75" opacity="0.4" />
                  <line x1="60" y1="45" x2="100" y2="45" stroke="currentColor" stroke-width="0.75" opacity="0.4" />
                  <circle cx="80" cy="45" r="9" fill="none" stroke="currentColor" stroke-width="0.9" opacity="0.55" />
                </svg>
                <span class="slate-code tabular-nums">{{ shotNumber(s,sh) }}</span>
                <span class="slate-hint">{{ slateHint(sh) }}</span>
              </RouterLink>

              <span class="hud-pill hud-tl tabular-nums">{{ board ? sh.key : shotNumber(s,sh) }}<template v-if="notes.get(sh)?.priority?.value"> · 关键镜</template><template v-if="notes.get(sh)?.first?.value==='1'"> · 首拍</template></span>
              <span class="hud-pill hud-tr tabular-nums" :class="`tier-${previewOf(sh).tier}`">
                <i class="hud-dot" aria-hidden="true" />{{ previewOf(sh).badge }}
              </span>
              <span class="hud-pill hud-br tabular-nums">{{ wallChoices.get(sh)?.range ? '原镜 ' : '' }}{{ sh.duration_seconds == null ? '时长待定' : `${sh.duration_seconds}s` }}</span>
            </div>

            <button v-if="multi" type="button" class="shot-body roving-item pick-shot" :data-testid="'pick-'+s.key+'-'+sh.key"
              :tabindex="shotFlatIndex(s.key,sh.key)===activeCardIndex?0:-1" :disabled="preparing" :aria-pressed="includesShot(s.key,sh.key)"
              @click="toggleShot(s.key,sh.key)" @focus="activeCardIndex=shotFlatIndex(s.key,sh.key)">
              {{ includesShot(s.key,sh.key)?'☑':'☐' }} {{sh.key}} · {{sh.title}}
            </button>
            <RouterLink v-else
              class="shot-body roving-item"
              @click="rememberWall"
              :aria-current="picked?.shot === sh ? 'true' : undefined"
              :tabindex="shotFlatIndex(s.key, sh.key) === activeCardIndex ? 0 : -1"
              :to="shotLink(s.key, sh.key)"
              @focus="activeCardIndex = shotFlatIndex(s.key, sh.key)"
            >
              <div class="shot-head">
                <h3>{{ sh.title }}</h3>
                <span v-if="sh.segments.length" class="shot-segment-count tabular-nums">{{ sh.segments.length }} 个分镜</span>
              </div>
              <p v-if="recasts.has(sh)" class="cast-change">现用 {{recasts.get(sh)}}{{previewOf(sh).tier==='missing'?'':' · 请核对画面'}}</p>
              <p class="shot-summary"><template v-if="recasts.has(sh)">{{board && notes.get(sh)?.board?.value?'动作':'原稿'}} · </template><template v-if="board && notes.get(sh)?.camera?.value">{{ notes.get(sh)?.camera?.value }} · </template>{{ (board ? notes.get(sh)?.board?.value : undefined) ?? shotSummary(sh.overview, drama) }}</p>
            </RouterLink>
          </article>
        </div>
      </section>
    </div>

    <aside v-if="multi && episode" class="board-notes" aria-label="合并拍摄" aria-live="polite">
      <h2>{{preparing?'合并拍摄':'已选 '+picks.length+' 镜'}}</h2>
      <label v-if="!preparing && startScene">从 {{picks[0].shot}} 连选到
        <select aria-label="合拍终点" :value="''" @change="chooseThrough">
          <option value="">选择终点</option>
          <option v-for="sh in startScene.shots" :key="sh.key" :value="sh.key">{{sh.key}} · {{sh.title}}</option>
        </select>
      </label>
      <p v-if="selection.error">{{selection.error}}</p>
      <template v-else-if="selection.rows">
        <button v-if="!preparing" class="btn primary" data-testid="prepare-range" @click="preparing=true">合并拍摄 · {{selection.rows.length}} 镜 · 预计 {{selection.seconds}} 秒</button>
        <button v-else class="btn" data-testid="adjust-range" :disabled="locked" @click="preparing=false">调整范围</button>
        <small v-if="preparing && terms.length">合拍使用各镜现用画面，查找旧版不会换图。</small>
        <section v-for="{shot,action,look,frames} in rangeRows" :key="shot.key">
          <h3>{{shot.key}} · {{shot.title}} · {{shot.duration_seconds}} 秒</h3>
          <ProjectMedia v-for="frame in frames" :key="frame.file" :reader="reader" :file-id="frame.file" kind="image" :label="shot.title+' · '+frame.label" thumbnail contain/>
          <small v-if="preparing && !frames.length">暂无可核对的现用画面</small>
          <p>{{action || '动作已清空'}}</p>
          <small v-if="look">{{look}}</small>
        </section>
        <ShotPreparation v-if="preparing" :key="selection.object" :range="selection" :reader="reader" @updated="emit('updated',$event)" @locked="locked=$event"
          :draft="drafts[selection.object]" @draft="(key,value)=>drafts[key]=value" @saved="emit('saved')"/>
      </template>
    </aside>
    <aside v-else-if="board && picked && episode" :key="picked.shot.key" class="board-notes" aria-label="本镜分镜" aria-live="polite">
      <header>
        <span>{{ picked.shot.key }} · {{ picked.shot.duration_seconds == null ? '时长待定' : picked.shot.duration_seconds + ' 秒' }}</span>
        <h2>{{ picked.shot.title }}</h2>
        <div class="board-controls">
        <ShotOrder :key="JSON.stringify([project.revision_id,episode.key,picked.scene.key,picked.shot.key])" :reader="reader"
          :group="{episode:episode.key,scene:picked.scene.key}" :shot="picked.shot.key" @saved="emit('saved')"/>
        <RouterLink class="btn primary" :to="link({ tab: 'desk', view: undefined, episode: undefined, scene: undefined, shot: undefined, status: undefined, find: undefined, version: undefined })"
          @click="emit('shoot', ['shot', episode.key, picked.scene.key, picked.shot.key].join('/'))">进入拍摄</RouterLink>
        </div>
      </header>
      <template v-if="writable">
        <button v-if="shown && !fixedFrame(picked.shot)" class="btn" :disabled="locked" @click="showFrame('')">从头画</button>

        <small v-if="fixedFrame(picked.shot) || framePin(picked.shot,adoptions.get(picked.shot),files)===null">已固定制作版本，请在版本中核对选用。</small>
        <ShotPreparation v-else :key="JSON.stringify([project.project_id,dramaDocumentVersion(project),frameKey,shown])"
          :description="notes.get(picked.shot)?.board?.value ?? shotSummary(picked.shot.overview,drama)"
          :adopted="picked.shot.image_file_id || ''" @locked="locked=$event" @candidate="base=$event" :reader="reader" @updated="emit('updated',$event)"
          :frame="{episode:episode.key,scene:picked.scene.key,shot:picked.shot.key,original:shown || null}" @saved="emit('saved')"/>
        <button v-for="g in groups" :key="g.key" class="btn" :disabled="!g.valid" @click="picks=g.list;multi=true;preparing=true">
          {{g.label}} · {{g.valid?g.clip?'查看合拍样片':'查看合拍要求':'镜序已变，请核对'}}
        </button>
      </template>
      <details><summary>镜头资料与造型</summary>
      <div class="joins">
        <template v-for="(neighbor,i) in picked.neighbors" :key="i">
          <RouterLink v-if="neighbor" replace :to="link({episode:episode.key,scene:picked.scene.key,shot:neighbor.key,find:undefined,status:undefined})">
            {{ i ? '后镜' : '前镜' }} · {{ neighbor.title }}
          </RouterLink>
        </template>
      </div>
      <ShotLook @updated="emit('updated',$event)" v-if="reader.content?.ai_short_drama" :key="JSON.stringify([project.project_id,dramaDocumentVersion(project), episode.key,picked.scene.key,picked.shot.key])"
        :reader="reader" :target="{episode:episode.key,scene:picked.scene.key,shot:picked.shot.key}"/>
      <ShotChanges :project="project" :episode="episode.key" :scene="picked.scene.key" :shot="picked.shot.key"/>
      <section>
        <p v-if="notes.get(picked.shot)?.board?.human">当前动作 · {{ notes.get(picked.shot)?.board?.value || '已清空' }}</p>
        <h3>分镜原稿</h3>
        <p v-if="picked.shot.script_anchor">原段 · {{ picked.shot.script_anchor }}</p>
        <DramaProse :text="picked.shot.overview || '镜头说明尚未填写。'" :drama="drama"/>
        <ol v-if="picked.shot.segments.length">
          <li v-for="seg in [...picked.shot.segments].sort((a,b)=>a.order-b.order)" :key="seg.key">{{ seg.label }}</li>
        </ol>
      </section>
      <template v-if="picked.preview.version">
        <p class="current-board">{{ picked.preview.selected ? '当前选用' : '正在查看 · 未选用' }} · {{ picked.preview.version.label }}</p>
        <DramaDocument v-for="(id,i) in prompts(picked.preview.version)" :key="id" :reader="reader"
          :file-id="id" :title="prompts(picked.preview.version).length>1 ? '本版提示词 '+(i+1) : '本版提示词'"/>
      </template>
      <details v-if="picked.versions.length">
        <summary>分镜与关键帧版本 · {{ picked.versions.length }}</summary>
        <RouterLink v-for="v in picked.versions" :key="v.key" class="board-version" :aria-current="picked.preview.version?.key===v.key ? 'true' : undefined"
          :to="link({episode:episode.key,scene:picked.scene.key,shot:picked.shot.key,version:v.key})">
          {{ v.label }}{{ picked.shot.selected_versions.some(s=>s.version_key===v.key) ? ' · 已选用' : '' }}
        </RouterLink>
      </details>
      <details v-if="picked.scene.overview">
        <summary>本场原文 · {{ picked.scene.title }}</summary>
        <DramaProse :text="picked.scene.overview" :drama="drama"/>
      </details>
      </details>
    </aside>
    </div>

    <p v-else-if="q('view')==='quality' && currentWall && !choices" class="empty">选用待核对　<button class="btn" @click="emit('saved')">重新读取</button></p>
    <p v-else-if="q('view')==='quality' && (q('find') || q('status'))" class="empty">没有符合条件的视频　<RouterLink :to="link({find:undefined,status:undefined})">清除筛选</RouterLink></p>
    <p v-else-if="q('view')==='quality'" class="empty">还没有拍摄视频　<RouterLink :to="link({tab:'desk',view:undefined,scene:undefined,episode:undefined,shot:undefined})">去拍摄</RouterLink></p>
    <p v-else class="empty">暂无匹配镜头，请调整分集、场次或筛选条件。</p>
  </template>
</template>

<style scoped>
.tabular-nums { font-variant-numeric: tabular-nums; }
.empty { color: var(--muted); padding: 24px; border: 0.5px dashed var(--vf-hairline-outer, var(--line)); border-radius: 10px; font-size: 13px; line-height: 1.8; }

.production-toolbar {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  margin: 0 0 18px;
}

.toolbar-select,
.toolbar-search input,
.toolbar-btn {
  height: var(--vf-row-comfort, 36px);
  min-height: 36px;
  box-sizing: border-box;
  border: 0.5px solid var(--vf-hairline-outer, var(--line));
  border-radius: 8px;
  background: var(--panel);
  color: var(--ink);
  font: inherit;
  font-size: 13px;
  line-height: 1.2;
  box-shadow: var(--vf-shadow-card);
  transition: border-color 150ms var(--vf-ease-out, cubic-bezier(0.16, 1, 0.3, 1)), background-color 150ms var(--vf-ease-out, cubic-bezier(0.16, 1, 0.3, 1));
}

.toolbar-select {
  flex: 0 0 auto;
  padding: 0 12px;
  max-width: 100%;
  font-variant-numeric: tabular-nums;
}

.toolbar-search {
  display: flex;
  align-items: center;
  gap: 8px;
  flex: 1 1 220px;
  min-width: 200px;
  margin: 0;
}

.toolbar-search input {
  flex: 1 1 auto;
  min-width: 0;
  width: 100%;
  padding: 0 12px;
}

.toolbar-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  padding: 0 14px;
  white-space: nowrap;
  cursor: pointer;
  text-decoration: none;
  flex-shrink: 0;
}

.spaces-btn {
  color: var(--accent);
  font-weight: 500;
}

.toolbar-select:hover,
.toolbar-search input:hover,
.toolbar-btn:hover {
  border-color: var(--accent);
}

.storyboard:not(.multi):not(.changing-frame) {display:block}
.storyboard .shot-card {position:relative}
.storyboard .shot-card .shot-body {position:static}
.storyboard .shot-card .shot-body::after {content:"";position:absolute;inset:0;z-index:4;cursor:pointer}
.frame-view {display:grid;grid-template-columns:minmax(0,1fr);min-width:0;gap:14px}
.frame-view header,.frame-strip {display:flex;align-items:center;gap:12px}
.frame-view header {flex-wrap:wrap}
.frame-view .frame-main {width:100%;max-width:100%;height:clamp(280px,54vh,730px);aspect-ratio:auto;background:#101112;border-radius:12px}
.frame-main:deep(.image-open),.frame-main:deep(img) {width:100%;height:100%;max-height:100%;object-fit:contain;min-height:0;background:#101112}
.frame-main:deep(.image-open) {grid-template:minmax(0,1fr)/minmax(0,1fr)}
.frame-strip {overflow:auto;padding:2px}
.frame-strip button {flex:0 0 108px;border:2px solid transparent;border-radius:10px;padding:4px;background:var(--panel);color:inherit;cursor:pointer}
.frame-strip button[aria-pressed=true] {border-color:var(--accent)}
.frame-strip :deep(.project-media) {pointer-events:none}
.storyboard {display:grid;grid-template-columns:minmax(0,1fr) clamp(270px,24%,360px);gap:18px;align-items:start}
@media (min-width:1100px) {
  .storyboard.changing-frame {grid-template-columns:minmax(0,1fr) clamp(370px,36%,580px)}
}
.storyboard .shot-wall-grid {grid-template-columns:repeat(3, minmax(0, 1fr));gap:12px}

.pick-shot {width:100%;font:inherit;text-align:left;cursor:pointer;background:transparent;color:inherit;border:0}
.pick-shot[aria-pressed=true] {color:var(--accent)}
.pick-shot:disabled[aria-pressed=true] {opacity:1;cursor:default}
.board-notes select {max-width:100%;padding:6px;background:var(--panel);color:inherit;border:1px solid var(--line);border-radius:6px}
.shot-card.picked {border-color:var(--accent);box-shadow:inset 0 0 0 1px var(--accent)}
.board-notes {position:sticky;top:12px;max-height:calc(100vh - 36px);overflow:auto;box-sizing:border-box;overflow-wrap:anywhere;
  background:var(--panel);border:1px solid var(--line);border-radius:12px;padding:16px;display:grid;gap:16px;font-size:13px}
.board-controls {display:flex;gap:8px;flex-wrap:wrap}
.board-notes header {display:grid;gap:8px}
.board-notes h2,.board-notes h3 {margin:0;font-size:16px}
.board-notes h3 {font-size:14px}
.board-notes header span {font-size:12px;color:var(--muted)}
.current-board,.board-version[aria-current] {font-weight:600;overflow-wrap:anywhere}
.board-version {display:block;padding:8px 0;color:var(--accent)}
.board-notes summary {cursor:pointer}
.joins {display:flex;flex-wrap:wrap;justify-content:space-between;gap:8px}
.joins:empty {display:none}
.joins a {color:var(--accent);font-size:12px}
.storyboard .shot-wall {container-type:inline-size;min-width:0}
@container (max-width:680px) {
  .storyboard .shot-wall-grid {grid-template-columns:repeat(2,minmax(0,1fr))}
}
@container (max-width:425px) {
  .storyboard .shot-wall-grid {grid-template-columns:minmax(0,1fr)}
}
@media (max-width:900px) {
  .storyboard {grid-template-columns:minmax(0,1fr)}
  .storyboard.multi .shot-wall {max-height:46vh;overflow:auto;padding:2px}
  .board-notes {position:static;max-height:none}
}
.shot-wall {
  display: grid;
  gap: 22px;
}

.scene-section {
  min-width: 0;
}

.scene-group-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
  padding-bottom: 8px;
  margin-bottom: 12px;
  border-bottom: 0.5px solid var(--vf-hairline-outer, var(--line));
}

.scene-title {
  font-size: 15px;
  font-weight: 600;
  margin: 0;
  color: var(--ink);
}

.scene-stats {
  font-size: 12px;
  color: var(--muted);
}

.shot-wall-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
  gap: 16px;
  align-items: stretch;
}

.shot-card {
  display: flex;
  flex-direction: column;
  min-width: 0;
  border: 0.5px solid var(--vf-hairline-outer, var(--line));
  border-radius: 12px;
  background: var(--shell-panel, var(--panel));
  box-shadow: var(--vf-shadow-card);
  overflow: hidden;
  transition: transform 220ms var(--vf-ease-spring, cubic-bezier(0.22, 1, 0.36, 1)), box-shadow 220ms var(--vf-ease-out, cubic-bezier(0.16, 1, 0.3, 1)), border-color 160ms var(--vf-ease-out, cubic-bezier(0.16, 1, 0.3, 1));
}

.shot-card:hover,
.shot-card:focus-within {
  border-color: var(--accent);
  box-shadow: var(--vf-shadow-card-hover);
  transform: translateY(-2px);
}

.shot-stage {
  position: relative;
  width: 100%;
  aspect-ratio: 16 / 9;
  background: #0d1210;
  overflow: hidden;
  border-bottom: 0.5px solid var(--vf-hairline-inner, var(--line));
}

.shot-stage :deep(.project-media),
.shot-stage :deep(.image-open),
.shot-stage :deep(.video-open),
.shot-stage :deep(.thumb-frame),
.shot-stage :deep(.thumb-video) {
  width: 100%;
  height: 100%;
  aspect-ratio: 16 / 9;
  border-radius: 0;
  border: 0;
  background: #0d1210;
}

.shot-stage :deep(.shot-run .image-open), .storyboard .shot-stage :deep(.image-open) {
  grid-template: minmax(0, 1fr) / minmax(0, 1fr);
}
.shot-stage :deep(.shot-run .image-open > img), .storyboard .shot-stage :deep(.image-open > img) {
  object-fit: contain;
  min-height: 0;
  min-width: 0;
  background: #0d1210;
}
.shot-stage :deep(.image-open > img),
.shot-stage :deep(video.thumb-video) {
  width: 100%;
  height: 100%;
  object-fit: cover;
  object-position: center;
}

.shot-stage :deep(.media-state) {
  min-height: 0;
  height: 100%;
  padding: 12px;
  font-size: 12px;
  background: linear-gradient(105deg, rgba(255, 255, 255, 0.02) 30%, rgba(46, 169, 124, 0.08) 50%, rgba(255, 255, 255, 0.02) 70%);
}

.shot-slate {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 4px;
  width: 100%;
  height: 100%;
  padding: 16px;
  box-sizing: border-box;
  text-decoration: none;
  color: rgba(226, 236, 231, 0.72);
  background:
    radial-gradient(circle at 50% 45%, rgba(46, 169, 124, 0.12), rgba(11, 16, 14, 0.94) 75%),
    repeating-linear-gradient(0deg, rgba(255, 255, 255, 0.025) 0 1px, transparent 1px 18px),
    repeating-linear-gradient(90deg, rgba(255, 255, 255, 0.025) 0 1px, transparent 1px 18px);
}

.slate-reticle {
  width: 84px;
  height: 48px;
  color: rgba(164, 198, 182, 0.65);
}

.slate-code {
  font-size: 12px;
  font-weight: 600;
  letter-spacing: 0.06em;
  color: rgba(235, 243, 239, 0.88);
}

.slate-hint {
  font-size: 11px;
  color: rgba(190, 206, 198, 0.62);
}

.hud-pill {
  position: absolute;
  z-index: 2;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 2px 8px;
  border-radius: 6px;
  font-size: 11px;
  line-height: 1.45;
  color: #f2f7f4;
  background: rgba(12, 17, 15, 0.72);
  border: 0.5px solid rgba(255, 255, 255, 0.14);
  backdrop-filter: blur(6px);
  pointer-events: none;
}

.hud-tl { top: 8px; left: 8px; font-weight: 600; }
.hud-tr { top: 8px; right: 8px; }
.hud-br { bottom: 8px; right: 8px; }

.shot-stage :deep(.video-open.loaded .video-open-badge) {
  right: auto;
  left: 8px;
  bottom: 8px;
  font-size: 11px;
  padding: 2px 7px;
}

.hud-dot {
  width: 6px;
  height: 6px;
  border-radius: 99px;
  background: rgba(200, 212, 206, 0.65);
}

.tier-ready .hud-dot {
  background: #2ea97c;
  box-shadow: 0 0 6px rgba(46, 169, 124, 0.75);
}

.tier-previs .hud-dot {
  background: #e2a336;
  box-shadow: 0 0 6px rgba(226, 163, 54, 0.65);
}

.shot-body {
  display: flex;
  flex-direction: column;
  gap: 6px;
  flex: 1 1 auto;
  padding: 12px 14px;
  text-decoration: none;
  color: inherit;
  min-width: 0;
}

.shot-body:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: -2px;
}

.shot-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
  min-width: 0;
}

.shot-head h3 {
  font-size: 14px;
  font-weight: 600;
  line-height: 1.35;
  margin: 0;
  color: var(--ink);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.shot-segment-count {
  flex-shrink: 0;
  font-size: 11px;
  color: var(--muted);
}

.cast-change { margin:0; color:var(--accent); font-size:13px; overflow-wrap:anywhere }
.shot-summary {
  margin: 0;
  font-size: 12.5px;
  line-height: 1.55;
  color: var(--muted);
  display: -webkit-box;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 2;
  overflow: hidden;
}

@media (max-width: 800px) {
  .shot-wall-grid {
    grid-template-columns: minmax(0, 1fr);
  }
  .toolbar-select {
    flex: 1 1 calc(50% - 8px);
  }
  .toolbar-search {
    flex: 1 1 100%;
  }
  .spaces-btn {
    width: 100%;
  }
}
</style>
