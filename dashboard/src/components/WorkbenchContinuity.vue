<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { accessStatus } from '../platform/client'
import { callTool } from '../platform/mcp'
import { readProduction, type WorkPage } from '../platform/production-board'

// The parent keys this view by project, revision and authored shot.
const props = defineProps<{
  project: string
  revision: string
  position?: Record<string, string>
  disabled: boolean
  hasRetake: boolean
}>()
const emit = defineEmits<{ prepare: [advice?: string]; denied: [] }>()
type Advice = { task: string; generation: string; note: string }
const advice = ref<Advice[]>([])
const message = ref('')
const loading = ref(false)
let active = true
onBeforeUnmount(() => { active = false })

async function load() {
  const { position, project, revision } = props
  const shot = position?.shot || position?.item
  if (!position || !shot) return
  loading.value = true
  message.value = ''
  try {
    const tasks = await readProduction(async cursor => {
      if (!active) throw Error()
      const page = await callTool<WorkPage>('project.crew_task_list', {
        project_id: project, include_production: true, limit: 100, ...(cursor ? { cursor } : {}),
      }, project)
      if (page.project_id !== project || page.head_revision_id !== revision) throw Error()
      return page
    }, { project, revision })
    if (!active) return
    advice.value = tasks.flatMap(row => {
      const reply = row.opinion
      if (row.kind !== 'craft' || row.target_kind !== 'shot' || row.target_key !== shot ||
        (row.episode_key || '') !== (position.episode || '') || (row.scene_key || '') !== (position.scene || '') ||
        row.input_revision_id !== revision || !row.generation || reply?.generation !== row.generation ||
        !Array.isArray(row.specialists) || !row.specialists.includes('continuity') ||
        row.timed_out || !['working', 'waiting_human', 'submitted'].includes(row.phase) ||
        typeof reply.note !== 'string' || !reply.note.trim()) return []
      return [{ task: row.task_id, generation: row.generation, note: reply.note }]
    })
  } catch (error) {
    if (!active) return
    advice.value = []
    if (accessStatus(error) === 401) emit('denied')
    message.value = '暂时无法核对本镜接戏意见，可手写补拍要求。'
  } finally {
    if (active) loading.value = false
  }
}
onMounted(load)

async function prepare() {
  if (loading.value || props.disabled) return
  if (props.hasRetake || advice.value.length !== 1) return emit('prepare')
  // Reassignment does not change the project revision. Recheck the reply
  // the user saw before copying it into a first, still-unsaved draft.
  const seen = advice.value[0]
  await load()
  if (!active || props.disabled || message.value) return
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
  <p v-if="loading" role="status">正在核对本镜接戏意见…</p>
  <div v-for="item in advice" :key="item.task" class="reply">
    <strong>本镜接戏意见</strong>
    <p>{{ item.note }}</p>
  </div>
  <p v-if="message" role="status">{{ message }}</p>
  <small v-else-if="advice.length > 1">有多条意见，请自行填写补拍要求。</small>
  <button class="btn" data-testid="prepare-retake" :disabled="loading || disabled" @click="prepare">
    准备补拍
  </button>
</template>

<style scoped>
.reply p { white-space: pre-wrap; overflow-wrap: anywhere; }
</style>
