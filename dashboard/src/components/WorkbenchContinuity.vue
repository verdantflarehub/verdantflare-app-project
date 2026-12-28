<script setup lang="ts">
import { nextTick, onBeforeUnmount, ref } from 'vue'
import { accessStatus } from '../platform/client'
import { callTool } from '../platform/mcp'
import { useProductionWatch } from '../platform/production-watch'
import { isProjectID, type ProjectFile } from '../platform/project-reader'
import { mediaKind, type ReviewShots } from '../platform/workbench'
import { readProduction, type WorkItem, type WorkPage } from '../platform/production-board'

// The parent keys this view by project, revision and authored shot.
const props = defineProps<{
  project: string
  revision: string
  files: ProjectFile[]
  shots?: ReviewShots
  position?: Record<string, string>
  disabled: boolean
  hasRetake: boolean
  retakeOnly?: boolean
}>()
const emit = defineEmits<{ tasks: [rows?: WorkItem[]]; prepare: [advice?: string]; denied: [] }>()
type Advice = { task: string; generation: string; note: string }
const advice = ref<Advice[]>([])
const previous = ref<Advice[]>([])
const pending = ref(false)
const message = ref('')
const loading = ref(false)
let request = 0

function clear() {
  request++
  emit('tasks')
  loading.value = pending.value = false
  advice.value = []
  previous.value = []
  message.value = ''
}

function currentInputs(row: WorkItem, files: Map<string, ProjectFile>) {
  const inputs = row.input_files || []
  if (row.input_revision_id !== props.revision || !Array.isArray(inputs) || inputs.length !== row.input_count ||
    new Set(inputs.map(input => input?.file_id)).size !== inputs.length) return false
  const { previous, current, next } = props.shots || {}
  if ([previous,current,next].some(clip => clip?.issue)) return false
  const required = new Set([previous, current, next].flatMap(clip => clip?.file ? [clip.file.file_id] : []))
  for (const input of inputs) {
    const file = files.get(input?.file_id)
    if (!file || file.content_ref.version_id !== input.version_id) return false
    if (mediaKind(file.path) === 'video' && !required.delete(file.file_id)) return false
  }
  return required.size === 0
}

async function load() {
  const { position, project, revision } = props
  const shot = position?.shot || position?.item
  if (!position || !shot || loading.value) return false
  const token = ++request
  loading.value = true
  try {
    const tasks = await readProduction(async cursor => {
      if (token !== request) throw Error()
      const page = await callTool<WorkPage>('project.crew_task_list', {
        project_id: project, include_production: true, limit: 100, ...(cursor ? { cursor } : {}),
      }, project)
      if (page.project_id !== project || page.head_revision_id !== revision) throw Error()
      return page
    }, { project, revision })
    if (token !== request) return false
    // The parent resolves playback and the handoff from this exact task page.
    emit('tasks', tasks)
    await nextTick()
    if (token !== request) return false
    const files = new Map(props.files.map(file => [file.file_id, file]))
    const fresh: Advice[] = [], old: Advice[] = []
    let waiting = false
    for (const row of tasks) {
      if (row.kind !== 'craft' || row.target_kind !== 'shot' || row.target_key !== shot ||
        (row.episode_key || '') !== (position.episode || '') || (row.scene_key || '') !== (position.scene || '') ||
        !isProjectID(row.input_revision_id) || !row.generation || !Array.isArray(row.specialists) || !row.specialists.includes('continuity') ||
        row.timed_out || !['assigned', 'working', 'waiting_human', 'submitted'].includes(row.phase)) continue
      const reply = row.opinion
      const current = currentInputs(row, files)
      if (!reply || row.phase === 'assigned') {
        if (current && ['assigned', 'working'].includes(row.phase)) waiting = true
        continue
      }
      if (reply.generation !== row.generation || typeof reply.note !== 'string' || !reply.note.trim()) continue
      const list = current ? fresh : old
      list.push({ task: row.task_id, generation: row.generation, note: reply.note })
    }
    advice.value = fresh
    previous.value = old
    pending.value = waiting
    message.value = ''
    return true
  } catch (error) {
    if (token !== request) return false
    clear()
    const status = accessStatus(error)
    if (status === 401) emit('denied')
    message.value = status === 403 ? '没有读取接戏意见的权限。' : '暂时无法核对本镜接戏意见，可手写补拍要求。'
    return false
  } finally {
    if (token === request) loading.value = false
  }
}
const paused = useProductionWatch(() => void load(), clear)
onBeforeUnmount(clear)
defineExpose({ refresh: () => paused.value ? false : load() })

function clipVersions() {
  const {previous, current, next} = props.shots || {}
  return JSON.stringify([previous, current, next].map(clip =>
    [clip?.keys || clip?.key, clip?.file?.file_id, clip?.file?.content_ref.version_id]))
}

async function prepare() {
  if (paused.value || loading.value || props.disabled) return
  if (props.hasRetake || advice.value.length !== 1) return emit('prepare')
  // Reassignment does not change the project revision. Recheck the reply
  // the user saw before copying it into a first, still-unsaved draft.
  const seen = advice.value[0], versions = clipVersions()
  if (!(await load()) || paused.value || props.disabled) return
  if (versions !== clipVersions()) {
    message.value = '用片已变化，请核对后再准备补拍。'
    return
  }
  const latest = advice.value[0]
  if (advice.value.length !== 1 || latest.task !== seen.task ||
      latest.generation !== seen.generation || latest.note !== seen.note) {
    message.value = '接戏意见已变化，请核对后再准备补拍。'
    return
  }
  emit('prepare', props.hasRetake ? undefined : seen.note)
}
</script>

<template>
  <p v-if="retakeOnly && message" role="status">{{ message }}</p>
  <template v-if="!retakeOnly">
    <p v-if="loading && !advice.length && !previous.length" role="status">正在核对本镜接戏意见…</p>
    <p v-else-if="pending" role="status">正在等待本镜接戏意见…</p>
    <div v-for="item in advice" :key="item.task" class="reply">
      <strong>本镜接戏意见</strong>
      <p>{{ item.note }}</p>
    </div>
    <details v-if="previous.length" class="reply">
      <summary>旧版意见 · {{ previous.length }}</summary>
      <small>项目修订或用片版本不一致，仅供对照。</small>
      <p v-for="item in previous" :key="item.task">{{ item.note }}</p>
    </details>
    <p v-if="message" role="status">{{ message }}</p>
    <small v-else-if="advice.length > 1">有多条意见，请自行填写补拍要求。</small>
    <button v-if="!previous.length || advice.length || hasRetake" class="btn" data-testid="prepare-retake" :disabled="paused || loading || disabled" @click="prepare">
      {{ previous.length && !advice.length ? '查看我的补拍要求' : '准备补拍' }}
    </button>
  </template>
</template>

<style scoped>
summary { cursor: pointer; }
.reply {
  border-top: 1px solid var(--line);
  padding: 12px 0;
  margin-top: 12px;
}
.reply strong, .reply summary { color: var(--ink); }
.reply p { margin-top: 5px; font-size: 14px; color: var(--ink); white-space: pre-wrap; overflow-wrap: anywhere; }
[role="status"] { padding: 8px 0; }
</style>
