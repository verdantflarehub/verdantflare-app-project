<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { accessStatus } from '../../platform/client'
import { callTool } from '../../platform/mcp'
import { readerError, type ProjectReader } from '../../platform/project-reader'

type Opinion = { note: string; generation: string; created_at: string }
type Task = {
  task_id: string; phase: string; brief: string; input_revision_id: string; generation: string
  target_kind?: string; target_key?: string; opinion?: Opinion
}
type TaskPage = { items: Task[]; next_cursor?: string }
type TaskEvent = { event_id: string; generation: string; created_at: string; note: string }
type OpinionPage = { items: TaskEvent[]; next_cursor?: string }

const props = defineProps<{ reader: ProjectReader; shotKey: string }>()
const tasks = ref<Task[]>([]), loading = ref(false), loadError = ref('')
const question = ref(''), copyMessage = ref('')
const history = ref<{ task: Task; events: TaskEvent[] }>()
const historyLoading = ref(''), historyError = ref('')
// Reassignment can change the shot while retaining the same task ID.
function currentAdvice(task: Task) {
  return task.generation && task.opinion?.generation === task.generation ? task.opinion : undefined
}
let request = 0, historyRequest = 0
const project = computed(() => props.reader.project)
const shotTasks = computed(() => tasks.value.filter(task => task.target_kind === 'shot' && task.target_key === props.shotKey))
const unboundTasks = computed(() => tasks.value.filter(task => !task.target_kind && !task.target_key))
const phaseName: Record<string, string> = { assigned: '待接单', working: '咨询中', waiting_human: '待决定', selected: '已选用', cancelled: '已取消' }
const prompt = computed(() => {
  const name = project.value?.manifest.name || '当前项目'
  const revision = project.value?.revision_id || ''
  return `请在 VF 项目「${name}」中处理镜头 ${props.shotKey} 的工艺咨询。\n项目 ID：${props.reader.projectID}\n当前查看的项目修订：${revision}\n我的问题：${question.value.trim()}\n请先核对当前镜头、相邻镜头、已定要求、固定资产版本和已否定方案；按专业领域咨询工艺专家，给出具体镜号或时间码、观察、判断、备选改法与复核办法。将意见绑定原项目和镜头（target_kind=shot，target_key=${props.shotKey}）。先向我展示建议，不自动生成或选用。`
})

async function load() {
  const current = ++request
  historyRequest++
  tasks.value = []; history.value = undefined; loading.value = true; loadError.value = ''; historyError.value = ''; historyLoading.value = ''
  if (!props.reader.project?.can_write) { loading.value = false; return }
  try {
    const all: Task[] = [], seen = new Set<string>()
    let cursor = ''
    do {
      const page = await callTool<TaskPage>('project.crew_task_list', {
        project_id: props.reader.projectID, limit: 100, ...(cursor ? { cursor } : {}),
      }, props.reader.projectID)
      if (current !== request) return
      if (!Array.isArray(page.items) || page.items.length > 100 || typeof page.next_cursor !== 'string' && page.next_cursor != null) throw new Error('咨询记录格式不正确。')
      for (const task of page.items) {
        if (!task || typeof task.task_id !== 'string' || seen.has(task.task_id)) throw new Error('咨询记录分页重复。')
        seen.add(task.task_id); all.push(task)
      }
      if (page.next_cursor && (page.next_cursor === cursor || !page.items.length)) throw new Error('咨询记录分页没有继续。')
      cursor = page.next_cursor || ''
    } while (cursor)
    tasks.value = all
  } catch (cause) { if (current === request) loadError.value = readerError(cause) }
  finally { if (current === request) loading.value = false }
}

async function loadHistory(task: Task) {
  const current = request, historyCurrent = ++historyRequest
  historyLoading.value = task.task_id; historyError.value = ''; history.value = undefined
  try {
    const events: TaskEvent[] = [], seen = new Set<string>()
    let cursor = ''
    do {
      const page = await callTool<OpinionPage>('project.crew_task_opinions', {
        project_id: props.reader.projectID, task_id: task.task_id, limit: 100, ...(cursor ? { cursor } : {}),
      }, props.reader.projectID)
      if (current !== request || historyCurrent !== historyRequest) return
      if (!Array.isArray(page.items) || page.items.length > 100 || typeof page.next_cursor !== 'string' && page.next_cursor != null) throw new Error('历轮意见格式不正确。')
      for (const event of page.items) {
        if (!event || typeof event.event_id !== 'string' || typeof event.note !== 'string' || !event.generation || !Number.isFinite(Date.parse(event.created_at)) || seen.has(event.event_id)) throw new Error('历轮意见分页重复。')
        seen.add(event.event_id); events.push(event)
      }
      if (page.next_cursor && (page.next_cursor === cursor || !page.items.length)) throw new Error('历轮意见分页没有继续。')
      cursor = page.next_cursor || ''
    } while (cursor)
    events.sort((a, b) => Date.parse(b.created_at) - Date.parse(a.created_at))
    history.value = { task, events }
  } catch (cause) {
    if (current !== request || historyCurrent !== historyRequest) return
    if (accessStatus(cause)) {
      tasks.value = []
      loadError.value = readerError(cause)
    } else historyError.value = readerError(cause)
  } finally { if (current === request && historyCurrent === historyRequest) historyLoading.value = '' }
}

function fallbackCopy(text: string): boolean {
  if (typeof document === 'undefined' || !document.body || typeof document.execCommand !== 'function') return false
  const field = document.createElement('textarea')
  field.value = text; field.readOnly = true
  field.style.position = 'fixed'; field.style.opacity = '0'; field.style.pointerEvents = 'none'
  document.body.appendChild(field)
  try { field.focus(); field.select(); return document.execCommand('copy') === true }
  catch { return false }
  finally { field.remove() }
}

async function copyPrompt() {
  if (!question.value.trim()) { copyMessage.value = '请先写出要咨询的具体问题。'; return }
  try { await navigator.clipboard.writeText(prompt.value); copyMessage.value = '已复制。请粘贴到已连接 VF 的导演助手。' }
  catch { copyMessage.value = fallbackCopy(prompt.value) ? '已复制。请粘贴到已连接 VF 的导演助手。' : '复制失败，请选中下方文本手动复制。' }
}

watch(() => [props.reader.projectID, props.reader.project?.revision_id, props.reader.project?.can_write, props.shotKey], () => { question.value = ''; copyMessage.value = ''; void load() }, { immediate: true })
onBeforeUnmount(() => { request++; historyRequest++ })
</script>

<template>
  <section class="craft-consultation">
    <h3>工艺咨询</h3>
    <p class="muted">描述这个镜头的问题，再将提问交给已连接 VF 的导演助手。意见和返修仍保留在当前项目中。</p>
    <template v-if="project?.can_write">
      <label for="craft-question">要咨询的问题</label>
      <textarea id="craft-question" v-model="question" rows="3" maxlength="2000" placeholder="例如：船在四镜间像朝右岸行驶，怎样保持顺流方向？" />
      <button type="button" class="craft-button" @click="copyPrompt">复制提问上下文</button>
      <p v-if="copyMessage" role="status">{{ copyMessage }}</p>
      <details v-if="copyMessage.includes('失败')"><summary>手动复制文本</summary><textarea :value="prompt" readonly rows="7" /></details>
    </template>
    <p v-else class="muted">当前项目为只读，工艺咨询由项目编辑者发起。</p>

    <div v-if="project?.can_write" class="craft-history">
      <div class="craft-heading"><h3>本镜意见</h3><button type="button" class="craft-button secondary" :disabled="loading" @click="load">刷新</button></div>
      <p v-if="loading" role="status">正在读取咨询记录…</p>
      <p v-else-if="loadError" role="alert">{{ loadError }}</p>
      <p v-else-if="!shotTasks.length" class="muted">这个镜头还没有绑定的工艺意见。</p>
      <article v-for="task in shotTasks" :key="task.task_id" class="craft-opinion">
        <strong>{{ phaseName[task.phase] || task.phase }} · {{ currentAdvice(task) ? '已有专家意见' : '等待专家意见' }}</strong>
        <p>{{ task.brief }}</p>
        <small>输入修订 {{ task.input_revision_id }} · 任务 {{ task.task_id }}</small>
        <blockquote v-if="currentAdvice(task)">{{ currentAdvice(task)?.note }}</blockquote>
        <button type="button" class="craft-button secondary" :data-testid="'history-' + task.task_id" :disabled="historyLoading === task.task_id" @click="loadHistory(task)">查看历轮意见</button>
      </article>
      <p v-if="historyError" role="alert">{{ historyError }}</p>
      <section v-if="history" class="craft-older" aria-label="委托历史">
        <h3>委托历史 · {{ history.task.brief }}</h3>
        <small class="muted">其他轮次可能对应不同镜头，请按原委托核对。</small>
        <p v-if="!history.events.length">这份委托还没有意见。</p>
        <p v-for="event in history.events" :key="event.event_id">
          <small>{{ event.created_at }} · {{ event.generation === history.task.generation ? '当前轮次' : '其他轮次' }}</small><br>{{ event.note }}
        </p>
      </section>
      <details v-if="unboundTasks.length"><summary>查看未绑定镜头的项目咨询（{{ unboundTasks.length }}）</summary><p v-for="task in unboundTasks" :key="task.task_id">{{ task.brief }}<br><small>{{ currentAdvice(task)?.note || '等待专家意见' }}</small><br>
        <button type="button" class="craft-button secondary" :data-testid="'history-' + task.task_id" :disabled="historyLoading === task.task_id" @click="loadHistory(task)">查看历轮意见</button>
      </p></details>
    </div>
  </section>
</template>

<style scoped>
.craft-consultation { display: grid; gap: 10px; padding-top: 16px; border-top: 1px solid var(--line); overflow-wrap: anywhere; }
.craft-consultation h3 { margin: 0; font-size: 15px; }
.craft-consultation p { margin: 0; }
.craft-consultation label { font-size: 13px; font-weight: 600; }
.craft-consultation textarea { width: 100%; min-width: 0; box-sizing: border-box; resize: vertical; padding: 10px; color: inherit; background: transparent; border: 1px solid var(--line); border-radius: 7px; font: inherit; }
.craft-button { justify-self: start; padding: 7px 12px; border: 1px solid var(--accent); border-radius: 7px; color: var(--accent); background: transparent; cursor: pointer; font: inherit; }
.craft-button.secondary { border-color: var(--line); color: inherit; }
.craft-button:disabled { opacity: .5; cursor: default; }
.craft-history { display: grid; gap: 12px; padding-top: 10px; }
.craft-heading { display: flex; align-items: center; justify-content: space-between; gap: 10px; }
.craft-opinion { padding: 12px; border: 1px solid var(--line); border-radius: 7px; display: grid; gap: 8px; }
.craft-opinion small, .muted { color: var(--muted); }
.craft-opinion blockquote { margin: 0; padding-left: 12px; border-left: 2px solid var(--accent); white-space: pre-wrap; }
.craft-older { display: grid; gap: 8px; }
.craft-older p { border-top: 1px solid var(--line); padding-top: 8px; }
</style>
