<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { commitID } from '../../platform/asset-import'
import { serviceLabel } from '../../platform/production-runs'
import { deliveryFileName, deliveryState } from '../../platform/creative-delivery'
import { shootingList, shotPlanFps, takeTitles } from '../../platform/shot-order'
import { createCreativeSaver } from '../../platform/creative-save'
import type { CreativeVideoContent } from '../../platform/project-content'
import type { ProjectReader } from '../../platform/project-reader'
import { useHost } from '../../platform/host'

const props = defineProps<{ reader: ProjectReader; view: 'story' | 'shots'; currentShot?: string }>()
const emit = defineEmits<{ saved: [revision: string] }>()
const { appSDK } = useHost()
const project = props.reader.project!
const original = shallowRef<Record<string, any>>()
const ready = ref(false), pending = ref(false), busy = ref(false), hidden = ref(false), error = ref('')
let saver: ReturnType<typeof createCreativeSaver> | null = null, alive = true
try { saver = createCreativeSaver(appSDK, project.project_id, window.localStorage); pending.value = !!saver.pending() }
catch (reason) { error.value = reason instanceof Error ? reason.message : '无法读取保存恢复记录。' }

const conceptFile = ref('')
const sequenceKey = ref(''), sequenceLabel = ref(''), storyboardFile = ref('')
// Six seconds fits both fixed-duration and range-based video models.
const plannedFrames = ref(6 * shotPlanFps)
const emptyDraft = () => ({ file: '', run: '' })
const drafts = new Map<string, ReturnType<typeof emptyDraft>>()
const draft = ref(emptyDraft())
watch(() => props.currentShot, (shot, previous) => {
  if (ready.value && !busy.value && !pending.value && saver) error.value = ''
  if (previous) drafts.set(previous, draft.value)
  draft.value = drafts.get(shot || '') || emptyDraft()
})
const takeAssignments = ref<Record<string, string>>({})
const work = computed(() => original.value?.creative_video as CreativeVideoContent | undefined)
const currentTakes = computed(() => work.value?.takes.filter(t => t.shot_key === props.currentShot) || [])
const files = computed(() => project.manifest.files.filter(file => !project.manifest.domain_documents.some(doc => doc.file_id === file.file_id)))
const videoFiles = computed(() => files.value.filter(file => /\.(mp4|mov|webm|mkv)$/i.test(file.path)))
const runs = project.manifest.run_refs || []
const titles = computed(() => original.value && takeTitles(original.value.creative_video))
const shotNumber = computed(() => original.value && shootingList(original.value.creative_video).findIndex(s => s.key === props.currentShot) + 1)
function statusLabel(status: string) {
  if (status === 'selected') return '已选用'
  if (status === 'rejected') return '未采用'
  if (status === 'failed') return '未成功'
  return deliveryState(status)
}
function nextShotKey(shots: { key: string }[]) {
  const used = new Set(shots.map(shot => shot.key))
  let index = shots.length + 1
  while (used.has('SH' + String(index).padStart(3, '0'))) index++
  return 'SH' + String(index).padStart(3, '0')
}

async function load() {
  try {
    const doc = project.manifest.domain_documents.find(item => item.document_type === 'project-content')
    if (!doc) throw new Error('请先在任务书页建立业务文档。')
    const read = await props.reader.document(doc.file_id)
    if (!alive || hidden.value) return
    const value = JSON.parse(read.text)
    if (value.category !== 'creative_video' || !value.creative_video) throw new Error('创意视频业务文档格式不正确。')
    original.value = value; ready.value = true
  } catch (reason) { if (alive && !hidden.value) error.value = reason instanceof Error ? reason.message : '业务文档读取失败。' }
}

async function change(update: (work: Record<string, any>) => void) {
  const writer = saver
  if (!writer || !original.value || busy.value || hidden.value || pending.value) return
  busy.value = true; error.value = ''
  try {
    const document = structuredClone(original.value)
    update(document.creative_video)
    const result = await writer.beginDocument(project, document)
    if (alive) emit('saved', result.revision_id)
  } catch (reason) { if (alive) error.value = reason instanceof Error ? reason.message : '保存结果未确认，请恢复原提交。' }
  finally { if (alive) { try { pending.value = !!writer.pending() } catch { error.value = '无法读取保存恢复记录。' }; busy.value = false } }
}

async function recover() {
  const writer = saver
  if (!writer || busy.value || hidden.value) return
  busy.value = true; error.value = ''
  try { const result = await writer.resume(project); if (alive) emit('saved', result.revision_id) }
  catch (reason) { if (alive) error.value = reason instanceof Error ? reason.message : '恢复结果未确认。' }
  finally { if (alive) { try { pending.value = !!writer.pending() } catch { error.value = '无法读取保存恢复记录。' }; busy.value = false } }
}

function addConcept() {
  void change(work => { work.concepts.push({ key: commitID(), file_id: conceptFile.value || null, status: 'candidate' }) })
}
function selectConcept(key: string) {
  void change(work => {
    for (const concept of work.concepts) if (concept.status === 'selected') concept.status = 'candidate'
    work.concepts.find((item: any) => item.key === key).status = 'selected'
    work.selected_concept_key = key
  })
}
function addShot() {
  if (!Number.isSafeInteger(plannedFrames.value) || plannedFrames.value < 1) {
    error.value = '计划帧数须为正整数。'
    return
  }
  void change(work => {
    const key = nextShotKey(work.shots)
    let target = work.sequences.find((item: any) => item.key === sequenceKey.value)
    if (!target) {
      if (sequenceKey.value) throw Error('段落已变化，请重新选择。')
      target = { key: commitID(), label: sequenceLabel.value.trim() || '段落 ' + (work.sequences.length + 1), shot_keys: [] }
      work.sequences.push(target)
    }
    target.shot_keys.push(key)
    work.shots.push({ key, planned_frames: plannedFrames.value, storyboard_file_id: storyboardFile.value || null, take_keys: [] })
  })
}
function addTake() {
  const shot = props.currentShot
  if (!shot || !work.value?.shots.some(item => item.key === shot)) { error.value = '请重新选择镜头。'; return }
  void change(work => {
    const key = commitID()
    const run = runs.find(item => `${item.service_id}:${item.run_id}` === draft.value.run)
    if ((draft.value.run && !run) || (draft.value.file && !videoFiles.value.some(file => file.file_id === draft.value.file)))
      throw new Error('请核对当前修订中的视频文件和任务。')
    work.takes.push({ key, shot_key: shot, file_id: draft.value.file || null, run_ref: run || null, status: 'candidate' })
    work.shots.find((item: any) => item.key === shot).take_keys.push(key)
  })
}
function selectTake(key: string) {
  const take = currentTakes.value.find(item => item.key === key && item.status === 'candidate')
  if (!take?.file_id) { error.value = '候选尚无固定媒体文件。'; return }
  void change(work => {
    for (const item of work.takes) if (item.shot_key === take.shot_key && item.status === 'selected') item.status = 'rejected'
    work.takes.find((item: any) => item.key === key).status = 'selected'
  })
}
function fillTake(key: string) {
  const fileID = takeAssignments.value[key]
  if (!fileID || !videoFiles.value.some(file => file.file_id === fileID)) { error.value = '请选择当前项目修订中的视频文件。'; return }
  void change(work => {
    const take = work.takes.find((item: any) => item.key === key)
    if (!take || take.shot_key !== props.currentShot || take.file_id || take.status !== 'candidate') throw new Error('此候选已固定媒体或不再允许填入。')
    take.file_id = fileID
  })
}

const stop = appSDK.lifecycle.subscribe(event => {
  if (event === 'hidden') hidden.value = true
  if (event === 'active') { hidden.value = false; if (!ready.value && !error.value) void load() }
  if (event === 'dispose') hidden.value = true
})
void load()
onBeforeUnmount(() => { alive = false; stop() })
</script>

<template>
  <section class="planning-editor">
    <div class="heading"><h2>{{ view === 'story' ? '创意与分镜' : '镜头候选' }}</h2><button v-if="pending" class="btn primary" :disabled="busy || hidden" @click="recover">恢复原提交</button></div>
    <p v-if="error" class="notice error" role="alert">{{ error }}</p>
    <p v-if="busy" class="notice" role="status">正在确认项目修订…</p>
    <p v-if="pending && !busy" class="notice">有一项保存结果待确认，请恢复原提交。</p>
    <p v-if="!ready && !error" role="status">正在读取创意视频内容…</p>
    <template v-if="ready && view === 'story'">
      <div class="editor-block">
        <h3>新增创意方案</h3>
        <div class="fields">
          <label>方案文件<select v-model="conceptFile" :disabled="pending || busy">
            <option value="">暂不关联</option>
            <option v-for="(file, i) in files" :key="file.file_id" :value="file.file_id">{{ deliveryFileName(file, i) }}</option>
          </select></label>
        </div>
        <button class="btn" :disabled="pending || busy" @click="addConcept">添加方案</button>
      </div>
      <div v-if="work?.concepts.length" class="editor-block">
        <h3>方案选用</h3>
        <div v-for="(concept, i) in work.concepts" :key="concept.key" class="line">
          <span>方案 {{ i + 1 }} · {{ statusLabel(concept.status) }}</span>
          <button v-if="concept.status !== 'selected'" class="btn" :disabled="pending || busy" @click="selectConcept(concept.key)">选用</button>
        </div>
      </div>
      <div class="editor-block">
        <h3>规划镜头</h3>
        <div class="fields">
          <label>所属段落<select data-testid="shot-group" v-model="sequenceKey" :disabled="pending || busy">
            <option value="">新建段落</option>
            <option v-for="(sequence, i) in work?.sequences" :key="sequence.key" :value="sequence.key">{{ sequence.label || '段落 ' + (i + 1) }} · {{ sequence.shot_keys.length }} 镜</option>
          </select></label>
          <label v-if="!sequenceKey">段落名称<input v-model="sequenceLabel" maxlength="256" :disabled="pending || busy" placeholder="可选"></label>
          <label>计划帧数<input data-testid="planned-frames" v-model.number="plannedFrames" type="number" min="1" step="1" :disabled="pending || busy"></label>
          <label>分镜文件<select v-model="storyboardFile" :disabled="pending || busy">
            <option value="">暂不关联</option>
            <option v-for="(file, i) in files" :key="file.file_id" :value="file.file_id">{{ deliveryFileName(file, i) }}</option>
          </select></label>
        </div>
        <button class="btn" data-testid="add-shot" :disabled="pending || busy" @click="addShot">添加镜头</button>
      </div>
    </template>
    <template v-if="ready && view === 'shots' && currentShot">
      <div class="editor-block">
        <h3>第 {{ shotNumber }} 镜 · 新增素材</h3>
        <div class="fields">
          <label>媒体文件<select data-testid="take-file" v-model="draft.file" :disabled="pending || busy">
            <option value="">待制作</option>
            <option v-for="(file, i) in videoFiles" :key="file.file_id" :value="file.file_id">{{ deliveryFileName(file, i) }}</option>
          </select></label>
          <label>制作任务<select data-testid="take-run" v-model="draft.run" :disabled="pending || busy">
            <option value="">无</option>
            <option v-for="(run, i) in runs" :key="`${run.service_id}:${run.run_id}`" :value="`${run.service_id}:${run.run_id}`">{{ serviceLabel(run.service_id) }} · {{ i + 1 }}</option>
          </select></label>
        </div>
        <button class="btn" :disabled="pending || busy" data-testid="add-take" @click="addTake">{{ draft.file ? '添加候选' : '登记待制作' }}</button>
      </div>
      <div v-if="currentTakes.length" class="editor-block">
        <h3>候选选用</h3>
        <div v-for="take in currentTakes" :key="take.key" class="line">
          <span>{{ titles?.get(take.key) }} · {{ statusLabel(take.status) }}</span>
          <div v-if="take.status === 'candidate' && !take.file_id" class="commands">
            <select v-model="takeAssignments[take.key]" :aria-label="`${titles?.get(take.key)} 媒体文件`" :disabled="pending || busy">
              <option value="">选择视频文件</option>
              <option v-for="(file, i) in videoFiles" :key="file.file_id" :value="file.file_id">{{ deliveryFileName(file, i) }}</option>
            </select>
            <button class="btn" :disabled="pending || busy || !takeAssignments[take.key]" @click="fillTake(take.key)">固定媒体</button>
          </div>
          <button v-else-if="take.status === 'candidate' && take.file_id" class="btn" :disabled="pending || busy" @click="selectTake(take.key)">选用</button>
        </div>
      </div>
    </template>
  </section>
</template>

<style scoped>
.planning-editor { display:grid; gap:18px; padding:16px 0 24px; border-top:1px solid var(--line); min-width:0; }
.heading,.line,.commands { display:flex; align-items:center; justify-content:space-between; flex-wrap:wrap; gap:10px; }
h2 { margin:0; font-size:18px; } h3 { margin:0 0 14px; font-size:15px; }
.editor-block { padding-top:16px; border-top:1px solid var(--line); }.editor-block:first-of-type { border-top:0; }
.fields { display:grid; grid-template-columns:repeat(2,minmax(0,1fr)); gap:14px; margin-bottom:16px; }
label,.commands,select { min-width:0; max-width:100%; }
label { display:grid; gap:6px; min-width:0; color:var(--muted); }
input,select { min-width:0; width:100%; min-height:38px; border:1px solid var(--line); border-radius:6px; padding:7px 10px; background:var(--panel); color:var(--ink); }
.line { padding:9px 0; border-bottom:1px solid var(--line); overflow-wrap:anywhere; }
.notice { padding:10px 12px; border-left:2px solid var(--line); background:var(--subtle); }.error { color:var(--danger); }
@media(max-width:700px) { .fields { grid-template-columns:minmax(0,1fr); } }
</style>
