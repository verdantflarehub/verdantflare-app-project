<script setup lang="ts">
import UnassignedSources from "./UnassignedSources.vue"
import MaterialSource from "./MaterialSource.vue"
import { sourceTargets, unassignedSources } from '../platform/material-source'
import { createAssetImport, importError } from '../platform/asset-import'
import { inject, computed, onBeforeUnmount, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ProjectReader, readerError } from '../platform/project-reader'
import { useHost } from '../platform/host'
import { dramaBrowserTarget, parseDramaPath } from '../platform/drama-route'
import { worldTarget } from '../platform/route-links'
import { filePurpose, fileLimit, groupedFileLabels } from '../platform/file-purpose'
import { assetMatch, projectAssets } from '../platform/workbench-assets'
import { types, workbench, workObjects, type Workbench } from '../platform/workbench'
import ProjectRuns from './ProjectRuns.vue'
import { selectedRun, takeForRun } from '../platform/production-runs'
import ProjectMedia from './ProjectMedia.vue'
import ProjectCandidateDetail from './ProjectCandidateDetail.vue'
import ProjectSourceDetail from './ProjectSourceDetail.vue'
import { projectSources } from '../platform/project-source'
import DramaDocument from './drama/DramaDocument.vue'

const props = defineProps<{ reader: ProjectReader; tab: string }>()
const route = useRoute(), { appSDK } = useHost()
const shortDrama = computed(() => parseDramaPath(route.fullPath))
const q = (key: string) => {
  if (shortDrama.value && key === 'find') return shortDrama.value.query.q || ''
  return typeof route.query[key] === 'string' ? route.query[key] as string : ''
}
const project = computed(() => props.reader.project!)
const fileType = (path: string) => /\.(md|txt|json)$/i.test(path) ? 'document' : kind(path)
const labels = computed(() => groupedFileLabels(project.value.manifest.files,props.reader.content?.ai_short_drama))
function purpose(f: { file_id: string; role?: string }) {
  return labels.value.get(f.file_id)?.category ?? filePurpose(f.role)
}
// Build usage links only when searching. Legacy files remain searchable without a valid workbench.
const fileUses = computed(() => {
  const p = project.value, content = props.reader.content || null
  let board: Workbench
  try { board = workbench(p) } catch { board = Object.create(null) }
  const objects = workObjects(content, board, types[p.manifest.category]?.noun || '作品')
  const rows = projectAssets(p, content, board, objects)
  return new Map(rows.flatMap(row => row.file ? [[row.file.file_id, row.uses] as const] : []))
})
const files = computed(() => {
  const term = q('find').trim(), type = q('fileType')
  const matches = assetMatch(term)
  return project.value.manifest.files.filter(f => {
    if (type && type !== fileType(f.path)) return false
    if (!term) return true
    const label = labels.value.get(f.file_id)
    return matches([f.path, filePurpose(f.role), label?.category, label?.title], fileUses.value.get(f.file_id) || [])
  })
})
const visibleFiles = computed(() => files.value.slice(0, fileLimit(q('shown'))))
const file = computed(() => project.value.manifest.files.find(f => f.file_id === q('file')))
const fileLabel = computed(() => labels.value.get(q('file'))?.title)
const fileInfo = ref<{ mime: string; size: number; sha256: string }>(), fileBusy = ref(false)
let fileGeneration = 0
const error = ref('')
const runs = computed(() => project.value.manifest.run_refs || [])
const run = computed(() => selectedRun(runs.value,q('run')))
const take = ref<Awaited<ReturnType<typeof takeForRun>>>()
watch([run,()=>q('version'),()=>props.reader,()=>props.tab], async ([task,key,reader,tab],_,cleanup)=>{
  take.value = undefined
  if (tab !== 'runs' || !task || !key) return
  let current = true
  cleanup(()=>{ current = false })
  try {
    const result = await takeForRun(reader,task,key)
    if (current) take.value = result
  } catch { /* Keep task status available without an unverified shot link. */ }
}, {immediate:true})
const refs = computed(() => project.value.manifest.asset_refs || [])
const sources = computed(() => projectSources(props.reader.content))
const source = computed(() => sources.value.find(s => s.key === q('reference')))
const reference = computed(() => refs.value.find(r => `${r.asset_id}:${r.asset_version_id}:${r.purpose}` === q('reference')))
const referenceMaterials = computed(() => reference.value ? (props.reader.content?.ai_short_drama?.globals || []).filter(g => g.asset_id === reference.value!.asset_id && g.asset_version_id === reference.value!.asset_version_id) : [])
const referenceUsages = computed(() => (props.reader.content?.ai_short_drama?.usages || []).filter(u => referenceMaterials.value.some(g => g.key === u.global_key)))
const unassigned=computed(()=>unassignedSources(props.reader.content,refs.value))
const choices=computed(()=>sourceTargets(props.reader.content,project.value.manifest.files))
const selected=ref(''), assigning=ref(false)
const reload=inject<(()=>void)|undefined>('reloadProject',undefined)
let importer:ReturnType<typeof createAssetImport>|undefined
function resetAssignment(){
  importer?.dispose()
  importer=undefined
  selected.value=''
  assigning.value=false
  error.value=''
}
watch(reference,resetAssignment)
onBeforeUnmount(resetAssignment)
async function assign(){
  const r=reference.value, p=project.value
  if(!r||!unassigned.value.includes(r)||!p.can_write||assigning.value||hidden||!choices.value.some(t=>t.key===selected.value))return
  assigning.value=true
  error.value=''
  let client:typeof importer
  try{
    importer?.dispose()
    client=importer=createAssetImport(appSDK,window.localStorage,r.asset_id,r.asset_version_id)
    const saved=client.pending()
    if(saved){
      const request=saved.request
      if(!request.assign_unscoped||request.project_id!==p.project_id||request.purpose!==r.purpose||request.target!==selected.value){
        error.value='该素材还有其他未确认的提交，请先在带入项目页查询结果。'
        return
      }
      const result=await client.status()
      if(result.state==='preparing'){error.value='正在保存，请稍后查询。';return}
      client.clearTerminal()
      if(result.state!=='committed'){error.value='提交未生效，请刷新作品后重试。';return}
    }else{
      const latest=await client.open(p.project_id)
      if(latest.revision_id!==p.revision_id){error.value='作品已更新，请刷新后重新选择。';return}
      await client.begin(latest,r.purpose,selected.value,true)
      await client.submit()
      client.clearTerminal()
    }
    if(client===importer)reload?.()
  }catch(cause){if(client===importer)error.value=importError(cause)}
  finally{if(client===importer)assigning.value=false}
}
const referenceContinuity = computed(() => reference.value ? (props.reader.content?.ai_short_drama?.continuity || []).filter(c => c.asset_id === reference.value!.asset_id && c.asset_version_id === reference.value!.asset_version_id) : [])
const candidates = computed(() => props.reader.content?.ai_short_drama?.world_candidates || [])
const candidate = computed(() => candidates.value.find(c => c.key === q('candidate')))
let generation = 0, alive = true, hidden = false
const activeEpoch = ref(0)
watch(() => [props.reader, props.tab, q('file'), activeEpoch.value], async () => { const token = ++fileGeneration; fileInfo.value = undefined; fileBusy.value = false; if (!file.value || hidden || props.tab !== 'files') return; fileBusy.value = true; try { const info = await props.reader.download(file.value.file_id); if (alive && !hidden && token === fileGeneration) fileInfo.value = info.version } catch (cause) { if (alive && !hidden && token === fileGeneration) error.value = readerError(cause) } finally { if (alive && token === fileGeneration) fileBusy.value = false } }, { immediate: true })
function link(change: Record<string, string | undefined>) {
  return dramaBrowserTarget(route.fullPath, change) || { path: route.path, query: { ...route.query, ...change } }
}
function kind(path: string): 'file' | 'image' | 'audio' | 'video' {
  return /\.(png|jpe?g|webp|gif)$/i.test(path) ? 'image' : /\.(mp3|wav|flac|ogg|m4a)$/i.test(path) ? 'audio' : /\.(mp4|webm)$/i.test(path) ? 'video' : 'file'
}
async function openWorld() {
  if (!reference.value) return
  error.value = ''
  try { const target = worldTarget(reference.value.asset_id, reference.value.asset_version_id); await appSDK.capabilities.call('navigation.openApp', { appId: target.appId, path: target.path }) }
  catch { if (alive) error.value = '无法打开固定资产，请确认数字世界已安装且当前身份有权访问。' }
}
watch(() => [props.reader, props.tab], () => { generation++; error.value = '' }, { immediate: true })
const stop = appSDK.lifecycle.subscribe(event => {
  if (event === 'hidden') { hidden = true; generation++; fileGeneration++; fileBusy.value = false }
  if (event === 'active') { hidden = false; activeEpoch.value++ }
  if (event === 'dispose') { alive = false; generation++; fileGeneration++; fileInfo.value = undefined }
})
const isImeComposing = ref(false)
function onFindKeydown(e: KeyboardEvent) { if (e.isComposing || e.keyCode === 229) return }
function onFindInput(e: Event, router: { replace: (to: ReturnType<typeof link>) => unknown }) {
  if (isImeComposing.value) return
  router.replace(link({ shown: undefined, find: (e.target as HTMLInputElement).value || undefined }))
}
function onFindCompositionEnd(e: CompositionEvent, router: { replace: (to: ReturnType<typeof link>) => unknown }) {
  isImeComposing.value = false
  router.replace(link({ shown: undefined, find: (e.target as HTMLInputElement).value || undefined }))
}
onBeforeUnmount(() => { alive = false; generation++; fileGeneration++; stop() })
</script>

<template>
  <div class="shared-page">
    <p v-if="error" class="empty error" role="alert">{{ error }}</p>
    <template v-if="tab === 'files'">
      <UnassignedSources v-if="!q('file')" :reader="reader" :to="link({tab:'references'})"/>
      <template v-if="q('file')"><section v-if="file" class="panel"><h2>{{ fileLabel || file.path }}</h2><MaterialSource :refs="reader.project?.manifest.asset_refs" :target="'file/'+file.file_id" /><p class="muted">{{ purpose(file) }}<template v-if="fileLabel && file.role!=='deliverable'"> · {{ file.path.split('/').pop() }}</template></p><p v-if="fileBusy" class="muted" role="status">正在读取文件信息…</p><dl v-if="fileInfo"><dt>格式</dt><dd>{{ fileInfo.mime }}</dd><dt>大小</dt><dd class="tabular-nums">{{ fileInfo.size.toLocaleString('zh-CN') }} 字节</dd></dl><details v-if="fileInfo"><summary>技术信息</summary><dl><template v-if="fileLabel"><dt>原始路径</dt><dd>{{ file.path }}</dd></template><dt>内容版本</dt><dd>{{ file.content_ref.version_id }}</dd><dt>SHA-256</dt><dd>{{ fileInfo.sha256 }}</dd></dl></details><DramaDocument v-if="fileType(file.path) === 'document'" :reader="reader" :file-id="file.file_id" :title="fileLabel || file.path" initially-expanded external-download /><ProjectMedia v-else :reader="reader" :file-id="file.file_id" :kind="kind(file.path)" :label="kind(file.path) === 'file' ? '原件' : (fileLabel || file.path)" /><ProjectMedia v-if="kind(file.path) !== 'file' || fileType(file.path) === 'document'" :reader="reader" :file-id="file.file_id" kind="file" label="原件" /></section><p v-else class="empty">文件不在当前项目修订中。</p></template>
      <template v-else><header><h2>文件</h2><input type="search" :value="q('find')" placeholder="搜索文件名、路径或用途" aria-label="搜索文件名、路径或用途" @compositionstart="isImeComposing = true" @compositionend="onFindCompositionEnd($event, $router)" @keydown="onFindKeydown" @input="onFindInput($event, $router)"><select aria-label="按文件扩展类型筛选" :value="q('fileType')" @change="$router.replace(link({ shown: undefined, fileType: ($event.target as HTMLSelectElement).value || undefined }))"><option value="">全部类型</option><option value="document">文档</option><option value="image">图片</option><option value="audio">音频</option><option value="video">视频</option><option value="file">其他文件</option></select>
        <span class="muted" role="status">已显示 {{ visibleFiles.length }} / {{ files.length }} 份</span>
      </header>
      <div class="rows file-list">
        <RouterLink v-for="f in visibleFiles" :key="f.file_id" class="asset-card" :to="link({ file: f.file_id })">
          <span>{{ purpose(f) }}</span>
          <div v-if="labels.has(f.file_id)"><strong>{{ labels.get(f.file_id)?.title }}</strong><small v-if="f.role!=='deliverable'">{{ f.path.split('/').pop() }}</small></div>
          <div v-else><strong>{{ f.path.split('/').pop() }}</strong><small v-if="f.path.includes('/')">{{ f.path }}</small></div>
        </RouterLink>
      </div>
      <button v-if="visibleFiles.length < files.length" type="button" class="btn more-files"
        @click="$router.replace(link({ shown: String(visibleFiles.length + 60) }))">显示更多文件</button>
      <p v-if="!files.length" class="empty">暂无匹配文件。</p></template>
    </template>
    <template v-else-if="tab === 'runs'">
      <ProjectRuns :invalid="!!route.query.run && !run" :project="project" :drama="reader.content?.ai_short_drama"
        :take="run && q('version') ? take || null : undefined" :selected="run" :to="r=>link({run:r.service_id+':'+r.run_id,version:undefined})" />
      <p v-if="!q('run') && !runs.length" class="empty">暂无关联制作任务。</p>
    </template>
    <template v-else-if="tab === 'references'">
      <ProjectSourceDetail v-if="source" :reader="reader" :source="source" />
      <template v-else-if="q('reference') && reference"><section class="panel"><h2>数字世界 · {{ reference.purpose }}</h2>
        <form v-if="project.can_write && unassigned.includes(reference) && choices.length" @submit.prevent="assign">
          <label>用于 <select v-model="selected" :disabled="assigning"><option value="">选择具体物料</option>
            <option v-for="item in choices" :key="item.key" :value="item.key">{{ item.label }}</option></select></label>
          <button type="submit" class="btn" :disabled="!selected||assigning">{{assigning?'正在保存…':'确认归属'}}</button>
        </form>
        <p v-if="!referenceMaterials.length && !referenceContinuity.length && !reference.target" class="muted">未登记业务对象与此资产版本的对应关系。</p>
        <ul v-if="referenceUsages.length"><li v-for="u in referenceUsages" :key="u.key">{{ u.description || '关联镜头' }}</li></ul>
        <button class="btn" @click="openWorld">打开来源详情</button><h3>许可与适配</h3><p class="muted">本项目引用未保存源包预览、许可范围与期限。请在来源固定版本详情核对实际读取权限、源文件及使用限制。</p></section><section v-if="referenceMaterials.length||referenceContinuity.length" class="panel"><h2>本项目使用位置</h2><div class="rows"><RouterLink v-for="g in referenceMaterials" :key="g.key" class="asset-card" :to="link({ reference: undefined, tab: g.kind, material: g.key })"><strong>{{ g.name }}</strong><small>{{ g.description || '查看本项目关联资料' }}</small></RouterLink><RouterLink v-for="c in referenceContinuity" :key="c.key" class="asset-card" :to="link({ reference: undefined, tab: 'continuity', continuity: c.key })"><strong>{{ c.name }}</strong><small>{{ c.description || '查看连续性记录' }}</small></RouterLink></div></section></template><p v-else-if="q('reference')" class="empty">资产引用不在当前修订中。</p>
      <template v-else-if="q('candidate')"><ProjectCandidateDetail v-if="candidate" :reader="reader" :candidate="candidate" /><p v-else class="empty">当前修订没有此入库候选。</p></template>
      <template v-else><h3 v-if="sources.length">直接项目来源</h3><div class="rows"><RouterLink v-for="s in sources" :key="s.key" class="asset-card" :to="link({ reference: s.key })"><strong>{{ s.name }} · {{ s.purpose }}</strong><small class="tabular-nums">{{ s.category === 'music' ? '音乐' : '角色' }}项目 · 固定版本</small></RouterLink></div><h2 v-if="unassigned.length">待归属参考</h2><div class="rows"><RouterLink v-for="r in unassigned" :key="`${r.asset_id}:${r.asset_version_id}:${r.purpose}`" class="asset-card" :to="link({ reference: `${r.asset_id}:${r.asset_version_id}:${r.purpose}` })"><strong>{{ r.purpose }}</strong><small class="tabular-nums">数字世界 · 查看固定版本</small></RouterLink></div><h2 v-if="candidates.length">入库候选</h2><div class="rows"><RouterLink v-for="c in candidates" :key="c.key" class="asset-card" :to="link({ candidate: c.key })"><strong>{{ c.name }}</strong><small>{{ c.description || '查看入库依据与状态' }}</small></RouterLink></div><p v-if="!candidates.length&&!unassigned.length&&!sources.length" class="empty">没有待归属的参考资料。</p></template>
    </template>
  </div>
</template>

<style scoped>
.shared-page {
  --vf-hairline-outer: rgba(21, 35, 30, 0.11);
  --vf-hairline-inner: rgba(255, 255, 255, 0.78);
  --vf-ease-spring: cubic-bezier(0.22, 1, 0.36, 1);
  --vf-ease-out: cubic-bezier(0.16, 1, 0.3, 1);
  --vf-shadow-card: 0 0 0 0.5px var(--vf-hairline-outer), inset 0 0.5px 0 var(--vf-hairline-inner), 0 2px 6px rgba(21, 35, 30, 0.04), 0 10px 24px -8px rgba(21, 35, 30, 0.06);
  --vf-shadow-card-hover: 0 0 0 0.5px rgba(8, 126, 96, 0.34), inset 0 0.5px 0 rgba(255, 255, 255, 0.92), 0 6px 16px -4px rgba(21, 35, 30, 0.08), 0 16px 32px -10px rgba(8, 126, 96, 0.1);
  --vf-shimmer: linear-gradient(105deg, rgba(21, 35, 30, 0.04) 20%, rgba(8, 126, 96, 0.12) 48%, rgba(21, 35, 30, 0.04) 76%);
  display:grid; gap:20px; min-width:0; overflow-wrap:anywhere; font-variant-numeric: tabular-nums;
}
header { display:flex; align-items:center; gap:20px; flex-wrap:wrap; }
h2 { font-size:18px; margin:0 0 12px; }
.panel, .project-card, .revision-item, .asset-card {
  border:0.5px solid var(--vf-hairline-outer, var(--line));
  border-radius:12px;
  background:var(--shell-panel);
  box-shadow:var(--vf-shadow-card);
  min-width:0;
  transition:transform 220ms var(--vf-ease-spring), box-shadow 220ms var(--vf-ease-out), border-color 160ms var(--vf-ease-out);
}
.panel { padding:24px; }
.muted,small,dt { color:var(--muted); }
.tabular-nums { font-variant-numeric: tabular-nums; }
input,select { padding:10px 14px; border:0.5px solid var(--vf-hairline-outer, var(--line)); border-radius:8px; background:var(--panel); color:var(--ink); max-width:100%; }
.rows { display:grid; gap:10px; }
.rows a { display:grid; padding:16px 20px; gap:6px; border:0.5px solid var(--vf-hairline-outer, var(--line)); border-radius:10px; background:var(--shell-panel); box-shadow:var(--vf-shadow-card); transition:transform 220ms var(--vf-ease-spring), box-shadow 220ms var(--vf-ease-out), border-color 160ms var(--vf-ease-out); }
.rows a:hover, .revision-item:hover, .asset-card:hover { border-color:var(--accent); box-shadow:var(--vf-shadow-card-hover); transform:translateY(-1.5px); }
.mcp-status-strip { display:flex; align-items:center; justify-content:space-between; gap:12px; flex-wrap:wrap; padding:10px 14px; border:0.5px solid var(--vf-hairline-outer, var(--line)); border-radius:10px; background:var(--subtle); box-shadow:var(--vf-shadow-card); font-size:12px; }
.mcp-pill { display:inline-flex; align-items:center; padding:2px 8px; border-radius:99px; border:0.5px solid var(--accent); color:var(--accent); font-size:11px; font-weight:600; }
.empty { padding:24px; border:1px dashed var(--line); border-radius:10px; color:var(--muted); }
.error { color:var(--danger); }
dl { display:grid; grid-template-columns:80px minmax(0,1fr); gap:12px; margin:20px 0; }
.file-list { gap: 6px }
.rows.file-list a { grid-template-columns: 6em minmax(0,1fr); align-items: center; padding: 12px 16px; gap: 14px }
.file-list span { font-size: 13px; color: var(--muted) }
.file-list small { display:block; margin-top:4px; line-height:1.5 }
.file-list strong { font-size:14px; line-height:1.5 }
.more-files { justify-self:center }
.panel summary { cursor:pointer; color:var(--muted); font-size:13px }
</style>
