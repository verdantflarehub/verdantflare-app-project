<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { RouteLocationRaw } from 'vue-router'
import { useProductionWatch } from '../platform/production-watch'
import { callTool } from '../platform/mcp'
import { accessStatus } from '../platform/client'
import {
  currentWork,
  readProduction,
  stageNames,
  type WorkItem,
  type WorkPage,
} from '../platform/production-board'
import type { ProjectOpen, ProjectContent } from '../platform/project-content'
const props = defineProps<{
  project: ProjectOpen
  content?: ProjectContent | null
  link: (tab: string, position?: Record<string, string>) => RouteLocationRaw
}>()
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
const bound = ref(false)
const rows = ref<WorkItem[]>([]),
  message = ref(''),
  retry = ref(0)
// Only refresh on return or explicit retry. The watcher below owns the initial read.
const paused = useProductionWatch(() => {}, () => {}, false)
// Never infer a shot from a title or take an ambiguous same-numbered shot in another episode.
const destinations = computed(() => {
  const targets = new Map<string, RouteLocationRaw>()
  if (!bound.value) return targets
  const revision = props.project.revision_id
  if (props.content?.ai_short_drama) {
    for (const { row, target } of currentWork(
      props.content.ai_short_drama.episodes,
      rows.value,
      props.project.manifest.files,
      revision,
    )) {
      if (!target) continue
      const position: Record<string, string> = { episode: target.episode, scene: target.scene }
      if ('shot' in target && target.shot) position.shot = target.shot
      if (target.view) position.view = target.view
      targets.set(row.task_id, props.link(target.tab, position))
    }
  } else {
    const versions = new Map(props.project.manifest.files.map(file => [file.file_id, file.content_ref.version_id]))
    for (const row of rows.value) {
      const shot = row.target_key
      if (
        row.target_kind !== 'shot' ||
        !shot || row.episode_key || row.scene_key ||
        row.input_revision_id !== revision ||
        (row.kind === 'crew' ? row.production_revision_id !== revision : !!row.production_revision_id) ||
        (row.input_files?.length ?? 0) !== row.input_count ||
        row.input_files?.some(file => !file?.version_id || versions.get(file.file_id) !== file.version_id)
      )
        continue
      if (props.content?.creative_video?.shots.some((s) => s.key === shot))
        targets.set(row.task_id, props.link('shots', { shot }))
      if (props.content?.video?.storyboards.some((s) => s.key === shot))
        targets.set(row.task_id, props.link('shots', { item: shot }))
    }
  }
  return targets
})
watch(
  [() => props.project, () => props.project.can_write, () => props.project.revision_id, () => props.project.head_revision_id, paused, retry],
  async (_, __, cleanup) => {
    let active = true
    cleanup(() => {
      active = false
    })
    const { project_id: project, revision_id: revision, head_revision_id: head } = props.project
    rows.value = []
    bound.value = false
    message.value = ''
    if (paused.value || !props.project.can_write || head !== revision) return
    try {
      let scoped = false
      const tasks = await readProduction(
        async (cursor) => {
          if (!active) throw Error()
          const page = await callTool<WorkPage>(
            'project.crew_task_list',
            { project_id: project, include_production: true, limit: 100, ...(cursor ? { cursor } : {}) },
            project,
          )
          scoped = page.project_id === project && page.head_revision_id === revision
          return page
        },
        { project, revision },
      )
      if (active) {
        rows.value = tasks
        bound.value = scoped
      }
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
  { immediate: true, flush: 'sync' },
)
</script>
<template>
  <p v-if="message">{{ message }} <button class="btn" @click="retry++">重试</button></p>
  <section v-if="rows.length" aria-label="制作进度与成果">
    <div class="heading">
      <h3>制作进度与成果 · {{ rows.length }}</h3>
      <button class="btn" @click="retry++">刷新进度</button>
    </div>
    <article v-for="row in rows" :key="row.task_id">
      <RouterLink v-if="destinations.has(row.task_id)" :to="destinations.get(row.task_id)!"
        >{{ stageNames[row.stage || ''] || '制作' }} ›</RouterLink
      >
      <strong v-else>{{ stageNames[row.stage || ''] || '制作' }}</strong>
      <div>
        <small>{{ [row.episode_key, row.scene_key, row.target_key].filter(Boolean).join(' / ') }}</small>
        <p v-if="row.progress">{{ row.progress }}</p>
        <p v-if="row.generation && row.opinion?.generation === row.generation && row.opinion.note">意见　{{ row.opinion.note }}</p>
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
