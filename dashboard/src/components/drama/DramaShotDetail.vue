<script setup lang="ts">
import {shotSamples} from '../../platform/shot-samples'
import ProjectMedia from '../ProjectMedia.vue'
import {shotVideo,linkedVideo} from '../../platform/shot-video'
import ShotRunVideo from './ShotRunVideo.vue'
import ShotChanges from './ShotChanges.vue'
import { computed, ref, watch } from 'vue'
import type { RouteLocationRaw } from 'vue-router'
import { useHost } from '../../platform/host'
import { useSceneScope } from '../../platform/scene-scope'
import {
  buildProjectViewerOpenTarget,
  classifyViewerOpenError,
  detectProjectSetPackages,
  boundSetPackage,
  type ViewerLaunchOutcome,
} from '../../platform/set-viewer-entry'
import { ProjectReader, projectContentView, type DramaGlobal, type DramaLocationSetup, type DramaUsage } from '../../platform/project-reader'
import { stagePreview } from '../../platform/drama-presentation'
import { framePin } from '../../platform/shot-work'
import { readSingleChoice, singleChoice } from '../../platform/shot-selection'
import { shotRunLink, verifiedTakeRun } from '../../platform/production-runs'
import { mediaKind, reviewShots, dramaDocumentVersion, workbench } from '../../platform/workbench'
import ShotPlayback from '../ShotPlayback.vue'
import ShotLook from './ShotLook.vue'
import { shotUses } from '../../platform/shot-looks'
import DramaProse from './DramaProse.vue'
import DramaDocument from './DramaDocument.vue'
import DramaFile from './DramaFile.vue'
import DramaVersions from './DramaVersions.vue'
import DramaTips from './DramaTips.vue'

const emit=defineEmits<{shoot:[key:string];updated:[reader:ProjectReader]}>()
const props = defineProps<{
  selectionList?: string
  hasRangeReview?: boolean
  singleSelected?: ReturnType<typeof singleChoice>
  reviewableTakes?: string[]
  reader: ProjectReader
  q: (key: string) => string
  link: (change: Record<string, string | undefined>) => RouteLocationRaw
  materialLink: (g: DramaGlobal, version?: string, state?: string) => RouteLocationRaw
  target: string
}>()

const { appSDK } = useHost()
const project = computed(() => props.reader.project!)
const drama = computed(() => projectContentView(project.value, props.reader.content)!.ai_short_drama!)
const episode = computed(() => props.q('episode') ? drama.value.episodes.find(e => e.key === props.q('episode')) : drama.value.episodes[0])
const scene = computed(() => episode.value?.scenes.find(s => s.key === props.q('scene')))
const shot = computed(() => scene.value?.shots.find(s => s.key === props.q('shot')))
const stage = computed(() => props.q('view'))
const scoped = computed(() => stage.value === 'boards' || stage.value === 'quality')
const preview = computed(() => {
  if (!shot.value || (!scoped.value && shot.value.versions.length)) return
  const paths = new Map(project.value.manifest.files.map(f => [f.file_id, f.path]))
  return stagePreview(shot.value, stage.value, id => paths.get(id))
})
const samples = computed(() => {
  if (stage.value !== 'quality' || !shot.value || !scene.value || !episode.value || props.q('version')) return []
  const key = ['shot',episode.value.key,scene.value.key,shot.value.key].join('/')
  return shotSamples(project.value, props.reader.content).get(key) ?? []
})
const take = ref('')
const scope = computed(() => JSON.stringify([project.value.project_id, project.value.revision_id,
  episode.value?.key, scene.value?.key, shot.value?.key, stage.value]))
watch(scope, () => { take.value = '' })
const fixedChoice = ref<ReturnType<typeof singleChoice>>()
watch([scope,()=>props.q('version'),()=>props.reader],async (_,__,cleanup)=>{
  fixedChoice.value=undefined
  if (!props.q('version') || !episode.value || !scene.value || !shot.value ||
      !shot.value.versions.some(v=>v.key===props.q('version') && v.purpose==='shot_video')) return
  // Current decisions can change without a new project revision.
  if (project.value.can_write && project.value.head_revision_id===project.value.revision_id)
    fixedChoice.value={...singleChoice(shot.value,[]),unknown:true}
  const op=new AbortController()
  cleanup(()=>op.abort())
  const choice=await readSingleChoice(props.reader,{episode:episode.value.key,scene:scene.value.key,shot:shot.value.key},op.signal)
  if (!op.signal.aborted) fixedChoice.value=choice
},{immediate:true})
const choice=computed(()=>props.q('version') ? fixedChoice.value : props.singleSelected)
const selectionPending=computed(()=>choice.value?.unknown || choice.value?.conflict)
const selectedLabel=computed(()=>selectionPending.value ? '选用待核对' : choice.value?.combined ? '原分镜 · 恢复后使用' : '整镜已选用')
const results = computed(() => {
  if (!shot.value || !episode.value || !scene.value || stage.value === 'boards') return
  const position = { episode: episode.value.key, scene: scene.value.key, shot: shot.value.key }
  const key = ['shot', position.episode, position.scene, position.shot].join('/')
  const shots = reviewShots(props.reader.content, { key, position }, project.value, workbench(project.value))
  const paths = new Map(project.value.manifest.files.map(f => [f.file_id, f.path]))
  const selectedFile=choice.value?.file
  if (choice.value?.conflict) shots.current.file=undefined
  else if (selectedFile && !shots.current.file && shot.value.result_file_ids.includes(selectedFile))
    shots.current.file=project.value.manifest.files.find(f=>f.file_id===selectedFile)
  const versions = new Map(shot.value.versions.filter(v => v.purpose === 'shot_video')
    .map(v => [v.file_refs.find(f => f.purpose === 'video')?.file_id, v]))
  const files = shot.value.result_file_ids.filter(id => mediaKind(paths.get(id) || '') === 'video')
    .map((id, i) => ({ id, version: versions.get(id), label: (versions.get(id)?.label || '第 ' + (i + 1) + ' 条') +
      (id === shots.current.file?.file_id ? (selectionPending.value ? ' · 选用待核对' : choice.value?.combined ? ' · 原分镜' : ' · 已选用') : props.reviewableTakes?.includes(id) ? ' · 待审' : '') }))
  const latestVideo=shotVideo(shot.value,new Map(project.value.manifest.files.map(f=>[f.file_id,f])),shots.current.file?.file_id)
  const selected = files.find(f => f.id === take.value) || files.find(f => f.version && f.version.key===props.q('version')) || files.find(f => f.id === latestVideo) || files.find(f => f.id === shots.current.file?.file_id) ||
    files.find(f => f.id === preview.value?.fileId) || files[0]
  if (selected) return { files, shots, selected }
})
const boardFile=computed(()=>{
  if (!shot.value || !scene.value || !episode.value || scoped.value || props.q('version') || results.value) return
  const object=['frame',episode.value.key,scene.value.key,shot.value.key].join('/')
  const pin=workbench(project.value)[object]?.adopted
  if (pin?.human) return framePin(shot.value,pin,new Map(project.value.manifest.files.map(f=>[f.file_id,f])))
})
const reviewHost=ref<HTMLElement>()
const sequence=ref(false)
const playingTake=computed(()=>sequence.value ? undefined : results.value?.selected.id)
const legacyResults = computed(() => {
  if (!shot.value || shot.value.versions.length || stage.value === 'boards') return []
  return shot.value.result_file_ids.filter(id => id !== preview.value?.fileId && !results.value?.files.some(f => f.id === id))
})
const viewed = computed(() => props.q('version')
  ? shot.value?.versions.find(v=>v.key === props.q('version'))
  : results.value?.selected.version ?? preview.value?.version)
const fixedVideo = computed(() => props.q('version') && viewed.value?.purpose === 'shot_video'
  ? viewed.value.file_refs.find(f=>f.purpose === 'video')?.file_id : undefined)
const takeTask=ref<Awaited<ReturnType<typeof verifiedTakeRun>>>()
watch([viewed,scope,()=>props.reader], async ([version], _, cleanup) => {
  takeTask.value = undefined
  if (version?.purpose !== 'shot_video' || !episode.value || !scene.value || !shot.value) return
  let current = true
  cleanup(()=>{ current = false })
  try {
    const task = await verifiedTakeRun(props.reader, version, {episode:episode.value.key,scene:scene.value.key,shot:shot.value.key})
    if (current) takeTask.value = task
  } catch { /* A missing record must not borrow another take's task. */ }
}, { immediate:true })
const requiresRecord=computed(()=> (shot.value?.result_file_ids.length ?? 0)>1 ||
  (viewed.value?.purpose==='shot_video' && viewed.value.key.startsWith('take-')))
const runLink = computed(() => {
  if (requiresRecord.value) return takeTask.value?.link
  if (!props.q('version')) return shotRunLink(project.value.project_id,project.value.manifest.run_refs || [],shot.value?.run_ref)
})
// undefined keeps the legacy shot-level task. null prevents borrowing that
// task while the current take has no verified delivery record.
const playingRun=computed(()=>requiresRecord.value ? (sequence.value ? null : takeTask.value?.run ?? null) : undefined)
defineExpose({reviewHost,playingTake,playingRun})
const usages = computed(() => shot.value && episode.value && scene.value
  ? shotUses(drama.value, {episode:episode.value.key,scene:scene.value.key,shot:shot.value.key}) : [])
const visibleUses = computed(()=>usages.value.filter(u=>u.setup_key || u.camera_key ||
  drama.value.globals.some(g=>g.key===u.global_key && ['character','wardrobe'].includes(g.kind))))
const availableSetPackages = computed(() => detectProjectSetPackages(project.value?.manifest.files))
const viewerOutcome = ref<ViewerLaunchOutcome | 'idle'>('idle')
const viewerBusy = ref(false)
const sceneSignal = useSceneScope(appSDK,
  () => [props.reader, project.value.revision_id, stage.value, props.q('episode'), props.q('scene'), props.q('shot'), props.q('version')],
  () => { viewerBusy.value = false; viewerOutcome.value = 'idle' })

function setupOf(u: DramaUsage): DramaLocationSetup | undefined {
  if (!u.setup_key) return undefined
  const g = drama.value.globals.find(gl => gl.key === u.global_key)
  return g?.setups?.find(s => s.key === u.setup_key)
}

async function openShotSetupInViewer(u: DramaUsage) {
  const signal = sceneSignal()
  if (!signal || viewerBusy.value) return
  const setup = setupOf(u)
  const pkg = setup && boundSetPackage(availableSetPackages.value, setup.set_package_id)
  if (!pkg) { viewerOutcome.value = 'failed'; return }
  const setId = pkg.setId
  const cameraId = u.camera_key || setup?.primary_camera_key || setup?.camera_keys[0] || 'C1'
  viewerBusy.value = true
  viewerOutcome.value = 'idle'
  try {
    const target = buildProjectViewerOpenTarget({
      projectId: project.value.project_id,
      revisionId: project.value.revision_id,
      setId,
      cameraId,
    })
    await appSDK.capabilities.call('navigation.openApp', target, {signal})
    if (!signal.aborted) viewerOutcome.value = 'opened'
  } catch (cause) {
    if (!signal.aborted) viewerOutcome.value = classifyViewerOpenError(cause)
  } finally {
    if (!signal.aborted) viewerBusy.value = false
  }
}

function usageMaterial(u: DramaUsage) {
  const g = drama.value.globals.find(gl => gl.key === u.global_key)!
  const setup = setupOf(u)
  return [
    g.name,
    g.states.find(s => s.key === u.state_key)?.name || '状态未整理',
    setup ? setup.label : (g.versions.find(v => v.key === u.version_key)?.label || '制作版本未选定'),
  ].join(' · ')
}
</script>

<template>
  <RouterLink v-if="stage==='quality' && q('shot')" class="btn" replace :to="selectionList || link({shot:undefined,version:undefined})">返回选片</RouterLink>
  <p v-if="choice?.conflict" role="alert">有不同选用记录，请核对本镜后再剪辑。</p>
  <template v-if="q('shot') && q('version')">
    <template v-if="shot && shot.versions.some(v => v.key === q('version'))">
      <p class="muted">镜头制作版本 · {{ shot.title }}</p>
      <RouterLink v-if="runLink" class="related-link" :to="runLink">查看关联任务</RouterLink>
      <ShotPlayback v-if="fixedVideo && viewed" :key="fixedVideo" standalone :reader="reader"
        :shots="{current:{key:shot.key,file:undefined}}" :file="fixedVideo" :label="viewed.label" />
      <DramaVersions fixed :reader="reader" :versions="shot.versions" :selections="shot.selected_versions" :selected-key="choice?.key" :combined-selected="choice?.combined" :selection-unknown="selectionPending" :playing-file="fixedVideo" />
    </template>
    <p v-else class="empty">当前修订没有此镜头制作版本。
      <RouterLink v-if="stage==='quality' && shot && episode && scene" class="btn" :to="link({tab:'desk',view:undefined,episode:undefined,scene:undefined,shot:undefined,version:undefined})" @click="emit('shoot',['shot',episode.key,scene.key,shot.key].join('/'))">回本镜拍摄</RouterLink>
    </p>
  </template>

  <template v-else-if="q('shot')">

    <p v-if="!shot" class="empty">当前修订没有这个镜头。</p>
    <div v-else-if="scene && episode" class="production-cols" :class="{ 'with-shots': !scoped }">
      <nav v-if="!scoped" class="scene-shots" aria-label="本场镜头">
        <RouterLink class="back" :to="link({view:'boards',find:undefined,status:undefined})">返回整场分镜</RouterLink>
        <RouterLink v-for="item in scene.shots" :key="item.key" replace
          :to="link({shot:item.key})" :aria-current="item.key===shot.key ? 'page' : undefined">
          <small>{{ item.key }} · {{ item.duration_seconds == null ? '时长待定' : item.duration_seconds + ' 秒' }}</small>
          {{ item.title }}
        </RouterLink>
      </nav>
      <div class="stack">
        <section v-if="samples.length" class="panel samples">
          <ShotPlayback v-if="samples.length === 1" :key="scope" standalone :reader="reader"
            :shots="{current:{key:shot.key,file:undefined}}" :file="samples[0].file" :label="samples[0].label" />
          <template v-else>
            <div v-for="(clip,i) of samples" :key="clip.file">
              <ProjectMedia :reader="reader" :file-id="clip.file" kind="video" :label="clip.label" contain thumbnail />
              <p>{{ clip.label }} · 第 {{ i + 1 }} 条</p>
            </div>
          </template>
        </section>
        <template v-if="stage==='quality' && !results && !preview?.fileId && !hasRangeReview">
          <ShotRunVideo v-if="linkedVideo(project,shot)" :project="project" :task="linkedVideo(project,shot)!" :label="shot.title"/>
          <p v-else-if="!samples.length">尚无镜头结果。</p>
          <RouterLink class="btn" :to="link({tab:'desk',view:undefined,episode:undefined,scene:undefined,shot:undefined,version:undefined})" @click="emit('shoot',['shot',episode.key,scene.key,shot.key].join('/'))">回本镜拍摄</RouterLink>
        </template>
        <ShotChanges v-if="!scoped" :project="project" :episode="episode.key" :scene="scene.key" :shot="shot.key"/>
        <section v-if="results" class="panel">
          <h2>{{ results.selected.id === results.shots.current.file?.file_id ? selectedLabel : '本镜审片' }}</h2>
          <ShotPlayback :key="scope" :reader="reader" :shots="results.shots" :file="results.selected.id"
            :label="results.selected.label" @preview="take = $event" @sequence="sequence = $event">
            <label v-if="results.files.length > 1" class="take-picker">对照条次
              <select data-testid="review-take" :value="results.selected.id"
                @change="take = ($event.target as HTMLSelectElement).value">
                <option v-for="item in results.files" :key="item.id" :value="item.id">{{ item.label }}</option>
              </select>
            </label>
          </ShotPlayback>
          <div ref="reviewHost"></div>
        </section>
        <DramaVersions v-if="boardFile!==undefined || preview?.version || (!scoped && shot.versions.length)" :board-file="boardFile" :reader="reader"
          :versions="shot.versions" :selections="shot.selected_versions" :selected-key="choice?.key" :combined-selected="choice?.combined" :selection-unknown="selectionPending" :preview-key="viewed?.key" :playing-file="results?.selected.id" />
        <section v-else-if="preview?.fileId && !results?.files.some(f => f.id === preview?.fileId)" class="panel">
          <h2>{{ preview.badge }}</h2>
          <DramaFile :reader="reader" :file-id="preview.fileId" :label="shot.title" />
        </section>
        <section v-else-if="stage==='boards' && !results && !hasRangeReview && !selectionPending" class="panel"><p class="empty">{{ preview?.badge }}</p></section>
        <section v-else-if="!scoped && !results && !hasRangeReview && !selectionPending" class="panel">
          <h2>制作准备</h2>
          <p class="empty">尚无制作候选，先核对素材选版、场景白模与灯光依据。</p>
          <div class="row">
            <h3>场景与镜头白模</h3>
            <p class="muted">本镜尚未登记可编辑工程与对应相机预览。</p>
            <RouterLink class="related-link" :to="link({ view: 'spaces', shot: undefined, scene: undefined })">查看场景白模与灯光 →</RouterLink>
          </div>
          <div class="row">
            <h3>环境与灯光</h3>
            <p class="muted">本镜段落固定相应状态；具体工程灯值与曝光以实际试光记录为准。</p>
          </div>
        </section>

        <details class="panel">
          <summary>镜头说明</summary>

          <RouterLink v-if="runLink" class="related-link" :to="runLink">查看关联任务</RouterLink>
          <RouterLink :to="link({ tab: 'script', kind: 'script', shot: undefined, version: undefined })">阅读本场剧本</RouterLink>
          <DramaProse :text="shot.overview || '镜头说明尚未填写。'" :drama="drama" />
          <p class="muted">{{ shot.duration_seconds == null ? '剧本时长未填写' : `剧本预算 ${shot.duration_seconds} 秒` }}</p>
          <h3 v-if="shot.segments.length">镜内分镜</h3>
          <div v-for="s in [...shot.segments].sort((a, b) => a.order - b.order)" :key="s.key" class="row">{{ s.order }} · {{ s.label }}</div>
        </details>

        <section v-if="legacyResults.length" class="panel">
          <h2>已有结果 · 版本关系未整理</h2>
          <div class="thumb-grid">
            <DramaFile v-for="(id, i) in legacyResults" :key="id" thumbnail :reader="reader" :file-id="id" :label="`镜头结果 ${i + 1}`" />
          </div>
        </section>
      </div>

      <aside class="stack">
        <section v-if="!scoped" class="panel">
          <h2>出场与造型</h2>
          <ShotLook v-if="!scoped && reader.content?.ai_short_drama" :key="JSON.stringify([project.project_id,dramaDocumentVersion(project),episode.key,scene.key,shot.key])" @updated="emit('updated',$event)" :reader="reader"
            :target="{episode:episode.key,scene:scene.key,shot:shot.key}"/>
          <p v-if="!visibleUses.length" class="muted">还没有指定本镜造型。</p>
          <div v-for="u in visibleUses" :key="u.key" class="row">
            <RouterLink
              v-if="u.setup_key"
              :to="link({ tab: 'location', kind: 'location', material: u.global_key, state: u.state_key || setupOf(u)?.state_key, setup: u.setup_key, episode: undefined, scene: undefined, shot: undefined })"
            >
              {{ usageMaterial(u) }} →
            </RouterLink>
            <RouterLink
              v-else
              :to="materialLink(drama.globals.find(g => g.key === u.global_key)!, u.version_key || undefined, u.state_key || undefined)"
            >
              {{ usageMaterial(u) }} →
            </RouterLink>
            <p class="muted">
              {{ u.human ? '本镜人工指定' : u.segment?.label || '场次／整镜使用' }}
              <template v-if="u.setup_key"> · 机位 <code>{{ u.camera_key || setupOf(u)?.primary_camera_key || 'C1' }}</code></template>
            </p>
            <button
              v-if="u.setup_key || u.camera_key"
              type="button"
              class="shot-viewer-link"
              :disabled="viewerBusy"
              data-testid="shot-open-viewer"
              @click="openShotSetupInViewer(u)"
            >
              在查看器中核对本镜机位 →
            </button>
          </div>
          <p v-if="viewerOutcome === 'failed'" class="muted" role="alert">无法核对本镜机位，请检查当前布景关联的片场包和机位。</p>
          <p v-else-if="viewerOutcome === 'forbidden'" class="muted" role="alert">当前账号无权打开此片场。</p>
          <p v-else-if="viewerOutcome === 'not_installed'" class="muted" role="alert">当前工作站的片场查看器不可用。</p>
        </section>
        <section v-if="shot.continuity_keys.length" class="panel">
          <h2>连续性核对</h2>
          <div v-for="c in drama.continuity.filter(c => shot?.continuity_keys.includes(c.key))" :key="c.key" class="row">
            <h3>{{ c.name }}</h3>
            <DramaProse :text="c.description" :drama="drama" />
            <DramaDocument v-for="(r, i) in c.definition_refs" :key="`${r.file_id}:${i}`" :reader="reader" :file-id="r.file_id" :anchor="r.anchor" :title="`连续性资料 ${i + 1}`" />
          </div>
        </section>
        <DramaTips v-if="!scoped" :project-id="project.project_id" :revision-id="project.revision_id" :target="target" />
      </aside>
    </div>
  </template>
</template>

<style scoped>
.samples { display:grid; grid-template-columns:repeat(auto-fit,minmax(min(100%,max(30%,240px)),1fr)); gap:12px }
.samples :deep(video) { max-height:56vh; object-fit:contain }
.take-picker { display:flex; align-items:center; gap:10px; margin-right:auto; min-width:0; color:var(--muted); font-size:13px; white-space:nowrap }
.take-picker select { min-width:0; padding:8px 12px; border:1px solid var(--line); border-radius:8px; color:var(--ink); background:var(--panel); font:inherit; font-weight:550; text-overflow:ellipsis }
.with-shots :deep(.image-open > img),
.with-shots :deep(video[controls]) {
  width: 100%;
  max-height: clamp(240px, 47vh, 650px);
  object-fit: contain;
}
.thumb-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(340px, 1fr)); gap: 16px; align-items: start; }
@media (max-width: 720px) { .thumb-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
.thumb-grid :deep(.drama-file) { min-width: 0; min-height: 0; }
.panel { background: var(--shell-panel); border: 1px solid var(--line); border-radius: 8px; padding: 20px; min-width: 0; }
h2 { font-size: 18px; line-height: 1.35; margin: 0 0 10px; }
.panel h2 { font-size: 15px; }
h3 { font-size: 15px; margin: 8px 0; }
.muted { color: var(--muted); font-size: 12px; line-height: 1.85; }
.empty { color: var(--muted); padding: 0; border: 0; font-size: 13px; line-height: 1.8; }
.production-cols { display: grid; grid-template-columns: minmax(0, 1fr) 260px; gap: 20px; align-items: start; }
.production-cols.with-shots {grid-template-columns:minmax(145px,16%) minmax(0,1fr) minmax(254px,24%)}
.scene-shots {display:flex;flex-direction:column;gap:5px;position:sticky;top:12px;max-height:80vh;overflow:auto}
.scene-shots a {font-size:13px;text-decoration:none;color:var(--ink);padding:11px;border-radius:8px;overflow-wrap:anywhere}
.scene-shots small {display:block;color:var(--muted);margin-bottom:4px}
.scene-shots .back {color:var(--accent)}
.scene-shots a[aria-current],.scene-shots a:hover {background:var(--subtle)}
.scene-shots a[aria-current] {box-shadow:inset 0 0 0 1px var(--accent)}
.production-cols > *, .stack { min-width: 0; }
.stack { display: grid; gap: 18px; }
.production-cols > aside { position: sticky; top: 16px; align-self: start; }
.related-link { display: block; color: var(--accent); font-size: 13px; line-height: 1.7; padding: 6px 0; }
.shot-viewer-link { margin-top: 6px; padding: 0; border: 0; background: transparent; color: var(--accent); font: inherit; font-size: 12px; cursor: pointer; text-align: left; }
.shot-viewer-link:hover { text-decoration: underline; }
.row { border-top: 1px solid var(--line); margin-top: 14px; padding-top: 14px; }
.row > a { font-size: 13px; line-height: 1.75; color: var(--accent); }
@media (max-width: 1200px) {
  .production-cols, .production-cols.with-shots { grid-template-columns: minmax(0, 1fr); }
  .scene-shots {position:static;flex-direction:row;overflow:auto}
  .scene-shots a {flex:0 0 auto;max-width:190px}
  .scene-shots .back {position:sticky;left:0;background:var(--panel);align-self:center}
  .production-cols > aside { grid-template-columns: repeat(2, minmax(0, 1fr)); position: static; }
}
@media (max-width: 800px) {
  .production-cols > aside { grid-template-columns: minmax(0, 1fr); }
  .panel { padding: 16px; }
}
</style>
