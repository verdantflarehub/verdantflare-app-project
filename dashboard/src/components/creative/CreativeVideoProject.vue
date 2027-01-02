<script setup lang="ts">
import ObjectTextEdit from "../ObjectTextEdit.vue"
import UnassignedSources from "../UnassignedSources.vue"
import MaterialSource from "../MaterialSource.vue"
import { computed, ref, watch, watchEffect } from 'vue'
import { useRoute } from 'vue-router'
import FilmSelection from '../video/FilmSelection.vue'
import FilmBoardDetail from './FilmBoardDetail.vue'
import ShotOrder from '../ShotOrder.vue'
import { workbench } from '../../platform/workbench'
import { shootingList, takeTitles } from '../../platform/shot-order'
import ProjectMedia from '../ProjectMedia.vue'
import CreativeMusicMaterial from './CreativeMusicMaterial.vue'
import CreativeVideoEditor from './CreativeVideoEditor.vue'
import CreativePlanningEditor from './CreativePlanningEditor.vue'
import CreativeExport from './CreativeExport.vue'
import CreativeCutPlayer from './CreativeCutPlayer.vue'
import CreativeEditEditor from './CreativeEditEditor.vue'
import CreativeDelivery from './CreativeDelivery.vue'
import CreativeCraftConsultation from './CreativeCraftConsultation.vue'
import { briefLabels, creativeDirections } from '../../platform/project-content'
import type { ProjectReader } from '../../platform/project-reader'

const props = defineProps<{ reader: ProjectReader; tab: string }>()
const route = useRoute()
const work = computed(() => props.reader.content!.creative_video!)
function selection<T extends { key: string }>(key: string, rows: T[]) {
  const value = route.query[key]
  if (value === undefined) return rows[0]
  return typeof value === 'string' && value ? rows.find(row => row.key === value) : undefined
}
const revision = computed(() => props.reader.project!.project_id + '/' + props.reader.project!.revision_id)
const link = (change: Record<string, string | undefined>) => ({ path: route.path, query: { ...route.query, ...change } })
const arranging = ref<{sequence:string;shot:string}>()
const replay = ref(false)
const selectedEdit = computed(() => selection('edit', work.value.edits))
const shots = computed(()=>shootingList(work.value))
// A section can reuse a shot. Its position is local, its display number is not.
const numbers = computed(() => new Map(shots.value.map((shot, index) => [shot.key, index + 1])))
const sections = computed(() => {
  const grouped = new Set(work.value.sequences.flatMap(s => s.shot_keys))
  const rest = shots.value.filter(s => !grouped.has(s.key)).map(s => s.key)
  return rest.length ? [...work.value.sequences, {key:'',label:'其他分镜',shot_keys:rest}] : work.value.sequences
})
const titles = computed(() => takeTitles(work.value))
const notes = computed(()=>workbench(props.reader.project!))
const selectedShot = computed(() => selection('shot', shots.value))
watchEffect(() => {
  props.reader.prepareShot(props.tab === 'shots' ? selectedShot.value?.key || '' : '')
})
watch([revision, selectedEdit, () => props.tab], () => { replay.value = false; arranging.value = undefined })
const row = computed(()=>notes.value['shot/'+selectedShot.value?.key])
const byKey = computed(()=>new Map(shots.value.map(s=>[s.key,s])))
const labels = computed(() => briefLabels(props.reader.project?.manifest.extensions?.['studio.production_format']))
const reviewName: Record<string, string> = { pending: '待审核', in_review: '审核中', approved: '已通过', changes_requested: '需修改', rejected: '未通过' }
const writable = computed(() => {
  const project = props.reader.project
  return project?.can_write === true && project.revision_id === project.head_revision_id &&
    !['planned', 'preview', 'approved', 'submitted'].includes(project.production_phase || '')
})
const states:Record<string,string> = {...reviewName,planned:'计划中',candidate:'候选',ready:'已就绪',draft:'草案',rough:'试剪',review:'送审中',picture_locked:'已锁片',selected:'已选用',recorded:'已登记',cleared:'已授权',blocked:'受限',expired:'已过期',delivered:'已交付',exported:'已导出',locked:'已锁定',archived:'已归档',discarded:'未采用',failed:'未成功',pending_review:'待审核',superseded:'已替换',verified:'已确认',active:'有效',revoked:'已撤销',unknown:'待确认'}
const stateLabel=(key?:string|null)=>states[key||'']||'待确认'
function editTitle(key?:string|null){
  const i=work.value.edits.findIndex(e=>e.key===key)
  return i<0?'待选剪辑':'方案 '+(i+1)
}
const label = (value: string | null | undefined) => value || '未填写'
const emit = defineEmits<{ saved: [revision: string]; updated: [reader: ProjectReader] }>()
</script>

<template>
  <div class="creative-work">
    <template v-if="tab === 'overview'">
      <div class="summary"><div><small>创作方向</small><strong>{{ creativeDirections[work.direction] }}</strong></div><div><small>计划镜头</small><strong>{{ work.shots.length }}</strong></div><div><small>交付版</small><strong>{{ work.delivery_variants.length }}</strong></div><div><small>待审核</small><strong>{{ work.reviews.filter(r => r.state === 'pending' || r.state === 'in_review').length }}</strong></div></div>
      <div class="columns"><section><h2>{{labels.goal}}</h2><p>{{ work.brief.goal }}</p><dl class="facts"><dt>受众</dt><dd>{{ label(work.brief.audience) }}</dd><dt>核心信息</dt><dd>{{ label(work.brief.message) }}</dd><dt>{{labels.action}}</dt><dd>{{ label(work.brief.action) }}</dd></dl></section><section><h2>交付进度</h2><div v-if="!work.delivery_variants.length" class="empty">尚未规划交付版。</div><div v-for="variant in work.delivery_variants" :key="variant.key" class="line"><RouterLink :to="link({ tab: 'delivery', variant: variant.key })">{{ variant.channel }} · {{ variant.language }}</RouterLink><span>{{ variant.width }} × {{ variant.height }} · {{ variant.target_frames }} 帧</span></div></section></div>
    </template>

    <template v-else-if="tab === 'cast'">
      <section><h2>物料与授权</h2>
      <UnassignedSources :reader="reader" :to="link({tab:'references'})"/>
        <MaterialSource v-if="work.music_source?.kind==='world_asset'" :direct="work.music_source" label="配乐" />
        <CreativeMusicMaterial v-else-if="work.music_source?.kind==='project_file'" :owner="reader.project!" :source="work.music_source" />
        <p v-for="(right,index) in work.rights" :key="right.key">授权材料 {{index+1}} · {{stateLabel(right.status)}}</p>
        <RouterLink :to="link({tab:'files'})">查看原始素材</RouterLink>
      </section>
    </template>
    <template v-else-if="tab === 'brief'">
      <details v-if="writable"><summary>编辑任务书</summary><CreativeVideoEditor :reader="reader" @saved="emit('saved', $event)" /></details>
      <div class="columns"><section><h2>作品任务书</h2><ObjectTextEdit v-if="writable" :reader="reader" :target="{kind:'brief',key:work.brief.key,title:'任务书 · '+labels.goal,before:work.brief.goal}"/><dl class="facts"><dt>目标</dt><dd>{{ work.brief.goal }}</dd><dt>委托方</dt><dd>{{ label(work.brief.client) }}</dd><dt>受众</dt><dd>{{ label(work.brief.audience) }}</dd><dt>核心信息</dt><dd>{{ label(work.brief.message) }}</dd><dt>{{labels.action}}</dt><dd>{{ label(work.brief.action) }}</dd></dl><ProjectMedia v-if="work.brief.file_id" :reader="reader" :file-id="work.brief.file_id" kind="file" label="完整任务书" /></section></div>
    </template>

    <template v-else-if="(tab === 'story' || tab === 'storyboards') && route.query.shot !== undefined">
      <FilmBoardDetail v-if="selectedShot" :reader="reader" :shot="selectedShot.key"
        :title="['第 '+numbers.get(selectedShot.key)+' 镜',row?.title?.value].filter(Boolean).join(' · ')" :description="row?.board?.value"
        :adopted="selectedShot.storyboard_file_id" @updated="emit('updated',$event)" @saved="emit('saved',revision)"/>
      <div v-else class="empty">分镜已变化。<RouterLink replace :to="link({shot:undefined})">返回分镜</RouterLink></div>
    </template>
    <template v-else-if="tab === 'story' || tab === 'storyboards'">
      <details v-if="writable"><summary>编辑创意与分镜</summary><CreativePlanningEditor :reader="reader" view="story" @saved="emit('saved', $event)" /></details>
      <section v-if="work.concepts.length"><h2>创意方案</h2><div v-for="(concept,i) in work.concepts" :key="concept.key" class="line"><span>方案 {{ i+1 }} · {{ stateLabel(concept.status) }}</span><ProjectMedia v-if="concept.file_id" :reader="reader" :file-id="concept.file_id" kind="file" label="查看方案" /></div></section>
      <ShotOrder v-if="writable && arranging" auto-open :reader="reader" :group="{sequence:arranging.sequence}" :shot="arranging.shot" @close="arranging=undefined" @saved="emit('saved',$event)"/>
      <section><h2>分镜顺序</h2><p v-if="!shots.length" class="empty">尚未登记分镜。</p><div v-for="(sequence,i) in sections" :key="sequence.key">
        <div class="line"><strong>{{ sequence.label || '段落 '+(i+1) }}</strong><span>{{ sequence.shot_keys.length }} 镜</span></div>
        <div class="film-board">
          <article v-for="key in sequence.shot_keys" :key="key">
            <RouterLink class="open-board" :to="link({shot:key})" :aria-label="'查看分镜 '+numbers.get(key)">
              <ProjectMedia v-if="byKey.get(key)?.storyboard_file_id" inert :reader="reader" :file-id="byKey.get(key)!.storyboard_file_id" kind="image" label="分镜" thumbnail contain :edge="640"/>
              <span v-else>{{ writable && !reader.project?.production_phase ? '查看分镜 · 画第一张图' : '查看分镜' }}</span>
            </RouterLink>
            <b>第 {{ numbers.get(key) }} 镜 · {{ byKey.get(key)?.planned_frames }} 帧{{ notes['shot/'+key]?.first?.value==='1'?' · 首拍':'' }}</b>
            <span>{{ notes['shot/'+key]?.board?.value || notes['shot/'+key]?.title?.value || key }}</span>
            <small v-if="notes['shot/'+key]?.priority?.value">关键镜 · {{ notes['shot/'+key].priority.value }}</small>
            <div class="line">
              <button v-if="writable && sequence.key" type="button" class="btn" @click="arranging={sequence:sequence.key,shot:key}">排镜</button>
              <RouterLink :to="link({tab:'desk',shot:undefined,target:'shot/'+key})">进入拍摄</RouterLink>
            </div>
          </article>
        </div>
      </div></section>
    </template>

    <FilmSelection v-else-if="tab === 'quality'" :reader="reader" />
    <template v-else-if="tab === 'shots'">
      <p v-if="route.query.shot !== undefined && !selectedShot" role="status">镜头链接已失效，请重新选择镜头。</p>
      <details v-if="writable && selectedShot && tab==='shots'"><summary>新增镜头素材</summary><CreativePlanningEditor :key="revision" :reader="reader" view="shots" :current-shot="selectedShot.key" @saved="emit('saved', $event)" /></details>
      <div v-if="!work.shots.length" class="empty">尚未登记镜头。</div><div v-else class="columns"><section><h2>拍摄进度</h2><div v-for="(shot,index) in shots" :key="shot.key" class="line"><RouterLink :to="link({ shot: shot.key })">第 {{index+1}} 镜</RouterLink><span>{{ shot.planned_frames }} 帧 · {{ shot.take_keys.length }} 个候选</span></div></section><section v-if="selectedShot"><h2>第 {{ shots.indexOf(selectedShot)+1 }} 镜{{ row?.first?.value==='1'?' · 本片首拍':'' }}</h2><p v-if="row?.priority?.value">关键镜 · {{ row.priority.value }}</p><p v-if="row?.board?.value">{{ row.board.value }}</p><MaterialSource :refs="reader.project?.manifest.asset_refs" :target="'shot/'+selectedShot.key" /><ProjectMedia v-if="selectedShot.storyboard_file_id" :reader="reader" :file-id="selectedShot.storyboard_file_id" kind="image" label="分镜" /><p v-else class="muted">尚无分镜画面。</p><div v-for="take in work.takes.filter(t => t.shot_key === selectedShot?.key)" :key="take.key" class="take"><strong>{{ titles.get(take.key) || '待核对素材' }} · {{ stateLabel(take.status) }}</strong><ProjectMedia v-if="take.file_id" :reader="reader" :file-id="take.file_id" kind="video" label="镜头候选" /></div><CreativeCraftConsultation v-if="tab==='shots'" :reader="reader" :shot-key="selectedShot.key" /></section></div>
    </template>

    <template v-else-if="tab === 'edit'">
      <p v-if="route.query.edit !== undefined && !selectedEdit" role="status">剪辑链接已失效，请重新选择剪辑方案。</p>
      <button v-if="selectedEdit" class="btn" @click="replay=true">回放{{editTitle(selectedEdit.key)}}</button>
      <CreativeExport v-if="selectedEdit" :key="revision + '/' + selectedEdit.key" :reader="reader" :edit="selectedEdit" :title="editTitle(selectedEdit.key)" @saved="emit('saved', $event)" />
      <CreativeCutPlayer v-if="replay && selectedEdit" :key="selectedEdit.key" :reader="reader" :edit-key="selectedEdit.key" @close="replay=false" @denied="replay=false" />
      <details v-if="writable && (route.query.edit === undefined || selectedEdit)"><summary>编辑剪辑方案</summary><CreativeEditEditor :key="revision" :reader="reader" @saved="emit('saved', $event)" /></details>
      <div v-if="!work.edits.length" class="empty">尚未登记剪辑版本。</div><div v-else class="columns"><section><h2>剪辑方案</h2><div v-for="(edit,index) in work.edits" :key="edit.key" class="line"><RouterLink :to="link({ edit: edit.key })">方案 {{index+1}}</RouterLink><span>{{ edit.items.length }} 个片段 · {{ stateLabel(edit.state) }}</span></div></section><section v-if="selectedEdit"><h2>{{ editTitle(selectedEdit.key) }} · 时间线</h2><p v-if="selectedEdit.parent_key" class="muted">基于 {{ editTitle(selectedEdit.parent_key) }}</p><p v-if="selectedEdit.music_source?.kind === 'project_file'" class="muted">音乐来自固定项目版本</p><MaterialSource v-else-if="selectedEdit.music_source?.kind === 'world_asset'" :direct="selectedEdit.music_source" label="配乐" /><div v-for="item in selectedEdit.items" :key="`${item.take_key}:${item.timeline_in_frame}`" class="line"><span>{{ titles.get(item.take_key) || '待核对素材' }}</span><span>{{ item.timeline_in_frame }} → {{ item.timeline_in_frame + item.source_out_frame - item.source_in_frame }} 帧</span></div><ProjectMedia v-if="selectedEdit.project_file_id" :reader="reader" :file-id="selectedEdit.project_file_id" kind="file" label="剪辑工程" /></section></div>
    </template>

    <CreativeDelivery v-else-if="tab === 'delivery'" :reader="reader" :writable="writable" @saved="emit('saved',$event)"/>
  </div>
</template>

<style scoped>
.film-board {display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:12px}
.film-board article {padding:14px;border:1px solid var(--line);border-radius:14px;display:grid;gap:10px;align-content:start;min-width:0}
.open-board {display:grid;place-items:center;background:var(--subtle);min-height:130px;aspect-ratio:16/10;width:100%;border-radius:10px;overflow:hidden}
.open-board :deep(.project-media),.open-board :deep(.image-open),.open-board :deep(img) {width:100%;height:100%;max-height:100%;min-height:0;object-fit:contain;pointer-events:none}
.open-board :deep(.image-open){grid-template:minmax(0,1fr)/minmax(0,1fr)}
.film-board small {color:var(--muted)}
@media(max-width:1050px){.film-board {grid-template-columns:repeat(2,minmax(0,1fr))}}
@media(max-width:660px){.film-board {grid-template-columns:1fr}}
.creative-work { display: grid; gap: 24px; min-width: 0; overflow-wrap: anywhere; }
.creative-work section { min-width: 0; padding-top: 16px; border-top: 1px solid var(--line); }
.creative-work h2 { font-size: 18px; margin: 0 0 16px; }
.creative-work h3 { font-size: 14px; margin: 22px 0 10px; }
.creative-work p { margin: 0 0 16px; }
.creative-work a { color: var(--accent); }
.creative-work a:hover { text-decoration: underline; }
.summary { display: grid; grid-template-columns: repeat(4,minmax(0,1fr)); gap: 16px; padding: 14px 0 22px; border-bottom: 1px solid var(--line); }
.summary div { display: grid; gap: 3px; }
.summary small,.muted { color: var(--muted); }
.summary strong { font-size: 19px; }
.columns { display: grid; grid-template-columns: minmax(0,1.35fr) minmax(240px,.85fr); gap: 30px; }
.facts { display: grid; grid-template-columns: 90px minmax(0,1fr); margin: 0; }
.facts dt,.facts dd { padding: 10px 0; border-bottom: 1px solid var(--line); }
.facts dt { color: var(--muted); }.facts dd { margin: 0; }
.line { display: flex; justify-content: space-between; flex-wrap: wrap; gap: 10px; padding: 11px 0; border-bottom: 1px solid var(--line); }
.line span:last-child { color: var(--muted); }.empty { padding: 20px; border: 1px dashed var(--line); color: var(--muted); }
.take { padding: 14px 0; border-top: 1px solid var(--line); }.take strong { display: block; margin-bottom: 10px; }
@media(max-width:760px) { .columns { grid-template-columns: minmax(0,1fr); }.summary { grid-template-columns: repeat(2,minmax(0,1fr)); } }
</style>
