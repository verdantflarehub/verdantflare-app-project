<script setup lang="ts">
import { singleFilm } from '../../platform/work-structure'
import ProjectRuns from '../ProjectRuns.vue'
import ProjectMedia from '../ProjectMedia.vue'
import { dramaPoster, dramaSectionCount } from '../../platform/drama-card'
import DramaIcon from './DramaIcon.vue'
import ProductionBoard from './ProductionBoard.vue'
import { computed } from 'vue'
import type { RouteLocationRaw } from 'vue-router'
import { ProjectReader, projectContentView } from '../../platform/project-reader'
import { dramaText } from '../../platform/drama-presentation'

const emit=defineEmits<{refresh:[]}>()
const props = defineProps<{
  reader: ProjectReader
  link: (change: Record<string, string | undefined>) => RouteLocationRaw
}>()

const project = computed(() => props.reader.project!)
const drama = computed(() => projectContentView(project.value, props.reader.content)!.ai_short_drama!)
const single = computed(()=>singleFilm(project.value.manifest.extensions?.['studio.production_format'],drama.value.episodes))
const allShots = computed(() => drama.value.episodes.flatMap(e => e.scenes.flatMap(s => s.shots)))
const access = computed(()=>{
  const account=project.value
  const role=account.can_delete?'所有者':account.can_write?'可编辑':'可查看'
  const sources=Array.isArray(account.access_sources) ? account.access_sources.flatMap(entry=>{
    if(!entry || !['editor','reader'].includes(entry.role) || entry.role==='editor' && !account.can_write) return []
    const source=entry.kind==='direct'?'直接邀请':entry.kind==='group' && typeof entry.name==='string'?entry.name.trim():''
    return source?[source+' · '+(entry.role==='editor'?'可编辑':'可查看')]:[]
  }):[]
  return {role,sources}
})
const sceneCount = computed(() => drama.value.episodes.reduce((n, episode) => n + episode.scenes.length, 0))
const shotCount = computed(() => allShots.value.length)
const budget = computed(() => allShots.value.reduce((n, s) => n + (s.duration_seconds || 0), 0))
const poster = computed(() => dramaPoster(props.reader.content,project.value.manifest.files))
const story = computed(() => human(props.reader.content?.overview || scriptGlobal.value?.description || drama.value.episodes.find(ep=>ep.overview)?.overview))
const scriptGlobal = computed(() => drama.value.globals.find(g => g.kind === 'script'))
const reviewName = (value?: string) => ({ unreviewed: '待审核', in_review: '审核中', approved: '已有审核记录', rejected: '需修改' }[value || ''] || '审核未登记')
const human = (text?: string | null) => dramaText(text, drama.value).replace(/\*\*/g, '').replace(/^\s*\||\|\s*$/g, '').replace(/\s*\|\s*/g, ' · ').trim()

const scriptKinds = [
  { key: 'script', label: '剧本正文' },
  { key: 'character', label: '人物小传' },
  { key: 'location', label: '地点与场次' },
  { key: 'wardrobe', label: '服装造型' },
  { key: 'prop', label: '道具设定' },
  { key: 'continuity', label: '逐镜连续性' },
  { key: 'sound', label: '声音' },
  { key: 'music', label: '配乐' },
]

</script>

<template>
  <div class="overview-grid">
    <section class="story-cover">
      <div class="story-copy">
        <span class="eyebrow">{{single?'故事简介':'全剧故事'}}</span>
        <h2>{{ project.manifest.name }}</h2>
        <p v-if="story">{{ story }}</p>
        <div class="story-numbers">
          <span v-if="!single">{{ drama.episodes.length }} 集</span><span>{{ sceneCount }} 场</span><span>{{ shotCount }} 镜</span>
        </div>
      </div>
      <div v-if="poster.file" class="poster">
        <ProjectMedia :reader="reader" :file-id="poster.file" kind="image" :label="project.manifest.name" thumbnail :edge="640" />
        <small v-if="poster.source">{{poster.source}}</small>
      </div>
    </section>
    <aside class="panel">
      <h2>作品进度</h2>
      <p class="muted">{{ allShots.filter(sh=>sh.selected_result_file_id).length }} / {{ shotCount }} 镜已选用</p>
      <dl>
        <dt>篇幅</dt>
        <dd><template v-if="!single">{{ drama.episodes.length }} 集 · </template>{{ sceneCount }} 场 · {{ shotCount }} 镜</dd>
        <dt>画面预算</dt>
        <dd>{{ budget ? `${Math.floor(budget / 60)} 分 ${budget % 60} 秒` : '尚未填写' }}</dd>
        <dt>剧本</dt>
        <dd>{{scriptGlobal ? reviewName(scriptGlobal.definition_review.state) : drama.script_file_id ? '已有原稿' : '未登记全剧原稿'}}</dd>
        <dt>制作素材</dt>
        <dd>{{ drama.globals.filter(g => g.versions.length).length }} 项已有候选</dd>
      </dl>
      <p class="muted">已登记 {{ drama.deliverables.filter(d=>d.file_ids.length || d.selected_version_key).length }} 项交付成果。</p>
      <details class="access-info" v-if="project.can_write!==undefined">
        <summary>我的权限 · {{access.role}}</summary>
        <p v-if="project.can_delete">你是这部作品的所有者，可在全部项目中管理作品。</p>
        <p v-for="(source,i) in access.sources" :key="i">{{source}}</p>
        <p v-if="!project.can_delete && !access.sources.length">当前项目未返回授权来源。</p>
      </details>
    </aside>
  </div>
  <ProductionBoard :single="single" @refresh="emit('refresh')" :reader="reader" :body="drama" :files="project.manifest.files" :link="link" :project-id="project.project_id" :revision="project.revision_id"
    :authorized="!!project.can_write && project.revision_id===project.head_revision_id" />
  <ProjectRuns :reader="reader" :project="project" :drama="drama" :to="(r,version)=>({ ...link({tab:'runs'}) as object,query:{run:r.service_id+':'+r.run_id,version} })" />
  <header class="section-head">
    <h2>剧本与配套设定</h2>
    <span class="muted">一部作品，共用一套创作依据</span>
  </header>
  <div class="document-grid">
    <RouterLink v-for="k in scriptKinds" :key="k.key" class="document-card" :to="link({ tab: k.key === 'character' ? 'script' : k.key, kind: k.key })">
      <DramaIcon :kind="k.key"/>
      <h3>{{ k.label }}</h3>
      <span class="section-count">{{ dramaSectionCount(drama,k.key) }}</span>
    </RouterLink>
  </div>
  <section class="future">
    <h2>后续创作</h2>
    <p class="muted">人物小传用于人物形象，服装设定用于造型，地点与道具设定用于场景制作。选定成果可整理为数字世界资产，供后续作品复用。</p>
  </section>
</template>

<style scoped>
.access-info {margin-top:12px;color:var(--muted);font-size:13px;line-height:1.65;overflow-wrap:anywhere}
.access-info summary {cursor:pointer;color:var(--ink)}
.access-info p {margin:5px 0}
.panel { background: var(--shell-panel); border: 1px solid var(--line); border-radius: 8px; padding: 20px; min-width: 0; }
h2 { font-size: 18px; line-height: 1.35; margin: 0 0 10px; }
.panel h2 { font-size: 15px; }
h3 { font-size: 15px; margin: 8px 0; }
.muted { color: var(--muted); font-size: 12px; line-height: 1.85; }
.section-head { margin: 24px 0 16px; display: flex; align-items: start; justify-content: space-between; gap: 20px; }
.section-head h2 { margin: 3px 0 0; }
.btn { justify-self: start; font-size: 14px; border-radius: 8px; padding: 8px 12px; min-height: 35px; }
.overview-grid { display: grid; grid-template-columns: minmax(0, 1fr) 280px; gap: 22px; }
.story-cover { border: 1px solid var(--line); border-radius: 8px; background: var(--shell-panel); padding: 30px; display: grid; grid-template-columns: 190px minmax(0, 1fr); gap: 30px; align-items: center; }
.story-cover p { margin: 10px 0 24px; font-size: 16px; line-height: 1.9; }
.cover-label { font-family: "Songti SC", serif; font-size: 38px; line-height: 1.9; letter-spacing: .16em; border-right: 1px solid var(--line); padding: 25px 18px 25px 0; }
.cover-label span { font-size: 24px; }
.eyebrow { color: var(--accent); font-size: 11px; letter-spacing: .12em; }
dl { display: grid; grid-template-columns: 85px 1fr; font-size: 13px; gap: 12px; margin: 20px 0; }
dt { color: var(--muted); }
dd { margin: 0; }
.document-grid { display:grid; grid-template-columns:repeat(auto-fit,minmax(min(100%,252px),1fr)); gap:10px }
.document-card {
  display:grid; grid-template-columns:24px minmax(0,1fr) auto; align-items:center; gap:12px;
  min-height:52px; padding:12px 15px; border:1px solid var(--line); border-radius:10px;
  background:var(--shell-panel); color:var(--ink); text-decoration:none;
}
.document-card svg { color:var(--accent) }
.document-card:hover,.document-card:focus-visible { border-color:var(--accent); background:var(--subtle) }
.document-card h3 { margin:0; font-size:14px; line-height:1.5; font-weight:550 }
.section-count { font-size:12px; color:var(--muted); white-space:nowrap; font-variant-numeric:tabular-nums }
.poster small {position:absolute; left:8px; bottom:8px; padding:4px 7px; font-size:12px; border-radius:6px; background:#10131ad6; color:#fff}
.future { border-top: 1px solid var(--line); padding-top: 22px; margin-top: 30px; }
@media (max-width: 1250px) { .overview-grid { grid-template-columns: minmax(0, 1fr); } }
@media (max-width: 800px) {
  .document-grid, .overview-grid, .story-cover { grid-template-columns: minmax(0, 1fr); }
  .section-head { flex-wrap: wrap; }
  .cover-label { border-right: 0; border-bottom: 1px solid var(--line); padding: 0 0 20px; font-size: 30px; line-height: 1.5; }
  .story-cover { padding: 24px; }
  .panel { padding: 16px; }
}

.overview-grid .story-cover { display:flex; gap:clamp(18px,3vw,46px); align-items:center; padding:clamp(20px,3vw,40px); border-radius:14px; background:radial-gradient(ellipse at 88% 12%,#9eb4c62b,transparent 54%), var(--shell-panel); color:var(--ink); border:1px solid var(--line);min-width:0 }
.story-copy {flex:1; min-width:0;overflow-wrap:anywhere}
.story-copy h2 {margin:12px 0; font-size:clamp(22px,2vw,32px); line-height:1.4}
.story-copy p {line-height:1.85;max-width:42em;max-height:13em;overflow:auto}
.story-numbers {display:flex;gap:16px;font-variant-numeric:tabular-nums;white-space:nowrap;color:var(--muted)}
.poster {position:relative;flex:0 0 clamp(116px,27%,215px);aspect-ratio:2/3;border-radius:9px;overflow:hidden}
.poster :deep(.project-media),.poster :deep(.image-open),.poster :deep(img) {width:100%;height:100%;aspect-ratio:auto;object-fit:cover}
</style>
