<script setup lang="ts">
import { updateObjectText, type ObjectText } from '../platform/object-text'
import { literalProposal } from '../platform/drama-rewrite'
import { textComparison } from '../platform/drama-edit'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { ProjectReader, type ProjectItem } from '../platform/project-reader'
import { collectProjects, isCategory } from '../platform/project-management'
import { callTool } from '../platform/mcp'
import { accessStatus } from '../platform/client'
import { contentChanges, createProjectEditor, verifyEditReadback, type EditChanges, type EditState } from '../platform/project-edit'
import { useHost } from '../platform/host'
import ProjectMedia from './ProjectMedia.vue'
import ProjectCoverCrop from './ProjectCoverCrop.vue'
import { dramaPoster } from '../platform/drama-card'
import { coverFile, coverMetadata, defaultCoverPosition } from '../platform/cover-position'
import CreateProjectPage from '../pages/CreateProjectPage.vue'
import { createProjectCreator, type CreateResult } from '../platform/project-create'
import { fixedMusicSource, scoreSongs, type ScoreSong } from '../platform/project-source'
import { ALBUM_ITEM_LIMIT } from '../platform/character-cards'

const props = defineProps<{ reader: ProjectReader; mode: 'rename' | 'cover' | 'extension' | 'cast' | 'remove-cast' | 'music-source' | 'object-text'; textTarget?:ObjectText; itemKey?: string }>()
const emit = defineEmits<{ close: []; saved: [revision: string] }>()
const { appSDK, dashboardHost } = useHost()
const baseReader = shallowRef(props.reader)
const project = computed(() => baseReader.value.project!)
const dialog = ref<HTMLDialogElement>(), name = ref(props.mode === 'rename' ? project.value.manifest.name : '')
const image = ref(props.mode === 'cover' ? coverFile(props.reader.content) || '' : '')
const position = ref(props.reader.content?.cover_position || defaultCoverPosition())
const fill=ref(!!image.value && !!props.reader.content?.cover_position)
const automatic=ref(!props.reader.content?.cover_file_id && !props.reader.content?.cover_placeholder)
const automaticCover = computed(() => {
  const content = baseReader.value.content
  if (props.mode !== 'cover' || !content) return null
  return dramaPoster({...content, cover_file_id:null, cover_placeholder:false}, project.value.manifest.files).file
})
const previewCover = computed(() => automatic.value ? automaticCover.value : image.value)
watch(image, () => { position.value = defaultCoverPosition();fill.value=false })
const coverNames=computed(()=>{
 const names=new Map<string,string>()
 const content=baseReader.value.content
 for(const w of content?.image?.works||[])for(const v of w.versions)for(const r of v.file_refs)
   if(r.purpose==='output')names.set(r.file_id,w.title+' · '+v.label)
 for(const item of [...(content?.music?.songs||[]),...(content?.video?.storyboards||[])])
   if(item.image_file_id)names.set(item.image_file_id,item.title)
 for(const shot of content?.creative_video?.shots||[])if(shot.storyboard_file_id)names.set(shot.storyboard_file_id,shot.key+' · 分镜')
 for(const asset of content?.ai_short_drama?.globals||[])for(const v of asset.versions)
   for(const r of v.file_refs)names.set(r.file_id,asset.name+' · '+v.label)
 const shots=content?.ai_short_drama?.episodes.flatMap(ep=>ep.scenes.flatMap(scene=>scene.shots)) || []
 for(const shot of shots) {
  if(shot.image_file_id && !names.has(shot.image_file_id)) names.set(shot.image_file_id,shot.title)
 }
 for(const shot of shots) for(const version of shot.versions) for(const file of version.file_refs) {
  if(!names.has(file.file_id)) names.set(file.file_id,version.label.startsWith(shot.title) ? version.label : shot.title+' · '+version.label)
 }
 return names
})
const description = ref(''), prompt = ref(''), role = ref<'lead' | 'support'>('lead'), source = ref('')
const sources = ref<ProjectItem[]>([]), error = ref(''), busy = ref(false), hidden = ref(false), state = ref<EditState>('unknown'), pending = ref(false)
const songs = ref<ScoreSong[]>([]), song = ref(''), sourceRevision = ref('')
const selectedSong = computed(() => songs.value.find(row => row.key === song.value))
const songLabels = computed(() => {
  const counts = new Map<string, number>()
  for (const item of songs.value) counts.set(item.title, (counts.get(item.title) || 0) + 1)
  return songs.value.map((item, i) => counts.get(item.title) === 1 ? item.title
    : item.title + ' · ' + (item.object === 'main' ? '主曲' : '曲目 ' + (i + 1)))
})
const denied = ref(false)
let musicGeneration = 0
const musicReader = shallowRef<ProjectReader>()
function clearMusic() {
  musicGeneration++
  musicReader.value?.dispose()
  musicReader.value = undefined
  songs.value = []
}
function denyMusic() {
  clearMusic()
  song.value = ''; sourceRevision.value = ''
  error.value = '当前账号无法读取这版音频，请重新选择来源。'
}
async function loadMusicSongs() {
  clearMusic()
  const token = musicGeneration
  const previousSong = song.value, previousRevision = sourceRevision.value
  song.value = ''; sourceRevision.value = ''
  if (props.mode !== 'music-source' || !source.value || hidden.value || !alive || denied.value || pending.value) return
  const chosen = sources.value.find(p => p.project_id === source.value)
  if (!chosen) return
  const next = new ProjectReader(chosen.project_id, chosen.head_revision_id)
  musicReader.value = next; busy.value = true; error.value = ''
  try {
    await next.load()
    if (!alive || hidden.value || token !== musicGeneration) return
    if (next.project?.manifest.category !== 'music') throw Error('来源不是音乐项目。')
    songs.value = scoreSongs(next.project, next.content); sourceRevision.value = next.project.revision_id
    if (previousRevision === sourceRevision.value && songs.value.some(s => s.key === previousSong)) song.value = previousSong
  } catch (cause) { if (alive && token === musicGeneration) error.value = cause instanceof Error ? cause.message : '无法读取来源歌曲。' }
  finally {
    if (!alive || token !== musicGeneration || !sourceRevision.value) next.dispose()
    if (alive && token === musicGeneration) busy.value = false
  }
}
watch(source, () => { void loadMusicSongs() })
const sourceCreating = ref(false), childBusy = ref(false)
function hasPendingCastSource() {
  try {
    const creator = createProjectCreator(appSDK, window.localStorage)
    try { return creator.pending()?.request.category === 'character' }
    finally { creator.dispose() }
  } catch { return false }
}
const resumeSource = ref(props.mode === 'cast' && hasPendingCastSource())
const instruction=ref(''), direct=ref(false), proposal=ref('')
const comparison=computed(()=>textComparison(props.textTarget?.before||'',proposal.value))
function preview(){
  error.value=''
  try{
    const original=props.textTarget!.before
    const next=direct.value?instruction.value:literalProposal(original,instruction.value)
    if(!next?.trim())throw Error('自由改写尚未连接服务，内容仅留在本页。可直接编辑，或输入“改为：新文字”。')
    if(next===original)throw Error('内容没有变化。')
    proposal.value=next
  }catch(e){error.value=(e as Error).message}
}
const title = { 'object-text':'MCP 对话 · '+props.textTarget?.title, rename: '重命名项目', cover: '修改封面', extension: '新建写真集', cast: '引用角色', 'remove-cast': '移出片中角色', 'music-source': '关联配乐来源' }[props.mode]
const images = computed(() => {
  const files=project.value.manifest.files.filter(f => !f.path.startsWith("workbench/mask/") && /\.(png|jpe?g|webp|gif)$/i.test(f.path))
  const current=baseReader.value.content?.cover_file_id
  if (props.mode !== 'cover') return files
  const rank = (id:string) => id === current ? 0 : id === automaticCover.value ? 1 : coverNames.value.has(id) ? 2 : 3
  return files.sort((a,b)=>rank(a.file_id)-rank(b.file_id))
})
let alive = true, editor: ReturnType<typeof createProjectEditor> | undefined
const previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : undefined
try { editor = createProjectEditor(appSDK, window.localStorage, project.value.project_id); pending.value = !!editor.pending() } catch (cause) { error.value = String(cause instanceof Error ? cause.message : cause) }
async function readContent(): Promise<Record<string, any>> {
  const doc = project.value.manifest.domain_documents.find(d => d.document_type === 'project-content')
  if (doc) return JSON.parse((await baseReader.value.document(doc.file_id)).text) as Record<string, any>
  if (!isCategory(project.value.manifest.category)) throw new Error('当前项目类型不支持业务编辑。')
  return { schema_version: 1, kind: 'project-content', category: project.value.manifest.category, [project.value.manifest.category]: project.value.manifest.category === 'ai_short_drama' ? { episodes: [] } : {} }
}
async function changes(): Promise<EditChanges> {
  if (props.mode === 'rename') return { set_metadata: { name: name.value.trim() } }
  if (props.mode === 'music-source') {
    const material = baseReader.value.content?.ai_short_drama?.globals.find(g => g.key === props.itemKey && g.kind === 'music')
    if (!material || !source.value || !sourceRevision.value || !song.value) throw Error('请选择当前配乐的来源音乐项目和歌曲。')
    const token = musicGeneration
    const selected = song.value
    const fixed = new ProjectReader(source.value, sourceRevision.value)
    try {
      await fixed.load()
      if (!alive || hidden.value || token !== musicGeneration || material.key !== props.itemKey || selected !== song.value)
        throw Error('配乐来源已变化，请重新核对。')
      return { set_score_source: { key: material.key, ...fixedMusicSource(fixed.project!, fixed.content, selected) } }
    } finally { fixed.dispose() }
  }
  const content = await readContent()
  if(props.mode==='object-text')updateObjectText(content,props.textTarget!,proposal.value)
  if (props.mode === 'cover') Object.assign(content, automatic.value ? {cover_file_id:null,cover_position:null,cover_placeholder:false} : coverMetadata(image.value, fill.value?position.value:null))
  if (props.mode === 'extension') {
    const body = content.character
    body.extensions ||= []
    body.extensions.push({ key: 'extension_' + crypto.randomUUID().replaceAll('-', ''), title: name.value.trim(), overview: description.value || null, prompt: prompt.value || null, image_file_id: image.value || null, fields: [], reference_file_ids: [], result_file_ids: image.value ? [image.value] : [], file_ids: [], lyrics: null, duration_seconds: null })
  }
  if (props.mode === 'cast') {
    const selected = sources.value.find(p => p.project_id === source.value)
    if (!selected) throw new Error('请选择来源角色项目。')
    // Reauthorize and pin the actual source head just before constructing the edit.
    const sourceReader = new ProjectReader(selected.project_id)
    try {
      await sourceReader.load()
      if (sourceReader.project?.manifest.category !== 'character') throw new Error('来源不是角色项目。')
      const body = content.video
      body.cast ||= []
      body.cast.push({ key: 'cast_' + crypto.randomUUID().replaceAll('-', ''), name: name.value.trim() || sourceReader.project.manifest.name, role: role.value, portrait_file_id: image.value || null, project_id: selected.project_id, revision_id: sourceReader.project.revision_id })
    } finally { sourceReader.dispose() }
  }
  if (props.mode === 'remove-cast') {
    if (!content.video?.cast?.some((c: { key: string }) => c.key === props.itemKey)) throw new Error('当前修订没有此片中角色。')
    content.video.cast = content.video.cast.filter((c: { key: string }) => c.key !== props.itemKey)
  }
  return contentChanges(project.value, JSON.stringify(content))
}
function sync() { if (editor && alive) { pending.value = !!editor.pending(); state.value = editor.state() } }
const pendingElsewhere = computed(() => {
  if (!pending.value) return false
  const record = editor?.pending()?.request.changes
  const link = record?.set_score_source
  if (link) return props.mode !== 'music-source' || props.itemKey !== link.key
  return props.mode === 'music-source' && !record?.upsert_files
})
const previousRevision = computed(() => {
  const record = pending.value && editor?.pending()?.request
  return !!record && !!(record.changes.set_score_source || record.changes.set_shot_frame || record.changes.replace_shot) && record.expected_revision_id !== project.value.revision_id
})
async function save(status = false) {
  if (!editor || !alive || busy.value || hidden.value || denied.value || pendingElsewhere.value) return
  busy.value = true; error.value = ''; dashboardHost.setDirty(true)
  try {
    if (!editor.pending()) {
      if (project.value.can_write !== true || project.value.revision_id !== project.value.head_revision_id) throw new Error('请在有编辑权限的最新项目修订中修改。')
      await editor.begin(project.value.revision_id, await changes())
    }
    sync()
    const result = await (status || previousRevision.value ? editor.status(previousRevision.value) : editor.submit())
    sync()
    if (result.state === 'committed' && result.revision) {
      const verify = new ProjectReader(project.value.project_id, result.revision)
      try {
        await verify.load()
        await verifyEditReadback(editor.pending()!.request, verify.project!, id => verify.document(id))
      } finally { verify.dispose() }
      await editor.clearTerminal()
      if (alive) { dashboardHost.setDirty(false); emit('saved', result.revision) }
    }
  } catch (cause) {
    if (!alive) return
    if (accessStatus(cause) || cause instanceof Error && cause.name === 'ProjectAccessChanged') {
      instruction.value='';proposal.value=''
      denied.value = true
      error.value = '当前访问权限已变化，请重新打开项目核对。'
    } else if (previousRevision.value && cause instanceof Error && cause.name === 'EditNotReceived') {
      error.value = '原配乐来源未保存，请读取最新修订。'
    } else error.value = cause instanceof Error ? cause.message : '暂未确认保存结果，原请求已保留。'
  }
  finally { if (alive) { sync(); busy.value = false; dashboardHost.setDirty(false) } }
}
async function refreshAfterConflict() {
  if (!editor || busy.value) return
  try { const latest = new ProjectReader(project.value.project_id); await latest.load(); if (!latest.project?.can_write) { latest.dispose(); throw new Error('当前身份没有编辑权限。') }; await editor.clearTerminal(); if (baseReader.value !== props.reader) baseReader.value.dispose(); baseReader.value = latest; sync(); error.value = '已读取最新修订，输入已保留。请核对后再次保存。' }
  catch (cause) { error.value = cause instanceof Error ? cause.message : '无法读取最新修订。' }
}
async function sourceCreated(result: CreateResult) {
  const created = new ProjectReader(result.project_id, result.revision_id)
  try {
    await created.load()
    if (!alive || hidden.value) return
    const p = created.project!
    if (p.manifest.category !== 'character') throw new Error('已创建项目属于其他类型，请选择角色项目。')
    sources.value = [{ project_id: p.project_id, head_revision_id: p.revision_id, category: p.manifest.category, name: p.manifest.name }, ...sources.value.filter(s => s.project_id !== p.project_id)]
    source.value = p.project_id; sourceCreating.value = false; resumeSource.value = false
  } catch (cause) { if (alive) error.value = cause instanceof Error ? cause.message : '无法读取新角色。' }
  finally { created.dispose() }
}
function close() { if (!busy.value && !childBusy.value) emit('close') }
onMounted(async () => {
  await nextTick(); dialog.value?.showModal()
  if ((props.mode === 'cast' || props.mode === 'music-source') && !pendingElsewhere.value) {
    busy.value = true
    try { const list = await collectProjects(props.mode === 'music-source' ? 'music' : 'character', args => callTool('project.list', args), () => alive && !hidden.value); if (alive) sources.value = list }
    catch (cause) { if (alive) error.value = cause instanceof Error ? cause.message : '无法读取来源项目。' }
    finally { if (alive) busy.value = false }
  }
})
const stop = appSDK.lifecycle.subscribe(event => {
  hidden.value = event === 'hidden'
  if (event === 'hidden' || event === 'dispose') clearMusic()
  if (event === 'active' && props.mode === 'music-source') void loadMusicSongs()
  if (event === 'dispose') { alive = false; editor?.dispose() }
})
onBeforeUnmount(() => { alive = false; clearMusic(); editor?.dispose(); if (baseReader.value !== props.reader) baseReader.value.dispose(); stop(); dialog.value?.close(); dashboardHost.setDirty(false); previousFocus?.focus() })
</script>

<template>
  <dialog ref="dialog" class="edit-dialog" aria-labelledby="edit-title" @cancel.prevent="close">
    <header><h2 id="edit-title">{{ title }}</h2><button class="btn" :disabled="busy || childBusy" @click="close">关闭</button></header>
    <p v-if="error" class="error" role="alert">{{ error }}</p>
    <p v-if="busy" role="status">正在确认结果…</p>
    <p v-if="pendingElsewhere" role="status">请回到原对象核对上次保存。</p>
    <p v-else-if="denied" role="status">本次操作已停止。</p>
    <template v-else-if="pending"><p v-if="editor?.pending()?.request.changes.set_metadata">原名称输入：{{ editor?.pending()?.request.changes.set_metadata?.name }}</p><details v-if="editor?.pending()?.request.changes.upsert_files"><summary>查看原保存内容</summary><pre>{{ editor?.pending()?.request.changes.upsert_files?.[0].text }}</pre></details><p>原保存{{ ({ unknown: '结果待确认', preparing: '正在准备', committed: '已完成，等待回读', conflict: '发生冲突', failed: '已被拒绝' })[state] }}。恢复将使用已保留的原请求。</p><div class="actions"><button class="btn" :disabled="busy || hidden" @click="save(true)">查询结果</button><button v-if="!previousRevision && (state === 'unknown' || state === 'preparing' || state === 'committed')" class="btn primary" :disabled="busy || hidden" @click="save()">恢复原保存</button><button v-if="state === 'conflict' || state === 'failed'" class="btn" :disabled="busy || hidden" @click="refreshAfterConflict">保留原记录并读取最新修订</button></div></template>
    <section v-else-if="sourceCreating"><CreateProjectPage modal initial-category="character" return-to-caller @created="sourceCreated" @busy="childBusy = $event" /><button class="btn" :disabled="childBusy" @click="sourceCreating = false">返回引用角色</button></section>
    <form v-else-if="mode==='object-text' && textTarget" @submit.prevent="proposal ? save() : preview()">
      <template v-if="!proposal">
        <p class="muted">只修改「{{ textTarget.title }}」</p>
        <button type="button" class="btn" @click="direct=!direct;instruction=direct?textTarget.before:'';error=''">{{direct?'改用文字指令':'直接编辑'}}</button>
        <label>{{direct?'新内容':'修改要求'}}<textarea v-model="instruction" rows="5" :placeholder="direct?'':'把「原文」改为「新内容」'" required /></label>
      </template>
      <template v-else><label>原文</label><p class="prose">{{comparison.before}}</p><label>修改后</label><p class="prose">{{comparison.after}}</p></template>
      <div class="actions">
        <button class="btn" type="button" :disabled="busy" @click="proposal?proposal='':close()">{{proposal?'继续修改':'取消'}}</button>
        <button class="btn primary" type="submit" :disabled="busy||hidden||!editor">{{proposal?'采用并保存':'预览修改'}}</button>
      </div>
    </form>
    <form v-else @submit.prevent="save()">
      <template v-if="mode === 'music-source'">
        <label>来源音乐项目
          <select v-model="source" required :disabled="busy || hidden">
            <option value="" disabled>选择音乐项目</option>
            <option v-for="p in sources" :key="p.project_id" :value="p.project_id">{{ p.name }}</option>
          </select>
        </label>
        <label>歌曲
          <select v-model="song" required :disabled="busy || hidden || !songs.length">
            <option value="" disabled>选择歌曲</option>
            <option v-for="(item, i) in songs" :key="item.key" :value="item.key">{{ songLabels[i] }}</option>
          </select>
        </label>
        <ProjectMedia v-if="selectedSong?.file && musicReader && !hidden" :key="song" :reader="musicReader"
          :file-id="selectedSong.file" kind="audio" :label="selectedSong.title" @denied="denyMusic" />
        <p v-if="sourceRevision && !songs.length" class="muted">此版本没有已登记的歌曲或已选用的音频。</p>
        <p v-else class="muted">只关联当前版本，原曲更新后本剧仍保留这一版。使用许可需另行核对。</p>
      </template>
      <label v-if="mode === 'rename' || mode === 'extension' || mode === 'cast'">{{ mode === 'cast' ? '本片角色名称（可选）' : '名称' }}<input v-model="name" :required="mode !== 'cast'" maxlength="256" :disabled="busy || hidden" autofocus></label>
      <p v-if="mode === 'extension'" class="muted" data-testid="album-limit-hint">单本写真集最多 {{ ALBUM_ITEM_LIMIT }} 张结果图，超过时服务端拒绝保存；通用参考图上限不变。</p>
      <template v-if="mode === 'extension'"><label>概述<textarea v-model="description" rows="3" :disabled="busy || hidden" /></label><label>提示词<textarea v-model="prompt" rows="3" :disabled="busy || hidden" /></label></template>
      <template v-if="mode === 'cast'"><label>来源角色<select v-model="source" required :disabled="busy || hidden"><option value="" disabled>选择角色项目</option><option v-for="p in sources" :key="p.project_id" :value="p.project_id">{{ p.name }}</option></select></label><label>本片身份<select v-model="role" :disabled="busy || hidden"><option value="lead">主角</option><option value="support">配角</option></select></label><button v-if="resumeSource" type="button" class="btn source-create" :disabled="busy || hidden" @click="sourceCreating = hasPendingCastSource()">恢复原角色关联</button></template>
      <template v-if="mode==='cover'">
        <div class="actions">
          <button type="button" class="btn" :aria-pressed="automatic" :disabled="busy || hidden" @click="automatic=true;image=''">自动</button>
          <button type="button" class="btn" :aria-pressed="!automatic && !image" :disabled="busy || hidden" @click="automatic=false;image=''">不设置封面</button>
          <button v-if="!automatic && image" class="btn" type="button" :disabled="busy || hidden" @click="fill=!fill">{{fill?'显示完整':'铺满'}}</button>
        </div>
        <ProjectCoverCrop v-if="previewCover" v-model:position="position" :fill="!automatic && fill" :reader="baseReader" :file-id="previewCover" :disabled="busy || hidden" />
        <p v-else-if="automatic" class="muted">暂无自动封面，可在下方选图。</p>
        <div class="cover-choices">
          <button type="button" v-for="(f,i) in images" :key="f.file_id" :disabled="busy || hidden" :aria-pressed="!automatic && image===f.file_id" @click="automatic=false;image=f.file_id">
            <ProjectMedia inert :reader="baseReader" :file-id="f.file_id" thumbnail contain cover-preview kind="image" label="封面候选"/>
            {{coverNames.get(f.file_id)||'图片 '+(i+1)}}
          </button>
        </div>
        <p v-if="!images.length" class="muted">当前项目没有可选图片。</p>
      </template>
      <template v-if="mode === 'extension' || mode === 'cast'"><label>使用当前项目已有图片（可选）<select v-model="image" :disabled="busy || hidden"><option value="">暂不选择</option><option v-for="f in images" :key="f.file_id" :value="f.file_id">{{ f.path }}</option></select></label><ProjectMedia v-if="image" :reader="baseReader" :file-id="image" kind="image" label="所选图片" /><p v-else-if="!images.length" class="muted">当前项目没有可选图片。</p></template>
      <p v-if="mode === 'remove-cast'">移出当前片中的角色引用，来源角色项目保留。</p>
      <div class="actions"><button type="button" class="btn" :disabled="busy" @click="close">取消</button><button type="submit" class="btn primary" :disabled="busy || hidden || !editor || (mode === 'music-source' && !selectedSong)">保存</button></div>
    </form>
  </dialog>
</template>

<style scoped>
.edit-dialog { position:fixed; inset:5vh 0 auto; width:min(620px,calc(100vw - 32px)); max-height:90vh; margin:auto; padding:24px; border:1px solid var(--line); border-radius:14px; background:var(--panel); color:var(--ink); overflow:auto; }.edit-dialog::backdrop { background:var(--aside); opacity:.85; }header { display:flex; align-items:center; justify-content:space-between; gap:16px; margin-bottom:20px; }h2 { font-size:20px; }form,label { display:grid; gap:12px; }form { gap:18px; }input,select,textarea { padding:10px 12px; border:1px solid var(--line); border-radius:8px; background:var(--subtle); color:var(--ink); width:100%; }textarea { resize:vertical; }.actions { display:flex; gap:12px; justify-content:flex-end; flex-wrap:wrap; margin-top:20px; }.error { color:var(--danger); margin-bottom:16px; }.muted { color:var(--muted); }.source-create { color:var(--accent); }.edit-dialog > form > .project-media :deep(.image-open img) { max-height:240px; width:auto; object-fit:contain; }
form, label, select { min-width: 0; }
.edit-dialog :deep(.audio .media-state) { min-height: 0; padding: 0; justify-content: flex-start; }
.cover-choices {display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:8px;max-height:280px;overflow:auto}
.cover-choices button {min-width:0;border:2px solid transparent;background:var(--subtle);color:inherit;cursor:pointer;border-radius:8px;padding:4px;overflow-wrap:anywhere}
.cover-choices :deep(.project-media){pointer-events:none}
.edit-dialog button[aria-pressed=true]{border-color:var(--accent)}
</style>
