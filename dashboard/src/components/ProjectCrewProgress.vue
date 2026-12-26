<script setup lang="ts">
import { ref, watch } from 'vue'
import { callTool } from '../platform/mcp'
import { accessStatus } from '../platform/client'
import { readProduction, workLabel, type WorkItem, type WorkPage } from '../platform/production-board'
import type { ProjectOpen } from '../platform/project-content'
const props = defineProps<{ project: ProjectOpen }>()
const emit = defineEmits<{ denied: [] }>()
const phases: Record<string, string> = {
  assigned: '待接单',
  working: '制作中',
  waiting_human: '待人工处理',
  waiting_external: '等待回片',
  submitted: '已交回',
  selected: '已选用',
  cancelled: '已取消',
}
const rows = ref<WorkItem[]>([]),
  message = ref(''),
  retry = ref(0)
watch(
  [() => props.project, retry],
  async (_, __, cleanup) => {
    let active = true
    cleanup(() => {
      active = false
    })
    const { project_id: project, revision_id: revision, head_revision_id: head } = props.project
    rows.value = []
    message.value = ''
    if (head !== revision) return
    try {
      const tasks = await readProduction(
        (cursor) => {
          if (!active) throw Error()
          return callTool<WorkPage>(
            'project.crew_task_list',
            { project_id: project, include_production: true, limit: 100, ...(cursor ? { cursor } : {}) },
            project,
          )
        },
        { project, revision },
      )
      if (active) rows.value = tasks
    } catch (e) {
      if (!active) return
      if (accessStatus(e) === 401) {
        emit('denied')
        return
      }
      message.value =
        e instanceof Error && e.name === 'ProjectRevisionChanged'
          ? '项目已更新，请重开项目。'
          : '暂时无法读取岗位任务。'
    }
  },
  { immediate: true },
)
</script>
<template>
  <p v-if="message">{{ message }} <button class="btn" @click="retry++">重试</button></p>
  <section v-if="rows.length" aria-label="导演分工与交回">
    <div class="heading">
      <h3>导演分工与交回 · {{ rows.length }}</h3>
      <button class="btn" @click="retry++">刷新进度</button>
    </div>
    <article v-for="row in rows" :key="row.task_id">
      <strong>{{ workLabel(row) }}</strong>
      <div>
        <small>{{ [row.episode_key, row.scene_key, row.target_key].filter(Boolean).join(' / ') }}</small>
        <p>{{ row.brief }}</p>
        <p v-if="row.progress">{{ row.progress }}</p>
        <p v-if="row.opinion?.note">意见　{{ row.opinion.note }}</p>
        <p v-if="row.last_revision_note">返修　{{ row.last_revision_note }}</p>
      </div>
      <small>{{
        row.timed_out ? '已超时' : row.wait_overdue ? '等待超时' : phases[row.phase] || row.phase
      }}</small>
    </article>
  </section>
</template>
<style scoped>
.heading {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
article {
  display: grid;
  grid-template-columns: 1fr 3fr auto;
  gap: 12px;
  overflow-wrap: anywhere;
  border-top: 1px solid var(--line);
  padding: 14px 0;
  white-space: pre-wrap;
}
small {
  color: var(--muted);
}
@media (max-width: 680px) {
  article {
    grid-template-columns: 1fr;
  }
}
</style>
