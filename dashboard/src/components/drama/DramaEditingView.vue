<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRouter, type RouteLocationRaw } from 'vue-router'
import type { ProjectReader } from '../../platform/project-reader'
import type { DramaBody } from '../../platform/drama-edit'
import { editingSources, editNeighbours } from '../../platform/drama-editing'
import { importedOutputs, readProduction, type WorkItem, type WorkPage } from '../../platform/production-board'
import { accessStatus } from '../../platform/client'
import { callTool } from '../../platform/mcp'
import { useProductionWatch } from '../../platform/production-watch'
import { useOriginalDownload } from '../../platform/original-download'
import ShotPlayback from '../ShotPlayback.vue'
import DramaCutReview from './DramaCutReview.vue'
import type { SavedCut } from '../../platform/drama-cut-review'
import { singleFilm } from '../../platform/work-structure'
import DeliveryImport from './DeliveryImport.vue'

const props = defineProps<{
  reader: ProjectReader
  body: DramaBody
  q: (key: string) => string
  link: (change: Record<string, string | undefined>) => RouteLocationRaw
}>()
const emit = defineEmits<{saved: []}>()
const router = useRouter()
const project = props.reader.project!
const files = project.manifest.files
const writable = project.can_write && project.revision_id === project.head_revision_id
const tasks = ref<WorkItem[]>([])
const problem = ref(''), denied = ref(false), busy = ref(false), playing = ref(false)
const { downloading, downloadProblem, downloadOriginal, cancelDownload } = useOriginalDownload(deny)
let generation = 0
function clear() {
  generation++
  tasks.value = []
  busy.value = playing.value = false
  cancelDownload()
}
function deny() {
  clear()
  denied.value = true
  problem.value = '项目访问权限已变化，请重新打开项目。'
}
const paused = useProductionWatch(load, clear, false)
async function load() {
  if (!writable || paused.value || busy.value || denied.value) return
  const token = ++generation
  busy.value = true
  problem.value = ''
  try {
    const id = project.project_id
    const rows = await readProduction(cursor => {
      if (generation !== token) throw Error()
      return callTool<WorkPage>('project.crew_task_list', {
        project_id:id, include_production:true, limit:100, ...(cursor ? {cursor} : {}),
      }, id)
    }, {project:id, revision:project.revision_id})
    if (token === generation) tasks.value = rows
  } catch (e) {
    if (token !== generation) return
    if (accessStatus(e)) return deny()
    problem.value = e instanceof Error && e.name === 'ProjectRevisionChanged'
      ? '项目已更新，请重新打开后核对选用。' : '暂时无法核对岗位选用。'
  } finally {
    if (token === generation) busy.value = false
  }
}

const groups = computed(() => editingSources(props.body.episodes, files, tasks.value, project.revision_id))
const group = computed(() => props.q('episode')
  ? groups.value.find(g => g.episode.key === props.q('episode'))
  : groups.value.find(g => g.clips.length) || groups.value[0])
const current = computed(() => {
  const g = group.value
  if (!g) return
  const scene = props.q('scene'), shot = props.q('shot')
  if (shot) return g.scenes.find(s => s.scene.key === scene)?.shots.find(s => s.keys.includes(shot))
  return g.clips.find(c => !scene || c.scene.key === scene)
})
const gaps = computed(() => group.value?.scenes.flatMap(s => s.shots.filter(c => !c.file)) || [])
const neighbours = computed(() => current.value && group.value &&
  editNeighbours(group.value, current.value.scene.key, current.value.shot.key))
watch(current, () => { cancelDownload(); playing.value = false }, {flush:'sync'})
function locate(episode: string, scene?: string, shot?: string, view='editing') {
  return props.link({view, episode, scene, shot, version:undefined, status:undefined, find:undefined})
}
function changeEpisode(event: Event) {
  const picker = event.target as HTMLSelectElement
  const target = picker.value
  picker.value = group.value?.episode.key || ''
  if (target) void router.replace(locate(target))
}
const reviewCut = ref<SavedCut>()
watch([()=>props.q('episode'), ()=>props.q('scene'), ()=>props.q('shot'), paused, denied], () => { reviewCut.value = undefined })
const edits = computed(() => {
  const {kinds,cuts} = importedOutputs(props.body.deliverables,files)
  const uploads = props.body.deliverables.filter(d => ['project','edit'].includes(kinds.get(d.key)||''))
  const existing = new Set(uploads.map(d => d.file_ids[0]))
  const episodes = props.body.episodes.filter(e => e.edit_file_id && !existing.has(e.edit_file_id))
  return {episodes, uploads, kinds, cuts}
})
</script>
<template>
  <div class="post">
    <div class="row">
      <h2>可剪素材</h2>
      <select v-if="groups.length > 1 || (!group && groups.length)" data-testid="editing-episode" aria-label="剪辑分集" :value="group?.episode.key || ''" @change="changeEpisode">
        <option v-if="!group" value="" disabled>选择分集</option>
        <option v-for="g in groups" :key="g.episode.key" :value="g.episode.key">{{g.episode.title}}</option>
      </select>
      <small v-if="group && !busy && !denied && !problem">{{group.episode.title}} · {{group.clips.length}} {{group.clips.some(c=>c.keys.length>1)?'段':'镜'}}可剪</small>
    </div>
    <p v-if="problem" role="alert">{{problem}} <button v-if="!denied" class="btn" @click="load">重新核对</button></p>
    <template v-if="!denied && !paused">
      <p v-if="busy" role="status">正在核对本片选用…</p>
      <template v-else-if="!problem">
        <p v-if="!group && groups.length">当前修订没有这集，请重新选择分集。</p>
        <div v-else-if="group" class="review" data-testid="edit-sources">
          <div v-if="group.clips.length" class="clips">
            <RouterLink v-for="c in group.clips" :key="c.key" replace :aria-current="current===c?'true':undefined"
              :to="locate(group.episode.key,c.scene.key,c.shot.key)">
              <small>{{c.scene.title}} · {{c.keys.length>1 ? c.label : c.shot.key+' · '+c.label}}</small>
              <strong>{{c.title}}</strong>
            </RouterLink>
          </div>
          <div class="screen">
            <template v-if="current?.file && neighbours">
              <ShotPlayback v-if="!reviewCut" :key="current.key" :reader="reader" :shots="neighbours" :file="current.file.file_id"
                :label="current.title+' · '+current.label" @denied="deny" @sequence="playing=$event" />
              <div v-if="!reviewCut" class="row">
                <button class="btn primary" data-testid="download-edit-source" :disabled="playing||downloading"
                  @click="downloadOriginal(reader,current.file.file_id)">{{downloading?'正在取回…':current.keys.length>1?'下载合拍原件':'下载本镜原件'}}</button>
                <RouterLink v-if="!playing" :to="locate(group.episode.key,current.scene.key,current.shot.key,'quality')">{{current.keys.length>1?'核对合拍版':'回本镜核对'}}</RouterLink>
              </div>
            </template>
            <template v-else>
              <p>{{current ? current.shot.title+' · '+current.issue : q('shot') || q('scene') ? '此处没有可剪的选用原片。' : '本集还没有可剪的选用原片。'}}</p>
              <RouterLink :to="locate(group.episode.key,q('scene')||undefined,q('shot')||undefined,'quality')">查看质检与选用</RouterLink>
            </template>
          </div>
        </div>
        <details v-if="group && gaps.length" class="gaps">
          <summary>{{gaps.length}} 镜暂不可剪</summary>
          <RouterLink v-for="c in gaps" :key="c.key" :to="locate(group.episode.key,c.scene.key,c.shot.key,'quality')">
            {{c.scene.title}} · {{c.shot.key}} {{c.shot.title}} · {{c.issue}}
          </RouterLink>
        </details>
      </template>
      <div class="row">
        <h2>剪辑表与后期工程</h2>
        <RouterLink v-if="group && !singleFilm(project.manifest.extensions?.['studio.production_format'],body.episodes)"
          :to="link({tab:'delivery',view:'master',episode:group.episode.key,scene:undefined,shot:undefined,version:undefined})">打开本集交片 →</RouterLink>
      </div>
      <div v-if="edits.cuts.length" class="projects">
        <button v-for="(cut,i) in edits.cuts" :key="cut.key" class="edit-row" type="button"
          :data-testid="'cut-'+i" @click="reviewCut=cut">
          <small>{{body.episodes.find(e=>e.key===cut.episode)?.title || '跨集'}} · 试剪 {{i+1}}</small>
          <strong>{{cut.title}}</strong>
        </button>
      </div>
      <DramaCutReview v-if="reviewCut" :key="reviewCut.key" :reader="reader" :cut="reviewCut" :tasks="tasks" :writable="!!writable && !problem && !busy" @saved="emit('saved')"
        @close="reviewCut=undefined" @denied="deny" />
      <DeliveryImport v-if="writable && reader.content?.ai_short_drama && !problem && !busy && (group || !groups.length)" :reader="reader" editing
        :initial-episode="group?.episode.key" @saved="emit('saved')" />
      <p v-if="downloadProblem" role="alert">{{downloadProblem}}</p>
      <div class="projects">
        <button v-for="ep in edits.episodes" :key="ep.key" class="edit-row" :disabled="downloading"
          @click="downloadOriginal(reader,ep.edit_file_id!)">{{ep.title}} · 下载剪辑文件</button>
        <RouterLink v-for="d in edits.uploads" :key="d.key" class="edit-row"
          :to="link({tab:'delivery',deliverable:d.key,view:undefined,episode:undefined,scene:undefined,shot:undefined})">
          <small>{{body.episodes.find(e=>e.key===d.episode_key)?.title || '全剧'}} · {{edits.kinds.get(d.key)==='edit'?'剪辑表':'后期工程'}}</small>
          <strong>{{d.title}}</strong>
        </RouterLink>
      </div>
    </template>
  </div>
</template>
<style scoped>
.post,.clips,.screen,.edit-row{display:grid;gap:12px;min-width:0;align-content:start}
.post{gap:18px}
.row{display:flex;align-items:center;gap:12px;flex-wrap:wrap}
h2,p{margin:0}
h2{font-size:18px}
small,p{color:var(--muted);overflow-wrap:anywhere}
select{max-width:100%;padding:8px 12px;border:1px solid var(--line);border-radius:9px;background:var(--panel);color:var(--ink)}
.review{display:grid;grid-template-columns:minmax(210px,30%) minmax(0,1fr);gap:20px}
.screen:only-child{grid-column:1/-1}
.clips{overflow:auto;max-height:65vh}
.projects{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:14px}
.clips a,.edit-row{display:grid;text-align:left;gap:6px;padding:14px;border:1px solid var(--line);border-radius:12px;background:var(--shell-panel);color:var(--ink);overflow-wrap:anywhere;text-decoration:none}
.clips a[aria-current=true],.clips a:hover,.edit-row:hover{border-color:var(--accent);background:var(--subtle)}
.screen a{color:var(--accent)}
.gaps{color:var(--muted);font-size:14px}
.gaps summary{cursor:pointer}
.gaps a{display:block;padding-top:10px;color:var(--ink);overflow-wrap:anywhere}
@container (max-width:760px){.review,.projects{grid-template-columns:1fr}.clips{max-height:200px}}
@media(max-width:960px){.review,.projects{grid-template-columns:1fr}.clips{max-height:200px}}
</style>
