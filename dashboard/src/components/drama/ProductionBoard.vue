<script setup lang="ts">
import {seasonOf,episodeMatches} from '../../platform/work-structure'
import {serviceLabel,shotRunLink} from '../../platform/production-runs'
import {useProductionWatch} from '../../platform/production-watch'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import type { RouteLocationRaw } from 'vue-router'
import { callTool, MCPRequestError } from '../../platform/mcp'
import { useHost } from '../../platform/host'
import type { ProjectReader } from '../../platform/project-reader'
import ProjectMedia from '../ProjectMedia.vue'
import { workMedia, workLabel, importedOutputs, productionMatrix, stageNames, readProduction, currentWork, episodeProgress, type WorkItem, type WorkPage } from '../../platform/production-board'
import type { ProjectFile } from '../../platform/project-content'
import type { DramaBody } from '../../platform/drama-edit'
const refreshProject=ref(false)
const emit=defineEmits<{refresh:[]}>()
const props = defineProps<{
  single?:boolean; reader:ProjectReader; body: DramaBody; files: ProjectFile[]; projectId: string; revision: string; authorized: boolean
  link: (change:Record<string,string|undefined>)=>RouteLocationRaw
}>()
const split = ref(false), rows = ref<WorkItem[]>([]), error = ref(''), busy = ref(false)
const phases:Record<string,string> = {assigned:'待接单',working:'进行中',waiting_human:'待人工处理',waiting_external:'等待服务结果',selected:'已采用',cancelled:'已取消',submitted:'已提交'}
const outputs=computed(()=>importedOutputs(props.body.deliverables,props.files))
const episodes = computed(()=>props.body.episodes.map(ep=>({ep,...episodeProgress(ep,outputs.value)})))
const season=ref(''), search=ref('')
const seasons=computed(()=>Array.from(new Set(episodes.value.map(e=>seasonOf(e.ep.title)).filter(Boolean))))
const visibleEpisodes=computed(()=>episodes.value.filter(({ep},i)=>
  (!season.value || seasonOf(ep.title)===season.value) && episodeMatches(ep.title,i,search.value)))
watch(season,()=>remember())
watch([season,search],()=>{if(selectedEpisode.value&&!visibleEpisodes.value.some(e=>e.ep.key===selectedEpisode.value))filterEpisode('')})
const work = computed(()=>currentWork(props.body.episodes, rows.value,props.files,props.revision))
const selectedEpisode=ref(''),selectedTask=ref('')
const scope=computed(()=>split.value && selectedEpisode.value ? work.value.filter(w=>w.target?.episode===selectedEpisode.value):work.value)
const waitingTask=computed(()=>{
  if(!props.authorized || !selectedTask.value)return
  const row=scope.value.find(w=>w.row.task_id===selectedTask.value)?.row
  const run=row?.waiting_run, project=props.reader.project
  if(!project || !run || row?.phase!=='waiting_external' || row.generation!==generation ||
     project.project_id!==props.projectId || project.revision_id!==props.revision)return
  const href=shotRunLink(props.projectId,project.manifest.run_refs??[],run)
  if(href)return {href,label:serviceLabel(run.service_id)}
})
const counts = computed(() => {
  const result = {working:0, review:0, human:0, external:0, overdue:0}
  for (const {row} of scope.value) {
    if (row.timed_out) continue
    if (row.candidate_event_id) result.review++
    else if (row.phase === 'working') result.working++
    else if (row.phase === 'waiting_human') result.human++
    else if (row.phase === 'waiting_external' && row.wait_overdue===true) result.overdue++
    else if (row.phase === 'waiting_external') result.external++
  }
  return result
})
const matrix=computed(()=>productionMatrix(scope.value.map(w=>w.row)))
const locations=computed(()=>new Map(scope.value.map(({row,target})=>[row.task_id,target?.label])))
function pointLabel(row:WorkItem) {
  return [phase(row),locations.value.get(row.task_id),row.brief].filter(Boolean).join(' · ')
}
const shown=computed(()=>selectedTask.value?scope.value.filter(w=>w.row.task_id===selectedTask.value):scope.value)
const {appSDK}=useHost()
const identity=appSDK.context.get()
const storageKey=computed(()=>'production-board.'+JSON.stringify([identity.userId,identity.organizationId,identity.stationId,identity.appId,identity.installationId,props.projectId,props.revision]))
let generation=''
let initialized=false
function remember() {
  if (!initialized || !props.authorized) return
  try {
    window.sessionStorage.setItem(storageKey.value, JSON.stringify({split:split.value,season:season.value,episode:selectedEpisode.value,task:selectedTask.value,generation}))
  } catch { /* Session storage is optional. */ }
}
function selectTask(item?:WorkItem){
  const next=item?.task_id===selectedTask.value?undefined:item
  selectedTask.value=next?.task_id||''
  generation=next?.generation||''
  remember()
}
function filterEpisode(key:string) {
  selectedEpisode.value=selectedEpisode.value===key?'':key
  selectTask()
}
function changeTab(value:boolean) {
  if(split.value===value)return
  split.value=value
  selectTask()
}
function restore() {
  if (!initialized) {
    initialized=true
    try {
      const saved=JSON.parse(window.sessionStorage.getItem(storageKey.value)||'null')
      if(saved){
        split.value=!props.single && saved.split===true
        season.value=seasons.value.includes(saved.season)?saved.season:''
        selectedEpisode.value=props.body.episodes.some(e=>e.key===saved.episode)?saved.episode:''
        if (!split.value || !saved.episode || selectedEpisode.value) {
          const hit=scope.value.find(w=>w.row.task_id===saved.task && w.row.generation && w.row.generation===saved.generation)
          selectedTask.value=hit?.row.task_id||''
          generation=hit?.row.generation||''
        }
      }
    } catch { /* Never derive authorization or media from a saved position. */ }
  }
  if (!scope.value.some(w=>w.row.task_id===selectedTask.value && w.row.generation===generation)) selectTask()
}
function phase(row:WorkItem){
 if (row.phase==='waiting_external' && row.wait_overdue===true) return '等待超时'
 return row.timed_out?'已超时':row.candidate_event_id?'待决定':phases[row.phase]||'待核对'
}
const stages = computed(()=>{
  const sum=(key:'total'|'selected'|'frames'|'film'|'edit')=>episodes.value.reduce((n,e)=>n+Number(e[key]),0)
  return [
    ['script',props.single?(props.body.script_file_id||episodes.value.some(e=>e.ep.script_file_id)?'已有原稿':'待补充'):episodes.value.length+' 集','script'],
    ['preparation',props.body.globals.filter(g=>g.kind!=='script'&&(g.file_ids.length||g.selected_versions.length)).length+' 项','character'],
    ['storyboard',sum('frames')+' 镜','production'],
    ['shooting',sum('total')+' 镜计划','production'],
    ['quality',sum('selected')+' 镜选用','production'],
    ['editing',sum('edit')+(props.single?' 份':' 集'),'production'],
    ['delivery',sum('film')+(props.single?' 部成片':' 集成片'),'delivery']
  ]
})
let sequence=0
const denied=ref(false)
const paused=useProductionWatch(()=>{
  if (props.authorized && !busy.value && !denied.value && !refreshProject.value) void reload()
},offline=>{
  ++sequence
  busy.value=false
  rows.value=[]
  if (offline && props.authorized && !denied.value && !refreshProject.value) error.value='网络已断开，恢复后会重新读取制作任务。'
})
async function reload() {
  if (paused.value || denied.value || refreshProject.value || busy.value) return
  const token=++sequence, id=props.projectId
  error.value=''
  refreshProject.value=false
  if (!props.authorized) { rows.value=[];busy.value=false;return }
  busy.value=true
  try {
    const items=await readProduction(cursor=>{
      if (token!==sequence) throw Error()
      return callTool<WorkPage>('project.crew_task_list',{project_id:id,include_production:true,limit:100,...(cursor?{cursor}:{})},id)
    },{project:id,revision:props.revision})
    if (token===sequence) {
      rows.value=items
      restore()
    }
  } catch(cause) {
    if(token!==sequence)return
    rows.value=[]
    error.value='暂时无法读取制作任务。'
    if (cause instanceof Error && cause.name==='ProjectRevisionChanged') {refreshProject.value=true;error.value='项目已更新。'}
    if (cause instanceof MCPRequestError && [401,403].includes(cause.status)) {
      denied.value=true
      error.value='当前账号已无制作任务访问权限。'
      selectTask()
      try { window.sessionStorage.removeItem(storageKey.value) } catch {}
    }
  }
  finally { if (token===sequence) busy.value=false }
}
watch(()=>[props.projectId,props.revision,props.authorized],()=>{
  rows.value=[]
  ++sequence
  busy.value=false
  denied.value=false
  refreshProject.value=false
  error.value=''
  initialized=false
  split.value=false
  selectedEpisode.value=''
  selectTask()
  void reload()
})
onBeforeUnmount(()=>{ ++sequence })
</script>

<template>
  <section class="board" aria-label="项目全景">
    <header><h2>项目全景</h2>
      <template v-if="!single"><button :aria-pressed="!split" @click="changeTab(false)">全剧</button><button data-testid="episode-tab" :aria-pressed="split" @click="changeTab(true)">分集进度</button></template>
      <span v-if="authorized && !error && (!busy || rows.length)">{{ counts.working }} 项进行中<template v-if="counts.review"> · {{counts.review}} 项待决定</template><template v-if="counts.human"> · {{counts.human}} 项待人工处理</template><template v-if="counts.external"> · {{counts.external}} 项等待服务结果</template><template v-if="counts.overdue"> · {{counts.overdue}} 项等待超时</template></span>
    </header>
    <div v-if="!split" class="track">
      <RouterLink v-for="[name,count,tab] in stages" :key="name" :to="link({tab,view:name==='storyboard'?'boards':name==='quality'||name==='editing'?name:undefined})">
        <b>{{ stageNames[name] }}</b><small>{{ count }}</small>
      </RouterLink>
    </div>
    <div v-else class="episodes">
      <select v-if="seasons.length" v-model="season" aria-label="选择季"><option value="">全部季</option><option v-for="name in seasons" :key="name">{{name}}</option></select>
      <input v-if="episodes.length>10" v-model="search" type="search" aria-label="搜索集数或名称" placeholder="集数或名称" />
      <p v-if="!visibleEpisodes.length">没有匹配的剧集</p>
      <div class="episode-row" v-for="e in visibleEpisodes" :key="e.ep.key">
        <button :data-testid="'episode-'+e.ep.key" :aria-pressed="selectedEpisode===e.ep.key" @click="filterEpisode(e.ep.key)">
        <b>{{ e.ep.title }}</b><span>{{ e.scenes }} 场</span><progress :max="e.total||1" :value="e.selected" aria-label="已选用镜头"></progress>
        <span>{{ e.selected }} / {{ e.total }} 镜</span><span>{{ e.film ? '已有成片' : e.edit ? '已有剪辑' : '尚无成片' }}</span>
        </button>
        <RouterLink :to="link({tab:'production',episode:e.ep.key})">查看镜头</RouterLink>
      </div>
    </div>
    <div v-if="matrix.count" class="matrix">
      <table aria-label="制作阶段与专员">
        <thead><tr><th>阶段 · {{matrix.count}} 项</th><th v-for="role in matrix.roles" :key="role">{{role}}</th></tr></thead>
        <tbody>
          <tr v-for="(label,k) in stageNames" :key="k" :class="{occupied:matrix.counts.has(k)}">
            <th scope="row">{{ label }} <small>{{ matrix.counts.get(k)||'—' }}</small></th>
            <td v-for="role in matrix.roles" :key="role">
              <button v-for="row in matrix.cells.get(k+'/'+role)" :key="row.task_id" class="point"
                :data-state="phase(row)" :aria-pressed="row.task_id===selectedTask"
                :title="pointLabel(row)" :aria-label="pointLabel(row)" @click="selectTask(row)">
                {{phase(row)}}<span v-if="locations.get(row.task_id)" class="location">{{locations.get(row.task_id)}}</span>
              </button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <button v-if="selectedTask && shown.length" @click="selectTask()">显示本范围全部工作</button>
    <p v-if="error" role="status">{{error}}<button v-if="refreshProject" data-testid="reopen-project" @click="emit('refresh')">读取最新项目</button><button v-else-if="!paused && !denied" data-testid="reload-board" @click="reload">重试</button></p>
    <p v-else-if="authorized && !scope.length">{{ busy ? '正在读取任务…' : '当前范围暂无已登记的专员任务。' }}</p>
    <div v-else class="work">
      <details v-for="{row,target,inputs,file} in shown" :key="row.task_id+row.generation" :open="selectedTask===row.task_id">
        <summary data-testid="work-detail" @click.prevent="selectTask(row)"><span :class="{active:row.phase==='working'&&!row.timed_out&&!row.candidate_event_id}">{{phase(row)}}</span>
          {{ workLabel(row) }}<template v-if="target"> · {{target.label}}</template> · {{ row.brief }}</summary>
        <p v-if="row.last_revision_note">上次返修 · {{ row.last_revision_note }} <small v-if="row.last_revision_at">{{new Date(row.last_revision_at).toLocaleString('zh-CN')}}</small></p>
        <p v-if="row.progress">{{ row.progress }}</p>
        <small>{{ row.input_count }} 份输入</small>
        <small v-if="row.updated_at">{{new Date(row.updated_at).toLocaleString('zh-CN')}}</small>
        <RouterLink v-if="target" :to="link(target)">{{ target.label }}</RouterLink>
        <p v-if="row.opinion">{{ row.opinion.note }}</p>
        <p v-if="selectedTask===row.task_id && row.phase==='waiting_external'">
          <span v-if="row.wait_overdue===true">已超过预计等待时间，请核对原任务结果。</span>
          <RouterLink v-if="waitingTask" :to="waitingTask.href" data-testid="wait-run">查看{{waitingTask.label}}进度</RouterLink>
        </p>
        <div v-if="selectedTask===row.task_id" class="task-assets">
          <figure v-if="file" :key="file.content_ref.version_id">
            <figcaption>{{row.selected_event_id?'已采用作品':'待决定作品'}}</figcaption>
            <ProjectMedia :reader="reader" :file-id="file.file_id" :kind="workMedia(file.path)" :label="row.brief" thumbnail contain/>
          </figure>
          <section v-if="inputs.length">
            <h3>本次输入</h3>
            <div class="input-strip">
              <figure v-for="(source,n) in inputs" :key="n+source.file_id+source.content_ref.version_id">
                <ProjectMedia :reader="reader" :file-id="source.file_id" :kind="workMedia(source.path)" :label="'输入素材 '+(n+1)" thumbnail contain/>
                <figcaption>{{workMedia(source.path)==='image'?'参考图':workMedia(source.path)==='audio'?'音频':workMedia(source.path)==='video'?'视频':'资料'}} {{n+1}}</figcaption>
              </figure>
            </div>
          </section>
          <small v-else-if="row.input_count">原始输入暂时无法核对，请查看对应镜头。</small>
        </div>
      </details>
    </div>
    <small v-if="rows.length>work.length">另有 {{ rows.length-work.length }} 项任务需核对修订或对象。</small>
  </section>
</template>

<style scoped>
.task-assets {display:grid;gap:18px;margin-top:14px;grid-template-columns:repeat(auto-fit,minmax(min(100%,300px),1fr))}
.task-assets :is(figure,section) {min-width:0;margin:0}
.task-assets :is(h3,figcaption) {font-size:13px;font-weight:550;margin:0 0 8px;color:var(--ink)}
.input-strip {display:grid;grid-auto-flow:column;grid-auto-columns:min(176px,80%);gap:12px;overflow-x:auto}
.input-strip figcaption {margin-top:6px;color:var(--muted)}
.board { margin:24px 0; padding:20px 26px; border-radius:14px; background:var(--shell-panel); min-width:0 }
header { display:flex; align-items:center; gap:18px; flex-wrap:wrap; margin-bottom:18px }
h2 { font-size:18px; margin:0 }
button { color:var(--muted); background:none; border:0; border-bottom:2px solid transparent; padding:6px 0; cursor:pointer }
button[aria-pressed=true] { color:var(--ink);border-color:var(--accent) }
header span { margin-left:auto; font-variant-numeric:tabular-nums }
.track { display:grid; grid-template-columns:repeat(7,minmax(112px,1fr)); overflow:auto; padding-block:12px }
a { text-decoration:none;color:inherit }
a:hover,.active { color:var(--accent) }
.track a { position:relative; padding-top:18px; display:grid; gap:6px; border-top:2px solid var(--line) }
.track a::before { content:''; position:absolute; top:-6px; width:10px; height:10px; border-radius:50%; background:var(--accent); box-shadow:0 0 0 5px var(--accent-soft) }
small,p,.episodes span { color:var(--muted); font-size:13px; font-variant-numeric:tabular-nums }
.episodes,.work { max-height:360px; overflow:auto }
.episode-row {display:flex; align-items:center; gap:14px}
.episode-row a {white-space:nowrap;color:var(--accent)}
.episode-row button { flex:1; text-align:left; display:grid; grid-template-columns:minmax(160px,2fr) 60px minmax(90px,1fr) 110px 90px; gap:14px; align-items:center; padding:14px 0; white-space:nowrap }
.episodes b { overflow:hidden; text-overflow:ellipsis }
progress { width:100%; accent-color:var(--accent) }
details { padding:12px 0; border-top:1px solid var(--line); line-height:1.75; overflow-wrap:anywhere }
summary { cursor:pointer }
details span,small { margin-right:16px }

.matrix { overflow:auto; margin:14px 0; border:1px solid var(--line); border-radius:12px; max-height:420px }
.matrix table {width:100%;border-spacing:0;table-layout:auto;font-size:13px;white-space:nowrap}
.matrix th,.matrix td {text-align:center;border-bottom:1px solid var(--line);padding:8px 14px;min-width:84px}
.matrix th:first-child {position:sticky;left:0;z-index:1;text-align:left;background:var(--shell-panel)}
.matrix thead th {position:sticky;top:0;z-index:2;background:var(--panel)}
.matrix thead th:first-child {z-index:3;background:var(--panel)}
.matrix tbody th {color:var(--muted);font-weight:400}
.matrix .occupied th {color:var(--ink);font-weight:600}
.matrix tbody tr:last-child>* {border-bottom:0}
.matrix .point {font:inherit;font-size:12px;display:inline-flex;align-items:center;gap:6px;margin:1px 2px;padding:6px 10px;border:0;background:var(--panel);border-radius:7px}
.point .location {max-width:18ch;overflow:hidden;text-overflow:ellipsis}
.point::before {content:'';width:7px;height:7px;background:currentColor;border-radius:50%}
.matrix .point[data-state=进行中] {color:var(--accent);background:var(--accent-soft)}
.matrix .point:is([data-state=待审核],[data-state=待决定],[data-state=已超时]) {color:var(--amber);background:var(--subtle)}
.matrix .point[aria-pressed=true] {box-shadow:0 0 0 1.5px currentColor}
</style>
